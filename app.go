package gotaurus

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

// App is a GoTaurus application. Create one with New, register routes on it,
// then start it with Run.
//
// An App is also an http.Handler, so it can be served by any http.Server or
// tested with net/http/httptest.
type App struct {
	// Router registers routes on the root path. App.Get, App.Group and the
	// other route methods come from it.
	*Router

	// ErrorHandler writes the response when a handler returns an error.
	// It defaults to DefaultErrorHandler.
	ErrorHandler ErrorHandler

	// Logger is used by the app and by the built-in middleware.
	// It defaults to slog.Default().
	Logger *slog.Logger

	// BodyLimit is the largest request body, in bytes, that Context.Bind
	// reads. It defaults to 4 MB.
	BodyLimit int64

	// ShutdownTimeout is how long Run waits for requests in progress to
	// finish after it receives an interrupt signal. It defaults to 10 seconds.
	ShutdownTimeout time.Duration

	// HideBanner stops Run from printing the startup banner.
	HideBanner bool

	// Debug adds the real cause of an error to error responses, like
	// Laravel's APP_DEBUG. Turn it on while developing only: the cause can
	// contain private details such as SQL queries, file paths or stack
	// traces.
	Debug bool

	mux        *http.ServeMux
	middleware []MiddlewareFunc
	routes     []RouteInfo

	buildOnce sync.Once
	handler   HandlerFunc
}

// New creates an App with sensible defaults.
func New() *App {
	app := &App{
		ErrorHandler:    DefaultErrorHandler,
		Logger:          slog.Default(),
		BodyLimit:       4 << 20,
		ShutdownTimeout: 10 * time.Second,
		mux:             http.NewServeMux(),
	}
	app.Router = &Router{app: app}
	return app
}

// Use adds global middleware. Global middleware runs for every request,
// including requests that match no route, so a logger sees 404s too.
// Middleware runs in the order it is added. Call Use before the app starts
// serving requests.
func (a *App) Use(mw ...MiddlewareFunc) {
	a.middleware = append(a.middleware, mw...)
}

// Routes lists every registered route, in the order it was added.
func (a *App) Routes() []RouteInfo {
	return slices.Clone(a.routes)
}

// ServeHTTP implements http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.buildOnce.Do(func() {
		a.handler = chain(a.dispatch, a.middleware)
	})

	c := newContext(a, w, r)
	if err := a.handler(c); err != nil {
		c.Error(err)
	}
}

// dispatch finds the route for the request and runs it.
//
// Routing is done by the standard library's http.ServeMux. When no route
// matches, the mux writes its own plain-text 404 or 405 reply. dispatch
// catches that reply with a muxWriter and returns an error instead, so that
// "not found" goes through the app's ErrorHandler like any other error.
func (a *App) dispatch(c *Context) error {
	w := &muxWriter{ctx: c}
	a.mux.ServeHTTP(w, c.Request)

	switch w.status {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusMethodNotAllowed:
		c.Response.Header().Set("Allow", w.Header().Get("Allow"))
		return ErrMethodNotAllowed
	}
	return w.err
}

// muxWriter is the http.ResponseWriter that dispatch gives the ServeMux.
//
// Route handlers never write to it: they get their Context from it and
// write to Context.Response. So the only things written here are the mux's
// own replies: 404 and 405, which are held back, and the redirects it sends
// to clean up a path such as "//users", which pass straight through.
type muxWriter struct {
	ctx    *Context
	err    error // the error returned by the route's handler
	header http.Header
	status int
}

func (w *muxWriter) Header() http.Header {
	if w.header == nil {
		w.header = http.Header{}
	}
	return w.header
}

func (w *muxWriter) WriteHeader(code int) {
	if w.status != 0 {
		return
	}
	w.status = code
	if w.held() {
		return
	}
	res := w.ctx.Response
	for k, v := range w.header {
		res.Header()[k] = v
	}
	res.WriteHeader(code)
}

func (w *muxWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	if w.held() {
		return len(b), nil
	}
	return w.ctx.Response.Write(b)
}

// held reports whether the mux's reply is being replaced by an error.
func (w *muxWriter) held() bool {
	return w.status == http.StatusNotFound || w.status == http.StatusMethodNotAllowed
}

// Run starts an HTTP server on addr, such as ":8080", and blocks until the
// server fails or the process receives an interrupt (Ctrl+C) or SIGTERM.
// On a signal it stops accepting new connections and waits up to
// ShutdownTimeout for requests in progress to finish.
//
// Run returns nil after a clean shutdown.
func (a *App) Run(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return a.serve(ctx, ln, os.Stdout)
}

// serve runs the server on ln until ctx is done, then shuts it down.
func (a *App) serve(ctx context.Context, ln net.Listener, out io.Writer) error {
	srv := &http.Server{
		Handler:           a,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(a.Logger.Handler(), slog.LevelWarn),
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	if !a.HideBanner {
		printBanner(out, ln.Addr())
	}

	select {
	case err := <-errc:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	a.Logger.Info("gotaurus: shutting down", "timeout", a.ShutdownTimeout)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("gotaurus: shutdown: %w", err)
	}
	return nil
}

// banner is printed by Run. Go raw strings can't hold a backtick, so the
// art uses "~" in its place and printBanner swaps it back.
const banner = `
    ____         _____
   / ___|  ___  |_   _|  __ _  _   _  _ __  _   _  ___
  | |  _  / _ \   | |   / _~ || | | || '__|| | | |/ __|
  | |_| || (_) |  | |  | (_| || |_| || |   | |_| |\__ \
   \____| \___/   |_|   \__,_| \__,_||_|    \__,_||___/  v%s

  Listening on http://%s
  Press Ctrl+C to stop

`

func printBanner(out io.Writer, addr net.Addr) {
	shown := addr.String()
	if host, port, err := net.SplitHostPort(shown); err == nil {
		// ":8080" listens on every interface; localhost is the useful link.
		if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
			host = "localhost"
		}
		shown = net.JoinHostPort(host, port)
	}
	fmt.Fprintf(out, strings.ReplaceAll(banner, "~", "`"), Version, shown)
}

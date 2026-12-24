# Lesson 1: The foundation

In this lesson we build the core of GoTaurus: an app that receives requests, finds the right route, runs middleware, and sends back responses or errors. By the end you'll know what every file in the root of the repository does, and why.

**You'll learn:**

1. [What a web framework really is in Go](#1-everything-is-an-httphandler)
2. [How a Go module is laid out](#2-the-module-and-its-files)
3. [Routing with the standard library](#3-routing)
4. [The Context: one object per request](#4-the-context)
5. [Handlers that return errors](#5-errors)
6. [Middleware, the onion model](#6-middleware)
7. [A trick for JSON 404s](#7-catching-the-muxs-404-and-405)
8. [Running a server safely](#8-running-the-server)
9. [Testing without a server](#9-testing)
10. [Your turn: exercises](#10-your-turn)

---

## 1. Everything is an `http.Handler`

Every Go web framework, however big, is built on one small interface from the standard library:

```go
type Handler interface {
	ServeHTTP(w http.ResponseWriter, r *http.Request)
}
```

Anything with a `ServeHTTP` method can answer HTTP requests. `r` is the request that came in; `w` is where you write the reply.

A framework is a nicer layer on top of that interface. So the first design decision in GoTaurus is that **`App` implements `http.Handler`** ([app.go](../../app.go)):

```go
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// ...find the route, run middleware, handle errors
}
```

That one method means a GoTaurus app works anywhere Go expects a handler: with `http.ListenAndServe`, behind other middleware, in tests with `httptest`, and so on. We never lock users into our own server.

> **Laravel comparison:** in Laravel, `public/index.php` hands every request to the HTTP Kernel. `App.ServeHTTP` is our kernel.

## 2. The module and its files

```
gotaurus/
├── go.mod            the module: its name and minimum Go version
├── gotaurus.go       package docs and the core types
├── app.go            App: setup, ServeHTTP, Run, shutdown
├── router.go         Router: routes and groups
├── context.go        Context and Response
├── errors.go         HTTPError, Abort, the error handler
├── middleware/       built-in middleware (Logger, Recover)
├── examples/hello/   a runnable example app
└── *_test.go         tests, next to the code they test
```

`go.mod` starts with the **module path**:

```
module github.com/ibrarli/gotaurus

go 1.22
```

The module path is also the import path, and it matches the GitHub URL. That's how `go get github.com/ibrarli/gotaurus` knows where to download the code. `go 1.22` is the oldest Go version we support (we need 1.22 for the new router features below).

All the `.go` files in the root folder start with `package gotaurus`, so together they make one package. Users import it once and get everything: `gotaurus.New()`, `gotaurus.Context`, `gotaurus.Abort`.

> **Go rule:** names that start with a capital letter (`New`, `Context`) are **exported**, visible to users. Lowercase names (`chain`, `muxWriter`) are private to the package. That's how we keep internals hidden without any `private` keyword.

## 3. Routing

A router looks at the method and path of a request (`GET /users/42`) and picks the handler to run.

Since Go 1.22, the standard library's `http.ServeMux` understands methods and path parameters:

```go
mux.HandleFunc("GET /users/{id}", handler)
```

Older Go frameworks wrote their own routers because the old `ServeMux` couldn't do this. We don't need to: the standard one is well tested, fast, and already handles the hard parts, like choosing `/users/new` over `/users/{id}` and cleaning paths such as `/a/../users`. **Reusing well-tested standard code is a design choice**, not laziness: fewer bugs, and fewer things to maintain.

So `Router.Add` ([router.go](../../router.go)) turns our route into a ServeMux pattern and registers it:

```go
func (r *Router) Add(method, path string, h HandlerFunc, mw ...MiddlewareFunc) {
	full := joinPaths(r.prefix, path)                                // "/api" + "/users"
	handler := chain(h, append(slices.Clone(r.middleware), mw...))   // see section 6
	r.app.mux.HandleFunc(muxPattern(method, full), ...)              // "GET /api/users"
}
```

`Get`, `Post` and the others are one-line shortcuts that call `Add` with the method filled in.

### Two details worth knowing

**The root path trap.** In a ServeMux pattern, a path ending in `/` matches *everything under it*. So a plain `/` would catch every request, and users would never see a 404. `muxPattern` writes `/{$}` instead, which means "exactly `/`".

**Groups are just prefixes.** A `Router` holds a path prefix and a list of middleware:

```go
type Router struct {
	app        *App
	prefix     string
	middleware []MiddlewareFunc
}
```

`app.Group("/api")` returns a new `Router` with a longer prefix. When you add a route to it, the prefix is glued on the front. `joinPaths` makes sure the result is always clean: `"/api/" + "/users/"` becomes `"/api/users"`.

### Why `App` has `Get` without defining it

```go
type App struct {
	*Router
	// ...
}
```

This is **embedding**. Putting `*Router` in `App` without a field name means all of Router's methods (`Get`, `Post`, `Group`, ...) can be called on `App` directly. The app *is* the router for the root path. Go uses embedding instead of inheritance.

## 4. The Context

The standard handler signature hands you two separate things, `w` and `r`. Frameworks bundle them into one object with helpers. Ours is `Context` ([context.go](../../context.go)):

```go
type Context struct {
	Request  *http.Request
	Response *Response
	// ...
}
```

A new Context is made for every request, so handlers can store per-request data on it safely. Its helpers fall into three groups:

- **Reading input:** `Param`, `Query`, `QueryDefault`, `Header`, `Bind`
- **Sharing values:** `Set` and `Get`, so an auth middleware can store the user for the handler
- **Writing output:** `JSON`, `String`, `HTML`, `Blob`, `NoContent`, `Redirect`

Notice that `JSON` turns the value into bytes *before* writing anything:

```go
func (c *Context) JSON(code int, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err // nothing has been sent yet, so the error handler can still send a 500
	}
	return c.Blob(code, "application/json; charset=utf-8", data)
}
```

Once you write the status line to the client, you can't take it back. Doing the work that can fail first, then writing, avoids half-sent responses.

### The Response wrapper

`http.ResponseWriter` doesn't tell you what status you sent. A logger needs to know, so we wrap it:

```go
type Response struct {
	http.ResponseWriter
	Status    int   // what we sent
	Size      int64 // how many bytes
	Committed bool  // has the status line gone out?
}
```

`Response` embeds `http.ResponseWriter`, so it *is* a ResponseWriter, and overrides `WriteHeader` and `Write` to record what happens. This **wrapper pattern** is everywhere in Go.

### `Bind` and the body limit

`Bind` decodes JSON from the request body. It reads through `http.MaxBytesReader`, which stops after `App.BodyLimit` bytes. Without a limit, anyone could send a 10 GB body and fill your server's memory. Bind also turns every failure into a clear `400` or `413` error the handler can return as is.

## 5. Errors

In GoTaurus, handlers return an `error`:

```go
type HandlerFunc func(c *Context) error
```

The standard `http.HandlerFunc` returns nothing, so every handler has to write its own error responses, and it's easy to forget a `return` after writing one. With an `error` return:

- the handler stops with one line: `return gotaurus.Abort(404, "User not found.")`
- **one place** decides how errors look: the app's `ErrorHandler`
- middleware can see and react to errors

`Abort` ([errors.go](../../errors.go)) creates an `HTTPError`, which carries a status code and a message that is safe to show:

```go
type HTTPError struct {
	Code     int
	Message  string // shown to the client
	Internal error  // logged, never shown
}
```

`DefaultErrorHandler` has one important rule: **any error that isn't an `HTTPError` becomes a generic 500**. A database error might say `connection to 10.0.0.5 failed for user admin`, and that is information for you, not for an attacker. So it's logged and the client sees only `{"message":"Internal Server Error"}`.

It uses `errors.As`, which finds an `HTTPError` even when it's wrapped inside another error. That's the modern Go way to check error types.

## 6. Middleware

Middleware is code that runs around a handler: logging, auth, recovering from panics. In GoTaurus a middleware is a function that takes the next handler and returns a new one:

```go
type MiddlewareFunc func(next HandlerFunc) HandlerFunc
```

Here's the simplest useful middleware:

```go
func apiVersion(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
	return func(c *gotaurus.Context) error {
		c.SetHeader("X-API-Version", "1") // before
		err := next(c)                    // the rest of the chain
		// after: we could look at c.Response.Status here
		return err
	}
}
```

Think of it as an **onion**: each middleware is a layer around the handler. A request goes in through every layer and the response comes back out through them in reverse.

```
request → Logger → Recover → auth → handler
response ← Logger ← Recover ← auth ← handler
```

`chain` builds the onion by wrapping from the inside out, so the first middleware in the list ends up as the outermost layer:

```go
func chain(h HandlerFunc, mw []MiddlewareFunc) HandlerFunc {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}
```

**Performance detail:** route chains are built once, when the route is registered, not on every request. Global middleware is built once, on the first request.

### Recover and `defer`

`middleware.Recover` uses `defer` and `recover()`, Go's way to catch a panic:

```go
return func(c *gotaurus.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = gotaurus.Abort(500).WithInternal(...)
		}
	}()
	return next(c)
}
```

The deferred function runs as the function exits, even during a panic. Because the return value is **named** (`err error`), the deferred function can change it. That's how a panic becomes a normal 500 error.

### Why Logger calls `c.Error`

Logger wants to log the final status. But if the handler returns an error, nothing has been written yet, so the status is still unknown. So Logger sends the error response itself, with `c.Error(err)`, then logs. `c.Error` only works once per request, so the response is never written twice.

## 7. Catching the mux's 404 and 405

Here's the trickiest part of the foundation, in [app.go](../../app.go).

When no route matches, `http.ServeMux` writes its own plain-text reply: `404 page not found`. We want JSON, and we want the error to go through our `ErrorHandler` like any other.

The solution: give the mux a **fake ResponseWriter**, the `muxWriter`.

```go
func (a *App) dispatch(c *Context) error {
	w := &muxWriter{ctx: c}
	a.mux.ServeHTTP(w, c.Request)

	switch w.status {
	case http.StatusNotFound:
		return ErrNotFound
	case http.StatusMethodNotAllowed:
		c.Response.Header().Set("Allow", w.Header().Get("Allow")) // e.g. "GET, HEAD"
		return ErrMethodNotAllowed
	}
	return w.err // the error returned by the route's handler, if any
}
```

- When a route **matches**, the mux calls our route handler and passes it the muxWriter. The handler takes the Context out of it and writes to `c.Response`, the real response. The muxWriter itself stays empty.
- When **no route matches**, the mux writes its 404 or 405 to the muxWriter. The muxWriter holds that reply back, and `dispatch` returns `ErrNotFound` instead.

The result: one route lookup per request, and every error ends up in the same place.

## 8. Running the server

`app.Run(":8080")` is a few lines, but each one matters:

```go
srv := &http.Server{
	Handler:           a,
	ReadHeaderTimeout: 10 * time.Second,
	ReadTimeout:       30 * time.Second,
	WriteTimeout:      30 * time.Second,
	IdleTimeout:       120 * time.Second,
}
```

**Timeouts.** `http.ListenAndServe` has no timeouts at all. A client that opens a connection and sends one byte a minute can hold it open forever; enough of them and your server runs out of connections (a "Slowloris" attack). Timeouts close slow connections.

**Graceful shutdown.** When you deploy a new version, the old process gets a `SIGTERM` signal. If it stops instantly, requests in progress fail. Instead, Run:

1. listens for Ctrl+C and `SIGTERM` with `signal.NotifyContext`
2. runs the server in a **goroutine** (a lightweight thread), so it can wait for either a server error or a signal with `select`
3. on a signal, calls `srv.Shutdown`, which stops taking new connections and waits for open requests to finish, up to `ShutdownTimeout`

```go
select {
case err := <-errc:   // the server failed
	return err
case <-ctx.Done():    // a signal arrived
}
srv.Shutdown(shutdownCtx)
```

`select` waits on several channels at once and runs whichever case is ready first. It's one of Go's most useful tools.

## 9. Testing

Because `App` is an `http.Handler`, tests don't need a real server. `net/http/httptest` gives you a fake request and a recorder for the response:

```go
func TestNotFoundIsJSON(t *testing.T) {
	app := newApp()
	app.Get("/users", ...)

	req := httptest.NewRequest("GET", "/nope", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)

	// check rec.Code is 404 and rec.Body is {"message":"Not Found"}
}
```

Run all tests with the race detector, which catches bugs when goroutines share data:

```sh
go test -race ./...
```

Look through [app_test.go](../../app_test.go): every feature in this lesson has a test, and reading the tests is a quick way to see what the framework promises.

---

## 10. Your turn

The best way to learn is to add something yourself. Try these in order. Each one builds on what you read above.

### Exercise 1: `QueryInt` (easy)

Add a helper to [context.go](../../context.go) that reads a query parameter as a number:

```go
page := c.QueryInt("page", 1) // "?page=3" → 3; missing or "abc" → 1
```

Hint: `strconv.Atoi`. Then add a test to [app_test.go](../../app_test.go).

### Exercise 2: a `RequestID` middleware (medium)

Create `middleware/requestid.go`. It should:

1. use the request's `X-Request-ID` header if there is one, or else make a random ID
2. set the same `X-Request-ID` header on the response
3. store it with `c.Set("request_id", id)` so handlers can log it

Hint: for a random ID, `crypto/rand` and `encoding/hex` (`rand.Read` into 16 bytes, then `hex.EncodeToString`).

### Exercise 3: think about it (no code)

Why does `Run` use `net.Listen` first and then `srv.Serve(ln)`, instead of just `srv.ListenAndServe()`? Look at what happens when the port is already in use, and at `TestServeAndGracefulShutdown`.

When you're done, run `gofmt -l .`, `go vet ./...` and `go test -race ./...`, then open a pull request: your first contribution to GoTaurus.

---

**Next lesson:** [Configuration](02-configuration.md): `.env` files, so apps can read settings like Laravel's `config()` and `env()`.

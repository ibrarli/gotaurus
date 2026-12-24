package gotaurus_test

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/ibrarli/gotaurus"
)

// newApp returns an app whose logs are thrown away, to keep test output clean.
func newApp() *gotaurus.App {
	app := gotaurus.New()
	app.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	return app
}

// send makes a request to h and returns the recorded response.
func send(h http.Handler, method, target string, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, code int) {
	t.Helper()
	if rec.Code != code {
		t.Fatalf("status = %d, want %d (body: %q)", rec.Code, code, rec.Body.String())
	}
}

func wantBody(t *testing.T, rec *httptest.ResponseRecorder, body string) {
	t.Helper()
	if got := strings.TrimSpace(rec.Body.String()); got != body {
		t.Fatalf("body = %q, want %q", got, body)
	}
}

func TestJSONResponse(t *testing.T) {
	app := newApp()
	app.Get("/", func(c *gotaurus.Context) error {
		return c.JSON(http.StatusOK, gotaurus.Map{"message": "hi"})
	})

	rec := send(app, "GET", "/", "")
	wantStatus(t, rec, 200)
	wantBody(t, rec, `{"message":"hi"}`)
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestRootRouteMatchesOnlyRoot(t *testing.T) {
	app := newApp()
	app.Get("/", func(c *gotaurus.Context) error { return c.String(200, "home") })

	wantStatus(t, send(app, "GET", "/", ""), 200)
	wantStatus(t, send(app, "GET", "/anything", ""), 404)
}

func TestPathParamsAndPrecedence(t *testing.T) {
	app := newApp()
	app.Get("/users/{id}", func(c *gotaurus.Context) error { return c.String(200, "user "+c.Param("id")) })
	app.Get("/users/new", func(c *gotaurus.Context) error { return c.String(200, "new form") })
	app.Get("/files/{path...}", func(c *gotaurus.Context) error { return c.String(200, c.Param("path")) })

	wantBody(t, send(app, "GET", "/users/42", ""), "user 42")
	wantBody(t, send(app, "GET", "/users/new", ""), "new form")
	wantBody(t, send(app, "GET", "/files/docs/a/b.txt", ""), "docs/a/b.txt")
}

func TestQuery(t *testing.T) {
	app := newApp()
	app.Get("/search", func(c *gotaurus.Context) error {
		return c.String(200, c.Query("q")+"|"+c.QueryDefault("page", "1")+"|"+c.QueryDefault("sort", "new"))
	})

	wantBody(t, send(app, "GET", "/search?q=go&page=3", ""), "go|3|new")
}

func TestNotFoundIsJSON(t *testing.T) {
	app := newApp()
	app.Get("/users", func(c *gotaurus.Context) error { return c.String(200, "ok") })

	rec := send(app, "GET", "/nope", "")
	wantStatus(t, rec, 404)
	wantBody(t, rec, `{"message":"Not Found"}`)
}

func TestMethodNotAllowed(t *testing.T) {
	app := newApp()
	app.Get("/users", func(c *gotaurus.Context) error { return c.String(200, "ok") })

	rec := send(app, "POST", "/users", "")
	wantStatus(t, rec, 405)
	wantBody(t, rec, `{"message":"Method Not Allowed"}`)
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Fatalf("Allow = %q, want it to list GET", allow)
	}
}

func TestHeadRequestOnGetRoute(t *testing.T) {
	app := newApp()
	app.Get("/ping", func(c *gotaurus.Context) error { return c.String(200, "pong") })

	rec := send(app, "HEAD", "/ping", "")
	wantStatus(t, rec, 200)
}

func TestAbort(t *testing.T) {
	app := newApp()
	app.Get("/users/{id}", func(c *gotaurus.Context) error {
		return gotaurus.Abort(http.StatusNotFound, "User not found.")
	})

	rec := send(app, "GET", "/users/9", "")
	wantStatus(t, rec, 404)
	wantBody(t, rec, `{"message":"User not found."}`)
}

func TestInternalErrorsAreHidden(t *testing.T) {
	app := newApp()
	app.Get("/", func(c *gotaurus.Context) error {
		return errors.New("db password is hunter2")
	})

	rec := send(app, "GET", "/", "")
	wantStatus(t, rec, 500)
	wantBody(t, rec, `{"message":"Internal Server Error"}`)
}

func TestCustomErrorHandler(t *testing.T) {
	app := newApp()
	app.ErrorHandler = func(c *gotaurus.Context, err error) {
		_ = c.String(http.StatusTeapot, "custom: "+err.Error())
	}
	app.Get("/", func(c *gotaurus.Context) error { return gotaurus.Abort(400, "bad") })

	rec := send(app, "GET", "/", "")
	wantStatus(t, rec, 418)
	wantBody(t, rec, "custom: 400 bad")
}

func TestMiddlewareOrder(t *testing.T) {
	var order []string
	mark := func(name string) gotaurus.MiddlewareFunc {
		return func(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
			return func(c *gotaurus.Context) error {
				order = append(order, name)
				return next(c)
			}
		}
	}

	app := newApp()
	app.Use(mark("global"))
	api := app.Group("/api", mark("group"))
	v1 := api.Group("/v1", mark("subgroup"))
	v1.Get("/users", func(c *gotaurus.Context) error {
		order = append(order, "handler")
		return c.NoContent(204)
	}, mark("route"))

	wantStatus(t, send(app, "GET", "/api/v1/users", ""), 204)
	want := []string{"global", "group", "subgroup", "route", "handler"}
	if !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestGlobalMiddlewareRunsOnNotFound(t *testing.T) {
	ran := false
	app := newApp()
	app.Use(func(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
		return func(c *gotaurus.Context) error {
			ran = true
			return next(c)
		}
	})

	wantStatus(t, send(app, "GET", "/missing", ""), 404)
	if !ran {
		t.Fatal("global middleware did not run for a 404")
	}
}

func TestMiddlewareCanStopTheRequest(t *testing.T) {
	auth := func(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
		return func(c *gotaurus.Context) error {
			if c.Header("Authorization") == "" {
				return gotaurus.Abort(http.StatusUnauthorized)
			}
			return next(c)
		}
	}

	app := newApp()
	admin := app.Group("/admin", auth)
	admin.Get("/", func(c *gotaurus.Context) error { return c.String(200, "secret") })

	rec := send(app, "GET", "/admin", "")
	wantStatus(t, rec, 401)
	wantBody(t, rec, `{"message":"Unauthorized"}`)
}

func TestGroupPaths(t *testing.T) {
	app := newApp()
	ok := func(c *gotaurus.Context) error { return c.String(200, c.Request.URL.Path) }
	api := app.Group("/api/")
	api.Get("/", ok)
	api.Get("users/", ok)

	wantStatus(t, send(app, "GET", "/api", ""), 200)
	wantStatus(t, send(app, "GET", "/api/users", ""), 200)
}

func TestMatchAndAny(t *testing.T) {
	app := newApp()
	app.Match([]string{"GET", "post"}, "/form", func(c *gotaurus.Context) error { return c.String(200, c.Request.Method) })
	app.Any("/webhook", func(c *gotaurus.Context) error { return c.String(200, c.Request.Method) })

	wantBody(t, send(app, "POST", "/form", ""), "POST")
	wantStatus(t, send(app, "PUT", "/form", ""), 405)
	wantBody(t, send(app, "DELETE", "/webhook", ""), "DELETE")
}

func TestRoutes(t *testing.T) {
	app := newApp()
	noop := func(c *gotaurus.Context) error { return nil }
	app.Get("/", noop)
	app.Group("/api").Post("/users", noop)
	app.Any("/hook", noop)

	want := []gotaurus.RouteInfo{
		{Method: "GET", Path: "/"},
		{Method: "POST", Path: "/api/users"},
		{Method: "ANY", Path: "/hook"},
	}
	if got := app.Routes(); !slices.Equal(got, want) {
		t.Fatalf("Routes() = %v, want %v", got, want)
	}
}

func TestDuplicateRoutePanics(t *testing.T) {
	app := newApp()
	noop := func(c *gotaurus.Context) error { return nil }
	app.Get("/users", noop)

	defer func() {
		if recover() == nil {
			t.Fatal("registering GET /users twice did not panic")
		}
	}()
	app.Get("/users/", noop)
}

func TestBind(t *testing.T) {
	type input struct {
		Name string `json:"name"`
	}
	app := newApp()
	app.BodyLimit = 32
	app.Post("/users", func(c *gotaurus.Context) error {
		var in input
		if err := c.Bind(&in); err != nil {
			return err
		}
		return c.JSON(201, in)
	})

	tests := []struct {
		name, body string
		code       int
		message    string
	}{
		{"valid", `{"name":"Ada"}`, 201, ""},
		{"empty", ``, 400, "The request body is empty."},
		{"broken", `{"name":`, 400, "The request body is not valid JSON."},
		{"wrong type", `{"name":42}`, 400, "The request body is not valid JSON."},
		{"too large", `{"name":"` + strings.Repeat("a", 64) + `"}`, 413, "The request body is too large."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := send(app, "POST", "/users", tt.body)
			wantStatus(t, rec, tt.code)
			if tt.message == "" {
				return
			}
			var got struct{ Message string }
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Message != tt.message {
				t.Fatalf("message = %q, want %q", got.Message, tt.message)
			}
		})
	}
}

func TestSetAndGet(t *testing.T) {
	app := newApp()
	app.Use(func(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
		return func(c *gotaurus.Context) error {
			c.Set("user", "ada")
			return next(c)
		}
	})
	app.Get("/me", func(c *gotaurus.Context) error {
		name, _ := c.Get("user").(string)
		return c.String(200, name)
	})

	wantBody(t, send(app, "GET", "/me", ""), "ada")
}

func TestRedirectAndNoContent(t *testing.T) {
	app := newApp()
	app.Get("/old", func(c *gotaurus.Context) error { return c.Redirect(http.StatusMovedPermanently, "/new") })
	app.Delete("/users/{id}", func(c *gotaurus.Context) error { return c.NoContent(http.StatusNoContent) })

	rec := send(app, "GET", "/old", "")
	wantStatus(t, rec, 301)
	if loc := rec.Header().Get("Location"); loc != "/new" {
		t.Fatalf("Location = %q, want /new", loc)
	}
	wantStatus(t, send(app, "DELETE", "/users/1", ""), 204)
}

func TestUncleanPathRedirects(t *testing.T) {
	app := newApp()
	app.Get("/users", func(c *gotaurus.Context) error { return c.String(200, "ok") })

	// The status is 301 or 307 depending on the Go version.
	rec := send(app, "GET", "/a/../users", "")
	if rec.Code < 300 || rec.Code > 399 {
		t.Fatalf("status = %d, want a redirect", rec.Code)
	}
	if loc := rec.Header().Get("Location"); loc != "/users" {
		t.Fatalf("Location = %q, want /users", loc)
	}
}

func TestDebugShowsTheCause(t *testing.T) {
	app := newApp()
	app.Debug = true
	app.Get("/db", func(c *gotaurus.Context) error { return errors.New("connection refused") })
	app.Get("/bind", func(c *gotaurus.Context) error {
		return gotaurus.Abort(400, "Bad input.").WithInternal(errors.New("unexpected EOF"))
	})
	app.Get("/missing", func(c *gotaurus.Context) error { return gotaurus.Abort(404) })

	wantBody(t, send(app, "GET", "/db", ""), `{"error":"connection refused","message":"Internal Server Error"}`)
	wantBody(t, send(app, "GET", "/bind", ""), `{"error":"unexpected EOF","message":"Bad input."}`)
	// An Abort with no cause has nothing extra to show.
	wantBody(t, send(app, "GET", "/missing", ""), `{"message":"Not Found"}`)
}

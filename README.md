<p align="center">
  <img src="assets/banner.svg" alt="GoTaurus: an elegant, Laravel-inspired web framework for Go" width="100%">
</p>

<p align="center">
  <a href="https://github.com/ibrarli/gotaurus/actions/workflows/ci.yml"><img src="https://github.com/ibrarli/gotaurus/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://pkg.go.dev/github.com/ibrarli/gotaurus"><img src="https://pkg.go.dev/badge/github.com/ibrarli/gotaurus.svg" alt="Go Reference"></a>
  <img src="https://img.shields.io/badge/go-1.22%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.22+">
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License"></a>
</p>

**GoTaurus** is a web framework for Go that aims to feel like Laravel: readable routes, clear errors, and helpers for the everyday work of building web apps and APIs. It's built on Go's standard `net/http` and has **no third-party dependencies**.

> [!NOTE]
> GoTaurus is in early development (v0.1). The core (routing, middleware, requests, responses and errors) works and is tested, but the API may still change before v1.0. Ideas and contributions are very welcome.

## Why GoTaurus?

- **Feels familiar.** If you know Laravel or Express, you can read a GoTaurus app on day one.
- **Standard Go underneath.** An app is an `http.Handler`, so it works with any Go server, test tool or middleware.
- **Errors you return, not errors you forget.** Handlers return `error`; one place turns errors into clean JSON responses.
- **Safe by default.** Server timeouts, graceful shutdown, a request body size limit, and internal errors that never leak to clients.
- **Small enough to learn from.** The core is small and commented line by line, and there's a [step-by-step guide](docs/learn) to how it's built.

## Install

GoTaurus needs Go 1.22 or newer.

```sh
go get github.com/ibrarli/gotaurus@latest
```

## Quick start

```go
package main

import (
	"log"
	"net/http"

	"github.com/ibrarli/gotaurus"
	"github.com/ibrarli/gotaurus/middleware"
)

func main() {
	app := gotaurus.New()
	app.Use(middleware.Logger(), middleware.Recover())

	app.Get("/", func(c *gotaurus.Context) error {
		return c.JSON(http.StatusOK, gotaurus.Map{"message": "Hello, GoTaurus!"})
	})

	app.Get("/hello/{name}", func(c *gotaurus.Context) error {
		return c.String(http.StatusOK, "Hello, "+c.Param("name")+"!")
	})

	if err := app.Run(":8080"); err != nil {
		log.Fatal(err)
	}
}
```

```sh
go run .
curl localhost:8080/hello/Ada   # Hello, Ada!
```

A longer example, with groups, JSON input and errors, is in [examples/hello](examples/hello/main.go). Run it with `go run ./examples/hello`.

## Routing

```go
app.Get("/users", listUsers)
app.Post("/users", createUser)
app.Put("/users/{id}", updateUser)
app.Patch("/users/{id}", patchUser)
app.Delete("/users/{id}", deleteUser)

app.Match([]string{"GET", "POST"}, "/contact", contact)
app.Any("/webhook", webhook)
```

| Pattern | Matches | Read it with |
|---|---|---|
| `/users` | `/users` only | — |
| `/users/{id}` | `/users/42` | `c.Param("id")` → `"42"` |
| `/files/{path...}` | `/files/a/b.txt` | `c.Param("path")` → `"a/b.txt"` |

- A literal segment beats a parameter, so `/users/new` and `/users/{id}` can live side by side.
- `GET` routes answer `HEAD` requests too.
- A request for a path that exists but with the wrong method gets `405 Method Not Allowed` with an `Allow` header.
- `app.Routes()` lists every route, handy for debugging.

### Route groups

Groups share a path prefix and middleware, like Laravel's `Route::prefix()->middleware()`.

```go
api := app.Group("/api", requireToken)

api.Get("/users", listUsers)       // GET /api/users

v1 := api.Group("/v1")
v1.Get("/stats", stats)            // GET /api/v1/stats, also runs requireToken
```

## Requests and responses

Every handler gets a `*gotaurus.Context` and returns an `error`.

```go
app.Post("/users", func(c *gotaurus.Context) error {
	var input struct {
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if err := c.Bind(&input); err != nil {
		return err // 400 for bad JSON, 413 for a body that's too large, 422 for failed rules
	}
	return c.JSON(http.StatusCreated, input)
})
```

| Read the request | Send the response |
|---|---|
| `c.Param("id")`: a path parameter | `c.JSON(code, value)` |
| `c.Query("page")`: a query string value | `c.String(code, text)` |
| `c.QueryDefault("page", "1")`: with a fallback | `c.HTML(code, html)` |
| `c.Header("Authorization")`: a request header | `c.Blob(code, contentType, bytes)` |
| `c.Bind(&input)`: decode a JSON body | `c.NoContent(204)` |
| `c.Context()`: the request's `context.Context` | `c.Redirect(302, "/login")` |
| `c.Get("user")`: a value set by middleware | `c.SetHeader("X-Total", "42")` |

`c.Request` and `c.Response` give you the underlying `*http.Request` and `http.ResponseWriter` when you need them.

## Validation

Write Laravel-style rules in a `validate` tag. `c.Bind` checks them after decoding the JSON:

```go
type CreateUser struct {
	Name  string `json:"name" validate:"required|min:2|max:100"`
	Email string `json:"email" validate:"required|email"`
	Age   *int   `json:"age" validate:"min:18"`
	Role  string `json:"role" validate:"in:admin,editor,viewer"`
}

app.Post("/users", func(c *gotaurus.Context) error {
	var input CreateUser
	if err := c.Bind(&input); err != nil {
		return err
	}
	// input is valid here
})
```

When a rule fails, the client gets `422 Unprocessable Entity` in the same shape Laravel uses, so front-end form libraries that understand Laravel work unchanged:

```json
{
  "message": "The name field is required. (and 1 more error)",
  "errors": {
    "name": ["The name field is required."],
    "email": ["The email field must be a valid email address."]
  }
}
```

| Rule | Passes when the value is |
|---|---|
| `required` | present and not empty |
| `email` | a valid email address |
| `url` | a valid `http` or `https` URL |
| `min:n` | at least `n`: characters for text, items for lists, the value for numbers |
| `max:n` | at most `n`, measured the same way |
| `between:a,b` | from `a` to `b`, measured the same way |
| `in:a,b,c` | one of the listed values |
| `alpha` | letters only |
| `alpha_num` | letters and numbers only |
| `alpha_dash` | letters, numbers, dashes and underscores only |

- **Optional fields:** a field without `required` is only checked when it has a value, so `validate:"email"` allows an empty email.
- **Zero values:** Go can't tell a missing number from `0`, so `required` rejects `0` and `false`. When `0` is a valid answer, use a pointer such as `*int`: `required` then means "was sent".
- **Nested data:** nested structs and lists of structs are checked too, with keys like `address.city` and `items.0.name`.
- **Checks that need a database**, such as "email already taken", can't be tags. Return the same error type, and the client gets the same 422:

  ```go
  return validate.Errors{{Field: "email", Rule: "unique", Message: "The email has already been taken."}}
  ```

- **Outside a request**, call `validate.Struct(&value)` directly.

A typo in a rule, such as `validate:"emial"`, is a bug in your code, not in the user's input. It's reported as a 500, with the rule and field named in the log.

## Errors

Return an error from a handler and GoTaurus turns it into a response. `gotaurus.Abort` works like Laravel's `abort()`:

```go
user, err := findUser(c.Param("id"))
if err != nil {
	return err // logged, client sees 500 {"message":"Internal Server Error"}
}
if user == nil {
	return gotaurus.Abort(http.StatusNotFound, "User not found.")
}
```

```json
{"message": "User not found."}
```

- An error made with `Abort` sends its status and message.
- Any other error sends a generic 500. The real error is logged and never shown to the client, because it may contain private details.
- Unknown routes go through the same path, so 404s are JSON too.
- While developing, set `app.Debug = true` to add the real cause to the response, like Laravel's `APP_DEBUG`. Keep it off in production.

To change the format, set your own handler:

```go
app.ErrorHandler = func(c *gotaurus.Context, err error) {
	// render an HTML error page, report to an error tracker, ...
	gotaurus.DefaultErrorHandler(c, err)
}
```

## Middleware

A middleware wraps the next handler. It can run code before and after it, or stop the request.

```go
func requireToken(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
	return func(c *gotaurus.Context) error {
		if c.Header("Authorization") == "" {
			return gotaurus.Abort(http.StatusUnauthorized)
		}
		return next(c)
	}
}
```

| Where you add it | Runs for |
|---|---|
| `app.Use(mw)` | every request, including 404s |
| `app.Group("/admin", mw)` | routes in the group |
| `app.Get("/x", h, mw)` | that route only |

Middleware runs in that order: global, then group, then route.

Built in, from `github.com/ibrarli/gotaurus/middleware`:

- `middleware.Logger()` logs each request's method, path, status, size and duration.
- `middleware.Recover()` turns a panic into a 500, so one bad request can't crash the server.

Add them as `app.Use(middleware.Logger(), middleware.Recover())`, with Logger first so it also logs the 500s that Recover sends.

## Configuration

The `config` package reads settings from environment variables and `.env` files, like Laravel's `env()` and `config()`.

```dotenv
# .env (keep it out of git; commit a .env.example instead)
APP_NAME="My App"
APP_ENV=local
APP_DEBUG=true
APP_PORT=8080
DATABASE_URL="postgres://localhost:5432/myapp"
```

Describe your settings as a struct. Each field names its variable, with an optional default or `required`:

```go
import "github.com/ibrarli/gotaurus/config"

type Config struct {
	Name    string        `env:"APP_NAME" default:"My App"`
	Debug   bool          `env:"APP_DEBUG"`
	Port    int           `env:"APP_PORT" default:"8080"`
	Timeout time.Duration `env:"APP_TIMEOUT" default:"30s"`

	Database struct {
		URL string `env:"DATABASE_URL,required"`
	}
}

func main() {
	if err := config.LoadEnv(); err != nil { // reads .env, if there is one
		log.Fatal(err)
	}
	var cfg Config
	if err := config.Load(&cfg); err != nil {
		log.Fatal(err)
	}

	app := gotaurus.New()
	app.Debug = cfg.Debug
	// ...
	if err := app.Run(fmt.Sprintf(":%d", cfg.Port)); err != nil {
		log.Fatal(err)
	}
}
```

- **The real environment wins.** Variables set by your shell, Docker or hosting platform are never overwritten by a file, so production settings stay in control.
- **Several files:** `config.LoadEnv(".env.local", ".env")`. The first file to set a variable wins.
- **Typed and checked.** Fields can be strings, booleans, numbers, durations (`30s`), `[]byte` or comma-separated lists. If anything is missing or invalid, `Load` lists every problem at once and your app stops before it serves a single request:

  ```
  config: APP_PORT: "eighty" is not a valid int
  config: DATABASE_URL is required
  ```

- **One quick value:** `config.Env("APP_NAME", "My App")` returns a variable or a fallback.

In `.env` files, `#` starts a comment, double quotes allow escapes such as `\n`, single quotes keep text exactly as written, and `${NAME}` inserts another variable: `DB_URL="postgres://${DB_HOST}:5432/app"`.

## Running in production

`app.Run(":8080")` starts a server with sensible timeouts and shuts down gracefully on Ctrl+C or `SIGTERM`: it stops taking new connections and waits up to `app.ShutdownTimeout` (10 seconds by default) for requests in progress.

| Setting | Default | What it does |
|---|---|---|
| `app.BodyLimit` | 4 MB | Largest JSON body `c.Bind` reads |
| `app.ShutdownTimeout` | 10s | How long shutdown waits for open requests |
| `app.Logger` | `slog.Default()` | Logger for the app and built-in middleware |
| `app.HideBanner` | `false` | Hide the startup banner |
| `app.Debug` | `false` | Show the real cause of errors in responses (development only) |

Need full control, for example TLS or your own timeouts? An app is an `http.Handler`, so pass it to your own server:

```go
srv := &http.Server{Addr: ":8443", Handler: app}
log.Fatal(srv.ListenAndServeTLS("cert.pem", "key.pem"))
```

## Roadmap

GoTaurus grows one step at a time. Each step adds a feature Laravel developers expect, in a way that feels natural in Go.

- [x] **Foundation.** Routing, groups, middleware, context, JSON, errors, graceful shutdown
- [x] **Configuration.** `.env` files, typed settings, debug mode
- [x] **Validation.** Laravel-style rules in struct tags, 422 responses in Laravel's shape
- [ ] Database: query builder and models
- [ ] Migrations and seeders
- [ ] `taurus` CLI, like Artisan: new projects, generators, `routes` list
- [ ] Views and templates
- [ ] Sessions, cookies and authentication
- [ ] CORS, rate limiting, CSRF and more middleware
- [ ] Queues and background jobs
- [ ] Mail and notifications
- [ ] Cache

Have an idea? [Open an issue](https://github.com/ibrarli/gotaurus/issues).

## Learn how it's built

GoTaurus is also a learning project. The [docs/learn](docs/learn) folder walks through how each part of the framework works and why it's designed that way, starting with [Lesson 1: The foundation](docs/learn/01-foundation.md). If you've ever wondered what's inside a web framework, start there.

1. [The foundation](docs/learn/01-foundation.md): `http.Handler`, routing, middleware, errors, graceful shutdown
2. [Configuration](docs/learn/02-configuration.md): `.env` files, reflection and struct tags, debug mode
3. [Validation](docs/learn/03-validation.md): a rule engine, Go's zero values, caching and benchmarks

## Contributing

Contributions of every size are welcome: bug reports, docs fixes, tests and features. Read [CONTRIBUTING.md](CONTRIBUTING.md) to get started. To report a security problem, follow [SECURITY.md](SECURITY.md) instead of opening a public issue.

## License

GoTaurus is open source under the [MIT License](LICENSE).

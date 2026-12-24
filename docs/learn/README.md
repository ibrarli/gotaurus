# Learn how GoTaurus is built

These lessons explain how GoTaurus works inside, one feature at a time. Each lesson matches a step in the framework's growth and points at the real code, so you can read along in the repository.

You'll get the most out of them if you know basic Go: variables, functions, structs and interfaces. If you're new to Go, do the [Tour of Go](https://go.dev/tour/) first; it takes an afternoon.

| Lesson | What you'll learn |
|---|---|
| [1. The foundation](01-foundation.md) | `http.Handler`, routing, the Context, errors, middleware, graceful shutdown and testing |
| [2. Configuration](02-configuration.md) | `.env` files, a small parser, reflection and struct tags, and debug mode |
| [3. Validation](03-validation.md) | A rule engine, Go's zero values, the nil interface trap, caching and benchmarks |
| 4. Database *(coming next)* | Connecting to a database and a query builder |

Each lesson ends with exercises. Solving them is a great way to make your first contribution to GoTaurus.

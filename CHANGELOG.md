# Changelog

Notable changes to GoTaurus are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added

- `App` with `New`, `Run` and graceful shutdown on Ctrl+C or `SIGTERM`.
- Routing on Go's `http.ServeMux` patterns: path parameters, wildcards, `Get`, `Post`, `Put`, `Patch`, `Delete`, `Options`, `Any` and `Match`.
- Route groups with shared prefixes and middleware.
- Global, group and route middleware.
- `Context` with helpers for path parameters, query strings, headers, JSON binding, per-request values and responses.
- `Abort` and `HTTPError` for HTTP errors, and a JSON `DefaultErrorHandler` that hides internal errors.
- JSON 404 and 405 responses, with an `Allow` header on 405.
- `middleware.Logger` and `middleware.Recover`.
- `config` package: `LoadEnv` reads `.env` files, `Load` fills a settings struct from `env` and `default` struct tags, and `Env` reads one variable with a fallback.
- `App.Debug`, which adds the real cause of an error to error responses while developing.

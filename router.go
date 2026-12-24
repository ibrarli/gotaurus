package gotaurus

import (
	"net/http"
	"slices"
	"strings"
)

// Router registers routes under a path prefix, with middleware that applies
// to those routes. The App is the Router for the root path; Group creates a
// Router for a sub-path.
//
// Paths use the standard library's pattern syntax:
//
//	"/users"            exact path
//	"/users/{id}"       one segment, read with c.Param("id")
//	"/files/{path...}"  the rest of the path, read with c.Param("path")
//
// A literal segment wins over a parameter, so "/users/new" and
// "/users/{id}" can both be registered. Trailing slashes are ignored:
// "/users/" registers "/users". Registering the same method and path twice
// panics.
type Router struct {
	app        *App
	prefix     string
	middleware []MiddlewareFunc
}

// RouteInfo describes a registered route.
type RouteInfo struct {
	Method string // "GET", "POST", ... or "ANY"
	Path   string // the full path, including any group prefix
}

// Use adds middleware to the routes registered on this router after the
// call, and to groups created from it after the call.
func (r *Router) Use(mw ...MiddlewareFunc) {
	r.middleware = append(r.middleware, mw...)
}

// Group creates a router for routes under prefix. The group's middleware
// runs after the parent router's middleware and before the route's own.
//
//	api := app.Group("/api", auth)
//	api.Get("/users", listUsers) // GET /api/users, runs auth first
func (r *Router) Group(prefix string, mw ...MiddlewareFunc) *Router {
	return &Router{
		app:        r.app,
		prefix:     joinPaths(r.prefix, prefix),
		middleware: append(slices.Clone(r.middleware), mw...),
	}
}

// Get registers a route for GET requests. It also answers HEAD requests,
// with the body left out.
func (r *Router) Get(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add(http.MethodGet, path, h, mw...)
}

// Post registers a route for POST requests.
func (r *Router) Post(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add(http.MethodPost, path, h, mw...)
}

// Put registers a route for PUT requests.
func (r *Router) Put(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add(http.MethodPut, path, h, mw...)
}

// Patch registers a route for PATCH requests.
func (r *Router) Patch(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add(http.MethodPatch, path, h, mw...)
}

// Delete registers a route for DELETE requests.
func (r *Router) Delete(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add(http.MethodDelete, path, h, mw...)
}

// Options registers a route for OPTIONS requests.
func (r *Router) Options(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add(http.MethodOptions, path, h, mw...)
}

// Any registers a route for every HTTP method.
func (r *Router) Any(path string, h HandlerFunc, mw ...MiddlewareFunc) {
	r.Add("", path, h, mw...)
}

// Match registers a route for each of the given methods.
//
//	app.Match([]string{"GET", "POST"}, "/contact", contact)
func (r *Router) Match(methods []string, path string, h HandlerFunc, mw ...MiddlewareFunc) {
	for _, m := range methods {
		r.Add(m, path, h, mw...)
	}
}

// Add registers a route for method and path. An empty method matches every
// method. Middleware passed here runs after the router's own middleware.
func (r *Router) Add(method, path string, h HandlerFunc, mw ...MiddlewareFunc) {
	if h == nil {
		panic("gotaurus: nil handler for " + method + " " + path)
	}
	method = strings.ToUpper(method)
	full := joinPaths(r.prefix, path)

	// The middleware chain is built once, here, not on every request.
	handler := chain(h, append(slices.Clone(r.middleware), mw...))

	r.app.mux.HandleFunc(muxPattern(method, full), func(w http.ResponseWriter, _ *http.Request) {
		// dispatch always passes a *muxWriter, which carries the Context.
		mx := w.(*muxWriter)
		mx.err = handler(mx.ctx)
	})

	info := RouteInfo{Method: method, Path: full}
	if method == "" {
		info.Method = "ANY"
	}
	r.app.routes = append(r.app.routes, info)
}

// joinPaths joins a group prefix and a route path into one clean path that
// starts with "/" and has no trailing slash, except for the root path "/".
func joinPaths(prefix, path string) string {
	full := strings.TrimRight(prefix, "/") + "/" + strings.Trim(path, "/")
	if full != "/" {
		full = strings.TrimRight(full, "/")
	}
	return full
}

// muxPattern turns a method and path into an http.ServeMux pattern.
//
// In a ServeMux pattern, a path ending in "/" matches everything under it,
// so a plain "/" would catch every request. "{$}" makes it match "/" only.
func muxPattern(method, path string) string {
	if path == "/" {
		path = "/{$}"
	}
	if method == "" {
		return path
	}
	return method + " " + path
}

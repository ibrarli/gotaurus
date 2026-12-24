// Package gotaurus is an elegant, Laravel-inspired web framework for Go.
//
// GoTaurus is built on the standard library's net/http package and has no
// third-party dependencies. A minimal app looks like this:
//
//	app := gotaurus.New()
//
//	app.Get("/", func(c *gotaurus.Context) error {
//		return c.JSON(http.StatusOK, gotaurus.Map{"message": "Hello, GoTaurus!"})
//	})
//
//	if err := app.Run(":8080"); err != nil {
//		log.Fatal(err)
//	}
package gotaurus

// Version is the current version of GoTaurus.
const Version = "0.1.0"

// HandlerFunc handles one request. Return an error to stop and let the
// app's ErrorHandler write the response, for example:
//
//	return gotaurus.Abort(http.StatusNotFound, "User not found")
type HandlerFunc func(c *Context) error

// MiddlewareFunc wraps a handler to run code before and after it. Call next
// to continue to the next middleware or the route's handler; return without
// calling it to stop the request early.
type MiddlewareFunc func(next HandlerFunc) HandlerFunc

// Map is a shortcut for map[string]any, handy for JSON responses.
type Map map[string]any

// chain wraps h in mw so that mw[0] runs first (outermost) and h runs last.
func chain(h HandlerFunc, mw []MiddlewareFunc) HandlerFunc {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

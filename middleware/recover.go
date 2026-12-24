package middleware

import (
	"fmt"
	"net/http"
	"runtime/debug"

	"github.com/ibrarli/gotaurus"
)

// Recover turns a panic in a later middleware or handler into a 500 error,
// so one bad request can't take the whole server down. The panic and its
// stack trace are logged by the app's ErrorHandler; the client only sees
// "Internal Server Error".
func Recover() gotaurus.MiddlewareFunc {
	return func(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
		return func(c *gotaurus.Context) (err error) {
			defer func() {
				r := recover()
				if r == nil {
					return
				}
				// http.ErrAbortHandler is net/http's signal to drop the
				// connection on purpose. Let it through.
				if r == http.ErrAbortHandler {
					panic(r)
				}
				err = gotaurus.Abort(http.StatusInternalServerError).
					WithInternal(fmt.Errorf("panic: %v\n%s", r, debug.Stack()))
			}()
			return next(c)
		}
	}
}

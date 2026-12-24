package middleware

import (
	"time"

	"github.com/ibrarli/gotaurus"
)

// Logger logs one line per request with its method, path, status, size and
// how long it took, using the app's Logger:
//
//	INFO request method=GET path=/users/1 status=200 bytes=27 duration=81µs
func Logger() gotaurus.MiddlewareFunc {
	return func(next gotaurus.HandlerFunc) gotaurus.HandlerFunc {
		return func(c *gotaurus.Context) error {
			start := time.Now()

			err := next(c)
			if err != nil {
				// Send the error response now, so the status logged below
				// is the one the client gets.
				c.Error(err)
			}

			c.App().Logger.Info("request",
				"method", c.Request.Method,
				"path", c.Request.URL.Path,
				"status", c.Response.Status,
				"bytes", c.Response.Size,
				"duration", time.Since(start),
			)
			return err
		}
	}
}

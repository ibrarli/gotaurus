package gotaurus

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/ibrarli/gotaurus/validate"
)

// HTTPError is an error that carries an HTTP status code and a message that
// is safe to show to the client. Create one with Abort.
type HTTPError struct {
	// Code is the HTTP status code, such as 404.
	Code int

	// Message is sent to the client.
	Message string

	// Internal is the underlying cause. It is logged but never sent to the
	// client.
	Internal error
}

// Abort creates an HTTPError, like Laravel's abort() helper. Return it from a
// handler to stop and send that status. The message defaults to the standard
// status text, such as "Not Found".
//
//	return gotaurus.Abort(http.StatusNotFound, "User not found")
func Abort(code int, message ...string) *HTTPError {
	msg := http.StatusText(code)
	if len(message) > 0 {
		msg = message[0]
	}
	return &HTTPError{Code: code, Message: msg}
}

// WithInternal returns a copy of the error with err attached as its
// internal cause.
func (e *HTTPError) WithInternal(err error) *HTTPError {
	cp := *e
	cp.Internal = err
	return &cp
}

// Error implements the error interface.
func (e *HTTPError) Error() string {
	if e.Internal != nil {
		return fmt.Sprintf("%d %s: %v", e.Code, e.Message, e.Internal)
	}
	return fmt.Sprintf("%d %s", e.Code, e.Message)
}

// Unwrap returns the internal cause, for errors.Is and errors.As.
func (e *HTTPError) Unwrap() error { return e.Internal }

// Errors returned by the router when no route matches.
var (
	ErrNotFound         = Abort(http.StatusNotFound)
	ErrMethodNotAllowed = Abort(http.StatusMethodNotAllowed)
)

// ErrorHandler writes the response for an error returned by a handler.
// Set App.ErrorHandler to replace the default.
type ErrorHandler func(c *Context, err error)

// DefaultErrorHandler sends errors as JSON in the same shape Laravel uses:
//
//	{"message": "Not Found"}
//
// An *HTTPError sends its own code and message. Any other error is a bug or
// an outage, so it sends 500 with a generic message: the real error is
// logged, never shown, because it may contain private details.
//
// When App.Debug is on, the response also carries the real cause, to help
// while developing:
//
//	{"message": "Internal Server Error", "error": "dial tcp 127.0.0.1:5432: connection refused"}
//
// validate.Errors, from Context.Bind or returned by a handler, sends 422
// Unprocessable Entity with every field's messages, also like Laravel:
//
//	{"message": "The email field is required. (and 1 more error)",
//	 "errors": {"email": ["The email field is required."], "name": ["..."]}}
func DefaultErrorHandler(c *Context, err error) {
	var invalid validate.Errors
	if errors.As(err, &invalid) {
		if c.Request.Method == http.MethodHead {
			_ = c.NoContent(http.StatusUnprocessableEntity)
			return
		}
		_ = c.JSON(http.StatusUnprocessableEntity, Map{"message": invalid.Error(), "errors": invalid.Map()})
		return
	}

	code := http.StatusInternalServerError
	message := http.StatusText(code)
	cause := err

	var he *HTTPError
	if errors.As(err, &he) {
		code, message, cause = he.Code, he.Message, he.Internal
	}

	if code >= http.StatusInternalServerError {
		c.App().Logger.Error("gotaurus: request failed",
			"method", c.Request.Method, "path", c.Request.URL.Path,
			"status", code, "error", err)
	}

	if c.Request.Method == http.MethodHead {
		_ = c.NoContent(code)
		return
	}

	body := Map{"message": message}
	if c.App().Debug && cause != nil {
		body["error"] = cause.Error()
	}
	_ = c.JSON(code, body)
}

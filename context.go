package gotaurus

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"reflect"

	"github.com/ibrarli/gotaurus/validate"
)

// Context carries one request and its response through middleware and the
// route's handler. A new Context is made for every request; don't keep it
// after the handler returns.
type Context struct {
	// Request is the incoming HTTP request.
	Request *http.Request

	// Response writes the reply and remembers its status and size.
	Response *Response

	app        *App
	query      url.Values
	store      map[string]any
	errHandled bool
}

func newContext(app *App, w http.ResponseWriter, r *http.Request) *Context {
	return &Context{
		Request:  r,
		Response: &Response{ResponseWriter: w, Status: http.StatusOK},
		app:      app,
	}
}

// App returns the application serving the request.
func (c *Context) App() *App { return c.app }

// Context returns the request's context.Context. It is cancelled when the
// client disconnects; pass it to database calls and outgoing requests.
func (c *Context) Context() context.Context { return c.Request.Context() }

// ---- Request input ----

// Param returns the value of a path parameter, such as "id" in
// "/users/{id}". It returns "" if the route has no such parameter.
func (c *Context) Param(name string) string {
	return c.Request.PathValue(name)
}

// Query returns the first value of a query string parameter, such as
// "page" in "/users?page=2". It returns "" if the parameter is missing.
func (c *Context) Query(name string) string {
	return c.queryValues().Get(name)
}

// QueryDefault returns the query string parameter name, or fallback if the
// parameter is missing.
func (c *Context) QueryDefault(name, fallback string) string {
	if v := c.queryValues(); v.Has(name) {
		return v.Get(name)
	}
	return fallback
}

func (c *Context) queryValues() url.Values {
	if c.query == nil {
		c.query = c.Request.URL.Query()
	}
	return c.query
}

// Header returns the value of a request header.
func (c *Context) Header(name string) string {
	return c.Request.Header.Get(name)
}

// Bind decodes a JSON request body into v, which must be a pointer, then
// checks v against the rules in its `validate` tags, like Laravel's
// $request->validate():
//
//	type CreateUser struct {
//		Name  string `json:"name" validate:"required|max:255"`
//		Email string `json:"email" validate:"required|email"`
//	}
//
//	var input CreateUser
//	if err := c.Bind(&input); err != nil {
//		return err
//	}
//
// The error can be returned as is. It is a 400 if the body is empty or is
// not valid JSON for v, a 413 if the body is larger than App.BodyLimit, and
// validate.Errors if a rule fails, which DefaultErrorHandler sends as 422
// with a message for each field. See package validate for the rules.
func (c *Context) Bind(v any) error {
	if err := c.decodeJSON(v); err != nil {
		return err
	}
	if t := reflect.TypeOf(v); t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct {
		return validate.Struct(v)
	}
	return nil // a map or slice: no rules to check
}

func (c *Context) decodeJSON(v any) error {
	if c.Request.Body == nil || c.Request.Body == http.NoBody {
		return Abort(http.StatusBadRequest, "The request body is empty.")
	}
	body := http.MaxBytesReader(c.Response.ResponseWriter, c.Request.Body, c.app.BodyLimit)

	err := json.NewDecoder(body).Decode(v)
	if err == nil {
		return nil
	}

	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		return Abort(http.StatusRequestEntityTooLarge, "The request body is too large.").WithInternal(err)
	case errors.Is(err, io.EOF):
		return Abort(http.StatusBadRequest, "The request body is empty.")
	default:
		return Abort(http.StatusBadRequest, "The request body is not valid JSON.").WithInternal(err)
	}
}

// ---- Values shared between middleware and handlers ----

// Set stores a value for the rest of this request, for example the user
// that an auth middleware has found.
func (c *Context) Set(key string, value any) {
	if c.store == nil {
		c.store = make(map[string]any)
	}
	c.store[key] = value
}

// Get returns a value stored with Set, or nil if there is none.
func (c *Context) Get(key string) any {
	return c.store[key]
}

// ---- Responses ----

// SetHeader sets a response header. Call it before writing the body.
func (c *Context) SetHeader(name, value string) {
	c.Response.Header().Set(name, value)
}

// JSON sends v as JSON with the given status code.
func (c *Context) JSON(code int, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.Blob(code, "application/json; charset=utf-8", data)
}

// String sends plain text with the given status code.
func (c *Context) String(code int, s string) error {
	return c.Blob(code, "text/plain; charset=utf-8", []byte(s))
}

// HTML sends an HTML document with the given status code. The string is
// sent as is: escape any user input in it first.
func (c *Context) HTML(code int, html string) error {
	return c.Blob(code, "text/html; charset=utf-8", []byte(html))
}

// Blob sends raw bytes with the given status code and content type.
func (c *Context) Blob(code int, contentType string, data []byte) error {
	c.Response.Header().Set("Content-Type", contentType)
	c.Response.WriteHeader(code)
	_, err := c.Response.Write(data)
	return err
}

// NoContent sends a status code with no body, such as 204 No Content.
func (c *Context) NoContent(code int) error {
	c.Response.WriteHeader(code)
	return nil
}

// Redirect sends the client to location with a redirect status code, such
// as http.StatusFound (302) or http.StatusSeeOther (303).
func (c *Context) Redirect(code int, location string) error {
	if code < 300 || code > 399 {
		return errors.New("gotaurus: Redirect needs a 3xx status code")
	}
	http.Redirect(c.Response, c.Request, location, code)
	return nil
}

// Error sends err through the app's ErrorHandler now, instead of waiting for
// the handler chain to return. Middleware such as a logger call it so they
// can see the final status. Only the first call has an effect.
func (c *Context) Error(err error) {
	if err == nil || c.errHandled {
		return
	}
	c.errHandled = true

	if c.Response.Committed {
		// The status line has gone out, so the client can't be told.
		c.app.Logger.Error("gotaurus: error after the response was sent",
			"method", c.Request.Method, "path", c.Request.URL.Path, "error", err)
		return
	}
	c.app.ErrorHandler(c, err)
}

// Response wraps an http.ResponseWriter and records what is written.
type Response struct {
	http.ResponseWriter

	// Status is the status code sent, or 200 if nothing has been sent yet.
	Status int

	// Size is the number of body bytes written.
	Size int64

	// Committed is true once the status line has been sent. After that the
	// status and headers can no longer change.
	Committed bool
}

// WriteHeader sends the status line and headers. Calls after the first are
// ignored.
func (r *Response) WriteHeader(code int) {
	if r.Committed {
		return
	}
	r.Status = code
	r.Committed = true
	r.ResponseWriter.WriteHeader(code)
}

// Write writes body bytes, sending a 200 status first if none was sent.
func (r *Response) Write(b []byte) (int, error) {
	if !r.Committed {
		r.WriteHeader(http.StatusOK)
	}
	n, err := r.ResponseWriter.Write(b)
	r.Size += int64(n)
	return n, err
}

// Flush sends any buffered data to the client, for streaming responses.
func (r *Response) Flush() {
	if !r.Committed {
		r.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

// Unwrap returns the underlying http.ResponseWriter, so that
// http.ResponseController can reach it.
func (r *Response) Unwrap() http.ResponseWriter { return r.ResponseWriter }

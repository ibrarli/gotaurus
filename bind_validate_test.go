package gotaurus_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/ibrarli/gotaurus"
	"github.com/ibrarli/gotaurus/validate"
)

type signup struct {
	Name  string `json:"name" validate:"required|max:20"`
	Email string `json:"email" validate:"required|email"`
	Age   *int   `json:"age" validate:"min:18"`
}

func signupApp() *gotaurus.App {
	app := newApp()
	app.Post("/signup", func(c *gotaurus.Context) error {
		var in signup
		if err := c.Bind(&in); err != nil {
			return err
		}
		if in.Email == "taken@example.com" {
			// A check no rule can do, such as a database lookup.
			return validate.Errors{{Field: "email", Rule: "unique", Message: "The email has already been taken."}}
		}
		return c.JSON(http.StatusCreated, in)
	})
	return app
}

// laravelError is the 422 body Laravel sends, and GoTaurus copies.
type laravelError struct {
	Message string              `json:"message"`
	Errors  map[string][]string `json:"errors"`
}

func decode422(t *testing.T, app http.Handler, body string) laravelError {
	t.Helper()
	rec := send(app, "POST", "/signup", body)
	wantStatus(t, rec, http.StatusUnprocessableEntity)
	var got laravelError
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestBindValidates(t *testing.T) {
	app := signupApp()

	wantStatus(t, send(app, "POST", "/signup", `{"name":"Ada","email":"ada@example.com","age":36}`), 201)

	got := decode422(t, app, `{"name":"","email":"not-an-email","age":12}`)
	want := laravelError{
		Message: "The name field is required. (and 2 more errors)",
		Errors: map[string][]string{
			"name":  {"The name field is required."},
			"email": {"The email field must be a valid email address."},
			"age":   {"The age field must be at least 18."},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

func TestHandlerCanReturnValidationErrors(t *testing.T) {
	got := decode422(t, signupApp(), `{"name":"Ada","email":"taken@example.com"}`)
	if got.Message != "The email has already been taken." || len(got.Errors["email"]) != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestBadJSONIsStill400(t *testing.T) {
	wantStatus(t, send(signupApp(), "POST", "/signup", `{"name":`), 400)
}

func TestBindIntoMapSkipsValidation(t *testing.T) {
	app := newApp()
	app.Post("/raw", func(c *gotaurus.Context) error {
		var m map[string]any
		if err := c.Bind(&m); err != nil {
			return err
		}
		return c.JSON(200, m)
	})
	wantBody(t, send(app, "POST", "/raw", `{"a":1}`), `{"a":1}`)
}

func TestBrokenRulesAre500(t *testing.T) {
	app := newApp()
	app.Post("/typo", func(c *gotaurus.Context) error {
		var in struct {
			Email string `json:"email" validate:"emial"`
		}
		return c.Bind(&in)
	})
	rec := send(app, "POST", "/typo", `{"email":"a@b.c"}`)
	wantStatus(t, rec, 500)
	wantBody(t, rec, `{"message":"Internal Server Error"}`)
}

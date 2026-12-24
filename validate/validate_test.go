package validate_test

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/ibrarli/gotaurus/validate"
)

// check validates v and returns the errors, failing the test on any other
// kind of error.
func check(t *testing.T, v any) validate.Errors {
	t.Helper()
	err := validate.Struct(v)
	if err == nil {
		return nil
	}
	var errs validate.Errors
	if !errors.As(err, &errs) {
		t.Fatalf("Struct returned %v, want validate.Errors", err)
	}
	return errs
}

// messages returns the message for each failing field.
func messages(errs validate.Errors) map[string]string {
	m := map[string]string{}
	for _, e := range errs {
		m[e.Field] = e.Message
	}
	return m
}

func TestValidStructReturnsNil(t *testing.T) {
	in := struct {
		Name string `json:"name" validate:"required|max:10"`
	}{Name: "Ada"}

	// A plain == nil check: Struct must not return a nil Errors inside a
	// non-nil error interface.
	if err := validate.Struct(&in); err != nil {
		t.Fatalf("Struct = %#v, want nil", err)
	}
}

func TestRules(t *testing.T) {
	type input struct {
		Name    string   `json:"name" validate:"min:2|max:5"`
		Email   string   `json:"email" validate:"email"`
		Website string   `json:"website" validate:"url"`
		Age     int      `json:"age" validate:"between:18,120"`
		Score   float64  `json:"score" validate:"max:9.5"`
		Tags    []string `json:"tags" validate:"max:2"`
		Role    string   `json:"role" validate:"in:admin,editor"`
		Level   int      `json:"level" validate:"in:1,2,3"`
		City    string   `json:"city" validate:"alpha"`
		Code    string   `json:"code" validate:"alpha_num"`
		Slug    string   `json:"slug" validate:"alpha_dash"`
	}
	valid := input{Name: "Zoë", Email: "zoe@example.com", Website: "https://example.com/a?b=c", Age: 30,
		Score: 9.5, Tags: []string{"go"}, Role: "editor", Level: 2, City: "Zürich", Code: "abc123", Slug: "my-post_1"}

	if errs := check(t, valid); errs != nil {
		t.Fatalf("valid input failed: %v", errs.Map())
	}

	tests := []struct {
		name   string
		change func(*input)
		field  string
		msg    string
	}{
		{"min text", func(in *input) { in.Name = "Z" }, "name", "The name field must be at least 2 characters."},
		{"max text", func(in *input) { in.Name = "Zoëlle" }, "name", "The name field must not be greater than 5 characters."},
		{"email", func(in *input) { in.Email = "zoe@" }, "email", "The email field must be a valid email address."},
		{"email with name", func(in *input) { in.Email = "Zoe <zoe@example.com>" }, "email", "The email field must be a valid email address."},
		{"url scheme", func(in *input) { in.Website = "javascript:alert(1)" }, "website", "The website field must be a valid URL."},
		{"url host", func(in *input) { in.Website = "https://" }, "website", "The website field must be a valid URL."},
		{"between low", func(in *input) { in.Age = 17 }, "age", "The age field must be between 18 and 120."},
		{"between high", func(in *input) { in.Age = 121 }, "age", "The age field must be between 18 and 120."},
		{"max float", func(in *input) { in.Score = 9.6 }, "score", "The score field must not be greater than 9.5."},
		{"max items", func(in *input) { in.Tags = []string{"a", "b", "c"} }, "tags", "The tags field must not have more than 2 items."},
		{"in text", func(in *input) { in.Role = "owner" }, "role", "The selected role is invalid."},
		{"in number", func(in *input) { in.Level = 4 }, "level", "The selected level is invalid."},
		{"alpha", func(in *input) { in.City = "Zürich 2" }, "city", "The city field must only contain letters."},
		{"alpha_num", func(in *input) { in.Code = "abc-123" }, "code", "The code field must only contain letters and numbers."},
		{"alpha_dash", func(in *input) { in.Slug = "my post" }, "slug", "The slug field must only contain letters, numbers, dashes, and underscores."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := valid
			tt.change(&in)
			errs := check(t, in)
			if len(errs) != 1 || errs[0].Field != tt.field || errs[0].Message != tt.msg {
				t.Fatalf("got %+v, want one error on %s: %q", errs, tt.field, tt.msg)
			}
		})
	}
}

func TestRequired(t *testing.T) {
	type input struct {
		Name    string   `json:"name" validate:"required"`
		Count   int      `json:"count" validate:"required"`
		Agree   bool     `json:"agree" validate:"required"`
		Tags    []string `json:"tags" validate:"required"`
		Age     *int     `json:"age" validate:"required"`
		Nick    *string  `json:"nick" validate:"required"`
		Comment string   `json:"comment"` // no rules
	}
	blank := ""
	errs := check(t, input{Name: "   ", Tags: []string{}, Nick: &blank})

	want := map[string]string{
		"name":  "The name field is required.",
		"count": "The count field is required.",
		"agree": "The agree field is required.",
		"tags":  "The tags field is required.",
		"age":   "The age field is required.",
		"nick":  "The nick field is required.",
	}
	if got := messages(errs); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}

	// Through a pointer, 0 is a real answer.
	zero := 0
	nick := "ada"
	if errs := check(t, input{Name: "Ada", Count: 1, Agree: true, Tags: []string{"x"}, Age: &zero, Nick: &nick}); errs != nil {
		t.Fatalf("got %v, want no errors", errs.Map())
	}
}

func TestRequiredIsCheckedFirst(t *testing.T) {
	in := struct {
		Email string `json:"email" validate:"email|required"`
	}{}
	errs := check(t, in)
	if len(errs) != 1 || errs[0].Rule != "required" {
		t.Fatalf("got %+v, want required to fail", errs)
	}
}

func TestOptionalFieldsSkipRulesWhenEmpty(t *testing.T) {
	in := struct {
		Email   string   `json:"email" validate:"email"`
		Website *string  `json:"website" validate:"url"`
		Tags    []string `json:"tags" validate:"min:2"`
		Age     int      `json:"age" validate:"min:18"` // a plain int is never "not given"
	}{}

	errs := check(t, in)
	want := map[string]string{"age": "The age field must be at least 18."}
	if got := messages(errs); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFirstFailingRulePerField(t *testing.T) {
	in := struct {
		Code string `json:"code" validate:"min:5|alpha"`
	}{Code: "a1"}
	errs := check(t, in)
	if len(errs) != 1 || errs[0].Rule != "min" {
		t.Fatalf("got %+v, want only the min error", errs)
	}
}

func TestErrorsKeepStructOrderAndSummarize(t *testing.T) {
	in := struct {
		Name  string `json:"name" validate:"required"`
		Email string `json:"email" validate:"required"`
		Phone string `json:"phone" validate:"required"`
	}{}
	errs := check(t, in)

	var fields []string
	for _, e := range errs {
		fields = append(fields, e.Field)
	}
	if strings.Join(fields, ",") != "name,email,phone" {
		t.Fatalf("order = %v", fields)
	}
	if got, want := errs.Error(), "The name field is required. (and 2 more errors)"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if got, want := errs[:2].Error(), "The name field is required. (and 1 more error)"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if got, want := errs[:1].Error(), "The name field is required."; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}

func TestNamesAndNesting(t *testing.T) {
	type Address struct {
		City string `json:"city" validate:"required"`
	}
	type Item struct {
		Name string `json:"name" validate:"required"`
	}
	type Timestamps struct {
		CreatedBy string `json:"created_by" validate:"required"`
	}
	type input struct {
		Timestamps           // embedded: its fields have no prefix, as in JSON
		FirstName  string    `json:"first_name" validate:"required"`
		NoTag      string    `validate:"required"`
		Hidden     string    `json:"-" validate:"required"`
		Address    Address   `json:"address"`
		Billing    *Address  `json:"billing"` // nil: nothing to check inside
		Items      []Item    `json:"items" validate:"min:1"`
		Pointers   []*Item   `json:"pointers"`
		Untouched  []Address // no rules on the list, but its items are still checked
	}

	errs := check(t, input{
		Items:     []Item{{Name: "ok"}, {}},
		Pointers:  []*Item{nil, {}},
		Untouched: []Address{{}},
	})
	want := map[string]string{
		"created_by":       "The created by field is required.",
		"first_name":       "The first name field is required.",
		"NoTag":            "The NoTag field is required.",
		"Hidden":           "The Hidden field is required.",
		"address.city":     "The address.city field is required.",
		"items.1.name":     "The items.1.name field is required.",
		"pointers.1.name":  "The pointers.1.name field is required.",
		"Untouched.0.city": "The Untouched.0.city field is required.",
	}
	if got := messages(errs); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	if errs.Map()["address.city"][0] != want["address.city"] {
		t.Fatalf("Map() = %v", errs.Map())
	}
}

func TestBadRulesAreReported(t *testing.T) {
	tests := []struct {
		v    any
		want string
	}{
		{struct {
			Email string `validate:"emial"`
		}{}, `validate: struct.Email: unknown rule "emial"`},
		{struct {
			Name string `validate:"max"`
		}{}, `rule "max" needs 1 value, got 0`},
		{struct {
			Name string `validate:"max:lots"`
		}{}, `rule "max" needs numbers, got "lots"`},
		{struct {
			Age int `validate:"between:120,18"`
		}{}, `rule "between" has its smallest value last`},
		{struct {
			Role string `validate:"in"`
		}{}, `rule "in" needs at least one value`},
		{struct {
			Age int `validate:"email"`
		}{}, `rule "email" doesn't work on fields of type int`},
		{struct {
			Name string `validate:"required:yes"`
		}{}, `rule "required" needs 0 values, got 1`},
	}
	for _, tt := range tests {
		err := validate.Struct(tt.v)
		var errs validate.Errors
		if err == nil || errors.As(err, &errs) || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("Struct(%T) = %v, want an error containing %q", tt.v, err, tt.want)
		}
	}
}

func TestStructNeedsAStruct(t *testing.T) {
	var nilPtr *struct{}
	for _, v := range []any{nil, 42, "text", nilPtr, []int{1}} {
		if err := validate.Struct(v); err == nil {
			t.Errorf("Struct(%T) = nil, want an error", v)
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	type input struct {
		Name string `json:"name" validate:"required|alpha"`
	}
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = validate.Struct(input{Name: "x1"})
		}()
	}
	wg.Wait()
}

func BenchmarkStruct(b *testing.B) {
	type input struct {
		Name  string `json:"name" validate:"required|min:2|max:100"`
		Email string `json:"email" validate:"required|email"`
		Age   int    `json:"age" validate:"between:18,120"`
		Role  string `json:"role" validate:"in:admin,editor,viewer"`
	}
	in := input{Name: "Ada Lovelace", Email: "ada@example.com", Age: 36, Role: "admin"}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if err := validate.Struct(&in); err != nil {
			b.Fatal(err)
		}
	}
}

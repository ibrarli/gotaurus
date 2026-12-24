// Package validate checks structs against Laravel-style rules written in
// struct tags:
//
//	type CreateUser struct {
//		Name  string `json:"name" validate:"required|max:255"`
//		Email string `json:"email" validate:"required|email"`
//		Age   *int   `json:"age" validate:"min:18"`
//		Role  string `json:"role" validate:"in:admin,editor,viewer"`
//	}
//
//	if err := validate.Struct(&input); err != nil {
//		return err // validate.Errors: GoTaurus sends it as 422
//	}
//
// GoTaurus's Context.Bind runs Struct for you after decoding JSON, so most
// handlers never call it directly.
//
// # Rules
//
//	required        must be present and not empty (see below)
//	email           a valid email address
//	url             a valid http or https URL
//	min:n           at least n: characters for text, items for lists, the value for numbers
//	max:n           at most n, measured the same way
//	between:a,b     from a to b, measured the same way
//	in:a,b,c        one of the listed values
//	alpha           letters only
//	alpha_num       letters and numbers only
//	alpha_dash      letters, numbers, dashes and underscores only
//
// # Empty values
//
// A field is empty when it is a nil pointer, a string of only spaces, or a
// list or map with no items. Empty fields fail required and skip every
// other rule, so rules on optional fields only apply when a value is given.
//
// Go can't tell a missing number from 0, or a missing bool from false, so
// required also rejects 0 and false. When 0 or false is a valid answer, use
// a pointer such as *int: then required means "was sent", and 0 passes.
//
// # Error keys
//
// Errors are keyed by the field's JSON name, like Laravel: "email", and
// "address.city" or "items.0.name" for nested structs and lists. Each field
// reports its first failing rule.
package validate

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
)

// FieldError is one field that failed validation.
type FieldError struct {
	Field   string // the field's name in the input, such as "email" or "items.0.name"
	Rule    string // the rule that failed, such as "required"
	Message string // a message for people, such as "The email field is required."
}

// Errors lists the fields that failed validation, in the order they appear
// in the struct. It is what Struct returns when validation fails.
//
// Handlers can also return their own Errors for checks that need more than
// a rule, such as an email address that is already taken:
//
//	return validate.Errors{{Field: "email", Rule: "unique", Message: "The email has already been taken."}}
type Errors []FieldError

// Error returns the first message and how many more there are, like
// Laravel's "The name field is required. (and 1 more error)".
func (e Errors) Error() string {
	if len(e) == 0 {
		return "validation failed"
	}
	msg := e[0].Message
	switch n := len(e) - 1; n {
	case 0:
	case 1:
		msg += " (and 1 more error)"
	default:
		msg += fmt.Sprintf(" (and %d more errors)", n)
	}
	return msg
}

// Map returns the messages grouped by field, the shape Laravel sends in a
// 422 response's "errors" object.
func (e Errors) Map() map[string][]string {
	m := make(map[string][]string, len(e))
	for _, fe := range e {
		m[fe.Field] = append(m[fe.Field], fe.Message)
	}
	return m
}

// Struct checks v, a struct or a pointer to one, against the rules in its
// `validate` tags, including the fields of nested structs and of structs in
// lists.
//
// It returns nil if everything passes, and Errors if some fields fail. Any
// other error means the rules themselves are wrong, such as a misspelled
// rule name; that's a bug to fix, and GoTaurus answers it with a 500.
func Struct(v any) error {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return fmt.Errorf("validate: Struct got a nil %T", v)
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return fmt.Errorf("validate: Struct needs a struct, got %T", v)
	}

	var errs Errors
	if err := checkStruct(rv, "", &errs); err != nil {
		return err
	}
	if len(errs) == 0 {
		// Return a literal nil, not the empty errs: an error interface that
		// holds a nil Errors would not be == nil. See lesson 3.
		return nil
	}
	return errs
}

// checkStruct validates the fields of the struct v. prefix is the path to v
// in the input, such as "address.", for nested error keys.
func checkStruct(v reflect.Value, prefix string, errs *Errors) error {
	fields, err := fieldsOf(v.Type())
	if err != nil {
		return err
	}
	for _, f := range fields {
		fv := v.Field(f.index)
		if f.embedded {
			// Like encoding/json, an embedded struct's fields belong to the
			// outer struct: no extra prefix.
			if err := walk(fv, prefix, errs); err != nil {
				return err
			}
			continue
		}
		key := prefix + f.name
		checkField(fv, key, f.rules, errs)
		if err := walk(fv, key+".", errs); err != nil {
			return err
		}
	}
	return nil
}

// walk validates the structs inside v: v itself if it is a struct, or the
// structs in v if it is a list.
func walk(v reflect.Value, prefix string, errs *Errors) error {
	v, _ = deref(v)
	switch v.Kind() {
	case reflect.Struct:
		return checkStruct(v, prefix, errs)
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			item, _ := deref(v.Index(i))
			switch item.Kind() {
			case reflect.Struct:
			case reflect.Invalid:
				continue // a nil item
			default:
				return nil // a list of strings or numbers: nothing inside to walk
			}
			if err := checkStruct(item, prefix+strconv.Itoa(i)+".", errs); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkField runs a field's rules and records its first failure.
func checkField(fv reflect.Value, key string, rules []ruleCall, errs *Errors) {
	if len(rules) == 0 {
		return
	}
	v, viaPointer := deref(fv)
	attr := strings.ReplaceAll(key, "_", " ") // "first_name" reads as "first name"

	for _, r := range rules {
		if r.name == "required" && isMissing(v, viaPointer) {
			*errs = append(*errs, FieldError{key, "required", fmt.Sprintf("The %s field is required.", attr)})
			return
		}
	}
	if isEmpty(v) {
		return // optional and not given: nothing else to check
	}
	for _, r := range rules {
		if r.name == "required" {
			continue
		}
		if !r.rule.check(v, r) {
			*errs = append(*errs, FieldError{key, r.name, r.rule.message(attr, v, r)})
			return
		}
	}
}

// deref follows pointers and interfaces to the value inside. It returns an
// invalid Value for nil, and reports whether it went through a pointer.
func deref(v reflect.Value) (_ reflect.Value, viaPointer bool) {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.Kind() == reflect.Pointer {
			viaPointer = true
		}
		if v.IsNil() {
			return reflect.Value{}, viaPointer
		}
		v = v.Elem()
	}
	return v, viaPointer
}

// isEmpty reports whether v counts as "not given": nil, a blank string, or
// an empty list or map.
func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Invalid:
		return true
	case reflect.String:
		return strings.TrimSpace(v.String()) == ""
	case reflect.Slice, reflect.Array, reflect.Map:
		return v.Len() == 0
	}
	return false
}

// isMissing reports whether v fails required: it is empty, or it is a zero
// number, bool or struct that wasn't sent through a pointer.
func isMissing(v reflect.Value, viaPointer bool) bool {
	return isEmpty(v) || (!viaPointer && v.IsZero())
}

// ---- Reading the rules from struct tags ----

// field is what we learn about one struct field from its tags.
type field struct {
	index    int
	name     string // the input name, from the json tag
	rules    []ruleCall
	embedded bool // an embedded struct whose fields are walked in place
}

// ruleCall is one rule from a tag, with its parameters, such as max:255.
type ruleCall struct {
	name   string
	rule   *rule
	params []string
	nums   []float64 // params as numbers, for min, max and between
}

type typeInfo struct {
	fields []field
	err    error
}

// cache remembers the parsed fields of each struct type. Reading tags with
// reflection is slow next to plain code, and validation runs on every
// request, so each type is parsed once and reused. sync.Map is safe to use
// from many requests at the same time.
var cache sync.Map // reflect.Type → *typeInfo

func fieldsOf(t reflect.Type) ([]field, error) {
	if ti, ok := cache.Load(t); ok {
		ti := ti.(*typeInfo)
		return ti.fields, ti.err
	}
	fields, err := parseType(t)
	ti, _ := cache.LoadOrStore(t, &typeInfo{fields, err})
	return ti.(*typeInfo).fields, ti.(*typeInfo).err
}

// parseType reads the validate tags of t's fields and checks that every rule
// exists, has the right parameters and fits the field's type.
func parseType(t reflect.Type) ([]field, error) {
	var fields []field
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if !sf.IsExported() {
			continue
		}
		name, hasName := jsonName(sf)
		inner := baseType(sf.Type)

		if sf.Anonymous && !hasName && inner.Kind() == reflect.Struct {
			fields = append(fields, field{index: i, embedded: true})
			continue
		}

		f := field{index: i, name: name}
		if tag := sf.Tag.Get("validate"); tag != "" {
			rules, err := parseRules(tag, inner)
			if err != nil {
				return nil, fmt.Errorf("validate: %s.%s: %w", typeName(t), sf.Name, err)
			}
			f.rules = rules
		}

		// Keep fields that have rules or may hold structs to walk into.
		if len(f.rules) > 0 || holdsStructs(inner) {
			fields = append(fields, f)
		}
	}
	return fields, nil
}

// parseRules reads a tag such as "required|max:255" for a field of type t.
func parseRules(tag string, t reflect.Type) ([]ruleCall, error) {
	var calls []ruleCall
	for _, part := range strings.Split(tag, "|") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		name, arg, hasArg := strings.Cut(part, ":")
		r, ok := rules[name]
		if !ok {
			return nil, fmt.Errorf("unknown rule %q", name)
		}

		call := ruleCall{name: name, rule: r}
		if hasArg {
			for _, p := range strings.Split(arg, ",") {
				call.params = append(call.params, strings.TrimSpace(p))
			}
		}
		if err := r.validParams(call.params); err != nil {
			return nil, fmt.Errorf("rule %q %w", name, err)
		}
		if r.numeric {
			for _, p := range call.params {
				n, err := strconv.ParseFloat(p, 64)
				if err != nil {
					return nil, fmt.Errorf("rule %q needs numbers, got %q", name, p)
				}
				call.nums = append(call.nums, n)
			}
			if len(call.nums) == 2 && call.nums[0] > call.nums[1] {
				return nil, fmt.Errorf("rule %q has its smallest value last: %s", name, arg)
			}
		}
		if r.fits != nil && !r.fits(t) {
			return nil, fmt.Errorf("rule %q doesn't work on fields of type %s", name, t)
		}
		calls = append(calls, call)
	}
	return calls, nil
}

// jsonName returns the name encoding/json uses for a field, and whether
// the json tag sets one.
func jsonName(sf reflect.StructField) (string, bool) {
	name, _, _ := strings.Cut(sf.Tag.Get("json"), ",")
	if name == "" || name == "-" {
		return sf.Name, false
	}
	return name, true
}

// baseType removes pointers: *int becomes int.
func baseType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}

// holdsStructs reports whether values of type t can contain structs to walk.
func holdsStructs(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Struct:
		return true
	case reflect.Slice, reflect.Array:
		return baseType(t.Elem()).Kind() == reflect.Struct
	}
	return false
}

func typeName(t reflect.Type) string {
	if t.Name() != "" {
		return t.Name()
	}
	return "struct"
}

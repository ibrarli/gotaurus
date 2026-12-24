package validate

import (
	"fmt"
	"net/mail"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"unicode"
	"unicode/utf8"
)

// rule is one validation rule, such as email or max.
type rule struct {
	params  int                                                   // how many parameters it takes; -1 means one or more
	numeric bool                                                  // its parameters must be numbers
	fits    func(t reflect.Type) bool                             // the field types it works on; nil means any
	check   func(v reflect.Value, c ruleCall) bool                // true if v passes
	message func(attr string, v reflect.Value, c ruleCall) string // the message when v fails
}

// rules holds every rule by name. The messages follow Laravel's wording, so
// apps and front ends that know Laravel feel at home.
var rules = map[string]*rule{
	// required is handled by checkField, because it decides whether the
	// other rules run at all.
	"required": {check: func(reflect.Value, ruleCall) bool { return true }},

	"email": {
		fits:    isText,
		check:   func(v reflect.Value, _ ruleCall) bool { return isEmail(v.String()) },
		message: fixed("The %s field must be a valid email address."),
	},
	"url": {
		fits:    isText,
		check:   func(v reflect.Value, _ ruleCall) bool { return isURL(v.String()) },
		message: fixed("The %s field must be a valid URL."),
	},
	"min": {
		params: 1, numeric: true, fits: hasSize,
		check:   func(v reflect.Value, c ruleCall) bool { return size(v) >= c.nums[0] },
		message: minMessage,
	},
	"max": {
		params: 1, numeric: true, fits: hasSize,
		check:   func(v reflect.Value, c ruleCall) bool { return size(v) <= c.nums[0] },
		message: maxMessage,
	},
	"between": {
		params: 2, numeric: true, fits: hasSize,
		check: func(v reflect.Value, c ruleCall) bool {
			n := size(v)
			return n >= c.nums[0] && n <= c.nums[1]
		},
		message: betweenMessage,
	},
	"in": {
		params: -1, fits: isScalar,
		check:   func(v reflect.Value, c ruleCall) bool { return slices.Contains(c.params, format(v)) },
		message: fixed("The selected %s is invalid."),
	},
	"alpha": {
		fits:    isText,
		check:   onlyRunes(isLetter),
		message: fixed("The %s field must only contain letters."),
	},
	"alpha_num": {
		fits:    isText,
		check:   onlyRunes(func(r rune) bool { return isLetter(r) || unicode.IsNumber(r) }),
		message: fixed("The %s field must only contain letters and numbers."),
	},
	"alpha_dash": {
		fits:    isText,
		check:   onlyRunes(func(r rune) bool { return isLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_' }),
		message: fixed("The %s field must only contain letters, numbers, dashes, and underscores."),
	},
}

// validParams checks the number of parameters in a tag, such as max:255.
func (r *rule) validParams(p []string) error {
	switch {
	case r.params == -1 && len(p) == 0:
		return fmt.Errorf("needs at least one value, such as in:a,b")
	case r.params >= 0 && len(p) != r.params:
		return fmt.Errorf("needs %d %s, got %d", r.params, plural(strconv.Itoa(r.params), "value"), len(p))
	}
	return nil
}

// ---- Checks ----

// isEmail accepts a plain address such as ada@example.com, and rejects
// forms like "Ada <ada@example.com>" that mail.ParseAddress also allows.
func isEmail(s string) bool {
	addr, err := mail.ParseAddress(s)
	return err == nil && addr.Name == "" && addr.Address == s
}

// isURL accepts only http and https URLs with a host. Other schemes are
// refused on purpose: a "javascript:" URL shown as a link runs code.
func isURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// isLetter includes combining marks, so letters with separate accents pass.
func isLetter(r rune) bool { return unicode.IsLetter(r) || unicode.IsMark(r) }

func onlyRunes(ok func(rune) bool) func(reflect.Value, ruleCall) bool {
	return func(v reflect.Value, _ ruleCall) bool {
		for _, r := range v.String() {
			if !ok(r) {
				return false
			}
		}
		return true
	}
}

// size is what min, max and between measure: the number of characters in
// text, the number of items in a list or map, or the value of a number.
// Characters, not bytes: "Zoë" has 3, though it takes 4 bytes.
func size(v reflect.Value) float64 {
	switch v.Kind() {
	case reflect.String:
		return float64(utf8.RuneCountInString(v.String()))
	case reflect.Slice, reflect.Array, reflect.Map:
		return float64(v.Len())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint())
	case reflect.Float32, reflect.Float64:
		return v.Float()
	}
	return 0
}

// format turns a text or number value into the string that in compares.
func format(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return v.String()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(v.Int(), 10)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(v.Uint(), 10)
	case reflect.Float32, reflect.Float64:
		return strconv.FormatFloat(v.Float(), 'f', -1, 64)
	}
	return ""
}

// ---- Which types a rule works on ----

func isText(t reflect.Type) bool { return t.Kind() == reflect.String }

func isNumber(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

func isScalar(t reflect.Type) bool { return isText(t) || isNumber(t) }

func hasSize(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Slice, reflect.Array, reflect.Map:
		return true
	}
	return isScalar(t)
}

// ---- Messages ----

// sizeUnit names what size measured, for messages: "character", "item",
// or "" for numbers.
func sizeUnit(v reflect.Value) string {
	switch v.Kind() {
	case reflect.String:
		return "character"
	case reflect.Slice, reflect.Array, reflect.Map:
		return "item"
	}
	return ""
}

func minMessage(attr string, v reflect.Value, c ruleCall) string {
	n := c.params[0]
	switch unit := sizeUnit(v); unit {
	case "character":
		return fmt.Sprintf("The %s field must be at least %s %s.", attr, n, plural(n, unit))
	case "item":
		return fmt.Sprintf("The %s field must have at least %s %s.", attr, n, plural(n, unit))
	}
	return fmt.Sprintf("The %s field must be at least %s.", attr, n)
}

func maxMessage(attr string, v reflect.Value, c ruleCall) string {
	n := c.params[0]
	switch unit := sizeUnit(v); unit {
	case "character":
		return fmt.Sprintf("The %s field must not be greater than %s %s.", attr, n, plural(n, unit))
	case "item":
		return fmt.Sprintf("The %s field must not have more than %s %s.", attr, n, plural(n, unit))
	}
	return fmt.Sprintf("The %s field must not be greater than %s.", attr, n)
}

func betweenMessage(attr string, v reflect.Value, c ruleCall) string {
	lo, hi := c.params[0], c.params[1]
	switch unit := sizeUnit(v); unit {
	case "character":
		return fmt.Sprintf("The %s field must be between %s and %s %s.", attr, lo, hi, plural(hi, unit))
	case "item":
		return fmt.Sprintf("The %s field must have between %s and %s %s.", attr, lo, hi, plural(hi, unit))
	}
	return fmt.Sprintf("The %s field must be between %s and %s.", attr, lo, hi)
}

// fixed returns a message function for a message with no parameters.
func fixed(format string) func(string, reflect.Value, ruleCall) string {
	return func(attr string, _ reflect.Value, _ ruleCall) string {
		return fmt.Sprintf(format, attr)
	}
}

// plural adds an "s" to word unless n is "1".
func plural(n, word string) string {
	if n == "1" {
		return word
	}
	return word + "s"
}

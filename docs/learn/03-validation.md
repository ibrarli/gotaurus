# Lesson 3: Validation

Every request your app receives was written by someone else, and you can't trust any of it. A sign-up form might arrive with no email, a name 50,000 characters long, or an age of `-3`. **Validation** means checking input against rules before you use it. In this lesson we build a small rule engine, in the spirit of Laravel's `$request->validate()`.

The code is in [validate/validate.go](../../validate/validate.go) (the engine) and [validate/rules.go](../../validate/rules.go) (the rules), with a few lines in [context.go](../../context.go) and [errors.go](../../errors.go) that plug it into the framework.

**You'll learn:**

1. [Why the server must validate](#1-why-the-server-must-validate)
2. [Designing the API](#2-designing-the-api)
3. [Rules are data: the rule table](#3-rules-are-data)
4. [Two kinds of mistakes](#4-two-kinds-of-mistakes)
5. [Go's zero values: missing or zero?](#5-gos-zero-values-missing-or-zero)
6. [Walking nested data](#6-walking-nested-data)
7. [Caching, and measuring it](#7-caching-and-measuring-it)
8. [The nil interface trap](#8-the-nil-interface-trap)
9. [Plugging it into the framework](#9-plugging-it-into-the-framework)
10. [Security details](#10-security-details)
11. [Your turn: exercises](#11-your-turn)

---

## 1. Why the server must validate

Browsers can check forms too: `<input type="email" required>`. That's good for users, who see mistakes instantly. But it protects nothing, because anyone can skip the browser:

```sh
curl -X POST localhost:8080/api/users -d '{"name":"","email":"not an email"}'
```

The server is the only place you control, so **the server must check everything**, even when the front end already does. Front-end checks are a convenience; server checks are the protection.

## 2. Designing the API

Before writing any code, decide what using it should feel like. Laravel developers write:

```php
$request->validate([
    'name'  => 'required|max:255',
    'email' => 'required|email',
]);
```

In Go, the input already has a shape: the struct we decode the JSON into. So the rules go right on the fields, using the struct tags you met in [Lesson 2](02-configuration.md#5-struct-tags), with Laravel's syntax:

```go
type CreateUser struct {
	Name  string `json:"name" validate:"required|max:255"`
	Email string `json:"email" validate:"required|email"`
}
```

And `c.Bind(&input)` checks them right after decoding, so a handler stays at one call: decode, then validate.

### The response shape

When validation fails, what should the client get? We copy Laravel exactly:

```json
{
  "message": "The name field is required. (and 1 more error)",
  "errors": {
    "name": ["The name field is required."],
    "email": ["The email field must be a valid email address."]
  }
}
```

With status `422 Unprocessable Entity`: "I understood your request, but its content is wrong."

Why copy instead of inventing our own? Because front-end tools already understand this shape. Form libraries and frameworks built for Laravel can show these messages next to the right fields without any changes. **Being compatible with something popular is a feature.**

The messages follow Laravel's wording too, such as "The email field must be a valid email address.", and use the JSON name, with underscores turned into spaces: `first_name` becomes "The first name field...".

## 3. Rules are data

How do we go from the text `"max:255"` to code that checks a value? We keep every rule in a **table**: a map from the rule's name to a struct that describes it ([rules.go](../../validate/rules.go)):

```go
type rule struct {
	params  int                                         // how many parameters it takes
	numeric bool                                        // its parameters must be numbers
	fits    func(t reflect.Type) bool                   // the field types it works on
	check   func(v reflect.Value, c ruleCall) bool      // true if v passes
	message func(attr string, v reflect.Value, c ruleCall) string
}

var rules = map[string]*rule{
	"email": {
		fits:    isText,
		check:   func(v reflect.Value, _ ruleCall) bool { return isEmail(v.String()) },
		message: fixed("The %s field must be a valid email address."),
	},
	// ...
}
```

Notice the struct's fields are **functions**. In Go, functions are values: you can store them in variables, struct fields and maps, and call them later. That turns our rules into *data*. The engine never needs a long `if name == "email" ... else if name == "max"` chain; it looks the rule up in the map and calls its `check`.

The payoff: **adding a rule means adding one entry to the map.** The engine doesn't change at all. You'll do exactly that in the exercises.

### Reading a tag

`parseRules` turns `"required|min:2|max:100"` into a list of `ruleCall`s:

1. Split at `|`: `required`, `min:2`, `max:100`
2. Split each at `:`: name `max`, parameters `100`
3. Split parameters at `,`, for rules like `in:admin,editor`
4. Look up the name in the table, and check the parameters

The parameters of `min`, `max` and `between` are turned into numbers once, here, and saved in `ruleCall.nums`. The check itself then just compares numbers.

### One rule, three measures

`min`, `max` and `between` measure different things depending on the field's type, just like Laravel:

| Field type | `max:5` means | Measured by |
|---|---|---|
| text | at most 5 characters | `utf8.RuneCountInString` |
| list or map | at most 5 items | `len` |
| number | at most the value 5 | the value itself |

The `size` function measures, and the message functions pick matching words: "at least 2 characters", "at least 2 items", "at least 18".

## 4. Two kinds of mistakes

Validation meets two very different kinds of mistakes, and the design keeps them apart.

**The user's mistake:** an invalid email in the request. That's expected, and it happens every day. The answer is a friendly 422 that says what to fix.

**The developer's mistake:** a typo like `validate:"emial"`, or `max:lots`, or `email` on an `int` field. No request can fix that; the code is wrong. So `Struct` returns a plain error instead of `validate.Errors`, and the framework answers it like any other bug: a 500, with the details in the log.

```
validate: CreateUser.Email: unknown rule "emial"
```

`parseRules` checks everything it can about a rule the first time it sees a struct type, *before* checking any values: that the rule exists, that it has the right number of parameters, that they're numbers where needed, that `between` has its smallest value first, and that the rule fits the field's type. So a typo fails on the first request that uses that struct, wherever it is, not only when some rare input happens to reach the broken rule.

## 5. Go's zero values: missing or zero?

This is the most important Go concept in the lesson.

In Go, every variable always has a value. A new `int` is `0`, a new `string` is `""`, a new `bool` is `false`. These are **zero values**. JSON decoding leaves a field at its zero value when the field isn't in the request. So after decoding these two requests, the struct looks *exactly the same*:

```json
{"name": "Ada"}
{"name": "Ada", "age": 0}
```

`Age` is `0` both times. Go can't tell "not sent" from "sent as 0". PHP and JavaScript can, because they have `null`. So what should `required` mean on an `int`?

GoTaurus decides like this:

| Field | `required` fails when | Why |
|---|---|---|
| `string` | it's `""` or only spaces | `"   "` isn't really a name |
| list or map | it has no items | |
| `int`, `bool`, ... | it's `0` or `false` | we can't tell "missing" from zero |
| pointer, like `*int` | it's `nil` | `nil` really means "not sent" |

The last row is the escape hatch. A pointer can be `nil`, which plain values can't, so `encoding/json` leaves a pointer `nil` when the field is missing, and sets it when the field is present, even to `0`:

```go
type Survey struct {
	Children *int `json:"children" validate:"required|min:0"`
}
```

Here `{"children": 0}` passes and `{}` fails. **Rule of thumb: when zero is a valid answer, use a pointer.**

### Optional fields

A field *without* `required` is optional. If it's empty, meaning `nil`, blank text or an empty list, every other rule is skipped:

```go
Website string `json:"website" validate:"url"` // "" passes; "abc" fails
```

Without this, an optional website field would reject people who leave it blank, because `""` isn't a valid URL.

Notice that a plain `int` is never "empty": `Age int` with `validate:"min:18"` *does* check `0` and fails. Since `0` might have been sent on purpose, we check it.

### required always comes first

`checkField` looks for `required` before running any other rule, wherever it appears in the tag. So `"email|required"` behaves the same as `"required|email"`. Otherwise an empty value would skip `email` as "optional" and never reach `required`.

## 6. Walking nested data

Real input has structure:

```go
type Order struct {
	Address Address `json:"address"`
	Items   []Item  `json:"items" validate:"min:1"`
}
```

`checkStruct` checks a struct's fields, then calls `walk` on each one. `walk` looks inside: a struct gets checked with `checkStruct` again, and a list gets each of its items checked. Functions calling each other like this to go deeper is **recursion**, and it handles any depth of nesting.

Along the way we build a **path** for error keys, the way Laravel does:

```
address.city         the city field inside address
items.0.name         the name of the first item
```

### Embedded structs

Go lets you embed one struct in another:

```go
type Timestamps struct {
	CreatedBy string `json:"created_by" validate:"required"`
}
type Post struct {
	Timestamps
	Title string `json:"title"`
}
```

`encoding/json` treats embedded fields as if they belonged to the outer struct: the JSON is `{"created_by": "...", "title": "..."}`, not nested. Our error keys must match the JSON, so embedded structs are walked *without* adding a prefix. **When you build on a standard behaviour, match it exactly**, or users get surprises.

## 7. Caching, and measuring it

In [Lesson 2](02-configuration.md#should-you-use-reflection) we said reflection is slow, but fine for config because it runs once. Validation is different: it runs on **every request**.

The expensive part is reading tags: looking up fields, splitting strings, parsing numbers. But a struct's tags never change while the program runs. So we do that work once per type and remember the result in a cache:

```go
var cache sync.Map // reflect.Type → *typeInfo

func fieldsOf(t reflect.Type) ([]field, error) {
	if ti, ok := cache.Load(t); ok {
		return ... // seen this type before: reuse the work
	}
	fields, err := parseType(t) // first time: do the work
	cache.LoadOrStore(t, &typeInfo{fields, err})
	...
}
```

Why `sync.Map` instead of a normal `map`? A web server handles many requests **at the same time**, each in its own goroutine. Two goroutines writing to a normal map at once can crash the program. `sync.Map` is built for exactly this case: a cache read by many goroutines and written rarely. `TestConcurrentUse` checks it with the race detector.

### Measure, don't guess

Does the cache actually help? Go has benchmarks built in. Look at `BenchmarkStruct` in [validate_test.go](../../validate/validate_test.go), then run it:

```sh
go test -run '^$' -bench . ./validate/
```

On a laptop, validating a four-field struct:

| | Time per validation | Memory per validation |
|---|---|---|
| With the cache | ~290 ns | 112 bytes, 9 allocations |
| Without the cache | ~1,350 ns | 1,960 bytes, 40 allocations |

The cache makes it about **4.6 times faster** and uses about **17 times less memory**. 290 nanoseconds is 0.00029 milliseconds, so validation now costs almost nothing next to a database query.

The habit to learn here: when you think something is slow, write a benchmark and measure it. Guesses about performance are wrong surprisingly often.

## 8. The nil interface trap

Here is a famous Go gotcha, and `Struct` has to avoid it. Look at the end of the function:

```go
if len(errs) == 0 {
	return nil
}
return errs
```

Why not just `return errs` every time? An empty `errs` is `nil` anyway... Let's see what would happen:

```go
func check() error {
	var errs Errors // a nil slice
	return errs     // looks like nil...
}

err := check()
fmt.Println(err == nil) // false!
```

An interface value like `error` holds two things: a **type** and a **value**. Returning `errs` makes an interface whose type is `Errors` and whose value is a nil slice. The interface itself is only `nil` when *both* parts are empty, and here the type part is filled. So `err != nil` is true, and every valid request would be treated as an error.

The fix is to return a literal `nil` for "no error", which makes both parts empty. `TestValidStructReturnsNil` guards it. **Rule: in a function that returns `error`, write `return nil` for success, never a nil pointer or slice of your own error type.**

## 9. Plugging it into the framework

`Bind` now decodes, then validates ([context.go](../../context.go)):

```go
func (c *Context) Bind(v any) error {
	if err := c.decodeJSON(v); err != nil {
		return err // 400 or 413
	}
	if t := reflect.TypeOf(v); t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct {
		return validate.Struct(v) // nil, or validate.Errors
	}
	return nil // a map or slice: no rules to check
}
```

`DefaultErrorHandler` ([errors.go](../../errors.go)) spots validation errors with `errors.As` and sends the 422:

```go
var invalid validate.Errors
if errors.As(err, &invalid) {
	_ = c.JSON(http.StatusUnprocessableEntity, Map{"message": invalid.Error(), "errors": invalid.Map()})
	return
}
```

`Errors` is a slice, `[]FieldError`, not a map, so errors stay in struct order and "the first error" in the message is always the same one. `Map()` builds the grouped Laravel shape when it's needed.

### Checks no tag can do

Some rules need your database: "this email is already taken". A struct tag can't run a query. But because `validate.Errors` is a normal type, a handler can return its own:

```go
if emailTaken {
	return validate.Errors{{Field: "email", Rule: "unique", Message: "The email has already been taken."}}
}
```

The client gets the same 422 shape either way. **Making a type public and simple lets users plug into your framework** in ways you didn't plan for.

## 10. Security details

A few small choices in the rules matter for safety:

- **`url` only allows `http` and `https`.** `javascript:alert(1)` is a valid URL to `url.Parse`. If you show it as a link and someone clicks it, the browser runs the code. Allowing only web schemes closes that hole.
- **`email` uses the standard `net/mail` parser,** then rejects forms like `Ada <ada@example.com>`, which are valid in email headers but not what a form field should hold.
- **Use `max` on every text field.** Without it, someone can send a 1 MB "name" and you'll store it. `App.BodyLimit` caps the whole body, but `max` caps each field at a sensible size.
- **Characters, not bytes.** `max:5` counts characters with `utf8.RuneCountInString`. `"Zoë"` is 3 characters but 4 bytes; counting bytes would wrongly reject names with accents, or in Arabic, Chinese or Urdu.
- **Validation isn't escaping.** A valid name can still contain `<script>`. Validation checks shape; when you show text in HTML, it must still be escaped. That comes with the views lesson.

---

## 11. Your turn

### Exercise 1: `starts_with` (easy)

Add a rule to [rules.go](../../validate/rules.go) that passes when text starts with one of its values:

```go
Phone string `json:"phone" validate:"starts_with:+92,+44"`
```

Use Laravel's message: `The phone field must start with one of the following: +92, +44.`

Hint: copy the `in` rule. You'll need `strings.HasPrefix` and `strings.Join(c.params, ", ")`. Add cases to `TestRules`, including one that fails.

### Exercise 2: `confirmed` (harder)

Laravel's `confirmed` rule checks that `password` matches a second field, `password_confirmation`:

```go
Password             string `json:"password" validate:"required|min:8|confirmed"`
PasswordConfirmation string `json:"password_confirmation"`
```

Try adding it, and you'll hit a wall: a rule's `check` function only receives *its own field's* value. It can't see the other field. To make `confirmed` work, you need to change the engine itself. Some questions to guide you:

- Which function knows about the whole struct? (Look at `checkStruct`.)
- Could `ruleCall` or `check` get access to the parent struct? What would you pass, and how would the rule find the field whose JSON name is `password_confirmation`?
- Does your change keep every existing rule working unchanged?

There's more than one good answer. Write tests first, then make the change, and explain your design in the pull request.

### Exercise 3: think about it (no code)

GoTaurus reports only the **first** failing rule for each field. Laravel, by default, reports *every* failing rule, unless you add `bail`.

- Picture a password field with `min:8|alpha_num`, and the user types `a!`. What would each approach show them?
- Which is better for a person filling in a form? For a developer calling the API from code?
- What would you need to change to support both, with a `bail` rule like Laravel's?

When you're done, run `gofmt -l .`, `go vet ./...` and `go test -race ./...`, then open a pull request.

---

**Next lesson:** The database: connecting to one, and a query builder that feels like Laravel's.

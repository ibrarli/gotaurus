# Lesson 2: Configuration

The same app runs in many places: your laptop, a teammate's laptop, a test server, production. Each needs different settings: a different database, a different port, debug mode on or off. In this lesson we build the `config` package, which reads those settings the way Laravel does, with a `.env` file and environment variables.

The code is in [config/dotenv.go](../../config/dotenv.go) (reading `.env` files) and [config/config.go](../../config/config.go) (filling a settings struct). Open them next to this lesson.

**You'll learn:**

1. [Environment variables, and why settings live there](#1-environment-variables)
2. [The `.env` file, and who wins](#2-the-env-file-and-who-wins)
3. [Writing a small parser](#3-writing-a-parser)
4. [Testing with a fake environment](#4-testing-with-a-fake-environment)
5. [Struct tags](#5-struct-tags)
6. [Reflection: filling any struct](#6-reflection)
7. [Reporting every problem at once](#7-reporting-every-problem-at-once)
8. [Debug mode, and why it's dangerous](#8-debug-mode)
9. [Putting it together](#9-putting-it-together)
10. [Your turn: exercises](#10-your-turn)

---

## 1. Environment variables

Every program starts with a list of **environment variables**: name and value pairs it inherits from whatever started it, such as your shell, Docker or a hosting platform.

```sh
APP_PORT=9090 go run .
```

Inside Go, there are two ways to read one:

```go
os.Getenv("APP_PORT")        // "9090", or "" if it isn't set
os.LookupEnv("APP_PORT")     // "9090", true  or  "", false
```

`LookupEnv` tells you whether the variable exists at all, which `Getenv` can't: an unset variable and an empty one both give `""`.

Why put settings here instead of in a Go file? Because settings change between places and code doesn't. This is a rule from [The Twelve-Factor App](https://12factor.net/config), a well-known guide to building web apps: **keep configuration in the environment**. Two big benefits:

- **One build runs everywhere.** You compile once and deploy the same binary to test and production; only the variables differ.
- **Secrets stay out of git.** A database password in source code ends up in every copy of the repository, forever. In an environment variable, it lives only on the server.

## 2. The `.env` file, and who wins

Typing twenty variables into your shell every time you start the app gets old fast. So, like Laravel, we keep them in a `.env` file during development:

```dotenv
APP_NAME="GoTaurus Hello"
APP_ENV=local
APP_DEBUG=true
APP_PORT=8080
```

`config.LoadEnv()` reads the file and copies each variable into the process environment. After that, the rest of the app doesn't care where a setting came from.

### The precedence rule

What if a variable is set in the environment *and* in the file? GoTaurus follows the same rule as Laravel and most dotenv tools: **a variable that is already set is never changed.**

| Set by the system | In `.env` | Result | Why |
|---|---|---|---|
| — | `APP_PORT=8080` | `8080` | The file fills the gap |
| `APP_PORT=9090` | `APP_PORT=8080` | `9090` | The system wins |
| `APP_PORT=` (empty) | `APP_PORT=8080` | `8080` | Empty counts as unset |

The system wins because in production, the hosting platform is the source of truth. If someone accidentally deploys a `.env` file from their laptop, it must not quietly replace the real database password.

The same rule makes several files work naturally. `LoadEnv(".env.local", ".env")` loads `.env.local` first; anything it sets can't be changed by `.env` afterwards, so **the first file wins**.

> **Design decision: empty counts as unset.** Docker and CI systems often set variables to `""` by accident. Treating empty as unset, everywhere in the package, means `APP_PORT=` behaves exactly like no `APP_PORT`, and the default applies. One rule, applied everywhere, is easier to remember than two.

### Files that don't exist

`LoadEnv` skips a missing file without an error, because production servers usually have no `.env` at all: their variables come from the platform. A file that exists but can't be read, though, *is* an error. Silently ignoring a broken file would leave you guessing why a setting isn't working.

### `.env` stays out of git

`.env` holds real secrets, so [.gitignore](../../.gitignore) excludes it. Instead, we commit a [`.env.example`](../../examples/hello/.env.example) with safe sample values, so new developers know which variables exist. The `!.env.example` line in `.gitignore` makes that one file the exception.

## 3. Writing a parser

A **parser** reads text and turns it into structured data. Ours reads `.env` lines and produces names and values. It's a good first parser: small, but with real rules.

### Reading line by line

```go
sc := bufio.NewScanner(r)
for n := 1; sc.Scan(); n++ {
	line := sc.Text()
	key, value, ok, err := parseLine(line, lookup)
	if err != nil {
		return fmt.Errorf("line %d: %w", n, err)
	}
	// ...
}
```

`bufio.Scanner` hands us one line at a time, without the newline. We count lines as we go so errors can say *where* the problem is. `%w` **wraps** the error: it adds context ("line 3:") while keeping the original error inside, so callers can still inspect it with `errors.Is` and `errors.As`.

A finished error reads like this, with each layer adding its part:

```
config: .env: line 3: expected KEY=value
```

> **Error messages are part of the user interface.** "invalid input" makes someone hunt; "`.env`: line 3: expected KEY=value" sends them straight to the fix.

### One line, step by step

`parseLine` works through a line in order:

1. Trim spaces. Skip it if it's empty or starts with `#`.
2. Remove a leading `export `, so files written for the shell work too.
3. Split at the first `=` with `strings.Cut`. No `=` means an error.
4. Check the name: letters, digits and `_`, not starting with a digit.
5. Read the value, which depends on how it starts:

| Value starts with | Example | Rules |
|---|---|---|
| `"` | `"line1\nline2"` | Escapes like `\n`, `\t`, `\"` work; `${NAME}` is replaced |
| `'` | `'p@ss$word#1'` | Kept exactly as written: no escapes, no `${NAME}` |
| anything else | `value # comment` | Spaces trimmed; ` #` starts a comment; `${NAME}` is replaced |

### `${NAME}` but not `$NAME`

`${NAME}` inserts another variable, so you can build values from others:

```dotenv
DB_HOST=127.0.0.1
DB_URL="postgres://${DB_HOST}:5432/app"
```

Shells also expand `$NAME` without braces, but we deliberately don't. Passwords often contain `$`, and `pa$$word` silently turning into `pa` would be a nasty bug. Requiring braces makes references explicit.

For a reference to work, the variable it refers to must already be set when its line is read. That's why `parse` takes an `emit` callback and calls it after *each* line instead of returning everything at the end: by the time line 2 is parsed, line 1's variable is already in the environment.

```go
func parse(r io.Reader, lookup func(string) (string, bool), emit func(key, value string) error) error
```

Passing functions in like this also keeps the parser ignorant of *where* variables live. That leads straight to the next section.

### A note on bytes and UTF-8

`parseDoubleQuoted` walks through the string one **byte** at a time (`s[i]`), not one character at a time. Isn't that wrong for text like `é` or `✓`, which take several bytes? It's safe here because of a clever property of UTF-8: the bytes of a multi-byte character are always 128 or above, so they can never be mistaken for `"`, `\` or `$`. We only look for those ASCII characters and copy every other byte as is, so multi-byte characters come through intact. There's a test for it: `KEY=dé✓`.

## 4. Testing with a fake environment

`LoadEnv` changes the process environment. If tests used the real one, a variable set in one test could leak into another and cause failures that come and go.

So the loader talks to a small interface instead of calling `os` directly:

```go
type environment interface {
	Lookup(key string) (string, bool)
	Set(key, value string) error
}
```

The real app uses `osEnv`, which calls `os.LookupEnv` and `os.Setenv`. Tests use `mapEnv`, a plain map ([config/dotenv_test.go](../../config/dotenv_test.go)):

```go
type mapEnv map[string]string

func (m mapEnv) Lookup(key string) (string, bool) { v, ok := m[key]; return v, ok }
func (m mapEnv) Set(key, value string) error      { m[key] = value; return nil }
```

In Go, a type satisfies an interface just by having the right methods; there's no `implements` keyword. That makes it cheap to define **small interfaces right where they're used**, often just to make code testable. This one is unexported: it's a private detail of the package.

For the few tests that do need the real environment, `t.Setenv` sets a variable and automatically restores it when the test ends.

### Table-driven tests

Look at `TestParseLine`. Instead of writing 24 separate tests, it lists cases in a table and runs one loop:

```go
tests := []struct {
	line  string
	key   string
	value string
}{
	{`KEY=value`, "KEY", "value"},
	{`COLOR=#fff`, "COLOR", "#fff"},
	{`PASSWORD=pa$$word`, "PASSWORD", "pa$$word"},
	// ...
}
for _, tt := range tests {
	// parse tt.line, compare with tt.key and tt.value
}
```

This is the most common testing style in Go. Adding a case is one line, and the table doubles as documentation of every rule the parser follows.

## 5. Struct tags

Reading variables one at a time with `config.Env("APP_PORT", "8080")` works, but every value comes back as a `string`. You'd have to convert ports to numbers and debug flags to booleans yourself, everywhere.

A better way: describe all your settings once, as a struct, and let GoTaurus fill it in.

```go
type Config struct {
	Name  string `env:"APP_NAME" default:"GoTaurus Hello"`
	Debug bool   `env:"APP_DEBUG" default:"false"`
	Port  int    `env:"APP_PORT" default:"8080"`
}
```

The text in backticks after each field is a **struct tag**. It's metadata: it doesn't change the field, but code can read it at runtime. You've already seen tags like `json:"name"`, which tell `encoding/json` what to call a field. Ours tell `config.Load` which variable to read, and what to do when it's missing.

A tag holds `key:"value"` pairs separated by spaces. Inside the `env` value we allow one option after a comma, `required`, just as `json` allows `,omitempty`.

## 6. Reflection

How can one function, `Load`, fill *any* struct, even one it has never seen? With **reflection**: code that inspects types and values while the program runs. Go's `reflect` package provides it.

### Getting at the struct

```go
func Load(dst any) error {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("config: Load needs a pointer to a struct, got %T", dst)
	}
	// ...
	loadStruct(v.Elem(), &errs)
```

Why a *pointer*? Go passes arguments by copying them. `Load(cfg)` would fill in a copy and throw it away; `Load(&cfg)` passes the address, so we can change the original. `v.Elem()` follows the pointer to the struct itself.

### Walking the fields

Reflection has two sides. A `reflect.Type` describes a type: its fields, their names and tags. A `reflect.Value` holds actual data you can read and change.

```go
t := v.Type()
for i := 0; i < t.NumField(); i++ {
	field := t.Field(i)          // Type side: name, type, tag
	fv := v.Field(i)             // Value side: the field's data

	tag, hasTag := field.Tag.Lookup("env")
	// ... read the variable, then:
	setValue(fv, value)
}
```

`loadStruct` skips unexported (lowercase) fields, since reflection isn't allowed to set them, and calls itself on nested structs with no tag. That's **recursion**, and it's what lets you group settings: `cfg.Database.URL`.

### Setting a value by its kind

`setValue` looks at the field's **kind**, the basic shape of its type, and parses the string to match:

```go
switch t.Kind() {
case reflect.String:
	v.SetString(s)
case reflect.Bool:
	b, err := strconv.ParseBool(s)
	// ...
	v.SetBool(b)
case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
	n, err := strconv.ParseInt(s, 10, t.Bits())
	// ...
	v.SetInt(n)
```

Two details matter here:

- **`t.Bits()` catches overflow.** A `uint8` holds 0 to 255. Passing its size, 8 bits, to `ParseUint` makes `"300"` an error instead of silently wrapping around to 44.
- **`time.Duration` is checked first.** A Duration is an `int64` underneath, so its kind is `Int64`. If we checked kinds first, `"30s"` would fail as a number. Checking for the exact type before the general kind fixes that.

### Should you use reflection?

Reflection is powerful but has costs. It's slower than normal code, and mistakes show up when the program runs instead of when it compiles. A good rule: use it at the edges, for jobs like decoding JSON or loading config, and keep it out of code that runs on every request. `Load` runs once, at startup, so the speed doesn't matter, and it removes a lot of repetitive conversion code from every app.

## 7. Reporting every problem at once

Most code returns the first error it finds. For configuration that's annoying: you fix `APP_PORT`, restart, and only then learn `DATABASE_URL` is missing too.

So `Load` keeps going. Every problem is added to a slice, and at the end `errors.Join` combines them into one error:

```go
var errs []error
loadStruct(v.Elem(), &errs)
return errors.Join(errs...) // nil if errs is empty
```

The result prints one problem per line:

```
config: APP_PORT: "eighty" is not a valid int
config: DATABASE_URL is required
```

`&errs` passes a pointer to the slice, so the recursive calls for nested structs add to the same list.

### Fail at startup, not at 3 a.m.

Because the app calls `Load` before it starts serving, a bad setting stops it immediately, with a clear message, while you're watching the deploy. The alternative is an app that starts "fine" and crashes hours later on the first request that needs the database.

## 8. Debug mode

When something breaks while you're developing, you want to see *why*. Laravel's `APP_DEBUG=true` shows the full error on the page. GoTaurus now has the same switch, `App.Debug`, and `DefaultErrorHandler` ([errors.go](../../errors.go)) uses it:

```go
body := Map{"message": message}
if c.App().Debug && cause != nil {
	body["error"] = cause.Error()
}
```

```json
{"message": "Internal Server Error", "error": "dial tcp 127.0.0.1:5432: connection refused"}
```

**Never turn it on in production.** Error details are a gift to attackers. A stack trace reveals your file layout and library versions; a database error can reveal table names, queries or a server address. Real companies have leaked data this way through a forgotten debug flag.

That's why debug mode is off by default, and why the example reads it from `APP_DEBUG` with a default of `false`: production gets the safe setting unless someone deliberately turns it on.

## 9. Putting it together

The [hello example](../../examples/hello/main.go) now starts like a real app:

```go
func main() {
	if err := config.LoadEnv(); err != nil { // 1. .env → environment
		log.Fatal(err)
	}
	var cfg Config
	if err := config.Load(&cfg); err != nil { // 2. environment → Config
		log.Fatal(err)
	}

	app := gotaurus.New()
	app.Debug = cfg.Debug // 3. Config → the app
	// ... routes ...
	if err := app.Run(fmt.Sprintf(":%d", cfg.Port)); err != nil {
		log.Fatal(err)
	}
}
```

Try each case yourself:

```sh
cd examples/hello

go run .                         # no .env: the defaults, debug off

cp .env.example .env
go run .                         # the .env values, debug on
curl localhost:8080/panic        # the panic's details appear in the response

APP_PORT=9090 go run .           # the shell beats the file: port 9090

APP_PORT=eighty go run .         # stops with a clear error
```

---

## 10. Your turn

If you haven't done the exercises from [Lesson 1](01-foundation.md#10-your-turn) yet, start with those.

### Exercise 1: `EnvBool` (easy)

Add a helper to [config/config.go](../../config/config.go) that reads a variable as a boolean:

```go
debug := config.EnvBool("APP_DEBUG", false)
```

It should return the fallback when the variable is unset, empty or not a valid boolean. Hint: `strconv.ParseBool`. Add a test like `TestEnv` in [config/config_test.go](../../config/config_test.go).

### Exercise 2: friendlier booleans (medium)

Many config files write `APP_DEBUG=yes` or `MAINTENANCE=on`. Make boolean fields in `Load` also accept `yes`, `no`, `on` and `off`, in any letter case.

Try **test-first** this time: add the new cases to a test, run `go test ./config/` and watch it fail, then change `setValue` until it passes. Don't forget to update the error message, so users know which words are allowed.

### Exercise 3: think about it (no code)

`LoadEnv` skips files that don't exist. When could that hide a real mistake? (Think about a typo in a file name.) How could the API let a user say "this file must exist"? Sketch the function signature you'd add, and think about how its name should make the difference clear.

When you're done, run `gofmt -l .`, `go vet ./...` and `go test -race ./...`, then open a pull request.

---

**Next lesson:** [Validation](03-validation.md): checking user input with Laravel-style rules like `required|email|max:255`.

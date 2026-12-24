package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mapEnv is a fake environment, so tests don't touch the real one.
type mapEnv map[string]string

func (m mapEnv) Lookup(key string) (string, bool) { v, ok := m[key]; return v, ok }
func (m mapEnv) Set(key, value string) error      { m[key] = value; return nil }

func TestParseLine(t *testing.T) {
	vars := mapEnv{"HOST": "localhost", "PORT": "5432"}

	tests := []struct {
		line  string
		key   string
		value string
	}{
		{`KEY=value`, "KEY", "value"},
		{`export KEY=value`, "KEY", "value"},
		{`  KEY = value  `, "KEY", "value"},
		{`KEY=`, "KEY", ""},
		{`KEY=a b c`, "KEY", "a b c"},
		{`KEY=value # a comment`, "KEY", "value"},
		{`KEY= # only a comment`, "KEY", ""},
		{`COLOR=#fff`, "COLOR", "#fff"},
		{`KEY=a#b`, "KEY", "a#b"},
		{`KEY="hello world"`, "KEY", "hello world"},
		{`KEY="a # not a comment"`, "KEY", "a # not a comment"},
		{`KEY="line1\nline2"`, "KEY", "line1\nline2"},
		{`KEY="say \"hi\""`, "KEY", `say "hi"`},
		{`KEY="back\\slash"`, "KEY", `back\slash`},
		{`KEY="quoted" # comment`, "KEY", "quoted"},
		{`KEY='raw \n ${HOST} $x'`, "KEY", `raw \n ${HOST} $x`},
		{`URL="${HOST}:${PORT}"`, "URL", "localhost:5432"},
		{`URL=${HOST}/db`, "URL", "localhost/db"},
		{`KEY="\${HOST}"`, "KEY", "${HOST}"},
		{`PASSWORD=pa$$word`, "PASSWORD", "pa$$word"},
		{`KEY=$HOST`, "KEY", "$HOST"},
		{`KEY=${MISSING}`, "KEY", ""},
		{`KEY=${not closed`, "KEY", "${not closed"},
		{`KEY=dé✓`, "KEY", "dé✓"},
	}
	for _, tt := range tests {
		key, value, ok, err := parseLine(tt.line, vars.Lookup)
		if err != nil || !ok {
			t.Errorf("parseLine(%s): ok=%v err=%v", tt.line, ok, err)
			continue
		}
		if key != tt.key || value != tt.value {
			t.Errorf("parseLine(%s) = %q, %q; want %q, %q", tt.line, key, value, tt.key, tt.value)
		}
	}
}

func TestParseLineSkipsBlanksAndComments(t *testing.T) {
	for _, line := range []string{"", "   ", "# comment", "  # indented comment"} {
		if _, _, ok, err := parseLine(line, mapEnv{}.Lookup); ok || err != nil {
			t.Errorf("parseLine(%q): ok=%v err=%v, want skipped", line, ok, err)
		}
	}
}

func TestParseLineErrors(t *testing.T) {
	tests := []struct{ line, want string }{
		{`JUST_TEXT`, "expected KEY=value"},
		{`1KEY=x`, "not a valid variable name"},
		{`MY-KEY=x`, "not a valid variable name"},
		{`=x`, "not a valid variable name"},
		{`KEY="unclosed`, `missing closing " quote`},
		{`KEY='unclosed`, "missing closing ' quote"},
		{`KEY="a" b`, "after the closing quote"},
	}
	for _, tt := range tests {
		_, _, _, err := parseLine(tt.line, mapEnv{}.Lookup)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("parseLine(%s) error = %v, want it to contain %q", tt.line, err, tt.want)
		}
	}
}

// writeFile creates a file in a temporary directory and returns its path.
func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadEnvPrecedence(t *testing.T) {
	local := writeFile(t, ".env.local", "APP_ENV=local\n")
	base := writeFile(t, ".env", `
# Shared settings
APP_ENV=production
APP_NAME=GoTaurus
DB_HOST=127.0.0.1
DB_URL="postgres://${DB_HOST}:5432/app"
APP_PORT=
`)
	env := mapEnv{
		"DB_HOST":  "db.internal", // set by the system: wins over the file
		"APP_PORT": "",            // empty counts as unset: the file fills it
	}

	if err := loadEnv(env, []string{local, base}); err != nil {
		t.Fatal(err)
	}

	want := mapEnv{
		"APP_ENV":  "local", // the first file wins
		"APP_NAME": "GoTaurus",
		"DB_HOST":  "db.internal",
		"DB_URL":   "postgres://db.internal:5432/app",
		"APP_PORT": "",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
}

func TestLoadEnvSkipsMissingFiles(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.env")
	if err := loadEnv(mapEnv{}, []string{missing}); err != nil {
		t.Fatalf("missing file: %v, want nil", err)
	}
}

func TestLoadEnvErrorNamesFileAndLine(t *testing.T) {
	path := writeFile(t, ".env", "A=1\n\nBROKEN LINE\n")
	err := loadEnv(mapEnv{}, []string{path})
	if err == nil || !strings.Contains(err.Error(), path+": line 3: expected KEY=value") {
		t.Fatalf("error = %v, want the file and line 3", err)
	}
}

func TestLoadEnvWindowsFile(t *testing.T) {
	path := writeFile(t, ".env", "\uFEFFAPP_NAME=GoTaurus\r\nAPP_ENV=\"local\"\r\n")
	env := mapEnv{}
	if err := loadEnv(env, []string{path}); err != nil {
		t.Fatal(err)
	}
	if env["APP_NAME"] != "GoTaurus" || env["APP_ENV"] != "local" {
		t.Fatalf("got %v", env)
	}
}

func TestLoadEnvSetsProcessEnvironment(t *testing.T) {
	const key = "GOTAURUS_TEST_LOADENV"
	t.Setenv(key, "") // restores the variable when the test ends
	os.Unsetenv(key)

	path := writeFile(t, ".env", key+"=from-file\n")
	if err := LoadEnv(path); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv(key); got != "from-file" {
		t.Fatalf("%s = %q, want %q", key, got, "from-file")
	}
}

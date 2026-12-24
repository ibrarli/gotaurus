package config

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
)

// LoadEnv reads .env files and adds their variables to the process
// environment, where Env and Load can read them. With no arguments it
// reads ".env" in the current directory.
//
// A variable that is already set is never changed. So variables set
// outside the app, by the shell, Docker or a hosting platform, win over the
// files. And when several files set the same variable, the first file wins:
//
//	config.LoadEnv(".env.local", ".env") // .env.local overrides .env
//
// Files that don't exist are skipped, because in production settings
// usually come from the real environment and there is no .env file. A line
// that can't be read is an error that names the file and line.
//
// The file format:
//
//	# A comment
//	APP_NAME=GoTaurus             # unquoted; a # after a space starts a comment
//	APP_URL="http://localhost"    # double quotes allow \n, \t, \" and \\
//	DB_PASSWORD='p@ss$word#1'     # single quotes keep everything as written
//	DB_URL="${DB_HOST}:5432"      # ${NAME} inserts another variable
//	export APP_ENV=local          # a leading "export" is allowed
func LoadEnv(files ...string) error {
	return loadEnv(osEnv{}, files)
}

// environment is where LoadEnv reads and writes variables. The real one is
// the process environment; tests use a map, so they don't change the
// environment of the test process.
type environment interface {
	Lookup(key string) (string, bool)
	Set(key, value string) error
}

type osEnv struct{}

func (osEnv) Lookup(key string) (string, bool) { return os.LookupEnv(key) }
func (osEnv) Set(key, value string) error      { return os.Setenv(key, value) }

func loadEnv(env environment, files []string) error {
	if len(files) == 0 {
		files = []string{".env"}
	}
	for _, name := range files {
		if err := loadFile(env, name); err != nil {
			return err
		}
	}
	return nil
}

func loadFile(env environment, name string) error {
	f, err := os.Open(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	defer f.Close()

	err = parse(f, env.Lookup, func(key, value string) error {
		if isSet(env, key) {
			return nil // already set: the environment wins
		}
		return env.Set(key, value)
	})
	if err != nil {
		return fmt.Errorf("config: %s: %w", name, err)
	}
	return nil
}

// isSet reports whether key has a value. An empty variable counts as unset,
// here and in Load, so "APP_PORT=" behaves the same as no APP_PORT at all.
func isSet(env environment, key string) bool {
	v, ok := env.Lookup(key)
	return ok && v != ""
}

// parse reads .env lines from r and calls emit for each variable, in order.
// lookup resolves ${NAME} references. Because emit runs before the next
// line is read, a line can refer to a variable from an earlier line.
func parse(r io.Reader, lookup func(string) (string, bool), emit func(key, value string) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)

	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if n == 1 {
			line = strings.TrimPrefix(line, "\uFEFF") // byte order mark some editors add
		}
		key, value, ok, err := parseLine(line, lookup)
		if err != nil {
			return fmt.Errorf("line %d: %w", n, err)
		}
		if !ok {
			continue // a blank line or a comment
		}
		if err := emit(key, value); err != nil {
			return err
		}
	}
	return sc.Err()
}

// parseLine reads one line. ok is false for blank lines and comments.
func parseLine(line string, lookup func(string) (string, bool)) (key, value string, ok bool, err error) {
	line = strings.TrimSpace(line) // also drops the \r of Windows line endings
	if line == "" || line[0] == '#' {
		return "", "", false, nil
	}
	line = strings.TrimPrefix(line, "export ")

	name, rest, found := strings.Cut(line, "=")
	if !found {
		return "", "", false, errors.New("expected KEY=value")
	}
	key = strings.TrimSpace(name)
	if !validName(key) {
		return "", "", false, fmt.Errorf("%q is not a valid variable name", key)
	}

	value, err = parseValue(rest, lookup)
	if err != nil {
		return "", "", false, fmt.Errorf("%s: %w", key, err)
	}
	return key, value, true, nil
}

// parseValue reads everything after the "=".
func parseValue(rest string, lookup func(string) (string, bool)) (string, error) {
	s := strings.TrimLeft(rest, " \t")
	switch {
	case strings.HasPrefix(s, `"`):
		return parseDoubleQuoted(s[1:], lookup)

	case strings.HasPrefix(s, "'"):
		end := strings.IndexByte(s[1:], '\'')
		if end < 0 {
			return "", errors.New("missing closing ' quote")
		}
		if err := checkAfterQuote(s[1+end+1:]); err != nil {
			return "", err
		}
		return s[1 : 1+end], nil // single quotes: no escapes, no ${NAME}

	default:
		// Unquoted. A # after a space or tab starts a comment; a # anywhere
		// else, as in COLOR=#fff, is part of the value.
		for i := 1; i < len(rest); i++ {
			if rest[i] == '#' && (rest[i-1] == ' ' || rest[i-1] == '\t') {
				rest = rest[:i]
				break
			}
		}
		return expand(strings.TrimSpace(rest), lookup), nil
	}
}

// parseDoubleQuoted reads a value after its opening ", handling escapes and
// ${NAME} references up to the closing ".
func parseDoubleQuoted(s string, lookup func(string) (string, bool)) (string, error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch ch := s[i]; ch {
		case '"':
			if err := checkAfterQuote(s[i+1:]); err != nil {
				return "", err
			}
			return b.String(), nil

		case '\\':
			if i+1 == len(s) {
				b.WriteByte(ch)
				continue
			}
			i++
			switch next := s[i]; next {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"', '\\', '$':
				b.WriteByte(next)
			default:
				b.WriteByte('\\')
				b.WriteByte(next)
			}

		case '$':
			if name, n, ok := varRef(s[i:]); ok {
				v, _ := lookup(name)
				b.WriteString(v)
				i += n - 1
				continue
			}
			b.WriteByte(ch)

		default:
			b.WriteByte(ch)
		}
	}
	return "", errors.New(`missing closing " quote`)
}

// checkAfterQuote allows only spaces and a comment after a closing quote.
func checkAfterQuote(s string) error {
	s = strings.TrimSpace(s)
	if s == "" || s[0] == '#' {
		return nil
	}
	return fmt.Errorf("unexpected %q after the closing quote", s)
}

// expand replaces each ${NAME} in s with the variable's value, or with ""
// if it is unset. A $ without braces is left alone, so passwords that
// contain $ survive.
func expand(s string, lookup func(string) (string, bool)) string {
	if !strings.Contains(s, "${") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, "${")
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		name, n, ok := varRef(s[i:])
		if !ok {
			b.WriteString(s[:i+2])
			s = s[i+2:]
			continue
		}
		v, _ := lookup(name)
		b.WriteString(s[:i])
		b.WriteString(v)
		s = s[i+n:]
	}
}

// varRef reads a ${NAME} reference at the start of s. It returns NAME and
// the length of the whole reference.
func varRef(s string) (name string, n int, ok bool) {
	if !strings.HasPrefix(s, "${") {
		return "", 0, false
	}
	end := strings.IndexByte(s, '}')
	if end < 0 || !validName(s[2:end]) {
		return "", 0, false
	}
	return s[2:end], end + 1, true
}

// validName reports whether s is a valid variable name: letters, digits and
// underscores, not starting with a digit.
func validName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

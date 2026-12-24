// Package config reads an app's settings from environment variables and
// .env files, in the spirit of Laravel's env() and config() helpers.
//
// Describe your settings as a struct, read the .env file, then fill the
// struct. Each field names its variable in an `env` tag:
//
//	type Config struct {
//		Name     string        `env:"APP_NAME" default:"GoTaurus"`
//		Debug    bool          `env:"APP_DEBUG"`
//		Port     int           `env:"APP_PORT" default:"8080"`
//		Timeout  time.Duration `env:"APP_TIMEOUT" default:"30s"`
//		Database struct {
//			URL string `env:"DATABASE_URL,required"`
//		}
//	}
//
//	if err := config.LoadEnv(); err != nil {
//		log.Fatal(err)
//	}
//	var cfg Config
//	if err := config.Load(&cfg); err != nil {
//		log.Fatal(err) // lists every missing or invalid setting at once
//	}
package config

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Env returns the environment variable key, or fallback if it is unset or
// empty. It's the quick way to read one setting, like Laravel's env():
//
//	name := config.Env("APP_NAME", "GoTaurus")
//
// For typed settings such as numbers and booleans, use Load.
func Env(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

// Load fills the struct that dst points to from environment variables.
//
// Each field's `env` tag names its variable. Add ",required" to make a
// missing variable an error, and a `default` tag for the value to use when
// the variable is unset or empty:
//
//	Port int    `env:"APP_PORT" default:"8080"`
//	Key  string `env:"APP_KEY,required"`
//
// A field with no `env` tag is skipped, unless it is a struct: then Load
// fills its fields too, so settings can be grouped. A field whose variable
// is unset and has no default keeps the value it already had, so you can
// also set defaults in Go before calling Load.
//
// Supported field types: string, bool, all int, uint and float types,
// time.Duration ("30s", "5m"), []byte, and slices of those, written as
// comma-separated lists ("a,b,c").
//
// Load checks every field before it returns, and its error lists every
// problem, so you can fix them all in one go.
func Load(dst any) error {
	v := reflect.ValueOf(dst)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("config: Load needs a pointer to a struct, got %T", dst)
	}
	var errs []error
	loadStruct(v.Elem(), &errs)
	return errors.Join(errs...)
}

// loadStruct fills the fields of the struct v, adding any problems to errs.
func loadStruct(v reflect.Value, errs *[]error) {
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if !field.IsExported() {
			continue // Go doesn't let us set unexported fields
		}
		fv := v.Field(i)

		tag, hasTag := field.Tag.Lookup("env")
		if !hasTag {
			if fv.Kind() == reflect.Struct {
				loadStruct(fv, errs) // a group of settings
			}
			continue
		}

		name, option, _ := strings.Cut(tag, ",")
		if name == "" || (option != "" && option != "required") {
			*errs = append(*errs, fmt.Errorf("config: field %s has an invalid env tag %q", field.Name, tag))
			continue
		}

		value, ok := os.LookupEnv(name)
		if !ok || value == "" {
			def, hasDefault := field.Tag.Lookup("default")
			switch {
			case hasDefault:
				value = def
			case option == "required":
				*errs = append(*errs, fmt.Errorf("config: %s is required", name))
				continue
			default:
				continue // keep the field's current value
			}
		}

		if err := setValue(fv, value); err != nil {
			*errs = append(*errs, fmt.Errorf("config: %s: %w", name, err))
		}
	}
}

var durationType = reflect.TypeOf(time.Duration(0))

// setValue parses s into v according to v's type.
func setValue(v reflect.Value, s string) error {
	t := v.Type()

	// time.Duration is an int64 underneath, so check for it before ints.
	if t == durationType {
		d, err := time.ParseDuration(s)
		if err != nil {
			return fmt.Errorf("%q is not a duration, such as 30s, 5m or 1h", s)
		}
		v.SetInt(int64(d))
		return nil
	}

	switch t.Kind() {
	case reflect.String:
		v.SetString(s)

	case reflect.Bool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return fmt.Errorf("%q is not true or false", s)
		}
		v.SetBool(b)

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(s, 10, t.Bits())
		if err != nil {
			return fmt.Errorf("%q is not a valid %s", s, t)
		}
		v.SetInt(n)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(s, 10, t.Bits())
		if err != nil {
			return fmt.Errorf("%q is not a valid %s", s, t)
		}
		v.SetUint(n)

	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(s, t.Bits())
		if err != nil {
			return fmt.Errorf("%q is not a valid %s", s, t)
		}
		v.SetFloat(f)

	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			v.SetBytes([]byte(s)) // []byte holds the value as is, e.g. a key
			return nil
		}
		parts := strings.Split(s, ",")
		list := reflect.MakeSlice(t, 0, len(parts))
		for _, part := range parts {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			item := reflect.New(t.Elem()).Elem()
			if err := setValue(item, part); err != nil {
				return err
			}
			list = reflect.Append(list, item)
		}
		v.Set(list)

	default:
		return fmt.Errorf("fields of type %s are not supported", t)
	}
	return nil
}

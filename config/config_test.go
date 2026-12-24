package config_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ibrarli/gotaurus/config"
)

func TestEnv(t *testing.T) {
	t.Setenv("GT_NAME", "Taurus")
	t.Setenv("GT_EMPTY", "")

	if got := config.Env("GT_NAME", "x"); got != "Taurus" {
		t.Errorf("set: got %q", got)
	}
	if got := config.Env("GT_EMPTY", "fallback"); got != "fallback" {
		t.Errorf("empty: got %q, want the fallback", got)
	}
	if got := config.Env("GT_MISSING_VARIABLE", "fallback"); got != "fallback" {
		t.Errorf("missing: got %q, want the fallback", got)
	}
}

type appConfig struct {
	Name    string        `env:"GT_APP_NAME" default:"GoTaurus"`
	Debug   bool          `env:"GT_APP_DEBUG"`
	Port    int           `env:"GT_APP_PORT" default:"8080"`
	Workers uint8         `env:"GT_WORKERS"`
	Ratio   float64       `env:"GT_RATIO"`
	Timeout time.Duration `env:"GT_TIMEOUT" default:"30s"`
	Hosts   []string      `env:"GT_HOSTS"`
	Ports   []int         `env:"GT_PORTS"`
	Key     []byte        `env:"GT_KEY,required"`
	Region  string        `env:"GT_REGION"`

	Database struct {
		URL      string `env:"GT_DATABASE_URL,required"`
		MaxConns int    `env:"GT_DB_MAX_CONNS" default:"10"`
	}

	Ignored string // no tag: Load leaves it alone
	secret  string `env:"GT_SECRET"` // unexported: Load can't set it
}

func TestLoad(t *testing.T) {
	t.Setenv("GT_APP_DEBUG", "true")
	t.Setenv("GT_APP_PORT", "3000")
	t.Setenv("GT_WORKERS", "4")
	t.Setenv("GT_RATIO", "0.75")
	t.Setenv("GT_HOSTS", "a.example.com, b.example.com,")
	t.Setenv("GT_PORTS", "80,443")
	t.Setenv("GT_KEY", "base64:abc")
	t.Setenv("GT_DATABASE_URL", "postgres://localhost/app")
	t.Setenv("GT_SECRET", "not for unexported fields")

	cfg := appConfig{Region: "eu-west", Ignored: "kept"} // defaults set in Go
	if err := config.Load(&cfg); err != nil {
		t.Fatal(err)
	}

	if cfg.Name != "GoTaurus" || !cfg.Debug || cfg.Port != 3000 || cfg.Workers != 4 || cfg.Ratio != 0.75 {
		t.Errorf("scalars: %+v", cfg)
	}
	if cfg.Timeout != 30*time.Second {
		t.Errorf("Timeout = %v, want 30s", cfg.Timeout)
	}
	if !reflect.DeepEqual(cfg.Hosts, []string{"a.example.com", "b.example.com"}) {
		t.Errorf("Hosts = %q", cfg.Hosts)
	}
	if !reflect.DeepEqual(cfg.Ports, []int{80, 443}) {
		t.Errorf("Ports = %v", cfg.Ports)
	}
	if string(cfg.Key) != "base64:abc" {
		t.Errorf("Key = %q", cfg.Key)
	}
	if cfg.Region != "eu-west" || cfg.Ignored != "kept" || cfg.secret != "" {
		t.Errorf("untouched fields changed: %+v", cfg)
	}
	if cfg.Database.URL != "postgres://localhost/app" || cfg.Database.MaxConns != 10 {
		t.Errorf("Database = %+v", cfg.Database)
	}
}

func TestLoadEmptyMeansUnset(t *testing.T) {
	t.Setenv("GT_APP_PORT", "")
	var cfg struct {
		Port int `env:"GT_APP_PORT" default:"8080"`
	}
	if err := config.Load(&cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Port != 8080 {
		t.Fatalf("Port = %d, want the default 8080", cfg.Port)
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	t.Setenv("GT_APP_PORT", "eighty")
	t.Setenv("GT_APP_DEBUG", "maybe")
	t.Setenv("GT_TIMEOUT", "soon")
	t.Setenv("GT_WORKERS", "300") // too big for a uint8

	var cfg appConfig
	err := config.Load(&cfg)
	if err == nil {
		t.Fatal("Load returned nil, want errors")
	}
	for _, want := range []string{
		`config: GT_APP_PORT: "eighty" is not a valid int`,
		`config: GT_APP_DEBUG: "maybe" is not true or false`,
		`config: GT_TIMEOUT: "soon" is not a duration`,
		`config: GT_WORKERS: "300" is not a valid uint8`,
		`config: GT_KEY is required`,
		`config: GT_DATABASE_URL is required`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error is missing %q; got:\n%v", want, err)
		}
	}
}

func TestLoadRejectsBadInput(t *testing.T) {
	var cfg appConfig
	for _, dst := range []any{nil, cfg, new(int), (*appConfig)(nil)} {
		if err := config.Load(dst); err == nil || !strings.Contains(err.Error(), "pointer to a struct") {
			t.Errorf("Load(%T) error = %v", dst, err)
		}
	}

	var bad struct {
		Tags map[string]string `env:"GT_TAGS" default:"a=b"`
		Typo string            `env:"GT_X,requird"`
	}
	err := config.Load(&bad)
	if err == nil || !strings.Contains(err.Error(), "not supported") || !strings.Contains(err.Error(), "invalid env tag") {
		t.Fatalf("error = %v", err)
	}
}

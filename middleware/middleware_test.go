package middleware_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ibrarli/gotaurus"
	"github.com/ibrarli/gotaurus/middleware"
)

func TestRecoverTurnsPanicInto500(t *testing.T) {
	var logs bytes.Buffer
	app := gotaurus.New()
	app.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	app.Use(middleware.Recover())
	app.Get("/boom", func(c *gotaurus.Context) error { panic("kaboom") })

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "kaboom") {
		t.Fatal("panic message leaked to the client")
	}
	if !strings.Contains(logs.String(), "panic: kaboom") {
		t.Fatalf("panic was not logged:\n%s", logs.String())
	}
}

func TestLoggerLogsFinalStatus(t *testing.T) {
	var logs bytes.Buffer
	app := gotaurus.New()
	app.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	app.Use(middleware.Logger(), middleware.Recover())
	app.Get("/users/{id}", func(c *gotaurus.Context) error {
		return gotaurus.Abort(http.StatusNotFound, "User not found.")
	})
	app.Get("/boom", func(c *gotaurus.Context) error { panic("kaboom") })

	for _, tt := range []struct {
		path   string
		status string
	}{
		{"/users/7", "status=404"},
		{"/missing", "status=404"},
		{"/boom", "status=500"},
	} {
		logs.Reset()
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest("GET", tt.path, nil))

		line := logs.String()
		if !strings.Contains(line, "msg=request") || !strings.Contains(line, tt.status) {
			t.Errorf("GET %s logged %q, want a request line with %s", tt.path, line, tt.status)
		}
		if strings.Count(line, "msg=request") != 1 {
			t.Errorf("GET %s logged %d request lines, want 1", tt.path, strings.Count(line, "msg=request"))
		}
	}
}

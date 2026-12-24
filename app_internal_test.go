package gotaurus

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestJoinPaths(t *testing.T) {
	tests := []struct{ prefix, path, want string }{
		{"", "/", "/"},
		{"", "", "/"},
		{"", "/users", "/users"},
		{"", "users/", "/users"},
		{"/api", "/", "/api"},
		{"/api/", "/v1/", "/api/v1"},
		{"/", "/x", "/x"},
	}
	for _, tt := range tests {
		if got := joinPaths(tt.prefix, tt.path); got != tt.want {
			t.Errorf("joinPaths(%q, %q) = %q, want %q", tt.prefix, tt.path, got, tt.want)
		}
	}
}

func TestServeAndGracefulShutdown(t *testing.T) {
	app := New()
	app.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	app.Get("/", func(c *Context) error { return c.String(200, "up") })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- app.serve(ctx, ln, &out) }()

	res, err := http.Get("http://" + ln.Addr().String() + "/")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "up" {
		t.Fatalf("body = %q, want %q", body, "up")
	}

	cancel() // what Ctrl+C does in Run
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve returned %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server did not shut down")
	}

	if !strings.Contains(out.String(), "Listening on http://127.0.0.1:") {
		t.Fatalf("banner missing address:\n%s", out.String())
	}
}

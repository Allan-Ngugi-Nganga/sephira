package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDialableAddr(t *testing.T) {
	cases := map[string]string{
		"127.0.0.1:7837": "127.0.0.1:7837",
		"0.0.0.0:7837":   "127.0.0.1:7837",
		":7837":          "127.0.0.1:7837",
		"[::]:7837":      "127.0.0.1:7837",
		"garbage":        "garbage",
	}
	for in, want := range cases {
		if got := dialableAddr(in); got != want {
			t.Fatalf("dialableAddr(%q) = %q, want %q", in, got, want)
		}
	}
}

// lockedBuffer lets the goroutine running runServe write while the test reads.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func TestServeStartsAndStops(t *testing.T) {
	// Reserve a free loopback port, then give it to runServe.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	dbPath := filepath.Join(t.TempDir(), "serve.db")
	ctx, cancel := context.WithCancel(context.Background())
	var out lockedBuffer
	done := make(chan error, 1)
	go func() { done <- runServe(ctx, []string{"-db", dbPath, "-addr", addr}, &out) }()

	client := &http.Client{Timeout: time.Second}
	var lastErr error
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := client.Get("http://" + addr + "/healthz")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == 200 && strings.Contains(string(body), `"status":"ok"`) {
				lastErr = nil
				break
			}
			lastErr = err
		} else {
			lastErr = err
		}
		time.Sleep(25 * time.Millisecond)
	}
	if lastErr != nil {
		cancel()
		t.Fatalf("healthz never came up: %v (output %q)", lastErr, out.String())
	}

	// The metadata document uses the derived issuer.
	resp, err := client.Get("http://" + addr + "/.well-known/oauth-authorization-server")
	if err != nil {
		t.Fatalf("metadata: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `"issuer":"http://`+addr+`"`) {
		t.Fatalf("metadata issuer missing: %s", body)
	}

	// The signing key was created beside the database with 0600.
	fi, err := os.Stat(filepath.Join(filepath.Dir(dbPath), "oauth-signing.key"))
	if err != nil {
		t.Fatalf("signing key: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("signing key mode = %o", fi.Mode().Perm())
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runServe returned %v", err)
		}
	case <-time.After(6 * time.Second):
		t.Fatalf("runServe did not stop after cancel")
	}
	if !strings.Contains(out.String(), "sephira http listening on") {
		t.Fatalf("startup line missing: %q", out.String())
	}
}

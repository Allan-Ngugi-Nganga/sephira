package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidAccountID(t *testing.T) {
	for _, id := range []string{"usr_0123456789ab", "usr_ffffffffffff"} {
		if !validAccountID(id) {
			t.Fatalf("validAccountID(%q) = false", id)
		}
	}
	for _, id := range []string{"", "usr_", "usr_short", "usr_0123456789abc", "usr_0123456789ag", "../usr_0123456789ab", "usr_local", "usr_0123456789ab/x"} {
		if validAccountID(id) {
			t.Fatalf("validAccountID(%q) = true", id)
		}
	}
}

func TestAccountStores(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	a := &accountStores{root: root}
	id := "usr_0123456789ab"
	st1, err := a.get(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "users", id, "sephira.db")); err != nil {
		t.Fatalf("db file: %v", err)
	}
	st2, err := a.get(ctx, id)
	if err != nil || st1 != st2 {
		t.Fatalf("second get did not reuse the handle: %v %v", st1 == st2, err)
	}
	for _, bad := range []string{"../escape", "usr_local", "", "usr_zzzzzzzzzzzz"} {
		if _, err := a.get(ctx, bad); err == nil {
			t.Fatalf("get(%q) succeeded", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "users", "..", "escape", "sephira.db")); err == nil {
		t.Fatalf("path traversal created a store")
	}
	a.closeAll()
}

func TestServeHostedStartsAndStops(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "control.db")
	ctx, cancel := context.WithCancel(context.Background())
	var out lockedBuffer
	done := make(chan error, 1)
	go func() {
		done <- runServe(ctx, []string{"-db", dbPath, "-addr", addr, "-hosted", "-data-dir", filepath.Join(dir, "hosted")}, &out)
	}()

	base := "http://" + addr
	deadline := time.Now().Add(5 * time.Second)
	resp, err := http.Get(base + "/healthz")
	for err != nil && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
		resp, err = http.Get(base + "/healthz")
	}
	if err != nil {
		cancel()
		t.Fatalf("healthz never came up: %v (%s)", err, out.String())
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"status":"ok"`) {
		cancel()
		t.Fatalf("healthz: %d %s", resp.StatusCode, body)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err = client.Get(base + "/")
	if err != nil {
		cancel()
		t.Fatalf("home: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/login" {
		cancel()
		t.Fatalf("signed-out home: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, err = client.PostForm(base+"/signup", url.Values{"email": {"host@example.com"}, "name": {"Host"}, "password": {"hunter2hunter2"}, "next": {"/"}})
	if err != nil {
		cancel()
		t.Fatalf("signup: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		cancel()
		t.Fatalf("signup: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, err = client.Get(base + "/")
	if err != nil {
		cancel()
		t.Fatalf("home after signup: %v", err)
	}
	home, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(home), "host@example.com") {
		cancel()
		t.Fatalf("home after signup: %d %s", resp.StatusCode, home)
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
	if !strings.Contains(out.String(), "hosted mode:") {
		t.Fatalf("startup line missing: %q", out.String())
	}
}

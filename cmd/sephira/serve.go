package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/httpapi"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/oauth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// runServe starts the HTTP surface: OAuth endpoints, MCP over Streamable HTTP,
// /bundle and /healthz.
func runServe(ctx context.Context, args []string, out io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	dbPath := fs.String("db", "", "database path (default store.DefaultPath)")
	addr := fs.String("addr", "127.0.0.1:7837", "listen address")
	issuer := fs.String("issuer", "", "public base URL (default http://<addr>)")
	keyPath := fs.String("key", "", "Ed25519 signing key file (default <db dir>/oauth-signing.key)")
	name := fs.String("name", "", "display name for the profile scope and /userinfo (optional)")
	hosted := fs.Bool("hosted", false, "multi-account mode: sign-up/login pages and one data store per account")
	dataDir := fs.String("data-dir", "", "hosted data directory (default <db dir>/hosted)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	path := *dbPath
	if path == "" {
		var err error
		path, err = store.DefaultPath()
		if err != nil {
			return fmt.Errorf("db path: %w", err)
		}
	}
	st, err := store.Open(ctx, path)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer st.Close()
	key := *keyPath
	if key == "" {
		key = filepath.Join(filepath.Dir(path), "oauth-signing.key")
	}
	signer, err := oauth.LoadOrCreateSigner(key)
	if err != nil {
		return fmt.Errorf("signing key: %w", err)
	}
	iss := strings.TrimRight(*issuer, "/")
	if iss == "" {
		iss = "http://" + dialableAddr(*addr)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	oa := &oauth.Server{Store: st, Signer: signer, Issuer: iss, Name: strings.TrimSpace(*name)}
	var handler http.Handler
	if *hosted {
		dir := *dataDir
		if dir == "" {
			dir = filepath.Join(filepath.Dir(path), "hosted")
		}
		stores := &accountStores{root: dir}
		oa.CurrentUser = httpapi.SessionUser(st, nil)
		oa.LoginPath = "/login"
		oa.NameFor = func(sub string) string {
			a, err := st.GetAccount(context.Background(), sub)
			if err != nil {
				return ""
			}
			return a.Name
		}
		handler = httpapi.NewHosted(st, oa, stores.get, strings.HasPrefix(iss, "https://"))
		defer stores.closeAll()
		fmt.Fprintf(out, "hosted mode: account data under %s\n", dir)
	} else {
		handler = httpapi.New(st, oa)
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	fmt.Fprintf(out, "sephira http listening on http://%s (issuer %s)\n", ln.Addr(), iss)
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	}
}

// dialableAddr turns a wildcard listen address into a loopback URL host.
func dialableAddr(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

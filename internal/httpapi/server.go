// Package httpapi serves Sephira over HTTP: the OAuth endpoints, MCP over
// Streamable HTTP, /bundle, /healthz and (in hosted mode) the account pages.
package httpapi

import (
	"context"
	"net/http"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/mcp"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/oauth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// StoreResolver opens the data store for one account (hosted mode).
type StoreResolver func(ctx context.Context, userID string) (store.Data, error)

// Server wires the HTTP surface to a store and the OAuth server.
type Server struct {
	Store store.Control // accounts, sessions, OAuth tables
	Data  store.Data    // single-user data store (non-hosted mode)
	OAuth *oauth.Server
	Now   func() time.Time

	resolve       StoreResolver // nil: one store serves everyone
	secureCookies bool
	limit         *attemptLimiter

	anonMu      sync.Mutex
	anonWindows map[string]*anonWindow
}

type principalKey struct{}
type storeKey struct{}

// New returns the single-user handler: OAuth endpoints, POST /mcp (bearer
// required), GET /bundle (bearer required) and GET /healthz.
func New(st *store.Store, oa *oauth.Server) http.Handler {
	s := &Server{Store: st, Data: st, OAuth: oa}
	mux := http.NewServeMux()
	oa.Register(mux)
	s.routes(mux)
	return mux
}

// NewHosted returns the hosted multi-account handler: the same OAuth/MCP/bundle
// surface plus sign-up, login, logout and a home page. OAuth tables, accounts
// and sessions live in control; each account's memory lives in the store the
// resolver returns for its id.
func NewHosted(control store.Control, oa *oauth.Server, resolve StoreResolver, secureCookies bool) http.Handler {
	s := &Server{
		Store:         control,
		OAuth:         oa,
		resolve:       resolve,
		secureCookies: secureCookies,
		limit:         newAttemptLimiter(),
	}
	mux := http.NewServeMux()
	oa.Register(mux)
	s.routes(mux)
	s.registerAuthRoutes(mux)
	return mux
}

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
	})
	mux.Handle("POST /mcp", s.handleMCP(s.mcpHandler()))
	// A browser GET on the MCP endpoint is not a valid MCP request (the spec
	// asks for 405 when no SSE stream is offered), but humans do land here from
	// registry listings, so say what this URL is. Trailing slash redirects first.
	mux.HandleFunc("/mcp/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp/" {
			http.Redirect(w, r, "/mcp", http.StatusPermanentRedirect)
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /mcp", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", "POST")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>Sephira: MCP endpoint</title>
<style>body{font:15px/1.6 system-ui,sans-serif;max-width:34rem;margin:12vh auto;padding:0 1.25rem;color:#191510;background:#faf8f4}
h1{font-size:1.1rem;margin:0 0 .75rem}code{background:#f1ece1;padding:.1em .35em;border-radius:3px}
a{color:#8c3b22}</style></head><body>
<h1>This is Sephira’s MCP endpoint</h1>
<p>It speaks the Model Context Protocol over Streamable HTTP and expects an
authenticated <code>POST</code> from an MCP client (OAuth 2.1). Opening it in a
browser is not a request it can answer.</p>
<p>To use Sephira, connect a client to this URL, install the local
first version from <a href="https://github.com/Allan-Ngugi-Nganga/sephira">GitHub</a>,
or read about it at <a href="https://ngugi.work/sephira/">ngugi.work/sephira</a>.</p>
<p><a href="/signup">Create an account</a> · <a href="/login">Sign in</a> · <a href="/healthz">Status</a></p>
</body></html>
`))
	})
	mux.Handle("GET /bundle", s.requireAuth(http.HandlerFunc(s.handleBundle)))
	mux.Handle("POST /v1/import", s.requireAuth(http.HandlerFunc(s.handleImport)))
}

func principalFrom(ctx context.Context) oauth.Principal {
	p, _ := ctx.Value(principalKey{}).(oauth.Principal)
	return p
}

// dataStore returns the resolved account store from the request context, or
// the server's single store.
func (s *Server) dataStore(ctx context.Context) store.Data {
	if st, ok := ctx.Value(storeKey{}).(store.Data); ok && st != nil {
		return st
	}
	return s.Data
}

// requireAuth rejects requests without a usable bearer access token, puts the
// principal in the request context and, in hosted mode, resolves the account's
// data store.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.OAuth.Authenticate(r)
		if err != nil {
			s.OAuth.WriteUnauthorized(w, "missing, expired or revoked access token")
			return
		}
		ctx := context.WithValue(r.Context(), principalKey{}, p)
		if s.resolve != nil {
			st, err := s.resolve(r.Context(), p.Sub)
			if err != nil {
				writeHTTPError(w, http.StatusInternalServerError, "internal", "could not open the account store")
				return
			}
			ctx = context.WithValue(ctx, storeKey{}, st)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// mcpHandler serves stateless Streamable HTTP; each request gets an MCP
// server scoped to the bearer token's grant, over the principal's data store.
func (s *Server) mcpHandler() http.Handler {
	return mcpsdk.NewStreamableHTTPHandler(func(r *http.Request) *mcpsdk.Server {
		p := principalFrom(r.Context())
		return mcp.NewScopedServer(s.dataStore(r.Context()), p.InternalScopes, "http:"+p.ClientID)
	}, &mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

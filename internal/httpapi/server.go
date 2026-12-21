// Package httpapi serves Sephira over HTTP: the OAuth endpoints, MCP over
// Streamable HTTP, /bundle, /healthz and (in hosted mode) the account pages.
package httpapi

import (
	"context"
	"net/http"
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
	mux.Handle("POST /mcp", s.requireAuth(s.mcpHandler()))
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

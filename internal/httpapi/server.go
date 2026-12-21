// Package httpapi serves Sephira over HTTP: the OAuth endpoints, MCP over
// Streamable HTTP, /bundle and /healthz.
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

// Server wires the HTTP surface to a store and the OAuth server.
type Server struct {
	Store *store.Store
	OAuth *oauth.Server
	Now   func() time.Time
}

type principalKey struct{}

// New returns the root handler: OAuth endpoints, POST /mcp (bearer required),
// GET /bundle (bearer required) and GET /healthz.
func New(st *store.Store, oa *oauth.Server) http.Handler {
	s := &Server{Store: st, OAuth: oa}
	mux := http.NewServeMux()
	oa.Register(mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte("{\"status\":\"ok\"}\n"))
	})
	mux.Handle("POST /mcp", s.requireAuth(s.mcpHandler()))
	mux.Handle("GET /bundle", s.requireAuth(http.HandlerFunc(s.handleBundle)))
	return mux
}

func principalFrom(ctx context.Context) oauth.Principal {
	p, _ := ctx.Value(principalKey{}).(oauth.Principal)
	return p
}

// requireAuth rejects requests without a usable bearer access token and puts
// the principal in the request context.
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.OAuth.Authenticate(r)
		if err != nil {
			s.OAuth.WriteUnauthorized(w, "missing, expired or revoked access token")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey{}, p)))
	})
}

// mcpHandler serves stateless Streamable HTTP; each request gets an MCP
// server scoped to the bearer token's grant.
func (s *Server) mcpHandler() http.Handler {
	return mcpsdk.NewStreamableHTTPHandler(func(r *http.Request) *mcpsdk.Server {
		p := principalFrom(r.Context())
		return mcp.NewScopedServer(s.Store, p.InternalScopes, "http:"+p.ClientID)
	}, &mcpsdk.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
}

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/mcp"
)

const (
	anonToolsPerMinute = 60
	anonToolsBodyMax   = 16 << 10 // a tools/list request is tiny
)

// anonWindow is a fixed-window counter for unauthenticated tools/list.
type anonWindow struct {
	start time.Time
	n     int
}

// handleMCP authenticates POST /mcp the same way requireAuth did, with one
// narrow exception: a request that carries no Authorization header and whose
// body is a single JSON-RPC tools/list call is answered from the static tool
// catalog. Every other method (initialize, tools/call, prompts, resources,
// batches, malformed bodies) and any invalid bearer still gets 401. The
// anonymous path never opens a store and never invokes a handler.
func (s *Server) handleMCP(mcpHTTP http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := s.OAuth.Authenticate(r)
		if err != nil {
			if strings.TrimSpace(r.Header.Get("Authorization")) != "" {
				// A token was presented and rejected; never fall back to anonymous.
				s.OAuth.WriteUnauthorized(w, "missing, expired or revoked access token")
				return
			}
			s.serveAnonymousToolsList(w, r)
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
		mcpHTTP.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *Server) serveAnonymousToolsList(w http.ResponseWriter, r *http.Request) {
	if !s.allowAnonTools(clientKey(r)) {
		w.Header().Set("Retry-After", "60")
		writeHTTPError(w, http.StatusTooManyRequests, "rate_limited", "too many anonymous tool list requests")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, anonToolsBodyMax))
	if err != nil {
		s.OAuth.WriteUnauthorized(w, "missing, expired or revoked access token")
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		s.OAuth.WriteUnauthorized(w, "missing, expired or revoked access token")
		return
	}
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
	}
	if err := json.Unmarshal(trimmed, &req); err != nil || req.JSONRPC != "2.0" || req.Method != "tools/list" ||
		len(req.ID) == 0 || !json.Valid(req.ID) {
		s.OAuth.WriteUnauthorized(w, "missing, expired or revoked access token")
		return
	}
	result := mcp.PublicToolsList()
	if result == nil {
		writeHTTPError(w, http.StatusInternalServerError, "internal", "could not build the tool list")
		return
	}
	out := make([]byte, 0, len(result)+64)
	out = append(out, `{"jsonrpc":"2.0","id":`...)
	out = append(out, bytes.TrimSpace(req.ID)...)
	out = append(out, `,"result":`...)
	out = append(out, result...)
	out = append(out, '}')
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(out)
}

// allowAnonTools is a per-IP fixed one-minute window. Maps are pruned when
// they grow, so a scanner cannot grow memory without bound.
func (s *Server) allowAnonTools(ip string) bool {
	now := time.Now()
	s.anonMu.Lock()
	defer s.anonMu.Unlock()
	if s.anonWindows == nil {
		s.anonWindows = map[string]*anonWindow{}
	}
	if len(s.anonWindows) > 4096 {
		for k, win := range s.anonWindows {
			if now.Sub(win.start) >= time.Minute {
				delete(s.anonWindows, k)
			}
		}
		if len(s.anonWindows) > 4096 {
			// Still oversized (a distributed flood within one minute): drop the map.
			s.anonWindows = map[string]*anonWindow{}
		}
	}
	win := s.anonWindows[ip]
	if win == nil || now.Sub(win.start) >= time.Minute {
		win = &anonWindow{start: now}
		s.anonWindows[ip] = win
	}
	if win.n >= anonToolsPerMinute {
		return false
	}
	win.n++
	return true
}

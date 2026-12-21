// Package oauth implements the OAuth 2.1 authorization server described in
// docs/protocol.md §5: dynamic client registration, PKCE authorization codes,
// EdDSA access tokens, rotating refresh tokens and revocation.
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	accessLifetime  = 15 * time.Minute
	refreshLifetime = 30 * 24 * time.Hour
	codeLifetime    = 10 * time.Minute
)

// Server is the OAuth 2.1 authorization server.
type Server struct {
	Store  store.Control
	Signer *Signer
	Issuer string // e.g. http://127.0.0.1:7837, no trailing slash
	Now    func() time.Time
	Sub    string // user id in token claims; default usr_local
	Name   string // display name for the profile scope / userinfo; empty omits it
	// NameFor, when set, returns the display name for a token subject (hosted
	// accounts); it takes precedence over Name.
	NameFor func(sub string) string
	// CurrentUser returns the signed-in account id for a browser request when
	// hosted (multi-account). Nil means single-user: every request is Sub.
	CurrentUser func(r *http.Request) (string, bool)
	// LoginPath, when set, sends a browser without a session to this page
	// before the consent screen, with ?next=<authorize URL>.
	LoginPath string
}

// currentUser resolves who is authorizing: the signed-in account in hosted
// mode, or Sub in single-user mode.
func (s *Server) currentUser(r *http.Request) (string, bool) {
	if s.CurrentUser == nil {
		return s.sub(), true
	}
	return s.CurrentUser(r)
}

// requireLogin redirects a browser to LoginPath when set, else 401.
func (s *Server) requireLogin(w http.ResponseWriter, r *http.Request) {
	if s.LoginPath != "" {
		next := url.QueryEscape(r.URL.RequestURI())
		http.Redirect(w, r, s.LoginPath+"?next="+next, http.StatusFound)
		return
	}
	http.Error(w, "sign in required", http.StatusUnauthorized)
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) sub() string {
	if s.Sub != "" {
		return s.Sub
	}
	return "usr_local"
}

func (s *Server) issuer() string { return strings.TrimRight(s.Issuer, "/") }

// profileName is the display name to put in the profile scope for a subject.
func (s *Server) profileName(sub string) string {
	if s.NameFor != nil {
		return s.NameFor(sub)
	}
	return s.Name
}

// Register mounts the OAuth endpoints and the two well-known documents on mux.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", s.handleProtectedResource)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.handleAuthServerMeta)
	mux.HandleFunc("GET /.well-known/openid-configuration", s.handleOIDCConfig)
	mux.HandleFunc("GET /jwks.json", s.handleJWKS)
	mux.HandleFunc("GET /userinfo", s.handleUserinfo)
	mux.HandleFunc("POST /userinfo", s.handleUserinfo)
	mux.HandleFunc("POST /oauth/register", s.handleRegister)
	mux.HandleFunc("GET /oauth/authorize", s.handleAuthorize)
	mux.HandleFunc("POST /oauth/authorize", s.handleAuthorizePost)
	mux.HandleFunc("POST /oauth/token", s.handleToken)
	mux.HandleFunc("POST /oauth/revoke", s.handleRevoke)
}

func (s *Server) handleProtectedResource(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 s.issuer() + "/mcp",
		"authorization_servers":    []string{s.issuer()},
		"scopes_supported":         WireScopes(),
		"bearer_methods_supported": []string{"header"},
	})
}

func (s *Server) handleAuthServerMeta(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                s.issuer(),
		"authorization_endpoint":                s.issuer() + "/oauth/authorize",
		"token_endpoint":                        s.issuer() + "/oauth/token",
		"registration_endpoint":                 s.issuer() + "/oauth/register",
		"revocation_endpoint":                   s.issuer() + "/oauth/revoke",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"scopes_supported":                      WireScopes(),
	})
}

// handleOIDCConfig serves the OpenID Connect discovery document.
func (s *Server) handleOIDCConfig(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                s.issuer(),
		"authorization_endpoint":                s.issuer() + "/oauth/authorize",
		"token_endpoint":                        s.issuer() + "/oauth/token",
		"userinfo_endpoint":                     s.issuer() + "/userinfo",
		"jwks_uri":                              s.issuer() + "/jwks.json",
		"registration_endpoint":                 s.issuer() + "/oauth/register",
		"revocation_endpoint":                   s.issuer() + "/oauth/revoke",
		"scopes_supported":                      WireScopes(),
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"EdDSA"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
		"claims_supported":                      []string{"sub", "iss", "aud", "exp", "iat", "nonce", "name"},
	})
}

func (s *Server) handleJWKS(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=300")
	writeJSON(w, http.StatusOK, map[string]any{"keys": []any{s.Signer.PublicJWK()}})
}

// handleUserinfo answers the OpenID Connect userinfo endpoint. The access
// token must include the openid scope; name is returned only with profile.
func (s *Server) handleUserinfo(w http.ResponseWriter, r *http.Request) {
	p, err := s.Authenticate(r)
	if err != nil {
		s.WriteUnauthorized(w, "missing, expired or revoked access token")
		return
	}
	if !contains(p.Scopes, ScopeOpenID) {
		w.Header().Set("WWW-Authenticate", `Bearer error="insufficient_scope", scope="openid"`)
		oauthError(w, http.StatusForbidden, "insufficient_scope", "the token does not include the openid scope")
		return
	}
	out := map[string]any{"sub": p.Sub}
	if contains(p.Scopes, ScopeProfile) {
		if name := s.profileName(p.Sub); name != "" {
			out["name"] = name
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientName   string   `json:"client_name"`
		RedirectURIs []string `json:"redirect_uris"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_client_metadata", "body must be JSON")
		return
	}
	name := strings.TrimSpace(in.ClientName)
	if name == "" {
		name = "MCP client"
	}
	name = truncateRunes(name, 80)
	if len(in.RedirectURIs) == 0 || len(in.RedirectURIs) > 10 {
		oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "one to ten redirect_uris are required")
		return
	}
	for _, u := range in.RedirectURIs {
		if !validRedirectURI(u) {
			oauthError(w, http.StatusBadRequest, "invalid_redirect_uri", "redirect_uri must be https, loopback http or a private-use scheme, without a fragment")
			return
		}
	}
	id, err := newID("cli_")
	if err != nil {
		serverError(w)
		return
	}
	c := store.OAuthClient{ClientID: id, Name: name, RedirectURIs: in.RedirectURIs, CreatedAt: formatTS(s.now())}
	if err := s.Store.CreateOAuthClient(r.Context(), c); err != nil {
		serverError(w)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{
		"client_id":                  c.ClientID,
		"client_name":                c.Name,
		"redirect_uris":              c.RedirectURIs,
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"token_endpoint_auth_method": "none",
	})
}

type authReq struct {
	ClientID      string
	Client        store.OAuthClient
	RedirectURI   string
	Scope         string
	Scopes        []string
	State         string
	CodeChallenge string
	Nonce         string
}

type oauthProblem struct {
	Code     string
	Desc     string
	Redirect bool
}

// checkAuthorize validates the client, redirect URI, PKCE challenge and scope
// of an authorization request.
func (s *Server) checkAuthorize(r *http.Request, q url.Values) (authReq, *oauthProblem) {
	req := authReq{
		ClientID:      strings.TrimSpace(q.Get("client_id")),
		RedirectURI:   q.Get("redirect_uri"),
		State:         q.Get("state"),
		CodeChallenge: q.Get("code_challenge"),
		Nonce:         q.Get("nonce"),
	}
	if req.ClientID == "" || req.RedirectURI == "" {
		return req, &oauthProblem{Code: "invalid_request", Desc: "client_id and redirect_uri are required"}
	}
	client, err := s.Store.GetOAuthClient(r.Context(), req.ClientID)
	if err != nil {
		return req, &oauthProblem{Code: "invalid_request", Desc: "unknown client_id"}
	}
	if !clientHasRedirect(client, req.RedirectURI) {
		return req, &oauthProblem{Code: "invalid_request", Desc: "redirect_uri is not registered for this client"}
	}
	req.Client = client
	if q.Get("response_type") != "code" {
		return req, &oauthProblem{Code: "unsupported_response_type", Desc: "response_type must be code", Redirect: true}
	}
	if q.Get("code_challenge_method") != "S256" {
		return req, &oauthProblem{Code: "invalid_request", Desc: "code_challenge_method must be S256", Redirect: true}
	}
	if !validPKCEChallenge(req.CodeChallenge) {
		return req, &oauthProblem{Code: "invalid_request", Desc: "code_challenge must be 43 to 128 base64url characters", Redirect: true}
	}
	raw := strings.Fields(q.Get("scope"))
	if len(raw) == 0 {
		return req, &oauthProblem{Code: "invalid_scope", Desc: "scope is required", Redirect: true}
	}
	for _, w := range raw {
		if !ValidWireScope(w) {
			return req, &oauthProblem{Code: "invalid_scope", Desc: "unknown scope " + truncateRunes(w, 40), Redirect: true}
		}
	}
	req.Scopes = ParseWireScopes(q.Get("scope"))
	req.Scope = strings.Join(req.Scopes, " ")
	return req, nil
}

func (s *Server) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	req, prob := s.checkAuthorize(r, r.URL.Query())
	if prob != nil {
		s.writeProblem(w, r, req.RedirectURI, req.State, prob)
		return
	}
	if _, ok := s.currentUser(r); !ok {
		s.requireLogin(w, r)
		return
	}
	checked := map[string]bool{}
	for _, w := range req.Scopes {
		checked[w] = true
	}
	s.renderConsent(w, req, checked, "", http.StatusOK)
}

func (s *Server) handleAuthorizePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form body", http.StatusBadRequest)
		return
	}
	q := r.PostForm
	// The consent form only exists for the authorization code flow.
	q.Set("response_type", "code")
	req, prob := s.checkAuthorize(r, q)
	if prob != nil {
		s.writeProblem(w, r, req.RedirectURI, req.State, prob)
		return
	}
	userID, ok := s.currentUser(r)
	if !ok {
		s.requireLogin(w, r)
		return
	}
	switch q.Get("decision") {
	case "approve":
	case "deny":
		s.writeProblem(w, r, req.RedirectURI, req.State, &oauthProblem{Code: "access_denied", Desc: "the user denied the request", Redirect: true})
		return
	default:
		http.Error(w, "decision must be approve or deny", http.StatusBadRequest)
		return
	}
	selected := []string{}
	for _, raw := range q["grant_scope"] {
		wire := strings.TrimSpace(raw)
		if !contains(req.Scopes, wire) {
			s.writeProblem(w, r, req.RedirectURI, req.State, &oauthProblem{Code: "invalid_scope", Desc: "a selected scope was not requested", Redirect: true})
			return
		}
		if !contains(selected, wire) {
			selected = append(selected, wire)
		}
	}
	if len(selected) == 0 {
		s.renderConsent(w, req, map[string]bool{}, "Select at least one scope, or press Deny.", http.StatusBadRequest)
		return
	}
	grantID, err := newID("gnt_")
	if err != nil {
		serverError(w)
		return
	}
	now := s.now()
	g := store.Grant{
		ID:        grantID,
		ClientID:  req.ClientID,
		UserID:    userID,
		Scopes:    strings.Join(selected, " "),
		Label:     truncateRunes(strings.TrimSpace(q.Get("label")), 80),
		CreatedAt: formatTS(now),
	}
	if err := s.Store.CreateGrant(r.Context(), g); err != nil {
		serverError(w)
		return
	}
	code, err := newSecret()
	if err != nil {
		serverError(w)
		return
	}
	ac := store.AuthCode{
		CodeHash:      hashSecret(code),
		ClientID:      req.ClientID,
		GrantID:       grantID,
		Scopes:        g.Scopes,
		RedirectURI:   req.RedirectURI,
		CodeChallenge: req.CodeChallenge,
		Nonce:         req.Nonce,
		ExpiresAt:     now.Add(codeLifetime),
	}
	if err := s.Store.CreateAuthCode(r.Context(), ac); err != nil {
		serverError(w)
		return
	}
	u, err := url.Parse(req.RedirectURI)
	if err != nil {
		serverError(w)
		return
	}
	qs := u.Query()
	qs.Set("code", code)
	if req.State != "" {
		qs.Set("state", req.State)
	}
	u.RawQuery = qs.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func (s *Server) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "bad form body")
		return
	}
	q := r.PostForm
	clientID := strings.TrimSpace(q.Get("client_id"))
	if clientID == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "client_id is required")
		return
	}
	if _, err := s.Store.GetOAuthClient(r.Context(), clientID); err != nil {
		oauthError(w, http.StatusUnauthorized, "invalid_client", "unknown client_id")
		return
	}
	switch q.Get("grant_type") {
	case "authorization_code":
		s.exchangeCode(w, r, clientID, q)
	case "refresh_token":
		s.exchangeRefresh(w, r, clientID, q)
	default:
		oauthError(w, http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
	}
}

func (s *Server) exchangeCode(w http.ResponseWriter, r *http.Request, clientID string, q url.Values) {
	code := q.Get("code")
	verifier := q.Get("code_verifier")
	redirectURI := q.Get("redirect_uri")
	if code == "" || verifier == "" || redirectURI == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "code, redirect_uri and code_verifier are required")
		return
	}
	now := s.now()
	ac, err := s.Store.ConsumeAuthCode(r.Context(), hashSecret(code), clientID, redirectURI, s256(verifier), now)
	if err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "authorization code is invalid, expired or already used")
		return
	}
	g, err := s.Store.GetGrant(r.Context(), ac.GrantID)
	if err != nil || g.RevokedAt != "" {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the grant was revoked")
		return
	}
	sub := g.UserID
	if sub == "" {
		sub = s.sub()
	}
	access, err := s.newAccessToken(r.Context(), clientID, ac.GrantID, sub, ac.Scopes)
	if err != nil {
		serverError(w)
		return
	}
	refresh, err := newSecret()
	if err != nil {
		serverError(w)
		return
	}
	if err := s.Store.CreateRefreshToken(r.Context(), hashSecret(refresh), ac.GrantID, clientID, now.Add(refreshLifetime), now); err != nil {
		serverError(w)
		return
	}
	idToken, err := s.idTokenFor(clientID, ac.Scopes, ac.Nonce, sub)
	if err != nil {
		serverError(w)
		return
	}
	writeTokenResponse(w, access, refresh, ac.Scopes, idToken)
}

// idTokenFor builds an ID token when scope includes openid; otherwise "".
func (s *Server) idTokenFor(clientID, scope, nonce, sub string) (string, error) {
	fields := strings.Fields(scope)
	if !contains(fields, ScopeOpenID) {
		return "", nil
	}
	now := s.now()
	c := IDTokenClaims{
		Iss:   s.issuer(),
		Sub:   sub,
		Aud:   clientID,
		Iat:   now.Unix(),
		Exp:   now.Add(accessLifetime).Unix(),
		Nonce: nonce,
	}
	if contains(fields, ScopeProfile) {
		c.Name = s.profileName(sub)
	}
	return s.Signer.SignIDToken(c)
}

func (s *Server) exchangeRefresh(w http.ResponseWriter, r *http.Request, clientID string, q url.Values) {
	raw := q.Get("refresh_token")
	if raw == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "refresh_token is required")
		return
	}
	oldHash := hashSecret(raw)
	t, err := s.Store.GetRefreshToken(r.Context(), oldHash)
	if err != nil || t.ClientID != clientID {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid")
		return
	}
	g, err := s.Store.GetGrant(r.Context(), t.GrantID)
	if err != nil || g.RevokedAt != "" {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "the grant was revoked")
		return
	}
	newRaw, err := newSecret()
	if err != nil {
		serverError(w)
		return
	}
	now := s.now()
	if _, err := s.Store.RotateRefreshToken(r.Context(), oldHash, hashSecret(newRaw), now.Add(refreshLifetime), now); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_grant", "refresh token is invalid, expired or revoked")
		return
	}
	sub := g.UserID
	if sub == "" {
		sub = s.sub()
	}
	access, err := s.newAccessToken(r.Context(), clientID, t.GrantID, sub, g.Scopes)
	if err != nil {
		serverError(w)
		return
	}
	idToken, err := s.idTokenFor(clientID, g.Scopes, "", sub)
	if err != nil {
		serverError(w)
		return
	}
	writeTokenResponse(w, access, newRaw, g.Scopes, idToken)
}

func (s *Server) newAccessToken(ctx context.Context, clientID, grantID, sub, scope string) (string, error) {
	now := s.now()
	jti, err := newID("tok_")
	if err != nil {
		return "", err
	}
	exp := now.Add(accessLifetime)
	access, err := s.Signer.Sign(Claims{
		Iss:      s.issuer(),
		Sub:      sub,
		Aud:      s.issuer() + "/mcp",
		ClientID: clientID,
		Scope:    scope,
		GrantID:  grantID,
		JTI:      jti,
		Iat:      now.Unix(),
		Exp:      exp.Unix(),
	})
	if err != nil {
		return "", err
	}
	if err := s.Store.CreateAccessToken(ctx, jti, grantID, clientID, exp, now); err != nil {
		return "", err
	}
	return access, nil
}

func writeTokenResponse(w http.ResponseWriter, access, refresh, scope, idToken string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	out := map[string]any{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessLifetime.Seconds()),
		"refresh_token": refresh,
		"scope":         scope,
	}
	if idToken != "" {
		out["id_token"] = idToken
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRevoke(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		oauthError(w, http.StatusBadRequest, "invalid_request", "bad form body")
		return
	}
	raw := strings.TrimSpace(r.FormValue("token"))
	if raw == "" {
		oauthError(w, http.StatusBadRequest, "invalid_request", "token is required")
		return
	}
	if c, err := s.Signer.parse(raw); err == nil && c.JTI != "" {
		_ = s.Store.RevokeAccessToken(r.Context(), c.JTI)
	} else {
		_, _ = s.Store.RevokeRefreshToken(r.Context(), hashSecret(raw))
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{})
}

// Principal is the authenticated caller of an HTTP request.
type Principal struct {
	Sub            string
	ClientID       string
	GrantID        string
	JTI            string
	Scopes         []string // wire scope names
	Scope          string   // wire scope names, space separated
	InternalScopes []string // internal names for the MCP server
	Expires        time.Time
}

// ErrUnauthorized is returned when a bearer token is missing or not usable.
var ErrUnauthorized = errors.New("unauthorized")

// Authenticate verifies the request's bearer access token: signature, issuer,
// audience, expiry, jti not revoked and grant not revoked, and that the token's
// scopes are still a subset of its grant's scopes.
func (s *Server) Authenticate(r *http.Request) (Principal, error) {
	h := r.Header.Get("Authorization")
	if len(h) < 8 || !strings.EqualFold(h[:7], "Bearer ") {
		return Principal{}, ErrUnauthorized
	}
	now := s.now()
	c, err := s.Signer.Verify(strings.TrimSpace(h[7:]), now)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	if c.Iss != s.issuer() || c.Aud != s.issuer()+"/mcp" || c.ClientID == "" || c.GrantID == "" || c.JTI == "" {
		return Principal{}, ErrUnauthorized
	}
	grantID, err := s.Store.AccessTokenGrant(r.Context(), c.JTI, now)
	if err != nil || grantID != c.GrantID {
		return Principal{}, ErrUnauthorized
	}
	g, err := s.Store.GetGrant(r.Context(), c.GrantID)
	if err != nil || g.RevokedAt != "" {
		return Principal{}, ErrUnauthorized
	}
	granted := map[string]bool{}
	for _, w := range strings.Fields(g.Scopes) {
		granted[w] = true
	}
	scopes := strings.Fields(c.Scope)
	for _, w := range scopes {
		if !granted[w] || !ValidWireScope(w) {
			return Principal{}, ErrUnauthorized
		}
	}
	return Principal{
		Sub:            c.Sub,
		ClientID:       c.ClientID,
		GrantID:        c.GrantID,
		JTI:            c.JTI,
		Scopes:         scopes,
		Scope:          strings.Join(scopes, " "),
		InternalScopes: InternalScopes(scopes),
		Expires:        time.Unix(c.Exp, 0),
	}, nil
}

// WriteUnauthorized writes the 401 challenge with the protected resource
// metadata URL.
func (s *Server) WriteUnauthorized(w http.ResponseWriter, desc string) {
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(
		`Bearer error="invalid_token", resource_metadata="%s/.well-known/oauth-protected-resource"`, s.issuer()))
	writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_token", "error_description": desc})
}

func (s *Server) writeProblem(w http.ResponseWriter, r *http.Request, redirectURI, state string, p *oauthProblem) {
	if !p.Redirect || redirectURI == "" {
		http.Error(w, "invalid request: "+p.Desc, http.StatusBadRequest)
		return
	}
	u, err := url.Parse(redirectURI)
	if err != nil {
		http.Error(w, "invalid request: "+p.Desc, http.StatusBadRequest)
		return
	}
	q := u.Query()
	q.Set("error", p.Code)
	if p.Desc != "" {
		q.Set("error_description", p.Desc)
	}
	if state != "" {
		q.Set("state", state)
	}
	u.RawQuery = q.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound)
}

func oauthError(w http.ResponseWriter, status int, code, desc string) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, status, map[string]string{"error": code, "error_description": desc})
}

func serverError(w http.ResponseWriter) {
	oauthError(w, http.StatusInternalServerError, "server_error", "internal error")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func hashSecret(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func s256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func newSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random secret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func newID(prefix string) (string, error) {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random id: %w", err)
	}
	return prefix + hex.EncodeToString(b), nil
}

func formatTS(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func validPKCEChallenge(c string) bool {
	if len(c) < 43 || len(c) > 128 {
		return false
	}
	for _, r := range c {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

func validRedirectURI(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || u.Fragment != "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return false
		}
		if strings.EqualFold(u.Scheme, "http") && !isLoopbackHost(u.Hostname()) {
			return false
		}
		return true
	case "javascript", "data", "vbscript", "file":
		return false
	}
	// Private-use schemes are allowed for native clients.
	return true
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func clientHasRedirect(c store.OAuthClient, uri string) bool {
	for _, u := range c.RedirectURIs {
		if u == uri {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

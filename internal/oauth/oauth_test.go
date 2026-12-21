package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

type testEnv struct {
	t   *testing.T
	st  *store.Store
	srv *Server
	h   http.Handler
	now time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "oauth.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	signer, err := NewSigner()
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	e := &testEnv{t: t, st: st, now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	e.srv = &Server{Store: st, Signer: signer, Issuer: "https://sephira.test", Now: func() time.Time { return e.now }}
	mux := http.NewServeMux()
	e.srv.Register(mux)
	e.h = mux
	return e
}

func (e *testEnv) do(method, target string, form url.Values, bearer string) *httptest.ResponseRecorder {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req := httptest.NewRequest(method, target, body)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	return rr
}

func (e *testEnv) register(name, redirect string) string {
	e.t.Helper()
	body := fmt.Sprintf(`{"client_name":%q,"redirect_uris":[%q]}`, name, redirect)
	req := httptest.NewRequest("POST", "/oauth/register", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		e.t.Fatalf("register: %d %s", rr.Code, rr.Body)
	}
	var out struct {
		ClientID string `json:"client_id"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		e.t.Fatalf("register json: %v", err)
	}
	if !strings.HasPrefix(out.ClientID, "cli_") {
		e.t.Fatalf("client_id = %q, want cli_ prefix", out.ClientID)
	}
	return out.ClientID
}

func pkcePair(verifier string) (string, string) {
	sum := sha256.Sum256([]byte(verifier))
	return verifier, base64.RawURLEncoding.EncodeToString(sum[:])
}

const testRedirect = "http://127.0.0.1:9999/cb"

func (e *testEnv) authorizeGet(clientID, redirect, scope, challenge, state string) *httptest.ResponseRecorder {
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"scope":                 {scope},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return e.do("GET", "/oauth/authorize?"+q.Encode(), nil, "")
}

func (e *testEnv) authorizePost(clientID, redirect, scope, challenge string, selected []string, decision, label string) *httptest.ResponseRecorder {
	form := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"state":                 {"st-1"},
		"scope":                 {scope},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"decision":              {decision},
		"label":                 {label},
	}
	for _, sc := range selected {
		form.Add("grant_scope", sc)
	}
	return e.do("POST", "/oauth/authorize", form, "")
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

func parseToken(t *testing.T, rr *httptest.ResponseRecorder) tokenResponse {
	t.Helper()
	if rr.Code != http.StatusOK {
		t.Fatalf("token: %d %s", rr.Code, rr.Body)
	}
	var out tokenResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("token json: %v", err)
	}
	return out
}

// approveAndExchange runs consent approval and a code exchange, returning the
// code from the redirect and the token response.
func (e *testEnv) approveAndExchange(clientID, redirect, scope string, selected []string, verifier, label string) (string, tokenResponse) {
	e.t.Helper()
	_, challenge := pkcePair(verifier)
	rr := e.authorizePost(clientID, redirect, scope, challenge, selected, "approve", label)
	if rr.Code != http.StatusFound {
		e.t.Fatalf("authorize post: %d %s", rr.Code, rr.Body)
	}
	loc, err := url.Parse(rr.Header().Get("Location"))
	if err != nil {
		e.t.Fatalf("location: %v", err)
	}
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "st-1" {
		e.t.Fatalf("redirect = %s, want code and state", rr.Header().Get("Location"))
	}
	tr := e.exchange(clientID, redirect, code, verifier)
	return code, parseToken(e.t, tr)
}

func (e *testEnv) exchange(clientID, redirect, code, verifier string) *httptest.ResponseRecorder {
	return e.do("POST", "/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {redirect},
		"client_id":     {clientID},
		"code_verifier": {verifier},
	}, "")
}

func (e *testEnv) authenticate(access string) (Principal, error) {
	req := httptest.NewRequest("GET", "/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+access)
	return e.srv.Authenticate(req)
}

func TestRegisterRejectsNonLoopbackHTTPRedirect(t *testing.T) {
	e := newTestEnv(t)
	for _, u := range []string{"http://example.com/cb", "http://127.0.0.1:9999/cb#frag", "javascript:alert(1)"} {
		body := fmt.Sprintf(`{"client_name":"x","redirect_uris":[%q]}`, u)
		req := httptest.NewRequest("POST", "/oauth/register", strings.NewReader(body))
		rr := httptest.NewRecorder()
		e.h.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("redirect %q: status %d, want 400", u, rr.Code)
		}
	}
	// https and loopback http are accepted.
	for _, u := range []string{"https://app.example/cb", "http://localhost:3000/cb", "myapp://callback"} {
		_ = e.register("ok", u)
	}
}

func TestAuthorizationCodeFlow(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	verifier, challenge := pkcePair(strings.Repeat("v", 64))

	// The consent screen lists the requested scopes in plain words.
	rr := e.authorizeGet(clientID, testRedirect, "read:work read:projects", challenge, "st-0")
	if rr.Code != http.StatusOK {
		t.Fatalf("consent: %d %s", rr.Code, rr.Body)
	}
	page := rr.Body.String()
	for _, want := range []string{"<em>Cursor</em> wants to read your memory", "Work history", "Projects", `value="read:projects"`, "Deny"} {
		if !strings.Contains(page, want) {
			t.Fatalf("consent page missing %q", want)
		}
	}
	if strings.Contains(page, "Who you are") {
		t.Fatalf("consent page lists an unrequested scope")
	}
	if got := rr.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("consent Cache-Control = %q", got)
	}

	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work read:projects",
		[]string{"read:work", "read:projects"}, verifier, "Cursor on my Mac")
	if tok.TokenType != "Bearer" || tok.ExpiresIn != 900 || tok.Scope != "read:work read:projects" {
		t.Fatalf("token response = %+v", tok)
	}
	if tok.AccessToken == "" || tok.RefreshToken == "" {
		t.Fatalf("missing tokens: %+v", tok)
	}

	// Claims match protocol §5.
	c, err := e.srv.Signer.Verify(tok.AccessToken, e.now)
	if err != nil {
		t.Fatalf("verify access token: %v", err)
	}
	if c.Iss != "https://sephira.test" || c.Aud != "https://sephira.test/mcp" || c.Sub != "usr_local" || c.ClientID != clientID {
		t.Fatalf("claims = %+v", c)
	}
	if c.Scope != "read:work read:projects" || !strings.HasPrefix(c.GrantID, "gnt_") || !strings.HasPrefix(c.JTI, "tok_") {
		t.Fatalf("claims = %+v", c)
	}
	if c.Exp-c.Iat != 900 {
		t.Fatalf("lifetime = %d, want 900", c.Exp-c.Iat)
	}

	// The grant is listed and labelled.
	grants, err := e.st.ListGrants(context.Background())
	if err != nil || len(grants) != 1 {
		t.Fatalf("grants = %v, err %v", grants, err)
	}
	if grants[0].Label != "Cursor on my Mac" || grants[0].ClientID != clientID || grants[0].RevokedAt != "" {
		t.Fatalf("grant = %+v", grants[0])
	}

	// Authenticate yields the internal scopes for the MCP server.
	p, err := e.authenticate(tok.AccessToken)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if strings.Join(p.InternalScopes, ",") != "work,projects" {
		t.Fatalf("internal scopes = %v", p.InternalScopes)
	}
	if p.ClientID != clientID || p.GrantID != c.GrantID || p.JTI != c.JTI {
		t.Fatalf("principal = %+v", p)
	}
}

func TestConsentSubsetAndNoneSelected(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, challenge := pkcePair(strings.Repeat("s", 64))

	// Selecting nothing re-renders the consent screen with a message.
	rr := e.authorizePost(clientID, testRedirect, "read:work read:projects", challenge, nil, "approve", "")
	if rr.Code != http.StatusBadRequest || !strings.Contains(rr.Body.String(), "Select at least one scope") {
		t.Fatalf("empty selection: %d", rr.Code)
	}

	// Deselecting one scope grants only the selected one.
	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work read:projects", []string{"read:work"}, strings.Repeat("s", 64), "")
	if tok.Scope != "read:work" {
		t.Fatalf("scope = %q, want read:work", tok.Scope)
	}
	p, err := e.authenticate(tok.AccessToken)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if strings.Join(p.InternalScopes, ",") != "work" {
		t.Fatalf("internal scopes = %v", p.InternalScopes)
	}
}

func TestAuthorizeRejectsUnrequestedScopeAndBadPKCEMethod(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, challenge := pkcePair(strings.Repeat("x", 64))

	rr := e.authorizePost(clientID, testRedirect, "read:work", challenge, []string{"read:projects"}, "approve", "")
	if rr.Code != http.StatusFound {
		t.Fatalf("status = %d", rr.Code)
	}
	loc, _ := url.Parse(rr.Header().Get("Location"))
	if loc.Query().Get("error") != "invalid_scope" || loc.Query().Get("state") != "st-1" {
		t.Fatalf("location = %s", rr.Header().Get("Location"))
	}

	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {testRedirect},
		"scope": {"read:work"}, "state": {"s"},
		"code_challenge": {challenge}, "code_challenge_method": {"plain"},
	}
	rr = e.do("GET", "/oauth/authorize?"+q.Encode(), nil, "")
	loc, _ = url.Parse(rr.Header().Get("Location"))
	if rr.Code != http.StatusFound || loc.Query().Get("error") != "invalid_request" {
		t.Fatalf("plain PKCE: %d %s", rr.Code, rr.Header().Get("Location"))
	}

	// An unregistered redirect URI is never redirected to.
	q.Set("redirect_uri", "https://evil.example/cb")
	q.Set("code_challenge_method", "S256")
	rr = e.do("GET", "/oauth/authorize?"+q.Encode(), nil, "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("unregistered redirect: status %d, want 400", rr.Code)
	}
}

func TestDenyRedirectsWithAccessDenied(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, challenge := pkcePair(strings.Repeat("d", 64))
	rr := e.authorizePost(clientID, testRedirect, "read:work", challenge, []string{"read:work"}, "deny", "")
	if rr.Code != http.StatusFound {
		t.Fatalf("status %d", rr.Code)
	}
	loc, _ := url.Parse(rr.Header().Get("Location"))
	if loc.Query().Get("error") != "access_denied" || loc.Query().Get("code") != "" {
		t.Fatalf("location = %s", rr.Header().Get("Location"))
	}
	grants, _ := e.st.ListGrants(context.Background())
	if len(grants) != 0 {
		t.Fatalf("deny created grants: %+v", grants)
	}
}

func TestPKCEMismatchAndCodeReuse(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	verifier, challenge := pkcePair(strings.Repeat("a", 64))
	rr := e.authorizePost(clientID, testRedirect, "read:work", challenge, []string{"read:work"}, "approve", "")
	loc, _ := url.Parse(rr.Header().Get("Location"))
	code := loc.Query().Get("code")

	// Wrong verifier fails and does not consume the code.
	bad := e.exchange(clientID, testRedirect, code, strings.Repeat("b", 64))
	if bad.Code != http.StatusBadRequest || !strings.Contains(bad.Body.String(), "invalid_grant") {
		t.Fatalf("bad verifier: %d %s", bad.Code, bad.Body.String())
	}
	ok := parseToken(t, e.exchange(clientID, testRedirect, code, verifier))
	if ok.AccessToken == "" {
		t.Fatalf("code should still work after a failed PKCE attempt")
	}
	// A used code cannot be exchanged again.
	again := e.exchange(clientID, testRedirect, code, verifier)
	if again.Code != http.StatusBadRequest || !strings.Contains(again.Body.String(), "invalid_grant") {
		t.Fatalf("code reuse: %d %s", again.Code, again.Body.String())
	}
}

func TestRefreshRotationAndRevoke(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work", []string{"read:work"}, strings.Repeat("r", 64), "")

	rr := e.do("POST", "/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {clientID},
	}, "")
	next := parseToken(t, rr)
	if next.RefreshToken == tok.RefreshToken || next.AccessToken == tok.AccessToken {
		t.Fatalf("refresh did not rotate")
	}
	if next.Scope != "read:work" {
		t.Fatalf("refresh scope = %q", next.Scope)
	}
	// The old refresh token is dead.
	reuse := e.do("POST", "/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {clientID},
	}, "")
	if reuse.Code != http.StatusBadRequest || !strings.Contains(reuse.Body.String(), "invalid_grant") {
		t.Fatalf("refresh reuse: %d %s", reuse.Code, reuse.Body.String())
	}
	if _, err := e.authenticate(next.AccessToken); err != nil {
		t.Fatalf("new access token should work: %v", err)
	}

	// Revoking the refresh token kills future refreshes.
	rv := e.do("POST", "/oauth/revoke", url.Values{"token": {next.RefreshToken}}, "")
	if rv.Code != http.StatusOK {
		t.Fatalf("revoke: %d", rv.Code)
	}
	dead := e.do("POST", "/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {next.RefreshToken},
		"client_id":     {clientID},
	}, "")
	if dead.Code != http.StatusBadRequest {
		t.Fatalf("revoked refresh token still works: %d %s", dead.Code, dead.Body.String())
	}

	// Revoking the access token fails the very next request.
	rv = e.do("POST", "/oauth/revoke", url.Values{"token": {next.AccessToken}}, "")
	if rv.Code != http.StatusOK {
		t.Fatalf("revoke access: %d", rv.Code)
	}
	if _, err := e.authenticate(next.AccessToken); err == nil {
		t.Fatalf("revoked access token still authenticates")
	}
}

func TestGrantRevocationTakesEffectOnNextRequest(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work read:projects", []string{"read:work", "read:projects"}, strings.Repeat("g", 64), "")
	p, err := e.authenticate(tok.AccessToken)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	revoked, err := e.st.RevokeGrant(context.Background(), p.GrantID)
	if err != nil || !revoked {
		t.Fatalf("revoke grant: %v %v", revoked, err)
	}
	if _, err := e.authenticate(tok.AccessToken); err == nil {
		t.Fatalf("access token still valid after grant revocation")
	}
	// Refresh must fail too.
	rr := e.do("POST", "/oauth/token", url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {tok.RefreshToken},
		"client_id":     {clientID},
	}, "")
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("refresh after grant revocation: %d", rr.Code)
	}
}

func TestExpiredAccessTokenAndClock(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work", []string{"read:work"}, strings.Repeat("e", 64), "")
	if _, err := e.authenticate(tok.AccessToken); err != nil {
		t.Fatalf("fresh token: %v", err)
	}
	e.now = e.now.Add(15*time.Minute + time.Second)
	if _, err := e.authenticate(tok.AccessToken); err == nil {
		t.Fatalf("expired access token accepted")
	}
}

func TestAuthenticateRejectsBadTokens(t *testing.T) {
	e := newTestEnv(t)
	req := httptest.NewRequest("GET", "/mcp", nil)
	if _, err := e.srv.Authenticate(req); err == nil {
		t.Fatalf("missing header accepted")
	}
	req.Header.Set("Authorization", "Bearer not-a-jwt")
	if _, err := e.srv.Authenticate(req); err == nil {
		t.Fatalf("garbage token accepted")
	}
	req.Header.Set("Authorization", "Basic abc")
	if _, err := e.srv.Authenticate(req); err == nil {
		t.Fatalf("basic auth accepted")
	}
	// A token signed by another key is rejected.
	other, _ := NewSigner()
	c, _ := other.Sign(Claims{Iss: "https://sephira.test", Sub: "usr_local", Aud: "https://sephira.test/mcp", ClientID: "cli_x", Scope: "read:work", GrantID: "gnt_x", JTI: "tok_x", Iat: e.now.Unix(), Exp: e.now.Add(time.Minute).Unix()})
	if _, err := e.authenticate(c); err == nil {
		t.Fatalf("foreign-signed token accepted")
	}
}

func TestMetadataDocuments(t *testing.T) {
	e := newTestEnv(t)
	rr := e.do("GET", "/.well-known/oauth-protected-resource", nil, "")
	if rr.Code != 200 || !strings.Contains(rr.Body.String(), `"resource":"https://sephira.test/mcp"`) {
		t.Fatalf("protected resource: %d %s", rr.Code, rr.Body)
	}
	rr = e.do("GET", "/.well-known/oauth-authorization-server", nil, "")
	var meta map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &meta); err != nil {
		t.Fatalf("meta json: %v", err)
	}
	for _, key := range []string{"authorization_endpoint", "token_endpoint", "registration_endpoint", "revocation_endpoint"} {
		if s, _ := meta[key].(string); !strings.HasPrefix(s, "https://sephira.test/") {
			t.Fatalf("%s = %v", key, meta[key])
		}
	}
	if meta["issuer"] != "https://sephira.test" {
		t.Fatalf("issuer = %v", meta["issuer"])
	}
}

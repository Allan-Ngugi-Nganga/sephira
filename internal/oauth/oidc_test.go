package oauth

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestOIDCDiscoveryAndJWKS(t *testing.T) {
	e := newTestEnv(t)

	rr := e.do("GET", "/.well-known/openid-configuration", nil, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("discovery: %d %s", rr.Code, rr.Body)
	}
	var doc map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &doc); err != nil {
		t.Fatalf("discovery json: %v", err)
	}
	if doc["issuer"] != "https://sephira.test" {
		t.Fatalf("issuer = %v", doc["issuer"])
	}
	for key, want := range map[string]string{
		"authorization_endpoint": "https://sephira.test/oauth/authorize",
		"token_endpoint":         "https://sephira.test/oauth/token",
		"userinfo_endpoint":      "https://sephira.test/userinfo",
		"jwks_uri":               "https://sephira.test/jwks.json",
		"registration_endpoint":  "https://sephira.test/oauth/register",
		"revocation_endpoint":    "https://sephira.test/oauth/revoke",
	} {
		if doc[key] != want {
			t.Fatalf("%s = %v, want %s", key, doc[key], want)
		}
	}
	alg, _ := doc["id_token_signing_alg_values_supported"].([]any)
	if len(alg) != 1 || alg[0] != "EdDSA" {
		t.Fatalf("id_token_signing_alg_values_supported = %v", doc["id_token_signing_alg_values_supported"])
	}
	scopes, _ := doc["scopes_supported"].([]any)
	scopeSet := map[string]bool{}
	for _, s := range scopes {
		scopeSet[s.(string)] = true
	}
	for _, want := range []string{"openid", "profile", "read:work", "propose"} {
		if !scopeSet[want] {
			t.Fatalf("discovery scopes missing %q: %v", want, scopes)
		}
	}

	rr = e.do("GET", "/jwks.json", nil, "")
	if rr.Code != http.StatusOK {
		t.Fatalf("jwks: %d %s", rr.Code, rr.Body)
	}
	var jwks struct {
		Keys []map[string]any `json:"keys"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &jwks); err != nil {
		t.Fatalf("jwks json: %v", err)
	}
	if len(jwks.Keys) != 1 {
		t.Fatalf("keys = %v", jwks.Keys)
	}
	k := jwks.Keys[0]
	if k["kty"] != "OKP" || k["crv"] != "Ed25519" || k["alg"] != "EdDSA" || k["use"] != "sig" {
		t.Fatalf("jwk = %v", k)
	}
	if k["kid"] != e.srv.Signer.Kid() || k["kid"] == "" {
		t.Fatalf("kid = %v, want %s", k["kid"], e.srv.Signer.Kid())
	}
	if x, _ := k["x"].(string); x == "" {
		t.Fatalf("jwk x is empty")
	}

	// Every JWT header carries the same kid.
	tok, err := e.srv.Signer.Sign(Claims{Iss: "i", Aud: "a", JTI: "j", Exp: 1})
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	head, _ := base64.RawURLEncoding.DecodeString(strings.Split(tok, ".")[0])
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(head, &hdr); err != nil || hdr.Alg != "EdDSA" || hdr.Kid != e.srv.Signer.Kid() {
		t.Fatalf("access token header = %s", head)
	}
}

func (e *testEnv) authorizeWithNonce(clientID, redirect, scope, challenge, nonce string) *httptest.ResponseRecorder {
	return e.do("POST", "/oauth/authorize", url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {redirect},
		"state":                 {"st-9"},
		"scope":                 {scope},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"nonce":                 {nonce},
		"decision":              {"approve"},
		"grant_scope":           strings.Fields(scope),
	}, "")
}

func TestIDTokenAndUserinfo(t *testing.T) {
	e := newTestEnv(t)
	e.srv.Name = "Maverick"
	clientID := e.register("Companion", testRedirect)
	verifier, challenge := pkcePair(strings.Repeat("n", 64))

	rr := e.authorizeWithNonce(clientID, testRedirect, "openid profile read:work", challenge, "nonce-abc")
	if rr.Code != http.StatusFound {
		t.Fatalf("authorize: %d %s", rr.Code, rr.Body)
	}
	loc, _ := url.Parse(rr.Header().Get("Location"))
	code := loc.Query().Get("code")

	tr := e.exchange(clientID, testRedirect, code, verifier)
	if tr.Code != http.StatusOK {
		t.Fatalf("token: %d %s", tr.Code, tr.Body)
	}
	var tok struct {
		AccessToken  string `json:"access_token"`
		IDToken      string `json:"id_token"`
		RefreshToken string `json:"refresh_token"`
		Scope        string `json:"scope"`
	}
	if err := json.Unmarshal(tr.Body.Bytes(), &tok); err != nil {
		t.Fatalf("token json: %v", err)
	}
	if tok.IDToken == "" {
		t.Fatalf("no id_token in response: %s", tr.Body)
	}
	if tok.Scope != "openid profile read:work" {
		t.Fatalf("scope = %q (openid/profile must not be dropped)", tok.Scope)
	}

	// The ID token header is EdDSA + kid, and the claims match the request.
	head, _ := base64.RawURLEncoding.DecodeString(strings.Split(tok.IDToken, ".")[0])
	if !strings.Contains(string(head), `"alg":"EdDSA"`) || !strings.Contains(string(head), e.srv.Signer.Kid()) {
		t.Fatalf("id_token header = %s", head)
	}
	claims, err := e.srv.Signer.VerifyIDToken(tok.IDToken, e.now)
	if err != nil {
		t.Fatalf("verify id_token: %v", err)
	}
	if claims.Iss != "https://sephira.test" || claims.Sub != "usr_local" || claims.Aud != clientID {
		t.Fatalf("id_token claims = %+v", claims)
	}
	if claims.Nonce != "nonce-abc" || claims.Name != "Maverick" {
		t.Fatalf("id_token claims = %+v", claims)
	}
	if claims.Exp-claims.Iat != 900 {
		t.Fatalf("id_token lifetime = %d", claims.Exp-claims.Iat)
	}

	// The access token still works for MCP scopes: read:work maps to work.
	p, err := e.authenticate(tok.AccessToken)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if strings.Join(p.InternalScopes, ",") != "work" {
		t.Fatalf("internal scopes = %v", p.InternalScopes)
	}

	// userinfo returns sub and name with openid + profile.
	req := httptest.NewRequest("GET", "/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr = httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("userinfo: %d %s", rr.Code, rr.Body)
	}
	var ui map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &ui); err != nil {
		t.Fatalf("userinfo json: %v", err)
	}
	if ui["sub"] != "usr_local" || ui["name"] != "Maverick" {
		t.Fatalf("userinfo = %v", ui)
	}
}

func TestUserinfoScopeChecks(t *testing.T) {
	e := newTestEnv(t)
	e.srv.Name = "Maverick"
	clientID := e.register("Companion", testRedirect)

	// No openid scope: 403 insufficient_scope.
	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work", []string{"read:work"}, strings.Repeat("u", 64), "")
	req := httptest.NewRequest("GET", "/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr := httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "insufficient_scope") {
		t.Fatalf("userinfo without openid: %d %s", rr.Code, rr.Body)
	}
	if wa := rr.Header().Get("WWW-Authenticate"); !strings.Contains(wa, `scope="openid"`) {
		t.Fatalf("WWW-Authenticate = %q", wa)
	}

	// openid without profile: sub only, no name.
	_, tok = e.approveAndExchange(clientID, testRedirect, "openid", []string{"openid"}, strings.Repeat("p", 64), "")
	req = httptest.NewRequest("GET", "/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	rr = httptest.NewRecorder()
	e.h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("userinfo openid only: %d %s", rr.Code, rr.Body)
	}
	var ui map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &ui)
	if _, hasName := ui["name"]; hasName {
		t.Fatalf("name returned without profile scope: %v", ui)
	}
	if ui["sub"] != "usr_local" {
		t.Fatalf("sub = %v", ui["sub"])
	}

	// No token at all.
	rr = e.do("GET", "/userinfo", nil, "")
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("userinfo without token: %d", rr.Code)
	}
}

func TestIDTokenOmittedWithoutOpenIDScope(t *testing.T) {
	e := newTestEnv(t)
	clientID := e.register("Cursor", testRedirect)
	_, tok := e.approveAndExchange(clientID, testRedirect, "read:work", []string{"read:work"}, strings.Repeat("i", 64), "")
	// approveAndExchange decodes only the known token fields; check the raw
	// response does not contain id_token.
	_, challenge := pkcePair(strings.Repeat("o", 64))
	rr := e.authorizePost(clientID, testRedirect, "read:work", challenge, []string{"read:work"}, "approve", "")
	loc, _ := url.Parse(rr.Header().Get("Location"))
	tr := e.exchange(clientID, testRedirect, loc.Query().Get("code"), strings.Repeat("o", 64))
	if strings.Contains(tr.Body.String(), "id_token") {
		t.Fatalf("id_token returned without openid scope: %s", tr.Body)
	}
	if tok.AccessToken == "" {
		t.Fatalf("missing access token")
	}
}

// TestOpenIDScopesGrantNoMemoryContent makes sure openid/profile never map to
// an internal read scope.
func TestOpenIDScopesGrantNoMemoryContent(t *testing.T) {
	if got := InternalScopes([]string{"openid", "profile", "read:work"}); strings.Join(got, ",") != "work" {
		t.Fatalf("InternalScopes = %v", got)
	}
}

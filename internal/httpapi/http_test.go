package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/oauth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

type testEnv struct {
	t   *testing.T
	st  *store.Store
	ts  *httptest.Server
	now time.Time
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "http.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	signer, err := oauth.NewSigner()
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	e := &testEnv{t: t, st: st, now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	oa := &oauth.Server{Store: st, Signer: signer, Issuer: "http://placeholder", Now: func() time.Time { return e.now }}
	e.ts = httptest.NewServer(New(st, oa))
	oa.Issuer = e.ts.URL
	t.Cleanup(e.ts.Close)
	return e
}

// mint runs register → consent → token and returns the access token.
func (e *testEnv) mint(wireScope, clientName string) (access, refresh, clientID string) {
	e.t.Helper()
	body := `{"client_name":"` + clientName + `","redirect_uris":["http://127.0.0.1:9999/cb"]}`
	resp, err := http.Post(e.ts.URL+"/oauth/register", "application/json", strings.NewReader(body))
	if err != nil {
		e.t.Fatalf("register: %v", err)
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&reg); err != nil {
		e.t.Fatalf("register decode: %v", err)
	}
	resp.Body.Close()
	clientID = reg.ClientID

	verifier := strings.Repeat("z", 64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	form := url.Values{
		"client_id":             {clientID},
		"redirect_uri":          {"http://127.0.0.1:9999/cb"},
		"state":                 {"s1"},
		"scope":                 {wireScope},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"decision":              {"approve"},
	}
	for _, sc := range strings.Fields(wireScope) {
		form.Add("grant_scope", sc)
	}
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err = noRedirect.PostForm(e.ts.URL+"/oauth/authorize", form)
	if err != nil {
		e.t.Fatalf("authorize: %v", err)
	}
	resp.Body.Close()
	loc, _ := url.Parse(resp.Header.Get("Location"))
	code := loc.Query().Get("code")
	if code == "" {
		e.t.Fatalf("no code in redirect %q", resp.Header.Get("Location"))
	}
	resp, err = http.PostForm(e.ts.URL+"/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"http://127.0.0.1:9999/cb"},
		"client_id":     {clientID},
		"code_verifier": {verifier},
	})
	if err != nil {
		e.t.Fatalf("token: %v", err)
	}
	defer resp.Body.Close()
	var tok struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&tok); err != nil {
		e.t.Fatalf("token decode: %v", err)
	}
	if tok.AccessToken == "" {
		e.t.Fatalf("no access token: %+v", tok)
	}
	return tok.AccessToken, tok.RefreshToken, clientID
}

func (e *testEnv) get(path, access string) (int, http.Header, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest("GET", e.ts.URL+path, nil)
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

// rpc posts one JSON-RPC message to /mcp and returns status and body.
func (e *testEnv) rpc(access, msg string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.ts.URL+"/mcp", strings.NewReader(msg))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("POST /mcp: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (e *testEnv) seedScoped(t *testing.T) (work, projects store.Episode) {
	t.Helper()
	ctx := context.Background()
	var err error
	work, err = e.st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: e.now, Scope: "work", Text: "shared keyword work episode"})
	if err != nil {
		t.Fatalf("add work: %v", err)
	}
	projects, err = e.st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: e.now.Add(time.Minute), Scope: "projects", Text: "shared keyword projects episode secret"})
	if err != nil {
		t.Fatalf("add projects: %v", err)
	}
	return work, projects
}

func TestHealthz(t *testing.T) {
	e := newTestEnv(t)
	code, _, body := e.get("/healthz", "")
	if code != 200 || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("healthz: %d %s", code, body)
	}
}

func TestMCPRequiresBearer(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.rpc("", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (%s)", code, body)
	}
	req, _ := http.NewRequest("POST", e.ts.URL+"/mcp", strings.NewReader("{}"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post: %v", err)
	}
	resp.Body.Close()
	wa := resp.Header.Get("WWW-Authenticate")
	if !strings.Contains(wa, e.ts.URL+"/.well-known/oauth-protected-resource") {
		t.Fatalf("WWW-Authenticate = %q", wa)
	}
	if code, _ := e.rpc("not-a-token", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`); code != http.StatusUnauthorized {
		t.Fatalf("garbage bearer: status %d", code)
	}
}

func TestMCPToolsUseTokenScopesAndActor(t *testing.T) {
	e := newTestEnv(t)
	work, projects := e.seedScoped(t)
	access, _, clientID := e.mint("read:work", "Cursor")

	code, body := e.rpc(access, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1.0"}}}`)
	if code != 200 || !strings.Contains(body, "sephira") {
		t.Fatalf("initialize: %d %s", code, body)
	}

	// search_memory sees the work episode and not the projects one.
	code, body = e.rpc(access, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"shared"}}}`)
	if code != 200 || !strings.Contains(body, work.ID) {
		t.Fatalf("search: %d %s", code, body)
	}
	if strings.Contains(body, projects.ID) || strings.Contains(body, "projects episode secret") {
		t.Fatalf("search leaked a projects episode: %s", body)
	}

	// get_context for a scope outside the token is denied.
	code, body = e.rpc(access, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_context","arguments":{"scope":"projects"}}}`)
	if code != 200 || !strings.Contains(body, "scope_denied") {
		t.Fatalf("get_context denied: %d %s", code, body)
	}

	// get_episode for a projects episode is denied; the work one is returned.
	code, body = e.rpc(access, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"get_episode","arguments":{"id":"`+projects.ID+`"}}}`)
	if code != 200 || !strings.Contains(body, "scope_denied") {
		t.Fatalf("get_episode denied: %d %s", code, body)
	}
	code, body = e.rpc(access, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_episode","arguments":{"id":"`+work.ID+`"}}}`)
	if code != 200 || !strings.Contains(body, work.ID) {
		t.Fatalf("get_episode allowed: %d %s", code, body)
	}

	// remember without propose is denied.
	code, body = e.rpc(access, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"remember","arguments":{"claim":"Uses tabs.","scope":"work","source_episode_id":"`+work.ID+`"}}}`)
	if code != 200 || !strings.Contains(body, "scope_denied") {
		t.Fatalf("remember without propose: %d %s", code, body)
	}

	// Audit rows carry the HTTP client as actor.
	rows, err := e.st.ListAudit(context.Background(), 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	wantActor := "http:" + clientID
	found := false
	for _, r := range rows {
		if r.Actor == wantActor {
			found = true
		}
		if r.Actor == "stdio" {
			t.Fatalf("HTTP call audited as stdio: %+v", r)
		}
	}
	if !found {
		t.Fatalf("no audit rows for actor %q (%d rows)", wantActor, len(rows))
	}
}

func TestMCPRememberWithPropose(t *testing.T) {
	e := newTestEnv(t)
	work, _ := e.seedScoped(t)
	access, _, _ := e.mint("read:work propose", "Cursor")
	code, body := e.rpc(access, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"remember","arguments":{"claim":"Uses tabs.","scope":"work","source_episode_id":"`+work.ID+`"}}}`)
	if code != 200 || strings.Contains(body, "scope_denied") || strings.Contains(body, "isError\":true") {
		t.Fatalf("remember with propose: %d %s", code, body)
	}
	props, err := e.st.ListProposals(context.Background(), "pending")
	if err != nil || len(props) != 1 {
		t.Fatalf("proposals = %v, err %v", props, err)
	}
}

func TestMCPRejectsExpiredToken(t *testing.T) {
	e := newTestEnv(t)
	access, _, _ := e.mint("read:work", "Cursor")
	if code, _ := e.rpc(access, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code == http.StatusUnauthorized {
		t.Fatalf("fresh token rejected")
	}
	e.now = e.now.Add(16 * time.Minute)
	if code, _ := e.rpc(access, `{"jsonrpc":"2.0","id":1,"method":"ping"}`); code != http.StatusUnauthorized {
		t.Fatalf("expired token: status %d, want 401", code)
	}
}

func TestBundle(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	ep, err := e.st.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: e.now, Scope: "work", Text: strings.Repeat("work ", 80)})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	for _, claim := range []string{"First active fact about work.", "Second active fact about work."} {
		if _, err := e.st.AddFact(ctx, store.Fact{Claim: claim, Scope: "work", SourceEpisodeID: ep.ID}); err != nil {
			t.Fatalf("add fact: %v", err)
		}
	}
	access, _, _ := e.mint("read:work", "Cursor")

	code, hdr, body := e.get("/bundle?scope=work", access)
	if code != 200 {
		t.Fatalf("bundle: %d %s", code, body)
	}
	if got := hdr.Get("Cache-Control"); got != "private, max-age=60" {
		t.Fatalf("Cache-Control = %q", got)
	}
	var b bundleResponse
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("bundle json: %v", err)
	}
	if b.Scope != "work" || b.AsOf == "" || len(b.Facts) != 2 || len(b.Episodes) != 1 {
		t.Fatalf("bundle = %+v", b)
	}
	if b.Episodes[0].ID != ep.ID || b.Episodes[0].Source != "test" || b.Episodes[0].TS == "" {
		t.Fatalf("bundle episode = %+v", b.Episodes[0])
	}
	if b.Facts[0].ID == "" || b.Facts[0].ValidFrom == "" || b.Facts[0].Claim == "" {
		t.Fatalf("bundle fact = %+v", b.Facts[0])
	}
	if b.Note != "" {
		t.Fatalf("unexpected note %q", b.Note)
	}

	// A tiny budget trims episodes first, then facts, and says so.
	code, _, body = e.get("/bundle?scope=work&max_tokens=5", access)
	if code != 200 {
		t.Fatalf("small bundle: %d %s", code, body)
	}
	b = bundleResponse{}
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("bundle json: %v", err)
	}
	if b.tokens() > 5 {
		t.Fatalf("bundle exceeds budget: %d tokens (%+v)", b.tokens(), b)
	}
	if b.Note != "trimmed to fit the token budget" {
		t.Fatalf("note = %q", b.Note)
	}

	// A scope the token lacks is forbidden even with a valid token.
	code, _, body = e.get("/bundle?scope=projects", access)
	if code != http.StatusForbidden || !strings.Contains(string(body), "scope_denied") {
		t.Fatalf("ungranted scope: %d %s", code, body)
	}
	// Bad input.
	if code, _, body = e.get("/bundle", access); code != http.StatusBadRequest || !strings.Contains(string(body), "invalid_input") {
		t.Fatalf("missing scope: %d %s", code, body)
	}
	if code, _, body = e.get("/bundle?scope=nonsense", access); code != http.StatusBadRequest {
		t.Fatalf("unknown scope: %d %s", code, body)
	}
	if code, _, body = e.get("/bundle?scope=work&max_tokens=abc", access); code != http.StatusBadRequest {
		t.Fatalf("bad max_tokens: %d %s", code, body)
	}
	// No token at all.
	if code, _, _ = e.get("/bundle?scope=work", ""); code != http.StatusUnauthorized {
		t.Fatalf("bundle without token: %d", code)
	}
}

func TestBundleEmptyScopeNote(t *testing.T) {
	e := newTestEnv(t)
	access, _, _ := e.mint("read:voice", "Cursor")
	code, _, body := e.get("/bundle?scope=voice", access)
	if code != 200 {
		t.Fatalf("bundle: %d %s", code, body)
	}
	var b bundleResponse
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("bundle json: %v", err)
	}
	if len(b.Facts) != 0 || len(b.Episodes) != 0 || b.Note != "nothing stored in this scope yet" {
		t.Fatalf("empty bundle = %+v", b)
	}
	if b.Facts == nil || b.Episodes == nil {
		t.Fatalf("empty arrays must be [] not null: %+v", b)
	}
}

func TestRevokedAccessTokenRejectedOnScopedMCPTool(t *testing.T) {
	e := newTestEnv(t)
	_, _ = e.seedScoped(t)
	access, _, _ := e.mint("read:work", "Cursor")

	call := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"shared"}}}`
	if code, body := e.rpc(access, call); code != http.StatusOK {
		t.Fatalf("tool before revoke: %d %s", code, body)
	}
	resp, err := http.PostForm(e.ts.URL+"/oauth/revoke", url.Values{"token": {access}})
	if err != nil {
		t.Fatalf("revoke: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("revoke status = %d", resp.StatusCode)
	}
	code, body := e.rpc(access, call)
	if code != http.StatusUnauthorized {
		t.Fatalf("revoked token MCP tool status = %d, want 401; body=%s", code, body)
	}
}

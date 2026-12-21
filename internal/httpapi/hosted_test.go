package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/oauth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

type hostedEnv struct {
	t       *testing.T
	control *store.Store
	ts      *httptest.Server
	oa      *oauth.Server
	resolve StoreResolver
	now     time.Time
}

func newHostedEnv(t *testing.T) *hostedEnv {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	control, err := store.Open(ctx, filepath.Join(dir, "control.db"))
	if err != nil {
		t.Fatalf("open control: %v", err)
	}
	signer, err := oauth.NewSigner()
	if err != nil {
		t.Fatalf("signer: %v", err)
	}
	e := &hostedEnv{t: t, control: control, now: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)}
	var mu sync.Mutex
	stores := map[string]*store.Store{}
	e.resolve = func(ctx context.Context, id string) (store.Data, error) {
		mu.Lock()
		defer mu.Unlock()
		if st, ok := stores[id]; ok {
			return st, nil
		}
		st, err := store.Open(ctx, filepath.Join(dir, "users", id, "sephira.db"))
		if err != nil {
			return nil, err
		}
		stores[id] = st
		return st, nil
	}
	oa := &oauth.Server{
		Store:       control,
		Signer:      signer,
		Issuer:      "http://placeholder",
		Now:         func() time.Time { return e.now },
		CurrentUser: SessionUser(control, func() time.Time { return e.now }),
		LoginPath:   "/login",
		NameFor: func(sub string) string {
			a, err := control.GetAccount(context.Background(), sub)
			if err != nil {
				return ""
			}
			return a.Name
		},
	}
	e.oa = oa
	e.ts = httptest.NewServer(NewHosted(control, oa, e.resolve, false))
	oa.Issuer = e.ts.URL
	t.Cleanup(func() {
		e.ts.Close()
		mu.Lock()
		for _, st := range stores {
			_ = st.Close()
		}
		mu.Unlock()
		_ = control.Close()
	})
	return e
}

func testClient() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{
		Jar:           jar,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (e *hostedEnv) do(c *http.Client, method, path string, form url.Values) (*http.Response, string) {
	e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, e.ts.URL+path, body)
	if err != nil {
		e.t.Fatalf("new request: %v", err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := c.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

// store resolves an account store for tests that seed it directly.
func (e *hostedEnv) store(t *testing.T, ctx context.Context, id string) *store.Store {
	t.Helper()
	d, err := e.resolve(ctx, id)
	if err != nil {
		t.Fatalf("resolve %s: %v", id, err)
	}
	st, ok := d.(*store.Store)
	if !ok {
		t.Fatalf("resolve %s: not a SQLite store", id)
	}
	return st
}

func (e *hostedEnv) signup(c *http.Client, email, name, password string) string {
	e.t.Helper()
	resp, body := e.do(c, "POST", "/signup", url.Values{
		"email": {email}, "name": {name}, "password": {password}, "next": {"/"},
	})
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		e.t.Fatalf("signup: %d %s %s", resp.StatusCode, resp.Header.Get("Location"), body)
	}
	acct, err := e.control.GetAccountByEmail(context.Background(), email)
	if err != nil {
		e.t.Fatalf("account after signup: %v", err)
	}
	return acct.ID
}

func TestHostedSignupHomeLogout(t *testing.T) {
	e := newHostedEnv(t)
	c := testClient()

	// Signed out: home sends you to login.
	resp, _ := e.do(c, "GET", "/", nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/login" {
		t.Fatalf("signed-out home: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, body := e.do(c, "GET", "/signup", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "Create your account") {
		t.Fatalf("signup page: %d", resp.StatusCode)
	}

	// Short password and bad email stay on the form with a message.
	resp, body = e.do(c, "POST", "/signup", url.Values{"email": {"a@example.com"}, "password": {"short"}, "next": {"/"}})
	if resp.StatusCode != 400 || !strings.Contains(body, "at least 8 characters") {
		t.Fatalf("short password: %d", resp.StatusCode)
	}
	resp, body = e.do(c, "POST", "/signup", url.Values{"email": {"not-an-email"}, "password": {"hunter2hunter2"}, "next": {"/"}})
	if resp.StatusCode != 400 || !strings.Contains(body, "valid email") {
		t.Fatalf("bad email: %d %s", resp.StatusCode, body)
	}

	acctID := e.signup(c, "Maverick@Example.com", "Maverick", "hunter2hunter2")
	if !strings.HasPrefix(acctID, "usr_") {
		t.Fatalf("account id = %q", acctID)
	}

	// Duplicate email.
	other := testClient()
	resp, body = e.do(other, "POST", "/signup", url.Values{"email": {"maverick@example.com"}, "password": {"hunter2hunter2"}, "next": {"/"}})
	if resp.StatusCode != 400 || !strings.Contains(body, "already has an account") {
		t.Fatalf("duplicate signup: %d", resp.StatusCode)
	}

	// The home page shows the account and the issuer, and the cookie is in the jar.
	resp, body = e.do(c, "GET", "/", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "maverick@example.com") || !strings.Contains(body, e.ts.URL) {
		t.Fatalf("home: %d %s", resp.StatusCode, body)
	}
	u, _ := url.Parse(e.ts.URL)
	found := false
	for _, ck := range c.Jar.Cookies(u) {
		if ck.Name == sessionCookieName {
			found = true
		}
	}
	if !found {
		t.Fatalf("no session cookie in jar")
	}

	// Logout revokes the session: home is login-only again.
	resp, _ = e.do(c, "POST", "/logout", nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/login" {
		t.Fatalf("logout: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = e.do(c, "GET", "/", nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/login" {
		t.Fatalf("home after logout: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestHostedLoginLimiterAndNext(t *testing.T) {
	e := newHostedEnv(t)
	owner := testClient()
	e.signup(owner, "owner@example.com", "Owner", "hunter2hunter2")

	c := testClient()
	resp, body := e.do(c, "GET", "/login", nil)
	if resp.StatusCode != 200 || !strings.Contains(body, "Welcome back") {
		t.Fatalf("login page: %d", resp.StatusCode)
	}
	resp, body = e.do(c, "POST", "/login", url.Values{"email": {"owner@example.com"}, "password": {"wrongpassword"}})
	if resp.StatusCode != 400 || !strings.Contains(body, "incorrect") {
		t.Fatalf("wrong password: %d %s", resp.StatusCode, body)
	}
	resp, _ = e.do(c, "GET", "/", nil)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("session created on failed login")
	}

	// Open redirect is refused: an absolute next is normalised to "/".
	resp, _ = e.do(c, "POST", "/login", url.Values{"email": {"owner@example.com"}, "password": {"hunter2hunter2"}, "next": {"https://evil.example/"}})
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/" {
		t.Fatalf("login redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	// A proper next is honoured.
	c2 := testClient()
	resp, _ = e.do(c2, "POST", "/login", url.Values{"email": {"owner@example.com"}, "password": {"hunter2hunter2"}, "next": {"/oauth/authorize?x=1"}})
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/oauth/authorize?x=1" {
		t.Fatalf("next redirect: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Ten bad attempts block the eleventh with 429, even with the right password.
	c3 := testClient()
	for i := 0; i < 10; i++ {
		resp, _ = e.do(c3, "POST", "/login", url.Values{"email": {"owner@example.com"}, "password": {"wrongpassword"}})
		if resp.StatusCode != 400 {
			t.Fatalf("attempt %d: %d", i, resp.StatusCode)
		}
	}
	resp, body = e.do(c3, "POST", "/login", url.Values{"email": {"owner@example.com"}, "password": {"hunter2hunter2"}})
	if resp.StatusCode != http.StatusTooManyRequests || !strings.Contains(body, "Too many attempts") {
		t.Fatalf("limiter: %d %s", resp.StatusCode, body)
	}
}

type hostedToken struct {
	AccessToken  string `json:"access_token"`
	IDToken      string `json:"id_token"`
	RefreshToken string `json:"refresh_token"`
	Scope        string `json:"scope"`
}

// hostedAuthorize registers a client, approves the given scope as the signed-in
// browser, and exchanges the code; it returns the tokens and the client id.
func (e *hostedEnv) hostedAuthorize(t *testing.T, browser *http.Client, scope string) (hostedToken, string) {
	t.Helper()
	regBody := `{"client_name":"Hosted Test App","redirect_uris":["http://127.0.0.1:9999/cb"]}`
	req, _ := http.NewRequest("POST", e.ts.URL+"/oauth/register", strings.NewReader(regBody))
	req.Header.Set("Content-Type", "application/json")
	regResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.NewDecoder(regResp.Body).Decode(&reg)
	regResp.Body.Close()
	if reg.ClientID == "" {
		t.Fatalf("register returned no client id")
	}

	verifier := strings.Repeat("q", 64)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	form := url.Values{
		"client_id":             {reg.ClientID},
		"redirect_uri":          {"http://127.0.0.1:9999/cb"},
		"state":                 {"st-h"},
		"scope":                 {scope},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
		"decision":              {"approve"},
	}
	for _, sc := range strings.Fields(scope) {
		form.Add("grant_scope", sc)
	}
	resp, body := e.do(browser, "POST", "/oauth/authorize", form)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("authorize: %d %s", resp.StatusCode, body)
	}
	loc, _ := url.Parse(resp.Header.Get("Location"))
	code := loc.Query().Get("code")
	if code == "" || loc.Query().Get("state") != "st-h" {
		t.Fatalf("redirect = %s", resp.Header.Get("Location"))
	}
	tokResp, err := http.PostForm(e.ts.URL+"/oauth/token", url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {"http://127.0.0.1:9999/cb"},
		"client_id":     {reg.ClientID},
		"code_verifier": {verifier},
	})
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	defer tokResp.Body.Close()
	var tok hostedToken
	if err := json.NewDecoder(tokResp.Body).Decode(&tok); err != nil {
		t.Fatalf("token decode: %v", err)
	}
	if tok.AccessToken == "" {
		t.Fatalf("no access token: %+v", tok)
	}
	return tok, reg.ClientID
}

func TestHostedAuthorizeRequiresSession(t *testing.T) {
	e := newHostedEnv(t)
	resp, _ := http.Post(e.ts.URL+"/oauth/register", "application/json",
		strings.NewReader(`{"client_name":"x","redirect_uris":["http://127.0.0.1:9999/cb"]}`))
	var reg struct {
		ClientID string `json:"client_id"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&reg)
	resp.Body.Close()

	q := url.Values{
		"response_type": {"code"}, "client_id": {reg.ClientID},
		"redirect_uri": {"http://127.0.0.1:9999/cb"}, "scope": {"read:work"}, "state": {"s"},
		"code_challenge":        {strings.Repeat("a", 43)},
		"code_challenge_method": {"S256"},
	}
	signedOut := testClient()
	res, _ := e.do(signedOut, "GET", "/oauth/authorize?"+q.Encode(), nil)
	if res.StatusCode != http.StatusFound {
		t.Fatalf("signed-out authorize: %d", res.StatusCode)
	}
	loc := res.Header.Get("Location")
	if !strings.HasPrefix(loc, "/login?next=") {
		t.Fatalf("Location = %q, want /login?next=", loc)
	}
	decoded, _ := url.QueryUnescape(loc)
	if !strings.Contains(decoded, "/oauth/authorize?") || !strings.Contains(decoded, "client_id="+reg.ClientID) {
		t.Fatalf("next lost the authorize URL: %q", decoded)
	}

	// With a session the consent screen renders.
	c := testClient()
	e.signup(c, "u@example.com", "U", "hunter2hunter2")
	res, body := e.do(c, "GET", "/oauth/authorize?"+q.Encode(), nil)
	if res.StatusCode != 200 || !strings.Contains(body, "wants to read your memory") {
		t.Fatalf("consent with session: %d %s", res.StatusCode, body)
	}
}

func TestHostedOIDCFlowAndIsolation(t *testing.T) {
	e := newHostedEnv(t)
	ctx := context.Background()
	alice := testClient()
	aliceID := e.signup(alice, "alice@example.com", "Alice", "hunter2hunter2")
	bob := testClient()
	bobID := e.signup(bob, "bob@example.com", "Bob", "hunter2hunter2")
	if aliceID == bobID {
		t.Fatalf("two accounts share an id")
	}

	// Each account's memory lives in its own store.
	stA := e.store(t, ctx, aliceID)
	stB := e.store(t, ctx, bobID)
	epA, err := stA.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: e.now, Scope: "work", Text: "alice private work note zebra"})
	if err != nil {
		t.Fatalf("add alice episode: %v", err)
	}
	epB, err := stB.AddEpisode(ctx, store.Episode{Source: "test", Role: "user", TS: e.now, Scope: "work", Text: "bob private work note zebra"})
	if err != nil {
		t.Fatalf("add bob episode: %v", err)
	}

	tokA, clientA := e.hostedAuthorize(t, alice, "openid profile read:work")
	tokB, _ := e.hostedAuthorize(t, bob, "openid profile read:work")

	// Grants are owned by the signed-in account.
	grants, err := e.control.ListGrants(ctx)
	if err != nil || len(grants) != 2 {
		t.Fatalf("grants = %v, err %v", grants, err)
	}
	owners := map[string]int{}
	for _, g := range grants {
		owners[g.UserID]++
	}
	if owners[aliceID] != 1 || owners[bobID] != 1 {
		t.Fatalf("grant owners = %v", owners)
	}

	// Token claims: sub is the account, aud is the client, name from the account.
	claims, err := e.oa.Signer.VerifyIDToken(tokA.IDToken, e.now)
	if err != nil {
		t.Fatalf("verify id_token: %v", err)
	}
	if claims.Sub != aliceID || claims.Aud != clientA || claims.Name != "Alice" {
		t.Fatalf("id_token claims = %+v", claims)
	}
	if claims.Iss != e.ts.URL {
		t.Fatalf("iss = %q, want %q", claims.Iss, e.ts.URL)
	}

	// userinfo carries the account name.
	req, _ := http.NewRequest("GET", e.ts.URL+"/userinfo", nil)
	req.Header.Set("Authorization", "Bearer "+tokA.AccessToken)
	ui, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("userinfo: %v", err)
	}
	var uiBody map[string]any
	_ = json.NewDecoder(ui.Body).Decode(&uiBody)
	ui.Body.Close()
	if uiBody["sub"] != aliceID || uiBody["name"] != "Alice" {
		t.Fatalf("userinfo = %v", uiBody)
	}

	// /mcp searches only the caller's store.
	_, bodyA := e.rpc(tokA.AccessToken, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"zebra"}}}`)
	if !strings.Contains(bodyA, epA.ID) || strings.Contains(bodyA, epB.ID) || strings.Contains(bodyA, "bob private") {
		t.Fatalf("alice search = %s", bodyA)
	}
	_, bodyB := e.rpc(tokB.AccessToken, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"zebra"}}}`)
	if !strings.Contains(bodyB, epB.ID) || strings.Contains(bodyB, epA.ID) || strings.Contains(bodyB, "alice private") {
		t.Fatalf("bob search = %s", bodyB)
	}

	// /bundle serves the caller's store too.
	codeA, _, bundleA := e.get("/bundle?scope=work", tokA.AccessToken)
	if codeA != 200 || !strings.Contains(string(bundleA), epA.ID) || strings.Contains(string(bundleA), epB.ID) {
		t.Fatalf("alice bundle: %d %s", codeA, bundleA)
	}
}

func (e *hostedEnv) rpc(access, msg string) (int, string) {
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

func (e *hostedEnv) get(path, access string) (int, http.Header, []byte) {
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

func TestHostedAuditPage(t *testing.T) {
	e := newHostedEnv(t)
	browser := testClient()
	acctID := e.signup(browser, "audit@example.com", "Audit", "hunter2hunter2")
	st, err := e.resolve(context.Background(), acctID)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := st.AppendAudit(context.Background(), store.AuditEntry{
		TS: "2026-12-21T10:00:00Z", Actor: "http:cli_test", Action: "search", Scope: "work,projects", ResultCount: 3,
	}); err != nil {
		t.Fatalf("append audit: %v", err)
	}

	// No session: redirect to login with the page as next.
	anon := testClient()
	resp, _ := e.do(anon, "GET", "/audit", nil)
	if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != "/login?next=/audit" {
		t.Fatalf("anonymous audit: %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}

	// Signed in: own rows rendered.
	resp, body := e.do(browser, "GET", "/audit", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit page: %d %s", resp.StatusCode, body)
	}
	for _, want := range []string{"http:cli_test", "search", "work,projects", "audit@example.com", "Hash"} {
		if !strings.Contains(body, want) {
			t.Fatalf("audit page missing %q", want)
		}
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("audit page Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}

	// Home page links to it.
	_, home := e.do(browser, "GET", "/", nil)
	if !strings.Contains(home, `href="/audit"`) {
		t.Fatalf("home page does not link to /audit")
	}

	// Another account never sees these rows.
	other := testClient()
	e.signup(other, "other@example.com", "Other", "hunter2hunter2")
	resp, body = e.do(other, "GET", "/audit", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other audit page: %d", resp.StatusCode)
	}
	if strings.Contains(body, "http:cli_test") || !strings.Contains(body, "No rows yet") {
		t.Fatalf("other account's audit page leaked rows or missed the empty state")
	}
}

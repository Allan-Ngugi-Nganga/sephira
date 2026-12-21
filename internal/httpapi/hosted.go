package httpapi

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/auth"
	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	sessionCookieName = "sephira_session"
	sessionTTL        = 30 * 24 * time.Hour
	maxPasswordLen    = 256
	auditPageLimit    = 200
)

func (s *Server) timeNow() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// SessionUser returns a CurrentUser callback for oauth.Server: it maps the
// request's session cookie to an account id through the control store.
func SessionUser(control store.Control, now func() time.Time) func(*http.Request) (string, bool) {
	return func(r *http.Request) (string, bool) {
		c, err := r.Cookie(sessionCookieName)
		if err != nil || c.Value == "" {
			return "", false
		}
		t := time.Now().UTC()
		if now != nil {
			t = now().UTC()
		}
		id, err := control.SessionAccount(r.Context(), store.SessionTokenHash(c.Value), t)
		if err != nil {
			return "", false
		}
		return id, true
	}
}

// sessionAccount returns the signed-in account id for the request, or "".
func (s *Server) sessionAccount(r *http.Request) string {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return ""
	}
	id, err := s.Store.SessionAccount(r.Context(), store.SessionTokenHash(c.Value), s.timeNow())
	if err != nil {
		return ""
	}
	return id
}

func newSessionToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, accountID string) error {
	token, err := newSessionToken()
	if err != nil {
		return err
	}
	now := s.timeNow()
	if err := s.Store.CreateSession(r.Context(), store.SessionTokenHash(token), accountID, now, sessionTTL); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionTTL.Seconds()),
		Expires:  now.Add(sessionTTL),
	})
	return nil
}

func (s *Server) clearSession(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		_ = s.Store.RevokeSession(r.Context(), store.SessionTokenHash(c.Value), s.timeNow())
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   s.secureCookies,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
	})
}

// safeNext only allows local absolute paths as post-login destinations.
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/"
	}
	return next
}

// attemptLimiter blocks a client after repeated failed logins (10 per 15 min).
type attemptLimiter struct {
	mu    sync.Mutex
	fails map[string][]time.Time
}

func newAttemptLimiter() *attemptLimiter {
	return &attemptLimiter{fails: map[string][]time.Time{}}
}

func (l *attemptLimiter) blocked(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-15 * time.Minute)
	kept := l.fails[key][:0]
	for _, t := range l.fails[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	l.fails[key] = kept
	return len(kept) >= 10
}

func (l *attemptLimiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.fails[key], now)
}

func (l *attemptLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.fails, key)
}

func clientKey(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (s *Server) registerAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /signup", s.handleSignupGet)
	mux.HandleFunc("POST /signup", s.handleSignupPost)
	mux.HandleFunc("GET /login", s.handleLoginGet)
	mux.HandleFunc("POST /login", s.handleLoginPost)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("GET /audit", s.handleAuditPage)
	mux.HandleFunc("GET /{$}", s.handleHome)
}

type authView struct {
	Mode    string // "login" or "signup"
	Heading string
	Lede    string
	Error   string
	Email   string
	Name    string
	Next    string
}

type homeView struct {
	Email    string
	Name     string
	Issuer   string
	Account  string
	SignupOK bool
}

type auditRowView struct {
	Seq     int64
	Time    string
	Actor   string
	Action  string
	Scope   string
	Results int
	Hash    string
}

type auditView struct {
	Email string
	Rows  []auditRowView
	Limit int
}

var authTmpl = template.Must(template.New("auth").Parse(authPageHTML))
var homeTmpl = template.Must(template.New("home").Parse(homePageHTML))
var auditTmpl = template.Must(template.New("audit").Parse(auditPageHTML))

const authCSS = `:root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body { margin: 0; min-height: 100vh; background: #070605; color: #efe7d5;
    font: 15px/1.55 Georgia, "Times New Roman", serif; display: flex; align-items: center; justify-content: center; padding: 32px 16px; }
  main { width: 100%; max-width: 420px; }
  .mono { font: 500 11px/1.4 ui-monospace, Menlo, Consolas, monospace; letter-spacing: .18em; text-transform: uppercase; color: #9c8f78; }
  h1 { font-size: 30px; line-height: 1.15; font-weight: 500; margin: 10px 0 8px; }
  p.lede { color: #b8ad97; margin: 0 0 22px; }
  .err { border: 1px solid #b4522f; color: #e7b49c; padding: 9px 11px; margin: 0 0 16px; font-size: 14px; }
  label { display: block; margin: 0 0 14px; }
  input[type=text], input[type=email], input[type=password] { display: block; width: 100%; margin-top: 6px; padding: 10px;
    background: #0e0c0a; color: #efe7d5; border: 1px solid #2a241c; font: inherit; font-size: 15px; letter-spacing: normal; text-transform: none; }
  button { font: 500 12px/1 ui-monospace, Menlo, Consolas, monospace; letter-spacing: .14em; text-transform: uppercase;
    padding: 13px 18px; cursor: pointer; border: 1px solid #c9ab6b; background: #c9ab6b; color: #0b0908; margin-top: 6px; }
  p.alt { color: #9c8f78; font-size: 14px; margin-top: 18px; }
  a { color: #c9ab6b; }
  code { font: 12px ui-monospace, Menlo, Consolas, monospace; color: #d8cdb4; word-break: break-all; }`

const authPageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Heading}} — Sephira</title>
<style>` + authCSS + `</style></head>
<body><main>
  <p class="mono">Sephira</p>
  <h1>{{.Heading}}</h1>
  <p class="lede">{{.Lede}}</p>
  {{if .Error}}<p class="err">{{.Error}}</p>{{end}}
  <form method="post" action="/{{.Mode}}">
    <input type="hidden" name="next" value="{{.Next}}">
    {{if eq .Mode "signup"}}
    <label class="mono">Display name<input type="text" name="name" value="{{.Name}}" maxlength="80" autocomplete="name"></label>
    {{end}}
    <label class="mono">Email<input type="email" name="email" value="{{.Email}}" required autocomplete="email"></label>
    <label class="mono">Password<input type="password" name="password" required minlength="8" autocomplete="{{if eq .Mode "signup"}}new-password{{else}}current-password{{end}}"></label>
    <button type="submit">{{if eq .Mode "signup"}}Create account{{else}}Log in{{end}}</button>
  </form>
  <p class="alt">{{if eq .Mode "signup"}}Already have an account? <a href="/login?next={{.Next}}">Log in</a>{{else}}New here? <a href="/signup?next={{.Next}}">Create an account</a>{{end}}</p>
</main></body></html>`

const homePageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Sephira</title>
<style>` + authCSS + ` main { max-width: 520px; }</style></head>
<body><main>
  <p class="mono">Sephira</p>
  <h1>Your memory, your call{{if .Name}}, {{.Name}}{{end}}.</h1>
  <p class="lede">Signed in as {{.Email}}.</p>
  <p class="mono">Add Sephira as an OpenID provider</p>
  <p><code>{{.Issuer}}</code></p>
  <p class="lede">Any app that lets you sign in with an OpenID Provider (issuer above) will show you the scopes it wants, and you choose what it may see.</p>
  <p class="alt"><a href="/audit">Audit log</a> — every read and refusal on record.</p>
  <form method="post" action="/logout"><button type="submit">Log out</button></form>
</main></body></html>`

const auditPageHTML = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Audit log — Sephira</title>
<style>` + authCSS + ` main { max-width: 860px; }
  .wrap { overflow-x: auto; margin: 18px 0 26px; }
  table { width: 100%; border-collapse: collapse; font: 12px/1.45 ui-monospace, Menlo, Consolas, monospace; color: #d8cdb4; }
  th, td { text-align: left; padding: 7px 8px; border-bottom: 1px solid #221d16; vertical-align: top; white-space: nowrap; }
  th { font-weight: 500; font-size: 10px; letter-spacing: .14em; text-transform: uppercase; color: #9c8f78; }
  td.num, th.num { text-align: right; }
  th.hash, td.hash { display: none; color: #9c8f78; }
  @media (min-width: 640px) { th.hash, td.hash { display: table-cell; } }
  .none { color: #b8ad97; }
</style></head>
<body><main>
  <p class="mono">Sephira — audit log</p>
  <h1>Every read, on the record.</h1>
  <p class="lede">The last {{.Limit}} rows for {{.Email}}, newest first. Searches, context reads and refusals all land here, hash-chained in order.</p>
  {{if .Rows}}
  <div class="wrap"><table>
    <thead><tr><th>#</th><th>When (UTC)</th><th>Actor</th><th>Action</th><th>Scope</th><th class="num">Hits</th><th class="hash">Hash</th></tr></thead>
    <tbody>
    {{range .Rows}}<tr><td>{{.Seq}}</td><td>{{.Time}}</td><td>{{.Actor}}</td><td>{{.Action}}</td><td>{{.Scope}}</td><td class="num">{{.Results}}</td><td class="hash">{{.Hash}}</td></tr>{{end}}
    </tbody>
  </table></div>
  {{else}}
  <p class="none">No rows yet. When an app reads from your memory, the read shows up here.</p>
  {{end}}
  <p class="alt"><a href="/">Back to your account</a></p>
</main></body></html>`

func (s *Server) renderAuth(w http.ResponseWriter, v authView, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = authTmpl.Execute(w, v)
}

func (s *Server) handleHome(w http.ResponseWriter, r *http.Request) {
	acct := s.sessionAccount(r)
	if acct == "" {
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	a, err := s.Store.GetAccount(r.Context(), acct)
	if err != nil {
		s.clearSession(w, r)
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	_ = homeTmpl.Execute(w, homeView{Email: a.Email, Name: a.Name, Issuer: s.OAuth.Issuer, Account: a.ID})
}

func (s *Server) handleAuditPage(w http.ResponseWriter, r *http.Request) {
	acct := s.sessionAccount(r)
	if acct == "" {
		http.Redirect(w, r, "/login?next=/audit", http.StatusFound)
		return
	}
	a, err := s.Store.GetAccount(r.Context(), acct)
	if err != nil {
		s.clearSession(w, r)
		http.Redirect(w, r, "/login", http.StatusFound)
		return
	}
	v := auditView{Email: a.Email, Limit: auditPageLimit}
	if s.resolve != nil {
		st, err := s.resolve(r.Context(), acct)
		if err != nil {
			http.Error(w, "could not open the account store", http.StatusInternalServerError)
			return
		}
		rows, err := st.ListAudit(r.Context(), auditPageLimit)
		if err != nil {
			http.Error(w, "could not read the audit log", http.StatusInternalServerError)
			return
		}
		for _, row := range rows {
			hash := row.Hash
			if len(hash) > 12 {
				hash = hash[:12]
			}
			v.Rows = append(v.Rows, auditRowView{Seq: row.Seq, Time: row.TS, Actor: row.Actor, Action: row.Action, Scope: row.Scope, Results: row.ResultCount, Hash: hash})
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	_ = auditTmpl.Execute(w, v)
}

func (s *Server) handleSignupGet(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if s.sessionAccount(r) != "" {
		http.Redirect(w, r, next, http.StatusFound)
		return
	}
	s.renderAuth(w, authView{
		Mode:    "signup",
		Heading: "Create your account",
		Lede:    "One account for your context. You choose what each app may read.",
		Next:    next,
	}, http.StatusOK)
}

func (s *Server) handleSignupPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form body", http.StatusBadRequest)
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	email := strings.TrimSpace(r.PostForm.Get("email"))
	name := strings.TrimSpace(r.PostForm.Get("name"))
	pw := r.PostForm.Get("password")
	v := authView{Mode: "signup", Heading: "Create your account", Lede: "One account for your context. You choose what each app may read.", Email: email, Name: name, Next: next}
	switch {
	case len(pw) < 8:
		v.Error = "Password must be at least 8 characters."
	case len(pw) > maxPasswordLen:
		v.Error = "Password is too long."
	default:
	}
	if v.Error != "" {
		s.renderAuth(w, v, http.StatusBadRequest)
		return
	}
	hash, err := auth.Hash(pw)
	if err != nil {
		v.Error = "Could not create the account. Try again."
		s.renderAuth(w, v, http.StatusInternalServerError)
		return
	}
	acct, err := s.Store.CreateAccount(r.Context(), store.Account{Email: email, Name: name, PasswordHash: hash})
	if errors.Is(err, store.ErrEmailTaken) {
		v.Error = "That email already has an account. Log in instead."
		s.renderAuth(w, v, http.StatusBadRequest)
		return
	}
	if err != nil {
		v.Error = "Enter a valid email address."
		s.renderAuth(w, v, http.StatusBadRequest)
		return
	}
	if err := s.startSession(w, r, acct.ID); err != nil {
		v.Error = "Could not start the session. Try again."
		s.renderAuth(w, v, http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, next, http.StatusFound)
}

func (s *Server) handleLoginGet(w http.ResponseWriter, r *http.Request) {
	next := safeNext(r.URL.Query().Get("next"))
	if s.sessionAccount(r) != "" {
		http.Redirect(w, r, next, http.StatusFound)
		return
	}
	s.renderAuth(w, authView{
		Mode:    "login",
		Heading: "Welcome back",
		Lede:    "Log in to manage what apps may read.",
		Next:    next,
	}, http.StatusOK)
}

func (s *Server) handleLoginPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form body", http.StatusBadRequest)
		return
	}
	next := safeNext(r.PostForm.Get("next"))
	email := strings.TrimSpace(r.PostForm.Get("email"))
	pw := r.PostForm.Get("password")
	v := authView{Mode: "login", Heading: "Welcome back", Lede: "Log in to manage what apps may read.", Email: email, Next: next}

	key := clientKey(r)
	if s.limit != nil && s.limit.blocked(key, s.timeNow()) {
		v.Error = "Too many attempts. Try again in a few minutes."
		s.renderAuth(w, v, http.StatusTooManyRequests)
		return
	}
	acct, err := s.Store.GetAccountByEmail(r.Context(), email)
	if err != nil || !auth.Verify(acct.PasswordHash, pw) {
		if s.limit != nil {
			s.limit.fail(key, s.timeNow())
		}
		v.Error = "Email or password is incorrect."
		s.renderAuth(w, v, http.StatusBadRequest)
		return
	}
	if s.limit != nil {
		s.limit.reset(key)
	}
	if err := s.startSession(w, r, acct.ID); err != nil {
		v.Error = "Could not start the session. Try again."
		s.renderAuth(w, v, http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, next, http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	// drain any body so keep-alive connections stay clean
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 4<<10))
	s.clearSession(w, r)
	http.Redirect(w, r, "/login", http.StatusFound)
}

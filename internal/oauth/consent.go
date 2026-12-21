package oauth

import (
	"html/template"
	"net/http"
)

type consentScope struct {
	Wire        string
	Label       string
	Description string
	Checked     bool
}

type consentView struct {
	ClientName     string
	Scopes         []consentScope
	ClientID       string
	RedirectURI    string
	State          string
	CodeChallenge  string
	Nonce          string
	RequestedScope string
	Error          string
}

var consentTmpl = template.Must(template.New("consent").Parse(consentHTML))

const consentHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Authorize {{.ClientName}} — Sephira</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body { margin: 0; min-height: 100vh; background: #070605; color: #efe7d5;
    font: 15px/1.55 Georgia, "Times New Roman", serif; display: flex; align-items: center; justify-content: center; padding: 32px 16px; }
  main { width: 100%; max-width: 520px; }
  .mono { font: 500 11px/1.4 ui-monospace, Menlo, Consolas, monospace; letter-spacing: .18em; text-transform: uppercase; color: #9c8f78; }
  h1 { font-size: 30px; line-height: 1.15; font-weight: 500; margin: 10px 0 8px; }
  h1 em { font-style: italic; color: #c9ab6b; }
  p.lede { color: #b8ad97; margin: 0 0 22px; }
  ul { list-style: none; margin: 0 0 18px; padding: 0; border-top: 1px solid #2a241c; }
  li { border-bottom: 1px solid #2a241c; }
  label.row { display: flex; gap: 12px; align-items: flex-start; padding: 13px 2px; cursor: pointer; }
  input[type=checkbox] { margin-top: 4px; accent-color: #c9ab6b; width: 16px; height: 16px; flex: none; }
  strong { display: block; font-weight: 600; color: #efe7d5; }
  em.desc { display: block; font-style: normal; font-size: 13px; color: #9c8f78; }
  .err { border: 1px solid #b4522f; color: #e7b49c; padding: 9px 11px; margin: 0 0 16px; font-size: 14px; }
  input[type=text] { width: 100%; margin-top: 6px; padding: 9px 10px; background: #0e0c0a; color: #efe7d5;
    border: 1px solid #2a241c; font: inherit; font-size: 14px; }
  .actions { display: flex; gap: 10px; margin-top: 20px; flex-wrap: wrap; }
  button { font: 500 12px/1 ui-monospace, Menlo, Consolas, monospace; letter-spacing: .14em; text-transform: uppercase;
    padding: 13px 18px; cursor: pointer; border: 1px solid #c9ab6b; background: #c9ab6b; color: #0b0908; }
  button.deny { background: transparent; color: #b8ad97; border-color: #3a3228; }
</style>
</head>
<body>
<main>
  <p class="mono">Sephira</p>
  <h1><em>{{.ClientName}}</em> wants to read your memory</h1>
  <p class="lede">Choose what {{.ClientName}} may see. You can revoke this later with <code>sephira grants revoke &lt;id&gt;</code>.</p>
  {{if .Error}}<p class="err">{{.Error}}</p>{{end}}
  <form method="post" action="/oauth/authorize">
    <input type="hidden" name="client_id" value="{{.ClientID}}">
    <input type="hidden" name="redirect_uri" value="{{.RedirectURI}}">
    <input type="hidden" name="state" value="{{.State}}">
    <input type="hidden" name="code_challenge" value="{{.CodeChallenge}}">
    <input type="hidden" name="code_challenge_method" value="S256">
    <input type="hidden" name="nonce" value="{{.Nonce}}">
    <input type="hidden" name="scope" value="{{.RequestedScope}}">
    <ul>
    {{range .Scopes}}
      <li><label class="row"><input type="checkbox" name="grant_scope" value="{{.Wire}}"{{if .Checked}} checked{{end}}>
        <span><strong>{{.Label}}</strong><em class="desc">{{.Description}}</em></span></label></li>
    {{end}}
    </ul>
    <label class="mono">Name this grant (optional)
      <input type="text" name="label" maxlength="80" placeholder="e.g. Cursor on my Mac">
    </label>
    <div class="actions">
      <button type="submit" name="decision" value="approve">Allow selected</button>
      <button type="submit" name="decision" value="deny" class="deny">Deny</button>
    </div>
  </form>
</main>
</body>
</html>`

// renderConsent shows the plain-language scope picker.
func (s *Server) renderConsent(w http.ResponseWriter, req authReq, checked map[string]bool, errMsg string, status int) {
	v := consentView{
		ClientName:     req.Client.Name,
		ClientID:       req.ClientID,
		RedirectURI:    req.RedirectURI,
		State:          req.State,
		CodeChallenge:  req.CodeChallenge,
		Nonce:          req.Nonce,
		RequestedScope: req.Scope,
		Error:          errMsg,
	}
	for _, info := range AllScopes {
		if contains(req.Scopes, info.Wire) {
			v.Scopes = append(v.Scopes, consentScope{info.Wire, info.Label, info.Description, checked[info.Wire]})
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = consentTmpl.Execute(w, v)
}

#!/usr/bin/env python3
"""End-to-end OIDC smoke test for a hosted Sephira provider.

Walks the flow a standard OIDC client would: discovery -> JWKS -> dynamic
client registration -> signup -> PKCE authorize + consent -> token (id_token
verified against JWKS) -> userinfo -> /bundle -> MCP tools/call -> refresh
rotation. Prints one PASS/FAIL line per step; exits non-zero on failure.
"""
import base64, hashlib, http.cookiejar, json, secrets, sys, urllib.error, urllib.parse, urllib.request

BASE = sys.argv[1].rstrip("/") if len(sys.argv) > 1 else "https://sephira.ngugi.work"
EMAIL = sys.argv[2] if len(sys.argv) > 2 else f"smoke-{secrets.token_hex(4)}@ngugi.work"
PASSWORD = "smoke-" + secrets.token_hex(12)
NAME = "OIDC smoke"
REDIRECT = "http://127.0.0.1:9/cb"
SCOPES = ["openid", "profile", "read:work", "read:projects"]

fails = 0
def check(name, cond, detail=""):
    global fails
    print(("PASS " if cond else "FAIL ") + name + (f" — {detail}" if detail else ""))
    if not cond:
        fails += 1

def b64u(b): return base64.urlsafe_b64encode(b).rstrip(b"=").decode()
def b64ud(s): return base64.urlsafe_b64decode(s + "=" * (-len(s) % 4))

def req(method, path, *, data=None, json_body=None, headers=None, opener=None):
    url = BASE + path
    h = dict(headers or {})
    body = None
    if json_body is not None:
        body = json.dumps(json_body).encode()
        h["Content-Type"] = "application/json"
    elif data is not None:
        body = urllib.parse.urlencode(data, doseq=True).encode()
        h["Content-Type"] = "application/x-www-form-urlencoded"
    r = urllib.request.Request(url, data=body, method=method, headers=h)
    op = opener or urllib.request.build_opener()
    try:
        resp = op.open(r, timeout=20)
        return resp.status, dict(resp.headers), resp.read().decode()
    except urllib.error.HTTPError as e:
        return e.code, dict(e.headers), e.read().decode()

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *a, **k): return None

# 1. discovery
st, _, body = req("GET", "/.well-known/openid-configuration")
disc = json.loads(body) if st == 200 else {}
check("discovery 200 + issuer", st == 200 and disc.get("issuer") == BASE, f"issuer={disc.get('issuer')}")
check("discovery endpoints", all(k in disc for k in ("authorization_endpoint", "token_endpoint", "jwks_uri", "userinfo_endpoint")))
check("discovery scopes", {"openid", "profile", "read:work"} <= set(disc.get("scopes_supported", [])),
      ",".join(disc.get("scopes_supported", [])))

# 2. jwks
st, _, body = req("GET", "/jwks.json")
jwks = json.loads(body).get("keys", []) if st == 200 else []
check("jwks has one Ed25519 key", st == 200 and len(jwks) == 1 and jwks[0].get("kty") == "OKP" and jwks[0].get("crv") == "Ed25519",
      f"kid={jwks[0].get('kid') if jwks else '-'}")

# 3. dynamic client registration
st, _, body = req("POST", "/oauth/register", json_body={"client_name": "sephira oidc smoke", "redirect_uris": [REDIRECT]})
reg = json.loads(body) if st in (200, 201) else {}
client_id = reg.get("client_id", "")
check("dynamic client registration", bool(client_id), client_id)

# 4. signup (session cookie)
jar = http.cookiejar.CookieJar()
browser = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
st, _, body = req("POST", "/signup", data={"email": EMAIL, "name": NAME, "password": PASSWORD, "next": "/"}, opener=browser)
check("signup + session cookie", st == 200 and any(c.name == "sephira_session" for c in jar), f"status={st} email={EMAIL}")

# 5. PKCE + authorize (consent)
verifier = b64u(secrets.token_bytes(48))
challenge = b64u(hashlib.sha256(verifier.encode()).digest())
state = secrets.token_urlsafe(12)
nonce = secrets.token_urlsafe(12)
params = {
    "response_type": "code", "client_id": client_id, "redirect_uri": REDIRECT,
    "scope": " ".join(SCOPES), "state": state, "nonce": nonce,
    "code_challenge": challenge, "code_challenge_method": "S256",
}
st, _, body = req("GET", "/oauth/authorize?" + urllib.parse.urlencode(params), opener=browser)
check("consent page renders", st == 200 and "grant_scope" in body, f"status={st}")

post = dict(params)
post.update({"decision": "approve", "grant_scope": SCOPES, "label": "smoke test"})
noredir = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar), NoRedirect)
st, hdrs, body = req("POST", "/oauth/authorize", data=post, opener=noredir)
loc = hdrs.get("Location") or hdrs.get("location") or ""
q = urllib.parse.parse_qs(urllib.parse.urlparse(loc).query)
code = q.get("code", [""])[0]
check("consent approve -> code", st == 302 and loc.startswith(REDIRECT) and bool(code) and q.get("state", [""])[0] == state,
      f"status={st} location_host={urllib.parse.urlparse(loc).netloc}")

# 6. token exchange
st, _, body = req("POST", "/oauth/token", data={
    "grant_type": "authorization_code", "code": code, "redirect_uri": REDIRECT,
    "client_id": client_id, "code_verifier": verifier,
})
tok = json.loads(body) if st == 200 else {}
access = tok.get("access_token", "")
id_token = tok.get("id_token", "")
refresh = tok.get("refresh_token", "")
check("token endpoint returns access+id+refresh", st == 200 and bool(access) and bool(id_token) and bool(refresh), f"status={st} token_type={tok.get('token_type')}")

# 7. verify id_token signature and claims with the published JWKS
ok_sig = False
claims = {}
try:
    h_s, p_s, sig_s = id_token.split(".")
    header = json.loads(b64ud(h_s))
    claims = json.loads(b64ud(p_s))
    from cryptography.hazmat.primitives.asymmetric.ed25519 import Ed25519PublicKey
    k = jwks[0]
    pub = Ed25519PublicKey.from_public_bytes(b64ud(k["x"]))
    pub.verify(b64ud(sig_s), f"{h_s}.{p_s}".encode())
    ok_sig = header.get("alg") == "EdDSA" and header.get("kid") == k.get("kid")
except Exception as e:  # noqa
    print("  id_token verify error:", e)
check("id_token signature verified with jwks", ok_sig)
check("id_token claims", claims.get("iss") == BASE and claims.get("aud") == client_id and claims.get("nonce") == nonce
      and str(claims.get("sub", "")).startswith("usr_") and claims.get("name") == NAME,
      f"sub={claims.get('sub')} aud={claims.get('aud')} name={claims.get('name')}")

# 8. userinfo
st, _, body = req("GET", "/userinfo", headers={"Authorization": "Bearer " + access})
ui = json.loads(body) if st == 200 else {}
check("userinfo", st == 200 and ui.get("sub") == claims.get("sub") and ui.get("name") == NAME, f"status={st}")
st, _, body = req("GET", "/userinfo")
check("userinfo without token -> 401", st == 401, f"status={st}")

# 9. bundle: granted scope works, ungranted scope is refused
st, _, body = req("GET", "/bundle?scope=work", headers={"Authorization": "Bearer " + access})
check("/bundle granted scope -> 200", st == 200, f"status={st} keys={sorted(json.loads(body).keys()) if st == 200 else body[:80]}")
st, _, body = req("GET", "/bundle?scope=voice", headers={"Authorization": "Bearer " + access})
check("/bundle ungranted scope -> 403 scope_denied", st == 403 and "scope_denied" in body, f"status={st}")

# 10. MCP tools/call
def rpc(access_token, name, arguments, id_=1):
    msg = {"jsonrpc": "2.0", "id": id_, "method": "tools/call", "params": {"name": name, "arguments": arguments}}
    st, _, body = req("POST", "/mcp", json_body=msg, headers={
        "Authorization": "Bearer " + access_token, "Accept": "application/json, text/event-stream"})
    if body.startswith("event:") or body.startswith("data:"):
        for line in body.splitlines():
            if line.startswith("data:"):
                body = line[5:].strip(); break
    try:
        return st, json.loads(body)
    except Exception:
        return st, {"raw": body[:200]}

st, out = rpc(access, "search_memory", {"query": "smoke"})
check("MCP search_memory over HTTP", st == 200 and "result" in out, f"status={st} keys={list(out.keys())}")
st, out = rpc(access, "get_context", {"scope": "voice"}, 2)
txt = json.dumps(out)
check("MCP out-of-scope get_context refused", "scope_denied" in txt, f"status={st} body={txt[:120]}")

# 11. refresh rotation: new tokens issued; reusing the old refresh token fails
st, _, body = req("POST", "/oauth/token", data={"grant_type": "refresh_token", "refresh_token": refresh, "client_id": client_id})
tok2 = json.loads(body) if st == 200 else {}
check("refresh rotation issues new tokens", st == 200 and tok2.get("access_token") and tok2.get("refresh_token") and tok2.get("refresh_token") != refresh, f"status={st}")
st, _, body = req("POST", "/oauth/token", data={"grant_type": "refresh_token", "refresh_token": refresh, "client_id": client_id})
check("old refresh token rejected", st == 400, f"status={st} body={body[:80]}")

print(f"\n{'ALL PASS' if fails == 0 else str(fails) + ' FAILED'} — against {BASE} (account {EMAIL})")
sys.exit(1 if fails else 0)

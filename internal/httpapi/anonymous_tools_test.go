package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestAnonymousToolsListAllowed(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.rpc("", `{"jsonrpc":"2.0","id":"probe-1","method":"tools/list"}`)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (%s)", code, body)
	}
	var resp struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  struct {
			Tools []struct {
				Name        string         `json:"name"`
				Description string         `json:"description"`
				InputSchema map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &resp); err != nil {
		t.Fatalf("bad JSON: %v (%s)", err, body)
	}
	if resp.JSONRPC != "2.0" || string(resp.ID) != `"probe-1"` {
		t.Fatalf("envelope = %+v id=%s", resp.JSONRPC, resp.ID)
	}
	want := map[string]bool{"search_memory": false, "get_context": false, "remember": false, "get_episode": false}
	for _, tool := range resp.Result.Tools {
		if _, ok := want[tool.Name]; !ok {
			t.Fatalf("unexpected tool %q", tool.Name)
		}
		if tool.Description == "" || len(tool.InputSchema) == 0 {
			t.Fatalf("tool %q missing description/schema", tool.Name)
		}
		want[tool.Name] = true
	}
	for name, seen := range want {
		if !seen {
			t.Fatalf("tool %q missing", name)
		}
	}

	// numeric id is echoed verbatim too
	_, body2 := e.rpc("", `{"jsonrpc":"2.0","id":42,"method":"tools/list"}`)
	if !strings.Contains(body2, `"id":42`) {
		t.Fatalf("numeric id not echoed: %.80s", body2)
	}
}

func TestAnonymousOtherMethodsStayUnauthorized(t *testing.T) {
	e := newTestEnv(t)
	bodies := map[string]string{
		"initialize":    `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		"tools/call":    `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"x"}}}`,
		"tools/call2":   `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_context","arguments":{"scope":"work"}}}`,
		"resources":     `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		"prompts":       `{"jsonrpc":"2.0","id":1,"method":"prompts/list"}`,
		"ping":          `{"jsonrpc":"2.0","id":1,"method":"ping"}`,
		"batch":         `[{"jsonrpc":"2.0","id":1,"method":"tools/list"}]`,
		"missing-id":    `{"jsonrpc":"2.0","method":"tools/list"}`,
		"wrong-version": `{"jsonrpc":"1.0","id":1,"method":"tools/list"}`,
		"malformed":     `{`,
		"empty":         ``,
		"empty-object":  `{}`,
		"json-null":     `null`,
	}
	for name, msg := range bodies {
		req, _ := http.NewRequest("POST", e.ts.URL+"/mcp", strings.NewReader(msg))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s: status %d, want 401 (%s)", name, resp.StatusCode, b)
		}
		if !strings.Contains(resp.Header.Get("WWW-Authenticate"), "oauth-protected-resource") {
			t.Fatalf("%s: missing WWW-Authenticate challenge (%q)", name, resp.Header.Get("WWW-Authenticate"))
		}
		if strings.Contains(string(b), `"tools"`) {
			t.Fatalf("%s: body leaked a tool list: %s", name, b)
		}
	}

	// a presented-but-invalid bearer never falls back to the anonymous path
	code, body := e.rpc("not-a-token", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if code != http.StatusUnauthorized || strings.Contains(body, `"tools"`) {
		t.Fatalf("garbage bearer on tools/list: %d %.80s", code, body)
	}
}

func TestAnonymousToolsListRateLimited(t *testing.T) {
	e := newTestEnv(t)
	msg := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	for i := 0; i < anonToolsPerMinute; i++ {
		if code, body := e.rpc("", msg); code != http.StatusOK {
			t.Fatalf("request %d: status %d (%s)", i+1, code, body)
		}
	}
	req, _ := http.NewRequest("POST", e.ts.URL+"/mcp", strings.NewReader(msg))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("post over limit: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("over limit status = %d, want 429", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Fatalf("429 without Retry-After")
	}
}

func TestAuthenticatedToolsListMatchesAnonymous(t *testing.T) {
	e := newTestEnv(t)
	access, _, _ := e.mint("read:work", "tools-list-client")
	code, authed := e.rpc(access, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if code != http.StatusOK {
		t.Fatalf("authenticated tools/list status %d (%s)", code, authed)
	}
	_, anon := e.rpc("", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	var a, b struct {
		Result struct {
			Tools json.RawMessage `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(authed), &a); err != nil {
		t.Fatalf("authed JSON: %v", err)
	}
	if err := json.Unmarshal([]byte(anon), &b); err != nil {
		t.Fatalf("anon JSON: %v", err)
	}
	var av, bv any
	if err := json.Unmarshal(a.Result.Tools, &av); err != nil {
		t.Fatalf("authed tools JSON: %v", err)
	}
	if err := json.Unmarshal(b.Result.Tools, &bv); err != nil {
		t.Fatalf("anon tools JSON: %v", err)
	}
	if !reflect.DeepEqual(av, bv) {
		t.Fatalf("tool schemas differ between authenticated and anonymous responses")
	}
}

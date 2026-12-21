package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

const importTestPayload = `{
  "episodes": [{"id":"e_sync1","source":"test","role":"user","ts":"2026-12-20T09:00:00Z","text":"imported zebra episode","scope":"work","conversation_id":"c1","project":"p1"}],
  "facts": [{"id":"f_sync1","claim":"Imported fact about zebra.","scope":"work","source_episode_id":"e_sync1","valid_from":"2026-12-01"}],
  "boundaries": [{"id":"b_sync1","rule":"Never mention zebra.","scope":"work","created_at":"2026-12-01T00:00:00Z"}]
}`

func (e *testEnv) postImport(access, body string) (int, string) {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.ts.URL+"/v1/import", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatalf("POST /v1/import: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestImportEndpoint(t *testing.T) {
	e := newTestEnv(t)
	access, _, clientID := e.mint("sync read:work", "sync client")

	code, body := e.postImport(access, importTestPayload)
	if code != 200 {
		t.Fatalf("import: %d %s", code, body)
	}
	var sum importSummary
	if err := json.Unmarshal([]byte(body), &sum); err != nil {
		t.Fatalf("summary json: %v", err)
	}
	if sum.Episodes.Imported != 1 || sum.Facts.Imported != 1 || sum.Boundaries.Imported != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	if sum.Episodes.Existing != 0 {
		t.Fatalf("summary = %+v", sum)
	}

	// Imported data is searchable and served.
	_, mcpBody := e.rpc(access, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"zebra"}}}`)
	if !strings.Contains(mcpBody, "e_sync1") {
		t.Fatalf("imported episode not searchable: %s", mcpBody)
	}
	code, _, bundle := e.get("/bundle?scope=work", access)
	if code != 200 || !strings.Contains(string(bundle), "Never mention zebra.") {
		t.Fatalf("bundle after import: %d %s", code, bundle)
	}

	// Second import is a no-op.
	code, body = e.postImport(access, importTestPayload)
	if code != 200 {
		t.Fatalf("second import: %d %s", code, body)
	}
	sum = importSummary{}
	_ = json.Unmarshal([]byte(body), &sum)
	if sum.Episodes.Imported != 0 || sum.Episodes.Existing != 1 || sum.Facts.Imported != 0 || sum.Boundaries.Imported != 0 {
		t.Fatalf("second summary = %+v", sum)
	}

	// Audit rows: action sync, the actor is the client, counts only.
	rows, err := e.st.ListAudit(context.Background(), 0)
	if err != nil {
		t.Fatalf("audit: %v", err)
	}
	syncs := 0
	actor := "http:" + clientID
	for _, r := range rows {
		if r.Action == "sync" {
			syncs++
			if r.Actor != actor || len(r.ResultIDs) != 0 {
				t.Fatalf("sync audit row = %+v", r)
			}
		}
	}
	if syncs != 2 {
		t.Fatalf("sync audit rows = %d, want 2 (rows %+v)", syncs, rows)
	}

	// Without the sync scope the endpoint refuses.
	readOnly, _, _ := e.mint("read:work", "read only")
	if code, body := e.postImport(readOnly, importTestPayload); code != http.StatusForbidden || !strings.Contains(body, "scope_denied") {
		t.Fatalf("import without sync scope: %d %s", code, body)
	}
	// No token.
	if code, _ := e.postImport("", importTestPayload); code != http.StatusUnauthorized {
		t.Fatalf("import without token: %d", code)
	}
	// Malformed JSON and invalid items.
	if code, body := e.postImport(access, "{"); code != http.StatusBadRequest || !strings.Contains(body, "invalid_input") {
		t.Fatalf("bad json: %d %s", code, body)
	}
	if code, body := e.postImport(access, `{"episodes":[{"id":"e_bad","source":"","role":"user","text":"x"}]}`); code != http.StatusBadRequest || !strings.Contains(body, "invalid_input") {
		t.Fatalf("bad episode: %d %s", code, body)
	}
}

func TestHostedImportIsolation(t *testing.T) {
	e := newHostedEnv(t)
	ctx := context.Background()
	alice := testClient()
	aliceID := e.signup(alice, "alice@example.com", "Alice", "hunter2hunter2")
	bob := testClient()
	bobID := e.signup(bob, "bob@example.com", "Bob", "hunter2hunter2")

	tokA, _ := e.hostedAuthorize(t, alice, "sync read:work")
	tokB, _ := e.hostedAuthorize(t, bob, "read:work")

	req, _ := http.NewRequest("POST", e.ts.URL+"/v1/import", strings.NewReader(importTestPayload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokA.AccessToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("alice import: %d", resp.StatusCode)
	}

	// The imported episode lives in alice's store only, and only she can search it.
	stA, _ := e.resolve(ctx, aliceID)
	stB, _ := e.resolve(ctx, bobID)
	if _, err := stA.GetEpisode(ctx, "e_sync1"); err != nil {
		t.Fatalf("alice store missing imported episode: %v", err)
	}
	if _, err := stB.GetEpisode(ctx, "e_sync1"); err == nil {
		t.Fatalf("bob gained alice's imported episode")
	}
	if _, body := e.rpc(tokA.AccessToken, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"zebra"}}}`); !strings.Contains(body, "e_sync1") {
		t.Fatalf("alice search: %s", body)
	}
	if _, body := e.rpc(tokB.AccessToken, `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"zebra"}}}`); strings.Contains(body, "e_sync1") {
		t.Fatalf("bob saw alice's imported episode: %s", body)
	}

	// Bob's token has no sync scope: his import is refused and stores nothing.
	form := url.Values{}
	_ = form
	req, _ = http.NewRequest("POST", e.ts.URL+"/v1/import", strings.NewReader(`{"episodes":[{"id":"e_bobimport","source":"test","role":"user","text":"bob import"}]}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tokB.AccessToken)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("bob import: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bob import without sync scope: %d", resp.StatusCode)
	}
	if _, err := stB.GetEpisode(ctx, "e_bobimport"); err == nil {
		t.Fatalf("bob import stored despite missing scope")
	}
}

func TestImportAppliesTombstones(t *testing.T) {
	e := newTestEnv(t)
	access, _, _ := e.mint("sync read:work", "sync client")
	if code, body := e.postImport(access, importTestPayload); code != 200 {
		t.Fatalf("import: %d %s", code, body)
	}

	// A tombstone for the imported episode removes it and the fact that cites it.
	del := `{"deleted":[{"id":"e_sync1","kind":"episode","deleted_at":"2026-12-21T10:00:00Z"}]}`
	code, body := e.postImport(access, del)
	if code != 200 {
		t.Fatalf("delete import: %d %s", code, body)
	}
	var sum importSummary
	if err := json.Unmarshal([]byte(body), &sum); err != nil {
		t.Fatalf("summary: %v", err)
	}
	if sum.Deleted.Received != 1 || sum.Deleted.Deleted != 1 {
		t.Fatalf("deleted summary = %+v", sum.Deleted)
	}
	_, mcpBody := e.rpc(access, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"search_memory","arguments":{"query":"zebra"}}}`)
	if strings.Contains(mcpBody, "e_sync1") {
		t.Fatalf("forgotten episode still searchable: %s", mcpBody)
	}
	_, _, bundle := e.get("/bundle?scope=work", access)
	if strings.Contains(string(bundle), "Imported fact about zebra.") {
		t.Fatalf("derived fact still in bundle: %s", bundle)
	}
	if !strings.Contains(string(bundle), "Never mention zebra.") {
		t.Fatalf("boundary should survive: %s", bundle)
	}

	// Again: already gone, so it counts as received but not deleted.
	code, body = e.postImport(access, del)
	if code != 200 {
		t.Fatalf("second delete import: %d %s", code, body)
	}
	sum = importSummary{}
	_ = json.Unmarshal([]byte(body), &sum)
	if sum.Deleted.Received != 1 || sum.Deleted.Deleted != 0 {
		t.Fatalf("second deleted summary = %+v", sum.Deleted)
	}

	// The fact can also be named directly once it exists.
	code, body = e.postImport(access, importTestPayload)
	if code != 200 {
		t.Fatalf("re-import: %d %s", code, body)
	}
	code, body = e.postImport(access, `{"deleted":[{"id":"f_sync1","kind":"fact","deleted_at":"2026-12-21T10:00:00Z"}]}`)
	if code != 200 {
		t.Fatalf("fact tombstone: %d %s", code, body)
	}
	sum = importSummary{}
	_ = json.Unmarshal([]byte(body), &sum)
	if sum.Deleted.Deleted != 1 {
		t.Fatalf("fact tombstone summary = %+v", sum.Deleted)
	}

	// Unknown kind is rejected.
	if code, _ := e.postImport(access, `{"deleted":[{"id":"b_sync1","kind":"boundary","deleted_at":"2026-12-21T10:00:00Z"}]}`); code != 400 {
		t.Fatalf("unknown kind status = %d", code)
	}
}

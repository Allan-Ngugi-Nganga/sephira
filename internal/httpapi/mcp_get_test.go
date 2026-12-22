package httpapi

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMCPGetExplainsEndpoint(t *testing.T) {
	e := newTestEnv(t)
	resp, err := http.Get(e.ts.URL + "/mcp")
	if err != nil {
		t.Fatalf("get /mcp: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp status = %d, want 405", resp.StatusCode)
	}
	if resp.Header.Get("Allow") != "POST" {
		t.Fatalf("Allow = %q, want POST", resp.Header.Get("Allow"))
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "MCP endpoint") || !strings.Contains(string(body), "/signup") {
		t.Fatalf("GET /mcp body does not explain the endpoint: %.200s", body)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp2, err := client.Get(e.ts.URL + "/mcp/")
	if err != nil {
		t.Fatalf("get /mcp/: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusPermanentRedirect || resp2.Header.Get("Location") != "/mcp" {
		t.Fatalf("GET /mcp/ = %d location %q, want 308 -> /mcp", resp2.StatusCode, resp2.Header.Get("Location"))
	}
}

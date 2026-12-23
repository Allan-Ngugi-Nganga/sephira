package mcp

import (
	"encoding/json"
	"testing"
)

func TestToolsHaveExplicitAnnotations(t *testing.T) {
	var list struct {
		Tools []struct {
			Name        string `json:"name"`
			Annotations *struct {
				ReadOnlyHint    *bool `json:"readOnlyHint"`
				DestructiveHint *bool `json:"destructiveHint"`
				IdempotentHint  *bool `json:"idempotentHint"`
				OpenWorldHint   *bool `json:"openWorldHint"`
			} `json:"annotations"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(PublicToolsList(), &list); err != nil {
		t.Fatalf("unmarshal tools: %v", err)
	}
	if len(list.Tools) != 4 {
		t.Fatalf("got %d tools, want 4", len(list.Tools))
	}
	for _, tool := range list.Tools {
		a := tool.Annotations
		if a == nil || a.ReadOnlyHint == nil || a.DestructiveHint == nil || a.IdempotentHint == nil || a.OpenWorldHint == nil {
			t.Errorf("%s is missing one or more explicit annotation hints", tool.Name)
			continue
		}
		wantReadOnly := tool.Name != "remember"
		if *a.ReadOnlyHint != wantReadOnly {
			t.Errorf("%s readOnlyHint = %v, want %v", tool.Name, *a.ReadOnlyHint, wantReadOnly)
		}
		if *a.DestructiveHint {
			t.Errorf("%s destructiveHint = true, want false", tool.Name)
		}
		if *a.OpenWorldHint {
			t.Errorf("%s openWorldHint = true, want false", tool.Name)
		}
	}
}

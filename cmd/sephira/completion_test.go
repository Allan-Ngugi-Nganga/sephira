package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCompletionScripts(t *testing.T) {
	for shell, header := range map[string]string{
		"bash": "# bash completion for sephira\n",
		"zsh":  "#compdef sephira\n",
		"fish": "# fish completion for sephira\n",
	} {
		t.Run(shell, func(t *testing.T) {
			var out bytes.Buffer
			if err := runCompletion([]string{shell}, &out); err != nil {
				t.Fatal(err)
			}
			script := out.String()
			if !strings.HasPrefix(script, header) {
				t.Errorf("script does not start with %q", header)
			}
			for _, word := range []string{
				"mcp", "serve", "capture", "search", "audit", "doctor", "boundary", "review", "grants",
				"account", "sync", "forget", "export", "import", "index", "link", "version", "completion",
				"source", "scope", "db", "checkpoint-dir", "dry-run", "limit", "json", "since", "until", "verify",
			} {
				if !strings.Contains(script, word) {
					t.Errorf("script does not name %q", word)
				}
			}
		})
	}
}

func TestCompletionRejectsBadArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"powershell"}, {"bash", "zsh"}} {
		var out bytes.Buffer
		err := runCompletion(args, &out)
		if err == nil {
			t.Fatalf("runCompletion(%q) = nil, want an error", args)
		}
		for _, shell := range []string{"bash", "zsh", "fish"} {
			if !strings.Contains(err.Error(), shell) {
				t.Errorf("runCompletion(%q) error %q does not name %s", args, err, shell)
			}
		}
		if out.Len() != 0 {
			t.Errorf("runCompletion(%q) wrote %q", args, out.String())
		}
	}
}

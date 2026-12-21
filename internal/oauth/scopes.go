package oauth

import "strings"

// Wire scope names (docs/protocol.md §5).
const (
	ScopeOpenID          = "openid"
	ScopeProfile         = "profile"
	ScopeSync            = "sync"
	ScopeReadIdentity    = "read:identity"
	ScopeReadWork        = "read:work"
	ScopeReadVoice       = "read:voice"
	ScopeReadPreferences = "read:preferences"
	ScopeReadProjects    = "read:projects"
	ScopePropose         = "propose"
)

// ScopeInfo describes one wire scope for the consent screen.
type ScopeInfo struct {
	Wire        string
	Label       string
	Description string
}

// AllScopes is the canonical order shown on the consent screen.
var AllScopes = []ScopeInfo{
	{ScopeOpenID, "Sign you in", "Issues an ID token with your user id for this app."},
	{ScopeProfile, "Display name", "Adds your display name to the ID token and userinfo."},
	{ScopeReadIdentity, "Who you are", "Name, location, education, one-line description."},
	{ScopeReadWork, "Work history", "Roles, clients, what shipped, numbers."},
	{ScopeReadVoice, "Voice and writing", "Writing samples, tone, idioms, things never said."},
	{ScopeReadPreferences, "Preferences", "Timezone, tools, formatting, standing rules."},
	{ScopeReadProjects, "Projects", "Project names, decisions and why, current status."},
	{ScopeSync, "Import your data", "Push episodes, facts and boundaries from a local Sephira database into this account."},
	{ScopePropose, "Propose facts", "Submit facts for your approval. Never writes directly."},
}

// ValidWireScope reports whether s is one of the six wire scopes.
func ValidWireScope(s string) bool {
	for _, sc := range AllScopes {
		if sc.Wire == s {
			return true
		}
	}
	return false
}

// WireScopes lists every wire scope in canonical order.
func WireScopes() []string {
	out := make([]string, 0, len(AllScopes))
	for _, sc := range AllScopes {
		out = append(out, sc.Wire)
	}
	return out
}

// ParseWireScopes returns the valid scopes in s, deduplicated, in input order.
func ParseWireScopes(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, f := range strings.Fields(s) {
		if ValidWireScope(f) && !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	return out
}

// InternalScopes maps wire scopes to the internal names the MCP server uses
// ("read:work" -> "work", "propose" -> "propose"). Unknown scopes are dropped.
func InternalScopes(wire []string) []string {
	out := make([]string, 0, len(wire))
	seen := map[string]bool{}
	for _, w := range wire {
		w = strings.TrimSpace(w)
		if !ValidWireScope(w) || w == ScopeOpenID || w == ScopeProfile || w == ScopeSync {
			continue
		}
		name := w
		if strings.HasPrefix(w, "read:") {
			name = strings.TrimPrefix(w, "read:")
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

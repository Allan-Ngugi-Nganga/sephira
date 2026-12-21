package mcp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	defaultBudgetTokens = 300
	maxBudgetTokens     = 2000
	charsPerToken       = 4
	minClaimRunes       = 6
	maxClaimRunes       = 300
	maxKeyRunes         = 64
)

// ToolError is an MCP tool error carrying a protocol error code.
type ToolError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *ToolError) Error() string { return e.Code + ": " + e.Message }

func invalidInput(format string, args ...any) error {
	return &ToolError{Code: "invalid_input", Message: fmt.Sprintf(format, args...)}
}

func internalError() error {
	return &ToolError{Code: "internal", Message: "internal error"}
}

func scopeDenied(scope string) error {
	return &ToolError{Code: "scope_denied", Message: fmt.Sprintf("scope %q is not granted", scope)}
}

func validScope(scope string) bool {
	switch scope {
	case "identity", "work", "voice", "preferences", "projects":
		return true
	default:
		return false
	}
}

// toolErrorResult renders an error as an MCP tool error: isError true and a
// JSON text content {"code": ..., "message": ...}.
func toolErrorResult(err error) *mcp.CallToolResult {
	te := &ToolError{Code: "internal", Message: "internal error"}
	var found *ToolError
	if errors.As(err, &found) {
		te = found
	}
	body, merr := json.Marshal(te)
	if merr != nil {
		body = []byte(`{"code":"internal","message":"internal error"}`)
	}
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: string(body)}},
	}
}

// GetContextInput is the typed input for get_context.
type GetContextInput struct {
	Scope        string `json:"scope" jsonschema:"one of identity, work, voice, preferences, projects"`
	Subject      string `json:"subject,omitempty" jsonschema:"optional subject to focus the response"`
	BudgetTokens int    `json:"budget_tokens,omitempty" jsonschema:"token budget, default 300, max 2000"`
}

// ContextFact is one fact in the get_context response.
type ContextFact struct {
	ID              string `json:"id"`
	Claim           string `json:"claim"`
	Scope           string `json:"scope"`
	ValidFrom       string `json:"valid_from"`
	SourceEpisodeID string `json:"source_episode_id"`
	Key             string `json:"key,omitempty"`
	Revision        int    `json:"revision"`
	Validity        string `json:"validity"`
}

// GetContextOutput is the structured output for get_context.
type GetContextOutput struct {
	Scope       string        `json:"scope"`
	AsOf        string        `json:"as_of"`
	Facts       []ContextFact `json:"facts"`
	Boundaries  []string      `json:"boundaries"`
	StaleHidden int           `json:"stale_hidden"`
	Note        string        `json:"note"`
}

// HandleGetContext is the in-process entry point behind get_context.
func (s *Server) HandleGetContext(ctx context.Context, in GetContextInput) (GetContextOutput, error) {
	scope := strings.TrimSpace(in.Scope)
	out := GetContextOutput{Scope: scope, Facts: []ContextFact{}, Boundaries: []string{}}
	if scope == "" {
		return out, invalidInput("scope is required")
	}
	if !validScope(scope) {
		return out, invalidInput("scope must be one of identity, work, voice, preferences, projects")
	}
	if !s.granted()[scope] {
		if aerr := s.auditDenied(ctx, "read_denied", scope, ""); aerr != nil {
			return out, aerr
		}
		return out, scopeDenied(scope)
	}
	budget := in.BudgetTokens
	if budget <= 0 {
		budget = defaultBudgetTokens
	}
	if budget > maxBudgetTokens {
		budget = maxBudgetTokens
	}
	// Negative context: every active boundary for this scope plus the global
	// ones. Always returned in full, outside the fact token budget.
	bounds, err := s.store.ActiveBoundariesFor(ctx, scope)
	if err != nil {
		return GetContextOutput{}, fmt.Errorf("get context boundaries: %w", err)
	}
	for _, b := range bounds {
		out.Boundaries = append(out.Boundaries, b.Rule)
	}
	facts, err := s.store.ListFacts(ctx, scope, 0)
	if err != nil {
		return GetContextOutput{}, fmt.Errorf("get context: %w", err)
	}
	out.AsOf = time.Now().UTC().Format(time.RFC3339)
	maxChars := budget * charsPerToken
	used := 0
	budgetFull := false
	for _, f := range facts {
		validity, err := s.store.FactValidity(ctx, f)
		if err != nil {
			return GetContextOutput{}, fmt.Errorf("get context validity: %w", err)
		}
		if validity != store.ValidityValid {
			out.StaleHidden++
			continue
		}
		if budgetFull {
			continue
		}
		cost := utf8.RuneCountInString(f.Claim)
		if used+cost > maxChars {
			budgetFull = true
			continue
		}
		used += cost
		out.Facts = append(out.Facts, ContextFact{
			ID:              f.ID,
			Claim:           f.Claim,
			Scope:           f.Scope,
			ValidFrom:       f.ValidFrom,
			SourceEpisodeID: f.SourceEpisodeID,
			Key:             f.Key,
			Revision:        f.Rev,
			Validity:        validity,
		})
	}
	switch {
	case len(facts) == 0:
		out.Note = "No active facts for this scope."
	case len(out.Facts) == 0 && out.StaleHidden == len(facts):
		out.Note = "No verifiable facts for this scope."
	case len(out.Facts) == 0:
		out.Note = "No facts fit within the token budget."
	}
	if out.StaleHidden > 0 {
		hidden := fmt.Sprintf("%d fact(s) hidden: stale or unverifiable evidence.", out.StaleHidden)
		if out.Note == "" {
			out.Note = hidden
		} else {
			out.Note += " " + hidden
		}
	}
	resultIDs := make([]string, 0, len(out.Facts))
	for _, f := range out.Facts {
		resultIDs = append(resultIDs, f.ID)
	}
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       s.who(),
		Action:      "read",
		Scope:       scope,
		ResultIDs:   resultIDs,
		ResultCount: len(resultIDs),
	}); err != nil {
		return GetContextOutput{}, fmt.Errorf("audit get_context: %w", err)
	}
	return out, nil
}

func (s *Server) handleGetContext(ctx context.Context, _ *mcp.CallToolRequest, in GetContextInput) (*mcp.CallToolResult, GetContextOutput, error) {
	out, err := s.HandleGetContext(ctx, in)
	if err != nil {
		return toolErrorResult(err), GetContextOutput{}, nil
	}
	return &mcp.CallToolResult{}, out, nil
}

// RememberInput is the typed input for remember.
type RememberInput struct {
	Claim            string `json:"claim" jsonschema:"6 to 300 characters"`
	Scope            string `json:"scope" jsonschema:"one of identity, work, voice, preferences, projects"`
	SourceEpisodeID  string `json:"source_episode_id" jsonschema:"id of the episode supporting the claim"`
	Key              string `json:"key,omitempty" jsonschema:"optional stable key; a keyed proposal replaces the active fact with the same scope and key"`
	EvidenceQuote    string `json:"evidence_quote,omitempty" jsonschema:"optional verbatim substring of the source episode text"`
	ExpectedRevision int    `json:"expected_revision,omitempty" jsonschema:"revision of the active keyed fact you expect to replace; 0 means none"`
}

// RememberOutput is the structured output for remember.
type RememberOutput struct {
	ProposalID string `json:"proposal_id"`
	Status     string `json:"status"`
}

// HandleRemember is the in-process entry point behind remember.
func (s *Server) HandleRemember(ctx context.Context, in RememberInput) (RememberOutput, error) {
	out := RememberOutput{}
	if !s.granted()["propose"] {
		if aerr := s.auditDenied(ctx, "propose_denied", strings.TrimSpace(in.Scope), ""); aerr != nil {
			return out, aerr
		}
		return out, scopeDenied("propose")
	}
	claim := strings.TrimSpace(in.Claim)
	n := utf8.RuneCountInString(claim)
	if n < minClaimRunes || n > maxClaimRunes {
		return out, invalidInput("claim must be between %d and %d characters", minClaimRunes, maxClaimRunes)
	}
	scope := strings.TrimSpace(in.Scope)
	if !validScope(scope) {
		return out, invalidInput("scope must be one of identity, work, voice, preferences, projects")
	}
	if !s.granted()[scope] {
		if aerr := s.auditDenied(ctx, "propose_denied", scope, ""); aerr != nil {
			return out, aerr
		}
		return out, scopeDenied(scope)
	}
	src := strings.TrimSpace(in.SourceEpisodeID)
	if src == "" {
		return out, invalidInput("source_episode_id is required")
	}
	ep, err := s.store.GetEpisode(ctx, src)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, invalidInput("source_episode_id not found")
		}
		return out, internalError()
	}
	// A proposal must not read, quote-check or conflict against an episode the
	// caller could not read itself.
	if !s.granted()[ep.Scope] {
		if aerr := s.auditDenied(ctx, "propose_denied", ep.Scope, ""); aerr != nil {
			return out, aerr
		}
		return out, scopeDenied(ep.Scope)
	}
	key := strings.TrimSpace(in.Key)
	if utf8.RuneCountInString(key) > maxKeyRunes {
		return out, invalidInput("key must be at most %d characters", maxKeyRunes)
	}
	if in.ExpectedRevision < 0 {
		return out, invalidInput("expected_revision must be >= 0")
	}
	quote := strings.TrimSpace(in.EvidenceQuote)
	if quote != "" && !strings.Contains(ep.Text, quote) {
		return out, invalidInput("evidence_quote must be a substring of the source episode text")
	}
	if key != "" {
		existing, found, err := s.store.ActiveFactByKey(ctx, scope, key)
		if err != nil {
			return out, internalError()
		}
		if found && existing.Rev != in.ExpectedRevision {
			return out, &ToolError{
				Code: "conflict",
				Message: fmt.Sprintf(
					"fact %s is at revision %d with claim %q; re-read and retry with expected_revision %d",
					existing.ID, existing.Rev, existing.Claim, existing.Rev),
			}
		}
	}
	p, err := s.store.AddProposal(ctx, store.Proposal{
		Claim:            claim,
		Scope:            scope,
		SourceEpisodeID:  src,
		Key:              key,
		EvidenceQuote:    quote,
		ExpectedRevision: in.ExpectedRevision,
	})
	if err != nil {
		return out, internalError()
	}
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       s.who(),
		Action:      "propose",
		Scope:       scope,
		ResultIDs:   []string{p.ID},
		ResultCount: 1,
	}); err != nil {
		return out, internalError()
	}
	return RememberOutput{ProposalID: p.ID, Status: p.Status}, nil
}

func (s *Server) handleRemember(ctx context.Context, _ *mcp.CallToolRequest, in RememberInput) (*mcp.CallToolResult, RememberOutput, error) {
	out, err := s.HandleRemember(ctx, in)
	if err != nil {
		return toolErrorResult(err), RememberOutput{}, nil
	}
	return &mcp.CallToolResult{}, out, nil
}

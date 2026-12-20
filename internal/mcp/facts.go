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
}

// GetContextOutput is the structured output for get_context.
type GetContextOutput struct {
	Scope string        `json:"scope"`
	AsOf  string        `json:"as_of"`
	Facts []ContextFact `json:"facts"`
	Note  string        `json:"note"`
}

// HandleGetContext is the in-process entry point behind get_context.
func (s *Server) HandleGetContext(ctx context.Context, in GetContextInput) (GetContextOutput, error) {
	scope := strings.TrimSpace(in.Scope)
	out := GetContextOutput{Scope: scope, Facts: []ContextFact{}}
	if scope == "" {
		return out, invalidInput("scope is required")
	}
	if !validScope(scope) {
		return out, invalidInput("scope must be one of identity, work, voice, preferences, projects")
	}
	budget := in.BudgetTokens
	if budget <= 0 {
		budget = defaultBudgetTokens
	}
	if budget > maxBudgetTokens {
		budget = maxBudgetTokens
	}
	facts, err := s.store.ListFacts(ctx, scope, 0)
	if err != nil {
		return GetContextOutput{}, fmt.Errorf("get context: %w", err)
	}
	out.AsOf = time.Now().UTC().Format(time.RFC3339)
	maxChars := budget * charsPerToken
	used := 0
	for _, f := range facts {
		cost := utf8.RuneCountInString(f.Claim)
		if used+cost > maxChars {
			break
		}
		used += cost
		out.Facts = append(out.Facts, ContextFact{
			ID:              f.ID,
			Claim:           f.Claim,
			Scope:           f.Scope,
			ValidFrom:       f.ValidFrom,
			SourceEpisodeID: f.SourceEpisodeID,
		})
	}
	if len(facts) == 0 {
		out.Note = "No active facts for this scope."
	} else if len(out.Facts) == 0 {
		out.Note = "No facts fit within the token budget."
	}
	resultIDs := make([]string, 0, len(out.Facts))
	for _, f := range out.Facts {
		resultIDs = append(resultIDs, f.ID)
	}
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       "stdio",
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
	Claim           string `json:"claim" jsonschema:"6 to 300 characters"`
	Scope           string `json:"scope" jsonschema:"one of identity, work, voice, preferences, projects"`
	SourceEpisodeID string `json:"source_episode_id" jsonschema:"id of the episode supporting the claim"`
}

// RememberOutput is the structured output for remember.
type RememberOutput struct {
	ProposalID string `json:"proposal_id"`
	Status     string `json:"status"`
}

// HandleRemember is the in-process entry point behind remember.
func (s *Server) HandleRemember(ctx context.Context, in RememberInput) (RememberOutput, error) {
	out := RememberOutput{}
	claim := strings.TrimSpace(in.Claim)
	n := utf8.RuneCountInString(claim)
	if n < minClaimRunes || n > maxClaimRunes {
		return out, invalidInput("claim must be between %d and %d characters", minClaimRunes, maxClaimRunes)
	}
	scope := strings.TrimSpace(in.Scope)
	if !validScope(scope) {
		return out, invalidInput("scope must be one of identity, work, voice, preferences, projects")
	}
	src := strings.TrimSpace(in.SourceEpisodeID)
	if src == "" {
		return out, invalidInput("source_episode_id is required")
	}
	if _, err := s.store.GetEpisode(ctx, src); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return out, invalidInput("source_episode_id not found")
		}
		return out, internalError()
	}
	p, err := s.store.AddProposal(ctx, store.Proposal{
		Claim:           claim,
		Scope:           scope,
		SourceEpisodeID: src,
	})
	if err != nil {
		return out, internalError()
	}
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       "stdio",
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

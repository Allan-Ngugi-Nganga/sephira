package mcp

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

// GetEpisodeInput is the typed input for get_episode.
type GetEpisodeInput struct {
	ID string `json:"id" jsonschema:"id of the episode to read"`
}

// GetEpisodeOutput is the structured output for get_episode: the full episode
// record, with text returned at full length.
type GetEpisodeOutput struct {
	ID             string         `json:"id"`
	Source         string         `json:"source"`
	Role           string         `json:"role"`
	Text           string         `json:"text"`
	TS             string         `json:"ts"`
	ConversationID string         `json:"conversation_id"`
	Project        string         `json:"project"`
	Commits        []store.Commit `json:"commits"`
}

func notFound(format string, args ...any) error {
	return &ToolError{Code: "not_found", Message: fmt.Sprintf(format, args...)}
}

// HandleGetEpisode is the in-process entry point behind get_episode.
func (s *Server) HandleGetEpisode(ctx context.Context, in GetEpisodeInput) (GetEpisodeOutput, error) {
	out := GetEpisodeOutput{}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		if err := s.auditEpisodeRead(ctx, "", nil); err != nil {
			return GetEpisodeOutput{}, err
		}
		return out, invalidInput("id is required")
	}
	ep, err := s.store.GetEpisode(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			if aerr := s.auditEpisodeRead(ctx, id, nil); aerr != nil {
				return GetEpisodeOutput{}, aerr
			}
			return out, notFound("episode not found")
		}
		return GetEpisodeOutput{}, fmt.Errorf("get episode: %w", err)
	}
	if !s.granted()[ep.Scope] {
		if aerr := s.auditEpisodeDenied(ctx); aerr != nil {
			return GetEpisodeOutput{}, aerr
		}
		return out, scopeDenied(ep.Scope)
	}
	out = GetEpisodeOutput{
		ID:             ep.ID,
		Source:         ep.Source,
		Role:           ep.Role,
		Text:           ep.Text,
		TS:             ep.TS.UTC().Format(time.RFC3339),
		ConversationID: ep.ConversationID,
		Project:        ep.Project,
	}
	commits, err := s.store.CommitsForEpisode(ctx, ep.ID)
	if err != nil {
		return GetEpisodeOutput{}, fmt.Errorf("get episode commits: %w", err)
	}
	if commits == nil {
		commits = []store.Commit{}
	}
	out.Commits = commits
	if err := s.auditEpisodeRead(ctx, id, []string{ep.ID}); err != nil {
		return GetEpisodeOutput{}, err
	}
	return out, nil
}

func (s *Server) auditEpisodeRead(ctx context.Context, id string, resultIDs []string) error {
	if resultIDs == nil {
		resultIDs = []string{}
	}
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       "stdio",
		Action:      "read",
		ResultIDs:   resultIDs,
		ResultCount: len(resultIDs),
	}); err != nil {
		return fmt.Errorf("audit get_episode: %w", err)
	}
	return nil
}

func (s *Server) auditEpisodeDenied(ctx context.Context) error {
	if err := s.store.AppendAudit(ctx, store.AuditEntry{
		Actor:       "stdio",
		Action:      "read_denied",
		ResultIDs:   []string{},
		ResultCount: 0,
	}); err != nil {
		return fmt.Errorf("audit get_episode: %w", err)
	}
	return nil
}

func (s *Server) handleGetEpisode(ctx context.Context, _ *mcp.CallToolRequest, in GetEpisodeInput) (*mcp.CallToolResult, GetEpisodeOutput, error) {
	out, err := s.HandleGetEpisode(ctx, in)
	if err != nil {
		return toolErrorResult(err), GetEpisodeOutput{}, nil
	}
	return &mcp.CallToolResult{}, out, nil
}

package mcp

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func seedScopedEpisodes(t *testing.T, st *store.Store, ctx context.Context) (work, projects store.Episode) {
	t.Helper()
	var err error
	work, err = st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC),
		Scope: "work", Text: "shared keyword work episode",
	})
	if err != nil {
		t.Fatalf("add work episode: %v", err)
	}
	projects, err = st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Date(2026, 12, 15, 9, 1, 0, 0, time.UTC),
		Scope: "projects", Text: "shared keyword projects episode secret",
	})
	if err != nil {
		t.Fatalf("add projects episode: %v", err)
	}
	return work, projects
}

func TestGrantedScopesParsing(t *testing.T) {
	s := newTestServer(t)

	t.Setenv("SEPHIRA_SCOPES", "")
	g := s.granted()
	for _, sc := range []string{"identity", "work", "voice", "preferences", "projects", "propose"} {
		if !g[sc] {
			t.Fatalf("default grant missing %s: %v", sc, g)
		}
	}

	t.Setenv("SEPHIRA_SCOPES", "work,projects")
	g = s.granted()
	if !g["work"] || !g["projects"] || g["voice"] || g["identity"] || g["preferences"] || g["propose"] {
		t.Fatalf("comma grant = %v", g)
	}

	t.Setenv("SEPHIRA_SCOPES", "work projects propose")
	g = s.granted()
	if !g["work"] || !g["projects"] || !g["propose"] || g["voice"] {
		t.Fatalf("space grant = %v", g)
	}

	// Unknown names are not granted.
	t.Setenv("SEPHIRA_SCOPES", "bogus,work")
	g = s.granted()
	if !g["work"] || g["bogus"] || len(g) != 1 {
		t.Fatalf("unknown-name grant = %v", g)
	}
}

func TestSearchDeniesUngrantedAndUnknownScopes(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("SEPHIRA_SCOPES", "work")
	ctx := context.Background()
	work, _ := seedScopedEpisodes(t, testDB(t, s), ctx)

	_, err := s.HandleSearch(ctx, SearchInput{Query: "keyword", Scopes: []string{"projects"}})
	requireToolErrorCode(t, err, "scope_denied")

	_, err = s.HandleSearch(ctx, SearchInput{Query: "keyword", Scopes: []string{"bogus"}})
	requireToolErrorCode(t, err, "scope_denied")

	// A granted request succeeds and only returns the granted scope.
	out, err := s.HandleSearch(ctx, SearchInput{Query: "keyword", Scopes: []string{"work"}})
	if err != nil {
		t.Fatalf("granted search: %v", err)
	}
	if len(out.Matches) != 1 || out.Matches[0].EpisodeID != work.ID {
		t.Fatalf("granted matches = %+v, want only %s", out.Matches, work.ID)
	}
}

func TestSearchDefaultGrantAllowsAllScopes(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("SEPHIRA_SCOPES", "")
	ctx := context.Background()
	seedScopedEpisodes(t, testDB(t, s), ctx)

	out, err := s.HandleSearch(ctx, SearchInput{Query: "keyword"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(out.Matches) != 2 {
		t.Fatalf("default grant matches = %d, want 2", len(out.Matches))
	}
	rows, err := testDB(t, s).ListAudit(ctx, 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit rows = %+v, err=%v", rows, err)
	}
	if want := strings.Join(readScopes, " "); rows[0].Scope != want {
		t.Fatalf("audit scope = %q, want effective scopes %q", rows[0].Scope, want)
	}
}

func TestSearchHidesUngrantedEpisodes(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("SEPHIRA_SCOPES", "work")
	ctx := context.Background()
	seedScopedEpisodes(t, testDB(t, s), ctx)

	// Request with no scopes defaults to the granted read scopes.
	out, err := s.HandleSearch(ctx, SearchInput{Query: "keyword"})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(out.Matches) != 1 || strings.Contains(out.Matches[0].Text, "projects") {
		t.Fatalf("ungranted episode leaked: %+v", out.Matches)
	}

	// The hybrid leg is filtered too.
	s.embedder = fakeEmbedder{model: "m", vec: []float32{1, 0}}
	eps, _, err := testDB(t, s).Search(ctx, "keyword", 10, time.Time{}, time.Time{}, nil)
	if err != nil {
		t.Fatalf("unscoped search: %v", err)
	}
	ids := []string{}
	vecs := [][]float32{}
	for _, h := range eps {
		ids = append(ids, h.EpisodeID)
		vecs = append(vecs, []float32{1, 0})
	}
	if err := testDB(t, s).PutEmbeddings(ctx, "m", ids, vecs); err != nil {
		t.Fatalf("put embeddings: %v", err)
	}
	out, err = s.HandleSearch(ctx, SearchInput{Query: "unrelated"})
	if err != nil {
		t.Fatalf("hybrid search: %v", err)
	}
	if out.Retrieval != "hybrid" || len(out.Matches) != 1 {
		t.Fatalf("hybrid output = %+v, want exactly the work episode", out)
	}
	rows, err := testDB(t, s).ListAudit(ctx, 0)
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	if rows[0].Scope != "work" {
		t.Fatalf("audit scope = %q, want work", rows[0].Scope)
	}
}

func TestSearchAuditCarriesEffectiveScopes(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	t.Setenv("SEPHIRA_SCOPES", "work, projects")

	if _, err := s.HandleSearch(ctx, SearchInput{Query: "anything"}); err != nil {
		t.Fatalf("search: %v", err)
	}
	if _, err := s.HandleSearch(ctx, SearchInput{Query: "anything", Scopes: []string{"projects"}}); err != nil {
		t.Fatalf("scoped search: %v", err)
	}
	rows, err := testDB(t, s).ListAudit(ctx, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("audit rows = %+v, err=%v", rows, err)
	}
	// Newest first: explicit request keeps requested order; default is the
	// granted read scopes in canonical order.
	if rows[0].Scope != "projects" {
		t.Fatalf("explicit audit scope = %q, want projects", rows[0].Scope)
	}
	if rows[1].Scope != "work projects" {
		t.Fatalf("default audit scope = %q, want work projects", rows[1].Scope)
	}
}

func TestGetEpisodeScopeDenied(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("SEPHIRA_SCOPES", "work")
	ctx := context.Background()
	work, projects := seedScopedEpisodes(t, testDB(t, s), ctx)

	out, err := s.HandleGetEpisode(ctx, GetEpisodeInput{ID: projects.ID})
	requireToolErrorCode(t, err, "scope_denied")
	if out.Text != "" {
		t.Fatalf("denied episode leaked text: %q", out.Text)
	}
	// The denied read is still audited with no result ids.
	rows, err := testDB(t, s).ListAudit(ctx, 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("audit rows = %+v, err=%v", rows, err)
	}
	if rows[0].Action != "read_denied" || len(rows[0].ResultIDs) != 0 {
		t.Fatalf("denied read audit = %+v", rows[0])
	}

	out, err = s.HandleGetEpisode(ctx, GetEpisodeInput{ID: work.ID})
	if err != nil {
		t.Fatalf("granted get_episode: %v", err)
	}
	if out.ID != work.ID || out.Text != work.Text {
		t.Fatalf("granted output = %+v", out)
	}
}

func TestGetContextScopeDenied(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("SEPHIRA_SCOPES", "work")
	ctx := context.Background()

	_, err := s.HandleGetContext(ctx, GetContextInput{Scope: "projects"})
	requireToolErrorCode(t, err, "scope_denied")

	if _, err := s.HandleGetContext(ctx, GetContextInput{Scope: "work"}); err != nil {
		t.Fatalf("granted get_context: %v", err)
	}
}

func TestRememberRequiresPropose(t *testing.T) {
	s := newTestServer(t)
	ctx := context.Background()
	ep, err := testDB(t, s).AddEpisode(ctx, store.Episode{Source: "test", Role: "user", Text: "source episode"})
	if err != nil {
		t.Fatalf("add episode: %v", err)
	}
	in := RememberInput{Claim: "Prefers Go for backend services.", Scope: "work", SourceEpisodeID: ep.ID}

	t.Setenv("SEPHIRA_SCOPES", "work")
	_, err = s.HandleRemember(ctx, in)
	requireToolErrorCode(t, err, "scope_denied")
	props, err := testDB(t, s).ListProposals(ctx, "")
	if err != nil || len(props) != 0 {
		t.Fatalf("denied remember created proposals: %+v err=%v", props, err)
	}

	t.Setenv("SEPHIRA_SCOPES", "work,propose")
	out, err := s.HandleRemember(ctx, in)
	if err != nil {
		t.Fatalf("granted remember: %v", err)
	}
	if !strings.HasPrefix(out.ProposalID, "p_") {
		t.Fatalf("proposal id = %q", out.ProposalID)
	}
}

func TestSearchWithNoReadScopesReturnsNothing(t *testing.T) {
	s := newTestServer(t)
	t.Setenv("SEPHIRA_SCOPES", "propose")
	ctx := context.Background()
	seedScopedEpisodes(t, testDB(t, s), ctx)

	out, err := s.HandleSearch(ctx, SearchInput{Query: "keyword"})
	if err != nil {
		t.Fatalf("search with no read scopes: %v", err)
	}
	if len(out.Matches) != 0 {
		t.Fatalf("matches leaked with no read grant: %+v", out.Matches)
	}
}

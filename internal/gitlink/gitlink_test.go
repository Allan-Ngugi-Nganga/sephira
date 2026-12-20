package gitlink

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

func git(t *testing.T, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func commitAt(t *testing.T, dir string, ts time.Time, msg string) string {
	t.Helper()
	date := ts.UTC().Format(time.RFC3339)
	env := []string{"GIT_AUTHOR_DATE=" + date, "GIT_COMMITTER_DATE=" + date}
	git(t, dir, env, "-c", "user.name=Test", "-c", "user.email=test@example.com",
		"commit", "--allow-empty", "-m", msg)
	return git(t, dir, nil, "rev-parse", "HEAD")
}

func TestRunLinksCommitsInWindowAndIsIdempotent(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "gitlink.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	repo := t.TempDir()
	git(t, repo, nil, "init", "-q")
	h1 := commitAt(t, repo, time.Date(2026, 12, 15, 9, 12, 0, 0, time.UTC), "add first feature")
	commitAt(t, repo, time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC), "add second feature")

	inWindow, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC),
		Text: "in window", Project: repo,
	})
	if err != nil {
		t.Fatalf("add in-window episode: %v", err)
	}
	before, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Date(2026, 12, 15, 7, 0, 0, 0, time.UTC),
		Text: "far before", Project: repo,
	})
	if err != nil {
		t.Fatalf("add before episode: %v", err)
	}
	after, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Date(2026, 12, 15, 9, 50, 0, 0, time.UTC),
		Text: "far after", Project: repo,
	})
	if err != nil {
		t.Fatalf("add after episode: %v", err)
	}

	// A project that exists but is not a git repo must be skipped silently.
	nonRepo := t.TempDir()
	if _, err := st.AddEpisode(ctx, store.Episode{
		Source: "test", Role: "user", TS: time.Date(2026, 12, 15, 9, 12, 40, 0, time.UTC),
		Text: "not a repo", Project: nonRepo,
	}); err != nil {
		t.Fatalf("add non-repo episode: %v", err)
	}

	linked, episodes, err := Run(ctx, st, time.Time{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if linked != 1 || episodes != 1 {
		t.Fatalf("first run linked=%d episodes=%d, want 1/1", linked, episodes)
	}

	got, err := st.CommitsForEpisode(ctx, inWindow.ID)
	if err != nil {
		t.Fatalf("commits for in-window episode: %v", err)
	}
	if len(got) != 1 || got[0].Hash != h1 || got[0].Subject != "add first feature" ||
		got[0].Repo == "" || got[0].TS != "2026-12-15T09:12:00Z" {
		t.Fatalf("unexpected linked commits: %+v", got)
	}
	for _, ep := range []store.Episode{before, after} {
		got, err := st.CommitsForEpisode(ctx, ep.ID)
		if err != nil {
			t.Fatalf("commits for %s: %v", ep.Text, err)
		}
		if got == nil || len(got) != 0 {
			t.Fatalf("%s episode commits = %#v, want empty non-nil", ep.Text, got)
		}
	}

	linked, episodes, err = Run(ctx, st, time.Time{})
	if err != nil {
		t.Fatalf("second run: %v", err)
	}
	if linked != 0 || episodes != 0 {
		t.Fatalf("second run linked=%d episodes=%d, want 0/0", linked, episodes)
	}
}

func TestRunNoProjects(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "empty.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	linked, episodes, err := Run(ctx, st, time.Time{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if linked != 0 || episodes != 0 {
		t.Fatalf("linked=%d episodes=%d, want 0/0", linked, episodes)
	}
}

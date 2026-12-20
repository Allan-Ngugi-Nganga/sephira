// Package gitlink links episodes to the git commits produced during them.
package gitlink

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/Allan-Ngugi-Nganga/sephira/internal/store"
)

const (
	windowBefore = 2 * time.Minute
	windowAfter  = 20 * time.Minute
)

type parsedCommit struct {
	hash    string
	subject string
	ts      time.Time
}

// Run links commits in each episode project to the episodes whose time window
// [ts-2m, ts+20m] contains the commit's committer time. Projects that are not
// directories or not git repositories are skipped. It returns the number of
// new links created and the number of episodes that gained at least one.
func Run(ctx context.Context, st *store.Store, since time.Time) (int, int, error) {
	projects, err := st.ListProjects(ctx, since)
	if err != nil {
		return 0, 0, fmt.Errorf("list projects: %w", err)
	}
	linked, episodesLinked := 0, 0
	repos := map[string]string{}
	for _, project := range projects {
		info, err := os.Stat(project)
		if err != nil || !info.IsDir() {
			continue
		}
		repo, cached := repos[project]
		if !cached {
			repo = gitTopLevel(ctx, project)
			repos[project] = repo
		}
		if repo == "" {
			continue
		}
		eps, err := st.EpisodesByProject(ctx, project, since)
		if err != nil {
			return linked, episodesLinked, fmt.Errorf("episodes for %s: %w", project, err)
		}
		if len(eps) == 0 {
			continue
		}
		earliest := eps[0].TS
		for _, ep := range eps {
			if ep.TS.Before(earliest) {
				earliest = ep.TS
			}
		}
		commits, err := gitCommits(ctx, repo, earliest.Add(-windowBefore))
		if err != nil {
			continue
		}
		for _, ep := range eps {
			existing, err := st.CommitsForEpisode(ctx, ep.ID)
			if err != nil {
				return linked, episodesLinked, fmt.Errorf("commits for episode: %w", err)
			}
			seen := make(map[string]bool, len(existing))
			for _, c := range existing {
				seen[c.Hash+"\x00"+c.Repo] = true
			}
			start := ep.TS.Add(-windowBefore)
			end := ep.TS.Add(windowAfter)
			gotNew := false
			for _, c := range commits {
				if c.ts.Before(start) || c.ts.After(end) {
					continue
				}
				key := c.hash + "\x00" + repo
				if seen[key] {
					continue
				}
				if err := st.LinkCommit(ctx, ep.ID, store.Commit{
					Hash:    c.hash,
					Repo:    repo,
					TS:      c.ts.UTC().Format(time.RFC3339),
					Subject: c.subject,
				}); err != nil {
					return linked, episodesLinked, fmt.Errorf("link commit: %w", err)
				}
				seen[key] = true
				linked++
				gotNew = true
			}
			if gotNew {
				episodesLinked++
			}
		}
	}
	return linked, episodesLinked, nil
}

func gitTopLevel(ctx context.Context, dir string) string {
	out, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitCommits(ctx context.Context, repo string, since time.Time) ([]parsedCommit, error) {
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "log",
		"--since="+since.UTC().Format(time.RFC3339),
		"--format=%H%x1f%cI%x1f%s").Output()
	if err != nil {
		return nil, err
	}
	var commits []parsedCommit
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\x1f", 3)
		if len(parts) != 3 {
			continue
		}
		ts, err := time.Parse(time.RFC3339, parts[1])
		if err != nil {
			continue
		}
		commits = append(commits, parsedCommit{
			hash:    parts[0],
			subject: parts[2],
			ts:      ts.UTC(),
		})
	}
	return commits, nil
}

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// repoTracking holds in-memory ahead/behind commit counts for a repository's
// active worktree. It is never persisted to state.yaml.
type repoTracking struct {
	Ahead  int
	Behind int
}

const (
	trackingWorkers = 5
	trackingTimeout = 5 * time.Second
)

type trackingTarget struct {
	repoPath     string
	worktreePath string
}

// cleanGitEnv returns gitEnv() with non-interactive, lock-free flags for
// background status reads.
func cleanGitEnv() []string {
	return append(gitEnv(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
}

// readRepoTracking queries ahead/behind counts for a worktree using a single
// fast porcelain-v2 status command, falling back to rev-list when the checked
// out branch has no upstream configured (matching gitview.Git.Tracking).
func readRepoTracking(ctx context.Context, path string) (repoTracking, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, trackingTimeout)
	defer cancel()
	env := cleanGitEnv()
	cmd := exec.CommandContext(cmdCtx, "git", "-C", path, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=no")
	cmd.Env = env
	hideConsole(cmd)
	out, err := cmd.Output()
	if cmdCtx.Err() != nil {
		return repoTracking{}, cmdCtx.Err()
	}
	if err != nil {
		return repoTracking{}, err
	}
	tracking, detached, unborn, _, hasAB := parseStatusBranch(string(out))
	if hasAB || detached || unborn {
		return tracking, nil
	}
	revCtx, revCancel := context.WithTimeout(ctx, trackingTimeout)
	defer revCancel()
	rev := exec.CommandContext(revCtx, "git", "-C", path, "rev-list", "--count", "HEAD", "--not", "--remotes")
	rev.Env = env
	hideConsole(rev)
	revOut, err := rev.Output()
	if revCtx.Err() != nil {
		return repoTracking{}, revCtx.Err()
	}
	if err != nil {
		return repoTracking{}, err
	}
	ahead, _ := strconv.Atoi(strings.TrimSpace(string(revOut)))
	return repoTracking{Ahead: ahead}, nil
}

// parseStatusBranch extracts branch tracking metadata from
// `git status --porcelain=v2 --branch -z`.
func parseStatusBranch(output string) (tracking repoTracking, detached, unborn, hasUpstream, hasAB bool) {
	for _, entry := range strings.Split(output, "\x00") {
		if !strings.HasPrefix(entry, "# ") {
			if entry == "" {
				continue
			}
			break
		}
		line := strings.TrimPrefix(entry, "# ")
		switch {
		case strings.HasPrefix(line, "branch.oid "):
			if strings.TrimPrefix(line, "branch.oid ") == "(initial)" {
				unborn = true
			}
		case strings.HasPrefix(line, "branch.head "):
			if strings.TrimPrefix(line, "branch.head ") == "(detached)" {
				detached = true
			}
		case strings.HasPrefix(line, "branch.upstream "):
			hasUpstream = true
		case strings.HasPrefix(line, "branch.ab "):
			fields := strings.Fields(strings.TrimPrefix(line, "branch.ab "))
			if len(fields) == 2 {
				ahead, errA := strconv.Atoi(strings.TrimPrefix(fields[0], "+"))
				behind, errB := strconv.Atoi(strings.TrimPrefix(fields[1], "-"))
				if errA == nil && errB == nil {
					tracking = repoTracking{Ahead: ahead, Behind: behind}
					hasAB = true
				}
			}
		}
	}
	return tracking, detached, unborn, hasUpstream, hasAB
}

// readRepoTrackingWithFallback queries the preferred worktree path if present
// on disk, falling back to the repository root path otherwise.
func readRepoTrackingWithFallback(ctx context.Context, target trackingTarget) (repoTracking, error) {
	queryPath := target.repoPath
	if target.worktreePath != "" && target.worktreePath != target.repoPath {
		if info, err := os.Stat(target.worktreePath); err == nil && info.IsDir() {
			queryPath = target.worktreePath
		}
	}
	return readRepoTracking(ctx, queryPath)
}

// cancelTracking stops any in-flight sidebar tracking queries.
func (s *settings) cancelTracking() {
	s.trackingVersion++
	if s.trackingCancel != nil {
		s.trackingCancel()
		s.trackingCancel = nil
	}
	s.trackingActive = 0
}

// trackingContext returns a shared cancellable context for the current
// tracking generation so cancelTracking cancels both full sweeps and
// single-repo refreshes.
func (s *settings) trackingContext() context.Context {
	if s.trackingCancel == nil {
		ctx, cancel := context.WithCancel(context.Background())
		s.trackingCancel = cancel
		return ctx
	}
	// Derive from a fresh cancellable context chained to a new cancel func.
	prevCancel := s.trackingCancel
	ctx, cancel := context.WithCancel(context.Background())
	s.trackingCancel = func() {
		prevCancel()
		cancel()
	}
	return ctx
}

// visibleTrackingTargets lists every visible non-removed, non-bare, non-missing
// repository along with its active worktree path.
func (s *settings) visibleTrackingTargets() []trackingTarget {
	var targets []trackingTarget
	s.walkAllProjects(func(node *projectNode) {
		if !node.Repository || node.Removed || node.Bare || node.Missing {
			return
		}
		targets = append(targets, trackingTarget{
			repoPath:     node.Path,
			worktreePath: s.state.SelectedWorktrees[node.Path],
		})
	})
	return targets
}

// refreshProjectTracking computes ahead/behind counts for all visible
// repositories using a bounded worker pool off the engine goroutine.
func (s *settings) refreshProjectTracking() {
	s.cancelTracking()
	targets := s.visibleTrackingTargets()
	if len(targets) == 0 {
		s.invalidateTracking()
		return
	}
	version := s.trackingVersion
	ctx := s.trackingContext()
	s.trackingActive++
	s.invalidateTracking()
	post := s.poster()

	go func() {
		jobs := make(chan trackingTarget, len(targets))
		for _, target := range targets {
			jobs <- target
		}
		close(jobs)

		workers := min(trackingWorkers, len(targets))
		var wg sync.WaitGroup
		wg.Add(workers)
		for range workers {
			go func() {
				defer wg.Done()
				for target := range jobs {
					if ctx.Err() != nil {
						return
					}
					counts, err := readRepoTrackingWithFallback(ctx, target)
					if ctx.Err() != nil {
						return
					}
					repoPath := target.repoPath
					post(func() {
						if s.trackingVersion != version {
							return
						}
						if s.projectTracking == nil {
							s.projectTracking = make(map[string]repoTracking)
						}
						if err != nil {
							delete(s.projectTracking, repoPath)
						} else {
							s.projectTracking[repoPath] = counts
						}
						s.invalidateTracking()
					})
				}
			}()
		}
		wg.Wait()
		post(func() {
			if s.trackingVersion != version {
				return
			}
			if s.trackingActive > 0 {
				s.trackingActive--
			}
			s.invalidateTracking()
		})
	}()
}

// refreshSingleProjectTracking refreshes ahead/behind counts for one
// repository without restarting a full sidebar sweep.
func (s *settings) refreshSingleProjectTracking(repoPath string) {
	if repoPath == "" {
		return
	}
	node := s.findAnyProject(repoPath)
	if node == nil || !node.Repository || node.Removed || node.Bare || node.Missing {
		return
	}
	version := s.trackingVersion
	ctx := s.trackingContext()
	s.trackingActive++
	target := trackingTarget{
		repoPath:     node.Path,
		worktreePath: s.state.SelectedWorktrees[node.Path],
	}
	post := s.poster()
	go func() {
		counts, err := readRepoTrackingWithFallback(ctx, target)
		canceled := ctx.Err() != nil
		post(func() {
			if s.trackingVersion != version {
				return
			}
			if s.trackingActive > 0 {
				s.trackingActive--
			}
			if canceled {
				return
			}
			if s.projectTracking == nil {
				s.projectTracking = make(map[string]repoTracking)
			}
			if err != nil {
				delete(s.projectTracking, repoPath)
			} else {
				s.projectTracking[repoPath] = counts
			}
			s.invalidateTracking()
		})
	}()
}

// refreshSidebar manually refreshes the sidebar's projects, tracking counts,
// and active Git view.
func (s *settings) refreshSidebar() {
	if s.values.ProjectParentDir != "" {
		s.scanProjects()
	} else {
		s.refreshProjectTracking()
	}
	if s.repo.view != nil && s.repo.view.Path() != "" {
		s.repo.view.Reload()
	}
}

// trackingBadge renders compact trailing ↑N / ↓M counts for a repository row
// using a granular reactive binding so count updates never rebuild the sidebar.
func (s *settings) trackingBadge(cx *core.Scope, path string) core.Node {
	colors := ui.ColorsOf(cx)
	counts := core.NewMemo(cx, func() repoTracking {
		s.trackTracking()
		return s.projectTracking[path]
	})
	return core.Dynamic(func(cx *core.Scope) core.Node {
		t := counts.Get()
		if t.Ahead <= 0 && t.Behind <= 0 {
			return nil
		}
		var parts []core.Node
		if t.Ahead > 0 {
			lbl := ui.Text(fmt.Sprintf("↑%d", t.Ahead), 11, ui.Medium, colors.Muted)
			lbl.MaxLines, lbl.Style.FlexShrink = 1, core.NoShrink
			parts = append(parts, lbl)
		}
		if t.Behind > 0 {
			lbl := ui.Text(fmt.Sprintf("↓%d", t.Behind), 11, ui.Medium, colors.Muted)
			lbl.MaxLines, lbl.Style.FlexShrink = 1, core.NoShrink
			parts = append(parts, lbl)
		}
		return core.View{
			TestID:   "tracking:" + path,
			Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 4, FlexShrink: core.NoShrink},
			Children: parts,
		}
	})
}

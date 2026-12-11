package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/oneo-me/onegit/apps/onegit/internal/hosting"
)

// repoTracking holds in-memory ahead/behind commit counts and cached hosting
// metadata for a repository's active worktree. It is never persisted to
// state.yaml.
type repoTracking struct {
	Ahead           int
	Behind          int
	HostingProvider string
	HostingURL      string
}

const (
	trackingWorkers = 5
	trackingTimeout = 5 * time.Second
	fetchTimeout    = 60 * time.Second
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
	upstream := parseStatusUpstream(string(out))
	if !hasAB && !detached && !unborn {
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
		tracking = repoTracking{Ahead: ahead}
	}
	tracking.HostingProvider, tracking.HostingURL = readRepoHosting(ctx, path, upstream, env)
	return tracking, nil
}

// parseStatusUpstream extracts the `# branch.upstream` value from
// `git status --porcelain=v2 --branch -z`.
func parseStatusUpstream(output string) string {
	for _, entry := range strings.Split(output, "\x00") {
		if !strings.HasPrefix(entry, "# ") {
			if entry == "" {
				continue
			}
			break
		}
		if rest, ok := strings.CutPrefix(entry, "# branch.upstream "); ok {
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// readRepoHosting resolves the repository's primary hosted web page from its
// configured Git remotes off the engine. Missing remotes simply return empty
// strings without failing tracking.
func readRepoHosting(ctx context.Context, path, upstream string, env []string) (provider, webURL string) {
	cfgCtx, cancel := context.WithTimeout(ctx, trackingTimeout)
	defer cancel()
	cmd := exec.CommandContext(cfgCtx, "git", "-C", path, "config", "--get-regexp", `^remote\..*\.url$`)
	cmd.Env = env
	hideConsole(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", ""
	}
	remotes := parseRemoteURLConfig(string(out))
	return pickHostingRemote(remotes, upstream)
}

func parseRemoteURLConfig(output string) map[string]string {
	remotes := map[string]string{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		key, rawURL, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		if !strings.HasPrefix(key, "remote.") || !strings.HasSuffix(key, ".url") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(key, "remote."), ".url")
		rawURL = strings.TrimSpace(rawURL)
		if name != "" && rawURL != "" {
			if _, exists := remotes[name]; !exists {
				remotes[name] = rawURL
			}
		}
	}
	return remotes
}

func pickHostingRemote(remotes map[string]string, upstream string) (provider, webURL string) {
	if len(remotes) == 0 {
		return "", ""
	}
	parse := func(raw string) (string, string, bool) {
		ref, ok := hosting.ParseRemoteURL(raw)
		if !ok || !ref.Provider.Valid() || ref.HomeURL() == "" {
			return "", "", false
		}
		return ref.Provider.DisplayName(), ref.HomeURL(), true
	}
	// 1. Tracked upstream remote (longest remote name prefix match).
	if upstream != "" {
		best := ""
		for name := range remotes {
			if strings.HasPrefix(upstream, name+"/") && len(name) > len(best) {
				best = name
			}
		}
		if best != "" {
			if p, u, ok := parse(remotes[best]); ok {
				return p, u
			}
		}
	}
	// 2. origin remote.
	if raw, ok := remotes["origin"]; ok {
		if p, u, ok := parse(raw); ok {
			return p, u
		}
	}
	// 3. Only remote, or first recognized hosted remote in deterministic order.
	names := make([]string, 0, len(remotes))
	for name := range remotes {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if p, u, ok := parse(remotes[name]); ok {
			return p, u
		}
	}
	return "", ""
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

// resolveWorktreePath returns worktreePath if it exists as a directory on
// disk, falling back to repoPath otherwise.
func resolveWorktreePath(repoPath, worktreePath string) string {
	if worktreePath != "" && worktreePath != repoPath {
		if info, err := os.Stat(worktreePath); err == nil && info.IsDir() {
			return worktreePath
		}
	}
	return repoPath
}

// readRepoTrackingWithFallback queries the preferred worktree path if present
// on disk, falling back to the repository root path otherwise.
func readRepoTrackingWithFallback(ctx context.Context, target trackingTarget) (repoTracking, error) {
	return readRepoTracking(ctx, resolveWorktreePath(target.repoPath, target.worktreePath))
}

// cancelFetches stops any in-flight sidebar fetch operations.
func (s *settings) cancelFetches() {
	s.fetchVersion++
	if s.fetchCancel != nil {
		s.fetchCancel()
		s.fetchCancel = nil
	}
	s.fetchRootCtx = nil
	s.fetchActive = 0
}

// fetchContext returns the shared cancellable context for the current fetch
// generation so repeated sidebar fetches never chain cancel closures.
func (s *settings) fetchContext() context.Context {
	if s.fetchRootCtx == nil {
		s.fetchRootCtx, s.fetchCancel = context.WithCancel(context.Background())
	}
	return s.fetchRootCtx
}

// fetchRepo runs `git -C <path> fetch --all --prune` with a clean non-interactive
// Git environment.
func fetchRepo(ctx context.Context, path string) error {
	cmdCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, "git", "-C", path, "fetch", "--all", "--prune")
	cmd.Env = append(gitEnv(), "GIT_TERMINAL_PROMPT=0")
	hideConsole(cmd)
	out, err := cmd.CombinedOutput()
	if cmdCtx.Err() != nil {
		return cmdCtx.Err()
	}
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}

// fetchProject fetches all remotes for a single sidebar repository off the
// engine, shows an error toast on failure, and refreshes its tracking counts.
func (s *settings) fetchProject(node *projectNode) {
	if node == nil || !node.Repository || node.Missing {
		return
	}
	repoPath := node.Path
	target := trackingTarget{
		repoPath:     repoPath,
		worktreePath: s.state.SelectedWorktrees[repoPath],
	}
	version := s.fetchVersion
	ctx := s.fetchContext()
	s.fetchActive++
	post := s.poster()
	go func() {
		err := fetchRepo(ctx, resolveWorktreePath(target.repoPath, target.worktreePath))
		canceled := ctx.Err() != nil
		post(func() {
			if s.fetchVersion != version {
				return
			}
			if s.fetchActive > 0 {
				s.fetchActive--
			}
			if canceled {
				return
			}
			if err != nil {
				s.showToast(ui.ToastContent{
					ID:          "fetch-project:" + repoPath,
					Type:        ui.ToastError,
					Title:       fmt.Sprintf(s.text("抓取 %s 失败"), projectName(repoPath)),
					Description: err.Error(),
				})
				return
			}
			s.refreshSingleProjectTracking(repoPath)
			if s.selectedProject != nil && s.selectedProject.Path == repoPath && s.repo.view != nil && s.repo.view.Path() != "" {
				s.repo.view.Reload()
			}
		})
	}()
}

// fetchGroup fetches all non-missing repositories in a sidebar group using a
// bounded worker pool off the engine, refreshing each repository's tracking
// counts as it completes.
func (s *settings) fetchGroup(groupID string) {
	repos := s.groupFetchableProjects(groupID)
	if len(repos) == 0 {
		return
	}
	targets := make([]trackingTarget, len(repos))
	for i, node := range repos {
		targets[i] = trackingTarget{
			repoPath:     node.Path,
			worktreePath: s.state.SelectedWorktrees[node.Path],
		}
	}
	version := s.fetchVersion
	ctx := s.fetchContext()
	s.fetchActive++
	post := s.poster()
	go func() {
		jobs := make(chan trackingTarget, len(targets))
		for _, target := range targets {
			jobs <- target
		}
		close(jobs)

		var mu sync.Mutex
		var failedNames []string
		var firstErr error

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
					err := fetchRepo(ctx, resolveWorktreePath(target.repoPath, target.worktreePath))
					if ctx.Err() != nil {
						return
					}
					if err != nil {
						mu.Lock()
						failedNames = append(failedNames, projectName(target.repoPath))
						if firstErr == nil {
							firstErr = err
						}
						mu.Unlock()
						continue
					}
					repoPath := target.repoPath
					post(func() {
						if s.fetchVersion != version {
							return
						}
						s.refreshSingleProjectTracking(repoPath)
						if s.selectedProject != nil && s.selectedProject.Path == repoPath && s.repo.view != nil && s.repo.view.Path() != "" {
							s.repo.view.Reload()
						}
					})
				}
			}()
		}
		wg.Wait()
		canceled := ctx.Err() != nil
		post(func() {
			if s.fetchVersion != version {
				return
			}
			if s.fetchActive > 0 {
				s.fetchActive--
			}
			if canceled || len(failedNames) == 0 {
				return
			}
			sort.Strings(failedNames)
			desc := strings.Join(failedNames, ", ")
			if firstErr != nil {
				desc += ": " + firstErr.Error()
			}
			s.showToast(ui.ToastContent{
				ID:          "fetch-group:" + groupID,
				Type:        ui.ToastError,
				Title:       s.text("抓取分组失败"),
				Description: desc,
			})
		})
	}()
}

// cancelTracking stops any in-flight sidebar tracking queries.
func (s *settings) cancelTracking() {
	s.trackingVersion++
	if s.trackingCancel != nil {
		s.trackingCancel()
		s.trackingCancel = nil
	}
	s.trackingRootCtx = nil
	s.trackingActive = 0
}

// trackingContext returns a shared cancellable context for the current
// tracking generation so cancelTracking cancels both full sweeps and
// single-repo refreshes without chaining cancel closures.
func (s *settings) trackingContext() context.Context {
	if s.trackingRootCtx == nil {
		s.trackingRootCtx, s.trackingCancel = context.WithCancel(context.Background())
	}
	return s.trackingRootCtx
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

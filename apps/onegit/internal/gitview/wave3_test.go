package gitview

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/oneo-me/onegit/apps/onegit/internal/gitlfs"
	"github.com/oneo-me/onegit/apps/onegit/internal/hosting"
)

func TestGitFlowInitStartAndFinish(t *testing.T) {
	repo := testRepo(t)
	var saved State
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		OnState:  func(s State) { saved = s },
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded }
	wait(func() bool { return ready() && v.tracking.Branch == "main" })

	// Initialize Git Flow via Repository Tools menu.
	app.Press("id:toolbar-tools")
	app.ChoosePopup("Initialize Git Flow…")
	app.WaitFor("id:gitflow-init-dialog", time.Second)
	wait(func() bool { return v.gitFlowInit.open && !v.gitFlowInit.loading })
	app.Press("id:gitflow-init-dialog >> id:confirm")
	wait(func() bool { return !v.gitFlowInit.open && ready() && v.repo.gitFlowInit })
	if !hasRef(v.repo.refTrees.branches, "develop") {
		t.Fatal("expected develop branch after Git Flow init")
	}

	// Start feature "login" via Repository Tools menu.
	app.Press("id:toolbar-tools")
	app.ChoosePopup("Git Flow…")
	app.WaitFor("id:gitflow-dialog", time.Second)
	app.Type("id:gitflow-name", "login")
	app.Press("id:gitflow-dialog >> id:confirm")
	wait(func() bool { return !v.gitFlow.open && ready() && v.tracking.Branch == "feature/login" })

	// Commit on feature/login, then finish it with DeleteBranch enabled.
	os.WriteFile(filepath.Join(repo, "login.txt"), []byte("ok\n"), 0o644)
	git(t, repo, "add", "login.txt")
	git(t, repo, "commit", "-q", "-m", "add login")
	v.Reload()
	wait(ready)

	app.Press("id:toolbar-tools")
	app.ChoosePopup("Git Flow…")
	app.WaitFor("id:gitflow-dialog", time.Second)
	if v.gitFlow.action != gfFinishFeature || v.gitFlow.name != "login" {
		t.Fatalf("expected auto Finish Feature 'login', got action=%v name=%q", v.gitFlow.action, v.gitFlow.name)
	}
	app.Press("text:Delete branch after finish")
	app.Press("id:gitflow-dialog >> id:confirm")
	wait(func() bool { return !v.gitFlow.open && ready() && v.tracking.Branch == "develop" })
	if hasRef(v.repo.refTrees.branches, "feature/login") {
		t.Fatal("feature/login should be deleted after finish")
	}
	if !saved.GitFlow.DeleteBranch {
		t.Fatal("expected State.GitFlow.DeleteBranch persisted")
	}
}

func TestGitLFSDialogAndFileLockMenus(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, ".gitattributes"), []byte("*.bin filter=lfs diff=lfs merge=lfs -text\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "asset.bin"), []byte("binary-data\n"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "add lfs config")
	os.WriteFile(filepath.Join(repo, "asset.bin"), []byte("binary-data-2\n"), 0o644)

	var mu sync.Mutex
	var calls []string
	patterns := []string{"*.bin"}
	locksJSON := `[{"id":"1","path":"asset.bin","owner":{"name":"Alice"}}]`
	runner := gitlfs.RunnerFunc(func(_ context.Context, _ string, args ...string) ([]byte, []byte, error) {
		mu.Lock()
		defer mu.Unlock()
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		switch {
		case len(args) >= 2 && args[1] == "version":
			return []byte("git-lfs/3.5.1 (GitHub; windows amd64)\n"), nil, nil
		case len(args) == 2 && args[1] == "track":
			var b strings.Builder
			b.WriteString("Listing tracked patterns\n")
			for _, p := range patterns {
				b.WriteString("    " + p + " (.gitattributes)\n")
			}
			return []byte(b.String()), nil, nil
		case len(args) >= 4 && args[1] == "track":
			patterns = append(patterns, args[3])
			return nil, nil, nil
		case len(args) >= 4 && args[1] == "untrack":
			patterns = slices.DeleteFunc(patterns, func(s string) bool { return s == args[3] })
			return nil, nil, nil
		case len(args) >= 2 && args[1] == "ls-files":
			return []byte("0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef * asset.bin (1.5 KB)\n"), nil, nil
		case len(args) >= 2 && args[1] == "locks":
			return []byte(locksJSON), nil, nil
		case len(args) >= 2 && (args[1] == "lock" || args[1] == "unlock" || args[1] == "pull" || args[1] == "fetch" || args[1] == "prune"):
			if args[1] == "unlock" {
				locksJSON = `[]`
			}
			return nil, nil, nil
		}
		return nil, nil, nil
	})

	v, app, wait := startView(t, Options{
		Language:  "en",
		Git:       Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		LFSRunner: runner,
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded && v.current.loaded }
	wait(func() bool { return ready() && v.repo.usesLFS })

	// Refs pane displays Git LFS item; clicking opens lfs-dialog.
	app.WaitFor("id:ref-git-lfs", time.Second)
	app.Press("id:ref-git-lfs")
	app.WaitFor("id:lfs-dialog", time.Second)
	wait(func() bool { return v.lfs.open && !v.lfs.loading && len(v.lfs.patterns) == 1 })

	// Track a new pattern "*.psd".
	app.Type("id:lfs-pattern-input", "*.psd")
	app.Press("id:lfs-track-btn")
	wait(func() bool { return ready() && !v.lfs.loading && slices.Contains(v.lfs.patterns, "*.psd") })

	// Switch to Files tab and click Pull.
	v.lfs.tab = lfsTabFiles
	v.invalidate()
	app.WaitFor("id:lfs-pull", time.Second)
	app.Press("id:lfs-pull")
	wait(func() bool { return ready() && !v.lfs.loading })

	// Switch to Locks tab and click Unlock on lock 0.
	v.lfs.tab = lfsTabLocks
	v.invalidate()
	app.WaitFor("id:lfs-unlock-0", time.Second)
	app.Press("id:lfs-unlock-0")
	wait(func() bool { return ready() && !v.lfs.loading && len(v.lfs.locks) == 0 })
	app.Press("id:lfs-dialog >> id:close")

	// Changes file menu offers LFS: Lock File and LFS: Unlock File.
	app.RightClick(fileRow(AreaUnstaged, "asset.bin"))
	app.ChoosePopup("LFS: Lock File")
	wait(ready)

	mu.Lock()
	defer mu.Unlock()
	if !slices.ContainsFunc(calls, func(s string) bool { return strings.Contains(s, "lfs lock -- asset.bin") }) {
		t.Fatalf("expected lfs lock call, got %v", calls)
	}
	if !slices.ContainsFunc(calls, func(s string) bool { return strings.Contains(s, "lfs pull") }) {
		t.Fatalf("expected lfs pull call, got %v", calls)
	}
}

type fakePRClient struct {
	repo      hosting.RepoRef
	prs       []hosting.PullRequest
	createErr error
	created   []hosting.CreatePROptions
}

func (f *fakePRClient) Repo() hosting.RepoRef { return f.repo }
func (f *fakePRClient) Available() bool       { return f.createErr == nil }
func (f *fakePRClient) ListPRs(context.Context, string, hosting.ListPRsOptions) ([]hosting.PullRequest, error) {
	return append([]hosting.PullRequest(nil), f.prs...), nil
}
func (f *fakePRClient) ViewPR(_ context.Context, _ string, number int) (hosting.PullRequest, error) {
	for _, pr := range f.prs {
		if pr.Number == number {
			return pr, nil
		}
	}
	return hosting.PullRequest{}, hosting.ErrInvalidPRNumber
}
func (f *fakePRClient) CreatePR(_ context.Context, _ string, opts hosting.CreatePROptions) (hosting.PullRequest, error) {
	if f.createErr != nil {
		return hosting.PullRequest{}, f.createErr
	}
	f.created = append(f.created, opts)
	pr := hosting.PullRequest{Number: 18, Title: opts.Title, State: hosting.PRStateOpen, HeadBranch: opts.HeadBranch, BaseBranch: opts.BaseBranch, URL: f.repo.PullRequestURL(18)}
	f.prs = append([]hosting.PullRequest{pr}, f.prs...)
	return pr, nil
}
func (f *fakePRClient) ListPRsURL() string                   { return f.repo.ListPRsURL() }
func (f *fakePRClient) CreatePRURL(base, head string) string { return f.repo.ComparePRURL(base, head) }

func TestPullRequestsDialogAndFallback(t *testing.T) {
	repo := testRepo(t)
	git(t, repo, "remote", "add", "origin", "https://github.com/acme/widget.git")

	client := &fakePRClient{
		prs: []hosting.PullRequest{
			{
				Number: 17, Title: "Add dark mode", Author: "alice",
				State: hosting.PRStateOpen, HeadBranch: "dark-mode", BaseBranch: "main",
				URL:            "https://github.com/acme/widget/pull/17",
				ReviewDecision: hosting.ReviewApproved,
				ChecksStatus:   hosting.ChecksSuccess,
			},
		},
	}
	var openedURLs []string
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		PRClientFactory: func(r hosting.RepoRef) hosting.Client {
			client.repo = r
			return client
		},
		OpenURL: func(u string) { openedURLs = append(openedURLs, u) },
	})
	v.SetPath(repo)
	wait(func() bool { return !v.Loading() && v.repo.loaded })

	// Refs pane offers Pull Requests item; clicking opens prs-dialog with #17.
	app.WaitFor("id:ref-pull-requests", time.Second)
	app.Press("id:ref-pull-requests")
	app.WaitFor("id:prs-dialog", time.Second)
	app.WaitFor("id:pr-row-17", time.Second)

	// Open in browser triggers Options.OpenURL.
	app.Press("id:pr-open-17")
	if !slices.Contains(openedURLs, "https://github.com/acme/widget/pull/17") {
		t.Fatalf("openedURLs = %v", openedURLs)
	}

	// Create PR via form.
	app.Press("id:pr-create-toggle")
	app.WaitFor("id:pr-create-title", time.Second)
	app.Type("id:pr-create-title", "Improve tests")
	app.Press("id:pr-create-submit")
	wait(func() bool { return !v.prs.creating && !v.prs.loading && len(v.prs.prs) == 2 })
	app.WaitFor("id:pr-row-18", time.Second)

	// CLI unavailable fallback opens ComparePRURL in browser.
	client.createErr = hosting.ErrCLIUnavailable
	app.Press("id:pr-create-toggle")
	app.WaitFor("id:pr-create-title", time.Second)
	app.Type("id:pr-create-title", "Fallback PR")
	app.Press("id:pr-create-submit")
	wait(func() bool { return !v.prs.creatingBusy && v.prs.createErr != "" })
	if !slices.ContainsFunc(openedURLs, func(u string) bool { return strings.Contains(u, "/compare/") }) {
		t.Fatalf("expected ComparePRURL fallback in %v", openedURLs)
	}
}

func TestRepositoryStatsAndBenchmarkDialog(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0o644)
	git(t, repo, "commit", "-q", "-am", "second")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("3\n"), 0o644)
	git(t, repo, "commit", "-q", "-am", "third")

	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
	})
	v.SetPath(repo)
	wait(func() bool { return !v.Loading() && v.repo.loaded })

	app.Press("id:toolbar-tools")
	app.ChoosePopup("Repository Statistics…")
	app.WaitFor("id:stats-dialog", time.Second)
	wait(func() bool { return v.stats.open && !v.stats.loading && v.stats.stats.TotalCommits == 3 })
	app.WaitFor("id:stats-overview", time.Second)

	// Switch to Benchmark tab and run benchmark.
	v.stats.tab = statsTabBenchmark
	v.invalidate()
	app.WaitFor("id:stats-run-benchmark", time.Second)
	app.Press("id:stats-run-benchmark")
	wait(func() bool { return !v.stats.benchBusy && v.stats.bench != nil })
	app.WaitFor("id:stats-benchmark-result", time.Second)
	if v.stats.bench.CommitCount != 3 {
		t.Fatalf("benchmark CommitCount = %d, want 3", v.stats.bench.CommitCount)
	}
}

func TestCustomCommandsContextMenuHook(t *testing.T) {
	repo := testRepo(t)
	git(t, repo, "branch", "feature")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("stashed\n"), 0o644)
	git(t, repo, "stash", "push", "-q", "-m", "my stash")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("dirty\n"), 0o644)

	type invocation struct {
		id  string
		ctx CustomCommandContext
	}
	var ran []invocation
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		CustomCommands: func(target string) []CustomCommandItem {
			return []CustomCommandItem{{ID: "cmd-" + target, Name: "Run " + target}}
		},
		RunCustomCommand: func(id string, ctx CustomCommandContext) {
			ran = append(ran, invocation{id: id, ctx: ctx})
		},
	})
	v.SetPath(repo)
	wait(func() bool { return !v.Loading() && v.repo.loaded && v.current.loaded })

	// File menu -> Custom Commands -> Run file.
	app.RightClick(fileRow(AreaUnstaged, "a.txt"))
	app.ChoosePopup("Custom Commands", "Run file")

	// Branch menu -> Custom Commands -> Run branch.
	app.RightClick("id:ref-branches/feature")
	app.ChoosePopup("Custom Commands", "Run branch")

	// Stash menu -> Custom Commands -> Run stash.
	app.RightClick("id:stash-" + v.repo.stashes[0].Hash)
	app.ChoosePopup("Custom Commands", "Run stash")

	// Switch to All commits and trigger commit custom command.
	app.Key("mod+2")
	app.RightClick(commitRow("init"))
	app.ChoosePopup("Custom Commands", "Run commit")

	if len(ran) != 4 {
		t.Fatalf("ran = %+v, want 4 invocations", ran)
	}
	if ran[0].id != "cmd-file" || ran[0].ctx.FilePath != "a.txt" || !slices.Equal(ran[0].ctx.SelectedFiles, []string{"a.txt"}) {
		t.Fatalf("file invocation = %+v", ran[0])
	}
	if ran[1].id != "cmd-branch" || ran[1].ctx.RefName != "feature" {
		t.Fatalf("branch invocation = %+v", ran[1])
	}
	if ran[2].id != "cmd-stash" || ran[2].ctx.SHA == "" {
		t.Fatalf("stash invocation = %+v", ran[2])
	}
	if ran[3].id != "cmd-commit" || ran[3].ctx.SHA != v.repo.commits[0].Hash {
		t.Fatalf("commit invocation = %+v", ran[3])
	}
}

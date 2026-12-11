package gitview

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/nsgo-dev/nsgo/ui"
)

func popupItem(items []nsgotest.MenuItem, path ...string) (nsgotest.MenuItem, bool) {
	cur := items
	for i, label := range path {
		found := false
		for _, it := range cur {
			if !it.Separator && it.Label == label {
				if i == len(path)-1 {
					return it, true
				}
				cur = it.Items
				found = true
				break
			}
		}
		if !found {
			return nsgotest.MenuItem{}, false
		}
	}
	return nsgotest.MenuItem{}, false
}

func TestToolbarCompactUtilitiesAndDarkStates(t *testing.T) {
	repo := testRepo(t)
	git(t, repo, "remote", "add", "origin", "https://gitlab.com/acme/project.git")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("changed\n"), 0o644)

	var v *View
	var compactSig *core.Signal[bool]
	var ranRepoCmd string
	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		compactSig = core.NewSignal(cx, false)
		v = New(Options{
			Dispatch: cx.Post,
			Language: "en",
			Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
			CustomCommands: func(target string) []CustomCommandItem {
				if target == "repository" {
					return []CustomCommandItem{{ID: "repo-sync", Name: "Sync Subtree"}}
				}
				return nil
			},
			RunCustomCommand: func(id string, ctx CustomCommandContext) {
				ranRepoCmd = id + ":" + ctx.WorktreePath
			},
		})
		v.Bind(cx)
		cx.Cleanup(v.Close)
		return core.View{
			Style: ui.FillRest,
			Children: []core.Node{
				row(8, v.ToolbarCompact(cx, compactSig.Get), v.ToolbarUtilities(cx)),
				v.Node(),
			},
		}
	}, nsgotest.Size(1100, 760), nsgotest.Environment(core.Environment{OS: core.OSMacOS, Idiom: core.IdiomDesktop, Dark: true}))

	v.SetPath(repo)
	app.WaitUntil(10*time.Second, func() bool { return !v.Loading() && v.repo.loaded && v.tracking.Branch == "main" })

	// HostingPage supports GitLab, Bitbucket, Azure DevOps, GitHub; GitHubPage stays GitHub-only.
	if prov, u := v.HostingPage(); prov != "GitLab" || u != "https://gitlab.com/acme/project" {
		t.Fatalf("HostingPage = %q, %q", prov, u)
	}
	if gh := v.GitHubPage(); gh != "" {
		t.Fatalf("GitHubPage for GitLab remote = %q, want empty", gh)
	}

	// Tooltips cover Stash and detached HEAD explanations.
	if tip := v.actionTooltip(opStash); tip == "" {
		t.Fatal("expected non-empty Stash tooltip")
	}
	savedBranch := v.tracking.Branch
	v.tracking.Branch = ""
	if tip := v.actionTooltip(opPull); !strings.Contains(strings.ToLower(tip), "detached") {
		t.Fatalf("detached Pull tooltip = %q", tip)
	}
	if tip := v.actionTooltip(opPush); tip == "" {
		t.Fatal("expected non-empty detached Push tooltip")
	}
	v.tracking.Branch = savedBranch

	// Center sync pill holds ONLY Fetch, Pull, Push, Stash.
	app.WaitFor("id:toolbar-sync-pill", time.Second)
	for _, op := range []string{opFetch, opPull, opPush, opStash} {
		app.WaitFor("id:toolbar-"+op, time.Second)
	}
	// Full mode shows labels; compact mode hides labels while keeping buttons.
	app.WaitFor("id:toolbar-fetch >> text:Fetch", time.Second)
	compactSig.Set(true)
	app.WaitUntil(time.Second, func() bool { return len(app.Query("id:toolbar-fetch >> text:Fetch")) == 0 })
	app.Find("id:toolbar-fetch")
	compactSig.Set(false)
	app.WaitFor("id:toolbar-fetch >> text:Fetch", time.Second)

	// Contextual Activity button is hidden when idle, surfaces when running or failed.
	if len(app.Query("id:toolbar-activity")) != 0 {
		t.Fatal("toolbar-activity should be hidden when idle")
	}
	id := v.activity.Start("fetch", "fetch", repo, nil)
	v.invalidate()
	app.WaitFor("id:toolbar-activity", time.Second)
	v.activity.Finish(id, ActivityError, "boom")
	v.invalidate()
	app.WaitFor("id:toolbar-activity-error-dot", time.Second)
	id2 := v.activity.Start("fetch", "fetch", repo, nil)
	v.activity.Finish(id2, ActivityOK, "")
	v.invalidate()
	app.WaitUntil(time.Second, func() bool { return len(app.Query("id:toolbar-activity")) == 0 })

	// Unified Repository Actions menu hosts tools, Start Bisect…, repository custom commands, Activity Log, and Repository Settings.
	app.Press("id:toolbar-tools")
	for _, label := range []string{"Initialize Git Flow…", "Git LFS…", "Pull Requests…", "Repository Statistics…", "Start Bisect…", "Custom Commands", "Activity Log…", "Repository Settings…"} {
		if _, ok := popupItem(app.PopupMenu, label); !ok {
			t.Fatalf("%q missing from toolbar-tools menu %v", label, menuLabels(app))
		}
	}
	app.ChoosePopup("Custom Commands", "Sync Subtree")
	if ranRepoCmd != "repo-sync:"+repo {
		t.Fatalf("ranRepoCmd = %q", ranRepoCmd)
	}
}

func TestAuditBugFixes(t *testing.T) {
	repo := testRepo(t)
	g := Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	git(t, repo, "remote", "add", "origin", "https://gitlab.com/acme/demo.git")
	git(t, repo, "remote", "add", "bb", "https://bitbucket.org/acme/demo.git")
	git(t, repo, "remote", "add", "az", "https://dev.azure.com/org/proj/_git/demo")

	// Bug #5: tag with same name as checked-out branch ("main").
	git(t, repo, "tag", "main")

	// Bug #6: commit that adds added.txt and deletes a.txt.
	os.WriteFile(filepath.Join(repo, "added.txt"), []byte("added\n"), 0o644)
	os.Remove(filepath.Join(repo, "a.txt"))
	git(t, repo, "add", "-A")
	git(t, repo, "commit", "-q", "-m", "add-and-del")
	addDelHash, _ := g.Run(repo, "rev-parse", "HEAD")

	// Bug #7 & #8: untracked file + modified file inside folder sub/.
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	os.WriteFile(filepath.Join(repo, "sub", "child.txt"), []byte("v1\n"), 0o644)
	git(t, repo, "add", "sub/child.txt")
	git(t, repo, "commit", "-q", "-m", "sub commit")
	os.WriteFile(filepath.Join(repo, "sub", "child.txt"), []byte("v2\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "untracked.txt"), []byte("new\n"), 0o644)

	var openedURLs []string
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      g,
		OpenURL:  func(u string) { openedURLs = append(openedURLs, u) },
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded && v.current.loaded }
	wait(ready)

	// Bug #2 & #3: remoteMenu opens GitLab/Bitbucket/Azure DevOps via Options.OpenURL and has no ellipsis on Fetch.
	app.Press("id:group-remotes")
	app.RightClick("id:folder-remotes/origin")
	if _, ok := popupItem(app.PopupMenu, "Fetch 'origin'"); !ok {
		t.Fatalf("expected Fetch 'origin' without ellipsis in %v", menuLabels(app))
	}
	if _, ok := popupItem(app.PopupMenu, "View on GitLab"); !ok {
		t.Fatalf("expected View on GitLab in %v", menuLabels(app))
	}
	app.ChoosePopup("View on GitLab")
	if !slices.Contains(openedURLs, "https://gitlab.com/acme/demo") {
		t.Fatalf("openedURLs = %v", openedURLs)
	}
	app.RightClick("id:folder-remotes/bb")
	if _, ok := popupItem(app.PopupMenu, "View on Bitbucket"); !ok {
		t.Fatalf("expected View on Bitbucket in %v", menuLabels(app))
	}
	app.ClosePopup()
	app.RightClick("id:folder-remotes/az")
	if _, ok := popupItem(app.PopupMenu, "View on Azure DevOps"); !ok {
		t.Fatalf("expected View on Azure DevOps in %v", menuLabels(app))
	}
	app.ClosePopup()

	// Bug #4: Local vs Remote branch sort state are independent.
	app.RightClick("id:group-remotes")
	app.ChoosePopup("Sort by Latest Commit Date")
	if !v.state.RemoteBranchSortDate || v.state.BranchSortDate {
		t.Fatalf("sort flags: BranchSortDate=%v RemoteBranchSortDate=%v", v.state.BranchSortDate, v.state.RemoteBranchSortDate)
	}

	// Bug #5: Tag named "main" keeps its crisp Tag menu without colliding with branch "main".
	app.Press("id:group-tags")
	app.RightClick("id:ref-tags/main")
	if _, ok := popupItem(app.PopupMenu, "Checkout Commit…"); !ok {
		t.Fatalf("tag named main missing Checkout Commit… in %v", menuLabels(app))
	}
	if _, ok := popupItem(app.PopupMenu, "Copy Tag Name"); !ok {
		t.Fatalf("tag named main missing flat Copy Tag Name in %v", menuLabels(app))
	}
	app.ClosePopup()

	// Bug #7: Untracked file disables File History… and labels discard as Delete File….
	app.RightClick(fileRow(AreaUnstaged, "untracked.txt"))
	if it, ok := popupItem(app.PopupMenu, "File History…"); !ok || !it.Disabled {
		t.Fatalf("untracked File History… = %+v, %v; want disabled", it, ok)
	}
	if _, ok := popupItem(app.PopupMenu, "Delete File…"); !ok {
		t.Fatalf("untracked menu missing Delete File…: %v", menuLabels(app))
	}
	app.ClosePopup()

	// Bug #8: Directory row Copy Relative Path copies "sub", not "sub/child.txt".
	app.RightClick(fileRow(AreaUnstaged, "sub"))
	app.ChoosePopup("Copy Relative Path")
	if app.Clipboard != "sub" {
		t.Fatalf("directory copy relative path = %q, want %q", app.Clipboard, "sub")
	}

	// Bug #6: Reset File to disables State at Commit… on 'D' and State Before Commit… on 'A'.
	app.Press("id:all-commits")
	app.Press(commitRow("add-and-del"))
	wait(func() bool { return v.history.selected == addDelHash && v.history.open })
	app.Press("role:tab Changes")
	wait(func() bool { return v.history.changes.loaded && !v.history.changes.loading })

	app.RightClick(fileRow(AreaAll, "a.txt"))
	if it, ok := popupItem(app.PopupMenu, "Reset File to", "State at Commit…"); !ok || !it.Disabled {
		t.Fatalf("deleted file State at Commit… = %+v, %v; want disabled", it, ok)
	}
	if it, ok := popupItem(app.PopupMenu, "Reset File to", "State Before Commit…"); !ok || it.Disabled {
		t.Fatalf("deleted file State Before Commit… = %+v, %v; want enabled", it, ok)
	}
	app.ClosePopup()

	app.RightClick(fileRow(AreaAll, "added.txt"))
	if it, ok := popupItem(app.PopupMenu, "Reset File to", "State at Commit…"); !ok || it.Disabled {
		t.Fatalf("added file State at Commit… = %+v, %v; want enabled", it, ok)
	}
	if it, ok := popupItem(app.PopupMenu, "Reset File to", "State Before Commit…"); !ok || !it.Disabled {
		t.Fatalf("added file State Before Commit… = %+v, %v; want disabled", it, ok)
	}
	app.ClosePopup()

	// Bug #10: Multi-selected commits show dedicated multi-commit menu.
	app.Press(commitRow("sub commit"))
	app.PressWith(commitRow("add-and-del"), core.Modifiers{Platform: true})
	app.RightClick(commitRow("add-and-del"))
	for _, want := range []string{"Compare Selected Commits", "Cherry-pick 2 Commits…", "Revert 2 Commits…", "Squash 2 Commits…", "Save 2 Commits as Patch…", "Copy"} {
		if _, ok := popupItem(app.PopupMenu, want); !ok {
			t.Fatalf("multi-commit menu missing %q: %v", want, menuLabels(app))
		}
	}
	if _, ok := popupItem(app.PopupMenu, "New Branch…"); ok {
		t.Fatalf("multi-commit menu should not include single-commit items: %v", menuLabels(app))
	}
	app.ClosePopup()
}

func TestForkMenusWorktreesStashesDiffAndCommitMessage(t *testing.T) {
	repo := testRepo(t)
	g := Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	git(t, repo, "branch", "team/feat-a")
	git(t, repo, "branch", "team/feat-b")
	wtDir := filepath.Join(tempDir(t), "wt-linked")
	git(t, repo, "worktree", "add", "-q", "-b", "wt-branch", wtDir)

	// Create a stash, then leave a working-tree modification for diff menu tests.
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("stashed\n"), 0o644)
	git(t, repo, "stash", "push", "-q", "-m", "saved-work")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("working\n"), 0o644)

	var editorOpened, terminalOpened string
	v, app, wait := startView(t, Options{
		Language:       "en",
		Git:            g,
		OpenInEditor:   func(p string) { editorOpened = p },
		OpenInTerminal: func(d string) { terminalOpened = d },
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded && v.current.loaded }
	wait(ready)

	// B1: Current Changes menu offers Stage All, Save Stash…, Refresh, etc.
	app.RightClick("id:current-changes")
	for _, want := range []string{"Stage All Changes", "Unstage All Changes", "Discard All Changes…", "Save Stash…", "Save Unstaged Changes as Patch…", "Save Staged Changes as Patch…", "Apply Patch…", "Refresh"} {
		if _, ok := popupItem(app.PopupMenu, want); !ok {
			t.Fatalf("current-changes menu missing %q: %v", want, menuLabels(app))
		}
	}
	app.ClosePopup()

	// B2: Worktrees heading & row menus (Lock/Unlock, Open in Terminal/Editor, Copy).
	app.RightClick("id:group-worktrees")
	for _, want := range []string{"Add Worktree…", "Prune Worktrees"} {
		if _, ok := popupItem(app.PopupMenu, want); !ok {
			t.Fatalf("worktrees group menu missing %q: %v", want, menuLabels(app))
		}
	}
	app.ClosePopup()

	wtClean, _ := filepath.EvalSymlinks(wtDir)
	if wtClean == "" {
		wtClean = wtDir
	}
	var linkedPath string
	for _, c := range v.repo.checkouts {
		if c.Branch == "wt-branch" {
			linkedPath = c.Path
		}
	}
	app.RightClick("id:ref-worktrees/" + linkedPath)
	app.ChoosePopup("Open in Terminal")
	wait(func() bool { return terminalOpened != "" })
	if filepath.Clean(terminalOpened) != filepath.Clean(linkedPath) {
		t.Fatalf("terminalOpened = %q, want %q", terminalOpened, linkedPath)
	}
	app.RightClick("id:ref-worktrees/" + linkedPath)
	app.ChoosePopup("Open in External Editor")
	wait(func() bool { return editorOpened != "" })
	if filepath.Clean(editorOpened) != filepath.Clean(linkedPath) {
		t.Fatalf("editorOpened = %q, want %q", editorOpened, linkedPath)
	}
	app.RightClick("id:ref-worktrees/" + linkedPath)
	app.ChoosePopup("Lock Worktree")
	wait(func() bool {
		if !ready() {
			return false
		}
		for _, c := range v.repo.checkouts {
			if c.Branch == "wt-branch" && c.Locked {
				return true
			}
		}
		return false
	})
	app.RightClick("id:ref-worktrees/" + linkedPath)
	if _, ok := popupItem(app.PopupMenu, "Unlock Worktree"); !ok {
		t.Fatalf("locked worktree missing Unlock Worktree: %v", menuLabels(app))
	}
	app.ChoosePopup("Unlock Worktree")
	wait(func() bool {
		if !ready() {
			return false
		}
		for _, c := range v.repo.checkouts {
			if c.Branch == "wt-branch" && !c.Locked {
				return true
			}
		}
		return false
	})

	// B3: Branch folder menu offers Delete Branches in 'team'… and Copy Folder Name.
	app.RightClick("id:folder-branches/team")
	if _, ok := popupItem(app.PopupMenu, "Delete Branches in 'team'…"); !ok {
		t.Fatalf("folder menu missing Delete Branches in 'team'…: %v", menuLabels(app))
	}
	app.ChoosePopup("Copy Folder Name")
	if app.Clipboard != "team" {
		t.Fatalf("copied folder name = %q", app.Clipboard)
	}

	// B4: Stashes heading menu offers Save Stash…, Apply Latest Stash…, Pop Latest Stash, Clear All Stashes….
	app.RightClick("id:group-stashes")
	for _, want := range []string{"Save Stash…", "Apply Latest Stash…", "Pop Latest Stash", "Clear All Stashes…", "Hide Stashes"} {
		if _, ok := popupItem(app.PopupMenu, want); !ok {
			t.Fatalf("stashes group menu missing %q: %v", want, menuLabels(app))
		}
	}
	app.ClosePopup()

	// B5: Diff pane & file header context menu toggles Side-by-Side Diff and copies paths flat.
	v.selectFile(v.current, areaKeys[AreaUnstaged]+"a.txt")
	wait(func() bool { return v.current.compared && !v.current.fileLoading && v.current.file.Path == "a.txt" })
	app.RightClick("id:file-header")
	for _, want := range []string{"Stage", "Open in External Editor", "Inline Diff", "Side-by-Side Diff", "Ignore Whitespace", "Wrap lines", "Context Lines", "Copy Relative Path", "Copy Full Path"} {
		if _, ok := popupItem(app.PopupMenu, want); !ok {
			t.Fatalf("file-header menu missing %q: %v", want, menuLabels(app))
		}
	}
	app.ChoosePopup("Side-by-Side Diff")
	if !v.state.DiffSideBySide {
		t.Fatal("expected DiffSideBySide true")
	}

	// B6: Commit HEAD menu disables Cherry-pick Commit… and nests Interactive Rebase -> Reword…;
	// Commit Message tab has context menu; Ref pills have context menu.
	app.Press("id:all-commits")
	app.RightClick(commitRow("init"))
	if it, ok := popupItem(app.PopupMenu, "Cherry-pick Commit…"); !ok || !it.Disabled {
		t.Fatalf("HEAD Cherry-pick Commit… = %+v, %v; want disabled", it, ok)
	}
	if _, ok := popupItem(app.PopupMenu, "Interactive Rebase", "Interactively Rebase 'main' to Here…"); !ok {
		t.Fatalf("HEAD commit menu missing Interactive Rebase submenu: %+v", app.PopupMenu)
	}
	if it, ok := popupItem(app.PopupMenu, "Interactive Rebase", "Quick Actions"); !ok || !it.Disabled {
		t.Fatalf("Quick Actions header = %+v, %v; want disabled", it, ok)
	}
	for _, sub := range []string{"Reword…", "Edit…", "Squash into Parent…", "Fixup into Parent…", "Drop…"} {
		if _, ok := popupItem(app.PopupMenu, "Interactive Rebase", sub); !ok {
			t.Fatalf("Interactive Rebase submenu missing %q", sub)
		}
	}
	if it, ok := popupItem(app.PopupMenu, "Interactive Rebase", "Squash into Parent…"); !ok || !it.Disabled {
		t.Fatalf("root commit Squash into Parent… = %+v, %v; want disabled", it, ok)
	}
	// Choosing Reword… on HEAD opens the quick Edit Commit Message dialog.
	app.ChoosePopup("Interactive Rebase", "Reword…")
	app.WaitFor("id:reword-dialog", time.Second)
	app.Press("id:reword-dialog >> id:cancel")

	// History keyboard shortcuts: mod+c copies SHA, mod+shift+c copies info, mod+shift+b opens New Branch.
	app.Press(commitRow("init"))
	app.Key("mod+c")
	if app.Clipboard != v.repo.commits[0].Hash {
		t.Fatalf("mod+c copied %q, want %q", app.Clipboard, v.repo.commits[0].Hash)
	}
	app.Key("mod+shift+c")
	if !strings.Contains(app.Clipboard, v.repo.commits[0].Hash) || !strings.Contains(app.Clipboard, "init") {
		t.Fatalf("mod+shift+c copied %q", app.Clipboard)
	}
	app.Key("mod+shift+b")
	app.WaitFor("id:ref-action-dialog", time.Second)
	if !v.action.open || v.action.op != opBranch {
		t.Fatalf("mod+shift+b action = %+v", v.action)
	}
	app.Press("id:ref-action-dialog >> id:cancel")

	// Right-click directly on ref pill in commit row opens refMenu.
	app.RightClick("id:commit-ref-pill-branches/main >> nth=0")
	if _, ok := popupItem(app.PopupMenu, "Pull…"); !ok {
		t.Fatalf("ref pill menu missing Pull…: %v", menuLabels(app))
	}
	app.ClosePopup()

	// Commit message tab context menu copies short SHA.
	app.Press(commitRow("init"))
	app.WaitFor("id:commit-message-pane", time.Second)
	app.RightClick("id:commit-message-pane")
	app.ChoosePopup("Copy Short SHA")
	if app.Clipboard != v.repo.commits[0].Short {
		t.Fatalf("commit message copied short SHA = %q, want %q", app.Clipboard, v.repo.commits[0].Short)
	}
}

func TestInteractiveRebaseRemoteBranchAndNonAncestorMenus(t *testing.T) {
	g := Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	dir := tempDir(t)
	origin := filepath.Join(dir, "origin.git")
	git(t, dir, "init", "-q", "--bare", "-b", "main", origin)
	seed := filepath.Join(dir, "seed")
	git(t, dir, "clone", "-q", origin, seed)
	os.WriteFile(filepath.Join(seed, "a.txt"), []byte("1\n"), 0o644)
	git(t, seed, "add", ".")
	git(t, seed, "commit", "-q", "-m", "init")
	git(t, seed, "push", "-q", "origin", "main")

	mine := filepath.Join(dir, "mine")
	git(t, dir, "clone", "-q", origin, mine)
	// Advance origin/main ahead of mine's main (fast-forward descendant scenario).
	os.WriteFile(filepath.Join(seed, "a.txt"), []byte("2\n"), 0o644)
	git(t, seed, "commit", "-q", "-am", "upstream-ahead")
	git(t, seed, "push", "-q", "origin", "main")
	git(t, mine, "fetch", "-q", "origin")
	git(t, mine, "branch", "same-as-head")

	v, app, wait := startView(t, Options{Language: "en", Git: g})
	v.SetPath(mine)
	ready := func() bool { return !v.Loading() && !v.repo.loading && v.syncingOp() == "" && v.repo.loaded }
	wait(func() bool { return ready() && v.tracking.Branch == "main" })

	aheadHash, _ := g.Run(mine, "rev-parse", "origin/main")
	if !v.isHeadDescendant(aheadHash) {
		t.Fatalf("expected origin/main (%s) to be a strict descendant of HEAD (%s)", aheadHash, v.repo.head)
	}

	// 1. Remote branch menu (sidebar) includes Interactively Rebase, disabled when origin/main is a fast-forward descendant.
	app.Press("id:group-remotes")
	app.RightClick("id:ref-remotes/origin/main")
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto 'origin/main'…"); !ok || !it.Disabled {
		t.Fatalf("fast-forward remote sidebar menu Interactively Rebase = %+v, %v; want disabled", it, ok)
	}
	app.ClosePopup()

	// 2. Local branch at same commit as HEAD shows Interactively Rebase disabled rather than hiding it.
	app.RightClick("id:ref-branches/same-as-head")
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto 'same-as-head'…"); !ok || !it.Disabled {
		t.Fatalf("same-as-head local branch Interactively Rebase = %+v, %v; want disabled", it, ok)
	}
	app.ClosePopup()

	// 3. Remote branch ref pill on commit row includes Interactively Rebase (disabled on fast-forward descendant).
	app.Press("id:all-commits")
	app.RightClick("id:commit-ref-pill-remotes/origin/main >> nth=0")
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto 'origin/main'…"); !ok || !it.Disabled {
		t.Fatalf("fast-forward remote pill Interactively Rebase = %+v, %v; want disabled", it, ok)
	}
	app.ClosePopup()

	// 4. Non-ancestor fast-forward commit menu includes Interactively Rebase onto Here disabled.
	app.RightClick(commitRow("upstream-ahead"))
	if it, ok := popupItem(app.PopupMenu, "Rebase 'main' onto Here…"); !ok || it.Disabled {
		t.Fatalf("fast-forward commit Rebase onto Here = %+v, %v; want enabled", it, ok)
	}
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto Here…"); !ok || !it.Disabled {
		t.Fatalf("fast-forward commit Interactively Rebase onto Here = %+v, %v; want disabled", it, ok)
	}
	app.ClosePopup()

	// 5. Diverge main from origin/main: remote branch (sidebar & pill) and non-ancestor commit enable Interactive Rebase.
	os.WriteFile(filepath.Join(mine, "local.txt"), []byte("local\n"), 0o644)
	git(t, mine, "add", ".")
	git(t, mine, "commit", "-q", "-m", "local-work")
	localHash, _ := g.Run(mine, "rev-parse", "HEAD")
	v.Reload()
	wait(func() bool { return ready() && v.repo.head == localHash })
	if v.isHeadDescendant(aheadHash) {
		t.Fatal("expected diverged origin/main not to be a descendant of HEAD")
	}

	app.RightClick("id:ref-remotes/origin/main")
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto 'origin/main'…"); !ok || it.Disabled {
		t.Fatalf("diverged remote sidebar Interactively Rebase = %+v, %v; want enabled", it, ok)
	}
	app.ClosePopup()

	app.RightClick("id:commit-ref-pill-remotes/origin/main >> nth=0")
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto 'origin/main'…"); !ok || it.Disabled {
		t.Fatalf("diverged remote pill Interactively Rebase = %+v, %v; want enabled", it, ok)
	}
	app.ClosePopup()

	app.RightClick(commitRow("upstream-ahead"))
	if it, ok := popupItem(app.PopupMenu, "Interactively Rebase 'main' onto Here…"); !ok || it.Disabled {
		t.Fatalf("diverged commit Interactively Rebase onto Here = %+v, %v; want enabled", it, ok)
	}
	app.ChoosePopup("Interactively Rebase 'main' onto Here…")
	wait(func() bool { return v.interactive.open && !v.interactive.loading })
	if len(v.interactive.rows) != 1 || v.interactive.rows[0].Commit.Subject != "local-work" {
		t.Fatalf("diverged interactive rebase rows = %+v, want [local-work]", v.interactive.rows)
	}
	app.Press("id:interactive-rebase-dialog >> id:cancel")
}

func TestSamePath(t *testing.T) {
	if !samePath("/a/b/", "/a/b") {
		t.Fatal("expected trailing slash normalization")
	}
	if samePath("", "/a/b") || !samePath("", "") {
		t.Fatal("unexpected empty path comparison")
	}
	if runtime.GOOS == "windows" {
		if !samePath(`C:\Users\Demo\Repo`, `c:/users/demo/repo/`) {
			t.Fatal("expected case-insensitive and separator-normalized path match on Windows")
		}
	}
}

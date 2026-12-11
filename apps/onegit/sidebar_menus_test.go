package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/nsgotest"
	"github.com/oneo-me/onegit/apps/onegit/internal/customcmd"
	"github.com/oneo-me/onegit/apps/onegit/internal/launchers"
)

func findPopupItem(items []nsgotest.MenuItem, label string) (nsgotest.MenuItem, bool) {
	for _, it := range items {
		if !it.Separator && it.Label == label {
			return it, true
		}
	}
	return nsgotest.MenuItem{}, false
}

func TestPickHostingRemoteAndConfigParsing(t *testing.T) {
	cfg := strings.Join([]string{
		"remote.origin.url git@github.com:org/app.git",
		"remote.gitlab.url https://gitlab.com/team/sub/app.git",
		"remote.local.url /tmp/bare.git",
	}, "\n")
	remotes := parseRemoteURLConfig(cfg)
	if len(remotes) != 3 {
		t.Fatalf("parsed remotes = %+v", remotes)
	}
	// Tracked upstream remote wins over origin.
	if p, u := pickHostingRemote(remotes, "gitlab/main"); p != "GitLab" || u != "https://gitlab.com/team/sub/app" {
		t.Fatalf("upstream gitlab = (%q, %q)", p, u)
	}
	// Otherwise origin wins.
	if p, u := pickHostingRemote(remotes, ""); p != "GitHub" || u != "https://github.com/org/app" {
		t.Fatalf("default origin = (%q, %q)", p, u)
	}
	// Non-hosted local path falls back to any recognized hosted remote.
	onlyLocalAndBB := map[string]string{
		"origin": "/tmp/local.git",
		"mirror": "https://bitbucket.org/acme/demo.git",
	}
	if p, u := pickHostingRemote(onlyLocalAndBB, "origin/main"); p != "Bitbucket" || u != "https://bitbucket.org/acme/demo" {
		t.Fatalf("fallback bitbucket = (%q, %q)", p, u)
	}
	// Purely local remotes return empty.
	if p, u := pickHostingRemote(map[string]string{"origin": "/tmp/local.git"}, "origin/main"); p != "" || u != "" {
		t.Fatalf("local-only remote = (%q, %q), want empty", p, u)
	}
}

func TestSidebarRepoMenuActionsAndMissingDisabled(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(tempDir(t), "alpha-remote.git")
	testGit(t, "init", "--bare", "-b", "main", remote)

	alpha := filepath.Join(root, "alpha")
	testGit(t, "init", "-b", "main", alpha)
	testGit(t, "-C", alpha, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "base")
	testGit(t, "-C", alpha, "remote", "add", "origin", remote)
	testGit(t, "-C", alpha, "push", "-u", "origin", "main")
	testGit(t, "-C", alpha, "remote", "add", "gitlab", "git@gitlab.com:acme/alpha.git")

	beta := filepath.Join(root, "beta")
	testGit(t, "init", "-b", "main", beta)

	// Advance remote from a separate peer repo so Fetch brings in 1 behind commit.
	peer := filepath.Join(tempDir(t), "peer")
	testGit(t, "init", "-b", "main", peer)
	testGit(t, "-C", peer, "remote", "add", "origin", remote)
	testGit(t, "-C", peer, "fetch", "origin")
	testGit(t, "-C", peer, "reset", "--hard", "origin/main")
	testGit(t, "-C", peer, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "remote-update")
	testGit(t, "-C", peer, "push", "origin", "main")

	var openedFolders []string
	var openedURLs []string
	launched := make(chan *exec.Cmd, 4)
	customRan := make(chan customcmd.Context, 2)

	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		values:         preferences{ProjectParentDir: root},
		systemLanguage: "en-US",
		customCmds: []customcmd.Command{
			{ID: "say-hi", Name: "Say Hi", Action: customcmd.ActionShell, Target: customcmd.TargetRepository, Script: "echo hi"},
		},
		openPath: func(path string, done func(error)) {
			openedFolders = append(openedFolders, path)
			done(nil)
		},
		openURL: func(u string) error {
			openedURLs = append(openedURLs, u)
			return nil
		},
		runLauncher: func(cmd *exec.Cmd) error {
			launched <- cmd
			return nil
		},
		runCustomCmd: func(_ context.Context, _ customcmd.Command, cmdCtx customcmd.Context, _ customcmd.RunOptions) (customcmd.Result, error) {
			customRan <- cmdCtx
			return customcmd.Result{ExitCode: 0}, nil
		},
	}
	for _, id := range []string{"ghostty", "vscode"} {
		l, _ := launchers.ByID(id)
		s.installed = append(s.installed, launchers.Installed{Launcher: l, Path: "/Applications/" + l.Name + ".app"})
	}

	app := show(t, s, s.worktreeSidebar)
	s.scanProjects()
	waitFor(t, app, func() bool {
		return !s.scanning && s.trackingActive == 0 && s.projectTracking[alpha].HostingProvider == "GitLab"
	})

	// Select beta so we verify alpha's sidebar menu targets alpha even when not selected.
	betaNode := findProject(s.projectTree, beta)
	s.selectProject(betaNode)
	waitFor(t, app, func() bool { return !s.overview.Loading && !s.repositoryLoading() })

	app.RightClick("id:project:" + alpha)
	wantLabels := []string{
		"Fetch", "Refresh Status", "-",
		"Open in File Manager", "Open in Terminal", "Open in External Editor", "Open on GitLab", "Copy Path", "-",
		"Pin", "Move to Group", "Icon", "Custom Commands", "-",
		"Remove Project",
	}
	if got := popupLabels(app); !slices.Equal(got, wantLabels) {
		t.Fatalf("repo menu = %q, want %q", got, wantLabels)
	}
	iconItem, ok := findPopupItem(app.PopupMenu, "Icon")
	if !ok {
		t.Fatal("Icon submenu missing")
	}
	var iconSubLabels []string
	for _, it := range iconItem.Items {
		if it.Separator {
			iconSubLabels = append(iconSubLabels, "-")
		} else {
			iconSubLabels = append(iconSubLabels, it.Label)
		}
	}
	wantIconSub := []string{"Choose Image…", "Choose Emoji…", "-", "Reset Icon"}
	if !slices.Equal(iconSubLabels, wantIconSub) {
		t.Fatalf("Icon submenu = %q, want %q", iconSubLabels, wantIconSub)
	}
	if resetItem, ok := findPopupItem(iconItem.Items, "Reset Icon"); !ok || !resetItem.Disabled {
		t.Fatalf("Reset Icon without custom icon: ok=%v disabled=%v, want disabled", ok, resetItem.Disabled)
	}

	// Copy Path.
	app.ChoosePopup("Copy Path")
	if app.Clipboard != alpha {
		t.Fatalf("clipboard = %q, want %q", app.Clipboard, alpha)
	}

	// Open in File Manager.
	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Open in File Manager")
	if len(openedFolders) != 1 || openedFolders[0] != alpha {
		t.Fatalf("opened folders = %q", openedFolders)
	}

	// Open in Terminal & Open in External Editor.
	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Open in Terminal")
	select {
	case cmd := <-launched:
		if !strings.HasSuffix(cmd.Args[len(cmd.Args)-1], alpha) {
			t.Fatalf("terminal launched %v", cmd.Args)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("terminal launcher did not run")
	}

	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Open in External Editor")
	select {
	case cmd := <-launched:
		if !strings.HasSuffix(cmd.Args[len(cmd.Args)-1], alpha) {
			t.Fatalf("editor launched %v", cmd.Args)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("editor launcher did not run")
	}

	// Open on GitLab (from cached tracking metadata, zero I/O during menu build).
	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Open on GitLab")
	if len(openedURLs) != 1 || openedURLs[0] != "https://gitlab.com/acme/alpha" {
		t.Fatalf("opened URLs = %v", openedURLs)
	}

	// Custom Commands submenu runs against alpha (not selected beta).
	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Custom Commands", "Say Hi")
	select {
	case gotCtx := <-customRan:
		if gotCtx.RepoPath != alpha || gotCtx.WorktreePath != alpha {
			t.Fatalf("custom command context = %+v, want %q", gotCtx, alpha)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("custom command did not run")
	}

	// Fetch pulls down remote-update and refreshes tracking badge to ↓1.
	// Remove gitlab remote first so fetch --all doesn't try network access.
	testGit(t, "-C", alpha, "remote", "remove", "gitlab")
	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Fetch")
	waitFor(t, app, func() bool {
		return s.fetchActive == 0 && s.trackingActive == 0 && s.projectTracking[alpha].Behind == 1
	})
	app.WaitFor("id:tracking:"+alpha+" >> text:↓1", time.Second)

	// Make a local commit and click Refresh Status -> ↑1 ↓1.
	testGit(t, "-C", alpha, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "local-1")
	app.RightClick("id:project:" + alpha)
	app.ChoosePopup("Refresh Status")
	waitFor(t, app, func() bool {
		return s.trackingActive == 0 && s.projectTracking[alpha].Ahead == 1 && s.projectTracking[alpha].Behind == 1
	})
	app.WaitFor("id:tracking:"+alpha+" >> text:↑1", time.Second)

	// Bug #9: Missing repository row disables Fetch, Refresh Status, Open in File Manager,
	// Open in Terminal, and Open in External Editor, while keeping Copy Path
	// and Remove Project enabled.
	alphaNode := findProject(s.projectTree, alpha)
	alphaNode.Missing = true
	s.invalidate()
	app.Settle()
	app.RightClick("id:project:" + alpha)
	for _, label := range []string{"Fetch", "Refresh Status", "Open in File Manager", "Open in Terminal", "Open in External Editor"} {
		it, ok := findPopupItem(app.PopupMenu, label)
		if !ok || !it.Disabled {
			t.Fatalf("missing repo item %q: ok=%v disabled=%v, want disabled", label, ok, it.Disabled)
		}
	}
	for _, label := range []string{"Copy Path", "Remove Project"} {
		it, ok := findPopupItem(app.PopupMenu, label)
		if !ok || it.Disabled {
			t.Fatalf("missing repo item %q: ok=%v disabled=%v, want enabled", label, ok, it.Disabled)
		}
	}
}

func TestSidebarFolderMenuActionsAndMissingDisabled(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(root, "workspace")
	nested := filepath.Join(folder, "svc")
	testGit(t, "init", nested)

	var opened []string
	launched := make(chan *exec.Cmd, 4)
	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		values:         preferences{ProjectParentDir: root},
		systemLanguage: "en-US",
		openPath: func(path string, done func(error)) {
			opened = append(opened, path)
			done(nil)
		},
		runLauncher: func(cmd *exec.Cmd) error {
			launched <- cmd
			return nil
		},
	}
	for _, id := range []string{"ghostty", "vscode"} {
		l, _ := launchers.ByID(id)
		s.installed = append(s.installed, launchers.Installed{Launcher: l, Path: "/Applications/" + l.Name + ".app"})
	}

	app := show(t, s, s.worktreeSidebar)
	s.scanProjects()
	waitFor(t, app, func() bool { return !s.scanning && !s.overview.Loading && !s.repositoryLoading() })

	app.RightClick("id:project:" + folder)
	want := []string{
		"Open Folder", "Open in Terminal", "Open in External Editor", "-",
		"Copy Path", "-",
		"Clone Here…", "Initialize Here…",
	}
	if got := popupLabels(app); !slices.Equal(got, want) {
		t.Fatalf("folder menu = %q, want %q", got, want)
	}

	app.ChoosePopup("Copy Path")
	if app.Clipboard != folder {
		t.Fatalf("clipboard = %q, want %q", app.Clipboard, folder)
	}

	app.RightClick("id:project:" + folder)
	app.ChoosePopup("Open Folder")
	if len(opened) != 1 || opened[0] != folder {
		t.Fatalf("opened = %q", opened)
	}

	app.RightClick("id:project:" + folder)
	app.ChoosePopup("Open in Terminal")
	select {
	case cmd := <-launched:
		if !strings.HasSuffix(cmd.Args[len(cmd.Args)-1], folder) {
			t.Fatalf("terminal launched %v", cmd.Args)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("terminal did not launch")
	}

	app.RightClick("id:project:" + folder)
	app.ChoosePopup("Open in External Editor")
	select {
	case cmd := <-launched:
		if !strings.HasSuffix(cmd.Args[len(cmd.Args)-1], folder) {
			t.Fatalf("editor launched %v", cmd.Args)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("editor did not launch")
	}

	// Clone Here… prefills destDir with folder.
	app.RightClick("id:project:" + folder)
	app.ChoosePopup("Clone Here…")
	app.WaitFor("id:clone-dialog", time.Second)
	if s.cloneDialog.destDir != folder {
		t.Fatalf("cloneDialog.destDir = %q, want %q", s.cloneDialog.destDir, folder)
	}
	s.closeCloneDialog()
	app.Settle()

	// Initialize Here… prefills dir with folder.
	app.RightClick("id:project:" + folder)
	app.ChoosePopup("Initialize Here…")
	app.WaitFor("id:init-dialog", time.Second)
	if s.initDialog.dir != folder {
		t.Fatalf("initDialog.dir = %q, want %q", s.initDialog.dir, folder)
	}
	s.initDialog.open = false
	s.invalidate()

	// Missing folder disables filesystem/git actions but keeps Copy Path enabled.
	folderNode := findProject(s.projectTree, folder)
	folderNode.Missing = true
	s.invalidate()
	app.Settle()
	app.RightClick("id:project:" + folder)
	for _, label := range []string{"Open Folder", "Open in Terminal", "Open in External Editor", "Clone Here…", "Initialize Here…"} {
		it, ok := findPopupItem(app.PopupMenu, label)
		if !ok || !it.Disabled {
			t.Fatalf("missing folder item %q: ok=%v disabled=%v, want disabled", label, ok, it.Disabled)
		}
	}
	if it, ok := findPopupItem(app.PopupMenu, "Copy Path"); !ok || it.Disabled {
		t.Fatalf("Copy Path should stay enabled on missing folder: ok=%v disabled=%v", ok, it.Disabled)
	}
}

func TestSidebarGroupHeaderMenus(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	makeRepoWithRemoteUpdate := func(name string) string {
		t.Helper()
		remote := filepath.Join(tempDir(t), name+"-remote.git")
		testGit(t, "init", "--bare", "-b", "main", remote)
		repo := filepath.Join(root, name)
		testGit(t, "init", "-b", "main", repo)
		testGit(t, "-C", repo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "base")
		testGit(t, "-C", repo, "remote", "add", "origin", remote)
		testGit(t, "-C", repo, "push", "-u", "origin", "main")

		peer := filepath.Join(tempDir(t), name+"-peer")
		testGit(t, "init", "-b", "main", peer)
		testGit(t, "-C", peer, "remote", "add", "origin", remote)
		testGit(t, "-C", peer, "fetch", "origin")
		testGit(t, "-C", peer, "reset", "--hard", "origin/main")
		testGit(t, "-C", peer, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "remote-commit")
		testGit(t, "-C", peer, "push", "origin", "main")
		return repo
	}
	alpha := makeRepoWithRemoteUpdate("alpha")
	beta := makeRepoWithRemoteUpdate("beta")

	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		values:         preferences{ProjectParentDir: root},
		systemLanguage: "en-US",
	}
	app := show(t, s, s.worktreeSidebar)
	s.scanProjects()
	waitFor(t, app, func() bool { return !s.scanning && s.trackingActive == 0 })

	// 1. Pinned group starts empty: Fetch All is disabled and Unpin All is omitted.
	app.RightClick("id:pinned")
	if got, want := popupLabels(app), []string{"New Group…", "Fetch All"}; !slices.Equal(got, want) {
		t.Fatalf("empty Pinned menu = %q, want %q", got, want)
	}
	if it, ok := findPopupItem(app.PopupMenu, "Fetch All"); !ok || !it.Disabled {
		t.Fatalf("empty Pinned Fetch All: ok=%v disabled=%v", ok, it.Disabled)
	}

	// Pin alpha -> Unpin All appears on Pinned header and clears pins.
	app.ClosePopup()
	alphaNode := findProject(s.projectTree, alpha)
	betaNode := findProject(s.projectTree, beta)
	alphaNode.Pinned = true
	s.invalidate()
	app.Settle()
	app.RightClick("id:pinned")
	if got, want := popupLabels(app), []string{"New Group…", "Fetch All", "-", "Unpin All"}; !slices.Equal(got, want) {
		t.Fatalf("non-empty Pinned menu = %q, want %q", got, want)
	}
	if it, ok := findPopupItem(app.PopupMenu, "Fetch All"); !ok || it.Disabled {
		t.Fatalf("non-empty Pinned Fetch All: ok=%v disabled=%v", ok, it.Disabled)
	}
	app.ChoosePopup("Unpin All")
	if alphaNode.Pinned {
		t.Fatal("Unpin All did not unpin alpha")
	}

	// 2. User group: Fetch All fetches every repo in the group and refreshes tracking badges.
	work := s.createGroup("Work")
	alphaNode.Group = work.ID
	betaNode.Group = work.ID
	s.invalidate()
	app.WaitFor("id:group:"+work.ID, time.Second)
	app.RightClick("id:group:" + work.ID)
	wantUserGroup := []string{
		"New Group…", "Fetch All", "-",
		"Rename Group…", "Delete Group",
	}
	if got := popupLabels(app); !slices.Equal(got, wantUserGroup) {
		t.Fatalf("user group menu = %q, want %q", got, wantUserGroup)
	}
	app.ChoosePopup("Fetch All")
	waitFor(t, app, func() bool {
		return s.fetchActive == 0 && s.trackingActive == 0 &&
			s.projectTracking[alpha].Behind == 1 && s.projectTracking[beta].Behind == 1
	})

	// 3. Ungrouped Projects: removing a project surfaces Restore Removed Projects on header menu.
	s.removeProject(alphaNode)
	app.Settle()
	app.RightClick("id:group:" + ungroupedID)
	if got, want := popupLabels(app), []string{"New Group…", "Fetch All", "-", "Restore Removed Projects"}; !slices.Equal(got, want) {
		t.Fatalf("ungrouped menu with hidden project = %q, want %q", got, want)
	}
	app.ChoosePopup("Restore Removed Projects")
	if alphaNode.Removed {
		t.Fatal("Restore Removed Projects did not restore alpha")
	}
}

func TestFetchAndTrackingRootContextReuse(t *testing.T) {
	s := &settings{}

	f1 := s.fetchContext()
	f2 := s.fetchContext()
	if f1 != f2 {
		t.Fatal("fetchContext did not reuse the generation root context")
	}
	s.cancelFetches()
	if f1.Err() == nil {
		t.Fatal("cancelFetches did not cancel fetchContext")
	}
	f3 := s.fetchContext()
	if f3 == f1 || f3.Err() != nil {
		t.Fatal("fetchContext after cancelFetches did not return a fresh active context")
	}

	t1 := s.trackingContext()
	t2 := s.trackingContext()
	if t1 != t2 {
		t.Fatal("trackingContext did not reuse the generation root context")
	}
	s.cancelTracking()
	if t1.Err() == nil {
		t.Fatal("cancelTracking did not cancel trackingContext")
	}
	t3 := s.trackingContext()
	if t3 == t1 || t3.Err() != nil {
		t.Fatal("trackingContext after cancelTracking did not return a fresh active context")
	}
}

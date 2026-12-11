package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
)

func TestParseStatusBranch(t *testing.T) {
	tests := []struct {
		name        string
		output      string
		want        repoTracking
		detached    bool
		unborn      bool
		hasUpstream bool
		hasAB       bool
	}{
		{
			name:        "ahead and behind",
			output:      "# branch.oid abcdef\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +3 -2\x001 .M N...\x00",
			want:        repoTracking{Ahead: 3, Behind: 2},
			hasUpstream: true,
			hasAB:       true,
		},
		{
			name:        "in sync",
			output:      "# branch.oid abcdef\x00# branch.head main\x00# branch.upstream origin/main\x00# branch.ab +0 -0\x00",
			want:        repoTracking{Ahead: 0, Behind: 0},
			hasUpstream: true,
			hasAB:       true,
		},
		{
			name:     "detached",
			output:   "# branch.oid abcdef\x00# branch.head (detached)\x00",
			detached: true,
		},
		{
			name:   "unborn",
			output: "# branch.oid (initial)\x00# branch.head main\x00",
			unborn: true,
		},
		{
			name:   "no upstream",
			output: "# branch.oid abcdef\x00# branch.head feature\x00",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, detached, unborn, hasUpstream, hasAB := parseStatusBranch(tc.output)
			if got != tc.want || detached != tc.detached || unborn != tc.unborn || hasUpstream != tc.hasUpstream || hasAB != tc.hasAB {
				t.Fatalf("parseStatusBranch = (%+v, detached=%v, unborn=%v, upstream=%v, ab=%v), want (%+v, %v, %v, %v, %v)",
					got, detached, unborn, hasUpstream, hasAB, tc.want, tc.detached, tc.unborn, tc.hasUpstream, tc.hasAB)
			}
		})
	}
}

func TestSidebarTrackingBadgesAndRefresh(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	// Create a bare remote outside root so it is not scanned as part of root.
	remote := filepath.Join(tempDir(t), "remote.git")
	testGit(t, "init", "--bare", "-b", "main", remote)

	// Repo 1: tracked against origin/main with 2 ahead and 1 behind.
	tracked := filepath.Join(root, "tracked")
	testGit(t, "init", "-b", "main", tracked)
	testGit(t, "-C", tracked, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "base")
	testGit(t, "-C", tracked, "remote", "add", "origin", remote)
	testGit(t, "-C", tracked, "push", "-u", "origin", "main")

	// Advance remote by 1 commit from a separate peer repo.
	peer := filepath.Join(tempDir(t), "peer")
	testGit(t, "init", "-b", "main", peer)
	testGit(t, "-C", peer, "remote", "add", "origin", remote)
	testGit(t, "-C", peer, "fetch", "origin")
	testGit(t, "-C", peer, "reset", "--hard", "origin/main")
	testGit(t, "-C", peer, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "remote-1")
	testGit(t, "-C", peer, "push", "origin", "main")

	// Fetch in tracked and make 2 local commits -> +2 -1.
	testGit(t, "-C", tracked, "fetch", "origin")
	testGit(t, "-C", tracked, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "local-1")
	testGit(t, "-C", tracked, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "local-2")

	// Repo 2: local branch with no upstream -> falls back to rev-list (--not --remotes) = 2 ahead.
	localOnly := filepath.Join(root, "local-only")
	testGit(t, "init", "-b", "main", localOnly)
	testGit(t, "-C", localOnly, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "c1")
	testGit(t, "-C", localOnly, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "c2")

	// Repo 3: bare repo in root -> skipped.
	bare := filepath.Join(root, "bare.git")
	testGit(t, "init", "--bare", bare)

	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		values:         preferences{ProjectParentDir: root},
		systemLanguage: "en-US",
	}
	app := show(t, s, s.worktreeSidebar)
	s.scanProjects()
	waitFor(t, app, func() bool {
		return !s.scanning && s.trackingActive == 0 && s.projectTracking[tracked].Ahead == 2 && s.projectTracking[tracked].Behind == 1 && s.projectTracking[localOnly].Ahead == 2
	})

	app.WaitFor("id:tracking:"+tracked+" >> text:↑2", time.Second)
	app.WaitFor("id:tracking:"+tracked+" >> text:↓1", time.Second)
	app.WaitFor("id:tracking:"+localOnly+" >> text:↑2", time.Second)
	if app.Exists("id:tracking:" + bare) {
		t.Fatal("bare repo should not show a tracking badge")
	}

	// Verify updating tracking counts does not change sidebarKey (no full tree rebuild).
	keyBefore := s.sidebarKey()
	s.projectTracking[localOnly] = repoTracking{Ahead: 9}
	s.invalidateTracking()
	app.WaitFor("id:tracking:"+localOnly+" >> text:↑9", time.Second)
	if keyAfter := s.sidebarKey(); keyBefore != keyAfter {
		t.Fatal("tracking update changed sidebarKey")
	}

	// Make another commit in localOnly and press the manual Refresh button.
	testGit(t, "-C", localOnly, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "c3")
	app.Press("id:sidebar-refresh")
	waitFor(t, app, func() bool {
		return !s.scanning && s.trackingActive == 0 && s.projectTracking[localOnly].Ahead == 3
	})
	app.WaitFor("id:tracking:"+localOnly+" >> text:↑3", time.Second)

	// Verify active worktree is queried when SelectedWorktrees points to a linked worktree.
	linked := filepath.Join(tempDir(t), "tracked-wt")
	testGit(t, "-C", tracked, "worktree", "add", "-b", "feature", linked, "origin/main")
	testGit(t, "-C", linked, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "wt-1")
	if s.state.SelectedWorktrees == nil {
		s.state.SelectedWorktrees = map[string]string{}
	}
	s.state.SelectedWorktrees[tracked] = linked
	s.refreshSingleProjectTracking(tracked)
	waitFor(t, app, func() bool {
		return s.projectTracking[tracked].Ahead == 1 && s.projectTracking[tracked].Behind == 0
	})
	app.WaitFor("id:tracking:"+tracked+" >> text:↑1", time.Second)
	if app.Exists("id:tracking:" + tracked + " >> text:↓1") {
		t.Fatal("stale behind count remained after switching worktree")
	}
}

func TestProjectEmojiIcon(t *testing.T) {
	root := tempDir(t)
	repo := &projectNode{Path: filepath.Join(root, "repo"), Repository: true}
	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		systemLanguage: "en-US",
		values:         preferences{ProjectParentDir: root},
		projectRoot:    root,
		projectTree:    &projectNode{Path: root, Open: true, Children: []*projectNode{repo}},
	}
	app := show(t, s, s.worktreeSidebar)

	app.RightClick("id:project:" + repo.Path)
	app.ChoosePopup("Icon", "Choose Emoji…")
	app.WaitFor("id:emoji-picker", time.Second)

	// Search for rocket emoji and select via Enter.
	app.Type("id:emoji-picker >> role:textbox", "rocket")
	app.Key("enter")
	waitFor(t, app, func() bool { return !s.emojiDialog.open && repo.Emoji != "" })
	if repo.Icon != "" {
		t.Fatalf("expected file icon cleared, got %q", repo.Icon)
	}
	app.WaitFor("id:project-emoji:"+repo.Path, time.Second)

	// Persisted to state.yaml.
	saved, err := loadSidebarState(s.statePath)
	if err != nil {
		t.Fatal(err)
	}
	if node := findProject(saved.Roots[root], repo.Path); node == nil || node.Emoji != repo.Emoji {
		t.Fatalf("emoji not persisted: %+v", node)
	}

	// Reset Icon is enabled and clears emoji.
	app.RightClick("id:project:" + repo.Path)
	app.ChoosePopup("Icon", "Reset Icon")
	if repo.Emoji != "" || app.Exists("id:project-emoji:"+repo.Path) {
		t.Fatalf("emoji was not reset: %q", repo.Emoji)
	}
}

func TestDragProjectToGroupPinAndUngroup(t *testing.T) {
	alpha := &projectNode{Path: "/projects/alpha", Repository: true}
	beta := &projectNode{Path: "/projects/beta", Repository: true}
	root := &projectNode{Path: "/projects", Children: []*projectNode{alpha, beta}}
	s := &settings{
		projectRoot:    root.Path,
		projectTree:    root,
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		values:         preferences{ProjectParentDir: root.Path},
		systemLanguage: "en-US",
	}
	work := s.createGroup("Work")
	app := show(t, s, s.worktreeSidebar)
	app.WaitFor("id:group:"+work.ID+"-group", time.Second)

	dragRow := func(nodePath, targetGroupID string) {
		t.Helper()
		src := app.Find("id:project:" + nodePath).Bounds()
		target := app.Find("id:" + targetGroupID + "-group").Bounds()
		dy := target.Origin.Y + target.Size.Height/2 - (src.Origin.Y + src.Size.Height/2)
		app.Pan("id:project:"+nodePath, core.Point{Y: dy / 2}, core.Point{Y: dy})
	}

	// Drag alpha from Ungrouped Projects onto Pinned.
	dragRow(alpha.Path, "pinned")
	if !alpha.Pinned {
		t.Fatal("dragging project onto Pinned did not pin it")
	}

	// Drag beta from Ungrouped Projects onto Work group.
	dragRow(beta.Path, "group:"+work.ID)
	if beta.Pinned || beta.Group != work.ID {
		t.Fatalf("dragging project onto Work failed: pinned=%v group=%q", beta.Pinned, beta.Group)
	}

	// Drag alpha from Pinned onto Work group (unpins and moves to Work).
	dragRow(alpha.Path, "group:"+work.ID)
	if alpha.Pinned || alpha.Group != work.ID {
		t.Fatalf("dragging pinned project onto Work failed: pinned=%v group=%q", alpha.Pinned, alpha.Group)
	}

	// Drag beta from Work onto Ungrouped Projects.
	dragRow(beta.Path, "group:"+ungroupedID)
	if beta.Pinned || beta.Group != "" {
		t.Fatalf("dragging grouped project onto Ungrouped failed: pinned=%v group=%q", beta.Pinned, beta.Group)
	}
}

func TestAddExistingRepositoryAndSurvivesRescan(t *testing.T) {
	externalDir, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	externalRepo := filepath.Join(externalDir, "ext-repo")
	testGit(t, "init", externalRepo)
	subDir := filepath.Join(externalRepo, "sub")
	if err := os.MkdirAll(subDir, 0700); err != nil {
		t.Fatal(err)
	}
	notARepo := filepath.Join(externalDir, "plain-folder")
	if err := os.MkdirAll(notARepo, 0700); err != nil {
		t.Fatal(err)
	}

	// Start with NO ProjectParentDir set.
	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		systemLanguage: "en-US",
	}
	picked := notARepo
	s.pickDirectory = func(_ core.PickDirectoriesOptions, done func(string, error)) {
		done(picked, nil)
	}
	app := show(t, s, s.worktreeSidebar)

	// Picking a non-Git directory shows an error toast and adds nothing.
	app.Press("id:sidebar-add")
	app.Press("id:add-existing-repo")
	app.WaitFor("text:Could not add repository", time.Second)
	if len(s.state.AddedProjects) != 0 {
		t.Fatalf("non-repo was added: %+v", s.state.AddedProjects)
	}

	// Picking a subdirectory of a Git repo resolves its toplevel and adds it.
	picked = subDir
	app.Press("id:sidebar-add")
	app.Press("id:add-existing-repo")
	waitFor(t, app, func() bool {
		return len(s.state.AddedProjects) == 1 && s.selectedProject != nil && s.selectedProject.Path == externalRepo
	})
	app.WaitFor("id:project:"+externalRepo, time.Second)

	// Verify persisted to state.yaml.
	saved, err := loadSidebarState(s.statePath)
	if err != nil || len(saved.AddedProjects) != 1 || saved.AddedProjects[0].Path != externalRepo {
		t.Fatalf("added repo not persisted: %+v, err=%v", saved.AddedProjects, err)
	}

	// Set a separate ProjectParentDir and scan; external repo must survive rescan!
	parentDir, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	scannedRepo := filepath.Join(parentDir, "scanned-repo")
	testGit(t, "init", scannedRepo)
	s.values.ProjectParentDir = parentDir
	s.scanProjects()
	waitFor(t, app, func() bool { return !s.scanning && findProject(s.projectTree, scannedRepo) != nil })
	app.WaitFor("id:project:"+scannedRepo, time.Second)
	app.WaitFor("id:project:"+externalRepo, time.Second)

	// Remove manually added repo via context menu and Undo restores it.
	app.RightClick("id:project:" + externalRepo)
	app.ChoosePopup("Remove Project")
	if len(s.state.AddedProjects) != 0 {
		t.Fatalf("added repo was not removed: %+v", s.state.AddedProjects)
	}
	app.WaitFor("text:Project removed", time.Second)
	app.Press("role:button Undo")
	app.WaitFor("id:project:"+externalRepo, time.Second)
	if len(s.state.AddedProjects) != 1 {
		t.Fatalf("undo did not restore added repo: %+v", s.state.AddedProjects)
	}

	// Deleting externalRepo on disk drops it on next rescan.
	waitFor(t, app, func() bool {
		return !s.scanning && s.trackingActive == 0 && !s.overview.Loading && !s.repositoryLoading()
	})
	chmodWritable(externalRepo)
	if err := os.RemoveAll(externalRepo); err != nil {
		t.Fatal(err)
	}
	s.scanProjects()
	waitFor(t, app, func() bool { return !s.scanning })
	if len(s.state.AddedProjects) != 0 {
		t.Fatalf("missing added repo was not pruned: %+v", s.state.AddedProjects)
	}
}

func TestCloneRepoNameAndDialog(t *testing.T) {
	for _, tc := range []struct {
		url  string
		want string
	}{
		{"https://github.com/oneo-me/onegit.git", "onegit"},
		{"https://github.com/oneo-me/onegit/", "onegit"},
		{"git@github.com:oneo-me/onegit.git", "onegit"},
		{"C:/repos/demo.git", "demo"},
		{"", ""},
	} {
		if got := cloneRepoName(tc.url); got != tc.want {
			t.Errorf("cloneRepoName(%q) = %q, want %q", tc.url, got, tc.want)
		}
	}

	sourceDir, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	srcRepo := filepath.Join(sourceDir, "source-repo")
	testGit(t, "init", "-b", "main", srcRepo)
	testGit(t, "-C", srcRepo, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "--allow-empty", "-m", "init")

	destDir, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}

	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		systemLanguage: "en-US",
	}
	s.pickDirectory = func(_ core.PickDirectoriesOptions, done func(string, error)) {
		done(destDir, nil)
	}
	app := show(t, s, s.worktreeSidebar)

	app.Press("id:sidebar-add")
	app.Press("id:add-clone-repo")
	app.WaitFor("id:clone-dialog", time.Second)
	app.Type("id:clone-url", srcRepo)
	app.Press("id:clone-browse")
	app.Type("id:clone-name", "cloned-custom")
	app.Press("id:clone-dialog >> id:confirm")

	expectedTarget := filepath.Join(destDir, "cloned-custom")
	waitFor(t, app, func() bool { return !s.cloneDialog.running && (!s.cloneDialog.open || s.cloneDialog.problem != "") })
	if s.cloneDialog.problem != "" {
		if strings.Contains(s.cloneDialog.problem, "msys") || strings.Contains(s.cloneDialog.problem, "0xC0000022") {
			t.Skipf("git clone blocked by Windows sandbox: %s", s.cloneDialog.problem)
		}
		t.Fatalf("clone failed: %s", s.cloneDialog.problem)
	}
	if s.selectedProject == nil || s.selectedProject.Path != expectedTarget {
		t.Fatalf("cloned repo not selected: %+v", s.selectedProject)
	}
	app.WaitFor("id:project:"+expectedTarget, time.Second)
}

func TestInitializeRepositoryDialog(t *testing.T) {
	baseDir, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	newRepoDir := filepath.Join(baseDir, "fresh-go-app")

	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		systemLanguage: "en-US",
	}
	s.pickDirectory = func(_ core.PickDirectoriesOptions, done func(string, error)) {
		done(newRepoDir, nil)
	}
	app := show(t, s, s.worktreeSidebar)

	app.Press("id:sidebar-add")
	app.Press("id:add-init-repo")
	app.WaitFor("id:init-dialog", time.Second)
	app.Press("id:init-browse")
	// Choose the Go .gitignore template (index 1: None=0, Go=1).
	app.Press("id:init-gitignore")
	app.Press("id:init-gitignore-1")
	app.Press("id:init-dialog >> id:confirm")

	waitFor(t, app, func() bool { return !s.initDialog.running && !s.initDialog.open })
	if s.selectedProject == nil || s.selectedProject.Path != newRepoDir {
		t.Fatalf("initialized repo not selected: %+v", s.selectedProject)
	}
	app.WaitFor("id:project:"+newRepoDir, time.Second)
	if _, err := os.Stat(filepath.Join(newRepoDir, ".git")); err != nil {
		t.Fatalf(".git not created: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(newRepoDir, ".gitignore"))
	if err != nil || !strings.Contains(string(data), "/vendor/") {
		t.Fatalf("Go .gitignore not written: err=%v content=%q", err, string(data))
	}
}

package gitview

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestIgnoreWhitespaceBefore(t *testing.T) {
	t.Parallel()
	before := []byte("alpha\n  beta\ngamma\n  delta  \nomega\n")
	after := []byte("alpha\n    beta\nGAMMA\ndelta\nomega\n")
	got := string(ignoreWhitespaceBefore(before, after))
	want := "alpha\n    beta\ngamma\ndelta\nomega\n"
	if got != want {
		t.Fatalf("ignoreWhitespaceBefore:\ngot:  %q\nwant: %q", got, want)
	}
	// Whitespace-only edits collapse completely.
	wsOnlyBefore := []byte("  a\tb\r\n c \n")
	wsOnlyAfter := []byte("a b\nc\n")
	if got := string(ignoreWhitespaceBefore(wsOnlyBefore, wsOnlyAfter)); got != string(wsOnlyAfter) {
		t.Fatalf("whitespace-only diff not hidden:\ngot:  %q\nwant: %q", got, wsOnlyAfter)
	}
}

func TestFlatChangeTree(t *testing.T) {
	t.Parallel()
	files := []FileChange{
		{Path: "dir/sub/b.txt", Status: 'M', Area: AreaUnstaged},
		{Path: "a.txt", Status: 'A', Area: AreaUnstaged},
		{Path: "src/main.go", Status: 'M', Area: AreaStaged},
	}
	flat := newFlatChangeTree(files)
	unstaged := flat.children(areaKeys[AreaUnstaged])
	if !slices.Equal(unstaged, []string{areaKeys[AreaUnstaged] + "a.txt", areaKeys[AreaUnstaged] + "dir/sub/b.txt"}) {
		t.Fatalf("unstaged flat keys = %v", unstaged)
	}
	if flat.nodes[areaKeys[AreaUnstaged]+"dir/sub/b.txt"].name != "dir/sub/b.txt" {
		t.Fatalf("flat node name = %q", flat.nodes[areaKeys[AreaUnstaged]+"dir/sub/b.txt"].name)
	}
	if len(flat.directories()) != 2 { // Only the two area group nodes exist.
		t.Fatalf("flat directories = %v", flat.directories())
	}

	all := newFlatChangeTree([]FileChange{{Path: "z/y.txt", Status: 'M'}, {Path: "a/b.txt", Status: 'A'}})
	if !slices.Equal(all.roots, []string{"a/b.txt", "z/y.txt"}) {
		t.Fatalf("all flat roots = %v", all.roots)
	}
}

func TestGitStopTrackingGitignorePatchTemplateAndCheckouts(t *testing.T) {
	t.Parallel()
	g := Git{}
	repo := testRepo(t)

	// Checkouts returns platform-clean paths matching filepath.Join.
	wt := filepath.Join(tempDir(t), "wt-sub")
	git(t, repo, "worktree", "add", "-q", "-b", "wt-branch", wt)
	checkouts, err := g.Checkouts(repo)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checkouts {
		if c.Path != filepath.Clean(filepath.FromSlash(c.Path)) {
			t.Fatalf("checkout path not normalized: %q", c.Path)
		}
	}

	// AddToGitignore creates, appends, and deduplicates patterns.
	if err := g.AddToGitignore(repo, "*.log", "build/", "*.log"); err != nil {
		t.Fatal(err)
	}
	if err := g.AddToGitignore(repo, "*.log", "tmp/"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "*.log\nbuild/\ntmp/\n" {
		t.Fatalf(".gitignore = %q", string(data))
	}

	// StopTracking removes tracked file from index while keeping it on disk.
	if err := g.StopTracking(repo, "a.txt"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "a.txt")); err != nil {
		t.Fatalf("a.txt should remain on disk: %v", err)
	}
	tracked, _ := g.Run(repo, "ls-files", "a.txt")
	if tracked != "" {
		t.Fatalf("a.txt should be untracked, got %q", tracked)
	}
	git(t, repo, "add", "a.txt")

	// CheckPatch & ApplyPatch validate and apply a unified diff patch.
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\npatched\n"), 0o644)
	patchData, err := g.output(readTimeout, repo, "diff", "a.txt")
	if err != nil || len(patchData) == 0 {
		t.Fatalf("diff patch = %q, %v", patchData, err)
	}
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\n"), 0o644)
	if err := g.CheckPatch(repo, patchData, false); err != nil {
		t.Fatalf("CheckPatch failed: %v", err)
	}
	if err := g.CheckPatch(repo, []byte("not a valid patch\n"), false); err == nil {
		t.Fatal("expected invalid patch check to fail")
	}
	if err := g.ApplyPatch(repo, patchData, false); err != nil {
		t.Fatalf("ApplyPatch failed: %v", err)
	}
	after, _ := os.ReadFile(filepath.Join(repo, "a.txt"))
	if string(after) != "1\npatched\n" {
		t.Fatalf("after ApplyPatch = %q", string(after))
	}

	// CommitTemplate reads configured commit.template file.
	tmplFile := filepath.Join(repo, ".gitmessage")
	os.WriteFile(tmplFile, []byte("feat: \r\n\r\nBody here\r\n"), 0o644)
	git(t, repo, "config", "commit.template", ".gitmessage")
	tmpl, err := g.CommitTemplate(repo)
	if err != nil {
		t.Fatal(err)
	}
	if tmpl != "feat: \n\nBody here\n" {
		t.Fatalf("CommitTemplate = %q", tmpl)
	}
}

func makeTestPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestDiffViewerControlsAndImageSwipe(t *testing.T) {
	repo := testRepo(t)
	var beforeText strings.Builder
	var afterText strings.Builder
	for i := range 25 {
		switch i {
		case 1:
			beforeText.WriteString("old one\n")
			afterText.WriteString("new one\n")
		case 10:
			beforeText.WriteString("  indented\n")
			afterText.WriteString("    indented\n")
		case 22:
			beforeText.WriteString("old two\n")
			afterText.WriteString("new two\n")
		default:
			beforeText.WriteString("same line\n")
			afterText.WriteString("same line\n")
		}
	}
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte(beforeText.String()), 0o644)
	os.WriteFile(filepath.Join(repo, "pic.png"), makeTestPNG(t, 12, 8, color.RGBA{255, 0, 0, 255}), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "base files")

	os.WriteFile(filepath.Join(repo, "a.txt"), []byte(afterText.String()), 0o644)
	os.WriteFile(filepath.Join(repo, "pic.png"), makeTestPNG(t, 12, 8, color.RGBA{0, 0, 255, 255}), 0o644)

	var saved State
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		OnState:  func(s State) { saved = s },
	})
	v.SetPath(repo)
	wait(func() bool { return v.current.loaded && !v.current.loading && v.current.compared })

	// Toggle Side-by-Side Split vs Inline diff.
	app.WaitFor("id:diff-split", time.Second)
	app.Press("id:diff-split")
	if !v.state.DiffSideBySide || !saved.DiffSideBySide {
		t.Fatalf("expected DiffSideBySide true, got state=%v saved=%v", v.state.DiffSideBySide, saved.DiffSideBySide)
	}
	app.Press("id:diff-inline")
	if v.state.DiffSideBySide {
		t.Fatal("expected DiffSideBySide false after pressing diff-inline")
	}

	// Toggle Ignore Whitespace.
	app.Press("id:diff-ignore-ws")
	if !v.state.DiffIgnoreWhitespace || !saved.DiffIgnoreWhitespace {
		t.Fatal("expected DiffIgnoreWhitespace true")
	}

	// Context lines menu: 6 lines, then Expand Full File.
	app.Press("id:diff-context")
	app.ChoosePopup("6 Lines of Context")
	if v.state.DiffContextLines != 6 || saved.DiffContextLines != 6 {
		t.Fatalf("DiffContextLines = %d, want 6", v.state.DiffContextLines)
	}
	app.Press("id:diff-context")
	app.ChoosePopup("Expand Full File")
	if v.state.DiffContextLines != -1 || saved.DiffContextLines != -1 {
		t.Fatalf("DiffContextLines = %d, want -1", v.state.DiffContextLines)
	}

	// Hunk navigation buttons & keyboard shortcuts.
	app.Press("id:diff-next-hunk")
	app.Press("id:diff-prev-hunk")
	app.Key("mod+down")
	app.Key("mod+up")

	// Select modified PNG image and toggle Swipe mode (ui.ImageCompare).
	v.selectFile(v.current, areaKeys[AreaUnstaged]+"pic.png")
	wait(func() bool { return v.current.preview != nil && !v.current.fileLoading })
	app.WaitFor("id:image-swipe", time.Second)
	app.Press("id:image-swipe")
	if !v.state.ImageDiffSwipe || !saved.ImageDiffSwipe {
		t.Fatal("expected ImageDiffSwipe true")
	}
	app.WaitFor("id:image-compare", time.Second)
	app.Press("id:image-side-by-side")
	if v.state.ImageDiffSwipe {
		t.Fatal("expected ImageDiffSwipe false")
	}
}

func TestTreeFlatToggleGitignoreStopTrackingAndApplyPatch(t *testing.T) {
	repo := testRepo(t)
	os.MkdirAll(filepath.Join(repo, "sub"), 0o755)
	os.WriteFile(filepath.Join(repo, "sub", "tracked.txt"), []byte("hello\n"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "add sub/tracked.txt")

	// Prepare a patch file cleanly targeting a.txt.
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\nfrom-patch\n"), 0o644)
	patchBytes, err := (Git{}).output(readTimeout, repo, "diff", "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\n"), 0o644)

	// Create changes in sub/ + untracked debug.log.
	os.WriteFile(filepath.Join(repo, "sub", "tracked.txt"), []byte("hello\nworld\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "debug.log"), []byte("log line\n"), 0o644)

	var saved State
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		OnState:  func(s State) { saved = s },
		OpenPatchFile: func() (string, []byte, error) {
			return "fix.patch", patchBytes, nil
		},
	})
	v.SetPath(repo)
	wait(func() bool { return v.current.loaded && !v.current.loading && v.repo.loaded })

	// Tree mode shows folder "sub"; toggling to Flat shows "sub/tracked.txt".
	app.WaitFor("id:file-list-mode", time.Second)
	if v.current.tree.nodes[areaKeys[AreaUnstaged]+"sub/"] == nil {
		t.Fatal("expected directory node sub/ in tree mode")
	}
	app.Press("id:file-list-mode")
	if !v.state.FileListFlat || !saved.FileListFlat {
		t.Fatal("expected FileListFlat true")
	}
	if v.current.tree.nodes[areaKeys[AreaUnstaged]+"sub/"] != nil {
		t.Fatal("did not expect directory node sub/ in flat mode")
	}
	if n := v.current.tree.nodes[areaKeys[AreaUnstaged]+"sub/tracked.txt"]; n == nil || n.name != "sub/tracked.txt" {
		t.Fatalf("flat node = %+v", n)
	}

	// Ignore debug.log via file context menu -> Ignore -> Ignore all '*.log' files.
	app.RightClick(fileRow(AreaUnstaged, "debug.log"))
	app.ChoosePopup("Ignore", "Ignore all '*.log' files")
	wait(func() bool { return v.syncingOp() == "" && v.current.loaded && !v.current.loading })
	gi, err := os.ReadFile(filepath.Join(repo, ".gitignore"))
	if err != nil || !strings.Contains(string(gi), "*.log") {
		t.Fatalf(".gitignore = %q, %v", string(gi), err)
	}
	if v.current.tree.nodes[areaKeys[AreaUnstaged]+"debug.log"] != nil {
		t.Fatal("debug.log should disappear after ignoring *.log")
	}

	// Stop tracking sub/tracked.txt via context menu -> Stop Tracking….
	app.RightClick(fileRow(AreaUnstaged, "sub/tracked.txt"))
	app.ChoosePopup("Stop Tracking…")
	app.WaitFor("id:stop-tracking-dialog", time.Second)
	app.Press("id:confirm")
	wait(func() bool {
		return v.syncingOp() == "" && !v.stopTracking.open && v.current.loaded && !v.current.loading
	})
	if _, err := os.Stat(filepath.Join(repo, "sub", "tracked.txt")); err != nil {
		t.Fatalf("sub/tracked.txt must remain on disk: %v", err)
	}
	out, _ := (Git{}).Run(repo, "ls-files", "sub/tracked.txt")
	if out != "" {
		t.Fatalf("sub/tracked.txt should no longer be tracked, got %q", out)
	}

	// Apply Patch dialog via All commits context menu using injectable OpenPatchFile.
	app.RightClick("id:all-commits")
	app.ChoosePopup("Apply Patch…")
	app.WaitFor("id:apply-patch-dialog", time.Second)
	app.Press("id:patch-choose-file")
	wait(func() bool { return v.applyPatch.checked && !v.applyPatch.checking })
	if v.applyPatch.checkErr != "" {
		t.Fatalf("expected clean patch check, got %q", v.applyPatch.checkErr)
	}
	app.WaitFor("text:Patch applies cleanly.", time.Second)
	app.Press("id:confirm")
	wait(func() bool {
		return v.syncingOp() == "" && !v.applyPatch.open && v.current.loaded && !v.current.loading
	})
	gotA, _ := os.ReadFile(filepath.Join(repo, "a.txt"))
	if string(gotA) != "1\nfrom-patch\n" {
		t.Fatalf("a.txt after apply patch = %q", string(gotA))
	}
}

func TestCommitBoxSubjectGuideRecentMessagesTemplateAndShortcut(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0o644)
	git(t, repo, "commit", "-q", "-am", "second commit subject")
	// Configure commit.template.
	tmplFile := filepath.Join(repo, ".gitmessage")
	os.WriteFile(tmplFile, []byte("chore: template line"), 0o644)
	git(t, repo, "config", "commit.template", ".gitmessage")
	// Stage a change so Commit / Commit & Push are ready.
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("3\n"), 0o644)
	git(t, repo, "add", "a.txt")

	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
	})
	v.SetPath(repo)
	wait(func() bool {
		return v.repo.loaded && v.current.loaded && v.messages[repo] == "chore: template line"
	})

	// Subject length guide updates live.
	app.WaitFor("id:commit-subject-count", time.Second)
	longSubject := strings.Repeat("x", 75)
	app.Clear("id:commit-message")
	app.Type("id:commit-message", longSubject+"\nbody")
	app.WaitFor("text:75", time.Second)

	// Recent Commit Messages menu populates commit box.
	app.Press("id:recent-commit-messages")
	app.ChoosePopup("second commit subject")
	if v.messages[repo] != "second commit subject" {
		t.Fatalf("commit message = %q", v.messages[repo])
	}

	// mod+shift+enter commits (and since there is no remote, opens Push dialog).
	app.Clear("id:commit-message")
	app.Type("id:commit-message", "committed via shortcut")
	app.Key("mod+shift+enter")
	wait(func() bool { return v.syncingOp() == "" && v.repo.loaded && len(v.repo.commits) >= 3 })
	if v.repo.commits[0].Subject != "committed via shortcut" {
		t.Fatalf("HEAD subject = %q", v.repo.commits[0].Subject)
	}
}

func gitWithDate(t *testing.T, dir, isoDate string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_AUTHOR_DATE="+isoDate, "GIT_COMMITTER_DATE="+isoDate,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestRefSortHideFilterAndForkShortcuts(t *testing.T) {
	repo := tempDir(t)
	git(t, repo, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("1\n"), 0o644)
	git(t, repo, "add", ".")
	gitWithDate(t, repo, "2024-01-01T10:00:00Z", "commit", "-q", "-m", "root commit")
	gitWithDate(t, repo, "2024-01-01T10:00:00Z", "tag", "-a", "a-old-tag", "-m", "old tag")

	// Branch a-older (older date, alphabetically earlier).
	git(t, repo, "checkout", "-q", "-b", "a-older")
	os.WriteFile(filepath.Join(repo, "older.txt"), []byte("old\n"), 0o644)
	git(t, repo, "add", ".")
	gitWithDate(t, repo, "2024-02-01T10:00:00Z", "commit", "-q", "-m", "older branch commit")

	// Branch z-newer (newer date, alphabetically later) + newer tag.
	git(t, repo, "checkout", "-q", "main")
	git(t, repo, "checkout", "-q", "-b", "z-newer")
	os.WriteFile(filepath.Join(repo, "newer.txt"), []byte("new\n"), 0o644)
	git(t, repo, "add", ".")
	gitWithDate(t, repo, "2025-03-01T10:00:00Z", "commit", "-q", "-m", "newer branch commit")
	gitWithDate(t, repo, "2025-03-01T10:00:00Z", "tag", "-a", "z-new-tag", "-m", "new tag")

	// Create a stash so the Stashes group exists.
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("stashed\n"), 0o644)
	git(t, repo, "stash", "push", "-q", "-m", "my stash")

	var saved State
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		OnState:  func(s State) { saved = s },
	})
	v.SetPath(repo)
	wait(func() bool { return v.repo.loaded && !v.repo.loading && v.current.loaded })

	// Default branch sort is Name A-Z: a-older, main, z-newer.
	branchNames := func() []string {
		var names []string
		for _, n := range v.repo.refTrees.branches {
			names = append(names, n.name)
		}
		return names
	}
	if !slices.Equal(branchNames(), []string{"a-older", "main", "z-newer"}) {
		t.Fatalf("branches by name = %v", branchNames())
	}

	// Switch Branches sort to Latest Commit Date via heading context menu.
	app.RightClick("id:group-branches")
	app.ChoosePopup("Sort by Latest Commit Date")
	if !v.state.BranchSortDate || !saved.BranchSortDate {
		t.Fatal("expected BranchSortDate true")
	}
	if !slices.Equal(branchNames(), []string{"z-newer", "a-older", "main"}) {
		t.Fatalf("branches by date = %v", branchNames())
	}

	// Switch Tags sort to Latest Commit Date via Tags heading menu.
	app.RightClick("id:group-tags")
	app.ChoosePopup("Sort by Latest Commit Date")
	if !v.state.TagSortDate || !saved.TagSortDate {
		t.Fatal("expected TagSortDate true")
	}
	if len(v.repo.refTrees.tags) != 2 || v.repo.refTrees.tags[0].name != "z-new-tag" {
		t.Fatalf("tags by date = %+v", v.repo.refTrees.tags)
	}

	// Hide Tags and Hide Stashes, then unhide via All commits menu.
	app.RightClick("id:group-tags")
	app.ChoosePopup("Hide Tags")
	if !v.tagsHidden() || len(app.Query("id:group-tags")) != 0 {
		t.Fatal("expected Tags group to be hidden")
	}
	app.RightClick("id:group-stashes")
	app.ChoosePopup("Hide Stashes")
	if !v.stashesHidden() || len(app.Query("id:group-stashes")) != 0 {
		t.Fatal("expected Stashes group to be hidden")
	}
	app.RightClick("id:all-commits")
	app.ChoosePopup("Hide Tags")
	app.WaitFor("id:group-tags", time.Second)

	// Filter Graph by Ref: filter to a-older only (2 commits: older branch commit + root commit).
	app.RightClick("id:ref-branches/a-older")
	app.ChoosePopup("Filter Commits by This Ref")
	wait(func() bool { return !v.repo.loading && len(v.repo.commits) == 2 })
	app.WaitFor("id:ref-filter-bar", time.Second)
	for _, c := range v.repo.commits {
		if c.Subject == "newer branch commit" {
			t.Fatal("filtered history should not contain newer branch commit")
		}
	}
	// Clear filter chip restores all 3 commits.
	app.Press("id:clear-ref-filter")
	wait(func() bool { return !v.repo.loading && len(v.repo.commits) == 3 })

	// Fork keyboard shortcuts.
	app.Key("mod+1")
	if v.section != sectionChanges {
		t.Fatalf("mod+1 section = %v, want sectionChanges", v.section)
	}
	// Pressing mod+1 again while on Changes focuses commit input without switching away.
	app.Key("mod+1")
	if v.section != sectionChanges {
		t.Fatalf("second mod+1 section = %v", v.section)
	}
	app.Key("mod+2")
	if v.section != sectionCommits {
		t.Fatalf("mod+2 section = %v, want sectionCommits", v.section)
	}
	// mod+shift+d toggles commit details in History.
	wasOpen := v.history.open
	app.Key("mod+shift+d")
	if v.history.open == wasOpen {
		t.Fatal("mod+shift+d should toggle commit details in history")
	}
	// mod+f opens Quick Find in History.
	app.Key("mod+f")
	if !v.history.finding {
		t.Fatal("mod+f should open history quick find")
	}
	app.Key("escape")
	// mod+0 reveals HEAD.
	v.showCommit(v.repo.commits[len(v.repo.commits)-1].Hash)
	app.Key("mod+0")
	if v.history.selected != v.repo.head {
		t.Fatalf("mod+0 selected = %q, want HEAD %q", v.history.selected, v.repo.head)
	}
	// mod+shift+g opens New Tag dialog.
	app.Key("mod+shift+g")
	if !v.action.open || v.action.op != opTag {
		t.Fatalf("mod+shift+g action = %+v", v.action)
	}
}

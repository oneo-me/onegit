package gitview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSubmodulesParseAndUI(t *testing.T) {
	// Pure parsing tests.
	urls := parseGitmodulesConfig(strings.Join([]string{
		"submodule.libs/foo.path libs/foo",
		"submodule.libs/foo.url https://github.com/acme/foo.git",
		"submodule.ext.path ext",
		"submodule.ext.url git@github.com:acme/ext.git",
	}, "\n"))
	if urls["libs/foo"] != "https://github.com/acme/foo.git" || urls["ext"] != "git@github.com:acme/ext.git" {
		t.Fatalf("urls = %+v", urls)
	}
	subs := parseSubmoduleStatus(strings.Join([]string{
		" 1111111111111111111111111111111111111111 libs/foo (v1.0)",
		"+2222222222222222222222222222222222222222 ext (heads/main)",
		"-3333333333333333333333333333333333333333 uninit",
		"U4444444444444444444444444444444444444444 conflicted",
	}, "\n"), urls)
	if len(subs) != 4 {
		t.Fatalf("subs len = %d", len(subs))
	}
	byPath := map[string]Submodule{}
	for _, s := range subs {
		byPath[s.Path] = s
	}
	if byPath["libs/foo"].State != SubmoduleClean || byPath["libs/foo"].URL != "https://github.com/acme/foo.git" || byPath["libs/foo"].Describe != "v1.0" {
		t.Fatalf("libs/foo = %+v", byPath["libs/foo"])
	}
	if byPath["ext"].State != SubmoduleModified || byPath["uninit"].State != SubmoduleUninitialized || byPath["conflicted"].State != SubmoduleConflict {
		t.Fatalf("states = %+v", byPath)
	}

	// Real temp repo with a local submodule (protocol.file.allow=always only in test).
	baseDir := tempDir(t)
	subSrc := filepath.Join(baseDir, "subsrc")
	os.MkdirAll(subSrc, 0o755)
	git(t, subSrc, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(subSrc, "lib.txt"), []byte("v1\n"), 0o644)
	git(t, subSrc, "add", ".")
	git(t, subSrc, "commit", "-q", "-m", "sub init")

	repo := testRepo(t)
	git(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", subSrc, "libs/sub")
	git(t, repo, "commit", "-q", "-m", "add submodule")

	g := Git{}.withEnv("GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=core.autocrlf", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=protocol.file.allow", "GIT_CONFIG_VALUE_1=always",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")

	got, err := g.Submodules(repo)
	if err != nil || len(got) != 1 || got[0].Path != "libs/sub" || got[0].State != SubmoduleClean {
		t.Fatalf("Submodules = %+v, %v", got, err)
	}

	var openedRepo string
	v, app, wait := startView(t, Options{
		Language:       "en",
		Git:            g,
		OpenRepository: func(p string) { openedRepo = p },
	})
	v.SetPath(repo)
	wait(func() bool { return v.repo.loaded && !v.repo.loading && len(v.repo.submodules) == 1 })

	app.WaitFor("id:group-submodules", time.Second)
	app.WaitFor("id:ref-submodules/libs/sub", time.Second)

	// Context menu Open Submodule invokes OpenRepository callback.
	app.RightClick("id:ref-submodules/libs/sub")
	app.ChoosePopup("Open Submodule")
	if filepath.Clean(openedRepo) != filepath.Clean(filepath.Join(repo, "libs", "sub")) {
		t.Fatalf("openedRepo = %q", openedRepo)
	}

	// Remove Submodule via context menu + confirmation dialog.
	app.RightClick("id:ref-submodules/libs/sub")
	app.ChoosePopup("Remove Submodule…")
	app.WaitFor("id:submodule-remove-dialog", time.Second)
	app.Press("id:submodule-remove-dialog >> id:confirm")
	wait(func() bool { return v.syncingOp() == "" && !v.Loading() && len(v.repo.submodules) == 0 })
}

func TestBisectWorkflowAndBanner(t *testing.T) {
	repo := testRepo(t)
	for _, msg := range []string{"c2", "c3", "c4"} {
		os.WriteFile(filepath.Join(repo, "a.txt"), []byte(msg+"\n"), 0o644)
		git(t, repo, "commit", "-q", "-am", msg)
	}

	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded }
	wait(func() bool { return ready() && len(v.repo.commits) == 4 })

	// Before bisect starts, commit context menu hides Bisect to stay uncluttered.
	app.RightClick(commitRow("c4"))
	if _, ok := popupItem(app.PopupMenu, "Bisect"); ok {
		t.Fatalf("inactive bisect should be hidden from commit menu: %v", menuLabels(app))
	}
	app.ClosePopup()

	// Start Bisect via Repository Tools (⋯) menu on selected commit c4.
	app.Press(commitRow("c4"))
	app.Press("id:toolbar-tools")
	app.ChoosePopup("Start Bisect…")
	wait(func() bool { return ready() && v.repo.operation.Kind == OperationBisect && v.repo.bisect.Active })
	app.WaitFor("id:bisect-banner", time.Second)
	app.WaitFor("id:bisect-good", time.Second)
	app.WaitFor("id:bisect-bad", time.Second)
	app.WaitFor("id:bisect-skip", time.Second)
	app.WaitFor("id:bisect-reset", time.Second)
	app.WaitFor("id:bisect-pill-bad", time.Second)

	// Mark oldest commit "init" as Good via commit menu -> bisect picks middle commit.
	app.RightClick(commitRow("init"))
	app.ChoosePopup("Bisect", "Bisect: Mark as Good")
	wait(func() bool { return ready() && len(v.repo.bisect.Good) == 1 })
	app.WaitFor("id:bisect-pill-good", time.Second)

	// Skip current commit via banner button.
	app.Press("id:bisect-skip")
	wait(ready)

	// Reset bisect via banner button -> banner disappears and operation returns to None.
	app.Press("id:bisect-reset")
	wait(func() bool { return ready() && v.repo.operation.Kind == OperationNone && !v.repo.bisect.Active })
	if len(app.Query("id:bisect-banner")) != 0 {
		t.Fatal("bisect banner should disappear after reset")
	}
}

func TestActivityLogAndDialog(t *testing.T) {
	// Unit test ActivityLog bounding, output capture, cancel, and clear.
	log := NewActivityLog(3)
	cancelled := false
	id1 := log.Start("fetch", "fetch", "/repo", func() { cancelled = true })
	if !log.HasRunning() {
		t.Fatal("expected HasRunning true")
	}
	log.AppendOutput(id1, "$ git fetch\nok\n")
	if !log.Cancel(id1) || !cancelled {
		t.Fatal("expected Cancel to invoke cancel func")
	}
	if log.HasRunning() {
		t.Fatal("expected HasRunning false after cancel")
	}
	for range 4 {
		id := log.Start("push", "push", "/repo", nil)
		log.Finish(id, ActivityOK, "")
	}
	if entries := log.Entries(); len(entries) != 3 {
		t.Fatalf("bounded entries len = %d, want 3", len(entries))
	}
	log.Clear()
	if entries := log.Entries(); len(entries) != 0 {
		t.Fatalf("after Clear len = %d", len(entries))
	}

	// Headless UI test: run a Git write and inspect Activity Manager dialog.
	repo := testRepo(t)
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded }
	wait(ready)

	// Create a branch so a real Git write is recorded in ActivityLog.
	app.RightClick("id:group-branches")
	app.ChoosePopup("New Branch…")
	app.WaitFor("id:ref-action-dialog", time.Second)
	app.Type("id:ref-action-dialog >> role:textbox", "act-branch")
	app.Press("id:ref-action-dialog >> id:confirm")
	wait(func() bool { return ready() && v.tracking.Branch == "act-branch" })

	if entries := v.activity.Entries(); len(entries) == 0 {
		t.Fatal("expected at least 1 activity log entry")
	}
	app.Press("id:toolbar-tools")
	app.ChoosePopup("Activity Log…")
	app.WaitFor("id:activity-dialog", time.Second)
	app.WaitFor("id:activity-output", time.Second)
	app.Press("id:activity-clear")
	if len(v.activity.Entries()) != 0 {
		t.Fatal("expected activity entries cleared")
	}
}

func TestRepoSettingsAndIssueTrackerLinks(t *testing.T) {
	repo := testRepo(t)
	git(t, repo, "remote", "add", "origin", "https://github.com/acme/demo.git")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0o644)
	git(t, repo, "commit", "-q", "-am", "Fix #42 and JIRA-123")

	var saved State
	var openedURL string
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		OnState:  func(s State) { saved = s },
		OpenURL:  func(u string) { openedURL = u },
	})
	v.SetPath(repo)
	ready := func() bool { return !v.Loading() && v.syncingOp() == "" && v.repo.loaded }
	wait(func() bool { return ready() && len(v.repo.commits) == 2 })

	// Open Repository Settings dialog via unified Repository Actions menu.
	app.Press("id:toolbar-tools")
	app.ChoosePopup("Repository Settings…")
	app.WaitFor("id:repo-settings-dialog", time.Second)
	wait(func() bool { return v.repoSettings.open && !v.repoSettings.loading })

	// Set local Git identity and add a custom JIRA issue tracker rule.
	app.Type("id:repo-user-name", "Alice Local")
	app.Type("id:repo-user-email", "alice@local.test")
	app.Type("id:issue-rule-pattern", `JIRA-(\d+)`)
	app.Type("id:issue-rule-url", "https://jira.example.com/browse/JIRA-$1")
	app.Press("id:issue-rule-add")
	if len(v.repoSettings.rules) != 2 {
		t.Fatalf("rules len = %d, want 2 (default GitHub + custom JIRA)", len(v.repoSettings.rules))
	}
	app.Press("id:repo-settings-dialog >> id:confirm")
	wait(func() bool { return !v.repoSettings.open && ready() })

	// Verify local git config persisted.
	cfg, err := (Git{}).LocalUserConfig(repo)
	if err != nil || cfg.LocalName != "Alice Local" || cfg.LocalEmail != "alice@local.test" {
		t.Fatalf("LocalUserConfig = %+v, %v", cfg, err)
	}
	if len(saved.IssueRules[v.pinnedRoot()]) != 2 {
		t.Fatalf("saved IssueRules = %+v", saved.IssueRules)
	}

	// Select commit and verify clickable issue chips in Commit details tab.
	v.showCommit(v.repo.commits[0].Hash)
	v.history.open = true
	v.history.detail = detailMessage
	v.invalidate()
	app.WaitFor("id:issue-link-#42", time.Second)
	app.WaitFor("id:issue-link-JIRA-123", time.Second)
	app.Press("id:issue-link-JIRA-123")
	if openedURL != "https://jira.example.com/browse/JIRA-123" {
		t.Fatalf("openedURL = %q", openedURL)
	}
}

func TestConflictResolverAndExternalTools(t *testing.T) {
	// Pure unit test for ParseConflictBlocks (2-way + diff3) and BuildResolvedText.
	sample := "top\n<<<<<<< HEAD\nours1\n=======\ntheirs1\n>>>>>>> feat\nmid\n<<<<<<< HEAD\nours2\n||||||| base\nbase2\n=======\ntheirs2\n>>>>>>> feat\nend\n"
	blocks := ParseConflictBlocks(sample)
	total, unresolved := ConflictHunkCount(blocks)
	if total != 2 || unresolved != 2 {
		t.Fatalf("counts = %d/%d", total, unresolved)
	}
	for i := range blocks {
		if blocks[i].IsConflict {
			if blocks[i].Ours == "ours1\n" {
				blocks[i].Choice = ChoiceOurs
			} else {
				blocks[i].Choice = ChoiceBoth
			}
		}
	}
	resolved := BuildResolvedText(blocks)
	want := "top\nours1\nmid\nours2\ntheirs2\nend\n"
	if resolved != want {
		t.Fatalf("BuildResolvedText:\ngot:  %q\nwant: %q", resolved, want)
	}

	// Real merge conflict + external diff & merge callback tests.
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("head1\nbaseA\nm1\nm2\nm3\nm4\nbaseB\ntail\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "other.txt"), []byte("orig\n"), 0o644)
	git(t, repo, "add", ".")
	git(t, repo, "commit", "-q", "-m", "base")

	git(t, repo, "checkout", "-q", "-b", "feature")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("head1\ntheirsA\nm1\nm2\nm3\nm4\ntheirsB\ntail\n"), 0o644)
	git(t, repo, "commit", "-q", "-am", "feature change")

	git(t, repo, "checkout", "-q", "main")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("head1\noursA\nm1\nm2\nm3\nm4\noursB\ntail\n"), 0o644)
	git(t, repo, "commit", "-q", "-am", "main change")

	// Start conflicted merge (expected non-zero exit).
	_ = (Git{}).Merge(repo, "feature", IntegrateOptions{})
	// Also modify other.txt to test External Diff Tool button.
	os.WriteFile(filepath.Join(repo, "other.txt"), []byte("changed\n"), 0o644)

	var extDiffLeft, extDiffRight string
	var extMergePath string
	var extMergeBase, extMergeOurs, extMergeTheirs string
	v, app, wait := startView(t, Options{
		Language: "en",
		Git:      Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t"),
		OpenExternalDiff: func(leftName string, left []byte, rightName string, right []byte) {
			extDiffLeft, extDiffRight = string(left), string(right)
		},
		OpenExternalMerge: func(repoPath, relPath string, base, ours, theirs []byte) {
			extMergePath = relPath
			extMergeBase, extMergeOurs, extMergeTheirs = string(base), string(ours), string(theirs)
		},
	})
	v.SetPath(repo)
	wait(func() bool { return v.current.loaded && !v.current.loading && v.repo.loaded })

	// Select other.txt and click Open in External Diff Tool.
	v.selectFile(v.current, areaKeys[AreaUnstaged]+"other.txt")
	wait(func() bool { return v.current.compared && !v.current.fileLoading && v.current.file.Path == "other.txt" })
	app.WaitFor("id:diff-external", time.Second)
	app.Press("id:diff-external")
	if extDiffLeft != "orig\n" || extDiffRight != "changed\n" {
		t.Fatalf("external diff = %q vs %q", extDiffLeft, extDiffRight)
	}

	// Select conflicted a.txt and test External Merge Tool + 3-Way Conflict Resolver dialog.
	v.selectFile(v.current, areaKeys[AreaUnstaged]+"a.txt")
	wait(func() bool { return v.current.text != nil && !v.current.fileLoading && v.current.file.Status == 'U' })
	app.WaitFor("id:external-merge-btn", time.Second)
	app.Press("id:external-merge-btn")
	wait(func() bool { return extMergePath == "a.txt" })
	if !strings.Contains(extMergeBase, "baseA") || !strings.Contains(extMergeOurs, "oursA") || !strings.Contains(extMergeTheirs, "theirsA") {
		t.Fatalf("stages: base=%q ours=%q theirs=%q", extMergeBase, extMergeOurs, extMergeTheirs)
	}

	// Open 3-way conflict resolver dialog, resolve hunk 0 as Ours and hunk 1 as Both, then Save & Stage.
	app.Press("id:resolve-conflicts-btn")
	app.WaitFor("id:conflict-resolver-dialog", time.Second)
	wait(func() bool { return v.conflictResolver.open && !v.conflictResolver.loading })
	app.WaitFor("id:conflict-ours-0", time.Second)
	app.Press("id:conflict-ours-0")
	app.Press("id:conflict-both-1")
	app.Press("id:conflict-resolver-dialog >> id:confirm")
	wait(func() bool {
		return !v.conflictResolver.open && v.syncingOp() == "" && !v.Loading() && v.conflictCount() == 0
	})

	finalData, err := os.ReadFile(filepath.Join(repo, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	wantFinal := "head1\noursA\nm1\nm2\nm3\nm4\noursB\ntheirsB\ntail\n"
	if string(finalData) != wantFinal {
		t.Fatalf("resolved a.txt:\ngot:  %q\nwant: %q", string(finalData), wantFinal)
	}
}

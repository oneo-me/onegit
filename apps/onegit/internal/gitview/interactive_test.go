package gitview

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInteractiveRebaseRewordAndDrop(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0644)
	git(t, repo, "commit", "-q", "-am", "second")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("3\n"), 0644)
	git(t, repo, "commit", "-q", "-am", "third")
	g := Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	base, _ := g.Run(repo, "rev-parse", "HEAD~2")
	commits, err := g.RebaseCommits(repo, base)
	if err != nil || len(commits) != 2 {
		t.Fatalf("commits %d: %v", len(commits), err)
	}
	if err := g.InteractiveRebase(repo, base, []RebaseCommit{
		{Commit: commits[0], Action: RebaseReword, Message: "second reworded"},
		{Commit: commits[1], Action: RebaseDrop},
	}, false); err != nil {
		t.Fatal(err)
	}
	log, _ := g.Run(repo, "log", "--format=%s")
	if log != "second reworded\ninit" {
		t.Fatalf("log %q", log)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "a.txt")); string(got) != "2\n" {
		t.Fatalf("file %q", got)
	}
}

func TestInteractiveRebaseSquash(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0644)
	git(t, repo, "commit", "-q", "-am", "second")
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("3\n"), 0644)
	git(t, repo, "commit", "-q", "-am", "third")
	g := Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	base, _ := g.Run(repo, "rev-parse", "HEAD~2")
	commits, err := g.RebaseCommits(repo, base)
	if err != nil || len(commits) != 2 {
		t.Fatalf("commits %d: %v", len(commits), err)
	}
	if err := g.InteractiveRebase(repo, base, []RebaseCommit{
		{Commit: commits[0], Action: RebasePick},
		{Commit: commits[1], Action: RebaseSquash},
	}, false); err != nil {
		t.Fatal(err)
	}
	log, _ := g.Run(repo, "log", "--format=%s")
	if log != "second\ninit" {
		t.Fatalf("log %q", log)
	}
	if got, _ := os.ReadFile(filepath.Join(repo, "a.txt")); string(got) != "3\n" {
		t.Fatalf("file %q", got)
	}
}

func TestInteractiveRebaseRootAndCustomSquashMessage(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0644)
	git(t, repo, "commit", "-q", "-am", "second")
	g := Git{}.withEnv("GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	commits, err := g.RebaseCommits(repo, rebaseRoot)
	if err != nil || len(commits) != 2 || commits[0].Subject != "init" || commits[1].Subject != "second" {
		t.Fatalf("root commits = %+v, %v", commits, err)
	}
	if err := g.InteractiveRebase(repo, rebaseRoot, []RebaseCommit{
		{Commit: commits[0], Action: RebasePick},
		{Commit: commits[1], Action: RebaseSquash, Message: "combined root"},
	}, false); err != nil {
		t.Fatal(err)
	}
	log, _ := g.Run(repo, "log", "--format=%s")
	if log != "combined root" {
		t.Fatalf("log %q, want %q", log, "combined root")
	}
}

func TestInteractiveRebaseUIReactivityQuickBarMoveAndReset(t *testing.T) {
	repo := testRepo(t)
	os.WriteFile(filepath.Join(repo, "a.txt"), []byte("2\n"), 0644)
	git(t, repo, "commit", "-q", "-am", "second")
	os.WriteFile(filepath.Join(repo, "b.txt"), []byte("3\n"), 0644)
	git(t, repo, "add", "b.txt")
	git(t, repo, "commit", "-q", "-m", "third")

	v, app, wait := startView(t, Options{Language: "en", Git: identity})
	v.SetPath(repo)
	wait(func() bool { return !v.Loading() && len(v.repo.commits) == 3 && v.tracking.Branch == "main" })

	// Quick Action "Squash into Parent…" on "third" opens Interactive Rebase
	// with [second (Pick), third (Squash)] and immediately shows the message editor.
	app.RightClick(commitRow("third"))
	app.ChoosePopup("Interactive Rebase", "Squash into Parent…")
	wait(func() bool { return !v.interactive.loading })
	app.WaitFor("id:interactive-rebase-dialog", time.Second)
	if len(v.interactive.rows) != 2 || v.interactive.rows[0].Commit.Subject != "second" || v.interactive.rows[1].Commit.Subject != "third" {
		t.Fatalf("rows = %+v", v.interactive.rows)
	}
	app.WaitFor("id:rebase-action-0 >> text:Pick", time.Second)
	app.WaitFor("id:rebase-action-1 >> text:Squash", time.Second)
	app.WaitFor("id:rebase-quick-actions", time.Second)
	// Squash immediately displays the commit message editor.
	app.WaitFor("id:reword-message", time.Second)
	// Typing updates the row's subject live.
	app.Clear("id:reword-message")
	app.Type("id:reword-message", "squashed subject")
	app.WaitFor("id:rebase-row-1 >> text:squashed subject", time.Second)

	// Move Up on row 1 immediately reorders rows in the UI and normalizes row 0 away from Squash.
	app.Press("id:move-up-1")
	app.WaitFor("id:rebase-row-0 >> text:third", time.Second)
	app.WaitFor("id:rebase-row-1 >> text:second", time.Second)
	app.WaitFor("id:rebase-action-0 >> text:Pick", time.Second)

	// Quick Action Bar changes row 0 to Reword immediately and opens message editor.
	app.Press("id:rebase-quick-reword")
	app.WaitFor("id:rebase-action-0 >> text:Reword", time.Second)
	app.WaitFor("id:reword-message", time.Second)

	// Reset restores original commit order and sets all rows back to Pick immediately.
	app.Press("id:rebase-reset")
	app.WaitFor("id:rebase-row-0 >> text:second", time.Second)
	app.WaitFor("id:rebase-row-1 >> text:third", time.Second)
	app.WaitFor("id:rebase-action-0 >> text:Pick", time.Second)
	app.WaitFor("id:rebase-action-1 >> text:Pick", time.Second)
	if len(app.Query("id:reword-message")) != 0 {
		t.Fatal("message editor should hide after Reset returns rows to Pick")
	}
	app.Press("id:interactive-rebase-dialog >> id:cancel")
}

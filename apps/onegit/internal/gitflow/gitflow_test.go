package gitflow

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// chmodWritable ensures read-only .git/objects files on Windows can be removed
// cleanly by t.TempDir.
func chmodWritable(t *testing.T, root string) {
	t.Helper()
	t.Cleanup(func() {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			_ = os.Chmod(path, 0o700)
			return nil
		})
	})
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	hideConsole(cmd)
	cmd.Env = cleanGitEnv(nil)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func writeAndCommit(t *testing.T, dir, file, content, msg string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", file, err)
	}
	runTestGit(t, dir, "add", file)
	runTestGit(t, dir, "commit", "-m", msg)
}

func initTestRepo(t *testing.T, defaultBranch string) string {
	t.Helper()
	dir := t.TempDir()
	chmodWritable(t, dir)
	runTestGit(t, dir, "init", "-b", defaultBranch)
	runTestGit(t, dir, "config", "user.name", "Test User")
	runTestGit(t, dir, "config", "user.email", "test@example.com")
	writeAndCommit(t, dir, "README.md", "# Demo\n", "initial commit")
	return dir
}

func currentBranch(t *testing.T, dir string) string {
	t.Helper()
	return runTestGit(t, dir, "symbolic-ref", "--short", "HEAD")
}

func TestStatusAndInit(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t, "main")

	// Uninitialized repo returns ok=false with nil error.
	if _, ok, err := Status(ctx, repo); err != nil || ok {
		t.Fatalf("Status before Init = (ok=%v, err=%v), want (false, nil)", ok, err)
	}

	// DefaultConfig detects "main".
	def := DefaultConfig(ctx, repo)
	if def.Master != "main" || def.Develop != "develop" || def.FeaturePrefix != "feature/" {
		t.Fatalf("unexpected DefaultConfig: %+v", def)
	}

	// Dirty tracked file must survive Init untouched.
	dirtyPath := filepath.Join(repo, "README.md")
	if err := os.WriteFile(dirtyPath, []byte("# Uncommitted Edit\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}

	wantCfg := Config{
		Master:           "main",
		Develop:          "develop",
		FeaturePrefix:    "feature/",
		ReleasePrefix:    "release/",
		HotfixPrefix:     "hotfix/",
		VersionTagPrefix: "v",
	}
	if err := Init(ctx, repo, wantCfg); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	gotCfg, ok, err := Status(ctx, repo)
	if err != nil || !ok {
		t.Fatalf("Status after Init = (ok=%v, err=%v), want (true, nil)", ok, err)
	}
	if gotCfg != wantCfg {
		t.Fatalf("Status config = %+v, want %+v", gotCfg, wantCfg)
	}
	if !branchExists(ctx, repo, "develop") {
		t.Fatalf("expected develop branch to exist after Init")
	}
	// Working tree edit must remain intact on main.
	data, err := os.ReadFile(dirtyPath)
	if err != nil || string(data) != "# Uncommitted Edit\n" {
		t.Fatalf("Init modified dirty file: %q, err=%v", string(data), err)
	}

	// Separate repo using "master" is detected by DefaultConfig.
	masterRepo := initTestRepo(t, "master")
	if got := DefaultConfig(ctx, masterRepo).Master; got != "master" {
		t.Fatalf("DefaultConfig on master repo = %q, want master", got)
	}
}

func TestFeatureStartAndFinishNoFF(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t, "main")
	cfg := DefaultConfig(ctx, repo)
	if err := Init(ctx, repo, cfg); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	if err := StartFeature(ctx, repo, cfg, "login"); err != nil {
		t.Fatalf("StartFeature error: %v", err)
	}
	if got := currentBranch(t, repo); got != "feature/login" {
		t.Fatalf("current branch = %q, want feature/login", got)
	}

	// Duplicate branch and invalid name are rejected.
	if err := StartFeature(ctx, repo, cfg, "login"); !errors.Is(err, ErrBranchExists) {
		t.Errorf("duplicate StartFeature err = %v, want ErrBranchExists", err)
	}
	if err := StartFeature(ctx, repo, cfg, "bad name"); !errors.Is(err, ErrInvalidName) {
		t.Errorf("invalid name StartFeature err = %v, want ErrInvalidName", err)
	}

	writeAndCommit(t, repo, "login.go", "package login\n", "add login")

	err := FinishFeature(ctx, repo, cfg, "login", FinishOptions{
		NoFastForward: true,
		DeleteBranch:  true,
	})
	if err != nil {
		t.Fatalf("FinishFeature error: %v", err)
	}
	if got := currentBranch(t, repo); got != "develop" {
		t.Fatalf("current branch after FinishFeature = %q, want develop", got)
	}
	if branchExists(ctx, repo, "feature/login") {
		t.Fatalf("expected feature/login to be deleted")
	}
	// --no-ff produces a merge commit with 2 parents.
	parents := strings.Fields(runTestGit(t, repo, "rev-list", "--parents", "-n", "1", "develop"))
	if len(parents) != 3 { // commit + 2 parents
		t.Fatalf("expected 2-parent merge commit on develop, got %v", parents)
	}
}

func TestFeatureFinishRebase(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t, "main")
	cfg := DefaultConfig(ctx, repo)
	if err := Init(ctx, repo, cfg); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	if err := StartFeature(ctx, repo, cfg, "search"); err != nil {
		t.Fatalf("StartFeature error: %v", err)
	}
	writeAndCommit(t, repo, "search.go", "package search\n", "add search")

	// Advance develop with a non-conflicting commit.
	runTestGit(t, repo, "checkout", "develop")
	writeAndCommit(t, repo, "other.go", "package other\n", "develop progress")

	err := FinishFeature(ctx, repo, cfg, "feature/search", FinishOptions{
		Rebase:        true,
		NoFastForward: false,
		DeleteBranch:  true,
	})
	if err != nil {
		t.Fatalf("FinishFeature(rebase) error: %v", err)
	}
	if got := currentBranch(t, repo); got != "develop" {
		t.Fatalf("current branch = %q, want develop", got)
	}
	if branchExists(ctx, repo, "feature/search") {
		t.Fatalf("expected feature/search to be deleted")
	}
	// Linear fast-forward after rebase -> 1 parent (commit + 1 parent = 2 hashes).
	parents := strings.Fields(runTestGit(t, repo, "rev-list", "--parents", "-n", "1", "develop"))
	if len(parents) != 2 {
		t.Fatalf("expected linear fast-forward commit on develop, got %v", parents)
	}
	if _, err := os.Stat(filepath.Join(repo, "search.go")); err != nil {
		t.Fatalf("expected search.go on develop: %v", err)
	}
}

func TestReleaseStartAndFinish(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t, "main")
	cfg := DefaultConfig(ctx, repo)
	cfg.VersionTagPrefix = "v"
	if err := Init(ctx, repo, cfg); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	runTestGit(t, repo, "checkout", "develop")
	writeAndCommit(t, repo, "app.go", "package app\n", "develop feature")

	if err := StartRelease(ctx, repo, cfg, "1.2.0"); err != nil {
		t.Fatalf("StartRelease error: %v", err)
	}
	if got := currentBranch(t, repo); got != "release/1.2.0" {
		t.Fatalf("current branch = %q, want release/1.2.0", got)
	}
	writeAndCommit(t, repo, "VERSION", "1.2.0\n", "bump version 1.2.0")

	err := FinishRelease(ctx, repo, cfg, "1.2.0", FinishOptions{
		NoFastForward:   true,
		BackMergeMaster: true,
		DeleteBranch:    true,
		TagMessage:      "Release v1.2.0",
	})
	if err != nil {
		t.Fatalf("FinishRelease error: %v", err)
	}
	if got := currentBranch(t, repo); got != "develop" {
		t.Fatalf("current branch after FinishRelease = %q, want develop", got)
	}
	if branchExists(ctx, repo, "release/1.2.0") {
		t.Fatalf("expected release/1.2.0 to be deleted")
	}

	// Verify annotated tag points to main with requested message.
	tagCommit := runTestGit(t, repo, "rev-list", "-n", "1", "v1.2.0")
	mainCommit := runTestGit(t, repo, "rev-parse", "main")
	if tagCommit != mainCommit {
		t.Fatalf("tag v1.2.0 points to %s, want main (%s)", tagCommit, mainCommit)
	}
	tagMsg := runTestGit(t, repo, "tag", "-l", "--format=%(contents)", "v1.2.0")
	if tagMsg != "Release v1.2.0" {
		t.Fatalf("tag message = %q, want %q", tagMsg, "Release v1.2.0")
	}

	// BackMergeMaster ensures main is an ancestor of develop.
	if !isAncestor(ctx, repo, "main", "develop") {
		t.Fatalf("expected main to be back-merged into develop")
	}
	if _, err := os.Stat(filepath.Join(repo, "VERSION")); err != nil {
		t.Fatalf("expected VERSION file on develop: %v", err)
	}
}

func TestHotfixStartAndFinish(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t, "main")
	cfg := DefaultConfig(ctx, repo)
	cfg.VersionTagPrefix = "v"
	if err := Init(ctx, repo, cfg); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	// Advance develop so hotfix clearly branches from main rather than develop.
	runTestGit(t, repo, "checkout", "develop")
	writeAndCommit(t, repo, "next.go", "package next\n", "next release work")

	if err := StartHotfix(ctx, repo, cfg, "1.0.1"); err != nil {
		t.Fatalf("StartHotfix error: %v", err)
	}
	if got := currentBranch(t, repo); got != "hotfix/1.0.1" {
		t.Fatalf("current branch = %q, want hotfix/1.0.1", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "next.go")); !os.IsNotExist(err) {
		t.Fatalf("hotfix should branch from main, not develop")
	}

	writeAndCommit(t, repo, "fix.go", "package fix\n", "urgent security fix")

	err := FinishHotfix(ctx, repo, cfg, "1.0.1", FinishOptions{
		NoFastForward:   true,
		BackMergeMaster: false,
		DeleteBranch:    true,
	})
	if err != nil {
		t.Fatalf("FinishHotfix error: %v", err)
	}
	if branchExists(ctx, repo, "hotfix/1.0.1") {
		t.Fatalf("expected hotfix/1.0.1 to be deleted")
	}
	if tag := runTestGit(t, repo, "tag", "-l", "v1.0.1"); tag != "v1.0.1" {
		t.Fatalf("expected tag v1.0.1, got %q", tag)
	}
	// Both main and develop must have fix.go.
	if _, err := os.Stat(filepath.Join(repo, "fix.go")); err != nil {
		t.Fatalf("expected fix.go back-merged into develop: %v", err)
	}
	if out := runTestGit(t, repo, "show", "main:fix.go"); out != "package fix" {
		t.Fatalf("main:fix.go = %q, want package fix", out)
	}
}

func TestDirtyWorkingTreeSafetyAndConflict(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t, "main")
	cfg := DefaultConfig(ctx, repo)
	if err := Init(ctx, repo, cfg); err != nil {
		t.Fatalf("Init error: %v", err)
	}

	// Dirty tracked file blocks StartFeature without modifying user work.
	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("# WIP\n"), 0o644); err != nil {
		t.Fatalf("write dirty file: %v", err)
	}
	if err := StartFeature(ctx, repo, cfg, "blocked"); !errors.Is(err, ErrDirtyWorkingTree) {
		t.Fatalf("StartFeature on dirty tree err = %v, want ErrDirtyWorkingTree", err)
	}
	data, _ := os.ReadFile(readme)
	if string(data) != "# WIP\n" {
		t.Fatalf("dirty file was altered: %q", string(data))
	}

	// Restore clean tree and test conflict reporting on FinishFeature.
	runTestGit(t, repo, "checkout", "--", "README.md")
	if err := StartFeature(ctx, repo, cfg, "clash"); err != nil {
		t.Fatalf("StartFeature error: %v", err)
	}
	writeAndCommit(t, repo, "README.md", "# Feature version\n", "feature edit")

	runTestGit(t, repo, "checkout", "develop")
	writeAndCommit(t, repo, "README.md", "# Develop version\n", "develop edit")

	err := FinishFeature(ctx, repo, cfg, "clash", FinishOptions{DeleteBranch: true})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("FinishFeature conflict err = %v, want ErrConflict", err)
	}
	// Feature branch must NOT be deleted when merge fails with conflict.
	if !branchExists(ctx, repo, "feature/clash") {
		t.Fatalf("feature/clash was deleted despite merge conflict")
	}
}

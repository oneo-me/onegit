package gitlfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type recordedCall struct {
	dir  string
	args []string
}

func TestAvailable(t *testing.T) {
	okClient := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			if dir != "" || !slices.Equal(args, []string{"lfs", "version"}) {
				t.Fatalf("unexpected args: dir=%q args=%v", dir, args)
			}
			return []byte("git-lfs/3.5.1 (GitHub; windows amd64; go 1.21.7)\n"), nil, nil
		}),
	}
	ver, ok := okClient.Available(context.Background())
	if !ok || !strings.HasPrefix(ver, "git-lfs/3.5.1") {
		t.Fatalf("Available = (%q, %v), want git-lfs/3.5.1 true", ver, ok)
	}

	missingClient := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			return nil, []byte("git: 'lfs' is not a git command."), errors.New("exit status 1")
		}),
	}
	if ver, ok := missingClient.Available(context.Background()); ok || ver != "" {
		t.Fatalf("expected unavailable, got (%q, %v)", ver, ok)
	}
}

func TestRepoUsesLFS(t *testing.T) {
	// Empty repo has no LFS markers.
	emptyRepo := t.TempDir()
	if RepoUsesLFS(emptyRepo) {
		t.Fatal("empty repo reported as using LFS")
	}
	if RepoUsesLFS("") {
		t.Fatal("empty path reported as using LFS")
	}

	// Commented or non-LFS .gitattributes should not trigger false positives.
	nonLFSRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(nonLFSRepo, ".gitattributes"), []byte("# *.psd filter=lfs\n*.txt text=auto\nfilter=lfs.txt text\n"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if RepoUsesLFS(nonLFSRepo) {
		t.Fatal("commented/non-LFS .gitattributes triggered false positive")
	}

	// Repo with .gitattributes filter=lfs.
	attrRepo := t.TempDir()
	if err := os.WriteFile(filepath.Join(attrRepo, ".gitattributes"), []byte("*.psd filter=lfs diff=lfs merge=lfs -text\n"), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if !RepoUsesLFS(attrRepo) {
		t.Fatal("expected RepoUsesLFS=true for .gitattributes with filter=lfs")
	}

	// Repo with .git/lfs directory.
	dirRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dirRepo, ".git", "lfs"), 0o700); err != nil {
		t.Fatalf("MkdirAll failed: %v", err)
	}
	if !RepoUsesLFS(dirRepo) {
		t.Fatal("expected RepoUsesLFS=true for .git/lfs directory")
	}

	// Linked worktree pointing to a common gitdir containing lfs/.
	root := t.TempDir()
	commonGit := filepath.Join(root, "main-repo", ".git")
	wtGitDir := filepath.Join(commonGit, "worktrees", "wt1")
	wtPath := filepath.Join(root, "wt1")
	if err := os.MkdirAll(filepath.Join(commonGit, "lfs"), 0o700); err != nil {
		t.Fatalf("MkdirAll common lfs failed: %v", err)
	}
	if err := os.MkdirAll(wtGitDir, 0o700); err != nil {
		t.Fatalf("MkdirAll wtGitDir failed: %v", err)
	}
	if err := os.MkdirAll(wtPath, 0o700); err != nil {
		t.Fatalf("MkdirAll wtPath failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtGitDir, "commondir"), []byte("../..\n"), 0o600); err != nil {
		t.Fatalf("WriteFile commondir failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wtPath, ".git"), []byte("gitdir: "+wtGitDir+"\n"), 0o600); err != nil {
		t.Fatalf("WriteFile .git failed: %v", err)
	}
	if !RepoUsesLFS(wtPath) {
		t.Fatal("expected RepoUsesLFS=true for linked worktree whose common gitdir has lfs/")
	}
}

func TestTrackedPatternsAndTrackUntrack(t *testing.T) {
	var calls []recordedCall
	client := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, recordedCall{dir: dir, args: slices.Clone(args)})
			if slices.Equal(args, []string{"lfs", "track"}) {
				out := "Listing tracked patterns\n" +
					"    *.psd (.gitattributes)\n" +
					"    assets/my sprites/*.png (assets/.gitattributes)\n" +
					"Listing excluded patterns\n" +
					"    *.tmp (.gitattributes)\n"
				return []byte(out), nil, nil
			}
			return nil, nil, nil
		}),
	}

	patterns, err := client.TrackedPatterns(context.Background(), "/repo")
	if err != nil {
		t.Fatalf("TrackedPatterns failed: %v", err)
	}
	want := []string{"*.psd", "assets/my sprites/*.png"}
	if !slices.Equal(patterns, want) {
		t.Fatalf("TrackedPatterns = %#v, want %#v", patterns, want)
	}

	if err := client.Track(context.Background(), "/repo", "*.zip"); err != nil {
		t.Fatalf("Track failed: %v", err)
	}
	if err := client.Untrack(context.Background(), "/repo", "*.zip"); err != nil {
		t.Fatalf("Untrack failed: %v", err)
	}
	if !slices.Equal(calls[1].args, []string{"lfs", "track", "--", "*.zip"}) {
		t.Fatalf("Track args = %v", calls[1].args)
	}
	if !slices.Equal(calls[2].args, []string{"lfs", "untrack", "--", "*.zip"}) {
		t.Fatalf("Untrack args = %v", calls[2].args)
	}

	if err := client.Track(context.Background(), "/repo", "   "); !errors.Is(err, ErrEmptyPattern) {
		t.Errorf("expected ErrEmptyPattern, got %v", err)
	}
	if err := client.Untrack(context.Background(), "", "*.zip"); !errors.Is(err, ErrEmptyRepoPath) {
		t.Errorf("expected ErrEmptyRepoPath, got %v", err)
	}
}

func TestStatusAndWorkingStatusParsing(t *testing.T) {
	client := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			if slices.Equal(args, []string{"lfs", "ls-files", "-l", "-s"}) {
				out := "4d7a214614ab2935c943f9e0ff69d22eadbb8f32b1258daaa5e2ca24d17e2393 * assets/hero image.png (2.5 MB)\n" +
					"9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08 - models/scene.fbx (512 B)\n" +
					"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa * docs/spec (v2).pdf (1.0 KiB)\n"
				return []byte(out), nil, nil
			}
			if slices.Equal(args, []string{"lfs", "status", "--json"}) {
				return []byte(`{"files":{"assets/hero image.png":{"status":"modified"}}}`), nil, nil
			}
			return nil, nil, errors.New("unexpected command")
		}),
	}

	res, err := client.Status(context.Background(), "/repo")
	if err != nil {
		t.Fatalf("Status failed: %v", err)
	}
	if len(res.Files) != 3 {
		t.Fatalf("Status returned %d files, want 3: %+v", len(res.Files), res.Files)
	}
	if res.Files[0].Path != "assets/hero image.png" || !res.Files[0].Downloaded || res.Files[0].Size != 2500000 || !strings.HasPrefix(res.Files[0].OID, "4d7a2146") {
		t.Errorf("file 0 mismatch: %+v", res.Files[0])
	}
	if res.Files[1].Path != "models/scene.fbx" || res.Files[1].Downloaded || res.Files[1].Size != 512 {
		t.Errorf("file 1 mismatch: %+v", res.Files[1])
	}
	if res.Files[2].Path != "docs/spec (v2).pdf" || !res.Files[2].Downloaded || res.Files[2].Size != 1024 {
		t.Errorf("file 2 mismatch: %+v", res.Files[2])
	}

	ws, err := client.WorkingStatus(context.Background(), "/repo")
	if err != nil {
		t.Fatalf("WorkingStatus failed: %v", err)
	}
	if ws["assets/hero image.png"] != "modified" {
		t.Fatalf("WorkingStatus = %+v", ws)
	}
}

func TestLocksAndLockOperations(t *testing.T) {
	var calls []recordedCall
	client := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, recordedCall{dir: dir, args: slices.Clone(args)})
			if slices.Equal(args, []string{"lfs", "locks", "--json"}) {
				return []byte(`[
					{"id":"101","path":"assets/logo.psd","owner":{"name":"Alice"},"locked_at":"2026-04-01T12:30:00Z"},
					{"id":"102","path":"bin/app.pak","owner":{"name":"Bob"},"locked_at":"2026-04-02T08:15:30Z"}
				]`), nil, nil
			}
			return nil, nil, nil
		}),
	}

	locks, err := client.Locks(context.Background(), "/repo")
	if err != nil {
		t.Fatalf("Locks failed: %v", err)
	}
	if len(locks) != 2 {
		t.Fatalf("Locks returned %d items, want 2", len(locks))
	}
	if locks[0].ID != "101" || locks[0].Path != "assets/logo.psd" || locks[0].Owner != "Alice" || locks[0].LockedAt.UTC() != time.Date(2026, 4, 1, 12, 30, 0, 0, time.UTC) {
		t.Fatalf("lock 0 mismatch: %+v", locks[0])
	}

	// Verify {ours, theirs} JSON object variant as well.
	verifiedLocks, err := ParseLocksJSON([]byte(`{"ours":[{"id":"1","path":"a.bin","owner":{"name":"Me"}}],"theirs":[{"id":"2","path":"b.bin","owner":{"name":"Other"}}]}`))
	if err != nil || len(verifiedLocks) != 2 {
		t.Fatalf("ParseLocksJSON verified variant = (%+v, %v)", verifiedLocks, err)
	}

	if err := client.LockFile(context.Background(), "/repo", "assets/logo.psd"); err != nil {
		t.Fatalf("LockFile failed: %v", err)
	}
	if err := client.UnlockFile(context.Background(), "/repo", "assets/logo.psd", false); err != nil {
		t.Fatalf("UnlockFile failed: %v", err)
	}
	if err := client.UnlockFile(context.Background(), "/repo", "assets/logo.psd", true); err != nil {
		t.Fatalf("UnlockFile(force) failed: %v", err)
	}

	if !slices.Equal(calls[1].args, []string{"lfs", "lock", "--", "assets/logo.psd"}) {
		t.Errorf("LockFile args = %v", calls[1].args)
	}
	if !slices.Equal(calls[2].args, []string{"lfs", "unlock", "--", "assets/logo.psd"}) {
		t.Errorf("UnlockFile args = %v", calls[2].args)
	}
	if !slices.Equal(calls[3].args, []string{"lfs", "unlock", "--force", "--", "assets/logo.psd"}) {
		t.Errorf("UnlockFile(force) args = %v", calls[3].args)
	}

	if err := client.LockFile(context.Background(), "/repo", ""); !errors.Is(err, ErrEmptyFilePath) {
		t.Errorf("expected ErrEmptyFilePath, got %v", err)
	}
}

func TestSyncCommandsErrorsAndCleanEnv(t *testing.T) {
	var calls []recordedCall
	client := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, recordedCall{dir: dir, args: slices.Clone(args)})
			return nil, nil, nil
		}),
	}

	if err := client.Pull(context.Background(), "/repo"); err != nil {
		t.Fatalf("Pull failed: %v", err)
	}
	if err := client.Fetch(context.Background(), "/repo"); err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if err := client.Prune(context.Background(), "/repo"); err != nil {
		t.Fatalf("Prune failed: %v", err)
	}

	wantCalls := [][]string{
		{"lfs", "pull"},
		{"lfs", "fetch"},
		{"lfs", "prune"},
	}
	for i, want := range wantCalls {
		if calls[i].dir != "/repo" || !slices.Equal(calls[i].args, want) {
			t.Errorf("call %d = (%q, %v), want (/repo, %v)", i, calls[i].dir, calls[i].args, want)
		}
	}

	// Missing git-lfs maps to ErrUnavailable.
	unavailClient := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			return nil, []byte("git: 'lfs' is not a git command. See 'git --help'."), errors.New("exit status 1")
		}),
	}
	if err := unavailClient.Pull(context.Background(), "/repo"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable, got %v", err)
	}

	// Non-LFS error preserves stderr message.
	errClient := Client{
		Runner: RunnerFunc(func(ctx context.Context, dir string, args ...string) ([]byte, []byte, error) {
			return nil, []byte("batch response: authentication required\n"), errors.New("exit status 2")
		}),
	}
	if err := errClient.Fetch(context.Background(), "/repo"); err == nil || !strings.Contains(err.Error(), "authentication required") {
		t.Fatalf("expected stderr in error, got %v", err)
	}

	// cleanGitEnv strips inherited GIT_* and adds non-interactive flags.
	env := cleanGitEnv([]string{"PATH=/usr/bin", "GIT_DIR=/bad", "git_work_tree=/bad", "HOME=/home/u"})
	for _, entry := range env {
		if strings.HasPrefix(entry, "GIT_DIR=") || strings.HasPrefix(strings.ToLower(entry), "git_work_tree=") {
			t.Errorf("cleanGitEnv leaked %q", entry)
		}
	}
	if !slices.Contains(env, "GIT_TERMINAL_PROMPT=0") || !slices.Contains(env, "GIT_OPTIONAL_LOCKS=0") {
		t.Errorf("cleanGitEnv missing non-interactive Git vars: %v", env)
	}
}

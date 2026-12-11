package gitstats

import (
	"context"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// chmodWritable ensures read-only files (such as .git/objects pack/loose files
// on Windows) are writable before t.TempDir removes the directory.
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

func TestParseLogEmpty(t *testing.T) {
	stats, err := ParseLog(nil)
	if err != nil {
		t.Fatalf("ParseLog(nil) error: %v", err)
	}
	if stats.TotalCommits != 0 || stats.TotalAuthors != 0 || len(stats.Authors) != 0 || len(stats.ByMonth) != 0 {
		t.Fatalf("expected zero stats, got %+v", stats)
	}
}

func TestParseLogAggregation(t *testing.T) {
	// Git log outputs newest commits first.
	// 2026-03-01 is Sunday (0), 2026-02-16 is Monday (1), 2026-01-15 is Thursday (4).
	raw := strings.Join([]string{
		"Alice New\x1falice@example.com\x1f2026-03-01T14:15:00+08:00\x1e",
		"Bob\x1fbob@example.com\x1f2026-02-16T09:00:00Z\x1e",
		"Alice Old\x1fALICE@EXAMPLE.COM\x1f2026-02-16T22:30:00-05:00\x1e",
		"Alice\x1falice@example.com\x1f2026-01-15T09:45:00+00:00\x1e",
		"NoEmail\x1f\x1f2026-01-15T09:00:00+00:00\x1e",
	}, "\n")

	stats, err := ParseLog([]byte(raw))
	if err != nil {
		t.Fatalf("ParseLog error: %v", err)
	}
	if stats.TotalCommits != 5 {
		t.Fatalf("TotalCommits = %d, want 5", stats.TotalCommits)
	}
	if stats.TotalAuthors != 3 {
		t.Fatalf("TotalAuthors = %d, want 3", stats.TotalAuthors)
	}

	wantFirst, _ := time.Parse(time.RFC3339, "2026-01-15T09:00:00+00:00")
	wantLast, _ := time.Parse(time.RFC3339, "2026-03-01T14:15:00+08:00")
	if !stats.FirstCommit.Equal(wantFirst) {
		t.Errorf("FirstCommit = %v, want %v", stats.FirstCommit, wantFirst)
	}
	if !stats.LastCommit.Equal(wantLast) {
		t.Errorf("LastCommit = %v, want %v", stats.LastCommit, wantLast)
	}

	// Authors sorted by Commits desc, then Name asc.
	if len(stats.Authors) != 3 {
		t.Fatalf("len(Authors) = %d, want 3", len(stats.Authors))
	}
	if stats.Authors[0].Name != "Alice New" || stats.Authors[0].Commits != 3 || math.Abs(stats.Authors[0].Percentage-60.0) > 1e-6 {
		t.Errorf("Authors[0] = %+v", stats.Authors[0])
	}
	if stats.Authors[1].Name != "Bob" || stats.Authors[1].Commits != 1 || math.Abs(stats.Authors[1].Percentage-20.0) > 1e-6 {
		t.Errorf("Authors[1] = %+v", stats.Authors[1])
	}
	if stats.Authors[2].Name != "NoEmail" || stats.Authors[2].Commits != 1 || math.Abs(stats.Authors[2].Percentage-20.0) > 1e-6 {
		t.Errorf("Authors[2] = %+v", stats.Authors[2])
	}

	// Weekday counts: Sun=1, Mon=2, Thu=2
	wantWeekday := [7]int{1, 2, 0, 0, 2, 0, 0}
	if stats.ByWeekday != wantWeekday {
		t.Errorf("ByWeekday = %v, want %v", stats.ByWeekday, wantWeekday)
	}

	// Hour counts (in author local offset): 09=3, 14=1, 22=1
	var wantHour [24]int
	wantHour[9] = 3
	wantHour[14] = 1
	wantHour[22] = 1
	if stats.ByHour != wantHour {
		t.Errorf("ByHour = %v, want %v", stats.ByHour, wantHour)
	}

	// Monthly counts sorted chronologically.
	wantMonths := []MonthStat{
		{Month: "2026-01", Commits: 2},
		{Month: "2026-02", Commits: 2},
		{Month: "2026-03", Commits: 1},
	}
	if !reflect.DeepEqual(stats.ByMonth, wantMonths) {
		t.Errorf("ByMonth = %+v, want %+v", stats.ByMonth, wantMonths)
	}
}

func TestParseLogErrors(t *testing.T) {
	if _, err := ParseLog([]byte("malformed-record\x1e")); err == nil {
		t.Errorf("expected error for malformed record")
	}
	if _, err := ParseLog([]byte("Alice\x1falice@example.com\x1fnot-a-time\x1e")); err == nil {
		t.Errorf("expected error for invalid timestamp")
	}
}

func TestCleanGitEnv(t *testing.T) {
	base := []string{
		"PATH=/usr/bin",
		"GIT_DIR=/bad/dir",
		"git_work_tree=/bad/tree",
		"HOME=/home/dev",
	}
	env := cleanGitEnv(base)
	hasPrompt, hasLocks := false, false
	for _, entry := range env {
		if strings.HasPrefix(entry, "GIT_DIR=") || strings.HasPrefix(strings.ToLower(entry), "git_work_tree=") {
			t.Errorf("cleanGitEnv leaked %q", entry)
		}
		if entry == "GIT_TERMINAL_PROMPT=0" {
			hasPrompt = true
		}
		if entry == "GIT_OPTIONAL_LOCKS=0" {
			hasLocks = true
		}
	}
	if !hasPrompt || !hasLocks {
		t.Errorf("cleanGitEnv missing required non-interactive flags: %v", env)
	}
}

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	chmodWritable(t, dir)
	runTestGit(t, dir, nil, "init", "-b", "main")
	runTestGit(t, dir, nil, "config", "user.name", "Test User")
	runTestGit(t, dir, nil, "config", "user.email", "test@example.com")
	return dir
}

func runTestGit(t *testing.T, dir string, extraEnv []string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	hideConsole(cmd)
	cmd.Env = append(cleanGitEnv(nil), extraEnv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func commitFile(t *testing.T, dir, file, content, msg, authorName, authorEmail, isoDate string) {
	t.Helper()
	full := filepath.Join(dir, file)
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", file, err)
	}
	runTestGit(t, dir, nil, "add", file)
	env := []string{
		"GIT_AUTHOR_NAME=" + authorName,
		"GIT_AUTHOR_EMAIL=" + authorEmail,
		"GIT_COMMITTER_NAME=" + authorName,
		"GIT_COMMITTER_EMAIL=" + authorEmail,
		"GIT_AUTHOR_DATE=" + isoDate,
		"GIT_COMMITTER_DATE=" + isoDate,
	}
	runTestGit(t, dir, env, "commit", "-m", msg)
}

func TestCollectAndBenchmarkEmptyRepo(t *testing.T) {
	repo := initTestRepo(t)

	stats, err := Collect(context.Background(), repo, Options{})
	if err != nil {
		t.Fatalf("Collect on empty repo error: %v", err)
	}
	if stats.TotalCommits != 0 || stats.TotalAuthors != 0 {
		t.Fatalf("expected zero stats on empty repo, got %+v", stats)
	}

	bench, err := Benchmark(context.Background(), repo)
	if err != nil {
		t.Fatalf("Benchmark on empty repo error: %v", err)
	}
	if bench.CommitCount != 0 || bench.RefCount != 0 {
		t.Fatalf("expected 0 commits and 0 refs, got %+v", bench)
	}
	if bench.TotalDuration != bench.StatusDuration+bench.RevListDuration+bench.ForEachRefDuration {
		t.Errorf("TotalDuration mismatch: %+v", bench)
	}
}

func TestCollectAndBenchmarkRealRepo(t *testing.T) {
	repo := initTestRepo(t)

	commitFile(t, repo, "a.txt", "1\n", "init", "Alice", "alice@example.com", "2026-01-10T10:00:00Z")
	commitFile(t, repo, "b.txt", "2\n", "second", "Bob", "bob@example.com", "2026-02-12T15:00:00Z")
	commitFile(t, repo, "a.txt", "3\n", "third", "Alice", "alice@example.com", "2026-03-05T18:00:00Z")

	// Create a side branch with one extra commit to test Ref filtering and --all.
	runTestGit(t, repo, nil, "checkout", "-b", "feature")
	commitFile(t, repo, "feat.txt", "f\n", "feat work", "Carol", "carol@example.com", "2026-03-06T20:00:00Z")
	runTestGit(t, repo, nil, "checkout", "main")

	// Default HEAD (main): 3 commits, 2 authors.
	stats, err := Collect(context.Background(), repo, Options{})
	if err != nil {
		t.Fatalf("Collect(HEAD) error: %v", err)
	}
	if stats.TotalCommits != 3 || stats.TotalAuthors != 2 {
		t.Fatalf("HEAD stats = commits:%d authors:%d, want 3/2", stats.TotalCommits, stats.TotalAuthors)
	}
	if stats.Authors[0].Name != "Alice" || stats.Authors[0].Commits != 2 {
		t.Errorf("top author = %+v, want Alice (2)", stats.Authors[0])
	}

	// Ref: "--all" includes Carol's commit on feature.
	allStats, err := Collect(context.Background(), repo, Options{Ref: "--all"})
	if err != nil {
		t.Fatalf("Collect(--all) error: %v", err)
	}
	if allStats.TotalCommits != 4 || allStats.TotalAuthors != 3 {
		t.Fatalf("--all stats = commits:%d authors:%d, want 4/3", allStats.TotalCommits, allStats.TotalAuthors)
	}

	// MaxCommits cap.
	limited, err := Collect(context.Background(), repo, Options{MaxCommits: 2})
	if err != nil {
		t.Fatalf("Collect(MaxCommits:2) error: %v", err)
	}
	if limited.TotalCommits != 2 {
		t.Fatalf("MaxCommits:2 returned %d commits, want 2", limited.TotalCommits)
	}

	// Since filter.
	since, _ := time.Parse(time.RFC3339, "2026-02-01T00:00:00Z")
	recent, err := Collect(context.Background(), repo, Options{Since: since})
	if err != nil {
		t.Fatalf("Collect(Since) error: %v", err)
	}
	if recent.TotalCommits != 2 {
		t.Fatalf("Since filter returned %d commits, want 2", recent.TotalCommits)
	}

	// Cancelled context returns context.Canceled.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Collect(ctx, repo, Options{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("Collect with cancelled ctx err = %v, want context.Canceled", err)
	}

	// Non-git directory returns error.
	notRepo := t.TempDir()
	if _, err := Collect(context.Background(), notRepo, Options{}); err == nil {
		t.Errorf("expected error for non-git directory")
	}

	// Benchmark measures all 3 commands and counts commits/refs accurately.
	bench, err := Benchmark(context.Background(), repo)
	if err != nil {
		t.Fatalf("Benchmark error: %v", err)
	}
	if bench.CommitCount != 4 {
		t.Errorf("Benchmark CommitCount = %d, want 4", bench.CommitCount)
	}
	if bench.RefCount != 2 {
		t.Errorf("Benchmark RefCount = %d, want 2 (main + feature)", bench.RefCount)
	}
	if bench.TotalDuration != bench.StatusDuration+bench.RevListDuration+bench.ForEachRefDuration {
		t.Errorf("Benchmark TotalDuration mismatch: %+v", bench)
	}
}

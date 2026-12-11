package gitflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const defaultTimeout = 60 * time.Second

var (
	// ErrDirtyWorkingTree indicates staged or unstaged modifications to tracked
	// files that must be committed or stashed before running a Git Flow action.
	ErrDirtyWorkingTree = errors.New("working tree has uncommitted changes")

	// ErrInvalidName indicates an empty or illegal Git Flow branch name.
	ErrInvalidName = errors.New("invalid git flow branch name")

	// ErrBranchExists indicates the target Git Flow branch already exists.
	ErrBranchExists = errors.New("branch already exists")

	// ErrBranchNotFound indicates a required Git Flow branch does not exist.
	ErrBranchNotFound = errors.New("branch does not exist")

	// ErrConflict indicates a merge or rebase stopped with conflicts that must
	// be resolved by the user.
	ErrConflict = errors.New("merge or rebase conflict")
)

// Config holds the standard local Git Flow settings stored under gitflow.* in
// the repository's local Git configuration.
type Config struct {
	Master           string `yaml:"master" json:"master"`
	Develop          string `yaml:"develop" json:"develop"`
	FeaturePrefix    string `yaml:"feature_prefix" json:"featurePrefix"`
	ReleasePrefix    string `yaml:"release_prefix" json:"releasePrefix"`
	HotfixPrefix     string `yaml:"hotfix_prefix" json:"hotfixPrefix"`
	VersionTagPrefix string `yaml:"version_tag_prefix" json:"versionTagPrefix"`
}

// FinishOptions configures how a Git Flow branch is finished, matching Fork's
// remembered finish options.
type FinishOptions struct {
	DeleteBranch    bool
	Rebase          bool
	NoFastForward   bool
	BackMergeMaster bool
	TagMessage      string
}

// FeatureBranch returns the full branch name for a feature.
func (c Config) FeatureBranch(name string) string {
	return prefixedBranch(defaultString(c.FeaturePrefix, "feature/"), name)
}

// ReleaseBranch returns the full branch name for a release.
func (c Config) ReleaseBranch(name string) string {
	return prefixedBranch(defaultString(c.ReleasePrefix, "release/"), name)
}

// HotfixBranch returns the full branch name for a hotfix.
func (c Config) HotfixBranch(name string) string {
	return prefixedBranch(defaultString(c.HotfixPrefix, "hotfix/"), name)
}

// ReleaseTag returns the version tag name for a release or hotfix name.
func (c Config) ReleaseTag(prefix, name string) string {
	short := trimBranchPrefix(prefix, name)
	if short == "" {
		return ""
	}
	return c.VersionTagPrefix + short
}

// DefaultConfig returns sensible default Git Flow settings for repoPath,
// detecting "main" or "master" from the repository's existing local branches.
func DefaultConfig(ctx context.Context, repoPath string) Config {
	master := detectMasterBranch(ctx, repoPath)
	return Config{
		Master:           master,
		Develop:          "develop",
		FeaturePrefix:    "feature/",
		ReleasePrefix:    "release/",
		HotfixPrefix:     "hotfix/",
		VersionTagPrefix: "",
	}
}

// Status reads the repository's local gitflow.* configuration. It returns
// initialized=true when both gitflow.branch.master and gitflow.branch.develop
// are configured.
func Status(ctx context.Context, repoPath string) (Config, bool, error) {
	if strings.TrimSpace(repoPath) == "" {
		return Config{}, false, errors.New("repository path is empty")
	}
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	out, exitCode, stderr, err := runGitRaw(ctx, repoPath, "config", "--local", "--get-regexp", `^gitflow\.`)
	if err != nil {
		if ctx.Err() != nil {
			return Config{}, false, ctx.Err()
		}
		// git config --get-regexp exits with status 1 when no keys match.
		if exitCode == 1 && strings.TrimSpace(stderr) == "" {
			return Config{}, false, nil
		}
		if msg := strings.TrimSpace(stderr); msg != "" {
			return Config{}, false, errors.New(msg)
		}
		return Config{}, false, err
	}

	var cfg Config
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if line == "" {
			continue
		}
		key, val, _ := strings.Cut(line, " ")
		switch key {
		case "gitflow.branch.master":
			cfg.Master = val
		case "gitflow.branch.develop":
			cfg.Develop = val
		case "gitflow.prefix.feature":
			cfg.FeaturePrefix = val
		case "gitflow.prefix.release":
			cfg.ReleasePrefix = val
		case "gitflow.prefix.hotfix":
			cfg.HotfixPrefix = val
		case "gitflow.prefix.versiontag":
			cfg.VersionTagPrefix = val
		}
	}

	initialized := cfg.Master != "" && cfg.Develop != ""
	return cfg, initialized, nil
}

// Init writes standard gitflow.* entries into the repository's local Git
// config and ensures Master and Develop branches exist, creating Develop from
// Master without modifying the working tree if it does not yet exist.
func Init(ctx context.Context, repoPath string, cfg Config) error {
	if strings.TrimSpace(repoPath) == "" {
		return errors.New("repository path is empty")
	}
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	if cfg.Master == cfg.Develop {
		return errors.New("master and develop branches must be distinct")
	}
	if !branchExists(ctx, repoPath, cfg.Master) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, cfg.Master)
	}
	if !branchExists(ctx, repoPath, cfg.Develop) {
		// Create develop without checking it out so uncommitted work is untouched.
		if _, err := runGit(ctx, repoPath, "branch", cfg.Develop, cfg.Master); err != nil {
			return err
		}
	}

	entries := [][2]string{
		{"gitflow.branch.master", cfg.Master},
		{"gitflow.branch.develop", cfg.Develop},
		{"gitflow.prefix.feature", cfg.FeaturePrefix},
		{"gitflow.prefix.release", cfg.ReleasePrefix},
		{"gitflow.prefix.hotfix", cfg.HotfixPrefix},
		{"gitflow.prefix.versiontag", cfg.VersionTagPrefix},
	}
	for _, kv := range entries {
		if _, err := runGit(ctx, repoPath, "config", "--local", kv[0], kv[1]); err != nil {
			return err
		}
	}
	return nil
}

// StartFeature creates and checks out a new feature branch from Develop.
func StartFeature(ctx context.Context, repoPath string, cfg Config, name string) error {
	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	return startBranch(ctx, repoPath, cfg.Develop, cfg.FeaturePrefix, name)
}

// StartRelease creates and checks out a new release branch from Develop.
func StartRelease(ctx context.Context, repoPath string, cfg Config, name string) error {
	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	return startBranch(ctx, repoPath, cfg.Develop, cfg.ReleasePrefix, name)
}

// StartHotfix creates and checks out a new hotfix branch from Master.
func StartHotfix(ctx context.Context, repoPath string, cfg Config, name string) error {
	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	return startBranch(ctx, repoPath, cfg.Master, cfg.HotfixPrefix, name)
}

func startBranch(ctx context.Context, repoPath, baseBranch, prefix, name string) error {
	if strings.TrimSpace(repoPath) == "" {
		return errors.New("repository path is empty")
	}
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	short := trimBranchPrefix(prefix, name)
	if err := validateShortName(short); err != nil {
		return err
	}
	if err := requireCleanWorkingTree(ctx, repoPath); err != nil {
		return err
	}
	if !branchExists(ctx, repoPath, baseBranch) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, baseBranch)
	}
	full := prefix + short
	if branchExists(ctx, repoPath, full) {
		return fmt.Errorf("%w: %s", ErrBranchExists, full)
	}
	_, err := runGit(ctx, repoPath, "checkout", "-b", full, baseBranch)
	return err
}

// FinishFeature integrates a feature branch into Develop (with optional rebase
// and --no-ff merge) and optionally deletes the feature branch.
func FinishFeature(ctx context.Context, repoPath string, cfg Config, name string, opts FinishOptions) error {
	if strings.TrimSpace(repoPath) == "" {
		return errors.New("repository path is empty")
	}
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	short := trimBranchPrefix(cfg.FeaturePrefix, name)
	if err := validateShortName(short); err != nil {
		return err
	}
	if err := requireCleanWorkingTree(ctx, repoPath); err != nil {
		return err
	}

	branch := cfg.FeaturePrefix + short
	if !branchExists(ctx, repoPath, branch) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, branch)
	}
	if !branchExists(ctx, repoPath, cfg.Develop) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, cfg.Develop)
	}

	if opts.Rebase {
		if _, err := runGit(ctx, repoPath, "checkout", branch); err != nil {
			return err
		}
		if err := runRebase(ctx, repoPath, cfg.Develop); err != nil {
			return err
		}
	}

	if _, err := runGit(ctx, repoPath, "checkout", cfg.Develop); err != nil {
		return err
	}
	if err := runMerge(ctx, repoPath, branch, cfg.Develop, opts.NoFastForward); err != nil {
		return err
	}

	if opts.DeleteBranch {
		if _, err := runGit(ctx, repoPath, "branch", "-d", branch); err != nil {
			return err
		}
	}
	return nil
}

// FinishRelease merges a release branch into Master, tags the release,
// back-merges into Develop, and optionally deletes the release branch.
func FinishRelease(ctx context.Context, repoPath string, cfg Config, name string, opts FinishOptions) error {
	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	return finishVersionBranch(ctx, repoPath, cfg, cfg.ReleasePrefix, "Release", name, opts)
}

// FinishHotfix merges a hotfix branch into Master, tags the hotfix,
// back-merges into Develop, and optionally deletes the hotfix branch.
func FinishHotfix(ctx context.Context, repoPath string, cfg Config, name string, opts FinishOptions) error {
	cfg = fillConfigDefaults(ctx, repoPath, cfg)
	return finishVersionBranch(ctx, repoPath, cfg, cfg.HotfixPrefix, "Hotfix", name, opts)
}

func finishVersionBranch(ctx context.Context, repoPath string, cfg Config, prefix, kind, name string, opts FinishOptions) error {
	if strings.TrimSpace(repoPath) == "" {
		return errors.New("repository path is empty")
	}
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()

	short := trimBranchPrefix(prefix, name)
	if err := validateShortName(short); err != nil {
		return err
	}
	if err := requireCleanWorkingTree(ctx, repoPath); err != nil {
		return err
	}

	branch := prefix + short
	if !branchExists(ctx, repoPath, branch) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, branch)
	}
	if !branchExists(ctx, repoPath, cfg.Master) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, cfg.Master)
	}
	if !branchExists(ctx, repoPath, cfg.Develop) {
		return fmt.Errorf("%w: %s", ErrBranchNotFound, cfg.Develop)
	}

	// 1. Merge into Master.
	if _, err := runGit(ctx, repoPath, "checkout", cfg.Master); err != nil {
		return err
	}
	if err := runMerge(ctx, repoPath, branch, cfg.Master, opts.NoFastForward); err != nil {
		return err
	}

	// 2. Tag the merged Master commit.
	tag := cfg.VersionTagPrefix + short
	tagMsg := strings.TrimSpace(opts.TagMessage)
	if tagMsg == "" {
		tagMsg = fmt.Sprintf("%s %s", kind, tag)
	}
	if _, err := runGit(ctx, repoPath, "tag", "-a", tag, "-m", tagMsg); err != nil {
		return err
	}

	// 3. Back-merge into Develop when BackMergeMaster is requested or when the
	// version branch contains commits not yet reachable from Develop.
	if _, err := runGit(ctx, repoPath, "checkout", cfg.Develop); err != nil {
		return err
	}
	if opts.BackMergeMaster {
		if !isAncestor(ctx, repoPath, cfg.Master, cfg.Develop) {
			if err := runMerge(ctx, repoPath, cfg.Master, cfg.Develop, opts.NoFastForward); err != nil {
				return err
			}
		}
	} else if !isAncestor(ctx, repoPath, branch, cfg.Develop) {
		if err := runMerge(ctx, repoPath, branch, cfg.Develop, opts.NoFastForward); err != nil {
			return err
		}
	}

	// 4. Optionally delete the finished branch using safe -d.
	if opts.DeleteBranch {
		if _, err := runGit(ctx, repoPath, "branch", "-d", branch); err != nil {
			return err
		}
	}
	return nil
}

func runMerge(ctx context.Context, repoPath, source, target string, noFF bool) error {
	args := []string{"merge"}
	if noFF {
		args = append(args, "--no-ff", "-m", fmt.Sprintf("Merge branch '%s' into %s", source, target))
	}
	args = append(args, source)
	out, _, stderr, err := runGitRaw(ctx, repoPath, args...)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if hasConflicts(ctx, repoPath, out, stderr) {
			msg := strings.TrimSpace(stderr)
			if msg == "" {
				msg = strings.TrimSpace(out)
			}
			return fmt.Errorf("%w: %s", ErrConflict, msg)
		}
		if msg := strings.TrimSpace(stderr); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}

func runRebase(ctx context.Context, repoPath, onto string) error {
	out, _, stderr, err := runGitRaw(ctx, repoPath, "rebase", onto)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if hasConflicts(ctx, repoPath, out, stderr) {
			msg := strings.TrimSpace(stderr)
			if msg == "" {
				msg = strings.TrimSpace(out)
			}
			return fmt.Errorf("%w: %s", ErrConflict, msg)
		}
		if msg := strings.TrimSpace(stderr); msg != "" {
			return errors.New(msg)
		}
		return err
	}
	return nil
}

func hasConflicts(ctx context.Context, repoPath, stdout, stderr string) bool {
	if out, err := runGit(ctx, repoPath, "diff", "--name-only", "--diff-filter=U"); err == nil && strings.TrimSpace(out) != "" {
		return true
	}
	return strings.Contains(stdout, "CONFLICT") || strings.Contains(stderr, "CONFLICT")
}

// requireCleanWorkingTree fails with ErrDirtyWorkingTree when tracked files
// have staged or unstaged changes (matching standard git-flow behavior).
func requireCleanWorkingTree(ctx context.Context, repoPath string) error {
	out, err := runGit(ctx, repoPath, "status", "--porcelain=v1", "--untracked-files=no")
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		return ErrDirtyWorkingTree
	}
	return nil
}

func branchExists(ctx context.Context, repoPath, branch string) bool {
	_, _, _, err := runGitRaw(ctx, repoPath, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

func isAncestor(ctx context.Context, repoPath, ancestor, descendant string) bool {
	_, _, _, err := runGitRaw(ctx, repoPath, "merge-base", "--is-ancestor", ancestor, descendant)
	return err == nil
}

func detectMasterBranch(ctx context.Context, repoPath string) string {
	ctx, cancel := withDefaultTimeout(ctx)
	defer cancel()
	if branchExists(ctx, repoPath, "main") {
		return "main"
	}
	if branchExists(ctx, repoPath, "master") {
		return "master"
	}
	if cur, err := runGit(ctx, repoPath, "symbolic-ref", "--short", "HEAD"); err == nil && strings.TrimSpace(cur) != "" {
		return strings.TrimSpace(cur)
	}
	return "main"
}

func fillConfigDefaults(ctx context.Context, repoPath string, cfg Config) Config {
	if strings.TrimSpace(cfg.Master) == "" {
		cfg.Master = detectMasterBranch(ctx, repoPath)
	}
	cfg.Develop = defaultString(cfg.Develop, "develop")
	cfg.FeaturePrefix = defaultString(cfg.FeaturePrefix, "feature/")
	cfg.ReleasePrefix = defaultString(cfg.ReleasePrefix, "release/")
	cfg.HotfixPrefix = defaultString(cfg.HotfixPrefix, "hotfix/")
	return cfg
}

func defaultString(val, fallback string) string {
	if strings.TrimSpace(val) == "" {
		return fallback
	}
	return val
}

func prefixedBranch(prefix, name string) string {
	short := trimBranchPrefix(prefix, name)
	if short == "" {
		return ""
	}
	return prefix + short
}

func trimBranchPrefix(prefix, name string) string {
	name = strings.TrimSpace(name)
	if prefix != "" && strings.HasPrefix(name, prefix) {
		return strings.TrimPrefix(name, prefix)
	}
	return name
}

func validateShortName(name string) error {
	if name == "" {
		return ErrInvalidName
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	if strings.Contains(name, "..") || strings.Contains(name, "@{") || strings.Contains(name, "//") {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	if strings.ContainsAny(name, " \t\r\n~^:?*\\[]") {
		return fmt.Errorf("%w: %q", ErrInvalidName, name)
	}
	return nil
}

func withDefaultTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, defaultTimeout)
}

func runGit(ctx context.Context, repoPath string, args ...string) (string, error) {
	out, _, stderr, err := runGitRaw(ctx, repoPath, args...)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if msg := strings.TrimSpace(stderr); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return out, nil
}

func runGitRaw(ctx context.Context, repoPath string, args ...string) (stdout string, exitCode int, stderr string, err error) {
	fullArgs := append([]string{"-C", repoPath}, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	hideConsole(cmd)
	cmd.Env = cleanGitEnv(nil)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err = cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		}
	}
	return outBuf.String(), exitCode, errBuf.String(), err
}

// cleanGitEnv strips ambient GIT_* variables and sets non-interactive flags.
func cleanGitEnv(base []string) []string {
	if base == nil {
		base = os.Environ()
	}
	env := make([]string, 0, len(base)+2)
	for _, entry := range base {
		if k, _, ok := strings.Cut(entry, "="); ok && strings.HasPrefix(strings.ToUpper(k), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
}

package customcmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultTimeout bounds shell execution when neither ctx nor RunOptions
	// specifies a deadline.
	DefaultTimeout = 5 * time.Minute
	// DefaultMaxOutputBytes caps the buffered combined output returned in Result.
	DefaultMaxOutputBytes = 4 << 20
)

var (
	// ErrNoURLOpener is returned by Run/Start for URL commands when RunOptions.OpenURL is nil.
	ErrNoURLOpener = errors.New("no URL opener configured")
	// ErrUnsupportedAction is returned when a command has an unrecognized ActionType.
	ErrUnsupportedAction = errors.New("unsupported command action")
	// ErrEmptyScript is returned when a command's script is empty.
	ErrEmptyScript = errors.New("command script is empty")
)

// RunOptions configures how a custom command executes.
type RunOptions struct {
	// Dir overrides the working directory. When empty, Context.WorktreePath
	// (falling back to Context.RepoPath) is used.
	Dir string
	// Shell overrides Command.Shell when non-empty.
	Shell ShellType
	// Timeout bounds shell execution when > 0. If zero and ctx has no deadline,
	// DefaultTimeout is applied.
	Timeout time.Duration
	// Env provides the base environment. When nil, os.Environ() is used.
	// Inherited GIT_* and ONEGIT_* variables are always stripped before
	// injecting fresh ONEGIT_* variables.
	Env []string
	// ExtraEnv appends additional KEY=VALUE pairs after ONEGIT_* variables.
	ExtraEnv []string
	// Output optionally receives combined stdout/stderr chunks while running.
	Output io.Writer
	// OnOutput optionally receives combined stdout/stderr chunks while running.
	OnOutput func(chunk []byte)
	// MaxOutputBytes caps Result.Output. Values <= 0 use DefaultMaxOutputBytes.
	MaxOutputBytes int
	// Stdin optionally provides standard input to the shell command.
	Stdin io.Reader
	// OpenURL handles ActionURL commands. Tests inject a stub so no browser opens.
	OpenURL func(url string) error
}

// Result describes the outcome of executing or launching a custom command.
type Result struct {
	// Expanded is the final interpolated shell script or URL.
	Expanded string
	// Output is the captured combined stdout and stderr.
	Output string
	// Truncated reports whether Output exceeded MaxOutputBytes.
	Truncated bool
	// ExitCode is 0 on success, the process exit status on failure, or -1 if
	// the process did not exit normally (e.g., cancelled or failed to start).
	ExitCode int
	// Duration is the elapsed execution time.
	Duration time.Duration
	// Started reports that a command was launched asynchronously by Start.
	Started bool
}

// ResolveShell returns the concrete shell to execute for the current platform.
func ResolveShell(shell ShellType) ShellType {
	if shell == ShellAuto {
		return defaultShell()
	}
	return shell
}

// BuildEnv constructs a clean process environment from base (or os.Environ()
// when nil) by stripping inherited GIT_* and ONEGIT_* overrides, then adding
// ONEGIT_* variables derived from ctx and any extra KEY=VALUE entries.
func BuildEnv(base []string, ctx Context, extra []string) []string {
	if base == nil {
		base = os.Environ()
	}
	env := make([]string, 0, len(base)+12+len(extra))
	for _, entry := range base {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(key)
		if strings.HasPrefix(upper, "GIT_") || strings.HasPrefix(upper, "ONEGIT_") {
			continue
		}
		env = append(env, entry)
	}

	env = append(env,
		"ONEGIT_REPO="+ctx.repoPath(),
		"ONEGIT_WORKTREE="+ctx.worktreePath(),
		"ONEGIT_BRANCH="+ctx.Branch,
		"ONEGIT_SHA="+ctx.SHA,
		"ONEGIT_FILE="+ctx.filePath(),
	)
	if short := ctx.shortSHA(); short != "" {
		env = append(env, "ONEGIT_SHORT_SHA="+short)
	}
	if ctx.ParentSHA != "" {
		env = append(env, "ONEGIT_PARENT_SHA="+ctx.ParentSHA)
	}
	if ref := ctx.refName(); ref != "" {
		env = append(env, "ONEGIT_REF="+ref)
	}
	if ctx.RemoteName != "" {
		env = append(env, "ONEGIT_REMOTE="+ctx.RemoteName)
	}
	if files := ctx.selectedFiles(); len(files) > 0 {
		env = append(env, "ONEGIT_FILES="+strings.Join(files, "\n"))
	}

	if len(ctx.UserInputs) > 0 {
		keys := make([]string, 0, len(ctx.UserInputs))
		for k := range ctx.UserInputs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			v := ctx.UserInputs[k]
			if strings.ContainsRune(v, 0) {
				continue
			}
			envKey := sanitizeEnvName(k)
			if envKey != "" {
				env = append(env, "ONEGIT_INPUT_"+envKey+"="+v)
			}
		}
	}

	env = append(env, extra...)
	return env
}

// Run executes cmd synchronously, capturing combined stdout/stderr, exit code
// and duration. For ActionURL commands, it validates and expands the URL and
// invokes opts.OpenURL.
func Run(ctx context.Context, cmd Command, cmdCtx Context, opts RunOptions) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	if strings.TrimSpace(cmd.Script) == "" {
		return Result{ExitCode: -1}, ErrEmptyScript
	}

	cmdCtx = ApplyDefaults(cmd, cmdCtx)

	switch cmd.Action {
	case ActionURL:
		expanded, err := ExpandURL(cmd.Script, cmdCtx)
		if err != nil {
			return Result{ExitCode: -1, Duration: time.Since(start)}, err
		}
		if opts.OpenURL == nil {
			return Result{Expanded: expanded, ExitCode: -1, Duration: time.Since(start)}, ErrNoURLOpener
		}
		err = opts.OpenURL(expanded)
		res := Result{Expanded: expanded, Duration: time.Since(start)}
		if err != nil {
			res.ExitCode = -1
		}
		return res, err

	case ActionShell:
		shell := opts.Shell
		if shell == ShellAuto {
			shell = cmd.Shell
		}
		if !shell.Valid() {
			return Result{ExitCode: -1, Duration: time.Since(start)}, fmt.Errorf("unsupported shell %q", shell)
		}
		resolved := ResolveShell(shell)

		expanded, err := ExpandForShell(cmd.Script, cmdCtx, resolved)
		if err != nil {
			return Result{ExitCode: -1, Duration: time.Since(start)}, err
		}

		runCtx := ctx
		var cancel context.CancelFunc
		if opts.Timeout > 0 {
			runCtx, cancel = context.WithTimeout(ctx, opts.Timeout)
			defer cancel()
		} else if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			runCtx, cancel = context.WithTimeout(ctx, DefaultTimeout)
			defer cancel()
		}

		execCmd, err := buildShellCommand(runCtx, resolved, expanded)
		if err != nil {
			return Result{Expanded: expanded, ExitCode: -1, Duration: time.Since(start)}, err
		}
		execCmd.Dir = resolveWorkDir(cmdCtx, opts)
		execCmd.Env = BuildEnv(opts.Env, cmdCtx, opts.ExtraEnv)
		if opts.Stdin != nil {
			execCmd.Stdin = opts.Stdin
		}

		maxBytes := opts.MaxOutputBytes
		if maxBytes <= 0 {
			maxBytes = DefaultMaxOutputBytes
		}
		sink := newOutputSink(maxBytes, opts.Output, opts.OnOutput)
		execCmd.Stdout = sink
		execCmd.Stderr = sink

		runErr := execCmd.Run()
		res := Result{
			Expanded:  expanded,
			Output:    sink.String(),
			Truncated: sink.Truncated(),
			Duration:  time.Since(start),
		}
		if runErr == nil {
			return res, nil
		}
		res.ExitCode = exitCodeOf(runErr)
		if runCtx.Err() != nil {
			return res, runCtx.Err()
		}
		return res, runErr

	default:
		return Result{ExitCode: -1, Duration: time.Since(start)}, fmt.Errorf("%w: %q", ErrUnsupportedAction, cmd.Action)
	}
}

// Start launches cmd without waiting for it to finish (intended for shell
// commands with WaitForExit == false and ShowOutput == false). A background
// goroutine reaps the child process so no zombie remains.
func Start(cmd Command, cmdCtx Context, opts RunOptions) (Result, error) {
	start := time.Now()
	if strings.TrimSpace(cmd.Script) == "" {
		return Result{ExitCode: -1}, ErrEmptyScript
	}
	if cmd.Action == ActionURL {
		return Run(context.Background(), cmd, cmdCtx, opts)
	}
	if cmd.Action != ActionShell {
		return Result{ExitCode: -1}, fmt.Errorf("%w: %q", ErrUnsupportedAction, cmd.Action)
	}

	cmdCtx = ApplyDefaults(cmd, cmdCtx)
	shell := opts.Shell
	if shell == ShellAuto {
		shell = cmd.Shell
	}
	if !shell.Valid() {
		return Result{ExitCode: -1}, fmt.Errorf("unsupported shell %q", shell)
	}
	resolved := ResolveShell(shell)

	expanded, err := ExpandForShell(cmd.Script, cmdCtx, resolved)
	if err != nil {
		return Result{ExitCode: -1}, err
	}

	execCmd, err := buildShellCommand(context.Background(), resolved, expanded)
	if err != nil {
		return Result{Expanded: expanded, ExitCode: -1}, err
	}
	execCmd.Dir = resolveWorkDir(cmdCtx, opts)
	execCmd.Env = BuildEnv(opts.Env, cmdCtx, opts.ExtraEnv)
	if opts.Stdin != nil {
		execCmd.Stdin = opts.Stdin
	}

	if err := execCmd.Start(); err != nil {
		return Result{Expanded: expanded, ExitCode: -1, Duration: time.Since(start)}, err
	}
	go func() {
		_ = execCmd.Wait()
	}()
	return Result{
		Expanded: expanded,
		Duration: time.Since(start),
		Started:  true,
	}, nil
}

func resolveWorkDir(ctx Context, opts RunOptions) string {
	if opts.Dir != "" {
		return opts.Dir
	}
	return ctx.worktreePath()
}

func exitCodeOf(err error) int {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return exitErr.ExitCode()
	}
	return -1
}

func sanitizeEnvName(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z':
			b.WriteByte(c - ('a' - 'A'))
		case (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9'):
			b.WriteByte(c)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

type outputSink struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	maxBytes  int
	truncated bool
	writer    io.Writer
	onOutput  func([]byte)
}

func newOutputSink(maxBytes int, w io.Writer, onOutput func([]byte)) *outputSink {
	return &outputSink{
		maxBytes: maxBytes,
		writer:   w,
		onOutput: onOutput,
	}
}

func (s *outputSink) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.maxBytes > 0 {
		remaining := s.maxBytes - s.buf.Len()
		if remaining > 0 {
			if len(p) <= remaining {
				s.buf.Write(p)
			} else {
				s.buf.Write(p[:remaining])
				s.truncated = true
			}
		} else if len(p) > 0 {
			s.truncated = true
		}
	} else {
		s.buf.Write(p)
	}

	if s.writer != nil {
		_, _ = s.writer.Write(p)
	}
	if s.onOutput != nil && len(p) > 0 {
		chunk := make([]byte, len(p))
		copy(chunk, p)
		s.onOutput(chunk)
	}
	return len(p), nil
}

func (s *outputSink) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (s *outputSink) Truncated() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.truncated
}

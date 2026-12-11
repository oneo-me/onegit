package exttools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var (
	// ErrEmptyToolPath is returned when launching a tool with no executable path.
	ErrEmptyToolPath = errors.New("external tool executable path is empty")
	// ErrDiffUnsupported is returned when invoking LaunchDiff on a tool that does not support diffing.
	ErrDiffUnsupported = errors.New("external tool does not support diff")
	// ErrMergeUnsupported is returned when invoking LaunchMerge on a tool that does not support merging.
	ErrMergeUnsupported = errors.New("external tool does not support merge")
	// ErrMissingPath is returned when a required file path argument is empty.
	ErrMissingPath = errors.New("required file path is empty")
	// ErrUnclosedQuote is returned when a custom argument template has an unmatched quote.
	ErrUnclosedQuote = errors.New("unclosed quote in argument template")
	// ErrNullByte is returned when a path or template contains a NUL byte.
	ErrNullByte = errors.New("argument contains NUL byte")
)

// Runner executes an external tool executable with expanded arguments.
type Runner func(ctx context.Context, path string, args []string) error

// Launcher launches external diff and merge tools using Run (or DefaultRunner
// when Run is nil).
type Launcher struct {
	Run Runner
}

// DefaultRunner executes path directly with args (never via a shell), hiding
// console windows on Windows and terminating cleanly on context cancellation.
func DefaultRunner(ctx context.Context, path string, args []string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cmd := exec.CommandContext(ctx, path, args...)
	hideConsole(cmd)
	cmd.WaitDelay = 2 * time.Second
	return cmd.Run()
}

// Variables holds the four standard Git external diff/merge path placeholders.
type Variables struct {
	Local  string
	Remote string
	Base   string
	Merged string
}

// DiffArgs expands tool's diff argument template with localPath and remotePath.
func DiffArgs(tool Tool, localPath, remotePath string) ([]string, error) {
	if !tool.SupportsDiff {
		return nil, fmt.Errorf("%w: %s", ErrDiffUnsupported, tool.Name)
	}
	if strings.TrimSpace(localPath) == "" || strings.TrimSpace(remotePath) == "" {
		return nil, fmt.Errorf("%w: local and remote paths are required", ErrMissingPath)
	}
	tmpl, err := diffTemplate(tool)
	if err != nil {
		return nil, err
	}
	return expandArgs(tmpl, Variables{
		Local:  localPath,
		Remote: remotePath,
	})
}

// MergeArgs expands tool's merge argument template with basePath, localPath,
// remotePath and mergedPath. basePath may be empty for add/add conflicts.
func MergeArgs(tool Tool, basePath, localPath, remotePath, mergedPath string) ([]string, error) {
	if !tool.SupportsMerge {
		return nil, fmt.Errorf("%w: %s", ErrMergeUnsupported, tool.Name)
	}
	if strings.TrimSpace(localPath) == "" || strings.TrimSpace(remotePath) == "" || strings.TrimSpace(mergedPath) == "" {
		return nil, fmt.Errorf("%w: local, remote and merged paths are required", ErrMissingPath)
	}
	tmpl, err := mergeTemplate(tool)
	if err != nil {
		return nil, err
	}
	return expandArgs(tmpl, Variables{
		Base:   basePath,
		Local:  localPath,
		Remote: remotePath,
		Merged: mergedPath,
	})
}

// LaunchDiff expands diff arguments for tool and runs it via tool.Run (if set)
// or DefaultRunner.
func LaunchDiff(ctx context.Context, tool Tool, localPath, remotePath string) error {
	return (Launcher{}).LaunchDiff(ctx, tool, localPath, remotePath)
}

// LaunchMerge expands merge arguments for tool and runs it via tool.Run (if
// set) or DefaultRunner.
func LaunchMerge(ctx context.Context, tool Tool, basePath, localPath, remotePath, mergedPath string) error {
	return (Launcher{}).LaunchMerge(ctx, tool, basePath, localPath, remotePath, mergedPath)
}

// LaunchDiff expands diff arguments for tool and invokes l.Run (falling back
// to tool.Run, then DefaultRunner).
func (l Launcher) LaunchDiff(ctx context.Context, tool Tool, localPath, remotePath string) error {
	if strings.TrimSpace(tool.Path) == "" {
		return ErrEmptyToolPath
	}
	if strings.ContainsRune(tool.Path, 0) {
		return ErrNullByte
	}
	args, err := DiffArgs(tool, localPath, remotePath)
	if err != nil {
		return err
	}
	return l.runnerFor(tool)(ctx, tool.Path, args)
}

// LaunchMerge expands merge arguments for tool and invokes l.Run (falling back
// to tool.Run, then DefaultRunner).
func (l Launcher) LaunchMerge(ctx context.Context, tool Tool, basePath, localPath, remotePath, mergedPath string) error {
	if strings.TrimSpace(tool.Path) == "" {
		return ErrEmptyToolPath
	}
	if strings.ContainsRune(tool.Path, 0) {
		return ErrNullByte
	}
	args, err := MergeArgs(tool, basePath, localPath, remotePath, mergedPath)
	if err != nil {
		return err
	}
	return l.runnerFor(tool)(ctx, tool.Path, args)
}

func (l Launcher) runnerFor(tool Tool) Runner {
	if l.Run != nil {
		return l.Run
	}
	if tool.Run != nil {
		return tool.Run
	}
	return DefaultRunner
}

func diffTemplate(tool Tool) ([]string, error) {
	if strings.TrimSpace(tool.CustomDiffArgs) != "" {
		return SplitCommandTemplate(tool.CustomDiffArgs)
	}
	if len(tool.DiffArgs) > 0 {
		return tool.DiffArgs, nil
	}
	return []string{"$LOCAL", "$REMOTE"}, nil
}

func mergeTemplate(tool Tool) ([]string, error) {
	if strings.TrimSpace(tool.CustomMergeArgs) != "" {
		return SplitCommandTemplate(tool.CustomMergeArgs)
	}
	if len(tool.MergeArgs) > 0 {
		return tool.MergeArgs, nil
	}
	return []string{"$BASE", "$LOCAL", "$REMOTE", "$MERGED"}, nil
}

// SplitCommandTemplate splits a custom argument template string into argv
// tokens, respecting single and double quotes. Backslashes only escape quotes
// inside double-quoted strings so Windows paths remain intact.
func SplitCommandTemplate(tmpl string) ([]string, error) {
	if strings.ContainsRune(tmpl, 0) {
		return nil, ErrNullByte
	}
	var args []string
	var cur strings.Builder
	inToken := false
	var quote byte

	for i := 0; i < len(tmpl); i++ {
		ch := tmpl[i]
		switch {
		case quote != 0:
			if ch == '\\' && quote == '"' && i+1 < len(tmpl) && (tmpl[i+1] == '"' || tmpl[i+1] == '\\') {
				i++
				cur.WriteByte(tmpl[i])
			} else if ch == quote {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
		case ch == '\'' || ch == '"':
			quote = ch
			inToken = true
		case ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, ErrUnclosedQuote
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

func expandArgs(tmpl []string, vars Variables) ([]string, error) {
	for _, v := range []string{vars.Local, vars.Remote, vars.Base, vars.Merged} {
		if strings.ContainsRune(v, 0) {
			return nil, ErrNullByte
		}
	}
	out := make([]string, len(tmpl))
	for i, arg := range tmpl {
		if strings.ContainsRune(arg, 0) {
			return nil, ErrNullByte
		}
		out[i] = expandSingleArg(arg, vars)
	}
	return out, nil
}

// expandSingleArg replaces $LOCAL, $REMOTE, $BASE, $MERGED (and their braced
// ${...} forms) in a single left-to-right pass so values containing placeholder
// text are never re-expanded.
func expandSingleArg(arg string, vars Variables) string {
	var b strings.Builder
	b.Grow(len(arg))
	for i := 0; i < len(arg); {
		if arg[i] != '$' {
			b.WriteByte(arg[i])
			i++
			continue
		}
		if i+1 < len(arg) && arg[i+1] == '{' {
			if end := strings.IndexByte(arg[i+2:], '}'); end >= 0 {
				key := arg[i+2 : i+2+end]
				if val, ok := lookupVar(key, vars); ok {
					b.WriteString(val)
					i += end + 3
					continue
				}
			}
		} else {
			j := i + 1
			for j < len(arg) && isUpperIdent(arg[j]) {
				j++
			}
			if j > i+1 {
				if val, ok := lookupVar(arg[i+1:j], vars); ok {
					b.WriteString(val)
					i = j
					continue
				}
			}
		}
		b.WriteByte(arg[i])
		i++
	}
	return b.String()
}

func lookupVar(key string, vars Variables) (string, bool) {
	switch key {
	case "LOCAL":
		return vars.Local, true
	case "REMOTE":
		return vars.Remote, true
	case "BASE":
		return vars.Base, true
	case "MERGED":
		return vars.Merged, true
	default:
		return "", false
	}
}

func isUpperIdent(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

// TempPair holds staged temporary files for an external diff session.
type TempPair struct {
	Dir       string
	LeftPath  string
	RightPath string
}

// Cleanup removes the temporary directory and staged files created by
// WriteTempPair.
func (p TempPair) Cleanup() error {
	if p.Dir == "" {
		return nil
	}
	return os.RemoveAll(p.Dir)
}

// WriteTempPair safely stages leftData and rightData inside a fresh temporary
// directory under dir (or os.TempDir() when dir is empty) using isolated
// left/ and right/ subdirectories so both files keep their original basenames
// and extensions for syntax highlighting without colliding or escaping dir.
func WriteTempPair(dir, prefix, leftName string, leftData []byte, rightName string, rightData []byte) (TempPair, error) {
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return TempPair{}, err
		}
	}
	safePrefix := sanitizeFileComponent(prefix, "onegit-diff")
	sessionDir, err := os.MkdirTemp(dir, safePrefix+"-*")
	if err != nil {
		return TempPair{}, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(sessionDir)
		}
	}()

	leftDir := filepath.Join(sessionDir, "left")
	rightDir := filepath.Join(sessionDir, "right")
	if err := os.MkdirAll(leftDir, 0o700); err != nil {
		return TempPair{}, err
	}
	if err := os.MkdirAll(rightDir, 0o700); err != nil {
		return TempPair{}, err
	}

	leftFile := sanitizeFileComponent(filepath.Base(strings.ReplaceAll(leftName, `\`, "/")), "left")
	rightFile := sanitizeFileComponent(filepath.Base(strings.ReplaceAll(rightName, `\`, "/")), "right")

	leftPath := filepath.Join(leftDir, leftFile)
	rightPath := filepath.Join(rightDir, rightFile)

	if err := os.WriteFile(leftPath, leftData, 0o600); err != nil {
		return TempPair{}, err
	}
	if err := os.WriteFile(rightPath, rightData, 0o600); err != nil {
		return TempPair{}, err
	}
	cleanup = false
	return TempPair{
		Dir:       sessionDir,
		LeftPath:  leftPath,
		RightPath: rightPath,
	}, nil
}

func sanitizeFileComponent(name, fallback string) string {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || name == "/" || name == `\` {
		return fallback
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c < 0x20 || c == 0x7f || strings.ContainsRune(`<>:"/\|?*`, rune(c)) {
			b.WriteByte('_')
			continue
		}
		b.WriteByte(c)
	}
	cleaned := strings.Trim(b.String(), ". ")
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

package exttools

import (
	"os"
	"os/exec"
	stdpath "path"
	"runtime"
	"strings"
)

// Detector locates installed external diff and merge tools by checking PATH
// and standard OS application locations. Because detection performs filesystem
// and PATH I/O, callers should run it off the UI thread.
type Detector struct {
	// GOOS selects the platform candidate list. Defaults to runtime.GOOS.
	GOOS string
	// LookPath resolves a command name on PATH. Defaults to exec.LookPath.
	LookPath func(name string) (string, error)
	// Stat checks whether a candidate executable path exists. Defaults to os.Stat.
	Stat func(path string) (os.FileInfo, error)
	// Getenv resolves environment variables for path expansion. Defaults to os.Getenv.
	Getenv func(key string) string
}

// Detect probes the local machine for installed tools from presets (or Catalog
// when presets is nil).
func Detect(presets []Preset) []Tool {
	return (Detector{}).Detect(presets)
}

// Detect probes presets using d's configured OS, PATH and filesystem lookups.
func (d Detector) Detect(presets []Preset) []Tool {
	if presets == nil {
		presets = Catalog
	}
	goos := d.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	lookPath := d.LookPath
	if lookPath == nil {
		lookPath = exec.LookPath
	}
	stat := d.Stat
	if stat == nil {
		stat = os.Stat
	}
	getenv := d.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	var found []Tool
	for _, preset := range presets {
		if preset.ID == CustomID {
			continue
		}
		candidates := preset.CandidatesFor(goos)
		resolved := probeCandidates(candidates, goos, lookPath, stat, getenv)
		if resolved == "" {
			continue
		}
		found = append(found, Tool{
			ID:            preset.ID,
			Name:          preset.Name,
			Path:          resolved,
			SupportsDiff:  preset.SupportsDiff,
			SupportsMerge: preset.SupportsMerge,
			DiffArgs:      cloneStrings(preset.DiffArgs),
			MergeArgs:     cloneStrings(preset.MergeArgs),
		})
	}
	return found
}

// ResolveDiffTool finds the selected diff tool among detected tools. An empty
// choice or unknown ID falls back to the first detected diff-capable tool.
func ResolveDiffTool(detected []Tool, choice string) *Tool {
	return resolveTool(detected, choice, func(t Tool) bool { return t.SupportsDiff })
}

// ResolveMergeTool finds the selected merge tool among detected tools. An
// empty choice or unknown ID falls back to the first detected merge-capable
// tool.
func ResolveMergeTool(detected []Tool, choice string) *Tool {
	return resolveTool(detected, choice, func(t Tool) bool { return t.SupportsMerge })
}

func resolveTool(detected []Tool, choice string, match func(Tool) bool) *Tool {
	var first *Tool
	for i := range detected {
		t := &detected[i]
		if !match(*t) {
			continue
		}
		if choice != "" && t.ID == choice {
			return t
		}
		if first == nil {
			first = t
		}
	}
	return first
}

func probeCandidates(
	c PlatformCandidates,
	goos string,
	lookPath func(string) (string, error),
	stat func(string) (os.FileInfo, error),
	getenv func(string) string,
) string {
	for _, cmdName := range c.Commands {
		if strings.TrimSpace(cmdName) == "" {
			continue
		}
		if p, err := lookPath(cmdName); err == nil && p != "" {
			return p
		}
	}
	for _, rawPath := range c.Paths {
		expanded := expandCandidatePath(rawPath, goos, getenv)
		if expanded == "" {
			continue
		}
		if info, err := stat(expanded); err == nil && info != nil && !info.IsDir() {
			return expanded
		}
	}
	return ""
}

func expandCandidatePath(raw, goos string, getenv func(string) string) string {
	path := strings.TrimSpace(raw)
	if path == "" {
		return ""
	}
	replacements := []struct {
		token string
		value string
	}{
		{"$ProgramFilesX86", firstNonEmptyEnv(getenv, "ProgramFiles(x86)")},
		{"$ProgramFiles", firstNonEmptyEnv(getenv, "ProgramFiles", "ProgramW6432")},
		{"$LocalAppData", firstNonEmptyEnv(getenv, "LOCALAPPDATA")},
		{"$HOME", firstNonEmptyEnv(getenv, "HOME", "USERPROFILE")},
	}
	for _, r := range replacements {
		if strings.Contains(path, r.token) {
			if r.value == "" {
				return ""
			}
			path = strings.ReplaceAll(path, r.token, r.value)
		}
	}
	if goos == "windows" {
		return strings.ReplaceAll(path, "/", `\`)
	}
	return stdpath.Clean(path)
}

func firstNonEmptyEnv(getenv func(string) string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

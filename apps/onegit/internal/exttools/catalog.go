// Package exttools provides Fork-aligned external diff and merge tool presets,
// cross-platform installation detection, safe argument expansion, process
// launching and temporary revision file staging.
package exttools

import (
	"errors"
	"fmt"
	"strings"
)

// CustomID identifies a user-configured custom external diff or merge tool.
const CustomID = "custom"

// PlatformCandidates lists executable names (resolved on PATH) and standard
// installation paths to probe on a single operating system.
type PlatformCandidates struct {
	Commands []string `json:"commands,omitempty" yaml:"commands,omitempty"`
	Paths    []string `json:"paths,omitempty" yaml:"paths,omitempty"`
}

// Preset describes a known external diff and/or merge tool across platforms.
type Preset struct {
	ID            string             `json:"id" yaml:"id"`
	Name          string             `json:"name" yaml:"name"`
	SupportsDiff  bool               `json:"supportsDiff" yaml:"supportsDiff"`
	SupportsMerge bool               `json:"supportsMerge" yaml:"supportsMerge"`
	DiffArgs      []string           `json:"diffArgs,omitempty" yaml:"diffArgs,omitempty"`
	MergeArgs     []string           `json:"mergeArgs,omitempty" yaml:"mergeArgs,omitempty"`
	Darwin        PlatformCandidates `json:"darwin,omitempty" yaml:"darwin,omitempty"`
	Windows       PlatformCandidates `json:"windows,omitempty" yaml:"windows,omitempty"`
	Linux         PlatformCandidates `json:"linux,omitempty" yaml:"linux,omitempty"`
}

// CandidatesFor returns the executable and path candidates for goos.
func (p Preset) CandidatesFor(goos string) PlatformCandidates {
	switch goos {
	case "darwin":
		return p.Darwin
	case "windows":
		return p.Windows
	case "linux":
		return p.Linux
	default:
		return p.Linux
	}
}

// Validate checks that p has a non-empty ID, name, at least one supported
// capability, and argument templates for each supported capability.
func (p Preset) Validate() error {
	if strings.TrimSpace(p.ID) == "" {
		return errors.New("preset id is required")
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("preset %q: name is required", p.ID)
	}
	if !p.SupportsDiff && !p.SupportsMerge {
		return fmt.Errorf("preset %q: must support diff, merge, or both", p.ID)
	}
	if p.SupportsDiff && len(p.DiffArgs) == 0 {
		return fmt.Errorf("preset %q: diffArgs required when supportsDiff is true", p.ID)
	}
	if p.SupportsMerge && len(p.MergeArgs) == 0 {
		return fmt.Errorf("preset %q: mergeArgs required when supportsMerge is true", p.ID)
	}
	return nil
}

// Tool is a detected or user-configured external diff/merge tool ready to
// launch.
type Tool struct {
	ID              string   `json:"id" yaml:"id"`
	Name            string   `json:"name" yaml:"name"`
	Path            string   `json:"path" yaml:"path"`
	SupportsDiff    bool     `json:"supportsDiff" yaml:"supportsDiff"`
	SupportsMerge   bool     `json:"supportsMerge" yaml:"supportsMerge"`
	DiffArgs        []string `json:"diffArgs,omitempty" yaml:"diffArgs,omitempty"`
	MergeArgs       []string `json:"mergeArgs,omitempty" yaml:"mergeArgs,omitempty"`
	CustomDiffArgs  string   `json:"customDiffArgs,omitempty" yaml:"customDiffArgs,omitempty"`
	CustomMergeArgs string   `json:"customMergeArgs,omitempty" yaml:"customMergeArgs,omitempty"`
	// Run optionally overrides the runner used by LaunchDiff and LaunchMerge.
	// Tests inject a stub so no GUI application is spawned.
	Run Runner `json:"-" yaml:"-"`
}

// Catalog lists popular external diff and merge tools in preference order,
// matching Fork's built-in tool presets plus a Custom template.
var Catalog = []Preset{
	{
		ID:            "vscode",
		Name:          "Visual Studio Code",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"--wait", "--diff", "$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"--wait", "--merge", "$REMOTE", "$LOCAL", "$BASE", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"code"},
			Paths: []string{
				"/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code",
				"$HOME/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"code"},
			Paths: []string{
				"$LocalAppData/Programs/Microsoft VS Code/bin/code.cmd",
				"$ProgramFiles/Microsoft VS Code/bin/code.cmd",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"code"},
			Paths:    []string{"/usr/bin/code", "/usr/local/bin/code"},
		},
	},
	{
		ID:            "cursor",
		Name:          "Cursor",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"--wait", "--diff", "$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"--wait", "--merge", "$REMOTE", "$LOCAL", "$BASE", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"cursor"},
			Paths: []string{
				"/Applications/Cursor.app/Contents/Resources/app/bin/cursor",
				"$HOME/Applications/Cursor.app/Contents/Resources/app/bin/cursor",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"cursor"},
			Paths: []string{
				"$LocalAppData/Programs/cursor/resources/app/bin/cursor.cmd",
				"$LocalAppData/Programs/cursor/Cursor.exe",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"cursor"},
			Paths:    []string{"/usr/bin/cursor", "/usr/local/bin/cursor"},
		},
	},
	{
		ID:            "beyond-compare",
		Name:          "Beyond Compare",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"$LOCAL", "$REMOTE", "$BASE", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"bcomp"},
			Paths: []string{
				"/usr/local/bin/bcomp",
				"/Applications/Beyond Compare.app/Contents/MacOS/bcomp",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"BComp", "bcomp"},
			Paths: []string{
				"$ProgramFiles/Beyond Compare 5/BComp.exe",
				"$ProgramFiles/Beyond Compare 4/BComp.exe",
				"$ProgramFilesX86/Beyond Compare 4/BComp.exe",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"bcomp", "bcompare"},
			Paths:    []string{"/usr/bin/bcomp", "/usr/bin/bcompare"},
		},
	},
	{
		ID:            "kaleidoscope",
		Name:          "Kaleidoscope",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"--merge", "--output", "$MERGED", "--base", "$BASE", "--", "$LOCAL", "$REMOTE"},
		Darwin: PlatformCandidates{
			Commands: []string{"ksdiff"},
			Paths: []string{
				"/usr/local/bin/ksdiff",
				"/opt/homebrew/bin/ksdiff",
				"/Applications/Kaleidoscope.app/Contents/MacOS/ksdiff",
			},
		},
	},
	{
		ID:            "kdiff3",
		Name:          "KDiff3",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"$BASE", "$LOCAL", "$REMOTE", "-o", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"kdiff3"},
			Paths: []string{
				"/Applications/kdiff3.app/Contents/MacOS/kdiff3",
				"/opt/homebrew/bin/kdiff3",
				"/usr/local/bin/kdiff3",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"kdiff3"},
			Paths: []string{
				"$ProgramFiles/KDiff3/bin/kdiff3.exe",
				"$ProgramFiles/KDiff3/kdiff3.exe",
				"$ProgramFilesX86/KDiff3/kdiff3.exe",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"kdiff3"},
			Paths:    []string{"/usr/bin/kdiff3", "/usr/local/bin/kdiff3"},
		},
	},
	{
		ID:            "p4merge",
		Name:          "P4Merge",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"$BASE", "$LOCAL", "$REMOTE", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"p4merge"},
			Paths: []string{
				"/Applications/p4merge.app/Contents/MacOS/p4merge",
				"/Applications/p4merge.app/Contents/Resources/launchp4merge",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"p4merge"},
			Paths: []string{
				"$ProgramFiles/Perforce/p4merge.exe",
				"$ProgramFilesX86/Perforce/p4merge.exe",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"p4merge"},
			Paths:    []string{"/usr/bin/p4merge", "/usr/local/bin/p4merge"},
		},
	},
	{
		ID:            "meld",
		Name:          "Meld",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"$LOCAL", "$BASE", "$REMOTE", "--output", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"meld"},
			Paths: []string{
				"/Applications/Meld.app/Contents/MacOS/Meld",
				"/opt/homebrew/bin/meld",
				"/usr/local/bin/meld",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"meld", "Meld"},
			Paths: []string{
				"$ProgramFiles/Meld/Meld.exe",
				"$ProgramFilesX86/Meld/Meld.exe",
				"$LocalAppData/Programs/Meld/Meld.exe",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"meld"},
			Paths:    []string{"/usr/bin/meld", "/usr/local/bin/meld"},
		},
	},
	{
		ID:            "winmerge",
		Name:          "WinMerge",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"-u", "-e", "$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"-u", "-e", "$LOCAL", "$BASE", "$REMOTE", "-o", "$MERGED"},
		Windows: PlatformCandidates{
			Commands: []string{"WinMergeU"},
			Paths: []string{
				"$ProgramFiles/WinMerge/WinMergeU.exe",
				"$ProgramFilesX86/WinMerge/WinMergeU.exe",
				"$LocalAppData/Programs/WinMerge/WinMergeU.exe",
			},
		},
	},
	{
		ID:            "sublime-merge",
		Name:          "Sublime Merge",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"mergetool", "$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"mergetool", "$BASE", "$LOCAL", "$REMOTE", "-o", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"smerge"},
			Paths: []string{
				"/Applications/Sublime Merge.app/Contents/SharedSupport/bin/smerge",
				"/usr/local/bin/smerge",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"smerge"},
			Paths: []string{
				"$ProgramFiles/Sublime Merge/smerge.exe",
			},
		},
		Linux: PlatformCandidates{
			Commands: []string{"smerge"},
			Paths:    []string{"/usr/bin/smerge", "/opt/sublime_merge/sublime_merge"},
		},
	},
	{
		ID:            "araxis-merge",
		Name:          "Araxis Merge",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"-wait", "-2", "$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"-wait", "-a2", "-3", "$BASE", "$LOCAL", "$REMOTE", "$MERGED"},
		Darwin: PlatformCandidates{
			Commands: []string{"compare"},
			Paths: []string{
				"/Applications/Araxis Merge.app/Contents/Utilities/compare",
				"/usr/local/bin/compare",
			},
		},
		Windows: PlatformCandidates{
			Commands: []string{"Compare"},
			Paths: []string{
				"$ProgramFiles/Araxis/Araxis Merge/Compare.exe",
				"$ProgramFilesX86/Araxis/Araxis Merge/Compare.exe",
			},
		},
	},
	{
		ID:            CustomID,
		Name:          "Custom",
		SupportsDiff:  true,
		SupportsMerge: true,
		DiffArgs:      []string{"$LOCAL", "$REMOTE"},
		MergeArgs:     []string{"$BASE", "$LOCAL", "$REMOTE", "$MERGED"},
	},
}

// PresetByID looks up a built-in preset by its ID.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Catalog {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// DiffPresets returns all presets that support external diffing.
func DiffPresets() []Preset {
	var out []Preset
	for _, p := range Catalog {
		if p.SupportsDiff {
			out = append(out, p)
		}
	}
	return out
}

// MergePresets returns all presets that support external 3-way merging.
func MergePresets() []Preset {
	var out []Preset
	for _, p := range Catalog {
		if p.SupportsMerge {
			out = append(out, p)
		}
	}
	return out
}

// CustomTool constructs a user-configured Tool from an executable path and
// optional custom argument templates.
func CustomTool(name, execPath, diffArgsTemplate, mergeArgsTemplate string) Tool {
	if strings.TrimSpace(name) == "" {
		name = "Custom"
	}
	return Tool{
		ID:              CustomID,
		Name:            strings.TrimSpace(name),
		Path:            strings.TrimSpace(execPath),
		SupportsDiff:    true,
		SupportsMerge:   true,
		DiffArgs:        []string{"$LOCAL", "$REMOTE"},
		MergeArgs:       []string{"$BASE", "$LOCAL", "$REMOTE", "$MERGED"},
		CustomDiffArgs:  strings.TrimSpace(diffArgsTemplate),
		CustomMergeArgs: strings.TrimSpace(mergeArgsTemplate),
	}
}

func cloneStrings(src []string) []string {
	if len(src) == 0 {
		return nil
	}
	dst := make([]string, len(src))
	copy(dst, src)
	return dst
}

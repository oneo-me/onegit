// Package customcmd implements Onegit's custom commands data model,
// persistence, Fork custom-commands.json import, variable expansion and
// cross-platform execution engine.
package customcmd

import (
	"errors"
	"fmt"
	"strings"
)

// ActionType describes what a custom command executes.
type ActionType string

const (
	// ActionShell runs a shell script in the repository or worktree directory.
	ActionShell ActionType = "shell"
	// ActionURL opens an interpolated HTTP/HTTPS URL.
	ActionURL ActionType = "url"
)

// Valid reports whether a is a supported action type.
func (a ActionType) Valid() bool {
	return a == ActionShell || a == ActionURL
}

// TargetType describes where in the UI a custom command applies.
type TargetType string

const (
	TargetRepository TargetType = "repository"
	TargetCommit     TargetType = "commit"
	TargetRef        TargetType = "ref"
	TargetBranch     TargetType = "branch"
	TargetTag        TargetType = "tag"
	TargetStash      TargetType = "stash"
	TargetFile       TargetType = "file"
)

// AllTargets returns every supported target type in display order.
func AllTargets() []TargetType {
	return []TargetType{
		TargetRepository,
		TargetCommit,
		TargetRef,
		TargetBranch,
		TargetTag,
		TargetStash,
		TargetFile,
	}
}

// Valid reports whether t is a supported target type.
func (t TargetType) Valid() bool {
	switch t {
	case TargetRepository, TargetCommit, TargetRef, TargetBranch, TargetTag, TargetStash, TargetFile:
		return true
	}
	return false
}

// InputType describes the UI control shown when prompting for an input field.
type InputType string

const (
	// InputText prompts for free-form text.
	InputText InputType = "text"
	// InputSelect prompts to choose one value from Options.
	InputSelect InputType = "select"
	// InputBranch prompts to pick a branch name.
	InputBranch InputType = "branch"
	// InputRef prompts to pick any Git ref (branch, remote branch, or tag).
	InputRef InputType = "ref"
	// InputFile prompts to pick a file path.
	InputFile InputType = "file"
)

// Valid reports whether t is a supported input field type.
func (t InputType) Valid() bool {
	switch t {
	case "", InputText, InputSelect, InputBranch, InputRef, InputFile:
		return true
	}
	return false
}

// ShellType selects the shell used to execute shell commands.
type ShellType string

const (
	// ShellAuto uses /bin/sh on Unix and cmd.exe on Windows.
	ShellAuto ShellType = ""
	// ShellSH uses /bin/sh -c.
	ShellSH ShellType = "sh"
	// ShellBash uses bash -c.
	ShellBash ShellType = "bash"
	// ShellCmd uses Windows cmd.exe /c.
	ShellCmd ShellType = "cmd"
	// ShellPowerShell uses Windows PowerShell.
	ShellPowerShell ShellType = "powershell"
	// ShellPWSH uses PowerShell 7+ (pwsh).
	ShellPWSH ShellType = "pwsh"
)

// Valid reports whether s is a supported shell selector.
func (s ShellType) Valid() bool {
	switch s {
	case ShellAuto, ShellSH, ShellBash, ShellCmd, ShellPowerShell, ShellPWSH:
		return true
	}
	return false
}

// InputField defines a dynamic prompt shown before running a command.
type InputField struct {
	Name    string    `json:"name" yaml:"name"`
	Label   string    `json:"label,omitempty" yaml:"label,omitempty"`
	Type    InputType `json:"type,omitempty" yaml:"type,omitempty"`
	Default string    `json:"default,omitempty" yaml:"default,omitempty"`
	Options []string  `json:"options,omitempty" yaml:"options,omitempty"`
}

// Normalized returns a copy of f with trimmed names and default type applied.
func (f InputField) Normalized() InputField {
	f.Name = strings.TrimSpace(f.Name)
	f.Label = strings.TrimSpace(f.Label)
	if f.Type == "" {
		f.Type = InputText
	}
	if len(f.Options) > 0 {
		opts := make([]string, len(f.Options))
		copy(opts, f.Options)
		f.Options = opts
	}
	return f
}

// Command defines a user-configurable shell or URL command.
type Command struct {
	ID          string       `json:"id" yaml:"id"`
	Name        string       `json:"name" yaml:"name"`
	Action      ActionType   `json:"action" yaml:"action"`
	Target      TargetType   `json:"target" yaml:"target"`
	Script      string       `json:"script" yaml:"script"`
	Shell       ShellType    `json:"shell,omitempty" yaml:"shell,omitempty"`
	WaitForExit bool         `json:"waitForExit,omitempty" yaml:"waitForExit,omitempty"`
	ShowOutput  bool         `json:"showOutput,omitempty" yaml:"showOutput,omitempty"`
	Shortcut    string       `json:"shortcut,omitempty" yaml:"shortcut,omitempty"`
	Disabled    bool         `json:"disabled,omitempty" yaml:"disabled,omitempty"`
	Inputs      []InputField `json:"inputs,omitempty" yaml:"inputs,omitempty"`
}

// Normalized returns a copy of c with whitespace trimmed and default field
// values populated.
func (c Command) Normalized() Command {
	c.ID = strings.TrimSpace(c.ID)
	c.Name = strings.TrimSpace(c.Name)
	c.Shortcut = strings.TrimSpace(c.Shortcut)
	if c.Action == "" {
		c.Action = ActionShell
	}
	if c.Target == "" {
		c.Target = TargetRepository
	}
	if len(c.Inputs) > 0 {
		inputs := make([]InputField, len(c.Inputs))
		for i, in := range c.Inputs {
			inputs[i] = in.Normalized()
		}
		c.Inputs = inputs
	}
	return c
}

// Validate checks that c has valid identifiers, action, target, shell, script
// and input definitions.
func (c Command) Validate() error {
	if strings.TrimSpace(c.ID) == "" {
		return errors.New("custom command id is required")
	}
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("custom command %q: name is required", c.ID)
	}
	if !c.Action.Valid() {
		return fmt.Errorf("custom command %q: unsupported action %q", c.ID, c.Action)
	}
	if !c.Target.Valid() {
		return fmt.Errorf("custom command %q: unsupported target %q", c.ID, c.Target)
	}
	if strings.TrimSpace(c.Script) == "" {
		return fmt.Errorf("custom command %q: script is required", c.ID)
	}
	if c.Action == ActionShell && !c.Shell.Valid() {
		return fmt.Errorf("custom command %q: unsupported shell %q", c.ID, c.Shell)
	}
	seenInputs := make(map[string]struct{}, len(c.Inputs))
	for _, in := range c.Inputs {
		name := strings.TrimSpace(in.Name)
		if name == "" {
			return fmt.Errorf("custom command %q: input field name is required", c.ID)
		}
		if !in.Type.Valid() {
			return fmt.Errorf("custom command %q: input %q has unsupported type %q", c.ID, name, in.Type)
		}
		if _, dup := seenInputs[name]; dup {
			return fmt.Errorf("custom command %q: duplicate input field %q", c.ID, name)
		}
		seenInputs[name] = struct{}{}
	}
	return nil
}

// MatchesTarget reports whether c applies to target. Commands targeting
// TargetRef match refs, branches and tags.
func (c Command) MatchesTarget(target TargetType) bool {
	if c.Target == target {
		return true
	}
	if c.Target == TargetRef && (target == TargetBranch || target == TargetTag) {
		return true
	}
	return false
}

// FilterByTarget returns enabled commands matching target, preserving order.
func FilterByTarget(commands []Command, target TargetType) []Command {
	var matched []Command
	for _, cmd := range commands {
		if cmd.Disabled {
			continue
		}
		if cmd.MatchesTarget(target) {
			matched = append(matched, cmd)
		}
	}
	return matched
}

// FindByID locates a command by ID.
func FindByID(commands []Command, id string) (Command, bool) {
	for _, cmd := range commands {
		if cmd.ID == id {
			return cmd, true
		}
	}
	return Command{}, false
}

// DefaultTemplates returns sensible starter custom command templates that users
// can enable or copy into their configuration. All templates are disabled by
// default and non-destructive.
func DefaultTemplates() []Command {
	return []Command{
		{
			ID:          "git-status-short",
			Name:        "Git Status Summary",
			Action:      ActionShell,
			Target:      TargetRepository,
			Script:      "git status -sb",
			WaitForExit: true,
			ShowOutput:  true,
			Disabled:    true,
		},
		{
			ID:          "git-search-commits",
			Name:        "Search Commit Messages",
			Action:      ActionShell,
			Target:      TargetRepository,
			Script:      "git log --oneline -n 30 --grep=${input:query}",
			WaitForExit: true,
			ShowOutput:  true,
			Disabled:    true,
			Inputs: []InputField{
				{
					Name:  "query",
					Label: "Search text",
					Type:  InputText,
				},
			},
		},
		{
			ID:          "git-commit-stat",
			Name:        "Show Commit Diff Stat",
			Action:      ActionShell,
			Target:      TargetCommit,
			Script:      "git show --stat ${sha}",
			WaitForExit: true,
			ShowOutput:  true,
			Disabled:    true,
		},
		{
			ID:          "git-archive-ref",
			Name:        "Export Ref Archive",
			Action:      ActionShell,
			Target:      TargetRef,
			Script:      "git archive --format=${input:format} -o ${input:output} ${ref}",
			WaitForExit: true,
			ShowOutput:  true,
			Disabled:    true,
			Inputs: []InputField{
				{
					Name:    "format",
					Label:   "Archive format",
					Type:    InputSelect,
					Default: "zip",
					Options: []string{"zip", "tar.gz"},
				},
				{
					Name:    "output",
					Label:   "Output path",
					Type:    InputFile,
					Default: "archive.zip",
				},
			},
		},
		{
			ID:          "git-file-log",
			Name:        "Recent File History",
			Action:      ActionShell,
			Target:      TargetFile,
			Script:      "git log --oneline -n 20 -- ${file}",
			WaitForExit: true,
			ShowOutput:  true,
			Disabled:    true,
		},
		{
			ID:       "open-commit-web",
			Name:     "Open Commit in Browser",
			Action:   ActionURL,
			Target:   TargetCommit,
			Script:   "https://github.com/${input:owner}/${input:repo}/commit/${sha}",
			Disabled: true,
			Inputs: []InputField{
				{Name: "owner", Label: "Repository owner", Type: InputText},
				{Name: "repo", Label: "Repository name", Type: InputText},
			},
		},
	}
}

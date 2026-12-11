package customcmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// CurrentVersion is the schema version written by Save.
const CurrentVersion = 1

// File is the persisted on-disk representation of custom commands.
type File struct {
	Version  int       `json:"version" yaml:"version"`
	Commands []Command `json:"commands" yaml:"commands"`
}

// Load reads custom commands from path (YAML or JSON). A missing file returns
// nil, nil. Both the versioned object format ({version, commands}) and a bare
// list of commands are accepted.
func Load(path string) ([]Command, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, nil
	}
	return unmarshalCommandsYAML(data)
}

func unmarshalCommandsYAML(data []byte) ([]Command, error) {
	var node yaml.Node
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, err
	}
	if len(node.Content) == 0 {
		return nil, nil
	}
	root := node.Content[0]

	var cmds []Command
	switch root.Kind {
	case yaml.SequenceNode:
		if err := root.Decode(&cmds); err != nil {
			return nil, err
		}
	case yaml.MappingNode:
		var f File
		if err := root.Decode(&f); err != nil {
			return nil, err
		}
		cmds = f.Commands
	default:
		return nil, fmt.Errorf("unexpected custom commands document kind %d", root.Kind)
	}
	return normalizeAndValidate(cmds)
}

func normalizeAndValidate(cmds []Command) ([]Command, error) {
	if len(cmds) == 0 {
		return nil, nil
	}
	out := make([]Command, len(cmds))
	seenIDs := make(map[string]struct{}, len(cmds))
	for i, cmd := range cmds {
		cmd = cmd.Normalized()
		if err := cmd.Validate(); err != nil {
			return nil, err
		}
		if _, dup := seenIDs[cmd.ID]; dup {
			return nil, fmt.Errorf("duplicate custom command id %q", cmd.ID)
		}
		seenIDs[cmd.ID] = struct{}{}
		out[i] = cmd
	}
	return out, nil
}

// Save validates and writes commands to path as YAML using an atomic temporary
// file, fsync, close and rename.
func Save(path string, commands []Command) error {
	normalized, err := normalizeAndValidate(commands)
	if err != nil {
		return err
	}
	doc := File{
		Version:  CurrentVersion,
		Commands: normalized,
	}
	data, err := yaml.Marshal(doc)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data)
}

// MarshalJSON encodes commands in the versioned JSON format suitable for
// exporting and sharing.
func MarshalJSON(commands []Command) ([]byte, error) {
	normalized, err := normalizeAndValidate(commands)
	if err != nil {
		return nil, err
	}
	doc := File{
		Version:  CurrentVersion,
		Commands: normalized,
	}
	return json.MarshalIndent(doc, "", "  ")
}

// UnmarshalJSON decodes commands from either Onegit's versioned JSON object or
// a bare JSON array of Command objects.
func UnmarshalJSON(data []byte) ([]Command, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, nil
	}
	var cmds []Command
	if trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &cmds); err != nil {
			return nil, err
		}
	} else {
		var doc File
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			return nil, err
		}
		cmds = doc.Commands
	}
	return normalizeAndValidate(cmds)
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".onegit-customcmd-*")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ImportResult holds commands converted by an importer along with non-fatal
// best-effort warnings.
type ImportResult struct {
	Commands []Command
	Warnings []string
}

// ImportForkFile reads a Fork custom-commands.json file from path and converts
// its commands into Onegit's format.
func ImportForkFile(path string) (ImportResult, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ImportResult{}, err
	}
	return ImportForkJSON(data)
}

// ImportForkJSON parses Fork's custom-commands.json (v2 object or v1 array)
// on a best-effort basis so users migrating from Fork can bring their commands
// into Onegit.
func ImportForkJSON(data []byte) (ImportResult, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return ImportResult{}, nil
	}

	var rawCommands []json.RawMessage
	switch trimmed[0] {
	case '[':
		if err := json.Unmarshal(trimmed, &rawCommands); err != nil {
			return ImportResult{}, fmt.Errorf("parse fork custom commands array: %w", err)
		}
	case '{':
		var doc forkFile
		if err := json.Unmarshal(trimmed, &doc); err != nil {
			return ImportResult{}, fmt.Errorf("parse fork custom commands: %w", err)
		}
		rawCommands = doc.Commands
	default:
		return ImportResult{}, errors.New("invalid fork custom commands json")
	}

	var result ImportResult
	usedIDs := make(map[string]int, len(rawCommands))

	for idx, raw := range rawCommands {
		var fc forkCommand
		if err := json.Unmarshal(raw, &fc); err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("command #%d: skipped invalid entry: %v", idx+1, err))
			continue
		}
		cmd, warns, ok := convertForkCommand(fc, idx, usedIDs)
		result.Warnings = append(result.Warnings, warns...)
		if !ok {
			continue
		}
		result.Commands = append(result.Commands, cmd)
	}
	return result, nil
}

type forkFile struct {
	Version  int               `json:"version"`
	Commands []json.RawMessage `json:"commands"`
}

type forkCommand struct {
	ID          string          `json:"id"`
	UID         string          `json:"uid"`
	Reference   string          `json:"reference"`
	Name        string          `json:"name"`
	Target      string          `json:"target"`
	Shortcut    string          `json:"shortcut"`
	Script      string          `json:"script"`
	URL         string          `json:"url"`
	WaitForExit *bool           `json:"waitForExit"`
	ShowOutput  *bool           `json:"showOutput"`
	Disabled    bool            `json:"disabled"`
	Action      json.RawMessage `json:"action"`
	UI          *forkUI         `json:"ui"`
	Inputs      []forkControl   `json:"inputs"`
	Parameters  []forkControl   `json:"parameters"`
}

type forkAction struct {
	Type        string          `json:"type"`
	Script      string          `json:"script"`
	Command     string          `json:"command"`
	Path        string          `json:"path"`
	Args        json.RawMessage `json:"args"`
	Arguments   json.RawMessage `json:"arguments"`
	URL         string          `json:"url"`
	WaitForExit *bool           `json:"waitForExit"`
	ShowOutput  *bool           `json:"showOutput"`
	Output      string          `json:"output"`
	Shell       string          `json:"shell"`
}

type forkUI struct {
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Controls    []forkControl `json:"controls"`
	Inputs      []forkControl `json:"inputs"`
	Fields      []forkControl `json:"fields"`
}

type forkControl struct {
	Type     string   `json:"type"`
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Variable string   `json:"variable"`
	Title    string   `json:"title"`
	Label    string   `json:"label"`
	Value    string   `json:"value"`
	Default  string   `json:"default"`
	Values   []string `json:"values"`
	Options  []string `json:"options"`
	Items    []string `json:"items"`
}

func convertForkCommand(fc forkCommand, idx int, usedIDs map[string]int) (Command, []string, bool) {
	var warns []string
	name := strings.TrimSpace(fc.Name)
	if name == "" {
		name = fmt.Sprintf("Imported Command %d", idx+1)
		warns = append(warns, fmt.Sprintf("command #%d: missing name, using %q", idx+1, name))
	}

	var fa forkAction
	var actionKind string
	if len(bytes.TrimSpace(fc.Action)) > 0 {
		trimmed := bytes.TrimSpace(fc.Action)
		if trimmed[0] == '"' {
			_ = json.Unmarshal(trimmed, &actionKind)
		} else if err := json.Unmarshal(trimmed, &fa); err != nil {
			warns = append(warns, fmt.Sprintf("command %q: skipped invalid action: %v", name, err))
			return Command{}, warns, false
		}
	}
	if fa.Type != "" {
		actionKind = fa.Type
	}

	action, shell, script, actionErr := mapForkAction(actionKind, fa, fc)
	if actionErr != nil {
		warns = append(warns, fmt.Sprintf("command %q: skipped (%v)", name, actionErr))
		return Command{}, warns, false
	}

	target, targetWarn := mapForkTarget(fc.Target)
	if targetWarn != "" {
		warns = append(warns, fmt.Sprintf("command %q: %s", name, targetWarn))
	}

	waitForExit := false
	if fa.WaitForExit != nil {
		waitForExit = *fa.WaitForExit
	} else if fc.WaitForExit != nil {
		waitForExit = *fc.WaitForExit
	}

	showOutput := false
	if fa.ShowOutput != nil {
		showOutput = *fa.ShowOutput
	} else if fc.ShowOutput != nil {
		showOutput = *fc.ShowOutput
	} else if strings.EqualFold(fa.Output, "show") || strings.EqualFold(fa.Output, "dialog") || strings.EqualFold(fa.Output, "window") {
		showOutput = true
	}
	if showOutput {
		waitForExit = true
	}

	controls := collectForkControls(fc)
	inputs, inputWarns := convertForkControls(name, controls)
	warns = append(warns, inputWarns...)

	rawID := firstNonEmpty(fc.ID, fc.UID, fc.Reference)
	id := uniqueSlugID(rawID, name, idx, usedIDs)

	cmd := Command{
		ID:          id,
		Name:        name,
		Action:      action,
		Target:      target,
		Script:      script,
		Shell:       shell,
		WaitForExit: waitForExit,
		ShowOutput:  showOutput,
		Shortcut:    strings.TrimSpace(fc.Shortcut),
		Disabled:    fc.Disabled,
		Inputs:      inputs,
	}.Normalized()

	if err := cmd.Validate(); err != nil {
		warns = append(warns, fmt.Sprintf("command %q: skipped (%v)", name, err))
		return Command{}, warns, false
	}
	return cmd, warns, true
}

func mapForkAction(kind string, fa forkAction, fc forkCommand) (ActionType, ShellType, string, error) {
	lower := strings.ToLower(strings.TrimSpace(kind))
	switch lower {
	case "url", "openurl", "open-url", "open_url", "web", "browser":
		u := strings.TrimSpace(firstNonEmpty(fa.URL, fa.Script, fc.URL, fc.Script))
		if u == "" {
			return "", "", "", errors.New("empty URL")
		}
		return ActionURL, ShellAuto, u, nil

	case "process", "exec", "executable":
		exe := strings.TrimSpace(firstNonEmpty(fa.Path, fa.Command))
		args := parseForkArgs(firstRawNonEmpty(fa.Args, fa.Arguments))
		script := combineProcessCommand(exe, args)
		if script == "" {
			script = strings.TrimSpace(firstNonEmpty(fa.Script, fc.Script))
		}
		if script == "" {
			return "", "", "", errors.New("empty process path or script")
		}
		return ActionShell, mapForkShell(fa.Shell), script, nil

	case "", "sh", "shell", "script", "bash", "zsh", "cmd", "powershell", "pwsh":
		// If no action type was provided and only a URL is set, treat as URL.
		if lower == "" && strings.TrimSpace(firstNonEmpty(fa.Script, fa.Command, fc.Script)) == "" {
			if u := strings.TrimSpace(firstNonEmpty(fa.URL, fc.URL)); u != "" {
				return ActionURL, ShellAuto, u, nil
			}
		}
		script := strings.TrimSpace(firstNonEmpty(fa.Script, fa.Command, fc.Script))
		if script == "" && strings.TrimSpace(fa.Path) != "" {
			args := parseForkArgs(firstRawNonEmpty(fa.Args, fa.Arguments))
			script = combineProcessCommand(strings.TrimSpace(fa.Path), args)
		}
		if script == "" {
			return "", "", "", errors.New("empty script")
		}
		shell := mapForkShell(firstNonEmpty(fa.Shell, lower))
		return ActionShell, shell, script, nil

	default:
		// Best-effort fallback when Fork adds a new shell-like action type.
		if u := strings.TrimSpace(firstNonEmpty(fa.URL, fc.URL)); u != "" {
			return ActionURL, ShellAuto, u, nil
		}
		if script := strings.TrimSpace(firstNonEmpty(fa.Script, fa.Command, fc.Script)); script != "" {
			return ActionShell, ShellAuto, script, nil
		}
		return "", "", "", fmt.Errorf("unsupported fork action type %q", kind)
	}
}

func mapForkShell(s string) ShellType {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "bash":
		return ShellBash
	case "cmd", "cmd.exe":
		return ShellCmd
	case "powershell", "powershell.exe":
		return ShellPowerShell
	case "pwsh", "pwsh.exe":
		return ShellPWSH
	default:
		// Map "sh", "shell", "script", "zsh", or empty to ShellAuto so commands
		// remain portable across macOS, Linux and Windows.
		return ShellAuto
	}
}

func mapForkTarget(raw string) (TargetType, string) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "")
	norm = strings.ReplaceAll(norm, "-", "")
	switch norm {
	case "", "repository", "repo":
		return TargetRepository, ""
	case "commit", "revision":
		return TargetCommit, ""
	case "ref", "reference":
		return TargetRef, ""
	case "branch", "localbranch", "remotebranch":
		return TargetBranch, ""
	case "tag":
		return TargetTag, ""
	case "stash":
		return TargetStash, ""
	case "file", "files", "filechange", "filechanges":
		return TargetFile, ""
	default:
		return TargetRepository, fmt.Sprintf("unrecognized target %q mapped to %q", raw, TargetRepository)
	}
}

func collectForkControls(fc forkCommand) []forkControl {
	var controls []forkControl
	if fc.UI != nil {
		controls = append(controls, fc.UI.Controls...)
		controls = append(controls, fc.UI.Inputs...)
		controls = append(controls, fc.UI.Fields...)
	}
	controls = append(controls, fc.Inputs...)
	controls = append(controls, fc.Parameters...)
	return controls
}

func convertForkControls(cmdName string, controls []forkControl) ([]InputField, []string) {
	if len(controls) == 0 {
		return nil, nil
	}
	var fields []InputField
	var warns []string
	seen := make(map[string]struct{}, len(controls))
	for i, ctrl := range controls {
		name := strings.TrimSpace(firstNonEmpty(ctrl.ID, ctrl.Name, ctrl.Variable))
		if name == "" {
			warns = append(warns, fmt.Sprintf("command %q: skipped unnamed input #%d", cmdName, i+1))
			continue
		}
		if _, dup := seen[name]; dup {
			warns = append(warns, fmt.Sprintf("command %q: skipped duplicate input %q", cmdName, name))
			continue
		}
		seen[name] = struct{}{}

		inType, typeWarn := mapForkInputType(ctrl.Type)
		if typeWarn != "" {
			warns = append(warns, fmt.Sprintf("command %q: input %q: %s", cmdName, name, typeWarn))
		}
		label := strings.TrimSpace(firstNonEmpty(ctrl.Title, ctrl.Label))
		def := firstNonEmpty(ctrl.Default, ctrl.Value)
		opts := firstSliceNonEmpty(ctrl.Options, ctrl.Values, ctrl.Items)
		fields = append(fields, InputField{
			Name:    name,
			Label:   label,
			Type:    inType,
			Default: def,
			Options: opts,
		}.Normalized())
	}
	return fields, warns
}

func mapForkInputType(raw string) (InputType, string) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "_", "")
	norm = strings.ReplaceAll(norm, "-", "")
	switch norm {
	case "", "text", "textbox", "string", "input", "password":
		return InputText, ""
	case "select", "dropdown", "combo", "combobox", "list":
		return InputSelect, ""
	case "branch", "localbranch", "remotebranch":
		return InputBranch, ""
	case "ref", "reference", "tag":
		return InputRef, ""
	case "file", "filepath", "path", "folder", "directory":
		return InputFile, ""
	default:
		return InputText, fmt.Sprintf("unrecognized input type %q mapped to %q", raw, InputText)
	}
}

func parseForkArgs(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	if trimmed[0] == '[' {
		var parts []string
		if err := json.Unmarshal(trimmed, &parts); err == nil {
			quoted := make([]string, 0, len(parts))
			for _, p := range parts {
				if p == "" {
					continue
				}
				if strings.ContainsAny(p, " \t") && !(strings.HasPrefix(p, "\"") && strings.HasSuffix(p, "\"")) {
					quoted = append(quoted, `"`+p+`"`)
				} else {
					quoted = append(quoted, p)
				}
			}
			return strings.Join(quoted, " ")
		}
	}
	return ""
}

func combineProcessCommand(exe, args string) string {
	exe = strings.TrimSpace(exe)
	args = strings.TrimSpace(args)
	if exe == "" {
		return args
	}
	if strings.ContainsAny(exe, " \t") && !(strings.HasPrefix(exe, "\"") && strings.HasSuffix(exe, "\"")) {
		exe = `"` + exe + `"`
	}
	if args == "" {
		return exe
	}
	return exe + " " + args
}

func uniqueSlugID(rawID, name string, idx int, used map[string]int) string {
	base := slugify(rawID)
	if base == "" {
		base = slugify(name)
	}
	if base == "" {
		base = fmt.Sprintf("fork-cmd-%d", idx+1)
	}
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}
	candidate := fmt.Sprintf("%s-%d", base, count+1)
	for used[candidate] > 0 {
		count++
		candidate = fmt.Sprintf("%s-%d", base, count+1)
	}
	used[candidate] = 1
	return candidate
}

func slugify(s string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(strings.ToLower(s)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == '.' || unicode.IsSpace(r) || r == '/':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func firstRawNonEmpty(values ...json.RawMessage) json.RawMessage {
	for _, v := range values {
		t := bytes.TrimSpace(v)
		if len(t) > 0 && !bytes.Equal(t, []byte("null")) {
			return t
		}
	}
	return nil
}

func firstSliceNonEmpty(slices ...[]string) []string {
	for _, s := range slices {
		if len(s) > 0 {
			cp := make([]string, len(s))
			copy(cp, s)
			return cp
		}
	}
	return nil
}

package customcmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestDefaultTemplatesValidate(t *testing.T) {
	templates := DefaultTemplates()
	if len(templates) == 0 {
		t.Fatal("DefaultTemplates returned empty slice")
	}
	seen := map[string]bool{}
	for _, cmd := range templates {
		if err := cmd.Validate(); err != nil {
			t.Errorf("template %q failed validation: %v", cmd.ID, err)
		}
		if !cmd.Disabled {
			t.Errorf("template %q should be disabled by default", cmd.ID)
		}
		if seen[cmd.ID] {
			t.Errorf("duplicate template id %q", cmd.ID)
		}
		seen[cmd.ID] = true
	}
}

func TestCommandValidationAndTargetFiltering(t *testing.T) {
	valid := Command{
		ID:     "show-stat",
		Name:   "Show Stat",
		Action: ActionShell,
		Target: TargetCommit,
		Script: "git show --stat ${sha}",
		Inputs: []InputField{
			{Name: "extra", Label: "Extra", Type: InputText},
			{Name: "mode", Label: "Mode", Type: InputSelect, Options: []string{"short", "full"}},
		},
	}
	if err := valid.Validate(); err != nil {
		t.Fatalf("unexpected validation error: %v", err)
	}

	invalidCases := []struct {
		name string
		cmd  Command
	}{
		{"missing id", Command{Name: "A", Action: ActionShell, Target: TargetRepository, Script: "echo ok"}},
		{"missing name", Command{ID: "a", Action: ActionShell, Target: TargetRepository, Script: "echo ok"}},
		{"bad action", Command{ID: "a", Name: "A", Action: "ftp", Target: TargetRepository, Script: "echo ok"}},
		{"bad target", Command{ID: "a", Name: "A", Action: ActionShell, Target: "unknown", Script: "echo ok"}},
		{"empty script", Command{ID: "a", Name: "A", Action: ActionShell, Target: TargetRepository, Script: "   "}},
		{"bad shell", Command{ID: "a", Name: "A", Action: ActionShell, Target: TargetRepository, Script: "echo ok", Shell: "fish"}},
		{"empty input name", Command{ID: "a", Name: "A", Action: ActionShell, Target: TargetRepository, Script: "echo ok", Inputs: []InputField{{Label: "X"}}}},
		{"bad input type", Command{ID: "a", Name: "A", Action: ActionShell, Target: TargetRepository, Script: "echo ok", Inputs: []InputField{{Name: "x", Type: "color"}}}},
		{"duplicate input", Command{ID: "a", Name: "A", Action: ActionShell, Target: TargetRepository, Script: "echo ok", Inputs: []InputField{{Name: "x"}, {Name: "x"}}}},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.cmd.Validate(); err == nil {
				t.Errorf("expected validation error for %s", tc.name)
			}
		})
	}

	cmds := []Command{
		{ID: "repo", Name: "Repo", Action: ActionShell, Target: TargetRepository, Script: "echo repo"},
		{ID: "ref", Name: "Any Ref", Action: ActionShell, Target: TargetRef, Script: "echo ref"},
		{ID: "branch", Name: "Branch", Action: ActionShell, Target: TargetBranch, Script: "echo branch"},
		{ID: "tag", Name: "Tag", Action: ActionShell, Target: TargetTag, Script: "echo tag"},
		{ID: "disabled", Name: "Disabled", Action: ActionShell, Target: TargetBranch, Script: "echo off", Disabled: true},
	}

	branchCmds := FilterByTarget(cmds, TargetBranch)
	if len(branchCmds) != 2 || branchCmds[0].ID != "ref" || branchCmds[1].ID != "branch" {
		t.Fatalf("FilterByTarget(branch) = %+v, want [ref, branch]", branchCmds)
	}
	tagCmds := FilterByTarget(cmds, TargetTag)
	if len(tagCmds) != 2 || tagCmds[0].ID != "ref" || tagCmds[1].ID != "tag" {
		t.Fatalf("FilterByTarget(tag) = %+v, want [ref, tag]", tagCmds)
	}
	if _, ok := FindByID(cmds, "tag"); !ok {
		t.Fatal("FindByID failed to find tag")
	}
	if _, ok := FindByID(cmds, "missing"); ok {
		t.Fatal("FindByID unexpectedly found missing")
	}
}

func TestPersistenceYAMLAndJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "nested", "custom-commands.yaml")

	// Loading a missing file returns nil, nil.
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load missing file error: %v", err)
	}
	if len(loaded) != 0 {
		t.Fatalf("Load missing file returned %d commands, want 0", len(loaded))
	}

	want := []Command{
		{
			ID:          "status",
			Name:        "Status",
			Action:      ActionShell,
			Target:      TargetRepository,
			Script:      "git status -sb",
			WaitForExit: true,
			ShowOutput:  true,
			Shortcut:    "mod+shift+s",
		},
		{
			ID:     "open-pr",
			Name:   "Open Commit",
			Action: ActionURL,
			Target: TargetCommit,
			Script: "https://github.com/${input:org}/repo/commit/${sha}",
			Inputs: []InputField{
				{Name: "org", Label: "Organization", Type: InputText, Default: "oneo-me"},
				{Name: "env", Label: "Env", Type: InputSelect, Default: "prod", Options: []string{"dev", "prod"}},
				{Name: "target", Label: "Target branch", Type: InputBranch},
				{Name: "out", Label: "Output", Type: InputFile},
			},
		},
	}

	if err := Save(path, want); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	// Ensure no leftover temporary files remain after atomic rename.
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("ReadDir failed: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != "custom-commands.yaml" {
		t.Fatalf("unexpected files in dir after atomic save: %v", entries)
	}

	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("Load returned %d commands, want %d", len(got), len(want))
	}
	if got[0].ID != "status" || !got[0].WaitForExit || !got[0].ShowOutput || got[0].Shortcut != "mod+shift+s" {
		t.Fatalf("unexpected first loaded command: %+v", got[0])
	}
	if got[1].Action != ActionURL || len(got[1].Inputs) != 4 || got[1].Inputs[1].Options[1] != "prod" {
		t.Fatalf("unexpected second loaded command: %+v", got[1])
	}

	// Overwrite atomically with updated list.
	updated := want[:1]
	if err := Save(path, updated); err != nil {
		t.Fatalf("second Save failed: %v", err)
	}
	got, err = Load(path)
	if err != nil {
		t.Fatalf("second Load failed: %v", err)
	}
	if len(got) != 1 || got[0].ID != "status" {
		t.Fatalf("unexpected commands after overwrite: %+v", got)
	}

	// Duplicate IDs must be rejected on Save.
	if err := Save(path, []Command{want[0], want[0]}); err == nil {
		t.Fatal("expected error saving duplicate IDs")
	}

	// Bare YAML sequence is also loadable.
	barePath := filepath.Join(dir, "bare.yaml")
	bareYAML := "- id: bare-cmd\n  name: Bare\n  action: shell\n  target: file\n  script: echo ${file}\n"
	if err := os.WriteFile(barePath, []byte(bareYAML), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	bareLoaded, err := Load(barePath)
	if err != nil {
		t.Fatalf("Load bare sequence failed: %v", err)
	}
	if len(bareLoaded) != 1 || bareLoaded[0].ID != "bare-cmd" || bareLoaded[0].Target != TargetFile {
		t.Fatalf("unexpected bare load result: %+v", bareLoaded)
	}

	// JSON round-trip.
	encoded, err := MarshalJSON(want)
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	decoded, err := UnmarshalJSON(encoded)
	if err != nil {
		t.Fatalf("UnmarshalJSON failed: %v", err)
	}
	if len(decoded) != len(want) || decoded[1].ID != "open-pr" {
		t.Fatalf("JSON round-trip mismatch: %+v", decoded)
	}
}

func TestImportForkJSON(t *testing.T) {
	forkV2 := `{
		"version": 2,
		"commands": [
			{
				"name": "Open Commit on GitHub",
				"target": "revision",
				"shortcut": "Ctrl+Shift+O",
				"action": {
					"type": "openUrl",
					"url": "https://github.com/example/repo/commit/$sha"
				}
			},
			{
				"name": "Archive Branch",
				"target": "localBranch",
				"action": {
					"type": "sh",
					"script": "git archive --format=$fmt -o $out $branch",
					"waitForExit": true,
					"showOutput": true
				},
				"ui": {
					"title": "Archive Settings",
					"controls": [
						{
							"type": "combo",
							"id": "fmt",
							"title": "Format",
							"value": "zip",
							"values": ["zip", "tar.gz"]
						},
						{
							"type": "file",
							"id": "out",
							"title": "Destination"
						},
						{
							"type": "branch",
							"id": "base",
							"title": "Base Branch"
						}
					]
				}
			},
			{
				"name": "Open File in Tool",
				"target": "fileChange",
				"action": {
					"type": "process",
					"path": "C:\\Program Files\\Tool\\tool.exe",
					"args": ["--line", "10", "$filepath"]
				}
			},
			{
				"name": "Open File in Tool",
				"target": "submodule",
				"action": {
					"type": "shell",
					"script": "git status"
				}
			},
			{
				"name": "Broken Empty Script",
				"target": "repository",
				"action": {
					"type": "sh",
					"script": ""
				}
			}
		]
	}`

	res, err := ImportForkJSON([]byte(forkV2))
	if err != nil {
		t.Fatalf("ImportForkJSON failed: %v", err)
	}
	if len(res.Commands) != 4 {
		t.Fatalf("got %d imported commands, want 4 (warnings: %v)", len(res.Commands), res.Warnings)
	}
	if len(res.Warnings) < 2 {
		t.Fatalf("expected warnings for unknown target and empty script, got: %v", res.Warnings)
	}

	c0 := res.Commands[0]
	if c0.Action != ActionURL || c0.Target != TargetCommit || c0.Shortcut != "Ctrl+Shift+O" {
		t.Errorf("command 0 mismatch: %+v", c0)
	}
	if c0.Script != "https://github.com/example/repo/commit/$sha" {
		t.Errorf("command 0 script = %q", c0.Script)
	}

	c1 := res.Commands[1]
	if c1.Action != ActionShell || c1.Target != TargetBranch || !c1.WaitForExit || !c1.ShowOutput {
		t.Errorf("command 1 mismatch: %+v", c1)
	}
	if len(c1.Inputs) != 3 {
		t.Fatalf("command 1 inputs = %+v, want 3", c1.Inputs)
	}
	if c1.Inputs[0].Type != InputSelect || c1.Inputs[0].Default != "zip" || len(c1.Inputs[0].Options) != 2 {
		t.Errorf("input 0 mismatch: %+v", c1.Inputs[0])
	}
	if c1.Inputs[1].Type != InputFile || c1.Inputs[2].Type != InputBranch {
		t.Errorf("inputs 1/2 mismatch: %+v", c1.Inputs)
	}

	c2 := res.Commands[2]
	if c2.Target != TargetFile || !strings.Contains(c2.Script, `"C:\Program Files\Tool\tool.exe" --line 10 $filepath`) {
		t.Errorf("command 2 mismatch: %+v", c2)
	}

	// Duplicate name must produce distinct slug IDs and unrecognized target maps to repository.
	c3 := res.Commands[3]
	if c3.ID == c2.ID {
		t.Errorf("expected deduplicated ID for duplicate command name, both got %q", c3.ID)
	}
	if c3.Target != TargetRepository {
		t.Errorf("unknown target should map to repository, got %q", c3.Target)
	}

	// Also verify ImportForkFile and v1 array fallback.
	v1Path := filepath.Join(t.TempDir(), "custom-commands.json")
	v1 := `[{"name":"Quick Fetch","target":"repo","action":"shell","script":"git fetch --all"}]`
	if err := os.WriteFile(v1Path, []byte(v1), 0o600); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	v1Res, err := ImportForkFile(v1Path)
	if err != nil {
		t.Fatalf("ImportForkFile failed: %v", err)
	}
	if len(v1Res.Commands) != 1 || v1Res.Commands[0].Script != "git fetch --all" {
		t.Fatalf("v1 import mismatch: %+v", v1Res)
	}
}

func TestExpandPlaceholdersAndSafety(t *testing.T) {
	ctx := Context{
		RepoPath:      "/workspace/onegit",
		WorktreePath:  "/workspace/onegit-wt",
		Branch:        "feature/custom-cmd",
		SHA:           "0123456789abcdef0123456789abcdef01234567",
		ParentSHA:     "fedcba9876543210fedcba9876543210fedcba98",
		RefName:       "refs/heads/feature/custom-cmd",
		RemoteName:    "origin",
		FilePath:      "apps/onegit/main.go",
		SelectedFiles: []string{"apps/onegit/main.go", "apps/onegit/state.go"},
		UserInputs: map[string]string{
			"query":  "fix bug",
			"nested": "${repo} $sha", // must NOT be recursively expanded
		},
	}

	// Onegit ${...} placeholders.
	got, err := Expand("${repo}|${worktree}|${branch}|${sha}|${short_sha}|${parent_sha}|${ref}|${remote}|${file}|${input:query}", ctx)
	if err != nil {
		t.Fatalf("Expand failed: %v", err)
	}
	want := "/workspace/onegit|/workspace/onegit-wt|feature/custom-cmd|0123456789abcdef0123456789abcdef01234567|0123456|fedcba9876543210fedcba9876543210fedcba98|refs/heads/feature/custom-cmd|origin|apps/onegit/main.go|fix bug"
	if got != want {
		t.Fatalf("Expand =\n  %q\nwant:\n  %q", got, want)
	}

	// Fork $... placeholders + Fork-style user input reference ($query).
	gotFork, err := Expand("$repo|$sha|$branch|$path|$filepath|$query", ctx)
	if err != nil {
		t.Fatalf("Expand Fork syntax failed: %v", err)
	}
	wantFork := "/workspace/onegit|0123456789abcdef0123456789abcdef01234567|feature/custom-cmd|apps/onegit/main.go|apps/onegit/main.go|fix bug"
	if gotFork != wantFork {
		t.Fatalf("Expand Fork =\n  %q\nwant:\n  %q", gotFork, wantFork)
	}

	// $path falls back to WorktreePath when FilePath is empty.
	repoOnlyCtx := Context{RepoPath: "/repo", WorktreePath: "/wt"}
	if gotPath, err := Expand("$path", repoOnlyCtx); err != nil || gotPath != "/wt" {
		t.Fatalf("Expand $path fallback = (%q, %v), want (/wt, nil)", gotPath, err)
	}

	// Single-pass: value containing ${repo} $sha is NOT re-expanded.
	if gotNested, err := Expand("${input:nested}", ctx); err != nil || gotNested != "${repo} $sha" {
		t.Fatalf("single-pass violated: got (%q, %v)", gotNested, err)
	}

	// Unrecognized shell environment variables ($PATH, $HOME, ${HOME}, $1) are preserved.
	if gotEnv, err := Expand("echo $PATH $HOME ${HOME} $1 $branch", ctx); err != nil || gotEnv != "echo $PATH $HOME ${HOME} $1 feature/custom-cmd" {
		t.Fatalf("shell vars altered: got (%q, %v)", gotEnv, err)
	}

	// Windows backslash before placeholder must still expand.
	if gotWin, err := Expand(`C:\work\${file}`, ctx); err != nil || gotWin != `C:\work\apps/onegit/main.go` {
		t.Fatalf("Windows backslash expansion = (%q, %v)", gotWin, err)
	}

	// NUL byte rejected.
	badCtx := Context{Branch: "main\x00evil"}
	if _, err := Expand("echo ${branch}", badCtx); !errors.Is(err, ErrNullByte) {
		t.Fatalf("expected ErrNullByte, got %v", err)
	}
}

func TestExpandForShellSafety(t *testing.T) {
	ctx := Context{
		Branch:        "main",
		FilePath:      "dir/my file; touch pwned.txt",
		SelectedFiles: []string{"a.go", "my dir/b.go"},
		UserInputs: map[string]string{
			"evil": `$(whoami); rm -rf /`,
			"sq":   "it's ok",
		},
	}

	// Safe bare values stay unquoted.
	if got, err := ExpandForShell("git checkout ${branch}", ctx, ShellSH); err != nil || got != "git checkout main" {
		t.Fatalf("POSIX safe bare = (%q, %v)", got, err)
	}

	// POSIX unquoted metacharacters are single-quoted.
	gotPOSIX, err := ExpandForShell("cat ${file} && echo ${input:sq}", ctx, ShellSH)
	if err != nil {
		t.Fatalf("ExpandForShell POSIX error: %v", err)
	}
	wantPOSIX := `cat 'dir/my file; touch pwned.txt' && echo 'it'\''s ok'`
	if gotPOSIX != wantPOSIX {
		t.Fatalf("POSIX unquoted =\n  %q\nwant:\n  %q", gotPOSIX, wantPOSIX)
	}

	// POSIX inside double quotes escapes $, `, ", \.
	gotPOSIXDQ, err := ExpandForShell(`echo "${input:evil}"`, ctx, ShellSH)
	if err != nil {
		t.Fatalf("ExpandForShell POSIX double-quoted error: %v", err)
	}
	wantPOSIXDQ := `echo "\$(whoami); rm -rf /"`
	if gotPOSIXDQ != wantPOSIXDQ {
		t.Fatalf("POSIX double-quoted = %q, want %q", gotPOSIXDQ, wantPOSIXDQ)
	}

	// SelectedFiles quotes each file individually.
	gotFiles, err := ExpandForShell("git add ${files}", ctx, ShellSH)
	if err != nil {
		t.Fatalf("ExpandForShell files error: %v", err)
	}
	if gotFiles != "git add a.go 'my dir/b.go'" {
		t.Fatalf("POSIX files = %q", gotFiles)
	}

	// PowerShell single-quoting doubles single quotes.
	gotPS, err := ExpandForShell("Write-Output ${input:sq}", ctx, ShellPowerShell)
	if err != nil {
		t.Fatalf("ExpandForShell PowerShell error: %v", err)
	}
	if gotPS != "Write-Output 'it''s ok'" {
		t.Fatalf("PowerShell = %q", gotPS)
	}

	// cmd.exe rejects newlines in interpolated values.
	nlCtx := Context{UserInputs: map[string]string{"msg": "line1\nwhoami"}}
	if _, err := ExpandForShell("echo ${input:msg}", nlCtx, ShellCmd); !errors.Is(err, ErrUnsafeNewline) {
		t.Fatalf("expected ErrUnsafeNewline for cmd, got %v", err)
	}
}

func TestExpandURLAndValidation(t *testing.T) {
	ctx := Context{
		Branch:   "feature/my branch",
		SHA:      "abc1234def5678",
		FilePath: `apps\onegit\my file?.go`,
		UserInputs: map[string]string{
			"query": "a&b=c foo/bar",
			"line":  "42",
			"evil":  "javascript:alert(1)",
		},
	}

	got, err := ExpandURL("https://github.com/owner/repo/blob/${branch}/${file}?q=${input:query}#L${input:line}", ctx)
	if err != nil {
		t.Fatalf("ExpandURL failed: %v", err)
	}
	want := "https://github.com/owner/repo/blob/feature/my%20branch/apps/onegit/my%20file%3F.go?q=a%26b%3Dc+foo%2Fbar#L42"
	if got != want {
		t.Fatalf("ExpandURL =\n  %q\nwant:\n  %q", got, want)
	}

	// http:// is also allowed.
	if gotHTTP, err := ExpandURL("http://localhost:8080/commit/$sha", ctx); err != nil || gotHTTP != "http://localhost:8080/commit/abc1234def5678" {
		t.Fatalf("ExpandURL http = (%q, %v)", gotHTTP, err)
	}

	// Disallowed schemes and malformed URLs must fail.
	badURLs := []struct {
		tmpl    string
		wantErr error
	}{
		{"javascript:alert(${sha})", ErrUnsupportedURLScheme},
		{"file:///etc/passwd", ErrUnsupportedURLScheme},
		{"ftp://example.com/${sha}", ErrUnsupportedURLScheme},
		{"data:text/html,<script>alert(1)</script>", ErrUnsupportedURLScheme},
		{"${input:evil}", ErrUnsupportedURLScheme},
		{"https:///missing-host", ErrInvalidURL},
		{"/relative/path/${sha}", ErrUnsupportedURLScheme},
		{"", ErrInvalidURL},
	}
	for _, tc := range badURLs {
		if _, err := ExpandURL(tc.tmpl, ctx); !errors.Is(err, tc.wantErr) {
			t.Errorf("ExpandURL(%q) err = %v, want %v", tc.tmpl, err, tc.wantErr)
		}
	}
}

func TestRunShellEnvOutputAndWorkDir(t *testing.T) {
	workDir := t.TempDir()
	// Set a bogus GIT_DIR in process env to confirm BuildEnv strips inherited GIT_* vars.
	t.Setenv("GIT_DIR", "/should/be/stripped")
	t.Setenv("ONEGIT_REPO", "/stale/repo")

	cmdCtx := Context{
		RepoPath:     workDir,
		WorktreePath: workDir,
		Branch:       "main",
		SHA:          "0123456789abcdef",
		FilePath:     "README.md",
		UserInputs: map[string]string{
			"tag_name": "v1.2.3",
		},
	}

	var script string
	if runtime.GOOS == "windows" {
		script = `echo REPO=%ONEGIT_REPO% & echo WT=%ONEGIT_WORKTREE% & echo BRANCH=%ONEGIT_BRANCH% & echo SHA=%ONEGIT_SHA% & echo FILE=%ONEGIT_FILE% & echo INPUT=%ONEGIT_INPUT_TAG_NAME% & echo GITDIR=%GIT_DIR% & echo ERR_LINE 1>&2`
	} else {
		script = `echo "REPO=$ONEGIT_REPO"; echo "WT=$ONEGIT_WORKTREE"; echo "BRANCH=$ONEGIT_BRANCH"; echo "SHA=$ONEGIT_SHA"; echo "FILE=$ONEGIT_FILE"; echo "INPUT=$ONEGIT_INPUT_TAG_NAME"; echo "GITDIR=$GIT_DIR"; echo "ERR_LINE" >&2`
	}

	cmd := Command{
		ID:          "env-check",
		Name:        "Env Check",
		Action:      ActionShell,
		Target:      TargetRepository,
		Script:      script,
		WaitForExit: true,
		ShowOutput:  true,
	}

	var streamed bytes.Buffer
	var callbackMu sync.Mutex
	var callbackChunks int
	res, err := Run(context.Background(), cmd, cmdCtx, RunOptions{
		Output: &streamed,
		OnOutput: func(chunk []byte) {
			callbackMu.Lock()
			callbackChunks++
			callbackMu.Unlock()
		},
	})
	if err != nil {
		t.Fatalf("Run failed: %v (output: %q)", err, res.Output)
	}
	if res.ExitCode != 0 {
		t.Fatalf("ExitCode = %d, want 0", res.ExitCode)
	}
	if res.Duration <= 0 {
		t.Errorf("Duration = %v, want > 0", res.Duration)
	}
	if streamed.String() != res.Output {
		t.Errorf("streamed output != Result.Output:\nstreamed=%q\nbuffered=%q", streamed.String(), res.Output)
	}
	if callbackChunks == 0 {
		t.Errorf("expected OnOutput to be called at least once")
	}

	for _, expected := range []string{
		"REPO=" + workDir,
		"WT=" + workDir,
		"BRANCH=main",
		"SHA=0123456789abcdef",
		"FILE=README.md",
		"INPUT=v1.2.3",
		"ERR_LINE",
	} {
		if !strings.Contains(res.Output, expected) {
			t.Errorf("output missing %q:\n%s", expected, res.Output)
		}
	}
	if strings.Contains(res.Output, "/should/be/stripped") {
		t.Errorf("inherited GIT_DIR leaked into custom command environment:\n%s", res.Output)
	}
	if strings.Contains(res.Output, "/stale/repo") {
		t.Errorf("stale ONEGIT_REPO leaked into custom command environment:\n%s", res.Output)
	}
}

func TestRunPowerShellAndInjectionSafety(t *testing.T) {
	if runtime.GOOS != "windows" {
		// Verify POSIX injection safety when running on Unix.
		cmd := Command{
			ID:     "safe-echo",
			Name:   "Safe Echo",
			Action: ActionShell,
			Target: TargetRepository,
			Script: "printf '%s' ${input:val}",
		}
		res, err := Run(context.Background(), cmd, Context{
			WorktreePath: t.TempDir(),
			UserInputs:   map[string]string{"val": "safe; echo INJECTED"},
		}, RunOptions{Shell: ShellSH})
		if err != nil {
			t.Fatalf("Run POSIX failed: %v", err)
		}
		if res.Output != "safe; echo INJECTED" {
			t.Fatalf("unexpected POSIX output: %q", res.Output)
		}
		return
	}

	workDir := t.TempDir()

	// 1. PowerShell shell option with injection attempt stays literal.
	psCmd := Command{
		ID:     "ps-safe",
		Name:   "PS Safe",
		Action: ActionShell,
		Target: TargetRepository,
		Shell:  ShellPowerShell,
		Script: "Write-Output ${input:val}",
	}
	psRes, err := Run(context.Background(), psCmd, Context{
		WorktreePath: workDir,
		UserInputs:   map[string]string{"val": "hello; Write-Output INJECTED"},
	}, RunOptions{})
	if err != nil {
		t.Fatalf("PowerShell Run failed: %v (output: %q)", err, psRes.Output)
	}
	gotPS := strings.TrimSpace(psRes.Output)
	if gotPS != "hello; Write-Output INJECTED" {
		t.Fatalf("PowerShell output = %q, want literal string without command injection", gotPS)
	}

	// PowerShell double-quoted template preserves literal $() without evaluation.
	psDQ := Command{
		ID:     "ps-dq",
		Name:   "PS Double Quote",
		Action: ActionShell,
		Target: TargetRepository,
		Shell:  ShellPowerShell,
		Script: `Write-Output "${input:val}"`,
	}
	psDQRes, err := Run(context.Background(), psDQ, Context{
		WorktreePath: workDir,
		UserInputs:   map[string]string{"val": `$(Write-Output INJECTED)`},
	}, RunOptions{})
	if err != nil {
		t.Fatalf("PowerShell double-quoted Run failed: %v (output: %q)", err, psDQRes.Output)
	}
	if got := strings.TrimSpace(psDQRes.Output); got != `$(Write-Output INJECTED)` {
		t.Fatalf("PowerShell double-quoted output = %q, want literal subexpression", got)
	}

	// 2. cmd.exe injection attempt with embedded quote + & must NOT create marker file.
	marker := filepath.Join(workDir, "pwned.txt")
	cmdAction := Command{
		ID:     "cmd-safe",
		Name:   "Cmd Safe",
		Action: ActionShell,
		Target: TargetRepository,
		Shell:  ShellCmd,
		Script: "echo ${input:val}",
	}
	_, err = Run(context.Background(), cmdAction, Context{
		WorktreePath: workDir,
		UserInputs:   map[string]string{"val": `foo" & echo pwned > "` + marker + `"`},
	}, RunOptions{})
	if err != nil {
		t.Fatalf("cmd Run failed: %v", err)
	}
	if _, statErr := os.Stat(marker); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("cmd injection created marker file %s!", marker)
	}
}

func TestRunNonZeroExitTruncationAndDefaults(t *testing.T) {
	workDir := t.TempDir()
	var script string
	if runtime.GOOS == "windows" {
		script = `echo ${input:msg} & exit /b 7`
	} else {
		script = `echo ${input:msg}; exit 7`
	}

	cmd := Command{
		ID:     "fail-cmd",
		Name:   "Fail Command",
		Action: ActionShell,
		Target: TargetRepository,
		Script: script,
		Inputs: []InputField{
			{Name: "msg", Type: InputText, Default: "default-output-text-0123456789"},
		},
	}

	res, err := Run(context.Background(), cmd, Context{WorktreePath: workDir}, RunOptions{
		MaxOutputBytes: 10,
	})
	if err == nil {
		t.Fatal("expected non-nil error for exit code 7")
	}
	if res.ExitCode != 7 {
		t.Fatalf("ExitCode = %d, want 7", res.ExitCode)
	}
	if !res.Truncated || len(res.Output) != 10 || !strings.HasPrefix(res.Output, "default-ou") {
		t.Fatalf("truncation mismatch: truncated=%v output=%q", res.Truncated, res.Output)
	}
}

func TestRunCancellationAndTimeout(t *testing.T) {
	workDir := t.TempDir()

	var cmd Command
	if runtime.GOOS == "windows" {
		cmd = Command{
			ID:     "sleep",
			Name:   "Sleep",
			Action: ActionShell,
			Target: TargetRepository,
			Shell:  ShellPowerShell,
			Script: "Start-Sleep -Seconds 30",
		}
	} else {
		cmd = Command{
			ID:     "sleep",
			Name:   "Sleep",
			Action: ActionShell,
			Target: TargetRepository,
			Shell:  ShellSH,
			Script: "sleep 30",
		}
	}

	// Timeout test.
	start := time.Now()
	_, err := Run(context.Background(), cmd, Context{WorktreePath: workDir}, RunOptions{
		Timeout: 250 * time.Millisecond,
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("timeout took too long: %v", elapsed)
	}

	// Explicit cancellation test.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	start = time.Now()
	_, err = Run(ctx, cmd, Context{WorktreePath: workDir}, RunOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("cancellation took too long: %v", elapsed)
	}
}

func TestRunURLAndStartDetached(t *testing.T) {
	urlCmd := Command{
		ID:     "open-commit",
		Name:   "Open Commit",
		Action: ActionURL,
		Target: TargetCommit,
		Script: "https://github.com/oneo-me/onegit/commit/${sha}",
	}
	cmdCtx := Context{SHA: "abcdef1234567"}

	// Without OpenURL configured, returns ErrNoURLOpener and never opens a browser.
	res, err := Run(context.Background(), urlCmd, cmdCtx, RunOptions{})
	if !errors.Is(err, ErrNoURLOpener) {
		t.Fatalf("expected ErrNoURLOpener, got %v", err)
	}
	if res.Expanded != "https://github.com/oneo-me/onegit/commit/abcdef1234567" {
		t.Fatalf("Expanded URL = %q", res.Expanded)
	}

	// With injected OpenURL, receives expanded URL.
	var opened string
	res, err = Run(context.Background(), urlCmd, cmdCtx, RunOptions{
		OpenURL: func(u string) error {
			opened = u
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Run URL failed: %v", err)
	}
	if opened != "https://github.com/oneo-me/onegit/commit/abcdef1234567" || res.ExitCode != 0 {
		t.Fatalf("opened=%q res=%+v", opened, res)
	}

	// Start launches a shell command asynchronously.
	workDir := t.TempDir()
	marker := filepath.Join(workDir, "started.txt")
	var startScript string
	if runtime.GOOS == "windows" {
		startScript = `echo ok > "` + marker + `"`
	} else {
		startScript = `echo ok > '` + marker + `'`
	}
	startRes, err := Start(Command{
		ID:     "bg",
		Name:   "Background",
		Action: ActionShell,
		Target: TargetRepository,
		Script: startScript,
	}, Context{WorktreePath: workDir}, RunOptions{})
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if !startRes.Started {
		t.Fatalf("expected Started=true, got %+v", startRes)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("detached command did not create marker file %s in time", marker)
}

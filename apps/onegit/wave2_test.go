package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/oneo-me/onegit/apps/onegit/internal/customcmd"
	"github.com/oneo-me/onegit/apps/onegit/internal/exttools"
	"github.com/oneo-me/onegit/apps/onegit/internal/gitview"
)

func TestExternalDiffMergeToolSettingsAndPersistence(t *testing.T) {
	dir := tempDir(t)
	cfgPath := filepath.Join(dir, "config.yaml")

	// Backwards-compatible load + normalization drops unknown IDs while keeping valid presets and custom.
	raw := "diffTool: vscode\ndiffToolCommand: /bin/diff $LOCAL $REMOTE\nmergeTool: unknown-tool\n"
	if err := os.WriteFile(cfgPath, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadPreferences(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.DiffTool != "vscode" || loaded.MergeTool != "" {
		t.Fatalf("unexpected normalized prefs: %+v", loaded)
	}

	s := &settings{
		path:           cfgPath,
		systemLanguage: "en-US",
		detectTools: func() []exttools.Tool {
			return []exttools.Tool{
				{ID: "vscode", Name: "Visual Studio Code", Path: "/usr/bin/code", SupportsDiff: true, SupportsMerge: true, DiffArgs: []string{"--diff", "$LOCAL", "$REMOTE"}},
				{ID: "meld", Name: "Meld", Path: "/usr/bin/meld", SupportsDiff: true, SupportsMerge: true, MergeArgs: []string{"$LOCAL", "$BASE", "$REMOTE", "-o", "$MERGED"}},
			}
		},
	}
	app := show(t, s, s.toolbar)
	s.detectLaunchers()
	waitFor(t, app, func() bool { return len(s.installedTools) == 2 })

	s.show("tools", "")
	app.Settle()

	// Diff tool options: 0=None, 1=Visual Studio Code, 2=Meld, 3=Custom.
	app.WaitFor("id:diff-tool", time.Second)
	app.Press("id:diff-tool")
	app.Press("id:diff-tool-1")
	if s.values.DiffTool != "vscode" {
		t.Fatalf("diff tool = %q, want vscode", s.values.DiffTool)
	}
	if resolved := s.resolveExternalDiffTool(); resolved == nil || resolved.ID != "vscode" || resolved.Path != "/usr/bin/code" {
		t.Fatalf("resolved diff tool = %+v", resolved)
	}
	if app.Exists("id:diff-tool-command") {
		t.Fatal("custom diff command field should be hidden for preset tool")
	}

	// Switch Diff Tool to Custom (index 3) and enter a custom command template
	// including a quoted argument containing spaces.
	app.Press("id:diff-tool")
	app.Press("id:diff-tool-3")
	app.WaitFor("id:diff-tool-command", time.Second)
	app.Type("id:diff-tool-command", `/usr/bin/mydiff --title "Left File" $LOCAL $REMOTE`)
	if s.values.DiffTool != exttools.CustomID || s.values.DiffToolCommand != `/usr/bin/mydiff --title "Left File" $LOCAL $REMOTE` {
		t.Fatalf("custom diff not saved: %+v", s.values)
	}
	resolvedDiff := s.resolveExternalDiffTool()
	if resolvedDiff == nil || resolvedDiff.Path != "/usr/bin/mydiff" {
		t.Fatalf("resolved custom diff = %+v", resolvedDiff)
	}
	diffArgs, err := exttools.DiffArgs(*resolvedDiff, "/tmp/a.go", "/tmp/b.go")
	if err != nil || len(diffArgs) != 4 || diffArgs[0] != "--title" || diffArgs[1] != "Left File" || diffArgs[2] != "/tmp/a.go" || diffArgs[3] != "/tmp/b.go" {
		t.Fatalf("exttools.DiffArgs = %q, err=%v", diffArgs, err)
	}

	// Switch Merge Tool to Custom (index 3) and enter a custom command template.
	app.Press("id:merge-tool")
	app.Press("id:merge-tool-3")
	app.WaitFor("id:merge-tool-command", time.Second)
	app.Type("id:merge-tool-command", `/usr/bin/mymerge --title "3-Way Merge" $BASE $LOCAL $REMOTE $MERGED`)

	persisted, err := loadPreferences(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.DiffTool != exttools.CustomID || persisted.DiffToolCommand != `/usr/bin/mydiff --title "Left File" $LOCAL $REMOTE` ||
		persisted.MergeTool != exttools.CustomID || persisted.MergeToolCommand != `/usr/bin/mymerge --title "3-Way Merge" $BASE $LOCAL $REMOTE $MERGED` {
		t.Fatalf("persisted external tools mismatch: %+v", persisted)
	}
	resolvedMerge := s.resolveExternalMergeTool()
	if resolvedMerge == nil || resolvedMerge.Path != "/usr/bin/mymerge" {
		t.Fatalf("resolved custom merge = %+v", resolvedMerge)
	}
	mergeArgs, err := exttools.MergeArgs(*resolvedMerge, "/tmp/base", "/tmp/local", "/tmp/remote", "/tmp/merged")
	if err != nil || len(mergeArgs) != 6 || mergeArgs[0] != "--title" || mergeArgs[1] != "3-Way Merge" || mergeArgs[5] != "/tmp/merged" {
		t.Fatalf("exttools.MergeArgs = %q, err=%v", mergeArgs, err)
	}
}

func TestCustomCommandsCRUDTemplatesAndForkImport(t *testing.T) {
	dir := tempDir(t)
	cmdPath := filepath.Join(dir, "custom_commands.yaml")
	forkJSONPath := filepath.Join(dir, "fork-custom-commands.json")
	forkJSON := `{
		"version": 2,
		"commands": [
			{
				"id": "fork-log",
				"name": "Fork Short Log",
				"target": "repository",
				"action": {"type": "sh", "script": "git log -n 5 --oneline", "showOutput": true}
			}
		]
	}`
	if err := os.WriteFile(forkJSONPath, []byte(forkJSON), 0600); err != nil {
		t.Fatal(err)
	}

	s := &settings{
		path:           filepath.Join(dir, "config.yaml"),
		customCmdPath:  cmdPath,
		systemLanguage: "en-US",
		pickFile: func(o core.PickFilesOptions, done func(string, error)) {
			done(forkJSONPath, nil)
		},
	}
	app := show(t, s, s.toolbar)
	s.show("custom-commands", "")
	app.Settle()

	// 1. Add a new custom command via the editor dialog (including adding and
	// removing an input row, and verifying wait/showOutput checkbox coupling).
	app.Press("id:customcmd-add")
	app.WaitFor("id:customcmd-editor-dialog", time.Second)
	app.Type("id:customcmd-name", "Greet Repo")
	app.Type("id:customcmd-script", "echo hello ${input:who}")
	// Unchecking Wait for exit also clears Show output; re-checking Show output restores both.
	app.Press("id:customcmd-wait")
	if s.customCmdEditor.waitForExit || s.customCmdEditor.showOutput {
		t.Fatal("unchecking waitForExit did not also clear showOutput")
	}
	app.Press("id:customcmd-show-output")
	if !s.customCmdEditor.waitForExit || !s.customCmdEditor.showOutput {
		t.Fatal("checking showOutput did not enable waitForExit")
	}
	app.Press("id:customcmd-add-input")
	app.Press("id:customcmd-add-input")
	app.WaitFor("id:customcmd-input-name-1", time.Second)
	app.Type("id:customcmd-input-name-0", "who")
	app.Type("id:customcmd-input-label-0", "Who")
	app.Type("id:customcmd-input-name-1", "extra")
	// Removing an input row must not panic on stale reactive bindings.
	app.Press("id:customcmd-input-remove-1")
	app.WaitForGone("id:customcmd-input-name-1", time.Second)
	app.Press("id:customcmd-editor-dialog >> id:confirm")

	app.WaitFor("id:customcmd-row-greet-repo", time.Second)
	if len(s.customCmds) != 1 || s.customCmds[0].ID != "greet-repo" || len(s.customCmds[0].Inputs) != 1 {
		t.Fatalf("added command = %+v", s.customCmds)
	}

	// Verify saved on disk in temp dir.
	loaded, err := customcmd.Load(cmdPath)
	if err != nil || len(loaded) != 1 || loaded[0].Name != "Greet Repo" {
		t.Fatalf("saved custom_commands.yaml = %+v, err=%v", loaded, err)
	}

	// 2. Edit the command.
	app.Press("id:customcmd-edit-greet-repo")
	app.WaitFor("id:customcmd-editor-dialog", time.Second)
	app.Clear("id:customcmd-name")
	app.Type("id:customcmd-name", "Greet Team")
	app.Press("id:customcmd-editor-dialog >> id:confirm")
	app.WaitFor("text:Greet Team", time.Second)

	// 3. Toggle disabled on and back off.
	app.Press("id:customcmd-toggle-greet-repo")
	if !s.customCmds[0].Disabled {
		t.Fatal("toggle did not disable command")
	}
	app.Press("id:customcmd-toggle-greet-repo")
	if s.customCmds[0].Disabled {
		t.Fatal("toggle did not re-enable command")
	}

	// 4. Add Starter Templates.
	app.Press("id:customcmd-templates")
	waitFor(t, app, func() bool { return len(s.customCmds) > 1 })

	// 5. Import Fork custom-commands.json via injectable picker.
	countBefore := len(s.customCmds)
	app.Press("id:customcmd-import-fork")
	waitFor(t, app, func() bool { return !s.choosingFile && len(s.customCmds) == countBefore+1 })
	app.WaitFor("id:customcmd-row-fork-log", time.Second)

	// 6. Delete a command.
	app.Press("id:customcmd-delete-fork-log")
	app.WaitForGone("id:customcmd-row-fork-log", time.Second)
	if _, ok := customcmd.FindByID(s.customCmds, "fork-log"); ok {
		t.Fatal("deleted command still present")
	}
}

func TestCustomCommandExecutionPromptOutputAndTitleBarMenu(t *testing.T) {
	repo := tempDir(t)
	testGit(t, "init", "-b", "main", repo)

	greetCmd := customcmd.Command{
		ID:          "greet-user",
		Name:        "Greet User",
		Action:      customcmd.ActionShell,
		Target:      customcmd.TargetRepository,
		Script:      "echo ${input:msg}",
		WaitForExit: true,
		ShowOutput:  true,
		Inputs: []customcmd.InputField{
			{Name: "msg", Label: "Message", Type: customcmd.InputText, Default: "world"},
		},
	}
	urlCmd := customcmd.Command{
		ID:     "open-docs",
		Name:   "Open Docs",
		Action: customcmd.ActionURL,
		Target: customcmd.TargetRepository,
		Script: "https://example.com/${branch}",
	}
	slowCmd := customcmd.Command{
		ID:          "slow-cmd",
		Name:        "Slow Task",
		Action:      customcmd.ActionShell,
		Target:      customcmd.TargetRepository,
		Script:      "sleep 30",
		WaitForExit: true,
		ShowOutput:  true,
	}

	var openedURLs []string
	startedSlow := make(chan struct{}, 1)
	s := &settings{
		systemLanguage:  "en-US",
		selectedProject: &projectNode{Path: repo, Repository: true},
		overview: projectOverview{
			Worktrees:     []worktree{{Path: repo, Branch: "main", Main: true}},
			SelectedPath:  repo,
			selectedIndex: 0,
		},
		customCmds: []customcmd.Command{greetCmd, urlCmd, slowCmd},
		openURL: func(u string) error {
			openedURLs = append(openedURLs, u)
			return nil
		},
		runCustomCmd: func(ctx context.Context, cmd customcmd.Command, cmdCtx customcmd.Context, opts customcmd.RunOptions) (customcmd.Result, error) {
			if cmd.Action == customcmd.ActionURL {
				return customcmd.Run(ctx, cmd, cmdCtx, opts)
			}
			if cmd.ID == "slow-cmd" {
				startedSlow <- struct{}{}
				<-ctx.Done()
				return customcmd.Result{ExitCode: -1}, ctx.Err()
			}
			out := "Hello " + cmdCtx.UserInputs["msg"] + " on " + cmdCtx.Branch + "\n"
			if opts.OnOutput != nil {
				opts.OnOutput([]byte(out))
			}
			return customcmd.Result{Expanded: cmd.Script, Output: out, ExitCode: 0}, nil
		},
	}

	// Verify enabled repo custom commands are exposed in the Command Palette.
	foundInPalette := false
	for _, c := range s.commandItems() {
		if c.item.ID == "customcmd/greet-user" {
			foundInPalette = true
			break
		}
	}
	if !foundInPalette {
		t.Fatal("enabled repository custom command missing from command palette")
	}

	app := show(t, s, func(cx *core.Scope) core.Node {
		return core.View{
			Style:    core.Style{Direction: core.Row, Width: core.Pt(900), Height: core.Pt(ui.HeaderHeight), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter},
			Children: []core.Node{s.repositoryTitle(cx)},
		}
	})
	s.gitView().SetPath(repo)
	waitFor(t, app, func() bool { return !s.repositoryLoading() })

	// 1. Launch command with Input Prompt from the unified Repository Actions
	// menu (toolbar-tools); the old duplicate customcmd-menu is gone.
	if app.Exists("id:customcmd-menu") {
		t.Fatal("duplicate customcmd-menu button should be removed")
	}
	app.WaitFor("id:toolbar-tools", time.Second)
	app.Press("id:toolbar-tools")
	app.ChoosePopup("Custom Commands", "Greet User")
	app.WaitFor("id:customcmd-prompt-dialog", time.Second)
	app.Clear("id:customcmd-input-msg")
	app.Type("id:customcmd-input-msg", "Onegit")
	app.Press("id:customcmd-prompt-dialog >> id:confirm")

	// Verify output modal displays streamed output and exit code 0.
	app.WaitFor("id:customcmd-output-dialog", time.Second)
	waitFor(t, app, func() bool {
		return !s.customCmdOutput.running && strings.Contains(s.customCmdOutput.output, "Hello Onegit on main")
	})
	app.WaitFor("id:customcmd-output-dialog >> text:Hello Onegit on main", time.Second)
	app.WaitFor("id:customcmd-output-dialog >> text:Finished (exit code 0)", time.Second)
	app.Press("id:customcmd-output-dialog >> id:close")
	if s.customCmdOutput.open {
		t.Fatal("output dialog did not close")
	}

	// 2. Run URL custom command via Command Palette activation.
	s.activateCommand("customcmd/open-docs")
	waitFor(t, app, func() bool { return len(openedURLs) == 1 })
	if openedURLs[0] != "https://example.com/main" {
		t.Fatalf("opened URL = %q, want https://example.com/main", openedURLs[0])
	}

	// 3. Cancel a running command from the output dialog.
	s.triggerCustomCommand(slowCmd)
	select {
	case <-startedSlow:
	case <-time.After(5 * time.Second):
		t.Fatal("slow command did not start")
	}
	app.WaitFor("id:customcmd-output-dialog >> id:cancel", time.Second)
	app.Press("id:customcmd-output-dialog >> id:cancel")
	waitFor(t, app, func() bool { return !s.customCmdOutput.running && s.customCmdOutput.problem == "Cancelled" })
}

func TestGitViewHooksExternalDiffMergeRepoAndURL(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	subRepo := filepath.Join(root, "libs", "sub")
	testGit(t, "init", "-b", "main", subRepo)

	type launchCall struct {
		path      string
		args      []string
		fileTexts map[string]string
	}
	launches := make(chan launchCall, 4)

	s := &settings{
		statePath:      filepath.Join(tempDir(t), "state.yaml"),
		systemLanguage: "en-US",
		installedTools: []exttools.Tool{
			{
				ID:            "vscode",
				Name:          "Visual Studio Code",
				Path:          "/usr/bin/code",
				SupportsDiff:  true,
				SupportsMerge: true,
				DiffArgs:      []string{"--wait", "--diff", "$LOCAL", "$REMOTE"},
				MergeArgs:     []string{"--wait", "--merge", "$REMOTE", "$LOCAL", "$BASE", "$MERGED"},
			},
		},
		runExtTool: func(_ context.Context, path string, args []string) error {
			texts := map[string]string{}
			for _, a := range args {
				if data, readErr := os.ReadFile(a); readErr == nil {
					texts[a] = string(data)
				}
			}
			launches <- launchCall{path: path, args: append([]string(nil), args...), fileTexts: texts}
			return nil
		},
	}

	app := show(t, s, s.worktreeSidebar)

	// 1. External diff/merge without configured tool shows a clear toast.
	s.openExternalDiff("a.go", []byte("old"), "a.go", []byte("new"))
	if s.lastToast.Title != "No external diff tool configured" {
		t.Fatalf("unconfigured diff toast = %+v", s.lastToast)
	}
	s.openExternalMerge(subRepo, "conflict.txt", []byte("base"), []byte("ours"), []byte("theirs"))
	if s.lastToast.Title != "No external merge tool configured" {
		t.Fatalf("unconfigured merge toast = %+v", s.lastToast)
	}

	// 2. Configure external diff & merge tools and verify staged temp files + args.
	s.values.DiffTool = "vscode"
	s.values.MergeTool = "vscode"
	s.openExternalDiff("a.go", []byte("before-content"), "a.go", []byte("after-content"))
	var diffCall launchCall
	select {
	case diffCall = <-launches:
	case <-time.After(5 * time.Second):
		t.Fatal("external diff launch timed out")
	}
	if diffCall.path != "/usr/bin/code" || len(diffCall.args) != 4 || diffCall.args[0] != "--wait" || diffCall.args[1] != "--diff" {
		t.Fatalf("unexpected diff call: %+v", diffCall)
	}
	if diffCall.fileTexts[diffCall.args[2]] != "before-content" || diffCall.fileTexts[diffCall.args[3]] != "after-content" {
		t.Fatalf("staged diff contents mismatch: %+v", diffCall.fileTexts)
	}

	mergedTarget := filepath.Join(subRepo, "conflict.txt")
	if err := os.WriteFile(mergedTarget, []byte("conflict"), 0600); err != nil {
		t.Fatal(err)
	}
	s.openExternalMerge(subRepo, "conflict.txt", []byte("base-v"), []byte("ours-v"), []byte("theirs-v"))
	var mergeCall launchCall
	select {
	case mergeCall = <-launches:
	case <-time.After(5 * time.Second):
		t.Fatal("external merge launch timed out")
	}
	// Args order: --wait --merge $REMOTE $LOCAL $BASE $MERGED
	if mergeCall.path != "/usr/bin/code" || len(mergeCall.args) != 6 || mergeCall.args[5] != mergedTarget {
		t.Fatalf("unexpected merge call: %+v", mergeCall)
	}
	if mergeCall.fileTexts[mergeCall.args[2]] != "theirs-v" || mergeCall.fileTexts[mergeCall.args[3]] != "ours-v" || mergeCall.fileTexts[mergeCall.args[4]] != "base-v" {
		t.Fatalf("staged merge contents mismatch: %+v", mergeCall.fileTexts)
	}

	// 3. OpenRepository validates and adds a submodule/external repo, selects it,
	// and avoids duplicates when opened a second time.
	s.openRepository(subRepo)
	waitFor(t, app, func() bool {
		return s.selectedProject != nil && s.selectedProject.Path == subRepo && len(s.state.AddedProjects) == 1
	})
	app.WaitFor("id:project:"+subRepo, time.Second)
	s.openRepository(subRepo)
	if len(s.state.AddedProjects) != 1 {
		t.Fatalf("openRepository duplicated project: %+v", s.state.AddedProjects)
	}

	// 4. OpenURL opens via Scope.OpenURL by default and shows a toast on error
	// when an injected opener fails.
	s.openExternalURL("https://github.com/oneo-me/onegit/issues/42")
	app.Settle()
	if len(app.OpenedURLs) != 1 || app.OpenedURLs[0] != "https://github.com/oneo-me/onegit/issues/42" {
		t.Fatalf("Scope.OpenURL got %v", app.OpenedURLs)
	}
	s.openURL = func(string) error { return errors.New("browser unavailable") }
	s.openExternalURL("https://example.com/issue/1")
	if s.lastToast.Title != "Could not open URL" || s.lastToast.Description != "browser unavailable" {
		t.Fatalf("openURL error toast = %+v", s.lastToast)
	}
}

func TestGitViewCustomCommandsContextHook(t *testing.T) {
	repo := tempDir(t)
	commitCmd := customcmd.Command{
		ID:          "inspect-commit",
		Name:        "Inspect Commit",
		Action:      customcmd.ActionShell,
		Target:      customcmd.TargetCommit,
		Script:      "git show ${sha} ${input:flag}",
		WaitForExit: true,
		ShowOutput:  true,
		Inputs: []customcmd.InputField{
			{Name: "flag", Label: "Flag", Type: customcmd.InputText, Default: "--stat"},
		},
	}
	refCmd := customcmd.Command{
		ID:     "archive-ref",
		Name:   "Archive Ref",
		Action: customcmd.ActionShell,
		Target: customcmd.TargetRef,
		Script: "git archive ${ref}",
	}
	branchCmd := customcmd.Command{
		ID:     "push-branch",
		Name:   "Push Branch",
		Action: customcmd.ActionShell,
		Target: customcmd.TargetBranch,
		Script: "git push origin ${branch}",
	}
	disabledBranchCmd := customcmd.Command{
		ID:       "disabled-branch",
		Name:     "Disabled Branch",
		Action:   customcmd.ActionShell,
		Target:   customcmd.TargetBranch,
		Script:   "echo skip",
		Disabled: true,
	}
	fileURLCmd := customcmd.Command{
		ID:     "open-file-web",
		Name:   "Open File on Web",
		Action: customcmd.ActionURL,
		Target: customcmd.TargetFile,
		Script: "https://example.com/blob/${branch}/${file}",
	}

	var gotCtx customcmd.Context
	var openedURLs []string
	s := &settings{
		systemLanguage:  "en-US",
		selectedProject: &projectNode{Path: repo, Repository: true},
		overview: projectOverview{
			Worktrees:     []worktree{{Path: repo, Branch: "main", Main: true}},
			SelectedPath:  repo,
			selectedIndex: 0,
		},
		customCmds: []customcmd.Command{commitCmd, refCmd, branchCmd, disabledBranchCmd, fileURLCmd},
		openURL: func(u string) error {
			openedURLs = append(openedURLs, u)
			return nil
		},
		runCustomCmd: func(ctx context.Context, cmd customcmd.Command, cmdCtx customcmd.Context, opts customcmd.RunOptions) (customcmd.Result, error) {
			gotCtx = cmdCtx
			if cmd.Action == customcmd.ActionURL {
				return customcmd.Run(ctx, cmd, cmdCtx, opts)
			}
			out := "commit " + cmdCtx.ShortSHA + " " + cmdCtx.UserInputs["flag"] + "\n"
			if opts.OnOutput != nil {
				opts.OnOutput([]byte(out))
			}
			return customcmd.Result{Expanded: cmd.Script, Output: out, ExitCode: 0}, nil
		},
	}

	// Branch lookup returns both branch-targeted and ref-targeted enabled commands.
	branchItems := s.gitViewCustomCommands("branch")
	if len(branchItems) != 2 || branchItems[0].ID != "archive-ref" || branchItems[1].ID != "push-branch" {
		t.Fatalf("gitViewCustomCommands(branch) = %+v", branchItems)
	}
	commitItems := s.gitViewCustomCommands("commit")
	if len(commitItems) != 1 || commitItems[0].ID != "inspect-commit" {
		t.Fatalf("gitViewCustomCommands(commit) = %+v", commitItems)
	}
	fileItems := s.gitViewCustomCommands("file")
	if len(fileItems) != 1 || fileItems[0].ID != "open-file-web" {
		t.Fatalf("gitViewCustomCommands(file) = %+v", fileItems)
	}

	app := show(t, s, s.worktreeSidebar)

	// Running a commit-targeted command with input fields preserves commit context
	// across the prompt dialog and streams output to the output modal.
	s.runGitViewCustomCommand("inspect-commit", gitview.CustomCommandContext{
		WorktreePath: repo,
		Branch:       "feature",
		SHA:          "0123456789abcdef0123456789abcdef01234567",
		ShortSHA:     "0123456",
		RefName:      "feature",
	})
	app.WaitFor("id:customcmd-prompt-dialog", time.Second)
	app.Clear("id:customcmd-input-flag")
	app.Type("id:customcmd-input-flag", "--name-only")
	app.Press("id:customcmd-prompt-dialog >> id:confirm")

	app.WaitFor("id:customcmd-output-dialog", time.Second)
	waitFor(t, app, func() bool {
		return !s.customCmdOutput.running && strings.Contains(s.customCmdOutput.output, "commit 0123456 --name-only")
	})
	if gotCtx.RepoPath != repo || gotCtx.WorktreePath != repo || gotCtx.Branch != "feature" ||
		gotCtx.SHA != "0123456789abcdef0123456789abcdef01234567" || gotCtx.ShortSHA != "0123456" || gotCtx.RefName != "feature" {
		t.Fatalf("preserved commit context mismatch: %+v", gotCtx)
	}

	// Running a file-targeted URL command passes file context and opens the expanded URL.
	s.runGitViewCustomCommand("open-file-web", gitview.CustomCommandContext{
		WorktreePath:  repo,
		Branch:        "main",
		FilePath:      "cmd/app.go",
		SelectedFiles: []string{"cmd/app.go", "README.md"},
	})
	waitFor(t, app, func() bool { return len(openedURLs) == 1 })
	if openedURLs[0] != "https://example.com/blob/main/cmd/app.go" {
		t.Fatalf("opened file URL = %q", openedURLs[0])
	}
	if gotCtx.FilePath != "cmd/app.go" || len(gotCtx.SelectedFiles) != 2 {
		t.Fatalf("file context mismatch: %+v", gotCtx)
	}
}

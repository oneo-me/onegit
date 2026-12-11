package main

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/oneo-me/onegit/apps/onegit/internal/customcmd"
	"github.com/oneo-me/onegit/apps/onegit/internal/gitview"
)

// customCmdEditorState holds form state for creating or editing a custom command.
type customCmdEditorState struct {
	open        bool
	editingID   string
	name        string
	action      customcmd.ActionType
	target      customcmd.TargetType
	script      string
	shell       customcmd.ShellType
	waitForExit bool
	showOutput  bool
	shortcut    string
	disabled    bool
	inputs      []customCmdInputDraft
	problem     string
}

type customCmdInputDraft struct {
	name    string
	label   string
	typ     customcmd.InputType
	def     string
	options string // comma-separated options when typ == InputSelect
}

// customCmdPromptState prompts for a command's dynamic input fields before run.
type customCmdPromptState struct {
	open    bool
	cmd     customcmd.Command
	baseCtx customcmd.Context
	values  map[string]string
}

// customCmdOutputState displays streaming stdout/stderr and exit status for a
// running or finished custom command.
type customCmdOutputState struct {
	open     bool
	title    string
	expanded string
	output   string
	running  bool
	exitCode int
	problem  string
	version  uint64
	cancel   context.CancelFunc
}

func (s *settings) saveCustomCommands(next []customcmd.Command) bool {
	if s.customCmdPath != "" {
		if err := customcmd.Save(s.customCmdPath, next); err != nil {
			s.showToast(ui.ToastContent{ID: "customcmd-save", Type: ui.ToastError, Title: s.text("保存自定义命令失败"), Description: err.Error()})
			return false
		}
	}
	s.customCmds = next
	s.invalidate()
	return true
}

func (s *settings) enabledRepoCustomCommands() []customcmd.Command {
	return customcmd.FilterByTarget(s.customCmds, customcmd.TargetRepository)
}

func (s *settings) openNewCustomCommand() {
	s.customCmdEditor = customCmdEditorState{
		open:        true,
		action:      customcmd.ActionShell,
		target:      customcmd.TargetRepository,
		waitForExit: true,
		showOutput:  true,
	}
	s.invalidate()
}

func (s *settings) openEditCustomCommand(cmd customcmd.Command) {
	drafts := make([]customCmdInputDraft, len(cmd.Inputs))
	for i, in := range cmd.Inputs {
		drafts[i] = customCmdInputDraft{
			name:    in.Name,
			label:   in.Label,
			typ:     in.Type,
			def:     in.Default,
			options: strings.Join(in.Options, ", "),
		}
	}
	s.customCmdEditor = customCmdEditorState{
		open:        true,
		editingID:   cmd.ID,
		name:        cmd.Name,
		action:      cmd.Action,
		target:      cmd.Target,
		script:      cmd.Script,
		shell:       cmd.Shell,
		waitForExit: cmd.WaitForExit,
		showOutput:  cmd.ShowOutput,
		shortcut:    cmd.Shortcut,
		disabled:    cmd.Disabled,
		inputs:      drafts,
	}
	s.invalidate()
}

func (s *settings) submitCustomCommandEditor() {
	d := &s.customCmdEditor
	name := strings.TrimSpace(d.name)
	script := strings.TrimSpace(d.script)
	if name == "" || script == "" {
		d.problem = s.text("名称和脚本不能为空。")
		s.invalidate()
		return
	}
	id := d.editingID
	if id == "" {
		id = s.uniqueCustomCommandID(name)
	}
	var inputs []customcmd.InputField
	for _, in := range d.inputs {
		inName := strings.TrimSpace(in.name)
		if inName == "" {
			continue
		}
		var opts []string
		if in.typ == customcmd.InputSelect {
			for _, part := range strings.Split(in.options, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					opts = append(opts, trimmed)
				}
			}
		}
		inputs = append(inputs, customcmd.InputField{
			Name:    inName,
			Label:   strings.TrimSpace(in.label),
			Type:    in.typ,
			Default: in.def,
			Options: opts,
		}.Normalized())
	}
	cmd := customcmd.Command{
		ID:          id,
		Name:        name,
		Action:      d.action,
		Target:      d.target,
		Script:      script,
		Shell:       d.shell,
		WaitForExit: d.waitForExit || d.showOutput,
		ShowOutput:  d.showOutput,
		Shortcut:    strings.TrimSpace(d.shortcut),
		Disabled:    d.disabled,
		Inputs:      inputs,
	}.Normalized()
	if cmd.Action == customcmd.ActionURL {
		cmd.Shell = customcmd.ShellAuto
		cmd.WaitForExit = false
		cmd.ShowOutput = false
	}
	if err := cmd.Validate(); err != nil {
		d.problem = err.Error()
		s.invalidate()
		return
	}
	next := make([]customcmd.Command, 0, len(s.customCmds)+1)
	replaced := false
	for _, existing := range s.customCmds {
		if existing.ID == cmd.ID {
			next = append(next, cmd)
			replaced = true
		} else {
			next = append(next, existing)
		}
	}
	if !replaced {
		next = append(next, cmd)
	}
	if s.saveCustomCommands(next) {
		d.open = false
		d.problem = ""
		s.invalidate()
	}
}

func (s *settings) toggleCustomCommand(id string, enabled bool) {
	next := make([]customcmd.Command, len(s.customCmds))
	copy(next, s.customCmds)
	changed := false
	for i := range next {
		if next[i].ID == id {
			next[i].Disabled = !enabled
			changed = true
			break
		}
	}
	if changed {
		s.saveCustomCommands(next)
	}
}

func (s *settings) deleteCustomCommand(id string) {
	next := make([]customcmd.Command, 0, len(s.customCmds))
	for _, cmd := range s.customCmds {
		if cmd.ID != id {
			next = append(next, cmd)
		}
	}
	s.saveCustomCommands(next)
}

func (s *settings) addStarterCustomCommands() {
	existing := map[string]bool{}
	for _, cmd := range s.customCmds {
		existing[cmd.ID] = true
	}
	next := append([]customcmd.Command(nil), s.customCmds...)
	added := 0
	for _, tmpl := range customcmd.DefaultTemplates() {
		if existing[tmpl.ID] {
			continue
		}
		next = append(next, tmpl)
		existing[tmpl.ID] = true
		added++
	}
	if added == 0 {
		s.showToast(ui.ToastContent{ID: "customcmd-templates", Title: s.text("预设模板已全部添加")})
		return
	}
	if s.saveCustomCommands(next) {
		s.showToast(ui.ToastContent{ID: "customcmd-templates", Type: ui.ToastSuccess, Title: fmt.Sprintf(s.text("已添加 %d 个预设模板"), added)})
	}
}

func (s *settings) importForkCustomCommands() {
	if s.choosingFile {
		return
	}
	pick := s.pickFile
	if pick == nil {
		pick = func(o core.PickFilesOptions, done func(string, error)) {
			if s.cx == nil {
				done("", nil)
				return
			}
			s.cx.PickFiles(o, func(files []core.File, err error) {
				path := ""
				if len(files) > 0 {
					path = files[0].Path
				}
				done(path, err)
			})
		}
	}
	s.choosingFile = true
	s.invalidate()
	opts := core.PickFilesOptions{
		Title:     s.text("导入 Fork 自定义命令"),
		Button:    s.text("导入"),
		Types:     []string{".json"},
		TypesName: "JSON",
	}
	pick(opts, func(path string, err error) {
		post := s.poster()
		go func() {
			var res customcmd.ImportResult
			if err == nil && path != "" {
				res, err = customcmd.ImportForkFile(path)
			}
			post(func() {
				s.choosingFile = false
				if err != nil {
					s.showToast(ui.ToastContent{ID: "customcmd-import", Type: ui.ToastError, Title: s.text("导入失败"), Description: err.Error()})
					s.invalidate()
					return
				}
				if path == "" {
					s.invalidate()
					return
				}
				if len(res.Commands) == 0 {
					s.showToast(ui.ToastContent{ID: "customcmd-import", Title: s.text("未找到可导入的自定义命令")})
					s.invalidate()
					return
				}
				existing := map[string]bool{}
				for _, cmd := range s.customCmds {
					existing[cmd.ID] = true
				}
				next := append([]customcmd.Command(nil), s.customCmds...)
				for _, imported := range res.Commands {
					baseID := imported.ID
					candidate := baseID
					for n := 2; existing[candidate]; n++ {
						candidate = baseID + "-" + strconv.Itoa(n)
					}
					imported.ID = candidate
					existing[candidate] = true
					next = append(next, imported)
				}
				if s.saveCustomCommands(next) {
					desc := ""
					if len(res.Warnings) > 0 {
						desc = fmt.Sprintf(s.text("%d 条警告"), len(res.Warnings))
					}
					s.showToast(ui.ToastContent{
						ID:          "customcmd-import",
						Type:        ui.ToastSuccess,
						Title:       fmt.Sprintf(s.text("已导入 %d 条自定义命令"), len(res.Commands)),
						Description: desc,
					})
				}
			})
		}()
	})
}

func (s *settings) uniqueCustomCommandID(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(strings.ToLower(name)) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r):
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	baseID := strings.Trim(b.String(), "-")
	if baseID == "" {
		baseID = "custom-cmd"
	}
	existing := map[string]bool{}
	for _, cmd := range s.customCmds {
		existing[cmd.ID] = true
	}
	if !existing[baseID] {
		return baseID
	}
	for n := 2; ; n++ {
		candidate := baseID + "-" + strconv.Itoa(n)
		if !existing[candidate] {
			return candidate
		}
	}
}

// customCommandContext builds execution context for the currently selected
// repository and worktree.
func (s *settings) customCommandContext(inputs map[string]string) customcmd.Context {
	var repoPath, wtPath, branch string
	if s.selectedProject != nil {
		repoPath = s.selectedProject.Path
	}
	wtPath = s.overview.SelectedPath
	if wtPath == "" {
		wtPath = repoPath
	}
	if s.overview.selectedIndex >= 0 && s.overview.selectedIndex < len(s.overview.Worktrees) {
		branch = s.overview.Worktrees[s.overview.selectedIndex].Branch
	}
	return customcmd.Context{
		RepoPath:     repoPath,
		WorktreePath: wtPath,
		Branch:       branch,
		UserInputs:   inputs,
	}
}

// gitViewCustomCommands returns enabled custom commands matching target for
// gitview's context submenus (commit, branch, tag, ref, stash, file).
func (s *settings) gitViewCustomCommands(target string) []gitview.CustomCommandItem {
	matched := customcmd.FilterByTarget(s.customCmds, customcmd.TargetType(target))
	if len(matched) == 0 {
		return nil
	}
	items := make([]gitview.CustomCommandItem, len(matched))
	for i, cmd := range matched {
		items[i] = gitview.CustomCommandItem{ID: cmd.ID, Name: cmd.Name}
	}
	return items
}

// runGitViewCustomCommand resolves id and runs it with the target context
// provided by gitview's commit, ref, stash, or file context menu.
func (s *settings) runGitViewCustomCommand(id string, gctx gitview.CustomCommandContext) {
	cmd, ok := customcmd.FindByID(s.customCmds, id)
	if !ok || cmd.Disabled {
		return
	}
	baseCtx := s.customCommandContext(nil)
	if gctx.WorktreePath != "" {
		baseCtx.WorktreePath = gctx.WorktreePath
	}
	if gctx.Branch != "" {
		baseCtx.Branch = gctx.Branch
	}
	baseCtx.SHA = gctx.SHA
	baseCtx.ShortSHA = gctx.ShortSHA
	baseCtx.RefName = gctx.RefName
	baseCtx.RemoteName = gctx.RemoteName
	baseCtx.FilePath = gctx.FilePath
	if len(gctx.SelectedFiles) > 0 {
		baseCtx.SelectedFiles = append([]string(nil), gctx.SelectedFiles...)
	}
	s.triggerCustomCommandWithContext(cmd, baseCtx)
}

// triggerCustomCommand runs cmd immediately for the active repository or opens
// the input prompt dialog when cmd defines dynamic input fields.
func (s *settings) triggerCustomCommand(cmd customcmd.Command) {
	s.triggerCustomCommandWithContext(cmd, s.customCommandContext(nil))
}

// triggerCustomCommandForRepo runs cmd targeting a specific repository path
// from the sidebar without switching the active selection.
func (s *settings) triggerCustomCommandForRepo(cmd customcmd.Command, repoPath string) {
	if s.selectedProject != nil && s.selectedProject.Path == repoPath {
		s.triggerCustomCommand(cmd)
		return
	}
	s.triggerCustomCommandWithContext(cmd, customcmd.Context{
		RepoPath:     repoPath,
		WorktreePath: repoPath,
	})
}

func (s *settings) triggerCustomCommandWithContext(cmd customcmd.Command, baseCtx customcmd.Context) {
	if len(cmd.Inputs) > 0 {
		values := make(map[string]string, len(cmd.Inputs))
		for _, in := range cmd.Inputs {
			values[in.Name] = in.Default
			if values[in.Name] == "" && in.Type == customcmd.InputSelect && len(in.Options) > 0 {
				values[in.Name] = in.Options[0]
			}
		}
		s.customCmdPrompt = customCmdPromptState{open: true, cmd: cmd, baseCtx: baseCtx, values: values}
		s.invalidate()
		return
	}
	s.executeCustomCommand(cmd, baseCtx)
}

func (s *settings) cancelCustomCommandOutput() {
	s.customCmdOutput.version++
	if s.customCmdOutput.cancel != nil {
		s.customCmdOutput.cancel()
		s.customCmdOutput.cancel = nil
	}
	s.customCmdOutput.running = false
}

func (s *settings) closeCustomCommandOutput() {
	s.cancelCustomCommandOutput()
	s.customCmdOutput.open = false
	s.invalidate()
}

func (s *settings) executeCustomCommand(cmd customcmd.Command, cmdCtx customcmd.Context) {
	post := s.poster()

	openURL := s.openURL
	if openURL == nil {
		openURL = func(raw string) error {
			done := make(chan error, 1)
			post(func() {
				if s.cx == nil {
					done <- nil
					return
				}
				s.cx.OpenURL(raw, func(opened bool) {
					if !opened {
						done <- errors.New("could not open URL")
						return
					}
					done <- nil
				})
			})
			return <-done
		}
	}

	if cmd.Action == customcmd.ActionURL {
		run := s.runCustomCmd
		if run == nil {
			run = customcmd.Run
		}
		go func() {
			_, err := run(context.Background(), cmd, cmdCtx, customcmd.RunOptions{OpenURL: openURL})
			if err != nil {
				post(func() {
					s.showToast(ui.ToastContent{ID: "customcmd-run", Type: ui.ToastError, Title: cmd.Name, Description: err.Error()})
				})
			}
		}()
		return
	}

	if !cmd.WaitForExit && !cmd.ShowOutput {
		run := s.runCustomCmd
		go func() {
			var err error
			if run != nil {
				_, err = run(context.Background(), cmd, cmdCtx, customcmd.RunOptions{OpenURL: openURL})
			} else {
				_, err = customcmd.Start(cmd, cmdCtx, customcmd.RunOptions{OpenURL: openURL})
			}
			if err != nil {
				post(func() {
					s.showToast(ui.ToastContent{ID: "customcmd-run", Type: ui.ToastError, Title: cmd.Name, Description: err.Error()})
				})
			}
		}()
		return
	}

	s.cancelCustomCommandOutput()
	version := s.customCmdOutput.version
	ctx, cancel := context.WithCancel(context.Background())
	s.customCmdOutput = customCmdOutputState{
		open:    cmd.ShowOutput,
		title:   cmd.Name,
		running: true,
		version: version,
		cancel:  cancel,
	}
	s.invalidate()

	run := s.runCustomCmd
	if run == nil {
		run = customcmd.Run
	}
	repoPath := cmdCtx.RepoPath
	go func() {
		defer cancel()
		res, err := run(ctx, cmd, cmdCtx, customcmd.RunOptions{
			OpenURL: openURL,
			OnOutput: func(chunk []byte) {
				text := string(chunk)
				post(func() {
					if s.customCmdOutput.version != version {
						return
					}
					s.customCmdOutput.output += text
					s.invalidate()
				})
			},
		})
		canceled := ctx.Err() != nil
		post(func() {
			if s.customCmdOutput.version != version {
				return
			}
			s.customCmdOutput.running = false
			s.customCmdOutput.cancel = nil
			s.customCmdOutput.expanded = res.Expanded
			s.customCmdOutput.exitCode = res.ExitCode
			if res.Output != "" {
				s.customCmdOutput.output = res.Output
			}
			if canceled {
				s.customCmdOutput.problem = s.text("已取消")
			} else if err != nil {
				s.customCmdOutput.problem = err.Error()
				if !cmd.ShowOutput {
					s.showToast(ui.ToastContent{ID: "customcmd-run", Type: ui.ToastError, Title: cmd.Name, Description: err.Error()})
				}
			}
			if !canceled && err == nil {
				if s.repo.view != nil && s.repo.view.Path() != "" {
					s.repo.view.Reload()
				}
				if repoPath != "" {
					s.refreshSingleProjectTracking(repoPath)
				}
			}
			s.invalidate()
		})
	}()
}

// customCommandsCategory builds the Custom Commands category in Settings.
func (s *settings) customCommandsCategory(cx *core.Scope) ui.SettingsCategory {
	colors := ui.ColorsOf(cx)
	actions := core.View{
		Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8, Wrap: core.Wrap},
		Children: []core.Node{
			ui.Button{Text: s.text("新建命令…"), Icon: lucide.Plus, Variant: ui.ButtonPrimary, TestID: "customcmd-add", OnPress: s.openNewCustomCommand},
			ui.Button{Text: s.text("添加预设模板"), Icon: lucide.Sparkles, Variant: ui.ButtonSecondary, TestID: "customcmd-templates", OnPress: s.addStarterCustomCommands},
			ui.Button{
				Text:     s.text("导入 Fork JSON…"),
				Icon:     lucide.Upload,
				Variant:  ui.ButtonSecondary,
				TestID:   "customcmd-import-fork",
				Disabled: func() bool { s.track(); return s.choosingFile },
				OnPress:  s.importForkCustomCommands,
			},
		},
	}

	listKey := func() string {
		s.track()
		var b strings.Builder
		b.WriteString(s.language())
		for _, cmd := range s.customCmds {
			fmt.Fprintf(&b, "|%s:%s:%s:%s:%v", cmd.ID, cmd.Name, cmd.Action, cmd.Target, cmd.Disabled)
		}
		return b.String()
	}

	list := region(cx, listKey, func(cx *core.Scope) core.Node {
		if len(s.customCmds) == 0 {
			return core.Text{
				Content:   s.text("尚未配置自定义命令。"),
				Style:     core.Style{FontSize: 12, Padding: core.Symmetric(4, 0)},
				StyleFunc: ui.Colored(colors.Muted),
			}
		}
		var rows []core.Node
		for _, cmd := range s.customCmds {
			c := cmd
			subtitle := fmt.Sprintf("%s · %s", s.customCmdActionLabel(c.Action), s.customCmdTargetLabel(c.Target))
			row := core.View{
				TestID: "customcmd-row-" + c.ID,
				Style: core.Style{
					Direction:    core.Row,
					AlignItems:   core.AlignCenter,
					Gap:          8,
					Padding:      core.Symmetric(8, 10),
					CornerRadius: 8,
					BorderWidth:  1,
				},
				StyleFunc: func() core.Style {
					return core.Style{Background: ui.Alpha(colors.Surface(), 0.5), BorderColor: colors.Border()}
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0), Gap: 2},
						Children: []core.Node{
							line(c.Name, 13, ui.Medium, colors.Text),
							line(subtitle, 11.5, ui.Regular, colors.Muted),
						},
					},
					ui.Switch{
						Checked:  func() bool { s.track(); return !c.Disabled },
						OnChange: func(on bool) { s.toggleCustomCommand(c.ID, on) },
						Label:    c.Name,
						Size:     ui.SizeSmall,
						TestID:   "customcmd-toggle-" + c.ID,
					},
					ui.IconButton{
						Icon:     lucide.Pencil,
						Label:    s.text("编辑"),
						Size:     28,
						IconSize: 14,
						Tint:     colors.Muted,
						TestID:   "customcmd-edit-" + c.ID,
						OnPress:  func() { s.openEditCustomCommand(c) },
					},
					ui.IconButton{
						Icon:     lucide.Trash,
						Label:    s.text("删除"),
						Size:     28,
						IconSize: 14,
						Tint:     colors.Danger,
						TestID:   "customcmd-delete-" + c.ID,
						OnPress:  func() { s.deleteCustomCommand(c.ID) },
					},
				},
			}
			rows = append(rows, row)
		}
		return core.View{Style: core.Style{Gap: 6}, Children: rows}
	})

	return ui.SettingsCategory{
		ID:      "custom-commands",
		Title:   s.text("自定义命令"),
		Section: s.text("应用"),
		Icon:    lucide.Terminal,
		Groups: []ui.SettingsGroup{
			{
				ID: "customcmd-manage",
				Items: []ui.SettingsItem{
					{
						ID:       "customcmd-list",
						Title:    s.text("自定义命令"),
						Keywords: []string{"custom", "commands", "script", "shell", "fork", "命令", "脚本"},
						Control:  core.View{Style: core.Style{Gap: 10, Width: core.Pct(100)}, Children: []core.Node{actions, list}},
						Stacked:  true,
					},
				},
			},
		},
	}
}

func (s *settings) customCmdActionLabel(a customcmd.ActionType) string {
	if a == customcmd.ActionURL {
		return s.text("打开链接")
	}
	return s.text("Shell 脚本")
}

func (s *settings) customCmdTargetLabel(t customcmd.TargetType) string {
	switch t {
	case customcmd.TargetCommit:
		return s.text("提交")
	case customcmd.TargetRef:
		return s.text("引用")
	case customcmd.TargetBranch:
		return s.text("分支")
	case customcmd.TargetTag:
		return s.text("标签")
	case customcmd.TargetStash:
		return s.text("贮藏")
	case customcmd.TargetFile:
		return s.text("文件")
	default:
		return s.text("仓库")
	}
}

// customCmdEditorDialog renders the Add / Edit Custom Command modal.
func (s *settings) customCmdEditorDialog(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	d := &s.customCmdEditor
	ready := func() bool {
		s.track()
		return strings.TrimSpace(d.name) != "" && strings.TrimSpace(d.script) != ""
	}
	actionOpts := []ui.Option[customcmd.ActionType]{
		{Value: customcmd.ActionShell, Label: s.text("Shell 脚本")},
		{Value: customcmd.ActionURL, Label: s.text("打开链接")},
	}
	targetOpts := make([]ui.Option[customcmd.TargetType], 0, len(customcmd.AllTargets()))
	for _, t := range customcmd.AllTargets() {
		targetOpts = append(targetOpts, ui.Option[customcmd.TargetType]{Value: t, Label: s.customCmdTargetLabel(t)})
	}
	shellOpts := []ui.Option[customcmd.ShellType]{
		{Value: customcmd.ShellAuto, Label: s.text("自动")},
		{Value: customcmd.ShellSH, Label: "sh"},
		{Value: customcmd.ShellBash, Label: "bash"},
		{Value: customcmd.ShellCmd, Label: "cmd"},
		{Value: customcmd.ShellPowerShell, Label: "PowerShell"},
		{Value: customcmd.ShellPWSH, Label: "pwsh"},
	}
	inputTypeOpts := []ui.Option[customcmd.InputType]{
		{Value: customcmd.InputText, Label: s.text("文本")},
		{Value: customcmd.InputSelect, Label: s.text("下拉选项")},
		{Value: customcmd.InputBranch, Label: s.text("分支")},
		{Value: customcmd.InputRef, Label: s.text("引用")},
		{Value: customcmd.InputFile, Label: s.text("文件路径")},
	}

	shown := core.NewMemo(cx, func() bool { s.track(); return d.open })
	inputsCount := core.NewMemo(cx, func() int { s.track(); return len(d.inputs) })

	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if !shown.Get() {
			return nil
		}
		shellOptsView := core.Show{
			When: func() bool { s.track(); return d.action != customcmd.ActionURL },
			Then: func(cx *core.Scope) core.Node {
				return core.View{
					Style: core.Style{Gap: 8},
					Children: []core.Node{
						core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
							ui.Text("Shell", 12, ui.Medium, colors.Muted),
							ui.Select[customcmd.ShellType]{
								Options:  shellOpts,
								Value:    func() customcmd.ShellType { s.track(); return d.shell },
								OnChange: func(v customcmd.ShellType) { d.shell = v; s.invalidate() },
								Label:    "Shell",
								TestID:   "customcmd-shell",
								Style:    core.Style{Width: core.Pct(100)},
							},
						}},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
							Children: []core.Node{
								ui.Checkbox{
									Text:    s.text("等待执行完成"),
									TestID:  "customcmd-wait",
									Checked: func() bool { s.track(); return d.waitForExit || d.showOutput },
									OnChange: func(v bool) {
										d.waitForExit = v
										if !v {
											d.showOutput = false
										}
										s.invalidate()
									},
								},
								ui.Checkbox{
									Text:    s.text("显示输出"),
									TestID:  "customcmd-show-output",
									Checked: func() bool { s.track(); return d.showOutput },
									OnChange: func(v bool) {
										d.showOutput = v
										if v {
											d.waitForExit = true
										}
										s.invalidate()
									},
								},
							},
						},
					},
				}
			},
		}

		inputsList := core.Dynamic(func(cx *core.Scope) core.Node {
			n := inputsCount.Get()
			if n == 0 {
				return nil
			}
			var rows []core.Node
			for i := range n {
				idx := i
				row := core.View{
					Style: core.Style{Gap: 6, Padding: core.All(8), CornerRadius: 8, BorderWidth: 1},
					StyleFunc: func() core.Style {
						return core.Style{BorderColor: colors.Border(), Background: ui.Alpha(colors.Surface(), 0.4)}
					},
					Children: []core.Node{
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								ui.Input{
									Value: func() string {
										s.track()
										if idx < len(d.inputs) {
											return d.inputs[idx].name
										}
										return ""
									},
									Placeholder: s.text("变量名"),
									Label:       s.text("变量名"),
									TestID:      fmt.Sprintf("customcmd-input-name-%d", idx),
									Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
									OnChange: func(v string) {
										if idx < len(d.inputs) {
											d.inputs[idx].name = v
											s.invalidate()
										}
									},
								},
								ui.Input{
									Value: func() string {
										s.track()
										if idx < len(d.inputs) {
											return d.inputs[idx].label
										}
										return ""
									},
									Placeholder: s.text("显示标签"),
									Label:       s.text("显示标签"),
									TestID:      fmt.Sprintf("customcmd-input-label-%d", idx),
									Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
									OnChange: func(v string) {
										if idx < len(d.inputs) {
											d.inputs[idx].label = v
											s.invalidate()
										}
									},
								},
								ui.Select[customcmd.InputType]{
									Options: inputTypeOpts,
									Value: func() customcmd.InputType {
										s.track()
										if idx < len(d.inputs) {
											return d.inputs[idx].typ
										}
										return customcmd.InputText
									},
									OnChange: func(v customcmd.InputType) {
										if idx < len(d.inputs) {
											d.inputs[idx].typ = v
											s.invalidate()
										}
									},
									Label:  s.text("输入类型"),
									TestID: fmt.Sprintf("customcmd-input-type-%d", idx),
									Style:  core.Style{Width: core.Pt(110)},
								},
								ui.IconButton{
									Icon:     lucide.Trash,
									Label:    s.text("删除"),
									Size:     28,
									IconSize: 14,
									Tint:     colors.Danger,
									TestID:   fmt.Sprintf("customcmd-input-remove-%d", idx),
									OnPress: func() {
										if idx < len(d.inputs) {
											d.inputs = append(d.inputs[:idx], d.inputs[idx+1:]...)
											s.invalidate()
										}
									},
								},
							},
						},
						core.View{
							Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
							Children: []core.Node{
								ui.Input{
									Value: func() string {
										s.track()
										if idx < len(d.inputs) {
											return d.inputs[idx].def
										}
										return ""
									},
									Placeholder: s.text("默认值（可选）"),
									Label:       s.text("默认值（可选）"),
									TestID:      fmt.Sprintf("customcmd-input-default-%d", idx),
									Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
									OnChange: func(v string) {
										if idx < len(d.inputs) {
											d.inputs[idx].def = v
											s.invalidate()
										}
									},
								},
								core.Show{
									When: func() bool { s.track(); return idx < len(d.inputs) && d.inputs[idx].typ == customcmd.InputSelect },
									Then: func(cx *core.Scope) core.Node {
										return ui.Input{
											Value: func() string {
												s.track()
												if idx < len(d.inputs) {
													return d.inputs[idx].options
												}
												return ""
											},
											Placeholder: s.text("选项（逗号分隔）"),
											Label:       s.text("选项（逗号分隔）"),
											TestID:      fmt.Sprintf("customcmd-input-options-%d", idx),
											Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
											OnChange: func(v string) {
												if idx < len(d.inputs) {
													d.inputs[idx].options = v
													s.invalidate()
												}
											},
										}
									},
								},
							},
						},
					},
				}
				rows = append(rows, row)
			}
			return core.View{Style: core.Style{Gap: 6}, Children: rows}
		})

		problem := core.Show{
			When: func() bool { s.track(); return d.problem != "" },
			Then: func(cx *core.Scope) core.Node {
				return core.Text{
					ContentFunc: func() string { s.track(); return d.problem },
					Style:       core.Style{FontSize: 12},
					StyleFunc:   ui.Colored(colors.Danger),
				}
			},
		}

		return ui.ScrollView{
			Style: core.Style{MaxHeight: core.Pt(420)},
			Children: []core.Node{
				core.View{
					Style: core.Style{Gap: 10},
					Children: []core.Node{
						core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
							ui.Text(s.text("名称"), 12, ui.Medium, colors.Muted),
							ui.Input{
								Value:       func() string { s.track(); return d.name },
								Label:       s.text("名称"),
								Placeholder: s.text("例如：查看提交统计"),
								AutoFocus:   true,
								TestID:      "customcmd-name",
								OnChange:    func(v string) { d.name = v; s.invalidate() },
							},
						}},
						core.View{
							Style: core.Style{Direction: core.Row, Gap: 8},
							Children: []core.Node{
								core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 4}, Children: []core.Node{
									ui.Text(s.text("动作类型"), 12, ui.Medium, colors.Muted),
									ui.Select[customcmd.ActionType]{
										Options:  actionOpts,
										Value:    func() customcmd.ActionType { s.track(); return d.action },
										OnChange: func(v customcmd.ActionType) { d.action = v; s.invalidate() },
										Label:    s.text("动作类型"),
										TestID:   "customcmd-action",
										Style:    core.Style{Width: core.Pct(100)},
									},
								}},
								core.View{Style: core.Style{FlexGrow: 1, FlexBasis: core.Pt(0), Gap: 4}, Children: []core.Node{
									ui.Text(s.text("作用目标"), 12, ui.Medium, colors.Muted),
									ui.Select[customcmd.TargetType]{
										Options:  targetOpts,
										Value:    func() customcmd.TargetType { s.track(); return d.target },
										OnChange: func(v customcmd.TargetType) { d.target = v; s.invalidate() },
										Label:    s.text("作用目标"),
										TestID:   "customcmd-target",
										Style:    core.Style{Width: core.Pct(100)},
									},
								}},
							},
						},
						core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
							ui.Text(s.text("脚本或链接模板"), 12, ui.Medium, colors.Muted),
							ui.Input{
								Value:       func() string { s.track(); return d.script },
								Label:       s.text("脚本或链接模板"),
								Placeholder: "git status -sb",
								Multiline:   true,
								TestID:      "customcmd-script",
								Style:       core.Style{MinHeight: core.Pt(72)},
								OnChange:    func(v string) { d.script = v; s.invalidate() },
							},
						}},
						shellOptsView,
						core.View{Style: core.Style{Gap: 6}, Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter},
								Children: []core.Node{
									ui.Text(s.text("输入参数（可选）"), 12, ui.Medium, colors.Muted),
									ui.Spacer{},
									ui.Button{
										Text:    s.text("添加参数"),
										Icon:    lucide.Plus,
										Variant: ui.ButtonSecondary,
										Size:    ui.SizeSmall,
										TestID:  "customcmd-add-input",
										OnPress: func() {
											d.inputs = append(d.inputs, customCmdInputDraft{typ: customcmd.InputText})
											s.invalidate()
										},
									},
								},
							},
							inputsList,
						}},
						problem,
					},
				},
			},
		}
	})

	return ui.Dialog{
		TestID:       "customcmd-editor-dialog",
		Inset:        ui.HeaderHeight,
		Style:        core.Style{Width: core.Pt(500), MaxWidth: core.Pct(100)},
		Open:         func() bool { s.track(); return d.open },
		OnOpenChange: func(open bool, _ reason) { d.open = open; s.invalidate() },
		TitleFunc: func() string {
			s.track()
			if d.editingID != "" {
				return s.text("编辑自定义命令")
			}
			return s.text("新建自定义命令")
		},
		Children: []core.Node{body},
		Footer: []core.Node{
			ui.Button{Text: s.text("取消"), Variant: ui.ButtonSecondary, TestID: "cancel", OnPress: func() { d.open = false; s.invalidate() }},
			ui.Button{
				Text:     s.text("保存"),
				Variant:  ui.ButtonPrimary,
				TestID:   "confirm",
				Disabled: func() bool { return !ready() },
				OnPress:  s.submitCustomCommandEditor,
			},
		},
	}
}

// customCmdPromptDialog prompts for dynamic input fields before executing a
// custom command.
func (s *settings) customCmdPromptDialog(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	p := &s.customCmdPrompt
	shown := core.NewMemo(cx, func() bool { s.track(); return p.open })
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if !shown.Get() {
			return nil
		}
		var fields []core.Node
		for i, in := range p.cmd.Inputs {
			field := in
			label := field.Label
			if label == "" {
				label = field.Name
			}
			var control core.Node
			if field.Type == customcmd.InputSelect && len(field.Options) > 0 {
				opts := make([]ui.Option[string], len(field.Options))
				for j, o := range field.Options {
					opts[j] = ui.Option[string]{Value: o, Label: o}
				}
				control = ui.Select[string]{
					Options:  opts,
					Value:    func() string { s.track(); return p.values[field.Name] },
					OnChange: func(v string) { p.values[field.Name] = v; s.invalidate() },
					Label:    label,
					TestID:   "customcmd-input-" + field.Name,
					Style:    core.Style{Width: core.Pct(100)},
				}
			} else {
				control = ui.Input{
					Value:       func() string { s.track(); return p.values[field.Name] },
					Label:       label,
					Placeholder: field.Default,
					AutoFocus:   i == 0,
					TestID:      "customcmd-input-" + field.Name,
					OnChange:    func(v string) { p.values[field.Name] = v; s.invalidate() },
					OnSubmit: func(v string) {
						p.values[field.Name] = v
						s.submitCustomCommandPrompt()
					},
				}
			}
			fields = append(fields, core.View{
				Style:    core.Style{Gap: 4},
				Children: []core.Node{ui.Text(label, 12, ui.Medium, colors.Muted), control},
			})
		}
		return core.View{Style: core.Style{Gap: 10}, Children: fields}
	})
	return ui.Dialog{
		TestID:       "customcmd-prompt-dialog",
		Inset:        ui.HeaderHeight,
		Style:        core.Style{Width: core.Pt(400), MaxWidth: core.Pct(100)},
		Open:         func() bool { s.track(); return p.open },
		OnOpenChange: func(open bool, _ reason) { p.open = open; s.invalidate() },
		TitleFunc:    func() string { s.track(); return p.cmd.Name },
		Children:     []core.Node{body},
		Footer: []core.Node{
			ui.Button{Text: s.text("取消"), Variant: ui.ButtonSecondary, TestID: "cancel", OnPress: func() { p.open = false; s.invalidate() }},
			ui.Button{Text: s.text("运行"), Variant: ui.ButtonPrimary, TestID: "confirm", OnPress: s.submitCustomCommandPrompt},
		},
	}
}

func (s *settings) submitCustomCommandPrompt() {
	p := &s.customCmdPrompt
	if !p.open {
		return
	}
	cmd := p.cmd
	cmdCtx := p.baseCtx
	vals := make(map[string]string, len(p.values))
	for k, v := range p.values {
		vals[k] = v
	}
	cmdCtx.UserInputs = vals
	p.open = false
	s.invalidate()
	s.executeCustomCommand(cmd, cmdCtx)
}

// customCmdOutputDialog displays live/final output, exit status, and a Cancel
// button while a custom command runs.
func (s *settings) customCmdOutputDialog(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	o := &s.customCmdOutput
	shown := core.NewMemo(cx, func() bool { s.track(); return o.open })
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if !shown.Get() {
			return nil
		}
		statusText := func() string {
			s.track()
			if o.running {
				return s.text("正在运行…")
			}
			if o.problem != "" {
				return fmt.Sprintf(s.text("退出码 %d：%s"), o.exitCode, o.problem)
			}
			return fmt.Sprintf(s.text("已完成（退出码 %d）"), o.exitCode)
		}
		statusColor := func() core.Color {
			s.track()
			if o.problem != "" {
				return colors.Danger()
			}
			return colors.Muted()
		}
		return core.View{
			Style: core.Style{Gap: 8},
			Children: []core.Node{
				core.Text{
					TestID:      "customcmd-output-status",
					ContentFunc: statusText,
					Style:       core.Style{FontSize: 12},
					StyleFunc:   ui.Colored(statusColor),
				},
				core.View{
					Style: core.Style{Height: core.Pt(240), CornerRadius: 8, BorderWidth: 1, Overflow: core.Hidden},
					StyleFunc: func() core.Style {
						return core.Style{Background: colors.Inset(), BorderColor: colors.Border()}
					},
					Children: []core.Node{
						ui.ScrollView{
							Style: ui.FillRest.Merge(core.Style{Padding: core.All(10)}),
							Children: []core.Node{
								core.Text{
									TestID:     "customcmd-output-text",
									Selectable: core.SelectableOn,
									ContentFunc: func() string {
										s.track()
										if o.output == "" && !o.running {
											return s.text("（无输出）")
										}
										return o.output
									},
									Style:     core.Style{FontSize: 12, FontFamily: core.FontMonospace},
									StyleFunc: ui.Colored(colors.Text),
								},
							},
						},
					},
				},
			},
		}
	})
	return ui.Dialog{
		TestID: "customcmd-output-dialog",
		Inset:  ui.HeaderHeight,
		Style:  core.Style{Width: core.Pt(560), MaxWidth: core.Pct(100)},
		Open:   func() bool { s.track(); return o.open },
		OnOpenChange: func(open bool, _ reason) {
			if !open {
				s.closeCustomCommandOutput()
			}
		},
		TitleFunc: func() string { s.track(); return o.title },
		Children:  []core.Node{body},
		Footer: []core.Node{
			core.Dynamic(func(cx *core.Scope) core.Node {
				s.track()
				if o.running {
					return ui.Button{Text: s.text("取消"), Variant: ui.ButtonDanger, TestID: "cancel", OnPress: func() {
						s.cancelCustomCommandOutput()
						s.customCmdOutput.problem = s.text("已取消")
						s.invalidate()
					}}
				}
				return ui.Button{Text: s.text("关闭"), Variant: ui.ButtonPrimary, TestID: "close", OnPress: s.closeCustomCommandOutput}
			}),
		},
	}
}

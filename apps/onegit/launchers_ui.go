package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/icons/lucide"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/oneo-me/onegit/apps/onegit/internal/exttools"
	"github.com/oneo-me/onegit/apps/onegit/internal/launchers"
)

// detectLaunchers finds this computer's file manager, terminals, development
// tools and external diff/merge tools off the engine.
func (s *settings) detectLaunchers() {
	detectExt := s.detectTools
	if detectExt == nil {
		detectExt = func() []exttools.Tool { return exttools.Detect(nil) }
	}
	post := s.poster()
	go func() {
		found := launchers.Detect()
		tools := detectExt()
		post(func() {
			s.installed = found
			s.installedTools = tools
			s.invalidate()
		})
	}()
}

// launcher is the chosen launcher of kind. The file manager has no
// preference: it is the platform's own.
func (s *settings) launcher(kind string) *launchers.Installed {
	switch kind {
	case launchers.Terminal:
		return launchers.Resolve(s.installed, kind, s.values.Terminal)
	case launchers.Editor:
		return launchers.Resolve(s.installed, kind, s.values.Editor)
	}
	return launchers.Resolve(s.installed, kind, "")
}

// launcherButtons follow the centered Git sync pill with quiet ghost icon
// buttons opening the selected worktree in the chosen file manager, terminal,
// external editor and hosting web page, followed by a hairline divider when
// any launcher button is shown.
func (s *settings) launcherButtons(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	key := func() string {
		s.track()
		provider, page := s.gitView().HostingPage()
		k := s.overview.SelectedPath + "\x00" + provider + "\x00" + page
		for _, kind := range launchers.Kinds {
			if l := s.launcher(kind); l != nil {
				k += "\x00" + l.ID
			}
		}
		return k
	}
	return region(cx, key, func(cx *core.Scope) core.Node {
		var buttons []core.Node
		if dir := s.overview.SelectedPath; dir != "" {
			for _, kind := range launchers.Kinds {
				if l := s.launcher(kind); l != nil {
					inst := l
					buttons = append(buttons, ui.IconButton{
						Icon:     launchers.Glyph(kind),
						Label:    fmt.Sprintf(s.text("在 %s 中打开"), inst.Name),
						Variant:  ui.IconButtonGhost,
						Size:     28,
						IconSize: 15,
						Tint:     colors.Muted,
						TestID:   "launcher-" + kind,
						OnPress:  func() { s.openWith(inst, dir) },
					})
				}
			}
		}
		if provider, page := s.gitView().HostingPage(); provider != "" && page != "" {
			u := page
			buttons = append(buttons, ui.IconButton{
				Icon:     lucide.Globe,
				Label:    fmt.Sprintf(s.text("在 %s 上打开"), provider),
				Variant:  ui.IconButtonGhost,
				Size:     28,
				IconSize: 15,
				Tint:     colors.Muted,
				TestID:   "open-github",
				OnPress:  func() { s.openExternalURL(u) },
			})
		}
		if len(buttons) == 0 {
			return nil
		}
		group := core.View{
			Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 2, FlexShrink: core.NoShrink},
			Children: buttons,
		}
		divider := core.View{
			TestID: "title-launcher-divider",
			Style:  core.Style{Width: core.Pt(1), Height: core.Pt(16), Margin: core.Symmetric(0, 4), FlexShrink: core.NoShrink},
			StyleFunc: func() core.Style {
				return core.Style{Background: colors.Line()}
			},
		}
		return core.View{
			Style:    core.Style{Direction: core.Row, AlignItems: core.AlignCenter, FlexShrink: core.NoShrink},
			Children: []core.Node{group, divider},
		}
	})
}

// openInEditor opens path in the configured external editor off the engine,
// showing a toast if none is configured or launching fails. Safe to call from
// any goroutine.
func (s *settings) openInEditor(path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	s.post(func() {
		l := s.launcher(launchers.Editor)
		if l == nil {
			s.showToast(ui.ToastContent{
				ID:          "open-editor",
				Type:        ui.ToastError,
				Title:       s.text("未配置外部编辑器"),
				Description: s.text("请在“设置 → 工具”中选择开发工具。"),
			})
			return
		}
		s.openWith(l, path)
	})
}

// openInTerminal opens dir in the configured terminal off the engine, showing
// a toast if none is configured or launching fails. Safe to call from any
// goroutine.
func (s *settings) openInTerminal(dir string) {
	if strings.TrimSpace(dir) == "" {
		return
	}
	s.post(func() {
		l := s.launcher(launchers.Terminal)
		if l == nil {
			s.showToast(ui.ToastContent{
				ID:          "open-terminal",
				Type:        ui.ToastError,
				Title:       s.text("未配置终端"),
				Description: s.text("请在“设置 → 工具”中选择终端。"),
			})
			return
		}
		s.openWith(l, dir)
	})
}

// openWith opens dir with the launcher off the engine, showing a toast
// when it fails.
func (s *settings) openWith(l *launchers.Installed, dir string) {
	run := s.runLauncher
	if run == nil {
		run = launchers.Run
	}
	cmd, name := l.Command(dir), l.Name
	post := s.poster()
	go func() {
		if err := run(cmd); err != nil {
			post(func() {
				s.showToast(ui.ToastContent{Type: ui.ToastError, Title: fmt.Sprintf(s.text("无法打开 %s"), name), Description: err.Error()})
			})
		}
	}()
}

// launcherSetting offers automatic choice, the installed launchers of kind
// and hiding the button. A saved launcher that is not installed stays listed.
// Only it is built again once the launchers are found.
func (s *settings) launcherSetting(kind, label string) core.Node {
	value := func() string {
		s.track()
		if kind == launchers.Terminal {
			return s.values.Terminal
		}
		return s.values.Editor
	}
	key := func() string {
		s.track()
		k := ""
		for _, l := range s.installed {
			k += l.ID + ","
		}
		return k
	}
	return core.Func(func(cx *core.Scope) core.Node {
		return region(cx, key, func(cx *core.Scope) core.Node {
			choices := []string{""}
			for _, l := range s.installed {
				if l.Kind == kind {
					choices = append(choices, l.ID)
				}
			}
			if v := core.Untracked(cx, value); v != "" && v != launchers.None && !slices.Contains(choices, v) {
				choices = append(choices, v)
			}
			choices = append(choices, launchers.None)
			var options []ui.Option[string]
			for _, id := range choices {
				options = append(options, ui.Option[string]{Value: id, Label: s.launcherName(kind, id)})
			}
			return settingsSelect(label, options, value, func(chosen string) {
				next := s.values
				if kind == launchers.Terminal {
					next.Terminal = chosen
				} else {
					next.Editor = chosen
				}
				s.save(next)
			}, "launcher-"+kind)
		})
	})
}

// launcherName labels a choice; automatic names the launcher it resolves to.
func (s *settings) launcherName(kind, id string) string {
	switch id {
	case launchers.None:
		return s.text("不显示")
	case "":
		if l := launchers.Resolve(s.installed, kind, ""); l != nil {
			return fmt.Sprintf(s.text("自动（%s）"), l.Name)
		}
		return s.text("自动")
	}
	if l := launchers.Resolve(s.installed, kind, id); l != nil && l.ID == id {
		return l.Name
	}
	if l, ok := launchers.ByID(id); ok {
		return fmt.Sprintf(s.text("%s（未安装）"), l.Name)
	}
	return id
}

// resolveExternalDiffTool resolves the configured external diff tool (preset or
// custom command template), returning nil when none is configured.
func (s *settings) resolveExternalDiffTool() *exttools.Tool {
	return s.resolveExternalTool("diff", s.values.DiffTool, s.values.DiffToolCommand)
}

// resolveExternalMergeTool resolves the configured external merge tool (preset
// or custom command template), returning nil when none is configured.
func (s *settings) resolveExternalMergeTool() *exttools.Tool {
	return s.resolveExternalTool("merge", s.values.MergeTool, s.values.MergeToolCommand)
}

func (s *settings) resolveExternalTool(kind, choice, customCmd string) *exttools.Tool {
	if choice == "" {
		return nil
	}
	if choice == exttools.CustomID {
		tokens, err := exttools.SplitCommandTemplate(strings.TrimSpace(customCmd))
		if err != nil || len(tokens) == 0 {
			return nil
		}
		tool := exttools.CustomTool("Custom", tokens[0], "", "")
		if len(tokens) > 1 {
			if kind == "diff" {
				tool.DiffArgs = tokens[1:]
			} else {
				tool.MergeArgs = tokens[1:]
			}
		}
		return &tool
	}
	for i := range s.installedTools {
		t := s.installedTools[i]
		if t.ID != choice {
			continue
		}
		if kind == "diff" && t.SupportsDiff {
			return &t
		}
		if kind == "merge" && t.SupportsMerge {
			return &t
		}
	}
	return nil
}

// externalToolSetting renders the External Diff or Merge Tool selector in
// Settings -> Tools, plus a Custom Command Template field when Custom is chosen.
func (s *settings) externalToolSetting(kind, label string) core.Node {
	value := func() string {
		s.track()
		if kind == "diff" {
			return s.values.DiffTool
		}
		return s.values.MergeTool
	}
	commandValue := func() string {
		s.track()
		if kind == "diff" {
			return s.values.DiffToolCommand
		}
		return s.values.MergeToolCommand
	}
	key := func() string {
		s.track()
		var b strings.Builder
		b.WriteString(s.language())
		for _, t := range s.installedTools {
			b.WriteString("|")
			b.WriteString(t.ID)
		}
		v := value()
		if v != "" && v != exttools.CustomID {
			b.WriteString("|sel:")
			b.WriteString(v)
		}
		return b.String()
	}
	selectID := kind + "-tool"
	cmdID := kind + "-tool-command"
	placeholder := "/path/to/diff $LOCAL $REMOTE"
	if kind == "merge" {
		placeholder = "/path/to/merge $BASE $LOCAL $REMOTE $MERGED"
	}
	return core.Func(func(cx *core.Scope) core.Node {
		colors := ui.ColorsOf(cx)
		picker := region(cx, key, func(cx *core.Scope) core.Node {
			choices := []string{""}
			for _, t := range s.installedTools {
				if (kind == "diff" && t.SupportsDiff) || (kind == "merge" && t.SupportsMerge) {
					choices = append(choices, t.ID)
				}
			}
			if v := core.Untracked(cx, value); v != "" && v != exttools.CustomID && !slices.Contains(choices, v) {
				choices = append(choices, v)
			}
			choices = append(choices, exttools.CustomID)
			options := make([]ui.Option[string], 0, len(choices))
			for _, id := range choices {
				options = append(options, ui.Option[string]{Value: id, Label: s.externalToolName(id)})
			}
			return settingsSelect(label, options, value, func(chosen string) {
				next := s.values
				if kind == "diff" {
					next.DiffTool = chosen
				} else {
					next.MergeTool = chosen
				}
				s.save(next)
			}, selectID)
		})
		customField := core.Show{
			When: func() bool { return value() == exttools.CustomID },
			Then: func(cx *core.Scope) core.Node {
				return core.View{
					Style: core.Style{Gap: 4, Width: core.Pct(100)},
					Children: []core.Node{
						ui.Text(s.text("自定义命令模板"), 11.5, ui.Regular, colors.Muted),
						ui.Input{
							Value:       commandValue,
							Label:       s.text("自定义命令模板"),
							Placeholder: placeholder,
							TestID:      cmdID,
							Style:       core.Style{Width: core.Pct(100)},
							OnChange: func(cmd string) {
								next := s.values
								if kind == "diff" {
									next.DiffToolCommand = cmd
								} else {
									next.MergeToolCommand = cmd
								}
								s.save(next)
							},
						},
					},
				}
			},
		}
		return core.View{Style: core.Style{Gap: 8, Width: core.Pct(100)}, Children: []core.Node{picker, customField}}
	})
}

func (s *settings) externalToolName(id string) string {
	switch id {
	case "":
		return s.text("无")
	case exttools.CustomID:
		return s.text("自定义")
	}
	for _, t := range s.installedTools {
		if t.ID == id {
			return t.Name
		}
	}
	if p, ok := exttools.PresetByID(id); ok {
		return fmt.Sprintf(s.text("%s（未安装）"), p.Name)
	}
	return id
}

// openExternalDiff stages left/right content in a temporary pair and launches
// the configured external diff tool off-engine.
func (s *settings) openExternalDiff(leftName string, left []byte, rightName string, right []byte) {
	tool := s.resolveExternalDiffTool()
	if tool == nil {
		s.showToast(ui.ToastContent{
			ID:          "external-diff",
			Type:        ui.ToastError,
			Title:       s.text("未配置外部差异工具"),
			Description: s.text("请在“设置 → 工具”中选择外部差异工具。"),
		})
		return
	}
	if leftName == "" {
		leftName = rightName
	}
	if rightName == "" {
		rightName = leftName
	}
	t := *tool
	run := s.runExtTool
	post := s.poster()
	go func() {
		pair, err := exttools.WriteTempPair("", "onegit-diff", leftName, left, rightName, right)
		if err != nil {
			post(func() {
				s.showToast(ui.ToastContent{ID: "external-diff", Type: ui.ToastError, Title: fmt.Sprintf(s.text("无法打开 %s"), t.Name), Description: err.Error()})
			})
			return
		}
		defer pair.Cleanup()
		launcher := exttools.Launcher{Run: run}
		if err := launcher.LaunchDiff(context.Background(), t, pair.LeftPath, pair.RightPath); err != nil {
			post(func() {
				s.showToast(ui.ToastContent{ID: "external-diff", Type: ui.ToastError, Title: fmt.Sprintf(s.text("无法打开 %s"), t.Name), Description: err.Error()})
			})
		}
	}()
}

// openExternalMerge stages base/ours/theirs conflict stages in a temporary
// directory and launches the configured external 3-way merge tool off-engine,
// passing the worktree file as $MERGED.
func (s *settings) openExternalMerge(repoPath, relPath string, base, ours, theirs []byte) {
	tool := s.resolveExternalMergeTool()
	if tool == nil {
		s.showToast(ui.ToastContent{
			ID:          "external-merge",
			Type:        ui.ToastError,
			Title:       s.text("未配置外部合并工具"),
			Description: s.text("请在“设置 → 工具”中选择外部合并工具。"),
		})
		return
	}
	mergedPath := filepath.Join(repoPath, filepath.FromSlash(relPath))
	t := *tool
	run := s.runExtTool
	post := s.poster()
	go func() {
		sessionDir, err := os.MkdirTemp("", "onegit-merge-*")
		if err != nil {
			post(func() {
				s.showToast(ui.ToastContent{ID: "external-merge", Type: ui.ToastError, Title: fmt.Sprintf(s.text("无法打开 %s"), t.Name), Description: err.Error()})
			})
			return
		}
		defer os.RemoveAll(sessionDir)
		fileName := filepath.Base(filepath.FromSlash(relPath))
		if fileName == "" || fileName == "." || fileName == string(filepath.Separator) {
			fileName = "file"
		}
		writeStage := func(sub string, data []byte) (string, error) {
			d := filepath.Join(sessionDir, sub)
			if err := os.MkdirAll(d, 0o700); err != nil {
				return "", err
			}
			p := filepath.Join(d, fileName)
			if err := os.WriteFile(p, data, 0o600); err != nil {
				return "", err
			}
			return p, nil
		}
		basePath, err := writeStage("base", base)
		var localPath, remotePath string
		if err == nil {
			localPath, err = writeStage("local", ours)
		}
		if err == nil {
			remotePath, err = writeStage("remote", theirs)
		}
		if err == nil {
			launcher := exttools.Launcher{Run: run}
			err = launcher.LaunchMerge(context.Background(), t, basePath, localPath, remotePath, mergedPath)
		}
		post(func() {
			if err != nil {
				s.showToast(ui.ToastContent{ID: "external-merge", Type: ui.ToastError, Title: fmt.Sprintf(s.text("无法打开 %s"), t.Name), Description: err.Error()})
				return
			}
			if s.repo.view != nil && s.repo.view.Path() != "" {
				s.repo.view.Reload()
			}
			if s.selectedProject != nil {
				s.refreshSingleProjectTracking(s.selectedProject.Path)
			}
		})
	}()
}

// openExternalURL opens a web URL via the injectable opener or NSGo's
// Scope.OpenURL, showing a toast on failure.
func (s *settings) openExternalURL(rawURL string) {
	if strings.TrimSpace(rawURL) == "" {
		return
	}
	if s.openURL != nil {
		if err := s.openURL(rawURL); err != nil {
			s.showToast(ui.ToastContent{ID: "open-url", Type: ui.ToastError, Title: s.text("无法打开链接"), Description: err.Error()})
		}
		return
	}
	if s.cx == nil {
		return
	}
	s.cx.OpenURL(rawURL, func(opened bool) {
		if !opened {
			s.showToast(ui.ToastContent{ID: "open-url", Type: ui.ToastError, Title: s.text("无法打开链接"), Description: rawURL})
		}
	})
}

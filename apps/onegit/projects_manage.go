package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
)

// cloneDialog holds state for cloning a remote Git repository into a local
// folder and adding it to the sidebar.
type cloneDialog struct {
	open       bool
	url        string
	destDir    string
	folderName string
	running    bool
	problem    string
	version    uint64
	cancel     context.CancelFunc
}

// initDialog holds state for initializing a new Git repository with an
// optional .gitignore template and adding it to the sidebar.
type initDialog struct {
	open      bool
	dir       string
	gitignore string
	running   bool
	problem   string
}

var gitignoreTemplates = map[string]string{
	"go": `# Binaries and build outputs
*.exe
*.exe~
*.dll
*.so
*.dylib
*.test
*.out
/bin/
/dist/

# Dependency directories
/vendor/
`,
	"node": `# Dependencies and logs
node_modules/
npm-debug.log*
yarn-debug.log*
yarn-error.log*
pnpm-debug.log*

# Build outputs
dist/
build/
.next/
.nuxt/
coverage/

# Environment
.env
.env.local
.env.*.local
`,
	"python": `# Byte-compiled / optimized / DLL files
__pycache__/
*.py[cod]
*$py.class

# Virtual environments
.venv/
venv/
ENV/

# Distribution / packaging
build/
dist/
*.egg-info/
.pytest_cache/
`,
	"rust": `# Cargo build artifacts
/target/
**/*.rs.bk
*.pdb
`,
	"os": `# macOS
.DS_Store
.AppleDouble
.LSOverride
._*

# Windows
Thumbs.db
Thumbs.db:encryptable
ehthumbs.db
Desktop.ini
$RECYCLE.BIN/
`,
}

// pickDirectoryWith calls the injectable directory picker, falling back to the
// platform directory dialog on s.cx.
func (s *settings) pickDirectoryWith(opts core.PickDirectoriesOptions, done func(path string, err error)) {
	if s.choosingDirectory {
		return
	}
	pick := s.pickDirectory
	if pick == nil {
		pick = func(o core.PickDirectoriesOptions, cb func(string, error)) {
			if s.cx == nil {
				cb("", nil)
				return
			}
			s.cx.PickDirectories(o, func(dirs []core.Directory, err error) {
				path := ""
				if len(dirs) > 0 {
					path = dirs[0].Path
				}
				cb(path, err)
			})
		}
	}
	s.choosingDirectory = true
	s.invalidate()
	pick(opts, func(path string, err error) {
		s.choosingDirectory = false
		done(path, err)
		s.invalidate()
	})
}

// resolveGitRepo validates that dir is inside a Git repository (or is a bare
// repository) and returns its canonical root path and bare flag.
func resolveGitRepo(ctx context.Context, dir string) (repoPath string, bare bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	env := cleanGitEnv()
	cmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--show-toplevel")
	cmd.Env = env
	hideConsole(cmd)
	if out, topErr := cmd.Output(); topErr == nil {
		top := filepath.Clean(filepath.FromSlash(strings.TrimSpace(string(out))))
		if resolved, rErr := filepath.EvalSymlinks(top); rErr == nil {
			top = resolved
		}
		return top, false, nil
	}
	bareCmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--is-bare-repository")
	bareCmd.Env = env
	hideConsole(bareCmd)
	if out, bareErr := bareCmd.Output(); bareErr == nil && strings.TrimSpace(string(out)) == "true" {
		dirCmd := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--absolute-git-dir")
		dirCmd.Env = env
		hideConsole(dirCmd)
		if gOut, gErr := dirCmd.Output(); gErr == nil {
			root := filepath.Clean(filepath.FromSlash(strings.TrimSpace(string(gOut))))
			if resolved, rErr := filepath.EvalSymlinks(root); rErr == nil {
				root = resolved
			}
			return root, true, nil
		}
	}
	return "", false, errors.New("not a Git repository")
}

// addRepository adds a validated repository to the sidebar (reusing an
// existing scanned or added node if present), persists state, selects it, and
// refreshes its tracking counts.
func (s *settings) addRepository(path string, bare bool) *projectNode {
	clean := filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	if existing := s.findAnyProject(clean); existing != nil {
		existing.Removed = false
		existing.Missing = false
		existing.Repository = true
		existing.Bare = bare
		s.saveSidebarState()
		s.selectProject(existing)
		s.refreshSingleProjectTracking(existing.Path)
		s.invalidate()
		return existing
	}
	node := &projectNode{Path: clean, Repository: true, Bare: bare}
	s.state.AddedProjects = append(s.state.AddedProjects, node)
	s.saveSidebarState()
	s.selectProject(node)
	s.refreshSingleProjectTracking(node.Path)
	s.invalidate()
	return node
}

// openRepository selects an existing sidebar repository for path or validates
// and adds it (such as a submodule) off-engine before selecting it.
func (s *settings) openRepository(path string) {
	clean := filepath.Clean(filepath.FromSlash(strings.TrimSpace(path)))
	if clean == "" {
		return
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = resolved
	}
	if existing := s.findAnyProject(clean); existing != nil {
		existing.Removed = false
		existing.Missing = false
		s.saveSidebarState()
		s.selectProject(existing)
		s.refreshSingleProjectTracking(existing.Path)
		s.invalidate()
		return
	}
	post := s.poster()
	go func() {
		repoPath, bare, err := resolveGitRepo(context.Background(), clean)
		post(func() {
			if err != nil {
				s.showToast(ui.ToastContent{ID: "open-repo", Type: ui.ToastError, Title: s.text("无法打开仓库"), Description: err.Error()})
				return
			}
			s.addRepository(repoPath, bare)
		})
	}()
}

// addExistingRepository prompts for a local directory, validates it with Git
// off the engine goroutine, and adds it to the sidebar.
func (s *settings) addExistingRepository() {
	opts := core.PickDirectoriesOptions{
		Title:  s.text("添加现有仓库"),
		Button: s.text("选择"),
		Start:  s.values.ProjectParentDir,
	}
	s.pickDirectoryWith(opts, func(path string, err error) {
		if err != nil {
			s.showToast(ui.ToastContent{ID: "add-repo", Type: ui.ToastError, Title: s.text("无法添加仓库"), Description: err.Error()})
			return
		}
		if path == "" {
			return
		}
		post := s.poster()
		go func() {
			repoPath, bare, resolveErr := resolveGitRepo(context.Background(), path)
			post(func() {
				if resolveErr != nil {
					s.showToast(ui.ToastContent{ID: "add-repo", Type: ui.ToastError, Title: s.text("无法添加仓库"), Description: s.text("所选目录不是有效的 Git 仓库。")})
					return
				}
				s.addRepository(repoPath, bare)
			})
		}()
	})
}

// cloneRepoName derives a default folder name from a remote repository URL or
// local path.
func cloneRepoName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	trimmed = strings.TrimRight(trimmed, "/\\")
	// Handle SCP-style git@host:owner/repo.git
	if !strings.Contains(trimmed, "://") {
		if idx := strings.LastIndexAny(trimmed, ":/\\"); idx >= 0 {
			trimmed = trimmed[idx+1:]
		}
	} else if u, err := url.Parse(trimmed); err == nil {
		p := strings.TrimRight(u.Path, "/")
		if idx := strings.LastIndex(p, "/"); idx >= 0 {
			trimmed = p[idx+1:]
		} else if p != "" {
			trimmed = p
		}
	}
	trimmed = strings.TrimSuffix(trimmed, ".git")
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return ""
	}
	return trimmed
}

func (s *settings) openCloneDialog() {
	s.openCloneDialogIn(s.values.ProjectParentDir)
}

func (s *settings) openCloneDialogIn(destDir string) {
	s.commands.open = false
	if s.cloneDialog.cancel != nil {
		s.cloneDialog.cancel()
	}
	s.cloneDialog = cloneDialog{
		open:    true,
		destDir: destDir,
		version: s.cloneDialog.version + 1,
	}
	s.invalidate()
}

func (s *settings) closeCloneDialog() {
	s.cloneDialog.version++
	if s.cloneDialog.cancel != nil {
		s.cloneDialog.cancel()
		s.cloneDialog.cancel = nil
	}
	s.cloneDialog.running = false
	s.cloneDialog.open = false
	s.invalidate()
}

func (s *settings) cloneTargetPath() string {
	d := &s.cloneDialog
	dest := strings.TrimSpace(d.destDir)
	name := strings.TrimSpace(d.folderName)
	if name == "" {
		name = cloneRepoName(d.url)
	}
	if dest == "" || name == "" {
		return ""
	}
	return filepath.Join(dest, name)
}

func (s *settings) submitCloneDialog() {
	d := &s.cloneDialog
	if d.running {
		return
	}
	repoURL := strings.TrimSpace(d.url)
	target := s.cloneTargetPath()
	if repoURL == "" || target == "" {
		return
	}
	d.running = true
	d.problem = ""
	d.version++
	version := d.version
	ctx, cancel := context.WithCancel(context.Background())
	d.cancel = cancel
	s.invalidate()

	post := s.poster()
	go func() {
		defer cancel()
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			post(func() {
				if d.version != version {
					return
				}
				d.running, d.cancel = false, nil
				d.problem = err.Error()
				s.showToast(ui.ToastContent{ID: "clone-repo", Type: ui.ToastError, Title: s.text("克隆仓库失败"), Description: err.Error()})
				s.invalidate()
			})
			return
		}
		cmd := exec.CommandContext(ctx, "git", "clone", "--", repoURL, target)
		cmd.Env = cleanGitEnv()
		hideConsole(cmd)
		out, err := cmd.CombinedOutput()
		canceled := ctx.Err() != nil
		post(func() {
			if d.version != version || canceled {
				if d.version == version {
					d.running, d.cancel = false, nil
					s.invalidate()
				}
				return
			}
			d.running, d.cancel = false, nil
			if err != nil {
				msg := strings.TrimSpace(string(out))
				if msg == "" {
					msg = err.Error()
				}
				d.problem = msg
				s.showToast(ui.ToastContent{ID: "clone-repo", Type: ui.ToastError, Title: s.text("克隆仓库失败"), Description: msg})
				s.invalidate()
				return
			}
			d.open = false
			s.addRepository(target, false)
			s.showToast(ui.ToastContent{ID: "clone-repo", Type: ui.ToastSuccess, Title: s.text("已克隆仓库"), Description: projectName(target)})
		})
	}()
}

// cloneDialogView prompts for Remote URL, destination folder, and optional
// folder name, running git clone off the engine.
func (s *settings) cloneDialogView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	d := &s.cloneDialog
	ready := func() bool {
		s.track()
		return !d.running && strings.TrimSpace(d.url) != "" && s.cloneTargetPath() != ""
	}
	disabled := func() bool { s.track(); return d.running }
	shown := core.NewMemo(cx, func() bool { s.track(); return d.open })
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if !shown.Get() {
			return nil
		}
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
		destRow := core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
			Children: []core.Node{
				ui.Input{
					Value:       func() string { s.track(); return d.destDir },
					Label:       s.text("目标目录"),
					Placeholder: s.text("选择目标目录"),
					Disabled:    disabled,
					TestID:      "clone-dest",
					Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
					OnChange:    func(v string) { d.destDir = v; s.invalidate() },
				},
				ui.Button{
					Text:     s.text("浏览…"),
					Variant:  ui.ButtonSecondary,
					Disabled: func() bool { s.track(); return d.running || s.choosingDirectory },
					TestID:   "clone-browse",
					OnPress: func() {
						s.pickDirectoryWith(core.PickDirectoriesOptions{Title: s.text("选择目标目录"), Button: s.text("选择"), Start: d.destDir}, func(path string, err error) {
							if err != nil {
								d.problem = err.Error()
								return
							}
							if path != "" {
								d.destDir = filepath.Clean(path)
							}
						})
					},
				},
			},
		}
		return core.View{
			Style: core.Style{Gap: 10},
			Children: []core.Node{
				core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					ui.Text(s.text("远程仓库地址"), 12, ui.Medium, colors.Muted),
					ui.Input{
						Value:       func() string { s.track(); return d.url },
						Label:       s.text("远程仓库地址"),
						Placeholder: "https://github.com/owner/repo.git",
						AutoFocus:   true,
						Disabled:    disabled,
						TestID:      "clone-url",
						OnChange:    func(v string) { d.url = v; s.invalidate() },
						OnSubmit:    func(v string) { d.url = v; s.submitCloneDialog() },
					},
				}},
				core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					ui.Text(s.text("目标目录"), 12, ui.Medium, colors.Muted),
					destRow,
				}},
				core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					ui.Text(s.text("文件夹名称（可选）"), 12, ui.Medium, colors.Muted),
					ui.Input{
						Value: func() string { s.track(); return d.folderName },
						Label: s.text("文件夹名称（可选）"),
						PlaceholderFunc: func() string {
							s.track()
							if derived := cloneRepoName(d.url); derived != "" {
								return derived
							}
							return s.text("默认使用仓库名称")
						},
						Disabled: disabled,
						TestID:   "clone-name",
						OnChange: func(v string) { d.folderName = v; s.invalidate() },
						OnSubmit: func(v string) { d.folderName = v; s.submitCloneDialog() },
					},
				}},
				problem,
			},
		}
	})
	return ui.Dialog{
		TestID: "clone-dialog",
		Inset:  ui.HeaderHeight,
		Style:  core.Style{Width: core.Pt(440), MaxWidth: core.Pct(100)},
		Open:   func() bool { s.track(); return d.open },
		OnOpenChange: func(open bool, _ reason) {
			if !open {
				s.closeCloneDialog()
			}
		},
		NoCloseOnBackdropPress: true,
		Title:                  s.text("克隆仓库"),
		Children:               []core.Node{body},
		Footer: []core.Node{
			ui.Button{Text: s.text("取消"), Variant: ui.ButtonSecondary, TestID: "cancel", OnPress: s.closeCloneDialog},
			ui.Button{
				Text:     s.text("克隆"),
				Variant:  ui.ButtonPrimary,
				TestID:   "confirm",
				Busy:     func() bool { s.track(); return d.running },
				Disabled: func() bool { return !ready() },
				OnPress:  s.submitCloneDialog,
			},
		},
	}
}

func (s *settings) openInitDialog() {
	s.openInitDialogIn("")
}

func (s *settings) openInitDialogIn(dir string) {
	s.commands.open = false
	s.initDialog = initDialog{open: true, dir: dir}
	s.invalidate()
}

func (s *settings) submitInitDialog() {
	d := &s.initDialog
	if d.running {
		return
	}
	dir := strings.TrimSpace(d.dir)
	if dir == "" {
		return
	}
	dir = filepath.Clean(dir)
	templateKey := d.gitignore
	d.running = true
	d.problem = ""
	s.invalidate()

	post := s.poster()
	go func() {
		err := initGitRepository(context.Background(), dir, templateKey)
		post(func() {
			d.running = false
			if err != nil {
				d.problem = err.Error()
				s.showToast(ui.ToastContent{ID: "init-repo", Type: ui.ToastError, Title: s.text("初始化仓库失败"), Description: err.Error()})
				s.invalidate()
				return
			}
			d.open = false
			s.addRepository(dir, false)
			s.showToast(ui.ToastContent{ID: "init-repo", Type: ui.ToastSuccess, Title: s.text("已初始化仓库"), Description: projectName(dir)})
		})
	}()
}

// initGitRepository runs `git init` in dir and optionally writes a .gitignore
// file from the selected template if one does not already exist.
func initGitRepository(ctx context.Context, dir, templateKey string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "init", dir)
	cmd.Env = cleanGitEnv()
	hideConsole(cmd)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	if content, ok := gitignoreTemplates[templateKey]; ok {
		ignorePath := filepath.Join(dir, ".gitignore")
		if _, err := os.Stat(ignorePath); errors.Is(err, os.ErrNotExist) {
			if err := os.WriteFile(ignorePath, []byte(content), 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

// initDialogView prompts for a directory and optional .gitignore template,
// running git init off the engine.
func (s *settings) initDialogView(cx *core.Scope) core.Node {
	colors := ui.ColorsOf(cx)
	d := &s.initDialog
	ready := func() bool { s.track(); return !d.running && strings.TrimSpace(d.dir) != "" }
	disabled := func() bool { s.track(); return d.running }
	shown := core.NewMemo(cx, func() bool { s.track(); return d.open })
	options := []ui.Option[string]{
		{Value: "", Label: s.text("无")},
		{Value: "go", Label: "Go"},
		{Value: "node", Label: "Node"},
		{Value: "python", Label: "Python"},
		{Value: "rust", Label: "Rust"},
		{Value: "os", Label: "macOS + Windows"},
	}
	body := core.Dynamic(func(cx *core.Scope) core.Node {
		if !shown.Get() {
			return nil
		}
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
		dirRow := core.View{
			Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
			Children: []core.Node{
				ui.Input{
					Value:       func() string { s.track(); return d.dir },
					Label:       s.text("文件夹"),
					Placeholder: s.text("选择文件夹"),
					AutoFocus:   true,
					Disabled:    disabled,
					TestID:      "init-dir",
					Style:       core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), MinWidth: core.Pt(0)},
					OnChange:    func(v string) { d.dir = v; s.invalidate() },
					OnSubmit:    func(v string) { d.dir = v; s.submitInitDialog() },
				},
				ui.Button{
					Text:     s.text("浏览…"),
					Variant:  ui.ButtonSecondary,
					Disabled: func() bool { s.track(); return d.running || s.choosingDirectory },
					TestID:   "init-browse",
					OnPress: func() {
						start := d.dir
						if start == "" {
							start = s.values.ProjectParentDir
						}
						s.pickDirectoryWith(core.PickDirectoriesOptions{Title: s.text("选择文件夹"), Button: s.text("选择"), Start: start}, func(path string, err error) {
							if err != nil {
								d.problem = err.Error()
								return
							}
							if path != "" {
								d.dir = filepath.Clean(path)
							}
						})
					},
				},
			},
		}
		return core.View{
			Style: core.Style{Gap: 10},
			Children: []core.Node{
				core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					ui.Text(s.text("文件夹"), 12, ui.Medium, colors.Muted),
					dirRow,
				}},
				core.View{Style: core.Style{Gap: 4}, Children: []core.Node{
					ui.Text(s.text(".gitignore 模板"), 12, ui.Medium, colors.Muted),
					ui.Select[string]{
						Options:  options,
						Value:    func() string { s.track(); return d.gitignore },
						OnChange: func(v string) { d.gitignore = v; s.invalidate() },
						Disabled: disabled,
						Label:    s.text(".gitignore 模板"),
						TestID:   "init-gitignore",
						Style:    core.Style{Width: core.Pct(100)},
					},
				}},
				problem,
			},
		}
	})
	return ui.Dialog{
		TestID: "init-dialog",
		Inset:  ui.HeaderHeight,
		Style:  core.Style{Width: core.Pt(420), MaxWidth: core.Pct(100)},
		Open:   func() bool { s.track(); return d.open },
		OnOpenChange: func(open bool, _ reason) {
			if !d.running {
				d.open = open
				s.invalidate()
			}
		},
		Title:    s.text("初始化仓库"),
		Children: []core.Node{body},
		Footer: []core.Node{
			ui.Button{Text: s.text("取消"), Variant: ui.ButtonSecondary, Disabled: disabled, TestID: "cancel", OnPress: func() { d.open = false; s.invalidate() }},
			ui.Button{
				Text:     s.text("初始化"),
				Variant:  ui.ButtonPrimary,
				TestID:   "confirm",
				Busy:     func() bool { s.track(); return d.running },
				Disabled: func() bool { return !ready() },
				OnPress:  s.submitInitDialog,
			},
		},
	}
}

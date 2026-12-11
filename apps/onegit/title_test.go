package main

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/ui"
	"github.com/oneo-me/onegit/apps/onegit/internal/launchers"
)

// The repository's actions live in the title bar beside its name, not in a
// strip of their own.
func TestRepositoryTitleActions(t *testing.T) {
	root := tempDir(t)
	repo := filepath.Join(root, "demo")
	testGit(t, "init", repo)
	s := &settings{systemLanguage: "zh-CN", selectedProject: &projectNode{Path: repo, Repository: true}}
	app := show(t, s, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Direction: core.Row, Width: core.Pt(800), Height: core.Pt(ui.HeaderHeight), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter},
			Children: []core.Node{s.repositoryTitle(cx)}}
	})
	app.WaitFor("text:demo", time.Second)
	for _, op := range []string{"fetch", "pull", "push", "stash"} {
		if b := app.Find("id:toolbar-" + op).Bounds(); b.Origin.Y < 0 || b.Origin.Y+b.Size.Height > ui.HeaderHeight {
			t.Fatalf("%s outside the title bar: %+v", op, b)
		}
	}
	if !app.Exists("id:project-title-tooltip") {
		t.Fatal("project title tooltip missing")
	}

	// The 4-action Git sync pill sits centered in the title bar, and the
	// utilities menu sits on the right without pulling center off balance.
	fetch, stash := app.Find("id:toolbar-fetch").Bounds(), app.Find("id:toolbar-stash").Bounds()
	if mid := (fetch.Origin.X + stash.Origin.X + stash.Size.Width) / 2; mid < 380 || mid > 420 {
		t.Fatalf("toolbar not centered: %v to %v (mid=%v)", fetch, stash, mid)
	}
	tools := app.Find("id:toolbar-tools").Bounds()
	if tools.Origin.X < stash.Origin.X+stash.Size.Width || tools.Origin.X+tools.Size.Width > 800 {
		t.Fatalf("toolbar-tools out of bounds: %+v (stash=%+v)", tools, stash)
	}
	s.overview.Worktrees = []worktree{{Path: repo}, {Path: filepath.Join(root, "feature")}}
	s.invalidate()
	if !app.Exists("text:demo") || app.Exists("text:feature") {
		t.Fatal("worktrees in the title bar")
	}
}

// The Git actions are followed by the chosen launchers for the selected
// worktree and the repository's hosting page; a launcher that fails shows a
// toast.
func TestRepositoryTitleLaunchers(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "demo")
	testGit(t, "init", repo)
	testGit(t, "-C", repo, "remote", "add", "origin", "git@github.com:o/demo.git")
	s := &settings{statePath: filepath.Join(t.TempDir(), "state.yaml"), systemLanguage: "en",
		values: preferences{ProjectParentDir: root, Editor: launchers.None}}
	for _, id := range []string{"finder", "ghostty", "vscode"} {
		l, _ := launchers.ByID(id)
		s.installed = append(s.installed, launchers.Installed{Launcher: l, Path: "/Applications/" + l.Name + ".app"})
	}
	ran := make(chan *exec.Cmd, 2)
	s.runLauncher = func(cmd *exec.Cmd) error { ran <- cmd; return errors.New("denied") }
	app := show(t, s, func(cx *core.Scope) core.Node {
		return core.View{Style: core.Style{Direction: core.Row, Width: core.Pt(1000), Height: core.Pt(ui.HeaderHeight), Padding: core.Symmetric(0, 8), AlignItems: core.AlignCenter},
			Children: []core.Node{s.repositoryTitle(cx)}}
	})
	s.scanProjects()
	waitFor(t, app, func() bool {
		_, page := s.gitView().HostingPage()
		return !s.scanning && !s.overview.Loading && !s.repositoryLoading() && page != ""
	})
	toolbarEnd := app.Find("id:toolbar-stash").Bounds()
	for _, id := range []string{"launcher-files", "launcher-terminal", "open-github", "title-launcher-divider", "toolbar-tools"} {
		if b := app.WaitFor("id:"+id, time.Second).Bounds(); b.Origin.X < toolbarEnd.Origin.X+toolbarEnd.Size.Width || b.Origin.X+b.Size.Width > 1000 {
			t.Fatalf("%s out of right zone bounds: %+v (toolbarEnd=%+v)", id, b, toolbarEnd)
		}
	}
	if app.Exists("id:launcher-editor") {
		t.Fatal("hidden editor shown")
	}
	app.Press("id:open-github")
	if opened := app.OpenedURLs; len(opened) != 1 || opened[0] != "https://github.com/o/demo" {
		t.Fatalf("opened: %v", opened)
	}
	app.Press("id:launcher-terminal")
	select {
	case cmd := <-ran:
		if !strings.HasSuffix(cmd.Args[len(cmd.Args)-1], repo) {
			t.Fatalf("launched %v", cmd.Args)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("launcher did not run")
	}
	waitFor(t, app, func() bool { return s.lastToast.Title != "" })
	if s.lastToast.Title != "Could not open Ghostty" || s.lastToast.Description != "denied" {
		t.Fatalf("toast: %+v", s.lastToast)
	}

	// OpenInEditor / OpenInTerminal hooks dispatch safely off-engine and report
	// unconfigured tools via toast.
	s.lastToast = ui.ToastContent{}
	go s.openInEditor(repo)
	waitFor(t, app, func() bool { return s.lastToast.Title == "No external editor configured" })

	go s.openInTerminal(repo)
	waitFor(t, app, func() bool { return len(ran) > 0 })
	if cmd := <-ran; !strings.HasSuffix(cmd.Args[len(cmd.Args)-1], repo) {
		t.Fatalf("openInTerminal launched %v", cmd.Args)
	}
}

// Narrow title bars (540pt usable, matching a 900pt Windows window with sidebar
// and caption controls) switch the center sync pill to compact mode, keep the
// pill centered, truncate the project name cleanly, and never shrink or clip
// the right-side launchers or utilities.
func TestRepositoryTitleNarrowWidthNoClipAndCentering(t *testing.T) {
	root, err := filepath.EvalSymlinks(tempDir(t))
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "very-long-repository-name-that-truncates-cleanly")
	testGit(t, "init", repo)
	testGit(t, "-C", repo, "remote", "add", "origin", "https://gitlab.com/team/very-long.git")

	s := &settings{
		statePath:      filepath.Join(t.TempDir(), "state.yaml"),
		systemLanguage: "en",
		values:         preferences{ProjectParentDir: root},
	}
	for _, id := range []string{"finder", "ghostty", "vscode"} {
		l, _ := launchers.ByID(id)
		s.installed = append(s.installed, launchers.Installed{Launcher: l, Path: "/Applications/" + l.Name + ".app"})
	}
	const barWidth core.Points = 540
	app := show(t, s, func(cx *core.Scope) core.Node {
		return core.View{
			Style: core.Style{
				Direction:  core.Row,
				Width:      core.Pt(barWidth),
				Height:     core.Pt(ui.HeaderHeight),
				Padding:    core.Symmetric(0, 8),
				AlignItems: core.AlignCenter,
			},
			Children: []core.Node{s.repositoryTitle(cx)},
		}
	})
	s.scanProjects()
	waitFor(t, app, func() bool {
		provider, page := s.gitView().HostingPage()
		return !s.scanning && !s.overview.Loading && !s.repositoryLoading() && provider == "GitLab" && page != ""
	})
	app.WaitFor("id:open-github", time.Second)
	app.Settle()

	// Compact mode hides button text labels so the sync pill stays narrow.
	fetch := app.Find("id:toolbar-fetch").Bounds()
	stash := app.Find("id:toolbar-stash").Bounds()
	if fetch.Size.Width > 44 {
		t.Fatalf("expected compact icon-only Fetch segment at %vpt width, got width=%v", barWidth, fetch.Size.Width)
	}
	if app.Exists("id:toolbar-fetch >> text:Fetch") {
		t.Fatal("compact mode should hide Fetch text label")
	}

	// Center pill stays centered in the 540pt bar.
	mid := (fetch.Origin.X + stash.Origin.X + stash.Size.Width) / 2
	if mid < barWidth/2-20 || mid > barWidth/2+20 {
		t.Fatalf("compact toolbar not centered in %vpt bar: fetch=%+v stash=%+v mid=%v", barWidth, fetch, stash, mid)
	}

	// Left name stays visible (>= 48pt) and never overlaps the center pill.
	nameBounds := app.Find("id:project-title-tooltip").Bounds()
	if nameBounds.Size.Width < 48 || nameBounds.Origin.X+nameBounds.Size.Width > fetch.Origin.X {
		t.Fatalf("left title bounds invalid: name=%+v fetch=%+v", nameBounds, fetch)
	}

	// Every right-side ghost button keeps its full 28pt width and stays strictly inside barWidth.
	prevRight := stash.Origin.X + stash.Size.Width
	for _, id := range []string{"launcher-files", "launcher-terminal", "launcher-editor", "open-github", "toolbar-tools"} {
		b := app.Find("id:" + id).Bounds()
		if b.Size.Width < 27.5 || b.Size.Height < 27.5 {
			t.Fatalf("right control %s shrank below 28pt: %+v", id, b)
		}
		if b.Origin.X < prevRight-0.5 || b.Origin.X+b.Size.Width > barWidth {
			t.Fatalf("right control %s overlapped or clipped in %vpt bar: %+v (prevRight=%v)", id, barWidth, b, prevRight)
		}
		prevRight = b.Origin.X + b.Size.Width
	}

	// Non-GitHub hosting provider opens the GitLab page on press.
	app.Press("id:open-github")
	if opened := app.OpenedURLs; len(opened) != 1 || opened[0] != "https://gitlab.com/team/very-long" {
		t.Fatalf("opened URLs = %v", opened)
	}
}

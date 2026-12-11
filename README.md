<p align="center">
  <img src="apps/onegit/assets/Icon.png" alt="Onegit" width="128">
</p>

<h1 align="center">Onegit</h1>

<p align="center">
  <strong>English</strong> |
  <a href="README.zh-CN.md">简体中文</a>
</p>

<p align="center">
  <a href="https://github.com/oneo-me"><img alt="GitHub" src="https://img.shields.io/badge/GitHub-oneo--me-181717?logo=github&logoColor=white"></a>
  <a href="https://oneo.me"><img alt="Blog" src="https://img.shields.io/badge/Blog-oneo.me-0969da"></a>
  <a href="https://x.com/oneo666"><img alt="X" src="https://img.shields.io/badge/X-%40oneo666-000000?logo=x&logoColor=white"></a>
  <a href="https://github.com/sponsors/oneo-me"><img alt="GitHub Sponsors" src="https://img.shields.io/badge/GitHub%20Sponsors-ea4aaa?logo=githubsponsors&logoColor=white"></a>
</p>

<p align="center">
  Onegit is a worktree-centered native Git client that gathers many repositories in one window. It pairs a unified multi-repository sidebar and in-place worktree switching with full Fork-aligned Git workflows.
</p>

<p align="center">
  <img src="docs/images/screenshot.jpg" alt="Onegit showing a project's commit graph with a commit menu open">
</p>

## Features

- **Unified multi-repo sidebar:** scan a parent directory or add, clone and initialize repositories; pin or drag-to-group projects, assign image or emoji icons, see ahead/behind counts (`↑N ↓M`) and jump with Quick Launch (`⌘P`).
- **Worktree-centered workflow:** switch worktrees in place without `git checkout`, open the shown worktree in the file manager, terminal or editor, and launch external diff/merge tools or Custom Commands (with Fork JSON import).
- **Changes & diffs:** switch tree/flat lists and inline/split diffs, ignore whitespace, expand context, jump hunks (`⌘↑`/`⌘↓`), swipe-compare images, edit `.gitignore`, stop tracking, apply patches and commit with subject-length hints, templates, recent messages and drafts.
- **History, refs & conflicts:** browse the commit graph with ref sorting/hiding/filtering, Quick Find (`⌘F`), history search (`⇧⌘F`), reflog, file history/blame, interactive rebase, Git Bisect and a 3-way merge conflict resolver.
- **Repository tools:** manage branches, tags, remotes, stashes, submodules, Git Flow, Git LFS, Pull Requests (GitHub, GitLab, Bitbucket, Azure DevOps), Repository Statistics & Benchmark, Repository Settings with issue links and an Activity Log.
- **Explicit writes & zero polling:** every Git write runs only on user action (except remotes set to auto-fetch when a worktree opens), with no background polling.

## Run

Onegit is not released yet. Build it from source as described in [Development](#development). Git must be on `PATH` at runtime.

## Getting started

1. Open Settings with `⌘,` to pick a parent directory, or click `+` in the sidebar to add, clone or initialize a repository.
2. Wait for the background scan to populate the sidebar, or press `⌘P` for Quick Launch.
3. Select a project; with several worktrees, double-click one under Worktrees to switch to it in place.
4. Use `⌘1` for Current changes, `⌘2` for All commits, or the title bar for sync, Activity Log and Repository Tools.

## Development

Requirements: macOS, Go 1.27.5 or later, and Xcode. The [NSGo](https://github.com/nsgo-dev/nsgo) CLI is a Go tool dependency in [go.mod](go.mod), so no global install is needed.

Run from the repository root:

```sh
GOWORK=off go mod download
GOWORK=off go tool nsgo dev apps/onegit
```

`go tool nsgo dev apps/onegit` runs Onegit and reloads it after code changes.

Format, check, test and build:

```sh
gofmt -l .
GOWORK=off go tool nsgo check apps/onegit
GOWORK=off go tool nsgo test
GOWORK=off go test -race ./...
GOWORK=off go tool nsgo build apps/onegit
```

Tests are headless and never open windows or native dialogs. The directory, icon and save pickers, the look of each screen, packaging and the app icon need manual review.

`go tool nsgo build apps/onegit` makes every target [apps/onegit/nsgo.yaml](apps/onegit/nsgo.yaml) lists: macOS for Apple silicon and Intel, Windows and Linux for x64 and Arm64. Installers land in `apps/onegit/dist/releases`: disk images, Windows installers, Debian and Arch packages and AppImages. Windows installers need NSIS (`brew install makensis`).

Read [ARCHITECTURE.md](ARCHITECTURE.md) before changing code, and [AGENTS.md](AGENTS.md) for working rules. User-visible changes are listed in [CHANGELOG.md](CHANGELOG.md).

## License

[MIT](LICENSE) © 2026 ONEO.

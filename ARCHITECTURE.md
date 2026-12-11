# Onegit architecture

Onegit is a single Go module at the repository root built on [NSGo](https://github.com/nsgo-dev/nsgo). It combines a unified multi-repository sidebar, a worktree-centered repository page aligned with Fork's Git workflows, and settings with persisted state. All Git access goes through the `git` executable on `PATH`; optional hosting CLIs (`gh` for GitHub, `glab` for GitLab) power repository creation and Pull/Merge Requests, with web fallbacks for other hosts.

The NSGo version is pinned in [go.mod](go.mod). NSGo's `ui` provides the window shell (`SidebarShell`, its sidebar showing the window's material), settings, command palette, lists, trees, dialogs, toasts, diffs, image comparison (`ui.ImageCompare`) and emoji picker (`ui.EmojiPicker`), and `base/commitgraph` the revision graph; Onegit owns application state, persistence and background work. The theme is NSGo's Warm Dusk.

Components hold Onegit's state in plain Go values and a change counter: what changes calls `invalidate`, and the parts that show it read the counter in their bindings or rebuild a region keyed by what they show, so fields being typed in keep their state. Menus are the platform's own popup menus, built from the state when they open.

## Code map

| Path | Responsibility |
| --- | --- |
| `apps/onegit/main.go` | NSGo startup and the main window's options |
| `apps/onegit/settings*.go` | Settings dialog, `config.yaml` preferences, external diff/merge tool config, theme, language and app menu |
| `apps/onegit/customcmd_ui.go` | Custom Commands settings, Fork JSON import, input prompt and streaming output dialogs |
| `apps/onegit/localization.go` | UI strings keyed by their Chinese text, with English translations |
| `apps/onegit/commands.go` | Quick Launch (`⌘P`) command palette data and actions |
| `apps/onegit/projects*.go`, `groups.go`, `state.go` | Project scan, manual add/clone/init, sidebar tree, ahead/behind counts, pinning, groups, image/emoji icons, removal and state |
| `apps/onegit/worktrees*.go` | Worktree listing and the shown worktree |
| `apps/onegit/repository_ui.go`, `launchers_ui.go` | Window root, repository page, title bar, launchers and external diff/merge/URL hooks |
| `apps/onegit/internal/gitview/` | Internal Git view: toolbar, refs pane, changes, commit graph, conflict resolver, submodules, bisect, activity log, tools and Git CLI |
| `apps/onegit/internal/launchers/` | File managers, terminals and development tools: catalog, detection and opening a directory |
| `apps/onegit/internal/customcmd/` | Custom Commands model, YAML/JSON persistence, Fork JSON importer, shell/URL expansion and runner |
| `apps/onegit/internal/exttools/` | External diff/merge tool catalog, cross-platform detection, arg templates and temp-pair staging |
| `apps/onegit/internal/gitflow/` | Pure-Go Git Flow engine over `git` CLI (init, feature, release and hotfix workflows) |
| `apps/onegit/internal/gitlfs/` | Git LFS detection, tracked patterns, file status, locks and sync commands |
| `apps/onegit/internal/gitstats/` | Streaming `git log` repository statistics aggregation and performance benchmark |
| `apps/onegit/internal/hosting/` | Remote URL parsing (GitHub, GitLab, Bitbucket, Azure DevOps), PR/MR CLI client with web fallback and issue link rules |
| `apps/onegit/assets/` | App icon: an Icon Composer project for Apple platforms, a PNG for others |
| `apps/onegit/nsgo.yaml` | Name, identifier, icons and packaging targets; output goes to `apps/onegit/dist/` |

## Boundaries

- The worktree is the unit of context. Branch and working tree state belong to a worktree, never to the repository as a whole.
- Selecting a worktree changes what Onegit reads. It never runs `git checkout` or `git switch`.
- Git write commands run only from an explicit user action: sync, checkout, worktree creation, merge, rebase, fast-forward, refs, staging, discard, commit, reset, cherry-pick, revert, patch, `.gitignore`, stop tracking, conflicts, submodules, bisect, Git Flow, Git LFS, PRs, init/clone and custom commands.
- A remote the user set to fetch automatically is the only write that runs without a click, when a worktree opens; nothing polls.
- Status and sidebar ahead/behind counts refresh on load, scan, switch, write or manual refresh. Onegit does not poll or watch files.
- Git calls run off the engine's goroutine with a clean Git environment. Results return through `Scope.Post` and are dropped if the project or worktree changed meanwhile.
- The sidebar combines the scanned parent directory tree with manually added, cloned or initialized repositories (`addedProjects`), excluding removed projects. It does not infer links between a repository and worktrees outside the parent directory.
- Projects whose paths are gone leave the cache on the next scan; their files are never touched. Only a confirmed missing path counts; permission or Git errors and a missing parent directory do not.
- Projects switch through the sidebar (or Quick Launch and Open Submodule), and worktrees through the view's Worktrees group.
- Empty states stay blank, with no welcome or placeholder text. Errors are always shown.

## Core flows

**Startup.** Onegit restores the cached tree and manually added projects, scans the parent directory in the background, and queries visible repositories' ahead/behind counts in a bounded worker pool. Scan results merge into the cache by path and keep expansion changes. See [Project discovery](docs/architecture/project-discovery.md).

**Opening a project.** Selecting a repository lists all its worktrees, including those outside the parent directory. Onegit then reads changes, commits, refs, submodules, Git Flow/LFS status and hosting remote metadata for the selected worktree. See [Repository page](docs/architecture/repository-page.md).

**User Git actions.** The Git view runs one write action at a time per worktree in the background, logging command output and cancellation in the in-memory Activity Log. Failures show as toasts, and finishing rereads the worktree and refreshes its sidebar tracking count.

## Data and state

Configuration lives in `~/.onegit/config.yaml`, UI state in `~/.onegit/state.yaml` and custom commands in `~/.onegit/custom_commands.yaml`. The same directory is NSGo's data directory.

- All three files write to a temporary file in the same directory, sync, then rename into place.
- In-memory values change only after a successful write. Load and save errors appear in the UI.
- When `~/.onegit` does not exist, an earlier `~/.oneo/onegit` directory is moved there at startup.
- A missing `config.yaml` is imported once from the legacy `Onegit/settings.json` in the user config directory, which is left in place.
- `config.yaml` stores parent directory, theme, language, terminal, editor and external diff/merge tools (`diffTool`, `diffToolCommand`, `mergeTool`, `mergeToolCommand`).
- `state.yaml` covers main window frame, maximized and full-screen state, sidebar width/collapse, scanned cache (`roots`), manually added repositories (`addedProjects`), expansion, pinning, image/emoji icons, groups and last selections.
- `state.yaml` under `gitView` also covers layout, diff preferences (wrap, split, ignore whitespace, context, image swipe), flat file list, ref sort/hide/filter, drafts, pinned refs, reflog, merge type, dialog options, auto-fetch remotes, per-repo issue rules and Git Flow finish options.
- Commit authors' avatars download from GitHub or Gravatar and cache in `avatars/` in the same directory.
- Sidebar ahead/behind counts, Activity Log entries, worktree lists and Git data stay in memory and are never persisted.

## Verification

`go tool nsgo test` and `go test ./...` cover settings and persistence, project scanning, manual add/clone/init, sidebar tracking badges, drag-to-group, emoji/image icons, Quick Launch, external tools, custom commands, worktree switching and the full Git view (diffs, staging, patches, commit box, graph, conflicts, submodules, bisect, activity log, repo settings, issue links, Git Flow, Git LFS, PRs and stats). Tests use real temporary Git repositories, mocked CLIs/launchers/pickers and headless `nsgotest`, never touching `~/.onegit/` or opening native windows.

Review manually: native directory, file, icon and save pickers, visual layout on each screen, packaging and the app icon on each platform.

## Subjects

| Document | When to read |
| --- | --- |
| [Project discovery](docs/architecture/project-discovery.md) | Changing scanning, manual repo management, tracking counts, sidebar tree, pinning, groups or Quick Launch |
| [Repository page](docs/architecture/repository-page.md) | Changing worktree switching, title bar actions, external tools, custom commands or Git view hooks |
| [Git view](docs/architecture/git-view.md) | Changing `apps/onegit/internal/gitview` |

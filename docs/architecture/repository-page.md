# Repository page

The repository page shows one selected project. The window's title bar holds the project's name on the left, the view's toolbar in the middle and the launchers on the right, rather than a strip of their own. The [Git view](git-view.md) of the selected worktree fills the page below it. Onegit owns the title bar's layout, external integrations and which worktree is shown; the view owns its toolbar and everything below it.

## Worktrees

The view's Worktrees group, below Current changes and All commits and above the refs, lists every worktree Git reports for the repository, including worktrees outside the parent directory. It shows only for more than one worktree. The main worktree comes first, named after its directory: the project's name; the shown worktree's name is bold.

Double-clicking another worktree, or a branch it has checked out, switches the page to it in place. That only changes the path the view shows. A worktree added from a ref's menu joins the group once Git lists it, one deleted with its branch leaves it, and the shown worktree stays. Switching projects or worktrees, or closing the window, drops in-flight reads and discards their results.

## Title bar actions

The view's `Toolbar` is centered between the name and the launchers, which keep their width while the name truncates: raised capsules for Fetch, Pull, Push (with commit counts) and Stash, followed by compact buttons for Activity Log, Repository Tools (Git Flow, Git LFS, Pull Requests, Statistics) and Repository Settings. Running actions show a spinner. The view runs one write action at a time per worktree, shows failures as toasts and rereads the worktree after each action.

Raised icon buttons on the right use each kind's glyph rather than the application's icon:

- The file manager, terminal and development tool open the selected worktree. Onegit detects them off-engine via `apps/onegit/internal/launchers` at startup; Settings chooses or hides the terminal and editor, saved as `terminal` and `editor` in `config.yaml`.
- GitHub opens the view's `GitHubPage`: the page of the tracked remote, else `origin` or the only remote, shown only when hosted on GitHub.
- Custom Commands (`id:customcmd-menu`) appears when at least one repository-scoped custom command is enabled.
- A launcher that fails to open shows a toast.

## External diff and merge tools

Settings → Tools configures optional external diff and 3-way merge tools powered by `apps/onegit/internal/exttools`:

- At startup, Onegit detects installed tools off-engine (VS Code, Cursor, Beyond Compare, Kaleidoscope, KDiff3, P4Merge, Meld, WinMerge, Sublime Merge and Araxis Merge), plus a `Custom` option with `$LOCAL`, `$REMOTE`, `$BASE` and `$MERGED` templates.
- Selections save in `config.yaml` as `diffTool`, `diffToolCommand`, `mergeTool` and `mergeToolCommand`.
- Wired into `gitview.Options.OpenExternalDiff` and `OpenExternalMerge`: Onegit stages isolated temporary files off-engine, launches the configured tool, cleans up temporary files on exit, and reloads the view and sidebar tracking count after a merge completes. Missing configuration shows a guidance toast.

## Custom commands

Custom commands persist atomically in `~/.onegit/custom_commands.yaml` via `apps/onegit/internal/customcmd` and are managed under Settings → Custom Commands:

- Commands define a Shell (`auto`, `sh`, `bash`, `cmd`, `powershell`, `pwsh`) or URL action, a target (`repository`, `commit`, `ref`, `branch`, `tag`, `stash`, `file`), optional dynamic input fields (`text`, `select`, `branch`, `ref`, `file`), and wait/output flags.
- Settings offers Add/Edit/Delete, an enabled toggle per command, **Add Starter Templates** (non-destructive defaults), and **Import Fork JSON…** (importing Fork v1/v2 `custom-commands.json` off-engine with deduplicated IDs and warning toasts).
- Enabled repository-scoped commands run from the title bar menu or `⌘P` Quick Launch; `repository_ui.go` also wires `gitview.Options.CustomCommands` and `RunCustomCommand` to populate and execute target-scoped context submenus (commit, branch, tag, stash and file) with full target context.
- Commands with inputs open an input prompt dialog (`id:customcmd-prompt-dialog`); shell commands with output enabled stream combined stdout/stderr into an output modal (`id:customcmd-output-dialog`) with exit code and mid-run cancellation (also cancelled on window close).

## Repository and URL hooks

- **`OpenRepository`:** wired to `gitview` for actions such as **Open Submodule**. If the repository already exists in the sidebar, Onegit selects it immediately; otherwise it validates the path off-engine, adds it to `AddedProjects` and selects it.
- **`OpenURL`:** opens web URLs (issue tracker links, Pull Request pages, custom URL commands) via NSGo's `Scope.OpenURL` (injectable in tests), reporting failures as toasts.

## Onegit's choices for the view

- The view reads when a worktree is shown and after an action; nothing watches files or polls.
- View changes refresh the title bar (such as its GitHub button); `OnWrite` refreshes worktrees on `OpWorktree` and refreshes the selected project's sidebar ahead/behind count.
- Persisted `state.yaml` `gitView` fields cover layout, ref disclosure, diff options (wrap, split, ignore whitespace, context, image swipe), flat file list, ref sort/hide/filter, drafts, pinned refs, reflog, merge type, dialog options, auto-fetch remotes, per-repo issue rules and Git Flow finish options.
- Commit authors' avatars cache in `~/.onegit/avatars/`, downloaded from GitHub or Gravatar.

## Selection defaults

The last selected project and the worktree per project are saved in state. Without a valid saved choice, Onegit selects:

- the first available project, in sidebar order, ignoring collapse;
- the first worktree Git lists.

The view shows the worktree's changes when it has some, else all commits. A missing saved project falls back to an available one. With nothing to select, the content area stays blank.

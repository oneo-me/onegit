# Project discovery

Project discovery builds the unified sidebar from one optional user-chosen parent directory plus any manually added, cloned or initialized repositories. It scans once per startup or directory change, caches results per parent directory and never watches the file system or polls.

## Scanning

The scan walks the parent directory recursively in the background. Each candidate is confirmed with `git`, which resolves the real repository root.

- Recognized: regular repositories, linked worktrees, initialized submodules and bare repositories.
- Skipped: `.git` internals, symlinked directories, plain folders and invalid `.git` entries.
- Recursion stops at the first valid repository, so nested repositories and submodules are not listed.
- Each Git check has a timeout. Changing the directory or closing the window cancels the scan.
- Only repositories and the folders leading to them are kept. Paths, not display names, identify nodes.

The scan runs silently with no progress text. A failed directory keeps the projects already found and shows the first error.

## Manual repositories (Add, Clone, Initialize)

The sidebar header's `+` menu (`id:sidebar-add`) and Quick Launch let users manage repositories directly without requiring a parent directory.

- **Add Existing Repository:** picks a directory, validates it off-engine via `git rev-parse --show-toplevel` (or bare check), and adds it to `addedProjects` or shows a toast if invalid.
- **Clone Repository:** modal dialog taking Remote URL, Destination folder and optional Folder name, running cancellable off-engine `git clone` with a busy indicator and result toast.
- **Initialize Repository:** modal dialog taking a folder and `.gitignore` template (`None`, `Go`, `Node`, `Python`, `Rust`, `macOS+Windows`), running off-engine `git init`, then adding and selecting the repository.
- `AddedProjects` persist in `state.yaml` (`addedProjects`), deduplicate against scanned trees, prune when confirmed missing on disk, and participate in pinning, groups, selection restore, Quick Launch and Remove+Undo.

## Cache and merging

The scanned cache is keyed by parent directory (`roots`), so switching directories restores each tree independently. Scan results merge on the engine by path.

- New nodes are added; existing nodes and their expansion are kept.
- Paths that no longer exist are dropped with their pinning and removal, as are folders they leave empty. A missing parent directory, such as an unmounted volume, keeps the cache.
- A stale scan for a previous directory never overwrites the current one.

State is saved after a merge, after pin, group, icon, manual repository or expansion changes, and when the window closes normally.

## Sidebar ahead/behind counts

Visible non-removed, non-bare repositories show compact `↑N ↓M` tracking badges for their active worktree (`SelectedWorktrees[path]`, else the repository root).

- Queried off-engine by a bounded 5-worker pool running `git status --porcelain=v2 --branch -z --untracked-files=no`, falling back to `git rev-list --count HEAD --not --remotes` when no upstream is tracked.
- Uses a clean Git environment (`GIT_TERMINAL_PROMPT=0`, `GIT_OPTIONAL_LOCKS=0`), 5s per-command timeout, and cancels in-flight work on root change or window close.
- Stored strictly in memory (`projectTracking`, never persisted). A dedicated `trackingRev` signal and per-row memo update badges without rebuilding the sidebar tree.
- Refreshes only on startup/cache restore, scan merge, project/worktree switch, `gitview` `OnWrite`, and the sidebar header's manual Refresh button (`id:sidebar-refresh`) — zero polling.

## Sidebar groups and drag-and-drop

The sidebar shows collapsible groups, all expanded by default: Pinned first, then the user's groups and Ungrouped Projects in the user's order.

- Pinned and user groups list their projects flat, sorted by name case-insensitively, then by full path.
- Ungrouped Projects holds every other scanned project in its directory hierarchy (hiding folders that only lead to pinned or grouped projects) plus ungrouped `AddedProjects`.
- Pinning wins over a group; unpinning returns a project to its group. A project naming a deleted group is ungrouped.
- Groups are a view over the cached nodes. They do not change the tree, selection or expansion.

Group headers offer New Group; user groups also rename or delete, returning their projects to Ungrouped Projects. Dragging a group header reorders groups while keeping Pinned first; dragging a repository row onto Pinned, a user group or Ungrouped Projects pins or moves it with drop-target highlighting.

Pinning, group membership and image/emoji icons live in project nodes, and group order, names and collapse in `groups`, per parent directory. Pinned and Ungrouped Projects share their collapse across parent directories.

Nodes start collapsed. The sidebar rows live in NSGo's `ScrollView` under collapsible headings that count their projects. Rows rebuild only when what they show changes; selection, drop targets and tracking badges update reactively without rebuilding the list.

- Repositories lead with their chosen image or emoji icon, else a blank placeholder tile; folders lead with a folder icon.
- Clicking a folder opens and closes it; folders are never selected.

## Context menus and icons

Right-clicking a folder offers Open Folder. A repository row also offers pinning, Move to Group (including creating a new group), Choose Icon, Choose Emoji…, Reset Icon once either is set, and Remove Project.

- **Image icons:** the picker opens in the project's folder and accepts PNG, JPEG, GIF, WebP, BMP and SVG; unreadable or invalid images show a toast and fall back to the placeholder.
- **Emoji icons:** Choose Emoji… opens NSGo's `ui.EmojiPicker` modal and saves `Emoji` on the node. Image and emoji icons are mutually exclusive; Reset Icon clears either.
- **Removal:** hides the project from every group, Quick Launch and selection fallback without touching its files, persisted until undone via toast or restored via Restore Removed Projects.
- Opening a folder calls NSGo's `OpenFile`; failures show as a toast.

## Quick Launch (Command palette)

Quick Launch searches every visible scanned and manually added repository (including collapsed ones, excluding removed ones) by name and path, opening the same node the sidebar would.

The search trigger above the sidebar and `⌘P` open it (freeing `⌘F` for commit history Quick Find). It also lists Add/Clone/Initialize Repository, Restore Removed Projects when hidden projects exist, enabled repository-scoped Custom Commands, and theme, language and parent directory settings shortcuts. NSGo's `ui.CommandDialog` owns filtering, keyboard navigation and focus, clearing a query on Escape before closing; it never opens over Settings or native pickers.

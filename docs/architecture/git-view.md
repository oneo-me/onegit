# Git view

`apps/onegit/internal/gitview` is Onegit's internal repository view built on NSGo. Onegit owns the window and sidebar project list; the view owns its toolbar, refs pane, content area and dialogs.

It draws history with `base/commitgraph` in a `ui.List`, file lists with `ui.Tree`, diffs with `ui/diff`, image swipe comparison with `ui.ImageCompare` and dialogs with `ui.Dialog`; context menus are native popup menus.

## What it shows

- **Refs pane.** Current changes (opened automatically when non-empty), All commits with its count, optional Pull Requests and Git LFS rows when applicable, and Worktrees when more than one exists (bold for active; double-click calls `OpenWorktree`).
- Branches, remote branches and tags appear as filterable folder trees, followed by Stashes and Submodules (when `.gitmodules` exists); Pinned refs come first.
- Headings sort branches/remotes or tags by Name or Latest Commit Date (`BranchSortDate`, `TagSortDate`), toggle per-worktree Hide Tags / Hide Stashes (`HideTags`, `HideStashes`), create branches/tags/remotes, select stale branches or open Git Flow.
- **Ref, commit, remote, stash and submodule menus.** Context menus match Fork's grouping and append matching Custom Commands submenus (`Options.CustomCommands` / `RunCustomCommand`) on commits, branches, tags, stashes and files.
- Double-clicking a ref or commit (or Enter) opens checkout; local branches switch immediately when clean, and branches checked out elsewhere call `OpenWorktree`. Double-clicking a stash opens apply.
- **Changes & diffs.** Unstaged above staged file lists with multi-selection and Tree vs Flat toggle (`FileListFlat`, also in Commit Details, Compare and Stash).
- Text diffs toggle Inline vs Side-by-Side (`DiffSideBySide`), Ignore Whitespace (`DiffIgnoreWhitespace`, keeping 1:1 line alignment), Context Lines (`3`/`6`/`12`/Expand Full File via `DiffContextLines`), Hunk Navigation (`⌘↑`/`⌘↓`), word wrap and External Diff (`OpenExternalDiff`).
- Image diffs toggle Side-by-Side vs Swipe curtain (`ui.ImageCompare`, `ImageDiffSwipe`).
- File menus open/reveal/copy files, stage/unstage (`⌘S`/`⇧⌘S`), discard (`⇧⌘D`), stash chosen files, add to `.gitignore` (file, `*.ext`, parent folder or Custom Pattern), Stop Tracking (`git rm --cached`), open History/Blame, and Lock/Unlock LFS files when LFS is active.
- **Apply patch.** Accessible from Changes and All Commits menus; loads via file picker (`OpenPatchFile`/platform picker), clipboard or direct edit, with `--3way` and live off-engine `git apply --check`.
- **Committing.** Commit box with per-worktree drafts, `commit.template` prefill for empty drafts, live subject length counter (`>50` warn, `>72` danger), Recent Commit Messages popup (last 10 unique), Amend, Commit (`⌘Enter`) and Commit & Push (`⇧⌘Enter`).
- Partial staging writes selected lines or hunks to the index (`StageText`) without modifying the worktree; partial discard rewrites the worktree (`DiscardText`).
- **All commits.** Full revision graph (or reflog) with collapsible merges, GitHub/Gravatar avatars, bisect `good`/`bad` pills, Quick Find (`⌘F`), Search History (`⇧⌘F`) and checkable **Filter Commits by This Ref** (`RefFilters`) with an active filter chip bar.
- Selecting a commit floats resizable Commit, Changes and Files tabs (Escape closes); Commit tab renders clickable Issue Tracker chips (`internal/hosting`, opening via `OpenURL`).
- **Operations & conflict resolver.** Banner for stopped merge, rebase, cherry-pick, revert, squash or active **Git Bisect** (Good, Bad, Skip, Reset). Conflicted files open an interactive **3-Way Conflict Resolver** (2-way/diff3 parsing, per-hunk Ours/Theirs/Both, All Ours/Theirs, live Result preview, Save & Stage) or an external merge tool (`OpenExternalMerge`).
- **Toolbar & Repository Tools.** Title-bar toolbar provides Fetch, Pull, Push (with counts; creates a GitHub repo via `gh` when no remotes exist), Stash, Activity Log (bounded 100-entry command/output viewer with live Cancel), Repository Tools menu and Repository Settings.
- **Repository Settings.** Edits local `user.name`/`user.email`, per-repo Issue Tracker link rules (`State.IssueRules`, with provider defaults) and Merge/Rebase defaults.
- **Git Flow (`internal/gitflow`).** Initializes `gitflow.*` local config or starts/finishes Feature, Release and Hotfix branches, remembering finish options (`State.GitFlow`).
- **Git LFS (`internal/gitlfs`).** Detected locally without network; dialog with Patterns (Track/Untrack), Files (Pull/Fetch/Prune) and Locks (Unlock/Force Unlock) tabs.
- **Pull Requests (`internal/hosting`).** Supports GitHub (`gh`), GitLab (`glab`), Bitbucket and Azure DevOps (with web fallback); lists PRs/MRs with status badges, Refresh, Open in Browser, Checkout (`pr-<n>`) and Create PR form.
- **Repository Statistics (`internal/gitstats`).** Off-engine commit stats with summary cards and proportional bar charts (Top Contributors, By Weekday, By Hour, Recent 12 Months) plus a Benchmark tab (`status`, `rev-list`, `for-each-ref`).
- **Fork shortcuts.** `⌘1` (Changes / focus commit message), `⌘2` (All Commits / reveal HEAD), `⌘0` (Reveal HEAD), `⌘F` (Quick Find), `⇧⌘F` (Search History), `⇧⌘D` (Discard / toggle Commit Details), `⇧⌘G` (New Tag), `⌘↑`/`⌘↓` (Prev/Next Hunk), `⌘Enter` / `⇧⌘Enter` (Commit / Commit & Push).

## Action summary

| Area / Menu item | Git / Behavior |
| --- | --- |
| Checkout, Worktree, Fast-Forward | Checkout dialog (keep/stash/discard), `worktree add` or `OpenWorktree`, `merge --ff-only` / `update-ref` |
| Push, Pull, Fetch, Remotes | Dialogs for branch/tag push, pull, prune fetch, per-repo auto-fetch on open, add/edit/delete remote, `gh repo create` |
| Merge, Rebase, Interactive Rebase | Merge modes (`--no-ff`, `--squash`, `--no-commit`), conflict-checked rebase (`git replay`, `--update-refs`, `--autostash`), interactive pick/reword/edit/squash/fixup/drop |
| Reset, Cherry-pick, Revert, Patch | Soft/mixed/hard reset, cherry-pick/revert (with merge parent), `format-patch` / `stash show -p`, `git apply [--3way]` |
| Branches, Tags, Stashes, Bulk | Create, rename, track, pin, filter graph, stale local branch cleanup (>90d), unmerged check before `branch -D`, bulk delete/push, stash apply/rename/delete |
| Changes, `.gitignore`, Stop Tracking | Stage/unstage/discard files or lines, append deduplicated `.gitignore` rules, `git rm --cached`, reset file to commit/parent |
| Resolve Conflict, External Tools | 3-Way Conflict Resolver (`:1:`/`:2:`/`:3:` stages, Save & Stage), take ours/theirs, `OpenExternalDiff`, `OpenExternalMerge` |
| Submodules | `submodule status`, add, init, `update --init --recursive`, sync, `deinit -f` + `rm -f`, Open Submodule (`OpenRepository`) |
| Git Bisect | `bisect start` (mark bad), `good`/`bad`/`skip`/`reset`, `refs/bisect/*` pills in graph |
| Git Flow, Git LFS, PRs, Stats | `gitflow.*` start/finish, `git lfs` track/files/locks/sync, `gh`/`glab` PR list/create/checkout or web fallback, `git log` stats & benchmark |
| History, Compare, Blame, Reflog | `log -g --all`, `git log` search (message/author/path/pickaxe), commit-to-commit or worktree compare, `log --follow`, `blame --line-porcelain` |
| Continue, Abort | `commit --no-edit` (merge/squash), `rebase`/`cherry-pick`/`revert`/`am` continue or abort |

## View API

`New(Options)` creates a view. `Bind` keeps state in a long-lived scope; `SetPath`, `Path`, `Reload`, `Loading`, `Node`, `Toolbar`, `SetLanguage`, `GitHubPage` and `Close` manage its lifecycle. `OpWorktree` tags worktree writes for `OnWrite`.

| Option | Purpose |
| --- | --- |
| `Dispatch` | Required. Runs results on the engine (`Scope.Post`) |
| `Invalidate`, `OnWrite` | Refreshes host UI (e.g., title bar) and reports finished Git writes |
| `Git`, `Language`, `AvatarDir` | Local `git` env, built-in EN/ZH strings and avatar cache directory |
| `State`, `OnState` | Persisted layout, diff/list/ref prefs, drafts, pins, auto-fetch, issue rules and Git Flow options |
| `OpenWorktree`, `OpenRepository` | Switches to another worktree or opens another repository (e.g., submodule) |
| `OpenFile`, `RevealFile`, `OpenURL` | Opens files/folders in system apps, reveals paths in file manager and opens web URLs |
| `OpenPatchFile` | Injectable patch file picker for Apply Patch (defaults to platform picker) |
| `OpenExternalDiff`, `OpenExternalMerge` | Launches configured external diff or 3-way merge tools |
| `LFSRunner`, `PRClientFactory` | Injectable Git LFS runner and hosting PR client factory for tests |
| `CustomCommands`, `RunCustomCommand` | Supplies target-matched custom command items and executes them with target context |
| `Toaster`, `DialogInset` | Toast sink for errors and title-bar clearance for dialogs |

## Boundaries

- Components do no I/O while building. Git, LFS, hosting CLI and stats run off-engine; results carry a generation so stale responses drop.
- Writes run only from explicit user actions, except remotes set to auto-fetch when a worktree opens. The view never checks out on its own or polls.
- Network commands set `GIT_TERMINAL_PROMPT=0` so missing credentials fail instead of hanging.
- Conflict resolution provides an interactive 3-way resolver and optional external merge tool, saving and staging only on explicit user action.

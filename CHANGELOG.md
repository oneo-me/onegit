# Changelog

User-facing release notes for Onegit.

## [Unreleased]

- Browse many Git repositories in one native window; it reopens with the same size and sidebar layout.
- Choose the project parent directory, theme, language and external diff/merge tools in Settings, saved under `~/.onegit/` with legacy settings imported.
- Scan the parent directory in the background, or add, clone and initialize repositories directly from the sidebar `+` menu or Quick Launch (`⌘P`).
- See ahead/behind counts (`↑N ↓M`) beside sidebar projects with manual refresh; pin projects, drag them into groups or reorder groups, and assign image or emoji icons.
- Open a project's folder or remove the project from the sidebar from its menu; a removed project stays hidden until you undo or restore it.
- See a project's worktrees above its branches when it has several and double-click one to switch to it, returning to the last project and worktree.
- Open the shown worktree in the file manager, a terminal or a development tool, chosen or hidden in Settings, open its GitHub page, or run Custom Commands from the title bar.
- Fetch, pull, push and stash from the middle of the title bar with dialogs, commit counts, a live Activity Log with cancellation, Repository Tools and Repository Settings; fetch every remote or one branch.
- Push a repository without remotes to a new GitHub repository, private unless you choose public, using the GitHub CLI.
- Browse changes, commits, filterable branches, remote branches, tags, stashes and submodules; sort branches or tags by name or date, hide tags or stashes, and filter the commit graph by ref.
- Double-click a ref or commit to check it out, keeping, stashing or discarding changes; a branch checked out elsewhere opens its worktree.
- Apply a stash by double-clicking it, deleting it afterwards unless you keep it or it conflicts.
- Rebase the checked-out branch from a dialog that names both sides, tests for conflicts, and can update dependent branches or stash local changes; rebase interactively with reword, squash, fixup and drop.
- Continue or abort a stopped merge, rebase, cherry-pick, revert or Git Bisect; resolve conflicts in the interactive 3-way conflict resolver, with either side, or in a configured external merge tool.
- Act on refs and commits from their menus: checkout, worktree, pull, merge, rebase, branch, tag, reset, cherry-pick, revert, bisect, patch, delete, copy or target-scoped custom commands.
- Branch menus also push, fast-forward, rename, change tracking and delete a branch with its worktree; choose a merge type and delete or push several branches or tags at once.
- Deleting a branch warns about commits its upstream or the checked out branch lacks, and deletes it anyway only when you choose to lose them.
- Fetch, edit or delete remotes from their menu, fetch one automatically when a worktree opens, view a GitHub remote or copy its address.
- Create branches and tags from their group menus, and remove the stale local branches you choose.
- Apply, rename or delete a stash from its menu, or save its patch.
- Switch between tree and flat file lists, inline and side-by-side diffs, ignore whitespace, adjustable context or full-file expansion, hunk navigation (`⌘↑`/`⌘↓`), and side-by-side or swipe image compare.
- Stage, unstage, discard or stash chosen files or lines, add patterns to `.gitignore`, stop tracking files, apply patches with dry-run checking, and commit (`⌘Enter`) or commit and push (`⇧⌘Enter`) with drafts, `commit.template`, recent messages and subject-length hints.
- Open, save, reveal or reset changed and committed files from their menus, and open their folders in the file manager.
- See the full commit graph with collapsible merges, Quick Find (`⌘F`), avatars, bisect pills, clickable issue tracker links and commit details with diffs and file contents.
- Pin refs, show lost commits from the reflog, search history (`⇧⌘F`) by message, author, changed path or content, compare commits or a commit with the worktree, open file history or blame, and navigate with Fork shortcuts (`⌘1`, `⌘2`, `⌘0`, `⇧⌘D`, `⇧⌘G`).
- Manage submodules (add, open, initialize, update, sync, remove), Git Flow (initialize, start/finish feature, release, hotfix), Git LFS (patterns, files, locks), Pull Requests (GitHub, GitLab, Bitbucket, Azure DevOps) and Repository Statistics & Benchmark.
- Configure local `user.name`/`user.email` and custom issue tracker rules in Repository Settings, and manage Shell/URL Custom Commands (including Fork JSON import, input prompts and streaming output) in Settings.
- Install Onegit on macOS, Windows and Linux from a disk image, an installer, a Debian or Arch package or an AppImage.
- Avoid the UI freezing while choosing the project parent directory.

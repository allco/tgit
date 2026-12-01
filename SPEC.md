# tgit — design

A terminal git client whose model is the Git tool window of IntelliJ IDEA / Android Studio: a
branch tree next to a log with a commit graph, and later the details of a commit and the
operations on branches and commits. This file records the decisions and what is planned; README.md
describes what is built.

## 1. Decisions

- **Stack:** Go, Bubble Tea, Lip Gloss and Bubbles, one flat `package main`, like the sibling
  projects tdash and tglab (the splash, the self-updater, the scripts and the workflows come from
  them).
- **Git access:** the `git` command line, never a Go git library. tgit sees the repository the way
  the user's git does (config, `includeIf`, worktrees, credentials, hooks, signing), and later
  write operations behave exactly as in the terminal. Every call sets `GIT_OPTIONAL_LOCKS=0`,
  `LC_ALL=C`, `GIT_TERMINAL_PROMPT=0`, `color.ui=never` and `core.quotepath=off`.
- **Start:** `tgit [folder]` finds the work tree with `git rev-parse --show-toplevel`, so it works
  from any subfolder. Outside a repository, or without git, the splash shows why and any key
  quits (exit code 1, the reason on stderr).
- **Selected ≠ checked out.** The tree cursor selects what the log shows. The checked-out branch
  has its own mark (green, `●`) wherever the cursor is. Checking out will be an explicit action.
- **One frame:** the tree and the log are two sides of one bordered frame with a shared divider,
  as in Android Studio, so it reads as one tool: the tree drives the log beside it.
- **The log** of a selection is `git log --topo-order <ref>` (only that branch's history), read
  500 commits at a time. The graph is laid out by tgit itself (not `git log --graph`), so rows
  can be colored and selected and the layout continues across pages.
- **The graph** follows IDEA: a commit's first parent continues in its lane; lanes that wait for
  the same commit run into it at that commit (`●─╯`); a merge opens a lane for its other parents
  (`●─╮`). Each lane keeps a color.
- **The log follows the tree after 150 ms** of no movement, so holding `↓` doesn't start a
  `git log` per row. Stale pages (from an older selection) are dropped by a generation number.
- **Install and update** like tdash: GitHub releases, Homebrew (`allco/tap/tgit`), and the
  self-update (off for Homebrew installs). Each stable release opens a pull request on the tap.

## 2. Built (v0.1)

- Splash; "not a git repository" and "git not installed" on the splash.
- Branch tree: HEAD, Local, Remote (per remote), Tags; `/` folders; ahead/behind and gone.
- Log of the selected ref with graph, ref labels, author, date; paging; reload with `r`.
- Keys, mouse (click, wheel), help overlay, status line, self-update.

## 3. Proposed next steps, simplest first

1. **Commit details:** a third side (or a split under the log) with the full message, author,
   committer, dates, parents, and the list of changed files (`git show --stat --name-status`).
2. **Diff of a file** in the selected commit (`git show <commit> -- <file>`), colored, scrollable.
3. **Auto-refresh:** watch `.git/HEAD`, `.git/refs`, `.git/packed-refs` (polling, as tdash does
   for its config) and reload when they change, e.g. after a commit in another terminal.
4. **Filter the log:** `/` to filter by text (subject, author, hash); later by author and path,
   as IDEA's filters do.
5. **"All branches"** toggle: `git log --all` with the full graph.
6. **Branch actions** from the tree (with a confirm): checkout, new branch from here, rename,
   delete, fetch.
7. **Local changes:** the working tree status, stage / unstage, commit.
8. Later: push / pull, cherry-pick, revert, reset, rebase, stash, blame.

## 4. Open questions

- Should the tree show remote branches that have a local branch of the same name, or hide them
  (as IDEA's "show only my branches" option can)?
- Where should commit details go on narrow terminals: under the log, or as a full-screen view?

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
- **One frame:** the tree, the log and the details are sides of one bordered frame with shared
  dividers, as in Android Studio, so it reads as one tool: the tree drives the log, the log
  drives the details. From 130 columns the details are a third column (IDEA's place for them);
  below that they sit under the log. The focused side's border and title are orange.
- **Details** come from `git show` (`-s` with a NUL-separated format for the message and people;
  `--name-status -z -M --diff-merges=first-parent` for the files). They load 150 ms after the
  log cursor stops and are cached by hash until `r`.
- **The log** of a selection is `git log --topo-order <ref>` (only that branch's history), read
  500 commits at a time. The graph is laid out by tgit itself (not `git log --graph`), so rows
  can be colored and selected and the layout continues across pages.
- **The graph** follows IDEA: a commit's first parent continues in its lane; lanes that wait for
  the same commit run into it at that commit (`●─╯`); a merge opens a lane for its other parents
  (`●─╮`). Each lane keeps a color.
- **The log follows the tree after 150 ms** of no movement, so holding `↓` doesn't start a
  `git log` per row. Stale pages (from an older selection) are dropped by a generation number.
- **Filtering** as Android Studio's speed search, but behind a key so the letter keys stay
  commands: `` ` `` or `/` opens a one-row box at the top of the tree or the log (hidden
  otherwise; `` ` `` is a dead key on some layouts, hence `/` too). Typing filters at once; a space
  is "any characters" (the words match in order), case is ignored. The tree matches full branch
  names, the log matches subjects only, and keeps loading pages (up to 50,000 commits) while a
  filter is on. Filtered log rows show only the commit's dot, as IDEA hides the graph.
- **Text selection** as in tdash: `m` gives the mouse to the terminal; `m` or `esc` takes it
  back.
- **Install and update** like tdash: GitHub releases, Homebrew (`allco/tap/tgit`), and the
  self-update (a Homebrew install only shows a new release, as `brew upgrade tgit`). Each stable release opens a pull request on the tap.

## 2. Built (v0.1.0)

- Splash with the loading steps ("Opening repository…", "Reading branches and tags…", "Reading commit log…"),
  ticked off as they finish; up for at least 600 ms (`splashMin`, per model `splashFor`) and until the
  first log page is loaded; `q`/`ctrl+c` quit. "not a git repository" and "git not installed" on the splash.
- Branch tree: HEAD, Local, Remote (per remote), Tags; `/` folders; ahead/behind and gone.
- Log of the selected ref with graph, ref labels, author, date; paging; reload with `r`.
- Details of the selected commit: message, author/committer, hash, parents, changed files.
- (v0.2.0) Filters on the tree and the log; text selection mode (`m`).
- Resizable sides: `<` / `>` shrink / grow the focused side by 2 columns, `=` resets; dragging a border
  with the mouse does the same. With the details under the log, `<` / `>` on the log or the details move the
  horizontal split by 2 rows (log `>` grows the log, details `>` grows the details), and the border can be
  dragged; `=` resets that too. Minimums: branches 16, log 40 wide (30 when the details are under it) and 5 rows,
  details 24 wide and 4 rows; re-clamped on every layout, so a resize of the terminal keeps them. Per session, not saved
  (tgit keeps no settings).
- Keys, mouse (click, wheel), help overlay, status line, self-update.

## 3. Proposed next steps, simplest first

1. **Diff of a file** in the selected commit (`git show <commit> -- <file>`), colored, scrollable;
   the changed files become selectable, perhaps as a folder tree as in IDEA.
3. **Auto-refresh:** watch `.git/HEAD`, `.git/refs`, `.git/packed-refs` (polling, as tdash does
   for its config) and reload when they change, e.g. after a commit in another terminal.
4. **More log filters** as IDEA's dropdowns: author, path, date range (git-side).
5. **"All branches"** toggle: `git log --all` with the full graph.
6. **Branch actions** from the tree (with a confirm): checkout, new branch from here, rename,
   delete, fetch.
7. **Local changes:** the working tree status, stage / unstage, commit.
8. Later: push / pull, cherry-pick, revert, reset, rebase, stash, blame.

## 4. Open questions

- Should the tree show remote branches that have a local branch of the same name, or hide them
  (as IDEA's "show only my branches" option can)?

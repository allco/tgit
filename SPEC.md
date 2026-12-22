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
- **One frame:** the sides are panes of one bordered frame with shared dividers, as in Android
  Studio, so it reads as one tool: the tree drives the log, the log drives the commit side, the
  files drive the diff. Each pane is a rectangle; the frame computes every border cell's glyph
  from the lines that meet there (so T-junctions are right in every layout) and highlights what
  touches the focused pane. The focused side's border and title are orange.
- **Layout:** from 130 columns (and enough rows) a top row of Branches | Log | Commit (about 40%
  of the height) and the Diff full width under it. The Commit pane is the Info (message, people,
  hashes) over the Files tree. Below 130 columns the Commit side sits under the log, and that
  area has two tabs: Commit (Info over Files) and Diff. Focusing the Diff (enter on a file)
  shows its tab; esc goes back. There is one wide layout: the 130–149 column "medium" case is
  the same layout with narrower columns, since the commit pane is already clamped there.
  `tab` goes Branches, Log, Files, Diff; the Info is not a stop (it scrolls with the wheel).
  `z` maximises the Diff.
- **Details** come from `git show` (`-s` with a NUL-separated format for the message and people;
  `--name-status -z -M --diff-merges=first-parent` for the files). They load 150 ms after the
  log cursor stops and are cached by hash until `r`.
- **The diff of a file** is `git show --format= -M --diff-merges=first-parent -p <commit> -- <paths>`
  (both paths of a rename), loaded 150 ms after the Files cursor stops and cached by request. Git's
  output is read through a size cap (1 MiB, 40,000 lines) and stopped there, with a "truncated"
  note; text is cleaned of control characters. Rows are cut for the width once and only the
  visible ones are styled, with the colour applied after the cut so escapes are never split.
- **Uncommitted changes** are a fake first row of the log (`◌`, dim italics), only when the log
  shows HEAD or the checked-out branch and `git status --porcelain=v1 -z -uall` has entries.
  The row is a real row for the cursor (`logState.n/at/current` account for it; `at` is -1 on it
  and `current` is nil) and a filter hides it unless it matches. Its Files are Staged, Unstaged
  and Untracked groups (empty groups are left out; a file changed twice is in two); diffs are
  `git diff --cached`, `git diff`, and for untracked files the file read by tgit and shown as
  additions. The status is read with the refs, on `r`, and when the terminal reports that it got
  the focus back (bubbletea's focus reporting). Read only.
- **Sync with the disk**: every 3 s (`syncEvery`, no setting) a command off the UI thread hashes
  `for-each-ref`, HEAD and `status --porcelain=v1 -z` (plus size and mtime of each listed file,
  as status does not change when a modified file is edited again). Unchanged: nothing happens.
  Refs or HEAD changed: the quiet `reload` (refs and a replacement of the log's loaded commits
  that keeps cursor by hash, scroll, details and diff). Only the work tree changed: a status
  refresh. Skipped while a filter is edited or a check runs; paused while unfocused, one check
  when the focus returns; errors ignored.
- **`H`** goes to HEAD: selects the checked-out branch (or the HEAD node), shows its log, clears
  the filters and puts the cursor on the first row.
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
- Details of the selected commit: message, author/committer, hash, parents (Info); changed files
  as a folder tree (Files); the colored diff of the selected file (Diff; `n`/`p` files, `]`/`[`
  hunks, `w` wrap, `f` whole file, `z` maximise; line numbers in a gutter); the uncommitted changes as a first log row; `H` for HEAD.
- (v0.2.0) Filters on the tree and the log; text selection mode (`m`).
- Resizable sides: `<` / `>` shrink / grow the focused side by 2 columns, `=` resets; dragging a border
  with the mouse does the same. The horizontal split above the Diff (or, below 130 columns, between the log and
  the commit side) moves by 2 rows with `<` / `>` on the Diff, the log or the Files, and by dragging its border;
  `+` / `-` on the Files and dragging the border between Info and Files move that split. `=` resets all of them.
  Minimums: branches 16, log 40 wide (30 when the commit side is under it) and 5 rows, commit side 24 wide and
  6 rows (2 for the info and 2 for the files, when split), the row of sides above the diff 7 rows and the diff 5;
  re-clamped on every layout, so a resize of the terminal keeps them. Per session, not saved (tgit keeps no
  settings).
- Optional external diff renderer (`render.go`): `delta` if `exec.LookPath` finds it, or the command line in
  `TGIT_DIFF` (`off`/`builtin`/`none` forces the built-in diff, `delta` forces delta). The raw per-file diff
  (the same lines the built-in renderer cuts into rows) goes to its stdin, with `--no-gitconfig --paging=never
  --color-only --line-numbers=false` for delta; it must print one output line per input line. The load runs off
  the UI thread with a 5 s timeout. Only SGR colours of the output are kept; an erase-to-end-of-line becomes a
  fill colour for the rest of the row, wrapping carries the colour state to the continuation rows. Line numbers,
  hunk jumps, `f`, wrapping and the 1 MiB / 40,000-line cap work on the raw lines, so they are unchanged. A failure,
  timeout or different line count shows the built-in diff, with "· built-in (delta failed)" in the title. The
  renderer is part of the diff cache key; `x` toggles it for the session. Without delta (and TGIT_DIFF not off) the
  splash shows "Better diffs: brew install git-delta", and the help and `--help` carry the same note with the docs link.
- Keys, mouse (click, wheel), help overlay, status line, self-update.

## 3. Proposed next steps, simplest first

1. **Diff polish:** intra-line (word) highlighting, side-by-side view, line numbers.
3. **Auto-refresh:** watch `.git/HEAD`, `.git/refs`, `.git/packed-refs` (polling, as tdash does
   for its config) and reload when they change, e.g. after a commit in another terminal.
4. **More log filters** as IDEA's dropdowns: author, path, date range (git-side).
5. **"All branches"** toggle: `git log --all` with the full graph.
6. **Branch actions** from the tree (with a confirm): checkout, new branch from here, rename,
   delete, fetch.
7. **Local changes:** stage / unstage and commit (the read-only view of them is built).
8. Later: push / pull, cherry-pick, revert, reset, rebase, stash, blame.

## 4. Open questions

- Should the tree show remote branches that have a local branch of the same name, or hide them
  (as IDEA's "show only my branches" option can)?

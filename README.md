# tgit

A git client in your terminal, modelled on the Git log of IntelliJ IDEA and Android Studio. Run it
in a repository: the branch tree is on the left, the log of the branch you select there is next to
it with the commit graph, and on the right the selected commit: its message and people over the
files it changed, as a tree. Under all of them is the diff of the selected file. Selecting a branch
shows its history; it doesn't check it out. tgit only reads: it never changes the repository.

```
╭─ Branches ──────────┬─ Log: main · 6 commits ──────────────────┬─ Commit 9c1e0a7f ─────────╮
│   HEAD (main)       │▌◌ Uncommitted changes (2 files)          │ Rework files              │
│ ▾ Local             │ ●   [main] Rework files      Jan 2 11:00 │                           │
│   ▾ feature         │ ●─╮ merge feature            Jan 2 11:00 │ A body that explains why. │
│       a             │ │ ● [feature/a] a2           Jan 2 11:00 │ Ada <ada@example.com>     │
│▌    ● main ↑1       │ │ ● a1                       Jan 2 11:00 ├─ Files (3) ───────────────┤
│ ▸ Tags              │ ● │ m2                       Jan 2 11:00 │ ▾ src                     │
│                     │ ●─╯ <v1.0> m1                Jan 2 11:00 │▌  R new.go ← src/old.go   │
│                     │                                          │ M change.txt              │
├─ Diff: src/new.go ──┴──────────────────────────────────────────┴───────────────────────────┤
│ diff --git a/src/old.go b/src/new.go                                                       │
│ similarity index 85%                                                                       │
│ rename from src/old.go                                                                     │
│ @@ -1,3 +1,3 @@                                                                            │
│  package main                                                                              │
│ -func a() {}                                                                               │
│ +func b() {}                                                                               │
╰────────────────────────────────────────────────────────────────────────────────────────────╯
 tgit demo on main  9c1e0a7f                      tab next side · ←→ open/close · r refresh · ? help
```

The focused side has an orange border and title. The sides tab goes through are the branches, the
log, the files and the diff. Under 130 columns the commit side sits under the log instead of
beside it, and the diff is its other tab: `enter` on a file shows it, `esc` goes back.

![The wide layout: branches, log, a commit with its files, and its diff](docs/screenshots/overview.png)

The uncommitted changes are the log's first row, with their files in Staged, Unstaged and Untracked
groups:

![The uncommitted changes and the diff of an unstaged file](docs/screenshots/uncommitted.png)

With [delta](#better-diffs-with-delta) installed the diff gets syntax colours:

![The diff drawn by delta](docs/screenshots/delta.png)

Narrower terminals put the commit side under the log, with the diff as its other tab:

![The narrow layout, on the Diff tab](docs/screenshots/narrow.png)

![The splash, while the log loads](docs/screenshots/splash.png)

The screenshots use a made-up repository. The design, including what isn't built yet, is in
[SPEC.md](SPEC.md).

## Install

Prebuilt binaries for macOS, Linux and Windows are attached to each
[release](https://github.com/allco/tgit/releases).

With [Homebrew](https://brew.sh) (macOS and Linux):

```sh
brew install allco/tap/tgit
```

With Go 1.27 or newer:

```sh
go install github.com/allco/tgit@latest
```

Or from a checkout:

```sh
scripts/build.sh      # ./tgit, with `git describe` as its --version
scripts/install.sh    # builds it into ~/bin (or $INSTALL_DIR)
```

tgit needs `git` on the `PATH`; it runs it for everything it reads.

## Run

```sh
tgit                     # the repository the current folder is in
tgit path/to/folder      # or another folder's
tgit --no-mouse          # leave the mouse to the terminal, for selecting text
tgit --update            # update to the newest release, after asking
tgit --no-update-check   # don't look for newer releases
tgit --help              # also --usage and -h
tgit --version
```

On start, a splash shows while the repository opens, the branches and tags are read and the first
page of the log loads. It lists the steps, ticks off the finished ones and shows the current one
with a spinner. It stays up for at least 600 ms, and longer while loading goes on. `q` or `ctrl+c`
quits from it. Outside a git repository the splash says so, and any key quits.

### The branch tree

- **HEAD** first, with the checked-out branch (or the commit, when HEAD is detached).
- **Local**, **Remote** (one folder per remote) and **Tags** (closed at first). Branch names are
  split on `/` into folders, so `feature/a` and `feature/b` sit under `feature`.
- The checked-out branch is green with a `●`. A branch that tracks an upstream shows how far
  ahead (`↑2`) and behind (`↓1`) it is, or `(gone)` when the upstream was deleted.

### The log

- The commits of the selected branch, newest first in topological order, with a graph of their
  lanes, the branches and tags at each commit (`[local]`, `[remote]`, `<tag>`), the author and
  the date. Narrow windows drop the author column first, then the date.
- It loads 500 commits at a time, and the next 500 as you move close to the end, so large
  histories open at once.
- The status line shows the selected commit's hash.

### Filtering

As in Android Studio, the branch tree and the log can be filtered as you type. Press `` ` `` or
`/` on the tree or the log: a box opens at the top of that side (the list stays where it was),
and what you type filters the list at once. Matches are highlighted.

- A space stands for anything: `fe log` matches `feature/login-fix`, but not `login/feature`.
  Case doesn't matter, and other characters mean themselves.
- The tree matches the full branch name (`origin/feature/login`), keeps HEAD, and opens the
  folders of what matches. Its cursor stays on its branch if that still shows, else it goes to
  the first match, and the log follows.
- The log matches the commit subject. Filtered rows show only their commit's dot instead of the
  graph. To search more than the loaded commits, tgit keeps loading the history while a filter is
  on (up to 50,000 commits); the title shows `12 of 3,500+ · searching…`.
- In the box, letters (`q` and `r` too) go into the filter, `↑` `↓` and the page keys move the
  list, `backspace` deletes, `ctrl+u` clears, `enter` keeps the filter and gives the keys back to
  the list, and `esc` clears it. On a filtered list, `esc` clears it and `` ` `` or `/` edits it.
- Each side keeps its own filter; the log's stays when you select another branch.

### Selecting text

To select text with the mouse, press `m` (the status line shows "mouse off"), select, and press
`m` or `esc`. `--no-mouse` starts with the mouse off. Most terminals also select with
`shift`+drag while tgit has the mouse.

### The commit: info and files

- **Info**: the selected commit's full message, its author and date (and the committer, when
  someone else committed it or later), its hash and parents. Long messages scroll with the wheel.
- **Files**: what the commit changed, as a tree of folders (`▾` open, `▸` closed; a chain of
  folders with one child each is one row, like `src/main/java`). Every file has its status:
  `A` added, `M` modified, `D` deleted, `R` renamed (with the old path), `C` copied, `T` type
  changed. A merge is compared with its first parent, as IDEA does. `→`, `←`, `enter` and
  `space` open and close folders, and `n` / `p` jump to the next / previous file.
- They load a moment after the log cursor stops, and are kept, so going back to a commit is
  instant. `r` drops them. The divider between the info and the files can be dragged, or moved
  with `+` / `-` while the files are focused.

### The diff

The diff of the file selected in the files, from `git show` (a merge against its first parent).
It follows the files cursor, a moment after it stops, and is kept like the details. Added lines
are green and removed ones red, with a faint tint to the edge; hunk headers (`@@`) are cyan and
the `diff --git` / `index` / `---` / `+++` lines dim. A dim gutter on the left has the old and the
new line number of every line, taken from the hunk headers (a removed line has only the old one,
an added line only the new one; wrapped lines continue under a blank gutter).

- `↑` `↓` `k` `j`, the page keys (`space` too), `g` / `G` and the wheel scroll. `]` / `[` jump to the next /
  previous hunk, `n` / `p` to the next / previous file (the files cursor moves too), `w` wraps
  long lines instead of cutting them.
- `f` switches between the changes with 3 lines of context and the whole file with the changes
  marked, so the code around them can be read. The title says which ("· changes" / "· whole
  file"), the mode stays while you move between files, and the diff stays at the same line of the
  file. In the whole file `]` / `[` jump between the runs of changed lines.
- `z` shows the diff on the whole screen, and brings the other sides back. `<` `>` move the
  split between the diff and what is above it; so does dragging its border.
- A binary file shows "binary file". A diff is loaded up to 1 MiB (or 40,000 lines); past that
  it says "diff truncated", so a huge generated file never freezes tgit.
- Text from git is cleaned before it is drawn: tabs become four spaces, and carriage returns,
  escape sequences and invisible characters (zero-width and bidi marks) are dropped, so a file or
  a commit message can't move the cursor or garble the screen. This covers commit messages, names,
  paths and diffs.

### Better diffs with delta

If [delta](https://github.com/dandavison/delta) is installed, the Diff pane draws the file's diff
through it (syntax colours, word-level highlights); without it, tgit draws its own, as above.

```sh
brew install git-delta
```

Other platforms: <https://dandavison.github.io/delta/installation.html>. tgit shows this hint on
the splash and in the help (`?`) while delta is missing, and prints it in `tgit --help` (handy when
the mouse is captured: `m` turns it off for selecting text).

- The title says which renderer drew the file: `· delta` or `· built-in`. `x` switches between
  them for the session. Staged, unstaged and untracked files, the whole-file mode, line numbers,
  hunk jumps, wrapping and the size cap all work the same: tgit pipes the raw diff of one file
  through `delta --no-gitconfig --paging=never --color-only --line-numbers=false`, so your delta
  config doesn't change the layout, and keeps only its colours (cursor and link sequences are dropped).
- If delta fails, takes more than 5 seconds or prints a different number of lines, that file is
  drawn by tgit and the title says `· built-in (delta failed)`.
- `TGIT_DIFF` chooses: `off` (or `builtin`, `none`) is tgit's own diff and no hint; `delta` forces
  delta (with a fallback if it isn't installed); anything else is a command line (words split like a
  shell would, no shell runs) used in place of delta. It gets the raw unified diff of **one file** on
  stdin and must print the coloured diff on stdout, **one output line for each input line**.

### Uncommitted changes

When the log shows the checked-out branch (or `HEAD`, which is also the detached commit) and the
work tree has changes, the log's first row is `◌ Uncommitted changes (N files)`, in dim italics,
as if it were a commit on top. It isn't shown for any other branch, tag or commit, or when the
work tree is clean, and a log filter hides it unless it matches. Selecting it shows:

- **Info**: the branch (or the detached commit) and how many files are staged, unstaged and
  untracked.
- **Files**: three groups, **Staged**, **Unstaged** and **Untracked**, each a tree with its count.
  A file changed in the index and again in the work tree is in both groups; renames and deletions
  show as in a commit.
- **Diff**: staged files are `git diff --cached`, unstaged ones `git diff`, an untracked file is
  shown as all additions (or "binary file").

`r` refreshes it, and so does the terminal getting the focus back (when the terminal reports
that), so changes made in your editor show up when you come back. The selection stays on its
commit when the row appears or goes. This view is read only: nothing is staged or committed.

**Sync with the disk.** Every 3 seconds, in the background, tgit compares the refs, HEAD and
`git status` (with the size and time of each changed file) with the last look. New commits,
branches created, deleted or checked out, fetches, edits, staging and unstaging made outside
tgit show up without pressing `r`. Nothing moves: the cursor, scroll, details and diff stay
where they are, and new commits appear above the selection. It does nothing while a filter is
being edited, and pauses while the terminal is unfocused (when it reports that); it checks at
once when the focus returns. Errors are ignored until the next check.

`H` goes to HEAD: it selects the checked-out branch (or the `HEAD` row when detached) in the
tree, shows its log, clears the filters, and puts the cursor on the uncommitted changes, or on
the newest commit when there are none.

### Updates

tgit looks for a newer [release](https://github.com/allco/tgit/releases) when it starts and
then once a day, without holding anything up. When there is one, the status line shows
`v1.3.0 available · u update`. `u` asks before it does anything; `y` downloads the binary for
your platform, checks it against the release's `checksums.txt`, puts it in place of the running
one and offers to restart. `tgit --update` does the same from the command line.

- Pre-releases are never offered. A build from a checkout (`v1.2.0-3-gabc1234`) counts as the
  tag it is based on; a `dev` build (plain `go build`) never checks.
- A failed check (offline, rate-limited) stays quiet. The last answer is kept in your user cache
  folder (`~/.cache/tgit/update.json` on Linux), so the next start shows it at once.
- If the binary's folder isn't writable, tgit says so and leaves it alone.
- `--no-update-check`, or `TGIT_NO_UPDATE_CHECK=1`, turns the check off.
- A Homebrew install never updates itself: it still shows a new release, as
  `v1.3.0 available · brew upgrade tgit`, but `u` does nothing and `--update` says to run
  `brew upgrade tgit`.

## Keys and mouse

| Key | Action |
|---|---|
| `tab` / `shift+tab` | next / previous side: branches, log, files, diff |
| `↑` `↓` / `k` `j` | move; the log follows the tree, the files the log, the diff the files; in the diff, scroll |
| `pgup` `pgdn` | move by a page |
| `home` `end` / `g` `G` | go to the top / bottom |
| `←` `→` / `h` `l` | close / open a folder; `→` goes on from a branch to the log, the files and the diff; `←` goes back |
| `enter` / `space` | open / close a folder; on a branch, go to its log; on a file, show its diff (`esc` goes back) |
| `H` | go to HEAD: the checked-out branch, with the cursor on the uncommitted changes (or the newest commit) |
| `n` `p` | next / previous file, in the files and in the diff |
| `]` `[` | next / previous hunk, in the diff |
| `w` | wrap long lines in the diff, or cut them |
| `f` | the diff shows the whole file, or only the changes |
| `x` | draw the diff with delta, or with tgit's own renderer (when delta is installed) |
| `z` | show the diff full screen / bring the other sides back |
| `` ` `` / `/` | filter the tree or the log (see Filtering) |
| `esc` | clear the filter, or turn the mouse back on; in the diff and the files, go back one side |
| `m` | mouse off / on; off leaves the mouse to the terminal, so you can select text |
| `<` `>` / `=` | shrink / grow the focused side: the branches, or the commit side on the right (the log takes from it). The diff and the log (the log and the commit side, under 130 columns) move the horizontal split by 2 rows. `=` resets the sizes. Sizes last for the session |
| `+` `-` | in the files: grow / shrink them against the commit info above them |
| `r` | reload the branches, the log and the uncommitted changes |
| `u` | update to a newer release, when the status line shows one |
| `?` | help |
| `q` / `ctrl+c` | quit |

Mouse: a click focuses a side and selects a row (a second click opens or closes a folder, or shows
a file's diff), and the wheel moves through the side it is over. Drag the border between two sides
to resize them: the vertical ones, the horizontal one above the diff (or between the log and the
commit side, when that is under the log) and the one between the commit info and the files.

## Development

```sh
go test ./...
go vet ./...
TGIT_SHOW=1 go test -run 'TestShow' -v .   # prints the screen (and the splash) for a test repository
```

To regenerate the screenshots after a UI change, install
[freeze](https://github.com/charmbracelet/freeze) (`go install github.com/charmbracelet/freeze@v0.2.2`),
Google Chrome and `python3`, then run `./scripts/screenshots.sh < /dev/null`. `delta.png` also needs
[delta](https://github.com/dandavison/delta) and is skipped without it. The test builds the demo
repository (an invented project, people and dates) in a temp folder and fixes the clock, so the
output is the same on every run. The first run downloads the
[JuliaMono](https://github.com/cormullion/juliamono) font into `~/.cache/tgit`, because it has every
glyph tgit draws at one width; `scripts/svg-grid.py` then puts every run of text on its terminal
cell. `CHROME` and `CHROME_FLAGS` set the browser and its flags. The PNGs are stored with Git LFS
(`git lfs install` once). A plain `go test ./...` skips the screenshot test.

| File | Contains |
|---|---|
| `main.go` | flags, `--help` text, startup |
| `git.go` | running git, finding the repository, reading refs and the log |
| `graph.go` | the commit graph: lanes, laid out page by page |
| `branches.go` | the branch tree: building it from refs, folders, the cursor |
| `filter.go` | the filter: matching (a space is a wildcard), highlighting, the box, the filtered log |
| `details.go` | a commit's details: `git show` for the message and the changed files, and the info lines |
| `files.go` | the changed-files tree: folders, joined chains, groups, the cursor |
| `diff.go` | the diff side: loading and caching, cutting into rows, colours, scrolling keys |
| `render.go` | the optional external diff renderer (delta, `TGIT_DIFF`): detection, running it, safe colours |
| `status.go` | `git status` (the uncommitted changes) and the per-file `git show` / `git diff` |
| `ui.go` | the Bubble Tea app: loading, keys, mouse, the layout (panes and shared borders), the log columns, the uncommitted row, the status line, help |
| `splash.go` | the start-up splash and the logo |
| `update.go`, `update_source.go`, `restart*.go` | the update check and self-update (shared with tdash and tglab) |
| `scripts/build.sh`, `scripts/install.sh` | build with the version from `git describe`; install into `~/bin` |
| `screenshot_test.go`, `demo_repo_test.go`, `scripts/screenshots.sh`, `scripts/svg-grid.py` | render the README screenshots from a made-up repository |

### CI and releases

- `.github/workflows/post-merge.yml` ("Post merge") checks formatting, vets, tests and builds on
  every push to `main`.
- `.github/workflows/release-notes.yml` copies each annotated tag's notes to its release on every
  push to `main`.
- `.github/workflows/release.yml` runs when a semver tag is pushed. It tests, builds for macOS,
  Linux and Windows (amd64 and arm64) with the tag as the version, and creates a GitHub release
  with each binary, an archive per platform (with the README and SPEC) and a `checksums.txt`. A
  tag with a suffix, like `v0.2.0-rc.1`, becomes a pre-release.
- After a stable release, its `homebrew` job opens a pull request on
  [allco/homebrew-tap](https://github.com/allco/homebrew-tap) that bumps `Formula/tgit.rb` with
  the tap's `scripts/bump.sh`. The tap's CI installs and tests it; merging it ships the release to
  `brew upgrade`. The job needs the repository secret `HOMEBREW_TAP_TOKEN`: a fine-grained token
  for `allco/homebrew-tap` with Contents and Pull requests set to read and write. Without it the
  job only warns.

Every release needs release notes: what changed for users, worked out from the commits since the
previous tag. The notes are the message of the annotated tag, after its first line; the workflow
publishes them and adds a "Full Changelog" link to the previous tag. A lightweight tag, or a tag
with no notes, fails the release. To release:

```sh
cat > notes.txt <<'END'
tgit v0.1.0

## What's changed

- …
END
git tag -a v0.1.0 --cleanup=whitespace -F notes.txt
git push origin v0.1.0
```

# tgit

A git client in your terminal, modelled on the Git log of IntelliJ IDEA and Android Studio. Run it
in a repository: the branch tree is on the left, the log of the branch you select there is next to
it with the commit graph, and the details of the selected commit (its message and changed files)
are on the right. Selecting a branch shows its history; it doesn't check it out.

```
╭─ Branches ──────────┬─ Log: main · 6 commits ─────────────────────┬─ Commit 9c1e0a7f ─────────╮
│   HEAD (main)       │▌●   [main] Rework files         Jan 2 11:00 │ Rework files              │
│ ▾ Local             │ ●─╮ [origin/main] merge feature Jan 2 11:00 │                           │
│   ▾ feature         │ │ ● [feature/a] a2              Jan 2 11:00 │ A body that explains why. │
│       a             │ │ ● a1                          Jan 2 11:00 │                           │
│       b             │ ● │ m2                          Jan 2 11:00 │ Ada <ada@example.com>     │
│▌    ● main ↑1       │ ●─╯ <v1.0> m1                   Jan 2 11:00 │ Jan 2, 2026 11:00         │
│ ▾ Remote            │                                             │ commit 9c1e0a7f           │
│   ▾ origin          │                                             │ parent 5333ba30           │
│ ▸ Tags              │                                             │                           │
│                     │                                             │ Changed files (3)         │
│                     │                                             │ M change.txt              │
│                     │                                             │ A docs/added.md           │
│                     │                                             │ R src/new.go ← src/old.go │
╰─────────────────────┴─────────────────────────────────────────────┴───────────────────────────╯
 tgit demo on main  9c1e0a7f              tab next side · ←→ open/close · r refresh · ? help
```

The focused side has an orange border and title. On terminals narrower than 130 columns the
details sit under the log instead of beside it.

The design, including what isn't built yet, is in [SPEC.md](SPEC.md).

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

### The details

- The selected commit's full message, its author and date (and the committer, when someone
  else committed it or later), its hash and parents, and the files it changed: `A` added, `M`
  modified, `D` deleted, `R` renamed (with the old path), `C` copied, `T` type changed. A merge
  is compared with its first parent, as IDEA does.
- They load a moment after the log cursor stops, and are kept, so going back to a commit is
  instant. `r` drops them.
- Long messages scroll: focus the details (`tab`, `→` from the log, or a click) and use the
  arrows, page keys, `home` and `end`.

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
| `tab` / `shift+tab` | next / previous side: branches, log, details |
| `↑` `↓` / `k` `j` | move; the log follows the tree, the details follow the log; in the details, scroll |
| `pgup` `pgdn` | move by a page |
| `home` `end` / `g` `G` | go to the top / bottom |
| `←` `→` / `h` `l` | close / open a folder; `→` goes from a branch to its log, and from the log to the details; `←` goes back |
| `enter` / `space` | open / close a folder; on a branch, go to its log |
| `` ` `` / `/` | filter the tree or the log (see Filtering) |
| `esc` | clear the filter, or turn the mouse back on |
| `m` | mouse off / on; off leaves the mouse to the terminal, so you can select text |
| `<` `>` / `=` | shrink / grow the focused side (branches, details on the right; the log takes from them); `=` resets the sizes. With the details under the log (narrower than 130 columns) `<` `>` on the log or the details move the horizontal split by 2 rows. Sizes last for the session |
| `r` | reload the branches and the log |
| `u` | update to a newer release, when the status line shows one |
| `?` | help |
| `q` / `ctrl+c` | quit |

Mouse: a click focuses a side and selects a row (a second click opens or closes a folder), and
the wheel moves through the side it is over. Drag the border between two sides to resize them, the horizontal one between the log and the details too.

## Development

```sh
go test ./...
go vet ./...
TGIT_SHOW=1 go test -run TestShow -v .   # prints the screen for a test repository
```

| File | Contains |
|---|---|
| `main.go` | flags, `--help` text, startup |
| `git.go` | running git, finding the repository, reading refs and the log |
| `graph.go` | the commit graph: lanes, laid out page by page |
| `branches.go` | the branch tree: building it from refs, folders, the cursor |
| `filter.go` | the filter: matching (a space is a wildcard), highlighting, the box, the filtered log |
| `details.go` | a commit's details: `git show` for the message and the changed files, and their lines |
| `ui.go` | the Bubble Tea app: loading, keys, mouse, the layout and frame, the log columns, the status line, help |
| `splash.go` | the start-up splash and the logo |
| `update.go`, `update_source.go`, `restart*.go` | the update check and self-update (shared with tdash and tglab) |
| `scripts/build.sh`, `scripts/install.sh` | build with the version from `git describe`; install into `~/bin` |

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

# AGENTS.md

Notes for an agent picking up work on **tgit**: a terminal git client modelled on the Git log of
IntelliJ IDEA / Android Studio. Read [SPEC.md](SPEC.md) for the design and the plan, and
[README.md](README.md) for the user-facing behaviour.

## Working agreements

- **Commit and push after every change**, to `origin/main` (`git@github.com:allco/tgit.git`).
- **Reinstall after every change:** `scripts/install.sh` (into `~/bin`). The user runs the
  installed binary.
- **Author identity:** the name and email in this repo's local git config. Don't change it or fall
  back to the global config.
- End commit messages with `Co-Authored-By: Claude <noreply@anthropic.com>`.
- Before committing: `gofmt -l .` (must print nothing), `go vet ./...`, `go test ./...`.
- Keep SPEC.md and README.md in step with the code, plus the `--help` text in `main.go` and
  `helpKeys` in `ui.go` when keys change.
- The sibling projects `../tdash` and `../tglab` are the style reference. `update.go`,
  `update_source.go` and `restart*.go` are shared with them; keep changes portable. (tgit's
  `update.go` is ahead: a Homebrew install shows new releases as "brew upgrade".)
- Keep it simple: the user asked to grow the feature set step by step (SPEC.md §3).

## How it fits together

One flat `package main`. Parsing of git's output uses NUL/0x1f/0x1e separators.

| File | What's in it |
|---|---|
| `main.go` | flags, `--help` text, startup (alt screen, mouse, focus reporting) |
| `git.go` | runs git for everything (no git library), finds the repository, reads refs and the log; `clean` strips control and format characters from any text git gives us |
| `graph.go` | `graph.add` lays out one commit at a time and keeps lane state, so pages append |
| `branches.go` | `branchTree.set` rebuilds from refs and keeps open folders and the cursor (by node path); tags start closed (`startsClosed`) |
| `filter.go` | `matcher` (words in order, `.*?` between, case-insensitive; groups give the highlight spans), `filterBox`, and the filtered log: `logState.cursor` and `offset` are rows **as shown**; use `l.n()`, `l.at(i)`, `l.current()`, never index `commits` with the cursor. `branchTree.match` hides what doesn't match and forces folders open. While a box is editing, `key` sends every key to `filterKey`; typed runes and pastes come in through `Update` (`tea.KeyRunes`) |
| `details.go` | `loadDetails` (two `git show` calls, or the status for the uncommitted row) and `detailLines` (the Info lines) |
| `files.go` | the Files tree (`fileTree`): folders, joined chains, the Staged/Unstaged/Untracked groups, cursor, `moveTo` |
| `diff.go` | the Diff side: request key, debounce (150 ms), cache, cutting into rows (`buildRows`), gutter, colours, scrolling keys, `f` / `w` / `x` |
| `render.go` | the optional external renderer (delta or `TGIT_DIFF`): detection, running it with a 5 s timeout, keeping only safe SGR colours |
| `status.go` | `git status` (the uncommitted changes) and the per-file `git show` / `git diff` / untracked-file diffs, capped at 1 MiB / 40,000 lines |
| `sync.go` | the 3 s check of the disk: `takeSnapshot` (refs, HEAD, status with file size and mtime), `syncState`, the quiet reload |
| `ui.go` | the Bubble Tea app: messages `repoMsg` → `refsMsg` → `logMsg`, keys, mouse, `layout()`, `frame`, the log columns, the status line, help. `Update` wraps `update` and then calls `syncDetails` (a new log cursor loads its details, debounced and cached) and `syncDiff`. The log has a `gen`; `showRev` bumps it and pages from an older gen are dropped. Tree moves go through `treeMoved` (150 ms debounce) |
| `splash.go` | the start-up splash, the logos and the loading steps |
| `update.go`, `update_source.go`, `restart*.go` | update check and self-update, shared with tdash and tglab; keep changes portable. tgit's `update.go` is ahead: a Homebrew install shows new releases as "brew upgrade" |
| `*_test.go` | `tgit_test.go` (helpers, tree, log, filters, splash, resize), `files_test.go`, `diff_test.go`, `status_test.go`, `wip_test.go` (uncommitted row), `sync_test.go`, `render_test.go`, `update_test.go`, `screenshot_test.go` |
| `scripts/` | `build.sh`, `install.sh`, `screenshots.sh` and its helper `svg-grid.py` |

- `layout()` decides where the sides go: Branches | Log | Commit (Info over Files) in the top row and
  the Diff full width under it from 130 columns (and enough rows); below that the Commit side sits
  under the log and has two tabs, Commit and Diff. `z` maximises the Diff. `frame` draws the panes in
  one border, the focused side's border in the accent colour (`br`). Sizes are per session.
- Tests build real repositories with git in temp folders (`testRepo`, `filesRepo`, `dirtyRepo`),
  and `drive` runs commands synchronously. `TGIT_SHOW=1 go test -run 'TestShow' -v .` prints the
  screen; `TestShowSplash` prints the splash.

## Gotchas

- Feeding keys to the TUI through `script` in a pty doesn't work in the agent's sandbox (tdash
  doesn't either); rendering in a pty does. Test keys through `m.key`.
- `drive` must not run `tea.Tick` commands that aren't needed: they sleep for their duration.
- `TestMain` (in `render_test.go`) sets `TGIT_DIFF=off`, so a delta on the machine doesn't change
  what tests see. Tests of the renderer set their own value.
- The sync tick is switchable: `m.sync.off = true` (`readyModel` does it) leaves it out of `Init`.
  A test of the sync calls `syncCheck` itself.
- The local `origin` may be HTTPS, which has no credentials here. Push with
  `git push git@github.com:allco/tgit.git HEAD:main`.
- `git config --local user.email` is empty in this checkout, and the global one is the company
  address. Commit with
  `git -c user.email=alexander.skvortsov@gmail.com -c user.name="Alexander Skvortsov" commit ...`.
- Screenshots (`scripts/screenshots.sh`: `TestScreenshots` → ANSI → `freeze` → SVG → headless
  Chrome → PNG):
  - The data is a made-up repository the test builds (fictional authors, an invented project,
    fixed dates). Nothing from a real repository may appear in a screenshot. The test also fixes
    the clock (`clock` in `ui.go`) and the time zone, so "Today" and "Yesterday" don't move.
  - `freeze` hangs when stdin is an open pipe, so the script passes `</dev/null`; run the script
    with `< /dev/null` too. It drops reverse video and the basic background colours (SGR 40–47,
    100–107); `freezeColors` in `screenshot_test.go` rewrites those to `48;5;N`.
  - The SVGs embed JuliaMono (downloaded once to `~/.cache/tgit`), which has every glyph tgit
    draws (box lines, braille spinner, `●`, `◌`, `▌`) at one width; `svg-grid.py` puts every run
    of text on its terminal cell.
  - Chrome is looked for on the usual paths and in `~/.cache/puppeteer`; `CHROME` overrides, and
    `CHROME_FLAGS` adds flags (`--no-sandbox` where its sandbox fails). On this Linux box Chrome
    lacks `libnss3`/`libnspr4` (no root): `apt-get download` both, `dpkg-deb -x` them into a
    folder, and put it in `LD_LIBRARY_PATH`; the puppeteer `chrome-headless-shell` then runs.
    delta needs `TGIT_DIFF=delta` with its folder on `PATH` (a full path is taken as a custom
    command without delta's flags).
  - It needs `freeze` (`go install github.com/charmbracelet/freeze@v0.2.2`, lands in `~/go/bin`),
    Chrome (set `CHROME` if it isn't in a standard place) and `python3`. The `delta.png` shot
    needs delta, and is skipped without it.
  - PNGs are stored with Git LFS (`.gitattributes`); run `git lfs install --local` once.

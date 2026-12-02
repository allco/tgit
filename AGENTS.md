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

- `git.go` runs git for everything (no git library). Parsing uses NUL/0x1f/0x1e separators.
- `graph.go`: `graph.add` lays out one commit at a time and keeps lane state, so pages append.
- `branches.go`: `branchTree.set` rebuilds from refs and keeps open folders and the cursor (by
  node path). Tags start closed (`startsClosed`).
- `filter.go`: `matcher` (words in order, `.*?` between, case-insensitive; groups give the
  highlight spans), `filterBox` (text, editing), and the filtered log: `logState.cursor` and
  `offset` are rows **as shown**; use `l.n()`, `l.at(i)`, `l.current()`, never index `commits`
  with the cursor. `branchTree.match` hides what doesn't match (`keep`) and forces folders open.
  While a filter box is editing, `key` sends every key to `filterKey`; typed runes and pastes
  come in through `Update` (`tea.KeyRunes`).
- `details.go`: `loadDetails` (two `git show` calls) and `detailLines` (rendering).
- `ui.go`: messages `repoMsg` → `refsMsg` → `logMsg`; `Update` wraps `update` and then calls
  `syncDetails`, which notices a new log cursor and loads its details (debounced, cached). The log has a `gen`; `showRev` bumps it, and
  pages from an older gen are dropped. Tree moves go through `treeMoved` (150 ms debounce).
  `layout()` decides where the sides go (details right from 130 columns, else under the log);
  `frame` draws them in one border, the focused side's border in the accent color (`br`).
- Tests (`tgit_test.go`) build real repositories with git in temp folders (`testRepo`), and
  `drive` runs commands synchronously. `TGIT_SHOW=1 go test -run TestShow -v .` prints the
  screen.

## Gotchas

- Feeding keys to the TUI through `script` in a pty doesn't work in the agent's sandbox (tdash
  doesn't either); rendering in a pty does. Test keys through `m.key`.
- `drive` must not run `tea.Tick` commands that aren't needed: they sleep for their duration.

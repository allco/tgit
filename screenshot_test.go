package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// TestScreenshots renders tgit on a made-up repository (demo_repo_test.go) and writes each screen
// as ANSI text to $TGIT_SCREENSHOTS. scripts/screenshots.sh turns those into the PNGs in
// docs/screenshots.
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("TGIT_SCREENSHOTS")
	if dir == "" {
		t.Skip("set TGIT_SCREENSHOTS to a directory to render screenshots")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)

	// A fixed clock and time zone, so "Today" and "Yesterday" and the times don't move.
	oldClock, oldLocal, oldVersion := clock, time.Local, version
	t.Cleanup(func() { clock, time.Local, version = oldClock, oldLocal, oldVersion })
	time.Local = time.UTC
	clock = func() time.Time { return time.Date(2026, 3, 20, 16, 0, 0, 0, time.UTC) }
	version = "v0.4.0"

	repo := demoRepo(t)
	write := func(name, screen string) {
		if err := os.WriteFile(filepath.Join(dir, name+".ansi"), []byte(freezeColors(screen)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// shot opens a model on the demo repository, with the renderer the shot wants.
	shot := func(w, h int, rend string) *model {
		t.Setenv("TGIT_DIFF", rend)
		m := readyModel(t, repo)
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		return m
	}
	// pick selects a log row (0 is the uncommitted changes) and a file in the files tree, and
	// loads its details and diff.
	pick := func(m *model, row int, dk diffKind, file string) {
		m.log.cursor = row
		loadSelected(t, m)
		var target *fnode
		for _, n := range m.files.all {
			if n.file != nil && n.file.Path == file && n.dk == dk {
				target = n
			}
		}
		if target == nil {
			t.Fatalf("no %s in the files", file)
		}
		m.files.moveTo(target.path)
		m.focus = focusFiles
		loadDiffNow(t, m)
	}

	// 1. The wide layout: the newest commit, its files, a coloured diff with line numbers.
	m := shot(160, 45, "off")
	pick(m, 1, diffCommit, "site/build.go")
	write("overview", m.View())

	// 2. The uncommitted changes: Staged, Unstaged and Untracked, and the diff of an unstaged file.
	m = shot(160, 50, "off")
	pick(m, 0, diffUnstaged, "site/markdown.go")
	for range 5 {
		m.key("+") // more room for the files, against the info above them
	}
	m.focus = focusDiff
	for range 3 {
		m.key("<") // and for the row of sides above the diff, against the diff
	}
	m.focus = focusFiles
	loadDiffNow(t, m)
	write("uncommitted", m.View())

	// 3. The same kind of diff, drawn by delta. Skipped without it.
	if delta := findDelta(); delta == "" {
		t.Log("delta not found: delta.png is skipped (brew install git-delta; or set DELTA to its path)")
	} else {
		t.Setenv("PATH", filepath.Dir(delta)+string(os.PathListSeparator)+os.Getenv("PATH"))
		m = shot(160, 45, "delta")
		if !m.rendOn {
			t.Fatalf("delta at %s isn't used", delta)
		}
		pick(m, 1, diffCommit, "site/build.go")
		write("delta", m.View())
	}

	// 4. The narrow layout, on the Diff tab (the Commit tab is the other one).
	m = shot(100, 35, "off")
	pick(m, 1, diffCommit, "site/build.go")
	m.key("enter") // from the files: the Diff tab
	write("narrow", m.View())

	// 5. The splash, in the middle of loading: the repository is open, the branches are read, the
	// log is still coming. Built from the model's state, so there is no timing in it.
	sp := newModel(repo)
	sp.sync.off = true
	sp.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	sp.root = "/home/ada/lumen"
	sp.refsLoaded = true
	sp.log.loading = true
	sp.rend.hint = true // the delta hint, as on a machine without delta
	write("splash", sp.View())
}

// findDelta is $DELTA, delta on the PATH, or Homebrew's folder on Linux.
func findDelta() string {
	for _, c := range []string{os.Getenv("DELTA"), "delta", "/home/linuxbrew/.linuxbrew/bin/delta", "/opt/homebrew/bin/delta", "/usr/local/bin/delta"} {
		if c == "" {
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	return ""
}

var sgr = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// freezeColors rewrites the basic background colors (SGR 40–47 and 100–107) as their 256-color
// equivalents, because freeze drops the basic ones. The terminal shows the same colors either way.
func freezeColors(s string) string {
	return sgr.ReplaceAllStringFunc(s, func(seq string) string {
		ps := strings.Split(sgr.FindStringSubmatch(seq)[1], ";")
		for i := 0; i < len(ps); i++ {
			if ps[i] == "38" || ps[i] == "48" { // extended color: skip its arguments
				if i+1 < len(ps) && ps[i+1] == "5" {
					i += 2
				} else if i+1 < len(ps) && ps[i+1] == "2" {
					i += 4
				}
				continue
			}
			n, err := strconv.Atoi(ps[i])
			switch {
			case err != nil:
			case n >= 40 && n <= 47:
				ps[i] = "48;5;" + strconv.Itoa(n-40)
			case n >= 100 && n <= 107:
				ps[i] = "48;5;" + strconv.Itoa(n-100+8)
			}
		}
		return "\x1b[" + strings.Join(ps, ";") + "m"
	})
}

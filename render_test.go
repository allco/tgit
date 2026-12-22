package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The tests must not depend on delta being installed (or on TGIT_DIFF in the environment):
// models start with the built-in renderer unless a test sets TGIT_DIFF itself.
func TestMain(m *testing.M) {
	os.Setenv("TGIT_DIFF", "off")
	os.Exit(m.Run())
}

// fakeRenderer writes a script that reads a diff on stdin and prints it with a colour on each line.
func fakeRenderer(t *testing.T, name, body string) string {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

const colorEach = `esc=$(printf '\033'); sed "s/^/${esc}[35m/; s/\$/${esc}[0m/"`

// diffModelWith is diffModel with TGIT_DIFF set.
func diffModelWith(t *testing.T, env string, w, h int) *model {
	t.Helper()
	t.Setenv("TGIT_DIFF", env)
	m := readyModel(t, hunksRepo(t))
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	loadSelected(t, m)
	loadDiffNow(t, m)
	return m
}

func stripped(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.TrimRight(ansi.Strip(l), " ")
	}
	return out
}

func TestDetectRenderer(t *testing.T) {
	found := func(string) (string, error) { return "/bin/delta", nil }
	missing := func(string) (string, error) { return "", errors.New("no") }
	for _, v := range []string{"off", "builtin", "none", " OFF "} {
		if r := detectRenderer(v, found); r.available() || r.hint {
			t.Errorf("%q: %+v", v, r)
		}
	}
	if r := detectRenderer("", found); !r.available() || r.label != "delta" || r.cmd[0] != "/bin/delta" || r.hint {
		t.Errorf("found: %+v", r)
	}
	if r := detectRenderer("", missing); r.available() || !r.hint || r.note != "" {
		t.Errorf("missing: %+v", r)
	}
	if r := detectRenderer("delta", missing); r.available() || !r.hint || r.note == "" {
		t.Errorf("forced but missing: %+v", r)
	}
	if r := detectRenderer("/opt/my tool/bat -f 'a b'", missing); !reflect.DeepEqual(r.cmd, []string{"/opt/my", "tool/bat", "-f", "a b"}) || r.label != "my" {
		t.Errorf("command: %+v", r)
	}
	if r := detectRenderer(`"/opt/my tool/bat" -f`, missing); r.label != "bat" || len(r.cmd) != 2 {
		t.Errorf("quoted command: %+v", r)
	}
	if r := detectRenderer(`bad "quote`, missing); r.available() || r.note == "" {
		t.Errorf("bad command: %+v", r)
	}
}

func TestSplitWords(t *testing.T) {
	got, err := splitWords(`a  "b c" d\ e 'f "g"' ""`)
	if err != nil || !reflect.DeepEqual(got, []string{"a", "b c", "d e", `f "g"`, ""}) {
		t.Errorf("%q %v", got, err)
	}
}

func TestSafeANSI(t *testing.T) {
	in := "\x1b[48;5;22m+\x1b[38;5;231mx\x1b]8;;http://e\x07y\x1b[2J\x1b[5;1H\x1b[0m\x1b[48;5;22m\x1b[0K\x1b[0m\r\x07z"
	text, fill := safeANSI(in)
	if want := "\x1b[48;5;22m+\x1b[38;5;231mxy\x1b[0m\x1b[48;5;22m\x1b[0mz"; text != want {
		t.Errorf("text %q, want %q", text, want)
	}
	if fill != "\x1b[48;5;22m" {
		t.Errorf("fill %q", fill)
	}
	if text, fill := safeANSI("plain\x1b[K"); text != "plain" || fill != "" {
		t.Errorf("%q %q", text, fill)
	}
	if text, _ := safeANSI("cut\x1b[3"); text != "cut" {
		t.Errorf("unfinished: %q", text)
	}
}

func TestRendererUsed(t *testing.T) {
	plain := diffModelWith(t, "off", 160, 30)
	plainLines := plain.diffLines(158, 24)
	m := diffModelWith(t, fakeRenderer(t, "fakediff", colorEach), 160, 30)
	if m.diff.res.Ext == nil || len(m.diff.res.Ext) != len(m.diff.res.Lines) || m.diff.res.Note != "" {
		t.Fatalf("not drawn by the renderer: %+v", m.diff.res)
	}
	lines := m.diffLines(158, 24)
	if !strings.Contains(strings.Join(lines, "\n"), "\x1b[35m") {
		t.Errorf("no colour from the renderer:\n%q", lines)
	}
	// One line out for every line in: the gutter and the text are the same as the built-in ones.
	if got, want := stripped(lines), stripped(plainLines); !reflect.DeepEqual(got, want) {
		t.Errorf("text differs:\n%q\n%q", got, want)
	}
	if !strings.Contains(m.diffTitle(m.layout()), "· changes · fakediff") {
		t.Errorf("title %q", m.diffTitle(m.layout()))
	}
	// Hunk jumps work on the coloured rows.
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 16}) // a short pane: the rows scroll
	m.View()
	m.focus = focusDiff
	m.key("]")
	p := diffModelWith(t, "off", 160, 16)
	p.View()
	p.focus = focusDiff
	p.key("]")
	if m.diff.offset == 0 || m.diff.offset != p.diff.offset {
		t.Errorf("hunk jump: offset %d, built-in %d", m.diff.offset, p.diff.offset)
	}
	// Whole-file mode goes through it too.
	drive(m, m.key("f"))
	if m.diff.res == nil || m.diff.res.Ext == nil || !strings.Contains(m.diffTitle(m.layout()), "whole file · fakediff") {
		t.Errorf("whole file: %+v %q", m.diff.res, m.diffTitle(m.layout()))
	}
}

func TestRendererWrapKeepsColours(t *testing.T) {
	m := diffModelWith(t, fakeRenderer(t, "fakediff", colorEach), 160, 30)
	m.focus = focusDiff
	m.key("w")
	v := m.diffView(m.layout().diffW)
	conts := 0
	for _, r := range v.rows {
		if r.cont {
			conts++
			if !strings.HasPrefix(r.text, "\x1b[35m") {
				t.Errorf("continuation lost its colour: %q", r.text)
			}
		}
		if ansi.StringWidth(r.text) > m.layout().diffW {
			t.Errorf("row too wide: %q", r.text)
		}
	}
	if conts == 0 {
		t.Error("nothing wrapped")
	}
}

func TestRendererFill(t *testing.T) {
	r := diffRow{text: "\x1b[42m+ab\x1b[0m", ext: true, fill: "\x1b[42m", kind: rowAdd}
	got := styleRow(r, 20, 0)
	if ansi.StringWidth(got) != 20 || !strings.HasSuffix(got, "\x1b[42m"+strings.Repeat(" ", 16)+"\x1b[0m") {
		t.Errorf("%q", got)
	}
	if got := styleRow(diffRow{text: strings.Repeat("\x1b[31mw\x1b[0m", 30), ext: true}, 10, 0); ansi.StringWidth(got) != 10 || !strings.HasSuffix(got, "\x1b[0m") {
		t.Errorf("cut: %q", got)
	}
}

func TestRendererFallback(t *testing.T) {
	for name, body := range map[string]string{
		"failing":  "cat >/dev/null; exit 3",
		"mismatch": "cat >/dev/null; echo only one line",
	} {
		m := diffModelWith(t, fakeRenderer(t, name, body), 160, 30)
		if m.diff.res.Ext != nil || !strings.Contains(m.diffTitle(m.layout()), "· changes · built-in ("+name+" failed)") {
			t.Errorf("%s: %+v title %q", name, m.diff.res, m.diffTitle(m.layout()))
		}
		if v := ansi.Strip(m.View()); !strings.Contains(v, "+changed near the top") || !strings.Contains(v, "@@") {
			t.Errorf("%s: the built-in diff isn't shown:\n%s", name, v)
		}
	}
	m := diffModelWith(t, "/no/such/renderer", 160, 30)
	if m.diff.res.Ext != nil || !strings.Contains(m.diffTitle(m.layout()), "built-in (renderer failed)") {
		t.Errorf("missing command: title %q", m.diffTitle(m.layout()))
	}
}

func TestRendererToggleAndCache(t *testing.T) {
	m := diffModelWith(t, fakeRenderer(t, "fakediff", colorEach), 160, 30)
	m.focus = focusDiff
	drive(m, m.key("x"))
	if m.rendOn || m.diff.res == nil || m.diff.res.Ext != nil || !strings.HasSuffix(strings.Split(m.diffTitle(m.layout()), " · esc")[0], "· built-in") {
		t.Fatalf("built-in after x: on %v title %q", m.rendOn, m.diffTitle(m.layout()))
	}
	if len(m.dcache) != 2 {
		t.Errorf("one cache entry per renderer, got %d", len(m.dcache))
	}
	// Back: served from the cache, with no load.
	if cmd := m.key("x"); cmd != nil || !m.rendOn || m.diff.res == nil || m.diff.res.Ext == nil || m.diff.loading {
		t.Errorf("not from the cache: cmd %v on %v %+v", cmd != nil, m.rendOn, m.diff)
	}
	// x works from the other sides as well.
	m.focus = focusLog
	drive(m, m.key("x"))
	if m.rendOn {
		t.Error("x on the log didn't switch")
	}
}

func TestNoRendererToggle(t *testing.T) {
	m := diffModelWith(t, "off", 160, 30)
	m.focus = focusDiff
	m.key("x")
	if m.rendOn || m.diff.res.Ext != nil || strings.Contains(m.diffTitle(m.layout()), "built-in") {
		t.Errorf("title %q", m.diffTitle(m.layout()))
	}
	if !strings.Contains(m.flash, "TGIT_DIFF") {
		t.Errorf("flash %q", m.flash)
	}
}

func TestDeltaHints(t *testing.T) {
	const cmdline = "brew install git-delta"
	build := func(r diffRenderer) *model {
		m := readyModel(t, hunksRepo(t))
		m.rend, m.rendOn = r, r.available()
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		return m
	}
	absent := build(diffRenderer{hint: true})
	absent.splash, absent.splashMinDone = true, false
	if v := ansi.Strip(absent.splashView()); !strings.Contains(v, "Better diffs: "+cmdline) {
		t.Errorf("no splash hint:\n%s", v)
	}
	absent.help = true
	if v := ansi.Strip(absent.helpView()); !strings.Contains(v, cmdline) || !strings.Contains(v, deltaDocsURL) || !strings.Contains(v, "TGIT_DIFF") || !strings.Contains(v, "tgit --help") {
		t.Errorf("no help hint:\n%s", v)
	}
	for name, r := range map[string]diffRenderer{"off": {}, "found": {cmd: []string{"delta"}, label: "delta"}} {
		m := build(r)
		m.splash, m.splashMinDone = true, false
		if v := ansi.Strip(m.splashView()); strings.Contains(v, "Better diffs") || strings.Contains(v, "brew") {
			t.Errorf("%s: splash hint shown:\n%s", name, v)
		}
		if v := ansi.Strip(m.helpView()); strings.Contains(v, cmdline) {
			t.Errorf("%s: help hint shown", name)
		}
	}
}

// deltaPath finds a real delta: on PATH, or where Homebrew puts it on Linux.
func deltaPath() string {
	if p, err := exec.LookPath("delta"); err == nil {
		return p
	}
	if p := "/home/linuxbrew/.linuxbrew/bin/delta"; fileExists(p) {
		return p
	}
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestRealDelta(t *testing.T) {
	p := deltaPath()
	if p == "" {
		t.Skip("delta is not installed")
	}
	m := diffModelWith(t, p+" "+strings.Join(deltaArgs, " "), 160, 30)
	if m.diff.res.Ext == nil || m.diff.res.Note != "" {
		t.Fatalf("delta not used: %+v", m.diff.res)
	}
	// The same raw command line tgit uses by default, to check the flags are right.
	r := detectRenderer("delta", func(string) (string, error) { return p, nil })
	ext, err := runExt(r.cmd, m.diff.res.Lines)
	if err != nil || len(ext) != len(m.diff.res.Lines) {
		t.Fatalf("default flags: %v", err)
	}
	for i, l := range ext {
		if strings.Contains(l.text, "\x1b[K") || strings.ContainsAny(ansi.Strip(l.text), "\x1b\r\t") {
			t.Errorf("line %d: %q", i, l.text)
		}
		if got := ansi.Strip(l.text); got != m.diff.res.Lines[i] {
			t.Errorf("line %d changed: %q, was %q", i, got, m.diff.res.Lines[i])
		}
	}
	lines := m.diffLines(158, 24)
	if !strings.Contains(strings.Join(lines, "\n"), "\x1b[") {
		t.Error("no colours")
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 158 {
			t.Errorf("too wide: %q", l)
		}
	}
	if os.Getenv("TGIT_SHOW") != "" {
		t.Logf("through delta\n%s", m.View())
	}
}

func TestShowRenderer(t *testing.T) {
	if os.Getenv("TGIT_SHOW") == "" {
		t.Skip("TGIT_SHOW=1 prints the screen")
	}
	m := readyModel(t, hunksRepo(t))
	m.rend = diffRenderer{hint: true}
	m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m.splash, m.splashMinDone = true, false
	t.Logf("splash\n%s", m.splashView())
	m.splash = false
	m.help = true
	t.Logf("help\n%s", m.helpView())
	b := diffModelWith(t, "off", 110, 24)
	t.Logf("built-in\n%s", b.View())
	f := diffModelWith(t, fakeRenderer(t, "fakediff", colorEach), 110, 24)
	t.Logf("fake renderer\n%s", f.View())
}

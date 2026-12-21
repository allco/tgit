package main

// The Diff side: the diff of the file selected in the Files tree. It loads like the details do:
// a short pause after the cursor stops, cached by file, and a generation number drops answers
// for files that are no longer selected. The text is cut into rows for the width once, and only
// the rows on screen are drawn, so a big diff costs little.

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type diffWantMsg struct{ gen int }

type diffMsg struct {
	key string
	res *diffResult
	err error
}

// diffState is the Diff side: the file it shows (or is about to), and how it is scrolled.
type diffState struct {
	want    string // the key of the selected file's request, "" for none
	req     diffReq
	gen     int // bumped when want changes, for the debounce
	res     *diffResult
	err     error
	loading bool
	offset  int  // the first row shown
	rows    int  // rows in the last render, to clamp the scroll
	wrap    bool // long lines wrap instead of being cut
	view    *diffRows
}

type rowKind int

const (
	rowHeader rowKind = iota // diff --git, index, ---, +++ ...
	rowHunk                  // @@ -1,3 +1,4 @@
	rowAdd
	rowDel
	rowCtx
	rowNote // "binary file", "\ No newline", "truncated"
)

// diffRow is one row on screen: a line of the diff, or the part of it that fits.
type diffRow struct {
	text string
	kind rowKind
	cont bool // the continuation of a wrapped line
	line int  // the line of the diff it belongs to
}

// diffRows is the diff cut into rows for one width.
type diffRows struct {
	res   *diffResult
	w     int
	wrap  bool
	rows  []diffRow
	hunks []int // the rows where hunks start
}

// classify says what a line of a diff is. A line before the first hunk is a header; in a hunk
// the first character tells.
func classify(line string, inHunk bool) (rowKind, bool) {
	switch {
	case line == binaryNote || strings.HasPrefix(line, `\`):
		return rowNote, inHunk
	case strings.HasPrefix(line, "@@"):
		return rowHunk, true
	case strings.HasPrefix(line, "diff --git "):
		return rowHeader, false
	case !inHunk:
		return rowHeader, false
	case strings.HasPrefix(line, "+"):
		return rowAdd, true
	case strings.HasPrefix(line, "-"):
		return rowDel, true
	}
	return rowCtx, true
}

// buildRows cuts the lines of res for a side w cells wide (one cell is the margin).
func buildRows(res *diffResult, w int, wrap bool) *diffRows {
	v := &diffRows{res: res, w: w, wrap: wrap}
	tw := max(w-1, 1)
	inHunk := false
	n := 0 // the line being cut
	add := func(text string, kind rowKind) {
		if kind == rowHunk {
			v.hunks = append(v.hunks, len(v.rows))
		}
		if !wrap || ansi.StringWidth(text) <= tw {
			v.rows = append(v.rows, diffRow{text: text, kind: kind, line: n})
			return
		}
		for i, part := range strings.Split(ansi.Hardwrap(text, tw, true), "\n") {
			v.rows = append(v.rows, diffRow{text: part, kind: kind, cont: i > 0, line: n})
		}
	}
	for _, l := range res.Lines {
		var kind rowKind
		kind, inHunk = classify(l, inHunk)
		add(l, kind)
		n++
	}
	if res.Truncated {
		add(fmt.Sprintf("… diff truncated: only the first %d KiB (or %d lines) are loaded", diffCap>>10, diffMaxLines), rowNote)
	}
	return v
}

// wantDiff is the diff the Files cursor asks for, if it is on a file.
func (m *model) wantDiff() (diffReq, bool) {
	f, d := m.files.currentFile(), m.det.d
	if f == nil || d == nil {
		return diffReq{}, false
	}
	req := diffReq{kind: f.dk, path: f.file.Path, old: f.file.Old}
	if d.Wip == nil {
		req.kind, req.hash = diffCommit, d.Hash
	}
	return req, true
}

// syncDiff starts loading the diff when the selected file changed: at once from the cache, else
// after the same short pause as the details.
func (m *model) syncDiff() tea.Cmd {
	req, ok := m.wantDiff()
	key := ""
	if ok {
		key = req.key()
	}
	if key == m.diff.want {
		return nil
	}
	m.diff = diffState{want: key, req: req, gen: m.diff.gen + 1, wrap: m.diff.wrap}
	if !ok {
		return nil
	}
	if res, ok := m.dcache[key]; ok {
		m.diff.res = res
		return nil
	}
	m.diff.loading = true
	gen := m.diff.gen
	return tea.Tick(selectDelay, func(time.Time) tea.Msg { return diffWantMsg{gen} })
}

// diffCacheMax is how many diffs are kept; the cache starts over when it is full.
const diffCacheMax = 100

func (m *model) diffUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case diffWantMsg:
		if msg.gen == m.diff.gen && m.diff.want != "" {
			root, req := m.root, m.diff.req
			return func() tea.Msg {
				res, err := loadFileDiff(root, req)
				return diffMsg{req.key(), res, err}
			}, true
		}
		return nil, true
	case diffMsg:
		if msg.err == nil {
			if len(m.dcache) >= diffCacheMax {
				m.dcache = map[string]*diffResult{}
			}
			m.dcache[msg.key] = msg.res
		}
		if msg.key == m.diff.want {
			m.diff.res, m.diff.err, m.diff.loading = msg.res, msg.err, false
		}
		return nil, true
	}
	return nil, false
}

// diffTitle names the file and says how the diff is read.
func (m *model) diffTitle(ly layout) string {
	t := "Diff"
	if m.diff.want != "" {
		t += ": " + clean(m.diff.req.path)
	}
	if m.diff.wrap {
		t += " · wrap"
	}
	if !ly.side && !m.zoom {
		t += " · esc: files" // the files are the other tab
	}
	return t
}

// diffLines is the visible part of the diff.
func (m *model) diffLines(w, h int) []string {
	d := &m.diff
	var msg string
	switch {
	case d.err != nil:
		msg = errStyle.Render(" " + d.err.Error())
	case d.want == "":
		msg = dimStyle.Render(" no file selected")
	case d.loading || d.res == nil:
		msg = " " + m.spinner.View() + dimStyle.Render("loading…")
	case len(d.res.Lines) == 0:
		msg = dimStyle.Render(" no textual changes")
	}
	if msg != "" {
		d.rows, d.offset = 0, 0
		return []string{msg}
	}
	rows := m.diffView(w).rows
	d.rows = len(rows)
	d.offset = clamp(d.offset, 0, max(len(rows)-h, 0))
	var lines []string
	for _, r := range rows[d.offset:min(d.offset+h, len(rows))] {
		lines = append(lines, styleRow(r, w))
	}
	return lines
}

var (
	addRowStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("120")).Background(lipgloss.Color("22"))
	delRowStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("217")).Background(lipgloss.Color("52"))
	hunkRowStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("44"))
	headerRowStyle = dimStyle
	noteRowStyle   = dimStyle.Italic(true)
)

// diffView is the loaded diff cut for a pane w cells wide; nil when there is none.
func (m *model) diffView(w int) *diffRows {
	d := &m.diff
	if d.res == nil {
		return nil
	}
	if d.view == nil || d.view.res != d.res || d.view.w != w || d.view.wrap != d.wrap {
		d.view = buildRows(d.res, w, d.wrap)
	}
	return d.view
}

// styleRow draws a row: a margin and the text, cut to the width. Added and removed lines are
// green and red, filled to the right edge with a faint tint of the color. The style is put on
// after the text is cut, so an escape sequence is never cut in two.
func styleRow(r diffRow, w int) string {
	text := ansi.Truncate(" "+r.text, max(w, 0), "…")
	switch r.kind {
	case rowAdd:
		return addRowStyle.Render(text + strings.Repeat(" ", max(w-lipgloss.Width(text), 0)))
	case rowDel:
		return delRowStyle.Render(text + strings.Repeat(" ", max(w-lipgloss.Width(text), 0)))
	case rowHunk:
		return hunkRowStyle.Render(text)
	case rowHeader:
		return headerRowStyle.Render(text)
	case rowNote:
		return noteRowStyle.Render(text)
	}
	return text
}

func (m *model) diffKey(k string) tea.Cmd {
	d := &m.diff
	ly := m.layout()
	page := max(ly.diffH-1, 1)
	switch k {
	case "up", "k":
		d.offset--
	case "down", "j":
		d.offset++
	case "pgup":
		d.offset -= page
	case "pgdown", " ":
		d.offset += page
	case "home", "g":
		d.offset = 0
	case "end", "G":
		d.offset = d.rows
	case "left", "h", "esc":
		m.focus = focusFiles
	case "n":
		m.files.step(1)
	case "p":
		m.files.step(-1)
	case "]", "[":
		if v := m.diffView(ly.diffW); v != nil {
			d.offset = nextHunk(v.hunks, d.offset, k == "]")
		}
	case "w":
		m.toggleWrap(ly.diffW)
	}
	d.offset = clamp(d.offset, 0, max(d.rows-ly.diffH, 0))
	return nil
}

// nextHunk is the row of the first hunk after row offset (forward), or of the last one before it;
// offset itself when there is none.
func nextHunk(hunks []int, offset int, forward bool) int {
	if forward {
		for _, h := range hunks {
			if h > offset {
				return h
			}
		}
		return offset
	}
	for i := len(hunks) - 1; i >= 0; i-- {
		if hunks[i] < offset {
			return hunks[i]
		}
	}
	return offset
}

// toggleWrap wraps long lines or cuts them, keeping the line at the top of the pane there.
func (m *model) toggleWrap(w int) {
	d := &m.diff
	top := -1
	if v := m.diffView(w); v != nil && d.offset < len(v.rows) {
		top = v.rows[d.offset].line
	}
	d.wrap = !d.wrap
	if v := m.diffView(w); v != nil && top >= 0 {
		for i, r := range v.rows {
			if r.line == top {
				d.offset = i
				break
			}
		}
	}
}

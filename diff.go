package main

// The Diff side: the diff of the file selected in the Files tree. It loads like the details do:
// a short pause after the cursor stops, cached by file, and a generation number drops answers
// for files that are no longer selected. The text is cut into rows for the width once, and only
// the rows on screen are drawn, so a big diff costs little.

import (
	"fmt"
	"strconv"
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
	anchor  int  // after a mode switch: the new-file line to put at the top once the diff is here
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
	cont bool   // the continuation of a wrapped line
	ext  bool   // text is drawn by the external renderer
	fill string // with ext: the colour to fill the rest of the row with
	line int    // the line of the diff it belongs to
	old  int    // the line number in the old file; 0 for none (and for continuation rows)
	new  int    // the line number in the new file; 0 for none
}

// diffRows is the diff cut into rows for one width.
type diffRows struct {
	res   *diffResult
	w     int
	wrap  bool
	rows  []diffRow
	hunks []int // the rows where hunks start
	runs  []int // the rows where a run of added or removed lines starts
	gw    int   // the width of one line number column; 0 when the diff has no numbers
}

// gutterW is the cells the margin and the line numbers take before the text.
func (v *diffRows) gutterW() int {
	if v.gw == 0 {
		return 1
	}
	return 2*v.gw + 3
}

// hunkStart reads the first line numbers of "@@ -a,b +c,d @@".
func hunkStart(line string) (old, new int, ok bool) {
	rest, found := strings.CutPrefix(line, "@@ -")
	if !found {
		return 0, 0, false
	}
	num := func() (int, bool) {
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i == 0 {
			return 0, false
		}
		n, _ := strconv.Atoi(rest[:i])
		rest = rest[i:]
		return n, true
	}
	if old, ok = num(); !ok {
		return 0, 0, false
	}
	if strings.HasPrefix(rest, ",") {
		rest = rest[1:]
		if _, ok = num(); !ok {
			return 0, 0, false
		}
	}
	if rest, found = strings.CutPrefix(rest, " +"); !found {
		return 0, 0, false
	}
	new, ok = num()
	return old, new, ok
}

// lineNumbers gives the old and new line number of every line of a diff (0 for none), from the
// hunk headers.
func lineNumbers(lines []string) (olds, news []int) {
	olds, news = make([]int, len(lines)), make([]int, len(lines))
	inHunk := false
	o, n := 0, 0
	for i, l := range lines {
		var kind rowKind
		kind, inHunk = classify(l, inHunk)
		switch kind {
		case rowHunk:
			if a, b, ok := hunkStart(l); ok {
				o, n = a, b
			}
		case rowCtx:
			olds[i], news[i] = o, n
			o, n = o+1, n+1
		case rowDel:
			olds[i] = o
			o++
		case rowAdd:
			news[i] = n
			n++
		}
	}
	return olds, news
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
	olds, news := lineNumbers(res.Lines)
	top := 0
	for i := range olds {
		top = max(top, olds[i], news[i])
	}
	if top > 0 {
		v.gw = len(strconv.Itoa(top))
	}
	tw := max(w-v.gutterW()-1, 1)
	inHunk := false
	n := 0 // the line being cut
	prevChange := false
	add := func(text string, kind rowKind, x *extLine) {
		if x != nil {
			text = x.text
		}
		if kind == rowHunk {
			v.hunks = append(v.hunks, len(v.rows))
		}
		change := kind == rowAdd || kind == rowDel
		if change && !prevChange {
			v.runs = append(v.runs, len(v.rows))
		}
		prevChange = change
		o, nw := 0, 0
		if n < len(olds) {
			o, nw = olds[n], news[n]
		}
		base := diffRow{kind: kind, line: n}
		if x != nil {
			base.ext, base.fill = true, x.fill
		}
		if !wrap || ansi.StringWidth(text) <= tw {
			r := base
			r.text, r.old, r.new = text, o, nw
			v.rows = append(v.rows, r)
			return
		}
		carry := ""
		for i, part := range strings.Split(ansi.Hardwrap(text, tw, true), "\n") {
			r := base
			r.text, r.cont = carry+part, i > 0
			if x != nil { // the colours go on in the next row
				carry = sgrAfter(carry, part)
			}
			if i == 0 {
				r.old, r.new = o, nw
			}
			v.rows = append(v.rows, r)
		}
	}
	for _, l := range res.Lines {
		var kind rowKind
		kind, inHunk = classify(l, inHunk)
		var x *extLine
		if res.Ext != nil {
			x = &res.Ext[n]
		}
		add(l, kind, x)
		n++
	}
	if res.Truncated {
		add(fmt.Sprintf("… diff truncated: only the first %d KiB (or %d lines) are loaded", diffCap>>10, diffMaxLines), rowNote, nil)
	}
	return v
}

// wantDiff is the diff the Files cursor asks for, if it is on a file.
func (m *model) wantDiff() (diffReq, bool) {
	f, d := m.files.currentFile(), m.det.d
	if f == nil || d == nil {
		return diffReq{}, false
	}
	req := diffReq{kind: f.dk, path: f.file.Path, old: f.file.Old, full: m.diffFull}
	if m.rendOn {
		req.ext = m.rend.ext()
	}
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

// loadDiffCmd loads the diff that is wanted.
func (m *model) loadDiffCmd() tea.Cmd {
	root, req := m.root, m.diff.req
	return func() tea.Msg {
		res, err := loadFileDiff(root, req)
		return diffMsg{req.key(), res, err}
	}
}

// diffCacheMax is how many diffs are kept; the cache starts over when it is full.
const diffCacheMax = 100

func (m *model) diffUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case diffWantMsg:
		if msg.gen == m.diff.gen && m.diff.want != "" {
			return m.loadDiffCmd(), true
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
			m.applyAnchor()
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
	if m.diff.want != "" {
		if m.diffFull {
			t += " · whole file"
		} else {
			t += " · changes"
		}
		switch {
		case m.diff.res != nil && m.diff.res.Ext != nil:
			t += " · " + m.rend.label
		case m.diff.res != nil && m.diff.res.Note != "":
			t += " · built-in (" + m.diff.res.Note + ")"
		case m.rend.available() && !m.rendOn:
			t += " · built-in"
		}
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
	v := m.diffView(w)
	rows := v.rows
	d.rows = len(rows)
	d.offset = clamp(d.offset, 0, max(len(rows)-h, 0))
	var lines []string
	for _, r := range rows[d.offset:min(d.offset+h, len(rows))] {
		lines = append(lines, styleRow(r, w, v.gw))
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

// gutter is the margin and the line numbers of a row, dim; blank for rows that have none.
func gutter(r diffRow, gw int) string {
	if gw == 0 {
		return " "
	}
	num := func(n int) string {
		if n == 0 {
			return strings.Repeat(" ", gw)
		}
		return fmt.Sprintf("%*d", gw, n)
	}
	return dimStyle.Render(" " + num(r.old) + " " + num(r.new) + " ")
}

// styleRow draws a row: the gutter and the text, cut to the width. Added and removed lines are
// green and red, filled to the right edge with a faint tint of the color; the gutter is not
// tinted. The style is put on after the text is cut, so an escape sequence is never cut in two.
func styleRow(r diffRow, w, gw int) string {
	g := gutter(r, gw)
	gwid := 1
	if gw > 0 {
		gwid = 2*gw + 3
	}
	text := ansi.Truncate(r.text, max(w-gwid, 0), "…")
	if r.ext { // the renderer's own colours; its fill colour takes the rest of the row
		out := g + text + "\x1b[0m"
		if pad := w - gwid - lipgloss.Width(text); pad > 0 && r.fill != "" {
			out += r.fill + strings.Repeat(" ", pad) + "\x1b[0m"
		}
		return out
	}
	pad := strings.Repeat(" ", max(w-gwid-lipgloss.Width(text), 0))
	switch r.kind {
	case rowAdd:
		return g + addRowStyle.Render(text+pad)
	case rowDel:
		return g + delRowStyle.Render(text+pad)
	case rowHunk:
		return g + hunkRowStyle.Render(text)
	case rowHeader:
		return g + headerRowStyle.Render(text)
	case rowNote:
		return g + noteRowStyle.Render(text)
	}
	return g + text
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
			jumps := v.hunks
			if m.diffFull { // one hunk: jump between the runs of changed lines
				jumps = v.runs
			}
			d.offset = nextHunk(jumps, d.offset, k == "]")
		}
	case "w":
		m.toggleWrap(ly.diffW)
	case "f":
		return m.toggleFull(ly.diffW)
	case "x":
		return m.toggleRenderer(ly.diffW)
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

// topLine is the line of the new file at the top of the pane (the first one at or under it that
// has a number), or 0 at the very top, where the headers are.
func (m *model) topLine(w int) int {
	d := &m.diff
	v := m.diffView(w)
	if v == nil || d.offset <= 0 {
		return 0
	}
	for _, r := range v.rows[min(d.offset, len(v.rows)):] {
		if r.new > 0 {
			return r.new
		}
	}
	return 0
}

// applyAnchor scrolls the diff to the line left in anchor by a mode switch, once it is loaded.
func (m *model) applyAnchor() {
	d := &m.diff
	a := d.anchor
	d.anchor = 0
	if a == 0 || d.res == nil {
		return
	}
	v := m.diffView(m.layout().diffW)
	if v == nil {
		return
	}
	d.offset = len(v.rows)
	for i, r := range v.rows {
		if r.new >= a {
			d.offset = i
			// the removed lines just above belong to it
			for d.offset > 0 && v.rows[d.offset-1].kind == rowDel {
				d.offset--
			}
			break
		}
	}
}

// toggleFull switches between the changes with their context and the whole file, staying at the
// same line of the file. The other mode is cached on its own; when it isn't, it loads at once.
func (m *model) toggleFull(w int) tea.Cmd {
	return m.switchDiff(w, func() { m.diffFull = !m.diffFull })
}

// toggleRenderer switches between the external renderer and the built-in one for this session.
func (m *model) toggleRenderer(w int) tea.Cmd {
	if !m.rend.available() {
		if m.rend.hint {
			return m.setFlash("no delta: " + deltaInstall + " (tgit --help)")
		}
		return m.setFlash("external diff is off (TGIT_DIFF)")
	}
	return m.switchDiff(w, func() { m.rendOn = !m.rendOn })
}

// switchDiff changes how the diff is loaded (change does), and shows the new one at the same line.
func (m *model) switchDiff(w int, change func()) tea.Cmd {
	if m.diff.want == "" {
		change()
		return nil
	}
	top := m.topLine(w)
	change()
	m.diff.want = "" // wantDiff has another key now
	cmd := m.syncDiff()
	m.diff.anchor = top
	if m.diff.res != nil {
		m.applyAnchor()
		return nil
	}
	if cmd != nil && m.diff.loading {
		return m.loadDiffCmd() // the pending tick would only add a pause
	}
	return cmd
}

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	minWidth, minHeight = 40, 8
	pageSize            = 500                    // commits per git log call
	loadAhead           = 100                    // load the next page this close to the end
	selectDelay         = 150 * time.Millisecond // the log follows the tree cursor after this
	wheelLines          = 3
)

var (
	accent      = lipgloss.Color("208")
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	borderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	titleStyle  = lipgloss.NewStyle().Bold(true)
	cursorMark  = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Render("▌")
	cursorDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("▌")
	selStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("229"))
	headStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("40"))
	localStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("40"))
	remoteStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("141"))
	tagStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("220"))
	folderStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("75"))
	aheadStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("40"))
	behindStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	hashStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)

type focusPane int

const (
	focusBranches focusPane = iota
	focusLog
)

// ---- messages ----

type repoMsg struct {
	root string
	err  error
}

type refsMsg struct {
	refs []Ref
	head Head
	err  error
}

type logMsg struct {
	gen     int
	skip    int
	commits []Commit
	err     error
}

type selectMsg struct{ gen int }

// ---- the log of the selected branch ----

type logState struct {
	rev      string // what is shown: a full ref name or HEAD
	gen      int    // bumped when rev changes, so pages of an older rev are dropped
	commits  []Commit
	rows     []graphRow
	g        graph
	loading  bool
	done     bool // every commit is loaded
	err      error
	cursor   int
	offset   int
	keepHash string // after a reload, put the cursor back on this commit
}

// ---- the model ----

type model struct {
	dir     string // where tgit was started
	root    string // the top of the work tree
	fatal   error  // not a repository, no git: shown on the splash, any key quits
	noMouse bool

	width, height int
	splash        bool
	splashMinDone bool
	refsLoaded    bool

	refs   []Ref
	head   Head
	byHash map[string][]*Ref
	tree   *branchTree
	log    logState
	selGen int
	focus  focusPane
	help   bool
	err    string // the last error, shown in the status line

	spinner spinner.Model
	upd     *updater
}

func newModel(dir string) *model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(accent)
	return &model{
		dir:     dir,
		splash:  true,
		tree:    newBranchTree(),
		spinner: sp,
		upd:     newUpdater("tgit", version, true),
		focus:   focusBranches,
	}
}

func (m *model) Init() tea.Cmd {
	dir := m.dir
	return tea.Batch(m.spinner.Tick, splashCmd(), splashMaxCmd(), m.upd.Init(),
		func() tea.Msg {
			root, err := findRepo(dir)
			return repoMsg{root, err}
		})
}

func (m *model) loading() bool {
	return m.fatal == nil && (!m.refsLoaded || m.log.loading)
}

func (m *model) refsCmd() tea.Cmd {
	root := m.root
	return func() tea.Msg {
		refs, head, err := loadRefs(root)
		return refsMsg{refs, head, err}
	}
}

// showRev switches the log to rev and loads its first page.
func (m *model) showRev(rev string) tea.Cmd {
	gen := m.log.gen + 1
	m.log = logState{rev: rev, gen: gen}
	return m.loadPage()
}

// loadPage loads the next page of the log, unless one is loading or all is loaded.
func (m *model) loadPage() tea.Cmd {
	l := &m.log
	if l.loading || l.done || l.rev == "" {
		return nil
	}
	if l.rev == "HEAD" && m.head.Hash == "" { // no commits yet
		l.done = true
		return nil
	}
	l.loading = true
	root, rev, gen, skip := m.root, l.rev, l.gen, len(l.commits)
	return func() tea.Msg {
		commits, err := loadLog(root, rev, skip, pageSize)
		return logMsg{gen, skip, commits, err}
	}
}

// reload reads the refs again and the log of the selected branch from the start, keeping the
// cursors where they were.
func (m *model) reload() tea.Cmd {
	keep := ""
	if m.log.cursor < len(m.log.commits) {
		keep = m.log.commits[m.log.cursor].Hash
	}
	m.err = ""
	cmd := m.showRev(m.log.rev)
	m.log.keepHash = keep
	return tea.Batch(m.refsCmd(), cmd)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ok, cmd := m.upd.Update(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case splashDoneMsg:
		m.splashMinDone = true
		if !m.loading() && m.fatal == nil {
			m.splash = false
		}
	case splashMaxMsg:
		if m.fatal == nil {
			m.splash = false
		}
	case repoMsg:
		if msg.err != nil {
			m.fatal = msg.err
			return m, nil
		}
		m.root = msg.root
		return m, m.refsCmd()
	case refsMsg:
		first := !m.refsLoaded
		m.refsLoaded = true
		if msg.err != nil {
			m.err = msg.err.Error()
			if first {
				m.fatal = msg.err
			}
			return m, nil
		}
		m.refs, m.head = msg.refs, msg.head
		m.byHash = make(map[string][]*Ref)
		for i := range m.refs {
			r := &m.refs[i]
			m.byHash[r.Hash] = append(m.byHash[r.Hash], r)
		}
		m.tree.set(m.refs, m.head)
		if first {
			rev := m.tree.rev()
			if rev == "" {
				rev = "HEAD"
			}
			return m, m.showRev(rev)
		}
	case logMsg:
		return m, m.gotLog(msg)
	case selectMsg:
		if msg.gen == m.selGen {
			if rev := m.tree.rev(); rev != "" && rev != m.log.rev {
				return m, m.showRev(rev)
			}
		}
	case tea.KeyMsg:
		return m, m.key(msg.String())
	case tea.MouseMsg:
		return m, m.mouse(msg)
	}
	m.maybeEndSplash()
	return m, nil
}

func (m *model) maybeEndSplash() {
	if m.splash && m.splashMinDone && !m.loading() && m.fatal == nil {
		m.splash = false
	}
}

func (m *model) gotLog(msg logMsg) tea.Cmd {
	l := &m.log
	if msg.gen != l.gen || msg.skip != len(l.commits) {
		return nil
	}
	l.loading = false
	defer m.maybeEndSplash()
	if msg.err != nil {
		l.err, l.done = msg.err, true
		return nil
	}
	for _, c := range msg.commits {
		row, _ := l.g.add(c)
		l.commits = append(l.commits, c)
		l.rows = append(l.rows, row)
	}
	l.done = len(msg.commits) < pageSize
	if l.keepHash != "" {
		for i, c := range l.commits {
			if c.Hash == l.keepHash {
				l.cursor, l.keepHash = i, ""
				break
			}
		}
		if l.keepHash != "" && !l.done && len(l.commits) < 5*pageSize {
			return m.loadPage() // keep looking for it a little further
		}
		l.keepHash = ""
	}
	l.cursor = clamp(l.cursor, 0, len(l.commits)-1)
	return m.needMore()
}

// needMore loads the next page when the log cursor is close to the end of what is loaded.
func (m *model) needMore() tea.Cmd {
	if m.log.cursor >= len(m.log.commits)-loadAhead {
		return m.loadPage()
	}
	return nil
}

// treeMoved is called after the tree cursor moved: the log follows it after a short pause, so
// holding a key down doesn't start a git log per row.
func (m *model) treeMoved() tea.Cmd {
	m.selGen++
	gen := m.selGen
	return tea.Tick(selectDelay, func(time.Time) tea.Msg { return selectMsg{gen} })
}

// ---- keys ----

func (m *model) key(k string) tea.Cmd {
	if m.fatal != nil {
		return tea.Quit
	}
	if ok, cmd := m.upd.Key(k); ok {
		return cmd
	}
	if m.splash {
		if k == "q" || k == "ctrl+c" {
			return tea.Quit
		}
		m.splash = m.loading() // any key skips the splash once the repo is read
		return nil
	}
	if m.help {
		if k == "ctrl+c" {
			return tea.Quit
		}
		m.help = false
		return nil
	}
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "?":
		m.help = true
		return nil
	case "tab", "shift+tab":
		if m.focus == focusBranches {
			m.focus = focusLog
		} else {
			m.focus = focusBranches
		}
		return nil
	case "r":
		return m.reload()
	}
	if m.focus == focusBranches {
		return m.treeKey(k)
	}
	return m.logKey(k)
}

func (m *model) treeKey(k string) tea.Cmd {
	t := m.tree
	before := t.cursor
	page := max(m.bodyHeight()-1, 1)
	switch k {
	case "up", "k":
		t.move(-1)
	case "down", "j":
		t.move(1)
	case "pgup":
		t.move(-page)
	case "pgdown":
		t.move(page)
	case "home", "g":
		t.cursor = 0
	case "end", "G":
		t.cursor = len(t.rows) - 1
	case "left", "h":
		t.left()
	case "right", "l":
		if n := t.current(); n != nil && n.kind != nodeFolder && n.kind != nodeGroup {
			m.focus = focusLog
			return nil
		}
		t.right()
	case "enter", " ":
		if n := t.current(); n != nil && (n.kind == nodeRef || n.kind == nodeHead) {
			m.focus = focusLog
			return nil
		}
		t.toggle()
	}
	if t.cursor != before {
		return m.treeMoved()
	}
	return nil
}

func (m *model) logKey(k string) tea.Cmd {
	l := &m.log
	page := max(m.bodyHeight()-1, 1)
	switch k {
	case "up", "k":
		l.cursor--
	case "down", "j":
		l.cursor++
	case "pgup":
		l.cursor -= page
	case "pgdown":
		l.cursor += page
	case "home", "g":
		l.cursor = 0
	case "end", "G":
		l.cursor = len(l.commits) - 1
	case "left", "h", "esc":
		m.focus = focusBranches
	}
	l.cursor = clamp(l.cursor, 0, len(l.commits)-1)
	return m.needMore()
}

// ---- mouse ----

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.splash || m.help || m.fatal != nil {
		return nil
	}
	bw := m.branchWidth()
	pane := focusBranches
	if msg.X >= bw {
		pane = focusLog
	}
	row := msg.Y - 1 // the top border
	switch {
	case msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown:
		d := wheelLines
		if msg.Button == tea.MouseButtonWheelUp {
			d = -d
		}
		if pane == focusBranches {
			before := m.tree.cursor
			m.tree.move(d)
			if m.tree.cursor != before {
				return m.treeMoved()
			}
			return nil
		}
		m.log.cursor = clamp(m.log.cursor+d, 0, len(m.log.commits)-1)
		return m.needMore()
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		if msg.Y >= m.height-1 {
			return nil
		}
		m.focus = pane
		if row < 0 || row >= m.bodyHeight() {
			return nil
		}
		if pane == focusBranches {
			i := m.tree.offset + row
			if i < len(m.tree.rows) {
				if i == m.tree.cursor {
					m.tree.toggle()
					return nil
				}
				m.tree.cursor = i
				return m.treeMoved()
			}
			return nil
		}
		if i := m.log.offset + row; i < len(m.log.commits) {
			m.log.cursor = i
			return m.needMore()
		}
	}
	return nil
}

// ---- layout ----

// bodyHeight is the number of rows inside a pane's border.
func (m *model) bodyHeight() int { return max(m.height-3, 1) }

func (m *model) branchWidth() int {
	if m.width < 70 {
		return m.width * 2 / 5
	}
	return clamp(m.width*3/10, 26, 50)
}

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	if m.splash || m.fatal != nil {
		return m.splashView()
	}
	if m.width < minWidth || m.height < minHeight {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			dimStyle.Render(fmt.Sprintf("window too small (%d×%d)", m.width, m.height)))
	}
	if m.help {
		return m.helpView()
	}
	bw := m.branchWidth()
	h := m.bodyHeight()
	return m.frame(bw, h) + "\n" + m.statusLine()
}

// frame draws the branch tree and the log in one border, side by side with a divider, as IDEA
// and Android Studio do: the tree drives the log next to it. The focused side's title is in
// the accent color.
//
//	╭─ Branches ───┬─ Log: main · 120 commits ─╮
//	│ tree         │ log                        │
//	╰──────────────┴────────────────────────────╯
func (m *model) frame(bw, h int) string {
	lw := bw - 1           // the tree, between the left border and the divider
	rw := m.width - bw - 2 // the log, between the divider and the right border
	left := m.treeLines(lw, h)
	right := m.logLines(rw, h)
	bs := borderStyle
	title := func(t string, w int, focused bool) string {
		t = ansi.Truncate(" "+t+" ", max(w-2, 0), "…")
		ts := titleStyle
		if focused {
			ts = ts.Foreground(accent)
		}
		return bs.Render("─") + ts.Render(t) + bs.Render(strings.Repeat("─", max(w-1-lipgloss.Width(t), 0)))
	}
	var b strings.Builder
	b.WriteString(bs.Render("╭") + title("Branches", lw, m.focus == focusBranches) + bs.Render("┬") +
		title(m.logTitle(), rw, m.focus == focusLog) + bs.Render("╮") + "\n")
	for i := 0; i < h; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		b.WriteString(bs.Render("│") + fit(l, lw) + bs.Render("│") + fit(r, rw) + bs.Render("│") + "\n")
	}
	b.WriteString(bs.Render("╰" + strings.Repeat("─", lw) + "┴" + strings.Repeat("─", rw) + "╯"))
	return b.String()
}

// fit cuts or pads a styled string to exactly w cells.
func fit(s string, w int) string {
	if lipgloss.Width(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0))
}

// scrollTo keeps cursor inside a window of h rows that starts at offset.
func scrollTo(offset, cursor, h, n int) int {
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+h {
		offset = cursor - h + 1
	}
	return clamp(offset, 0, max(n-h, 0))
}

func (m *model) treeLines(w, h int) []string {
	t := m.tree
	t.offset = scrollTo(t.offset, t.cursor, h, len(t.rows))
	var lines []string
	for i := t.offset; i < len(t.rows) && i < t.offset+h; i++ {
		n := t.rows[i]
		mark := " "
		if i == t.cursor {
			mark = cursorDim
			if m.focus == focusBranches {
				mark = cursorMark
			}
		}
		indent := strings.Repeat("  ", n.depth)
		var label string
		switch n.kind {
		case nodeHead:
			label = "  " + headStyle.Render(n.label)
		case nodeGroup, nodeFolder:
			arrow := "▸ "
			if t.isOpen(n) {
				arrow = "▾ "
			}
			st := folderStyle
			if n.kind == nodeGroup {
				st = st.Bold(true)
			}
			label = dimStyle.Render(arrow) + st.Render(n.label)
		case nodeRef:
			label = "  " + refLabel(n)
		}
		if i == t.cursor && n.kind == nodeRef && !n.ref.Head {
			label = "  " + selStyle.Render(n.label) + trackInfo(n.ref)
		}
		lines = append(lines, mark+indent+label)
	}
	return lines
}

// refLabel is a branch or tag in the tree: the checked-out branch is green with a dot.
func refLabel(n *node) string {
	r := n.ref
	switch {
	case r.Head:
		return headStyle.Render("● "+n.label) + trackInfo(r)
	case r.Kind == refTag:
		return tagStyle.Render(n.label)
	}
	return n.label + trackInfo(r)
}

// trackInfo is how a local branch stands against its upstream: ↑ahead ↓behind, or gone.
func trackInfo(r *Ref) string {
	var s string
	if r.Ahead > 0 {
		s += " " + aheadStyle.Render(fmt.Sprintf("↑%d", r.Ahead))
	}
	if r.Behind > 0 {
		s += " " + behindStyle.Render(fmt.Sprintf("↓%d", r.Behind))
	}
	if r.Gone {
		s += " " + dimStyle.Render("(gone)")
	}
	return s
}

func (m *model) logTitle() string {
	rev := m.log.rev
	switch {
	case rev == "HEAD":
		rev = "HEAD"
		if m.head.Branch != "" {
			rev += " (" + m.head.Branch + ")"
		}
	case strings.HasPrefix(rev, "refs/heads/"):
		rev = strings.TrimPrefix(rev, "refs/heads/")
	case strings.HasPrefix(rev, "refs/remotes/"):
		rev = strings.TrimPrefix(rev, "refs/remotes/")
	case strings.HasPrefix(rev, "refs/tags/"):
		rev = "tag " + strings.TrimPrefix(rev, "refs/tags/")
	}
	n := fmt.Sprintf("%d", len(m.log.commits))
	if !m.log.done {
		n += "+"
	}
	return "Log: " + rev + " · " + n + " commits"
}

func (m *model) logLines(w, h int) []string {
	l := &m.log
	switch {
	case l.err != nil:
		return []string{errStyle.Render(" " + l.err.Error())}
	case len(l.commits) == 0 && l.loading:
		return []string{" " + m.spinner.View() + dimStyle.Render("loading…")}
	case len(l.commits) == 0:
		return []string{dimStyle.Render(" no commits yet")}
	}
	l.offset = scrollTo(l.offset, l.cursor, h, len(l.commits))
	end := min(l.offset+h, len(l.commits))

	// Columns: margin, graph, subject (with ref labels), author, date. Narrow panes drop the
	// author first, then the date.
	gw := 0
	for i := l.offset; i < end; i++ {
		gw = max(gw, len(l.rows[i]))
	}
	gw = min(gw+1, max(w/3, 4))
	authorW, dateW := 18, 16
	if w < 90 {
		authorW = 0
	}
	if w < 60 {
		dateW = 0
	}
	subjW := max(w-1-gw-authorW-dateW, 4)
	now := time.Now()

	var lines []string
	for i := l.offset; i < end; i++ {
		c := l.commits[i]
		sel := i == l.cursor
		mark := " "
		if sel {
			mark = cursorDim
			if m.focus == focusLog {
				mark = cursorMark
			}
		}
		subj := c.Subject
		if sel {
			subj = selStyle.Render(subj)
		}
		line := mark + l.rows[i].render(gw) + fit(m.labels(c.Hash)+subj, subjW)
		if authorW > 0 {
			line += " " + fit(dimStyle.Render(c.Author), authorW-1)
		}
		if dateW > 0 {
			line += " " + fit(dimStyle.Render(shortDate(c.Time, now)), dateW-1)
		}
		lines = append(lines, line)
	}
	if l.loading {
		lines = append(lines, " "+m.spinner.View()+dimStyle.Render("loading more…"))
	}
	return lines
}

// labels are the branches and tags at a commit, put in front of its subject: HEAD's branch
// first, then local branches, remote ones and tags.
func (m *model) labels(hash string) string {
	refs := m.byHash[hash]
	var s string
	if m.head.Detached && m.head.Hash == hash {
		s += headStyle.Render("HEAD") + " "
	}
	for _, kind := range []RefKind{refLocal, refRemote, refTag} {
		for _, r := range refs {
			if r.Kind != kind {
				continue
			}
			switch {
			case r.Head:
				s = headStyle.Render("["+r.Name+"]") + " " + s
			case kind == refLocal:
				s += localStyle.Render("["+r.Name+"]") + " "
			case kind == refRemote:
				s += remoteStyle.Render("["+r.Name+"]") + " "
			default:
				s += tagStyle.Render("<"+r.Name+">") + " "
			}
		}
	}
	return s
}

// shortDate is IDEA-like: the time for today, "Yesterday", the day and month this year, else
// the full date.
func shortDate(t, now time.Time) string {
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return "Today " + t.Format("15:04")
	case t.Format("2006-01-02") == now.AddDate(0, 0, -1).Format("2006-01-02"):
		return "Yesterday " + t.Format("15:04")
	case y1 == y2:
		return t.Format("Jan 2 15:04")
	}
	return t.Format("2006-01-02")
}

func (m *model) statusLine() string {
	left := " " + titleStyle.Foreground(accent).Render("tgit") + " " + filepath.Base(m.root)
	switch {
	case m.head.Branch != "":
		left += dimStyle.Render(" on ") + headStyle.Render(m.head.Branch)
	case m.head.Detached:
		left += dimStyle.Render(" at ") + headStyle.Render(shortHash(m.head.Hash))
	}
	if m.log.cursor < len(m.log.commits) {
		c := m.log.commits[m.log.cursor]
		left += "  " + hashStyle.Render(shortHash(c.Hash))
	}
	right := dimStyle.Render("tab switch · ←→ open/close · r refresh · ? help · q quit ")
	if m.err != "" {
		right = errStyle.Render(m.err) + " "
	}
	if upd := m.upd.StatusView(); upd != "" {
		if m.upd.Asking() {
			right = upd + " "
		} else {
			right = upd + " " + right
		}
	}
	gap := m.width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return fit(left+" "+right, m.width)
	}
	return left + strings.Repeat(" ", gap) + right
}

var helpKeys = [][2]string{
	{"tab", "switch between the branches and the log"},
	{"↑ ↓  k j", "move; in the tree the log follows the selected branch"},
	{"pgup pgdn", "move by a page"},
	{"home end  g G", "go to the top / bottom"},
	{"← →  h l", "close / open a folder; → or enter from a branch goes to its log"},
	{"enter space", "open / close a folder"},
	{"r", "reload branches and the log"},
	{"u", "update to a newer release, when the status line shows one"},
	{"?", "this help"},
	{"q  ctrl+c", "quit"},
}

func (m *model) helpView() string {
	var b strings.Builder
	b.WriteString(strings.Join(logoLines(cornerLogo), "\n") + "\n\n")
	b.WriteString(dimStyle.Render("tgit "+version+" · a git client in your terminal") + "\n\n")
	for _, k := range helpKeys {
		b.WriteString(fmt.Sprintf("  %s  %s\n", titleStyle.Foreground(accent).Render(fmt.Sprintf("%-14s", k[0])), k[1]))
	}
	b.WriteString("\n" + dimStyle.Render("Selecting a branch shows its log; it doesn't check it out.") + "\n")
	b.WriteString(dimStyle.Render("Mouse: click selects, click again opens/closes a folder, the wheel moves.") + "\n\n")
	b.WriteString(dimStyle.Render(projectURL("tgit")) + "\n")
	b.WriteString(dimStyle.Render("any key closes this help"))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, b.String())
}

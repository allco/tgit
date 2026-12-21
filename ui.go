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
	accent           = lipgloss.Color("208")
	dimStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	borderStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	focusBorderStyle = lipgloss.NewStyle().Foreground(accent)
	titleStyle       = lipgloss.NewStyle().Bold(true)
	cursorMark       = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Render("▌")
	cursorDim        = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render("▌")
	selStyle         = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("229"))
	headStyle        = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("40"))
	localStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("40"))
	remoteStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("141"))
	tagStyle         = lipgloss.NewStyle().Foreground(lipgloss.Color("220"))
	folderStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("75"))
	aheadStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("40"))
	behindStyle      = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	hashStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
)

type focusPane int

const (
	focusBranches focusPane = iota
	focusLog
	focusDetails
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

type clearFlashMsg struct{ text string }

const flashFor = 4 * time.Second

type detailsWantMsg struct{ gen int }

type detailsMsg struct {
	hash string
	d    *Details
	err  error
}

// detState is the details side: the commit it shows (or is about to), and its scroll.
type detState struct {
	want    string // the selected commit
	gen     int    // bumped when want changes, for the debounce
	d       *Details
	err     error
	loading bool
	offset  int
	lines   int // lines in the last render, to clamp the scroll
}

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
	cursor   int // a row of the log as shown (filtered or not)
	offset   int
	keepHash string   // after a reload, put the cursor back on this commit
	match    *matcher // the filter; nil for none
	view     []int    // with a filter: the indexes in commits of the matching ones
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
	splashFor     time.Duration // the least time the splash stays up
	refsLoaded    bool

	refs   []Ref
	head   Head
	byHash map[string][]*Ref
	tree   *branchTree
	log    logState
	selGen int
	det    detState
	cache  map[string]*Details // details already loaded, by hash; cleared on reload
	focus  focusPane
	bwSet  int // branches width chosen by the user, 0 = automatic
	dwSet  int // details width (when on the right) chosen by the user, 0 = automatic
	lhSet  int // log height (when the details are under it) chosen by the user, 0 = automatic
	drag   int // border being dragged with the mouse: 0 none, 1 branches|log, 2 log|details, 3 log/details (horizontal)
	help   bool
	err    string // the last error, shown in the status line
	flash  string // a short note in the status line ("mouse off"), cleared after a while

	treeF, logF filterBox // the filters of the tree and the log

	spinner spinner.Model
	upd     *updater
}

func newModel(dir string) *model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(accent)
	return &model{
		dir:       dir,
		splash:    true,
		splashFor: splashMin,
		tree:      newBranchTree(),
		spinner:   sp,
		upd:       newUpdater("tgit", version, true),
		focus:     focusBranches,
		cache:     map[string]*Details{},
	}
}

func (m *model) Init() tea.Cmd {
	dir := m.dir
	splash := splashCmd(m.splashFor)
	if m.splashFor <= 0 {
		m.splashMinDone, splash = true, nil
	}
	return tea.Batch(m.spinner.Tick, splash, m.upd.Init(),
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
	m.log = logState{rev: rev, gen: gen, match: m.log.match}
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
	if c := m.log.current(); c != nil {
		keep = c.Hash
	}
	m.err = ""
	m.cache = map[string]*Details{}
	m.det = detState{gen: m.det.gen + 1}
	cmd := m.showRev(m.log.rev)
	m.log.keepHash = keep
	return tea.Batch(m.refsCmd(), cmd)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := m.update(msg)
	if _, tick := msg.(spinner.TickMsg); tick {
		return m, cmd
	}
	if _, size := msg.(tea.WindowSizeMsg); size {
		// The terminal reflows what it had drawn when it is resized, and the renderer only
		// redraws the lines that changed, so old borders stay behind at the right edge.
		cmd = tea.Batch(cmd, tea.ClearScreen)
	}
	return m, tea.Batch(cmd, m.syncDetails())
}

// syncDetails starts loading the details when the selected commit changed: at once from the
// cache, else after the same short pause as the tree, so scrolling the log stays quick.
func (m *model) syncDetails() tea.Cmd {
	hash := ""
	if c := m.log.current(); c != nil {
		hash = c.Hash
	}
	if hash == m.det.want {
		return nil
	}
	m.det = detState{want: hash, gen: m.det.gen + 1}
	if hash == "" {
		return nil
	}
	if d, ok := m.cache[hash]; ok {
		m.det.d = d
		return nil
	}
	m.det.loading = true
	gen := m.det.gen
	return tea.Tick(selectDelay, func(time.Time) tea.Msg { return detailsWantMsg{gen} })
}

func (m *model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if ok, cmd := m.upd.Update(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case detailsWantMsg:
		if msg.gen == m.det.gen && m.det.want != "" {
			root, hash := m.root, m.det.want
			return m, func() tea.Msg {
				d, err := loadDetails(root, hash)
				return detailsMsg{hash, d, err}
			}
		}
	case detailsMsg:
		if msg.err == nil {
			m.cache[msg.hash] = msg.d
		}
		if msg.hash == m.det.want {
			m.det.d, m.det.err, m.det.loading = msg.d, msg.err, false
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd
	case splashDoneMsg:
		m.splashMinDone = true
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
	case clearFlashMsg:
		if m.flash == msg.text {
			m.flash = ""
		}
	case tea.KeyMsg:
		if f := m.editing(); f != nil && !m.upd.Asking() && (msg.Paste || msg.Type == tea.KeyRunes) {
			f.text += strings.ReplaceAll(string(msg.Runes), "\n", " ")
			return m, m.filterChanged()
		}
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
	from := len(l.commits)
	for _, c := range msg.commits {
		row, _ := l.g.add(c)
		l.commits = append(l.commits, c)
		l.rows = append(l.rows, row)
	}
	l.appendView(from)
	l.done = len(msg.commits) < pageSize
	if l.keepHash != "" {
		for i := 0; i < l.n(); i++ {
			if l.commits[l.at(i)].Hash == l.keepHash {
				l.cursor, l.keepHash = i, ""
				break
			}
		}
		if l.keepHash != "" && !l.done && len(l.commits) < 5*pageSize {
			return m.loadPage() // keep looking for it a little further
		}
		l.keepHash = ""
	}
	l.cursor = clamp(l.cursor, 0, l.n()-1)
	return m.needMore()
}

// needMore loads the next page when the log cursor is close to the end of what is loaded, and
// keeps loading while a filter searches (up to filterLimit commits).
func (m *model) needMore() tea.Cmd {
	l := &m.log
	if l.cursor >= l.n()-loadAhead || (l.match != nil && len(l.commits) < filterLimit) {
		return m.loadPage()
	}
	return nil
}

// editing is the filter that has the keyboard, or nil.
func (m *model) editing() *filterBox {
	switch {
	case m.treeF.editing:
		return &m.treeF
	case m.logF.editing:
		return &m.logF
	}
	return nil
}

// filterChanged applies the filters' texts to the tree and the log.
func (m *model) filterChanged() tea.Cmd {
	var cmds []tea.Cmd
	if mt := newMatcher(m.treeF.text); !sameMatcher(mt, m.tree.match) {
		before := m.tree.rev()
		m.tree.setFilter(mt)
		if m.tree.rev() != before {
			cmds = append(cmds, m.treeMoved())
		}
	}
	if mt := newMatcher(m.logF.text); !sameMatcher(mt, m.log.match) {
		m.log.setMatch(mt)
		cmds = append(cmds, m.needMore())
	}
	return tea.Batch(cmds...)
}

func sameMatcher(a, b *matcher) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.re.String() == b.re.String()
}

func (m *model) setFlash(s string) tea.Cmd {
	m.flash = s
	return tea.Tick(flashFor, func(time.Time) tea.Msg { return clearFlashMsg{s} })
}

// toggleMouse gives the mouse to the terminal, so text can be selected, or takes it back.
func (m *model) toggleMouse() tea.Cmd {
	m.noMouse = !m.noMouse
	if m.noMouse {
		return tea.Batch(tea.DisableMouse, m.setFlash("mouse off: select text with it, m or esc to turn back on"))
	}
	return tea.Batch(tea.EnableMouseCellMotion, m.setFlash("mouse on"))
}

// filterKey handles a key while a filter box has the keyboard.
func (m *model) filterKey(f *filterBox, k string) tea.Cmd {
	switch k {
	case "ctrl+c":
		return tea.Quit
	case "enter":
		f.editing = false
		return nil
	case "esc":
		f.text, f.editing = "", false
		return m.filterChanged()
	case "tab", "shift+tab":
		f.editing = false
		return m.key(k)
	case "up", "down", "pgup", "pgdown":
		if f == &m.treeF {
			return m.treeKey(k)
		}
		return m.logKey(k)
	}
	if changed, _ := f.edit(k); changed {
		return m.filterChanged()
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
	// A filter box takes the letters, u too, unless the updater is asking a question.
	if f := m.editing(); f != nil && !m.upd.Asking() && !m.splash && !m.help {
		return m.filterKey(f, k)
	}
	if ok, cmd := m.upd.Key(k); ok {
		return cmd
	}
	if m.splash {
		if k == "q" || k == "ctrl+c" {
			return tea.Quit
		}
		return nil // the splash ends by itself, when loading is done and splashMin has passed
	}
	if m.help {
		switch k {
		case "ctrl+c":
			return tea.Quit
		case "m": // the mouse toggle works here too, to select the link
			return m.toggleMouse()
		}
		m.help = false
		return nil
	}
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "m":
		return m.toggleMouse()
	case "`", "/":
		switch m.focus {
		case focusBranches:
			m.treeF.editing = true
		case focusLog:
			m.logF.editing = true
		}
		return nil
	case "esc":
		switch {
		case m.noMouse:
			return m.toggleMouse()
		case m.focus == focusBranches && m.treeF.text != "":
			m.treeF.text = ""
			return m.filterChanged()
		case m.focus == focusLog && m.logF.text != "":
			m.logF.text = ""
			return m.filterChanged()
		}
	case "?":
		m.help = true
		return nil
	case "tab":
		m.focus = (m.focus + 1) % 3
		return nil
	case "shift+tab":
		m.focus = (m.focus + 2) % 3
		return nil
	case "r":
		return m.reload()
	case "<":
		m.resizeFocused(-resizeStep)
		return nil
	case ">":
		m.resizeFocused(resizeStep)
		return nil
	case "=":
		m.bwSet, m.dwSet, m.lhSet = 0, 0, 0
		return nil
	}
	switch m.focus {
	case focusBranches:
		return m.treeKey(k)
	case focusDetails:
		return m.detailsKey(k)
	}
	return m.logKey(k)
}

func (m *model) detailsKey(k string) tea.Cmd {
	d := &m.det
	page := max(m.layout().detH-1, 1)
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
		d.offset = d.lines
	case "left", "h", "esc":
		m.focus = focusLog
	}
	d.offset = clamp(d.offset, 0, max(d.lines-m.layout().detH, 0))
	return nil
}

func (m *model) treeKey(k string) tea.Cmd {
	t := m.tree
	before := t.cursor
	page := max(m.layout().h-1-boxRows(&m.treeF), 1)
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
	page := max(m.layout().logH-1-boxRows(&m.logF), 1)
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
		l.cursor = l.n() - 1
	case "left", "h", "esc":
		m.focus = focusBranches
	case "right", "l", "enter":
		m.focus = focusDetails
	}
	l.cursor = clamp(l.cursor, 0, l.n()-1)
	return m.needMore()
}

// boxRows is 1 when the filter box shows above a list, else 0.
func boxRows(f *filterBox) int {
	if f.shown() {
		return 1
	}
	return 0
}

// ---- mouse ----

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	if m.splash || m.help || m.fatal != nil {
		return nil
	}
	ly := m.layout()
	if m.dragBorder(msg, ly) {
		return nil
	}
	pane, row := ly.at(msg.X, msg.Y)
	if pane < 0 {
		return nil
	}
	switch {
	case msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown:
		d := wheelLines
		if msg.Button == tea.MouseButtonWheelUp {
			d = -d
		}
		switch pane {
		case focusBranches:
			before := m.tree.cursor
			m.tree.move(d)
			if m.tree.cursor != before {
				return m.treeMoved()
			}
		case focusLog:
			m.log.cursor = clamp(m.log.cursor+d, 0, m.log.n()-1)
			return m.needMore()
		case focusDetails:
			m.det.offset = clamp(m.det.offset+d, 0, max(m.det.lines-ly.detH, 0))
		}
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		if pane != m.focus {
			m.treeF.editing, m.logF.editing = false, false
		}
		m.focus = pane
		switch pane {
		case focusBranches:
			row -= boxRows(&m.treeF)
		case focusLog:
			row -= boxRows(&m.logF)
		}
		if row < 0 {
			return nil
		}
		switch pane {
		case focusBranches:
			if i := m.tree.offset + row; i < len(m.tree.rows) {
				if i == m.tree.cursor {
					m.tree.toggle()
					return nil
				}
				m.tree.cursor = i
				return m.treeMoved()
			}
		case focusLog:
			if i := m.log.offset + row; i < m.log.n() {
				m.log.cursor = i
				return m.needMore()
			}
		}
	}
	return nil
}

// ---- layout ----

// layout is where the three sides of the frame are. The tree is on the left. On a wide terminal
// the details are a third column on the right, as in IDEA; otherwise they are under the log.
//
//	╭─ Branches ─┬─ Log ──────┬─ Details ─╮      ╭─ Branches ─┬─ Log ──────╮
//	│            │            │           │      │            │            │
//	╰────────────┴────────────┴───────────╯      │            ├─ Details ──┤
//	                                             │            │            │
//	                                             ╰────────────┴────────────╯
type layout struct {
	h          int  // rows inside the frame
	lw, rw, dw int  // inner widths: tree, log, details
	side       bool // details on the right, else under the log
	logH, detH int  // rows of the log and of the details
}

const sideDetailsWidth = 130 // from this width on, the details are a column

func (m *model) layout() layout {
	ly := layout{h: max(m.height-3, 1)}
	bw := m.branchWidth()
	side := m.width >= sideDetailsWidth
	if m.bwSet > 0 && m.width >= minWidth {
		// the chosen width, kept so that the log (and the details) stay usable
		var room int
		if side {
			room = m.width - minLogW - minDetailsW - 3
		} else {
			room = m.width - minLogUnder - 2
		}
		bw = clamp(m.bwSet, minBranchW+1, max(room, minBranchW+1))
	}
	ly.lw = bw - 1
	if side {
		ly.side = true
		ly.dw = clamp((m.width-bw)*2/5, 36, 70)
		if m.bwSet > 0 || m.dwSet > 0 {
			if m.dwSet > 0 {
				ly.dw = m.dwSet
			}
			ly.dw = clamp(ly.dw, minDetailsW, max(m.width-bw-minLogW-3, minDetailsW))
		}
		ly.rw = m.width - bw - ly.dw - 3
		ly.logH, ly.detH = ly.h, ly.h
		return ly
	}
	ly.rw = m.width - bw - 2
	ly.dw = ly.rw
	ly.logH = max(ly.h*11/20, 1)
	if m.lhSet > 0 && ly.h >= minLogH+minDetH+1 {
		ly.logH = clamp(m.lhSet, minLogH, ly.h-1-minDetH)
	}
	ly.detH = max(ly.h-ly.logH-1, 0)
	return ly
}

// at says which side a screen cell is on, and the row inside it (-1 on a border); -1 for none.
func (ly layout) at(x, y int) (focusPane, int) {
	row := y - 1
	if row < 0 || row >= ly.h {
		return -1, -1
	}
	if x <= ly.lw {
		return focusBranches, row
	}
	if ly.side {
		if x <= ly.lw+1+ly.rw {
			return focusLog, row
		}
		return focusDetails, row
	}
	switch {
	case row < ly.logH:
		return focusLog, row
	case row == ly.logH:
		return focusDetails, -1
	}
	return focusDetails, row - ly.logH - 1
}

// ---- resizing ----

const (
	resizeStep  = 2
	minBranchW  = 16 // inner width of the branches
	minDetailsW = 24 // inner width of the details, when on the right
	minLogW     = 40 // inner width of the log, when the details are on the right
	minLogUnder = 30 // the same, when the details are under it
	minLogH     = 5  // rows of the log, when the details are under it
	minDetH     = 4  // rows of the details, when they are under the log
)

// resizeFocused grows (d>0) or shrinks the focused side: the branches or the details by d columns;
// the log by taking from the details (on the right) or from the branches. With the details under the
// log, the log and the details change the height of the split instead: d rows.
func (m *model) resizeFocused(d int) {
	ly := m.layout()
	switch {
	case m.focus == focusLog && !ly.side:
		m.lhSet = ly.logH + d
	case m.focus == focusDetails && !ly.side:
		m.lhSet = ly.logH - d
	case m.focus == focusBranches:
		m.bwSet = ly.lw + 1 + d
	case m.focus == focusDetails && ly.side:
		m.dwSet = ly.dw + d
	case m.focus == focusLog && ly.side:
		m.dwSet = ly.dw - d
	}
}

// dragBorder moves a pane border with the left button. It says whether it used the event.
func (m *model) dragBorder(msg tea.MouseMsg, ly layout) bool {
	if msg.Button != tea.MouseButtonLeft {
		if msg.Action == tea.MouseActionRelease {
			m.drag = 0
		}
		return false
	}
	switch msg.Action {
	case tea.MouseActionPress:
		m.drag = 0
		if msg.Y < 1 || msg.Y > ly.h {
			return false
		}
		switch {
		case msg.X == ly.lw+1:
			m.drag = 1
		case ly.side && msg.X == ly.lw+2+ly.rw:
			m.drag = 2
		case !ly.side && msg.X > ly.lw+1 && msg.X < m.width-1 && msg.Y-1 == ly.logH:
			m.drag = 3
		}
		return m.drag != 0
	case tea.MouseActionMotion:
		switch m.drag {
		case 1:
			m.bwSet = msg.X
		case 2:
			m.dwSet = m.width - 2 - msg.X
		case 3:
			m.lhSet = max(msg.Y-1, 1)
		}
		return m.drag != 0
	case tea.MouseActionRelease:
		was := m.drag != 0
		m.drag = 0
		return was
	}
	return false
}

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
	return m.frame(m.layout()) + "\n" + m.statusLine()
}

// frame draws the tree, the log and the details in one border with shared dividers, as IDEA
// and Android Studio do: the tree drives the log beside it, and the log drives the details.
// The focused side's border (with the dividers and corners it shares) and title are in the
// accent color.
func (m *model) frame(ly layout) string {
	tree := m.treeLines(ly.lw, ly.h)
	logs := m.logLines(ly.rw, ly.logH)
	det := m.detailsLines(ly.dw, ly.detH)
	const b, l, d = focusBranches, focusLog, focusDetails
	// br draws border characters, highlighted when one of the sides they belong to is focused.
	br := func(s string, sides ...focusPane) string {
		for _, p := range sides {
			if p == m.focus {
				return focusBorderStyle.Render(s)
			}
		}
		return borderStyle.Render(s)
	}
	title := func(t string, w int, side focusPane, sides ...focusPane) string {
		t = ansi.Truncate(" "+t+" ", max(w-2, 0), "…")
		ts := titleStyle
		if m.focus == side {
			ts = ts.Foreground(accent)
		}
		return br("─", sides...) + ts.Render(t) + br(strings.Repeat("─", max(w-1-lipgloss.Width(t), 0)), sides...)
	}
	at := func(lines []string, i int) string {
		if i >= 0 && i < len(lines) {
			return lines[i]
		}
		return ""
	}
	var sb strings.Builder
	sb.WriteString(br("╭", b) + title("Branches", ly.lw, b, b) + br("┬", b, l) + title(m.logTitle(), ly.rw, l, l))
	if ly.side {
		sb.WriteString(br("┬", l, d) + title(m.detailsTitle(), ly.dw, d, d) + br("╮", d))
	} else {
		sb.WriteString(br("╮", l))
	}
	sb.WriteString("\n")
	for i := 0; i < ly.h; i++ {
		sb.WriteString(br("│", b) + fit(at(tree, i), ly.lw))
		switch {
		case ly.side:
			sb.WriteString(br("│", b, l) + fit(at(logs, i), ly.rw) + br("│", l, d) + fit(at(det, i), ly.dw) + br("│", d))
		case i < ly.logH:
			sb.WriteString(br("│", b, l) + fit(at(logs, i), ly.rw) + br("│", l))
		case i == ly.logH:
			sb.WriteString(br("├", b, l, d) + title(m.detailsTitle(), ly.rw, d, l, d) + br("┤", l, d))
		default:
			sb.WriteString(br("│", b, d) + fit(at(det, i-ly.logH-1), ly.rw) + br("│", d))
		}
		sb.WriteString("\n")
	}
	last := l // the side along the bottom, right of the tree
	if !ly.side {
		last = d
	}
	sb.WriteString(br("╰"+strings.Repeat("─", ly.lw), b) + br("┴", b, last) + br(strings.Repeat("─", ly.rw), last))
	if ly.side {
		sb.WriteString(br("┴", l, d) + br(strings.Repeat("─", ly.dw), d))
	}
	sb.WriteString(br("╯", last, d))
	return sb.String()
}

func (m *model) detailsTitle() string {
	if m.det.d != nil {
		return "Commit " + shortHash(m.det.d.Hash)
	}
	return "Details"
}

// detailsLines is the visible part of the details side, scrolled by det.offset.
func (m *model) detailsLines(w, h int) []string {
	d := &m.det
	var all []string
	switch {
	case d.err != nil:
		all = []string{errStyle.Render(" " + d.err.Error())}
	case d.d != nil:
		all = detailLines(d.d, w)
	case d.loading:
		all = []string{" " + m.spinner.View() + dimStyle.Render("loading…")}
	case d.want == "":
		all = []string{dimStyle.Render(" no commit selected")}
	}
	d.lines = len(all)
	d.offset = clamp(d.offset, 0, max(len(all)-h, 0))
	return all[d.offset:min(d.offset+h, len(all))]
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
	var lines []string
	if m.treeF.shown() {
		info := "enter keep · esc clear"
		if !m.treeF.editing {
			info = fmt.Sprintf("%d match", t.matches())
			if t.matches() != 1 {
				info += "es"
			}
		}
		lines = append(lines, m.treeF.render(w, info))
		h--
	}
	t.offset = scrollTo(t.offset, t.cursor, h, len(t.rows))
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
			label = "  " + refLabel(n, t.match, i == t.cursor)
		}
		lines = append(lines, mark+indent+label)
	}
	return lines
}

// refLabel is a branch or tag in the tree: the checked-out branch is green with a dot, the
// selected one bold, and what the filter matched highlighted.
func refLabel(n *node, mt *matcher, selected bool) string {
	r := n.ref
	spans := shiftSpans(mt.spans(r.Name), len(r.Name)-len(n.label))
	base := lipgloss.NewStyle()
	switch {
	case r.Head:
		return headStyle.Render("● ") + highlight(n.label, spans, headStyle) + trackInfo(r)
	case selected:
		base = selStyle
	case r.Kind == refTag:
		base = tagStyle
	}
	return highlight(n.label, spans, base) + trackInfo(r)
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
	l := &m.log
	more := ""
	if !l.done {
		more = "+"
	}
	if l.match != nil {
		s := fmt.Sprintf("Log: %s · %d of %d%s", rev, len(l.view), len(l.commits), more)
		if l.loading {
			s += " · searching…"
		}
		return s
	}
	return fmt.Sprintf("Log: %s · %d%s commits", rev, len(l.commits), more)
}

func (m *model) logLines(w, h int) []string {
	l := &m.log
	var box []string
	if m.logF.shown() {
		info := "enter keep · esc clear"
		if !m.logF.editing {
			info = fmt.Sprintf("%d of %d", len(l.view), len(l.commits))
		}
		box = []string{m.logF.render(w, info)}
		h--
	}
	lines := m.logRows(w, h)
	return append(box, lines...)
}

func (m *model) logRows(w, h int) []string {
	l := &m.log
	switch {
	case l.err != nil:
		return []string{errStyle.Render(" " + l.err.Error())}
	case len(l.commits) == 0 && l.loading:
		return []string{" " + m.spinner.View() + dimStyle.Render("loading…")}
	case len(l.commits) == 0:
		return []string{dimStyle.Render(" no commits yet")}
	case l.n() == 0 && l.loading:
		return []string{" " + m.spinner.View() + dimStyle.Render("searching…")}
	case l.n() == 0:
		return []string{dimStyle.Render(" no matching commits")}
	}
	l.offset = scrollTo(l.offset, l.cursor, h, l.n())
	end := min(l.offset+h, l.n())

	// Columns: margin, graph, subject (with ref labels), author, date. Narrow panes drop the
	// author first, then the date. Filtered rows aren't next to each other in history, so the
	// graph shrinks to each commit's dot in its lane color, as in IDEA.
	gw := 2
	if l.match == nil {
		gw = 0
		for i := l.offset; i < end; i++ {
			gw = max(gw, len(l.rows[i]))
		}
		gw = min(gw+1, max(w/3, 4))
	}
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
		ci := l.at(i)
		c := l.commits[ci]
		sel := i == l.cursor
		mark := " "
		if sel {
			mark = cursorDim
			if m.focus == focusLog {
				mark = cursorMark
			}
		}
		base := lipgloss.NewStyle()
		if sel {
			base = selStyle
		}
		subj := highlight(c.Subject, l.match.spans(c.Subject), base)
		graph := l.rows[ci].render(gw)
		if l.match != nil {
			graph = l.rows[ci].dot().render(gw)
		}
		line := mark + graph + fit(m.labels(c.Hash)+subj, subjW)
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
	if c := m.log.current(); c != nil {
		left += "  " + hashStyle.Render(shortHash(c.Hash))
	}
	hints := "tab next side · ` filter · r refresh · ? help · q quit "
	if m.editing() != nil {
		hints = "type to filter · ↑↓ move · enter keep · esc clear "
	}
	if m.noMouse {
		hints = "mouse off · " + hints
	}
	right := dimStyle.Render(hints)
	switch {
	case m.err != "":
		right = errStyle.Render(m.err) + " "
	case m.flash != "":
		right = lipgloss.NewStyle().Foreground(accent).Render(m.flash) + " "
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
	{"tab shift+tab", "next / previous side: branches, log, details"},
	{"↑ ↓  k j", "move; the log follows the tree, the details follow the log"},
	{"pgup pgdn", "move by a page"},
	{"home end  g G", "go to the top / bottom"},
	{"← →  h l", "close / open a folder; → goes to the log, then to the details; ← back"},
	{"enter space", "open / close a folder"},
	{"` /", "filter the tree or the log; a space matches anything"},
	{"esc", "clear the filter (in the box, or on a filtered list)"},
	{"m", "mouse off / on: off lets the terminal select text"},
	{"< >  =", "shrink / grow the focused side (the border can be dragged); = resets the sizes"},
	{"r", "reload branches and the log"},
	{"u", "update to a newer release, when the status line shows one"},
	{"?", "this help"},
	{"q  ctrl+c", "quit"},
}

// helpView is the help: the small logo and the version centred over a two-column list of
// keys, all as one left-aligned block in the middle of the screen.
func (m *model) helpView() string {
	keyW := 0
	for _, k := range helpKeys {
		keyW = max(keyW, lipgloss.Width(k[0]))
	}
	keyStyle := titleStyle.Foreground(accent)
	var body []string
	for _, k := range helpKeys {
		body = append(body, keyStyle.Render(fit(k[0], keyW))+"  "+k[1])
	}
	body = append(body, "",
		dimStyle.Render("Selecting a branch shows its log; it doesn't check it out."),
		dimStyle.Render("Mouse: a click selects (again: opens/closes a folder), the wheel moves."),
		dimStyle.Render("In the filter box: type, ↑ ↓ move the list, enter keeps the filter."),
		"",
		dimStyle.Render(projectURL("tgit")),
		dimStyle.Render("any key closes this help"))
	w := 0
	for _, l := range body {
		w = max(w, lipgloss.Width(l))
	}
	head := append(logoLines(cornerLogo), "", dimStyle.Render("tgit "+version+" · a git client in your terminal"), "")
	var lines []string
	for _, l := range head {
		lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, l))
	}
	for _, l := range body {
		lines = append(lines, fit(l, w))
	}
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, strings.Join(lines, "\n"))
}

package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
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
	focusFiles
	focusDiff
)

const numFocus = 4 // the sides tab goes through

// ---- messages ----

type repoMsg struct {
	root string
	err  error
}

type refsMsg struct {
	refs   []Ref
	head   Head
	status *Status  // the uncommitted changes; nil when there are none, or git status failed
	snap   snapshot // taken before the refs were read, the base of the periodic check
	err    error
}

// statusMsg is a fresh status of the work tree, after the terminal got the focus back.
type statusMsg struct{ status *Status }

type logMsg struct {
	gen     int
	skip    int
	commits []Commit
	err     error
	replace int // not 0: these are the first commits of a quiet reload that asked for this many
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
	rev       string // what is shown: a full ref name or HEAD
	gen       int    // bumped when rev changes, so pages of an older rev are dropped
	commits   []Commit
	rows      []graphRow
	g         graph
	loading   bool
	done      bool // every commit is loaded
	err       error
	cursor    int // a row of the log as shown (filtered or not)
	offset    int
	fromWip   bool     // the quiet reload started with the cursor on the uncommitted changes
	replacing bool     // a quiet reload is loading: its commits take the place of these
	keepHash  string   // after a reload, put the cursor back on this commit
	match     *matcher // the filter; nil for none
	wip       *Status  // the uncommitted changes, shown as the first row; nil when not shown
	view      []int    // with a filter: the indexes in commits of the matching ones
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

	refs     []Ref
	head     Head
	status   *Status // the uncommitted changes (nil when none)
	sync     syncState
	statRv   int // bumped when the status changes
	byHash   map[string][]*Ref
	tree     *branchTree
	log      logState
	selGen   int
	det      detState
	files    *fileTree
	filesD   *Details // the details the files tree was built from
	diff     diffState
	dcache   map[string]*diffResult // diffs already loaded, by request; cleared on reload
	zoom     bool                   // the diff fills the screen
	diffFull bool                   // the diff shows the whole file, not only the changes
	rend     diffRenderer           // delta, or what TGIT_DIFF names; none when the built-in diff is all there is
	rendOn   bool                   // the Diff pane uses it (x switches it off for the session)
	cache    map[string]*Details    // details already loaded, by hash; cleared on reload
	focus    focusPane
	bwSet    int // branches width chosen by the user, 0 = automatic
	dwSet    int // width of the commit side (when on the right) chosen by the user, 0 = automatic
	lhSet    int // log height (when the commit side is under it) chosen by the user, 0 = automatic
	ihSet    int // height of the info part of the commit side chosen by the user, 0 = automatic
	drag     int // border being dragged with the mouse: 0 none, 1 branches|log, 2 log|commit, 3 log/commit (horizontal), 4 info/files
	help     bool
	err      string // the last error, shown in the status line
	flash    string // a short note in the status line ("mouse off"), cleared after a while

	treeF, logF filterBox // the filters of the tree and the log

	spinner spinner.Model
	upd     *updater
}

func newModel(dir string) *model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(accent)
	m := &model{
		dir:       dir,
		splash:    true,
		splashFor: splashMin,
		tree:      newBranchTree(),
		files:     newFileTree(),
		spinner:   sp,
		upd:       newUpdater("tgit", version, true),
		focus:     focusBranches,
		cache:     map[string]*Details{},
		dcache:    map[string]*diffResult{},
	}
	m.rend = envRenderer()
	m.rendOn = m.rend.available()
	return m
}

func (m *model) Init() tea.Cmd {
	dir := m.dir
	splash := splashCmd(m.splashFor)
	if m.splashFor <= 0 {
		m.splashMinDone, splash = true, nil
	}
	return tea.Batch(m.spinner.Tick, splash, m.upd.Init(), m.syncTick(),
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
		snap, _ := takeSnapshot(root)
		refs, head, err := loadRefs(root)
		st, _ := loadStatus(root)
		return refsMsg{refs, head, st, snap, err}
	}
}

// showRev switches the log to rev and loads its first page.
func (m *model) showRev(rev string) tea.Cmd {
	gen := m.log.gen + 1
	m.log = logState{rev: rev, gen: gen, match: m.log.match}
	m.log.wip = m.wipFor(rev)
	return m.loadPage()
}

// wipFor is the uncommitted changes the log of rev shows as its first row: only for HEAD, and
// the checked-out branch, and only when there are some.
func (m *model) wipFor(rev string) *Status {
	if rev == "HEAD" || (m.head.Branch != "" && rev == "refs/heads/"+m.head.Branch) {
		return m.status
	}
	return nil
}

// setStatus takes a new status of the work tree. The selection stays where it was: when the row
// of the uncommitted changes appears or goes, the rows under it move.
func (m *model) setStatus(st *Status) {
	if st != nil && st.empty() {
		st = nil
	}
	if !reflect.DeepEqual(st, m.status) {
		m.statRv++
		for k := range m.dcache { // the diffs of uncommitted files may have changed
			if !strings.HasPrefix(k, "0\x00") {
				delete(m.dcache, k)
			}
		}
		if m.diff.req.wip() {
			m.diff.want = "\x00stale"
		}
	}
	m.status = st
	m.syncWip()
}

// syncWip puts the uncommitted changes in the log, or takes them out, as the log's rev and the
// status say.
func (m *model) syncWip() {
	l := &m.log
	had, wasOn := l.wipRow(), l.onWip()
	l.wip = m.wipFor(l.rev)
	switch has := l.wipRow(); {
	case has && !had:
		l.cursor++
	case had && !has && !wasOn:
		l.cursor--
	case had && !has:
		l.cursor = 0
	}
	l.cursor = clamp(l.cursor, 0, l.n()-1)
}

// loadPage loads the next page of the log, unless one is loading or all is loaded.
func (m *model) loadPage() tea.Cmd {
	l := &m.log
	if l.loading || l.replacing || l.done || l.rev == "" {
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
		return logMsg{gen: gen, skip: skip, commits: commits, err: err}
	}
}

// reload reads the refs again and the log of the selected branch from the start, keeping the
// cursors where they were. A quiet reload (the periodic sync) also keeps the scroll of the log,
// the details and the diff: the log stays on screen until the new one replaces it, and what is
// cached by commit stays, since commits do not change.
func (m *model) reload(quiet bool) tea.Cmd {
	if quiet {
		return tea.Batch(m.refsCmd(), m.replaceLog())
	}
	keep := ""
	if c := m.log.current(); c != nil {
		keep = c.Hash
	}
	m.err = ""
	m.cache = map[string]*Details{}
	m.det = detState{gen: m.det.gen + 1}
	m.dcache = map[string]*diffResult{}
	m.diff = diffState{gen: m.diff.gen + 1, wrap: m.diff.wrap}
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
	cmds := tea.Batch(cmd, m.syncDetails())
	m.syncFiles()
	return m, tea.Batch(cmds, m.syncDiff())
}

// syncFiles rebuilds the files tree when the details it shows changed.
func (m *model) syncFiles() {
	if m.det.d == m.filesD {
		return
	}
	m.filesD = m.det.d
	if m.filesD == nil {
		m.files.set(nil)
		return
	}
	m.files.set(m.filesD.groups())
}

// syncDetails starts loading the details when the selected commit changed: at once from the
// cache, else after the same short pause as the tree, so scrolling the log stays quick.
func (m *model) syncDetails() tea.Cmd {
	hash := ""
	onWip := m.log.onWip()
	if onWip {
		hash = fmt.Sprintf("wip:%d", m.statRv) // what the work tree is now
	} else if c := m.log.current(); c != nil {
		hash = c.Hash
	}
	if hash == m.det.want {
		return nil
	}
	m.det = detState{want: hash, gen: m.det.gen + 1}
	if hash == "" {
		return nil
	}
	if onWip {
		m.det.d = wipDetails(m.log.wip, m.head)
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
	if cmd, ok := m.diffUpdate(msg); ok {
		return m, cmd
	}
	if cmd, ok := m.syncUpdate(msg); ok {
		return m, cmd
	}
	switch msg := msg.(type) {
	case detailsWantMsg:
		if msg.gen == m.det.gen && m.det.want != "" && m.det.d == nil {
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
		if !msg.snap.empty() {
			m.sync.snap = msg.snap
		}
		m.setStatus(msg.status)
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
	case statusMsg:
		m.setStatus(msg.status)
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
	if msg.replace > 0 {
		return m.gotReplacement(msg)
	}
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
			if ci := l.at(i); ci >= 0 && l.commits[ci].Hash == l.keepHash {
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

// goHead selects what is checked out, the branch or the detached commit, in the tree, shows its
// log, and puts the cursor on the top row: the uncommitted changes when there are some, else the
// newest commit. Filters would hide rows, so they are cleared.
func (m *model) goHead() tea.Cmd {
	var cmds []tea.Cmd
	if m.treeF.text != "" || m.logF.text != "" {
		m.treeF, m.logF = filterBox{}, filterBox{}
		cmds = append(cmds, m.filterChanged())
	}
	path := "head"
	if m.head.Branch != "" {
		path = "ref:refs/heads/" + m.head.Branch
	}
	if !m.tree.moveTo(path) {
		m.tree.moveTo("head")
	}
	m.selGen++ // a pending move of the tree is outdated
	if rev := m.tree.rev(); rev != "" && rev != m.log.rev {
		cmds = append(cmds, m.showRev(rev))
	}
	m.log.cursor, m.log.offset = 0, 0
	cmds = append(cmds, m.needMore())
	return tea.Batch(cmds...)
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
	cmd := m.handleKey(k)
	if m.focus != focusDiff {
		m.zoom = false
	}
	return cmd
}

func (m *model) handleKey(k string) tea.Cmd {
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
	case "x":
		if m.focus != focusDiff { // in the diff the key is handled with the others
			return m.toggleRenderer(max(m.layout().diffW, m.width-2))
		}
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
		m.focus = (m.focus + 1) % numFocus
		return nil
	case "shift+tab":
		m.focus = (m.focus + numFocus - 1) % numFocus
		return nil
	case "r":
		return m.reload(false)
	case "<":
		m.resizeFocused(-resizeStep)
		return nil
	case ">":
		m.resizeFocused(resizeStep)
		return nil
	case "=":
		m.bwSet, m.dwSet, m.lhSet, m.ihSet = 0, 0, 0, 0
		return nil
	case "H":
		return m.goHead()
	case "z":
		m.zoom = !m.zoom
		if m.zoom {
			m.focus = focusDiff
		}
		return nil
	case "+", "-":
		if m.focus == focusFiles {
			d := resizeStep
			if k == "-" {
				d = -d
			}
			m.ihSet = m.layout().infoH - d // + grows the files, at the cost of the info
		}
		return nil
	}
	switch m.focus {
	case focusBranches:
		return m.treeKey(k)
	case focusFiles:
		return m.filesKey(k)
	case focusDiff:
		return m.diffKey(k)
	}
	return m.logKey(k)
}

func (m *model) filesKey(k string) tea.Cmd {
	t := m.files
	page := max(m.layout().filesH-1, 1)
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
		if !t.left() {
			m.focus = focusLog
		}
	case "right", "l", "enter", " ":
		if t.currentFile() != nil {
			m.focus = focusDiff
		} else if k == "right" || k == "l" {
			t.right()
		} else {
			t.toggle()
		}
	case "esc":
		m.focus = focusLog
	case "n":
		t.step(1)
	case "p":
		t.step(-1)
	}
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
		m.focus = focusFiles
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
	p, row := ly.hit(msg.X, msg.Y)
	if p == nil {
		return nil
	}
	pane := p.focus
	switch {
	case msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown:
		d := wheelLines
		if msg.Button == tea.MouseButtonWheelUp {
			d = -d
		}
		switch {
		case p.id == paneInfo:
			m.det.offset = clamp(m.det.offset+d, 0, max(m.det.lines-p.h, 0))
		case pane == focusBranches:
			before := m.tree.cursor
			m.tree.move(d)
			if m.tree.cursor != before {
				return m.treeMoved()
			}
		case pane == focusLog:
			m.log.cursor = clamp(m.log.cursor+d, 0, m.log.n()-1)
			return m.needMore()
		case pane == focusFiles:
			m.files.move(d)
		case pane == focusDiff:
			m.diff.offset = clamp(m.diff.offset+d, 0, max(m.diff.rows-p.h, 0))
		}
	case msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft:
		if pane != m.focus {
			m.treeF.editing, m.logF.editing = false, false
		}
		m.focus = pane
		if p.id == paneInfo {
			return nil
		}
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
		case focusFiles:
			if i := m.files.offset + row; i < len(m.files.rows) {
				if i == m.files.cursor {
					if m.files.currentFile() != nil {
						m.focus = focusDiff
					}
					m.files.toggle()
					return nil
				}
				m.files.cursor = i
			}
		}
	}
	return nil
}

// ---- layout ----

// paneID names the parts of the frame. The commit side is two panes, the info over the files;
// both belong to the Files focus.
type paneID int

const (
	paneBranches paneID = iota
	paneLog
	paneInfo
	paneFiles
	paneDiff
)

// pane is a rectangle inside the frame: x, y are its first cell, w, h its size, without borders.
type pane struct {
	id         paneID
	x, y, w, h int
	focus      focusPane
}

// layout is where the sides of the frame are. The tree is on the left. On a wide terminal the
// commit side is a third column on the right, as in IDEA; otherwise it is under the log. The
// commit side is the info of the commit over its changed files.
//
//	╭─ Branches ─┬─ Log ──────┬─ Commit ──╮      ╭─ Branches ─┬─ Log ──────╮
//	│            │            │ info      │      │            │            │
//	│            │            ├─ Files ───┤      │            ├─ Commit ───┤
//	│            │            │           │      │            │ info       │
//	╰────────────┴────────────┴───────────╯      │            ├─ Files ────┤
//	                                              │            │            │
//	                                              ╰────────────┴────────────╯
type layout struct {
	h          int  // rows inside the frame
	lw, rw, dw int  // inner widths: tree, log, commit side
	side       bool // the commit side is on the right, else under the log
	logH, detH int  // rows of the log and of what is under it (the diff, or the commit side)
	diffW      int  // the size of the diff pane; 0 when it isn't shown
	diffH      int
	infoH      int // rows of the info, 0 when the commit side is too short to split
	filesH     int // rows of the files
	infoY      int // the first row of the commit side
	commitX    int // its first column
	panes      []pane
}

const sideDetailsWidth = 130 // from this width on, the commit side is a column

func (m *model) layout() layout {
	ly := layout{h: max(m.height-3, 1)}
	ly.side = m.width >= sideDetailsWidth && ly.h >= minTopH+1+minDiffH
	bw := m.branchWidth()
	if m.bwSet > 0 && m.width >= minWidth {
		// the chosen width, kept so that the log (and the commit side) stay usable
		var room int
		if ly.side {
			room = m.width - minLogW - minDetailsW - 3
		} else {
			room = m.width - minLogUnder - 2
		}
		bw = clamp(m.bwSet, minBranchW+1, max(room, minBranchW+1))
	}
	ly.lw = bw - 1
	add := func(id paneID, f focusPane, x, y, w, h int) {
		if w > 0 && h > 0 {
			ly.panes = append(ly.panes, pane{id, x, y, w, h, f})
		}
	}
	if ly.side {
		// Branches, log and commit side in a row of about 40% of the height, the diff under it.
		ly.logH = max(ly.h*2/5, minTopH)
		if m.lhSet > 0 {
			ly.logH = m.lhSet
		}
		ly.logH = clamp(ly.logH, minTopH, ly.h-1-minDiffH)
		ly.detH = ly.h - 1 - ly.logH
		ly.dw = clamp((m.width-bw)*2/5, 36, 70)
		if m.bwSet > 0 || m.dwSet > 0 {
			if m.dwSet > 0 {
				ly.dw = m.dwSet
			}
			ly.dw = clamp(ly.dw, minDetailsW, max(m.width-bw-minLogW-3, minDetailsW))
		}
		ly.rw = m.width - bw - ly.dw - 3
		add(paneBranches, focusBranches, 1, 1, ly.lw, ly.logH)
		add(paneLog, focusLog, bw+1, 1, ly.rw, ly.logH)
		ly.commit(add, bw+ly.rw+2, 1, ly.dw, ly.logH, m.ihSet)
		ly.diffW, ly.diffH = m.width-2, ly.detH
		add(paneDiff, focusDiff, 1, ly.logH+2, ly.diffW, ly.diffH)
	} else {
		// Branches on the left; the log over the commit side, or over the diff when that is
		// the side in use (a tab).
		ly.rw = m.width - bw - 2
		ly.dw = ly.rw
		ly.logH = max(ly.h*11/20, 1)
		if m.lhSet > 0 && ly.h >= minLogH+minDetH+1 {
			ly.logH = clamp(m.lhSet, minLogH, ly.h-1-minDetH)
		}
		ly.detH = max(ly.h-ly.logH-1, 0)
		add(paneBranches, focusBranches, 1, 1, ly.lw, ly.h)
		add(paneLog, focusLog, bw+1, 1, ly.rw, ly.logH)
		if m.focus == focusDiff {
			ly.diffW, ly.diffH = ly.rw, ly.detH
			ly.infoY, ly.commitX, ly.filesH = ly.logH+2, bw+1, ly.detH
			add(paneDiff, focusDiff, bw+1, ly.logH+2, ly.diffW, ly.diffH)
		} else {
			ly.commit(add, bw+1, ly.logH+2, ly.rw, ly.detH, m.ihSet)
		}
	}
	if m.zoom && m.focus == focusDiff {
		ly.diffW, ly.diffH = m.width-2, ly.h
		ly.panes = []pane{{paneDiff, 1, 1, ly.diffW, ly.diffH, focusDiff}}
	}
	return ly
}

// commit places the commit side at x, y, w cells wide and total rows high: the info over the
// files, one row between them for the border. When there is no room for both, only the files.
func (ly *layout) commit(add func(paneID, focusPane, int, int, int, int), x, y, w, total, set int) {
	ly.infoY, ly.commitX = y, x
	ly.infoH, ly.filesH = 0, total
	if total >= minInfoH+1+minFilesH {
		ly.infoH = clamp(total*45/100, minInfoH, total-1-minFilesH)
		if set > 0 {
			ly.infoH = clamp(set, minInfoH, total-1-minFilesH)
		}
		ly.filesH = total - 1 - ly.infoH
	}
	add(paneInfo, focusFiles, x, y, w, ly.infoH)
	add(paneFiles, focusFiles, x, y+ly.infoH+min(ly.infoH, 1), w, ly.filesH)
}

// hit says which pane a screen cell is in and the row inside it (-1 on its top border).
func (ly layout) hit(x, y int) (*pane, int) {
	for i := range ly.panes {
		p := &ly.panes[i]
		if x >= p.x && x < p.x+p.w && y >= p.y-1 && y < p.y+p.h {
			return p, y - p.y
		}
	}
	return nil, -1
}

// ---- resizing ----

const (
	resizeStep  = 2
	minBranchW  = 16 // inner width of the branches
	minDetailsW = 24 // inner width of the commit side, when on the right
	minLogW     = 40 // inner width of the log, when the commit side is on the right
	minLogUnder = 30 // the same, when the commit side is under it
	minLogH     = 5  // rows of the log, when the commit side is under it
	minDetH     = 6  // rows of the commit side, when it is under the log
	minTopH     = 7  // rows of the row of branches, log and commit side, when the diff is under it
	minDiffH    = 5  // rows of the diff, when it is under them
	minInfoH    = 2  // rows of the info, and of the files, when the commit side is split
	minFilesH   = 2
)

// resizeFocused grows (d>0) or shrinks the focused side: the branches or the commit side by d
// columns; the log by taking from the commit side (on the right) or from the branches. With the
// commit side under the log, the log and the commit side change the height of the split instead:
// d rows.
func (m *model) resizeFocused(d int) {
	ly := m.layout()
	switch {
	case m.focus == focusLog && !ly.side:
		m.lhSet = ly.logH + d
	case m.focus == focusDiff:
		m.lhSet = ly.logH - d
	case m.focus == focusFiles && !ly.side:
		m.lhSet = ly.logH - d
	case m.focus == focusBranches:
		m.bwSet = ly.lw + 1 + d
	case m.focus == focusFiles && ly.side:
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
		inCommit := msg.X >= ly.commitX && msg.X < ly.commitX+ly.dw
		top := msg.Y <= ly.logH || !ly.side // the rows of the vertical borders
		switch {
		case ly.diffW > 0 && len(ly.panes) == 1: // zoomed: nothing to drag
		case ly.side && msg.X > 0 && msg.X < m.width-1 && msg.Y-1 == ly.logH:
			m.drag = 3
		case msg.X == ly.lw+1 && top:
			m.drag = 1
		case ly.side && msg.X == ly.lw+2+ly.rw && top:
			m.drag = 2
		case !ly.side && msg.X > ly.lw+1 && msg.X < m.width-1 && msg.Y-1 == ly.logH:
			m.drag = 3
		case ly.infoH > 0 && inCommit && msg.Y == ly.infoY+ly.infoH:
			m.drag = 4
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
		case 4:
			m.ihSet = max(msg.Y-ly.infoY, 1)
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

// Which border cells join: a bit for each direction a line leaves the cell in.
const (
	bitU = 1 << iota
	bitD
	bitL
	bitR
)

var borderGlyphs = map[int]string{
	bitU | bitD: "│", bitL | bitR: "─",
	bitD | bitR: "╭", bitD | bitL: "╮", bitU | bitR: "╰", bitU | bitL: "╯",
	bitU | bitD | bitR: "├", bitU | bitD | bitL: "┤", bitL | bitR | bitD: "┬", bitL | bitR | bitU: "┴",
	bitU | bitD | bitL | bitR: "┼",
}

// frame draws the panes in one border with shared dividers, as IDEA and Android Studio do: the
// tree drives the log beside it, and the log drives the commit side. Each pane's border is a
// rectangle round it; where two panes meet they share the line, and the cell takes the glyph
// that joins every line that ends there. The focused side's border (with the dividers and
// corners it shares) and title are in the accent color.
func (m *model) frame(ly layout) string {
	W, H := m.width, ly.h+2
	lines := map[paneID][]string{}
	titles := map[paneID]string{}
	for _, p := range ly.panes {
		switch p.id {
		case paneBranches:
			lines[p.id], titles[p.id] = m.treeLines(p.w, p.h), "Branches"
		case paneLog:
			lines[p.id], titles[p.id] = m.logLines(p.w, p.h), m.logTitle()
		case paneInfo:
			lines[p.id], titles[p.id] = m.infoLines(p.w, p.h), m.infoTitle()
		case paneFiles:
			lines[p.id], titles[p.id] = m.filesLines(p.w, p.h), m.filesTitle(ly)
		case paneDiff:
			lines[p.id], titles[p.id] = m.diffLines(p.w, p.h), m.diffTitle(ly)
		}
	}

	bits := make([][]int, H)
	hi := make([][]bool, H)
	for y := range bits {
		bits[y], hi[y] = make([]int, W), make([]bool, W)
	}
	mark := func(x, y, b int, on bool) {
		if x >= 0 && x < W && y >= 0 && y < H {
			bits[y][x] |= b
			hi[y][x] = hi[y][x] || on
		}
	}
	title := map[[2]int]string{} // the cells of the titles, over the top borders
	for _, p := range ly.panes {
		on := p.focus == m.focus
		x0, y0, x1, y1 := p.x-1, p.y-1, p.x+p.w, p.y+p.h
		for x := x0; x <= x1; x++ {
			b := 0
			if x > x0 {
				b |= bitL
			}
			if x < x1 {
				b |= bitR
			}
			mark(x, y0, b, on)
			mark(x, y1, b, on)
		}
		for y := y0; y <= y1; y++ {
			b := 0
			if y > y0 {
				b |= bitU
			}
			if y < y1 {
				b |= bitD
			}
			mark(x0, y, b, on)
			mark(x1, y, b, on)
		}
		ts := titleStyle
		if on {
			ts = ts.Foreground(accent)
		}
		x := x0 + 2
		for _, r := range ansi.Truncate(" "+titles[p.id]+" ", max(p.w-2, 0), "…") {
			w := lipgloss.Width(string(r))
			title[[2]int{x, y0}] = ts.Render(string(r))
			for i := 1; i < w; i++ {
				title[[2]int{x + i, y0}] = ""
			}
			x += w
		}
	}
	border := func(x, y int) string {
		if t, ok := title[[2]int{x, y}]; ok {
			return t
		}
		g, ok := borderGlyphs[bits[y][x]]
		if !ok {
			return " "
		}
		if hi[y][x] {
			return focusBorderStyle.Render(g)
		}
		return borderStyle.Render(g)
	}

	panes := append([]pane(nil), ly.panes...)
	sort.SliceStable(panes, func(i, j int) bool { return panes[i].x < panes[j].x })
	var sb strings.Builder
	for y := 0; y < H; y++ {
		x := 0
		for _, p := range panes {
			if y < p.y || y >= p.y+p.h {
				continue
			}
			for ; x < p.x; x++ {
				sb.WriteString(border(x, y))
			}
			var line string
			if ls := lines[p.id]; y-p.y < len(ls) {
				line = ls[y-p.y]
			}
			sb.WriteString(fit(line, p.w))
			x = p.x + p.w
		}
		for ; x < W; x++ {
			sb.WriteString(border(x, y))
		}
		if y < H-1 {
			sb.WriteString("\n")
		}
	}
	return sb.String()
}

func (m *model) infoTitle() string {
	switch d := m.det.d; {
	case d == nil:
		return "Commit"
	case d.Wip != nil:
		return "Uncommitted changes"
	default:
		return "Commit " + shortHash(d.Hash)
	}
}

func (m *model) filesTitle(ly layout) string {
	d := m.det.d
	if d == nil {
		return "Files"
	}
	t := fmt.Sprintf("Files (%d)", d.fileCount())
	if len(d.Parents) > 1 {
		t += " vs first parent"
	}
	if !ly.side {
		t += " · enter: diff" // the diff is the other tab
	}
	return t
}

// infoLines is the visible part of the info side, scrolled by det.offset.
func (m *model) infoLines(w, h int) []string {
	d := &m.det
	var all []string
	switch {
	case d.err != nil:
		all = []string{errStyle.Render(" " + d.err.Error())}
	case d.d != nil:
		all = infoLines(d.d, w)
	case d.loading:
		all = []string{" " + m.spinner.View() + dimStyle.Render("loading…")}
	case d.want == "":
		all = []string{dimStyle.Render(" no commit selected")}
	}
	d.lines = len(all)
	d.offset = clamp(d.offset, 0, max(len(all)-h, 0))
	return all[d.offset:min(d.offset+h, len(all))]
}

// filesLines is the changed files as a tree.
func (m *model) filesLines(w, h int) []string {
	d := m.det.d
	switch {
	case d == nil:
		return nil
	case d.FilesError != "":
		return []string{errStyle.Render(" " + d.FilesError)}
	case d.fileCount() == 0:
		return []string{dimStyle.Render(" no changed files")}
	}
	return m.files.lines(w, h, m.focus == focusFiles)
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
	case len(l.commits) == 0 && l.loading && !l.wipRow():
		return []string{" " + m.spinner.View() + dimStyle.Render("loading…")}
	case len(l.commits) == 0 && l.n() == 0:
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
			if ci := l.at(i); ci >= 0 {
				gw = max(gw, len(l.rows[ci]))
			}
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
	now := clock()

	var lines []string
	for i := l.offset; i < end; i++ {
		ci := l.at(i)
		sel := i == l.cursor
		mark := " "
		if sel {
			mark = cursorDim
			if m.focus == focusLog {
				mark = cursorMark
			}
		}
		if ci < 0 { // the uncommitted changes
			lines = append(lines, mark+m.wipRowLine(l.wip, sel, gw, w-1-gw))
			continue
		}
		c := l.commits[ci]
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

// wipRowLine is the fake first row of the log: a hollow circle where a commit's dot would be,
// and the text dimmed and slanted, as it isn't a commit.
func (m *model) wipRowLine(st *Status, selected bool, gw, w int) string {
	n := st.Count()
	text := fmt.Sprintf("%s (%d files)", wipText, n)
	if n == 1 {
		text = wipText + " (1 file)"
	}
	style := dimStyle.Italic(true)
	if selected {
		style = selStyle.Italic(true)
	}
	return fit(dimStyle.Render("◌"), max(gw, 1)) + fit(style.Render(text), max(w, 1))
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

// clock is the time the log's dates are shown against; the screenshot test fixes it.
var clock = time.Now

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
	} else if m.log.onWip() {
		left += "  " + dimStyle.Render("uncommitted")
	}
	hints := "tab next side · ` filter · H head · r refresh · ? help · q quit "
	switch m.focus {
	case focusFiles:
		hints = "tab next side · enter diff · n p file · H head · ? help · q quit "
	case focusDiff:
		hints = "n p file · ] [ hunk · w wrap · f whole file · z zoom · esc back · ? help · q quit "
	}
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
	{"tab shift+tab", "next / previous side: branches, log, files, diff"},
	{"↑ ↓  k j", "move; the log follows the tree, the files the log, the diff the files; in the diff, scroll"},
	{"pgup pgdn", "move by a page"},
	{"home end  g G", "go to the top / bottom"},
	{"← →  h l", "close / open a folder; → goes on to the log, the files, the diff; ← back"},
	{"enter space", "open / close a folder; on a file, show its diff; esc goes back"},
	{"H", "go to HEAD: the checked-out branch, on the uncommitted changes (or the newest commit)"},
	{"n p", "next / previous file (in the files and in the diff)"},
	{"] [", "next / previous hunk (in the diff)"},
	{"w", "wrap long lines in the diff, or cut them"},
	{"f", "the diff shows the whole file, or only the changes"},
	{"x", "draw the diff with delta, or with tgit's own renderer (when delta is installed)"},
	{"z", "show the diff full screen / bring the other sides back"},
	{"` /", "filter the tree or the log; a space matches anything"},
	{"esc", "clear the filter (in the box, or on a filtered list)"},
	{"m", "mouse off / on: off lets the terminal select text"},
	{"< >  =", "shrink / grow the focused side (the border can be dragged); = resets the sizes"},
	{"+ -", "in the files: grow / shrink them against the commit info above"},
	{"r", "reload now (tgit also syncs with the disk every 3 s)"},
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
		dimStyle.Render("Selecting a branch shows its log; it doesn't check it out. Nothing here changes the repository."),
		dimStyle.Render("Mouse: a click selects (again: opens/closes a folder), the wheel moves."),
		dimStyle.Render("In the filter box: type, ↑ ↓ move the list, enter keeps the filter."))
	if m.rend.hint {
		body = append(body,
			dimStyle.Render("Diffs: delta draws them better: "+deltaInstall+"   (the command is also in `tgit --help`)"),
			dimStyle.Render("  other platforms: "+deltaDocsURL+"   ·   TGIT_DIFF=off keeps tgit's own diff"))
	}
	body = append(body,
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

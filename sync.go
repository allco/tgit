package main

import (
	"time"

	"crypto/sha256"
	"encoding/hex"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"os"
	"path/filepath"
	"strings"
)

// A snapshot is what the periodic check compares: a hash of the refs and HEAD, and one of the
// work tree. It is cheap: three git calls and a stat per changed file.
type snapshot struct {
	refs string // for-each-ref, HEAD
	tree string // status, with the size and time of every changed file
}

func (s snapshot) empty() bool { return s == snapshot{} }

func sum(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// takeSnapshot reads the state of the repository. Status alone does not notice a file that is
// edited again while it is already modified, so the size and mtime of each listed file go in.
func takeSnapshot(root string) (snapshot, error) {
	refs, err := git(root, "for-each-ref", "--format="+refFormat, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return snapshot{}, err
	}
	head, _ := git(root, "symbolic-ref", "-q", "HEAD")
	hash, _ := git(root, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	st, err := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return snapshot{}, err
	}
	var files strings.Builder
	for _, f := range strings.Split(string(st), "\x00") {
		if len(f) > 3 && f[2] == ' ' {
			if fi, err := os.Lstat(filepath.Join(root, f[3:])); err == nil {
				fmt.Fprintf(&files, "%s %d %d\n", f[3:], fi.Size(), fi.ModTime().UnixNano())
			}
		}
	}
	return snapshot{
		refs: sum(string(refs), string(head), string(hash)),
		tree: sum(string(st), files.String()),
	}, nil
}

// syncEvery is how often the repository is checked for changes made outside tgit.
const syncEvery = 3 * time.Second

type syncTickMsg struct{}

// syncMsg is the result of a check.
type syncMsg struct {
	snap snapshot
	err  error
}

type syncState struct {
	snap    snapshot // as of the last reload or change seen
	busy    bool     // a check is running
	blurred bool     // the terminal lost the focus
	off     bool     // no timer (tests)
	checks  int      // checks that found a change in the refs: full reloads
	updates int      // checks that found a change in the work tree only
}

func (m *model) syncTick() tea.Cmd {
	if m.sync.off {
		return nil
	}
	return tea.Tick(syncEvery, func(time.Time) tea.Msg { return syncTickMsg{} })
}

// syncCheck starts a check in the background, unless one is running, the filters are being
// edited, or there is nothing loaded yet.
func (m *model) syncCheck() tea.Cmd {
	if m.sync.busy || m.root == "" || !m.refsLoaded || m.fatal != nil || m.editing() != nil {
		return nil
	}
	m.sync.busy = true
	root := m.root
	return func() tea.Msg {
		snap, err := takeSnapshot(root)
		return syncMsg{snap, err}
	}
}

func (m *model) syncUpdate(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case syncTickMsg:
		if m.sync.blurred {
			return m.syncTick(), true
		}
		return tea.Batch(m.syncTick(), m.syncCheck()), true
	case tea.BlurMsg:
		m.sync.blurred = true
		return nil, true
	case tea.FocusMsg: // back from another window: the files may have changed
		m.sync.blurred = false
		return m.syncCheck(), true
	case syncMsg:
		m.sync.busy = false
		if msg.err != nil || msg.snap.empty() || m.editing() != nil {
			return nil, true // the next tick tries again
		}
		old := m.sync.snap
		if msg.snap == old {
			return nil, true
		}
		m.sync.snap = msg.snap
		if msg.snap.refs != old.refs {
			m.sync.checks++
			return m.reload(true), true
		}
		m.sync.updates++
		root := m.root
		return func() tea.Msg {
			st, _ := loadStatus(root)
			return statusMsg{st}
		}, true
	}
	return nil, false
}

// replaceLog loads the log again from the start, as many commits as are shown now, and swaps it
// in when it arrives (gotReplacement), so the log never goes empty or jumps meanwhile.
func (m *model) replaceLog() tea.Cmd {
	l := &m.log
	if l.rev == "" {
		return nil
	}
	l.gen++
	l.loading, l.replacing, l.fromWip = false, true, l.onWip()
	root, rev, gen := m.root, l.rev, l.gen
	count := clamp(len(l.commits), pageSize, replaceMax)
	return func() tea.Msg {
		commits, err := loadLog(root, rev, 0, count)
		return logMsg{gen: gen, commits: commits, err: err, replace: count}
	}
}

const replaceMax = 3000

func (m *model) gotReplacement(msg logMsg) tea.Cmd {
	l := &m.log
	if msg.gen != l.gen {
		return nil
	}
	l.replacing = false
	if msg.err != nil {
		return nil
	}
	keep, rel := "", l.cursor-l.offset
	if l.fromWip { // on the uncommitted changes: stay on the top row, whatever it is now
		l.cursor, l.offset, l.fromWip = 0, 0, false
	} else if c := l.current(); c != nil {
		keep = c.Hash
	}
	l.commits, l.rows, l.view, l.g = nil, nil, nil, graph{}
	for _, c := range msg.commits {
		row, _ := l.g.add(c)
		l.commits = append(l.commits, c)
		l.rows = append(l.rows, row)
	}
	l.appendView(0)
	l.done = len(msg.commits) < msg.replace
	if keep != "" {
		for i := 0; i < l.n(); i++ {
			if ci := l.at(i); ci >= 0 && l.commits[ci].Hash == keep {
				l.cursor, l.offset = i, max(i-rel, 0)
				break
			}
		}
	}
	l.cursor = clamp(l.cursor, 0, l.n()-1)
	return m.needMore()
}

package main

// The changed files of the selected commit (or of the uncommitted changes) as a tree of
// folders, as IDEA shows them: folders open and close, a chain of folders with one child each
// is one row ("src/main/java"), and every file has its status letter.

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

type fnKind int

const (
	fnGroup  fnKind = iota // Staged, Unstaged, Untracked
	fnFolder               // a folder
	fnFile                 // a changed file
)

// fileGroup is a set of changed files. A commit has one group without a name; the uncommitted
// changes have up to three, each under a header.
type fileGroup struct {
	name  string
	kind  diffKind // how the diff of its files is loaded
	files []FileChange
}

type fnode struct {
	kind     fnKind
	label    string
	path     string // identifies the node across rebuilds
	dk       diffKind
	file     *FileChange
	children []*fnode
	anc      []string // the paths of the folders and the group that hold it
	depth    int
}

// fileTree is the tree and what the user did to it: closed folders and the cursor.
type fileTree struct {
	roots  []*fnode
	closed map[string]bool
	rows   []*fnode // the visible nodes, top to bottom
	all    []*fnode // every node, in order, open folder or not
	cursor int
	offset int
}

func newFileTree() *fileTree { return &fileTree{closed: map[string]bool{}} }

// set builds the tree of groups, keeping the cursor on the same node when it is still there,
// else on the first file.
func (t *fileTree) set(groups []fileGroup) {
	keep := ""
	if n := t.current(); n != nil {
		keep = n.path
	}
	t.roots, t.all = nil, nil
	for _, g := range groups {
		nodes := buildFolders(g.files, g.kind, nil)
		if g.name == "" {
			t.roots = append(t.roots, nodes...)
			continue
		}
		gp := fmt.Sprintf("g:%d", g.kind)
		grp := &fnode{kind: fnGroup, label: fmt.Sprintf("%s (%d)", g.name, len(g.files)), path: gp, dk: g.kind, children: nodes}
		for _, n := range nodes {
			prefix(n, gp)
		}
		t.roots = append(t.roots, grp)
	}
	var walk func(ns []*fnode)
	walk = func(ns []*fnode) {
		for _, n := range ns {
			t.all = append(t.all, n)
			walk(n.children)
		}
	}
	walk(t.roots)
	t.flatten()
	t.cursor = 0
	if keep != "" && t.moveTo(keep) {
		return
	}
	for _, n := range t.all {
		if n.kind == fnFile {
			t.moveTo(n.path)
			break
		}
	}
}

// prefix adds an ancestor in front of the ancestors of n and of everything under it.
func prefix(n *fnode, anc string) {
	n.anc = append([]string{anc}, n.anc...)
	for _, c := range n.children {
		prefix(c, anc)
	}
}

// buildFolders makes the nodes of files, in the folder trail anc.
func buildFolders(files []FileChange, dk diffKind, anc []string) []*fnode {
	root := &fnode{}
	for i := range files {
		f := &files[i]
		parent := root
		var trail []string
		parts := strings.Split(f.Path, "/")
		for j, p := range parts[:len(parts)-1] {
			fp := fmt.Sprintf("d:%d:%s", dk, strings.Join(parts[:j+1], "/"))
			var dir *fnode
			for _, c := range parent.children {
				if c.kind == fnFolder && c.path == fp {
					dir = c
				}
			}
			if dir == nil {
				dir = &fnode{kind: fnFolder, label: p, path: fp, dk: dk, anc: append(append([]string{}, anc...), trail...)}
				parent.children = append(parent.children, dir)
			}
			trail = append(trail, fp)
			parent = dir
		}
		parent.children = append(parent.children, &fnode{kind: fnFile, label: path.Base(f.Path), path: fmt.Sprintf("f:%d:%s", dk, f.Path),
			dk: dk, file: f, anc: append(append([]string{}, anc...), trail...)})
	}
	sortFolders(root)
	return root.children
}

// sortFolders puts folders before files, each by name, and joins a folder that holds only one
// folder with it ("a" and "b" in it become "a/b").
func sortFolders(n *fnode) {
	sort.SliceStable(n.children, func(i, j int) bool {
		a, b := n.children[i], n.children[j]
		if (a.kind == fnFolder) != (b.kind == fnFolder) {
			return a.kind == fnFolder
		}
		return strings.ToLower(a.label) < strings.ToLower(b.label)
	})
	for i, c := range n.children {
		for c.kind == fnFolder && len(c.children) == 1 && c.children[0].kind == fnFolder {
			only := c.children[0]
			only.label = c.label + "/" + only.label
			only.anc = c.anc // the joined folder takes the place of both
			c = only
			n.children[i] = c
		}
		sortFolders(c)
	}
}

func (t *fileTree) flatten() {
	t.rows = t.rows[:0]
	var walk func(ns []*fnode, depth int)
	walk = func(ns []*fnode, depth int) {
		for _, n := range ns {
			n.depth = depth
			t.rows = append(t.rows, n)
			if len(n.children) > 0 && !t.closed[n.path] {
				walk(n.children, depth+1)
			}
		}
	}
	walk(t.roots, 0)
	t.cursor = clamp(t.cursor, 0, len(t.rows)-1)
}

func (t *fileTree) current() *fnode {
	if t.cursor < 0 || t.cursor >= len(t.rows) {
		return nil
	}
	return t.rows[t.cursor]
}

// currentFile is the file under the cursor, or nil on a folder or a group.
func (t *fileTree) currentFile() *fnode {
	if n := t.current(); n != nil && n.kind == fnFile {
		return n
	}
	return nil
}

// moveTo puts the cursor on the node at p, opening the folders above it.
func (t *fileTree) moveTo(p string) bool {
	var target *fnode
	var find func(ns []*fnode)
	find = func(ns []*fnode) {
		for _, n := range ns {
			if n.path == p {
				target = n
			}
			find(n.children)
		}
	}
	find(t.roots)
	if target == nil {
		return false
	}
	for _, a := range target.anc {
		delete(t.closed, a)
	}
	t.flatten()
	for i, n := range t.rows {
		if n.path == p {
			t.cursor = i
			return true
		}
	}
	return false
}

func (t *fileTree) move(d int) { t.cursor = clamp(t.cursor+d, 0, len(t.rows)-1) }

// step moves the cursor to the next (d>0) or previous file, opening folders on the way; it says
// whether there was one.
func (t *fileTree) step(d int) bool {
	cur := t.current()
	i := -1
	for j, n := range t.all {
		if cur != nil && n.path == cur.path {
			i = j
		}
	}
	for j := i + d; i >= 0 && j >= 0 && j < len(t.all); j += d {
		if t.all[j].kind == fnFile {
			return t.moveTo(t.all[j].path)
		}
	}
	return false
}

// left closes an open folder, or goes to the parent; it says false at the top, where there is
// nowhere to go.
func (t *fileTree) left() bool {
	n := t.current()
	if n == nil {
		return false
	}
	if len(n.children) > 0 && !t.closed[n.path] {
		t.closed[n.path] = true
		t.flatten()
		return true
	}
	for i := t.cursor - 1; i >= 0; i-- {
		if t.rows[i].depth < n.depth {
			t.cursor = i
			return true
		}
	}
	return false
}

// right opens a closed folder, or goes to its first child.
func (t *fileTree) right() {
	n := t.current()
	if n == nil || len(n.children) == 0 {
		return
	}
	if t.closed[n.path] {
		delete(t.closed, n.path)
		t.flatten()
		return
	}
	t.move(1)
}

// toggle opens or closes the folder under the cursor.
func (t *fileTree) toggle() {
	n := t.current()
	if n == nil || len(n.children) == 0 {
		return
	}
	if t.closed[n.path] {
		delete(t.closed, n.path)
	} else {
		t.closed[n.path] = true
	}
	t.flatten()
}

// lines draws h rows of the tree, w cells wide; the cursor row has a mark, in the accent color
// when the tree has the focus.
func (t *fileTree) lines(w, h int, focused bool) []string {
	t.offset = scrollTo(t.offset, t.cursor, h, len(t.rows))
	var lines []string
	for i := t.offset; i < len(t.rows) && i < t.offset+h; i++ {
		n := t.rows[i]
		mark := " "
		if i == t.cursor {
			mark = cursorDim
			if focused {
				mark = cursorMark
			}
		}
		lines = append(lines, mark+strings.Repeat("  ", n.depth)+t.label(n, i == t.cursor))
	}
	return lines
}

func (t *fileTree) label(n *fnode, selected bool) string {
	switch n.kind {
	case fnGroup, fnFolder:
		arrow := "▾ "
		if t.closed[n.path] {
			arrow = "▸ "
		}
		st := folderStyle
		if n.kind == fnGroup {
			st = st.Bold(true)
		}
		return dimStyle.Render(arrow) + st.Render(n.label)
	}
	f := n.file
	st, ok := statusStyles[f.Status]
	if !ok {
		st = lipgloss.NewStyle()
	}
	name := lipgloss.NewStyle()
	if selected {
		name = selStyle
	}
	s := st.Render(f.Status) + " " + name.Render(n.label)
	if f.Old != "" {
		s += dimStyle.Render(" ← " + f.Old)
	}
	return s
}

package main

// The branch tree, as in IDEA's Git log: HEAD, then Local, Remote (one folder per remote) and
// Tags. Names are split on "/" into folders, so feature/a and feature/b sit under feature.

import (
	"sort"
	"strings"
)

type nodeKind int

const (
	nodeHead nodeKind = iota
	nodeGroup
	nodeFolder
	nodeRef
)

type node struct {
	kind     nodeKind
	label    string
	path     string // identifies the node across reloads: "local/feature", "ref:refs/heads/x"
	ref      *Ref   // for nodeRef
	children []*node
	depth    int
}

// branchTree is the tree plus what the user did to it: which folders are open, and the cursor.
type branchTree struct {
	root      []*node
	collapsed map[string]bool // folders the user closed (or that start closed)
	opened    map[string]bool // folders the user opened that start closed
	rows      []*node         // the visible nodes, top to bottom
	match     *matcher        // the filter: only matching branches show, in open folders
	cursor    int
	offset    int
}

func newBranchTree() *branchTree {
	return &branchTree{collapsed: map[string]bool{}, opened: map[string]bool{}}
}

// startsClosed: tags are many and rarely wanted, so their group starts closed.
func startsClosed(path string) bool { return path == "tags" }

func (t *branchTree) isOpen(n *node) bool {
	if t.match != nil {
		return true
	}
	if startsClosed(n.path) {
		return t.opened[n.path]
	}
	return !t.collapsed[n.path]
}

func (t *branchTree) setOpen(n *node, open bool) {
	if startsClosed(n.path) {
		t.opened[n.path] = open
	} else {
		t.collapsed[n.path] = !open
	}
	t.flatten()
}

// set rebuilds the tree from refs, keeping open folders and the cursor on the same node.
func (t *branchTree) set(refs []Ref, head Head) {
	keep := ""
	if n := t.current(); n != nil {
		keep = n.path
	}
	headLabel := "HEAD"
	switch {
	case head.Hash == "":
		headLabel = "HEAD (no commits yet)"
	case head.Detached:
		headLabel = "HEAD (detached at " + shortHash(head.Hash) + ")"
	case head.Branch != "":
		headLabel = "HEAD (" + head.Branch + ")"
	}
	local := &node{kind: nodeGroup, label: "Local", path: "local"}
	remote := &node{kind: nodeGroup, label: "Remote", path: "remote"}
	tags := &node{kind: nodeGroup, label: "Tags", path: "tags"}
	for i := range refs {
		r := &refs[i]
		switch r.Kind {
		case refLocal:
			insert(local, strings.Split(r.Name, "/"), r)
		case refRemote:
			insert(remote, strings.Split(r.Name, "/"), r)
		case refTag:
			insert(tags, strings.Split(r.Name, "/"), r)
		}
	}
	t.root = []*node{{kind: nodeHead, label: headLabel, path: "head"}}
	for _, g := range []*node{local, remote, tags} {
		if len(g.children) > 0 {
			sortTree(g)
			t.root = append(t.root, g)
		}
	}
	t.flatten()
	if keep == "" || !t.moveTo(keep) {
		t.cursor = 0
		if head.Branch != "" {
			t.moveTo("ref:refs/heads/" + head.Branch)
		}
	}
}

// insert puts r into the tree under parent, one folder per name part.
func insert(parent *node, parts []string, r *Ref) {
	if len(parts) == 1 {
		parent.children = append(parent.children, &node{kind: nodeRef, label: parts[0], path: "ref:" + r.Full, ref: r})
		return
	}
	path := parent.path + "/" + parts[0]
	var dir *node
	for _, c := range parent.children {
		if c.kind == nodeFolder && c.path == path {
			dir = c
		}
	}
	if dir == nil {
		dir = &node{kind: nodeFolder, label: parts[0], path: path}
		parent.children = append(parent.children, dir)
	}
	insert(dir, parts[1:], r)
}

// sortTree orders folders before branches, each by name; the checked-out branch isn't moved,
// so the tree stays where the user expects it.
func sortTree(n *node) {
	sort.SliceStable(n.children, func(i, j int) bool {
		a, b := n.children[i], n.children[j]
		if (a.kind == nodeFolder) != (b.kind == nodeFolder) {
			return a.kind == nodeFolder
		}
		return strings.ToLower(a.label) < strings.ToLower(b.label)
	})
	for _, c := range n.children {
		sortTree(c)
	}
}

func (t *branchTree) flatten() {
	t.rows = t.rows[:0]
	var walk func(ns []*node, depth int)
	walk = func(ns []*node, depth int) {
		for _, n := range ns {
			if !t.keep(n) {
				continue
			}
			n.depth = depth
			t.rows = append(t.rows, n)
			if len(n.children) > 0 && t.isOpen(n) {
				walk(n.children, depth+1)
			}
		}
	}
	walk(t.root, 0)
	t.cursor = clamp(t.cursor, 0, len(t.rows)-1)
}

// keep says whether n shows under the filter: HEAD always, a branch or tag when its name
// matches, a folder when something in it shows.
func (t *branchTree) keep(n *node) bool {
	switch {
	case t.match == nil || n.kind == nodeHead:
		return true
	case n.kind == nodeRef:
		return t.match.match(n.ref.Name)
	}
	for _, c := range n.children {
		if t.keep(c) {
			return true
		}
	}
	return false
}

// setFilter filters the tree with mt (nil: no filter). The cursor stays on its node when that
// still shows, else it goes to the first matching branch.
func (t *branchTree) setFilter(mt *matcher) {
	keep := ""
	if n := t.current(); n != nil {
		keep = n.path
	}
	t.match = mt
	t.flatten()
	for i, n := range t.rows {
		if n.path == keep {
			t.cursor = i
			return
		}
	}
	t.cursor = 0
	for i, n := range t.rows {
		if n.kind == nodeRef {
			t.cursor = i
			return
		}
	}
}

// matches counts the branches and tags that show.
func (t *branchTree) matches() int {
	n := 0
	var count func(ns []*node)
	count = func(ns []*node) {
		for _, c := range ns {
			if c.kind == nodeRef && t.keep(c) {
				n++
			}
			count(c.children)
		}
	}
	count(t.root)
	return n
}

func (t *branchTree) moveTo(path string) bool {
	// Open the folders on the way, so the node is visible.
	var find func(ns []*node, trail []*node) []*node
	find = func(ns []*node, trail []*node) []*node {
		for _, n := range ns {
			if n.path == path {
				return append(trail, n)
			}
			if r := find(n.children, append(trail, n)); r != nil {
				return r
			}
		}
		return nil
	}
	trail := find(t.root, nil)
	if trail == nil {
		return false
	}
	for _, n := range trail[:len(trail)-1] {
		if !t.isOpen(n) {
			if startsClosed(n.path) {
				t.opened[n.path] = true
			} else {
				delete(t.collapsed, n.path)
			}
		}
	}
	t.flatten()
	for i, n := range t.rows {
		if n.path == path {
			t.cursor = i
			return true
		}
	}
	return false
}

func (t *branchTree) current() *node {
	if t.cursor < 0 || t.cursor >= len(t.rows) {
		return nil
	}
	return t.rows[t.cursor]
}

// rev is what the log shows for the node under the cursor: a ref, HEAD, or "" for a folder.
func (t *branchTree) rev() string {
	n := t.current()
	switch {
	case n == nil:
		return ""
	case n.kind == nodeHead:
		return "HEAD"
	case n.kind == nodeRef:
		return n.ref.Full
	}
	return ""
}

func (t *branchTree) move(d int) { t.cursor = clamp(t.cursor+d, 0, len(t.rows)-1) }

// left closes an open folder, or goes to the parent folder.
func (t *branchTree) left() {
	n := t.current()
	if n == nil {
		return
	}
	if len(n.children) > 0 && t.isOpen(n) {
		t.setOpen(n, false)
		return
	}
	for i := t.cursor - 1; i >= 0; i-- {
		if t.rows[i].depth < n.depth {
			t.cursor = i
			return
		}
	}
}

// right opens a closed folder, or goes to its first child.
func (t *branchTree) right() {
	n := t.current()
	if n == nil || len(n.children) == 0 {
		return
	}
	if !t.isOpen(n) {
		t.setOpen(n, true)
		return
	}
	t.move(1)
}

// toggle opens or closes the folder under the cursor.
func (t *branchTree) toggle() {
	if n := t.current(); n != nil && len(n.children) > 0 {
		t.setOpen(n, !t.isOpen(n))
	}
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	return max(lo, min(v, hi))
}

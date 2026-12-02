package main

// The commit graph: lanes laid out commit by commit, in the order git log gives them
// (topological, children first). Each commit gets one row; a lane is two cells wide (the lane's
// glyph and the gap after it), so lines between lanes run through the gaps.
//
//	●     a commit           │  a lane passing by
//	├─╮   a merge opens a lane for its second parent
//	├─╯   a lane ends: its commit is this row's commit
//	┼     a horizontal line crossing a lane

import "github.com/charmbracelet/lipgloss"

// laneColors cycles through lanes; picked to read on dark and light terminals.
var laneColors = []lipgloss.Color{"39", "170", "214", "77", "204", "141", "44", "208", "111", "149"}

// cell is one character of a graph row and the lane color it belongs to.
type cell struct {
	r     rune
	color int // -1: no color
}

// graphRow is the graph part of one log row.
type graphRow []cell

// graph keeps the lanes between pages, so more commits can be laid out as they are loaded.
type graph struct {
	lanes  []string // the commit each lane is waiting for; "" for a free lane
	colors []int    // each lane's color
	next   int      // the next color to hand out
}

func (g *graph) find(hash string) int {
	for i, h := range g.lanes {
		if h == hash {
			return i
		}
	}
	return -1
}

// free returns a free lane, adding one at the right when there is none.
func (g *graph) free() int {
	for i, h := range g.lanes {
		if h == "" {
			return i
		}
	}
	g.lanes = append(g.lanes, "")
	g.colors = append(g.colors, 0)
	return len(g.lanes) - 1
}

func (g *graph) newColor() int {
	c := g.next
	g.next = (g.next + 1) % len(laneColors)
	return c
}

// add lays out the next commit and returns its row and its lane.
func (g *graph) add(c Commit) (graphRow, int) {
	col := g.find(c.Hash)
	if col < 0 { // nothing waits for it: a branch tip
		col = g.free()
		g.colors[col] = g.newColor()
	}
	before := len(g.lanes)

	// Lanes that waited for this commit too end here, running into it.
	var ending []int
	for i, h := range g.lanes {
		if h == c.Hash && i != col {
			ending = append(ending, i)
			g.lanes[i] = ""
		}
	}
	g.lanes[col] = ""

	// The parents: the first carries on in this lane; the others join a lane that waits for
	// them, or open a new one.
	var opened, joined []link
	for i, p := range c.Parents {
		if i == 0 {
			// The first parent carries on in this lane, even when another lane waits for it
			// too: the two lanes run into each other at the parent, as in IDEA.
			g.lanes[col] = p
			continue
		}
		if j := g.find(p); j >= 0 && j != col {
			joined = append(joined, link{j, g.colors[j]})
			continue
		}
		j := g.free()
		g.lanes[j] = p
		g.colors[j] = g.newColor()
		opened = append(opened, link{j, g.colors[j]})
	}

	width := max(before, len(g.lanes))
	row := make(graphRow, 2*width)
	for i := range row {
		row[i] = cell{' ', -1}
	}
	// Lanes passing by. A lane opened on this row has no line above it yet.
	for i := 0; i < width; i++ {
		if i < before && i != col && !contains(ending, i) && i < len(g.lanes) && g.lanes[i] != "" && !isOpened(opened, i) {
			row[2*i] = cell{'│', g.colors[i]}
		}
	}
	// Horizontal lines from the commit to each lane it touches, in that lane's color.
	hline := func(to, color int) {
		lo, hi := min(col, to), max(col, to)
		for x := 2*lo + 1; x < 2*hi; x++ {
			switch row[x].r {
			case '│':
				row[x] = cell{'┼', row[x].color}
			case ' ':
				row[x] = cell{'─', color}
			}
		}
	}
	endColors := make(map[int]int)
	for _, i := range ending {
		endColors[i] = g.colors[i]
		hline(i, g.colors[i])
	}
	for _, l := range opened {
		hline(l.to, l.color)
	}
	for _, l := range joined {
		hline(l.to, l.color)
	}
	// The ends of those lines.
	for _, i := range ending {
		r := '╯'
		if i < col {
			r = '╰'
		}
		row[2*i] = cell{r, endColors[i]}
	}
	for _, l := range opened {
		r := '╮'
		if l.to < col {
			r = '╭'
		}
		row[2*l.to] = cell{r, l.color}
	}
	for _, l := range joined {
		if l.to == col {
			continue
		}
		r := '┤'
		if l.to < col {
			r = '├'
		}
		row[2*l.to] = cell{r, l.color}
	}
	row[2*col] = cell{'●', g.colors[col]}

	// Drop free lanes at the right, so the graph doesn't stay wide after a branch ends.
	for len(g.lanes) > 0 && g.lanes[len(g.lanes)-1] == "" {
		g.lanes = g.lanes[:len(g.lanes)-1]
		g.colors = g.colors[:len(g.colors)-1]
	}
	return trimRow(row), col
}

func contains(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

// link is a line from a commit to another lane.
type link struct{ to, color int }

func isOpened(links []link, i int) bool {
	for _, l := range links {
		if l.to == i {
			return true
		}
	}
	return false
}

func trimRow(row graphRow) graphRow {
	for len(row) > 0 && row[len(row)-1].r == ' ' {
		row = row[:len(row)-1]
	}
	return row
}

// dot is the row reduced to its commit's dot, for a filtered log.
func (r graphRow) dot() graphRow {
	for _, c := range r {
		if c.r == '●' {
			return graphRow{c}
		}
	}
	return graphRow{{'●', -1}}
}

// String is the row without colors, for tests.
func (r graphRow) String() string {
	s := make([]rune, len(r))
	for i, c := range r {
		s[i] = c.r
	}
	return string(s)
}

// render draws the row in its lane colors, padded or cut to w cells.
func (r graphRow) render(w int) string {
	var b []byte
	for i := 0; i < w; i++ {
		if i >= len(r) {
			b = append(b, ' ')
			continue
		}
		c := r[i]
		if c.color < 0 || c.r == ' ' {
			b = append(b, string(c.r)...)
			continue
		}
		st := lipgloss.NewStyle().Foreground(laneColors[c.color])
		if c.r == '●' {
			st = st.Bold(true)
		}
		b = append(b, st.Render(string(c.r))...)
	}
	return string(b)
}

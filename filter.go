package main

// Filtering the branch tree and the log, as Android Studio's speed search does: ` or / opens a
// one-row box at the top of the focused side, and what is typed there filters the list as it
// changes. A space stands for any run of characters ("fe log" matches "feature/login-fix"), and
// case doesn't matter.

import (
	"regexp"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// filterLimit is how many commits the log loads, at most, to search them.
const filterLimit = 50000

var matchStyle = lipgloss.NewStyle().Bold(true).Foreground(accent).Underline(true)

// matcher matches the words of a filter, in order, with anything between them.
type matcher struct{ re *regexp.Regexp }

// newMatcher makes a matcher for text; nil when text has no words (no filter).
func newMatcher(text string) *matcher {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString("(?i)")
	for i, w := range words {
		if i > 0 {
			b.WriteString(".*?")
		}
		b.WriteString("(" + regexp.QuoteMeta(w) + ")")
	}
	return &matcher{regexp.MustCompile(b.String())}
}

func (mt *matcher) match(s string) bool { return mt == nil || mt.re.MatchString(s) }

// spans are the byte ranges of s that the words matched, for highlighting.
func (mt *matcher) spans(s string) [][2]int {
	if mt == nil {
		return nil
	}
	loc := mt.re.FindStringSubmatchIndex(s)
	var spans [][2]int
	for i := 2; i+1 < len(loc); i += 2 {
		if loc[i] >= 0 {
			spans = append(spans, [2]int{loc[i], loc[i+1]})
		}
	}
	return spans
}

// highlight renders s in base, with the spans in the match style.
func highlight(s string, spans [][2]int, base lipgloss.Style) string {
	var b strings.Builder
	at := 0
	for _, sp := range spans {
		lo, hi := max(sp[0], at), min(sp[1], len(s))
		if lo >= hi {
			continue
		}
		if lo > at {
			b.WriteString(base.Render(s[at:lo]))
		}
		b.WriteString(matchStyle.Render(s[lo:hi]))
		at = hi
	}
	if at < len(s) {
		b.WriteString(base.Render(s[at:]))
	}
	return b.String()
}

// shiftSpans moves spans by -by and drops what falls before 0: the part of a full branch name
// that is in its last path part, the label the tree shows.
func shiftSpans(spans [][2]int, by int) [][2]int {
	var out [][2]int
	for _, sp := range spans {
		if sp[1] > by {
			out = append(out, [2]int{max(sp[0]-by, 0), sp[1] - by})
		}
	}
	return out
}

// filterBox is the filter of one side: its text, and whether it has the keyboard.
type filterBox struct {
	text    string
	editing bool
}

// shown: the box is visible while it is edited or filters something.
func (f *filterBox) shown() bool { return f.editing || f.text != "" }

// edit applies a key to the text; handled is false for keys the box doesn't take.
func (f *filterBox) edit(k string) (changed, handled bool) {
	switch k {
	case "backspace":
		if f.text == "" {
			return false, true
		}
		r := []rune(f.text)
		f.text = string(r[:len(r)-1])
		return true, true
	case "ctrl+u":
		f.text = ""
		return true, true
	case " ", "space":
		f.text += " "
		return true, true
	}
	if r := []rune(k); len(r) == 1 && r[0] >= ' ' {
		f.text += k
		return true, true
	}
	return false, false
}

// render is the box's row: "/ text▏" and, at the right, info (a count, or the keys).
func (f *filterBox) render(w int, info string) string {
	prompt := matchStyle.UnsetUnderline().Render("/ ")
	text := f.text
	if f.editing {
		text += lipgloss.NewStyle().Foreground(accent).Render("▏")
	}
	left := " " + prompt + text
	right := dimStyle.Render(info) + " "
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return fit(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

// ---- the log, filtered ----

// wipText is the fake first row of the log; a filter hides it unless it matches this.
const wipText = "Uncommitted changes"

// wipRow says whether the first row is the uncommitted changes.
func (l *logState) wipRow() bool { return l.wip != nil && l.match.match(wipText) }

// onWip says whether the cursor is on the uncommitted changes.
func (l *logState) onWip() bool { return l.cursor == 0 && l.wipRow() }

// extra is the rows in front of the commits: 1 for the uncommitted changes, else 0.
func (l *logState) extra() int {
	if l.wipRow() {
		return 1
	}
	return 0
}

// n is the number of rows the log shows: the uncommitted changes, and every commit or the
// matching ones.
func (l *logState) n() int {
	if l.match == nil {
		return len(l.commits) + l.extra()
	}
	return len(l.view) + l.extra()
}

// at is the index in commits of row i; -1 when there is no such row, or it is not a commit (the
// uncommitted changes).
func (l *logState) at(i int) int {
	i -= l.extra()
	if l.match != nil {
		if i < 0 || i >= len(l.view) {
			return -1
		}
		return l.view[i]
	}
	if i < 0 || i >= len(l.commits) {
		return -1
	}
	return i
}

// current is the commit under the cursor, or nil (on the uncommitted changes, or without rows).
func (l *logState) current() *Commit {
	if i := l.at(l.cursor); i >= 0 {
		return &l.commits[i]
	}
	return nil
}

// setMatch filters the log with mt (nil: no filter), keeping the cursor on its commit when that
// still shows, else on the first row.
func (l *logState) setMatch(mt *matcher) {
	keep := ""
	if c := l.current(); c != nil {
		keep = c.Hash
	}
	l.match, l.view = mt, nil
	l.appendView(0)
	l.cursor = 0
	for i := 0; i < l.n(); i++ {
		if ci := l.at(i); ci >= 0 && l.commits[ci].Hash == keep {
			l.cursor = i
			break
		}
	}
}

// appendView adds the matching commits from index from on to the view.
func (l *logState) appendView(from int) {
	if l.match == nil {
		return
	}
	for i := from; i < len(l.commits); i++ {
		if l.match.match(l.commits[i].Subject) {
			l.view = append(l.view, i)
		}
	}
}

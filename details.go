package main

// The details of the selected commit: its full message, who wrote and committed it, its parents,
// and the files it changed (against its first parent, as IDEA shows a merge).

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

// FileChange is one changed file: its status letter (A, M, D, R, C, T) and its path; Old is the
// path before a rename or copy.
type FileChange struct {
	Status string
	Path   string
	Old    string
}

// Details is everything the details side shows about a commit.
type Details struct {
	Hash       string
	Parents    []string
	Author     string
	Email      string
	Time       time.Time
	Committer  string
	CEmail     string
	CTime      time.Time
	Message    string
	Files      []FileChange
	FilesError string
}

const detailsFormat = "%H%x00%P%x00%an%x00%ae%x00%at%x00%cn%x00%ce%x00%ct%x00%B"

func loadDetails(root, hash string) (*Details, error) {
	out, err := git(root, "show", "-s", "--format="+detailsFormat, hash, "--")
	if err != nil {
		return nil, err
	}
	d, err := parseDetails(string(out))
	if err != nil {
		return nil, err
	}
	files, err := git(root, "show", "--format=", "--name-status", "-z", "-M", "--diff-merges=first-parent", hash, "--")
	if err != nil {
		d.FilesError = err.Error()
	} else {
		d.Files = parseNameStatus(string(files))
	}
	return d, nil
}

func parseDetails(out string) (*Details, error) {
	f := strings.SplitN(out, "\x00", 9)
	if len(f) < 9 {
		return nil, fmt.Errorf("unexpected git show output")
	}
	at, _ := strconv.ParseInt(f[4], 10, 64)
	ct, _ := strconv.ParseInt(f[7], 10, 64)
	return &Details{
		Hash:      f[0],
		Parents:   strings.Fields(f[1]),
		Author:    clean(f[2]),
		Email:     f[3],
		Time:      time.Unix(at, 0),
		Committer: clean(f[5]),
		CEmail:    f[6],
		CTime:     time.Unix(ct, 0),
		Message:   clean(strings.TrimRight(f[8], "\n")),
	}, nil
}

// parseNameStatus reads git's --name-status -z output: a status, then one path, or two for a
// rename or copy (R100, C75), each ended by NUL.
func parseNameStatus(out string) []FileChange {
	f := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	var files []FileChange
	for i := 0; i < len(f); i++ {
		st := strings.TrimSpace(f[i])
		if st == "" {
			continue
		}
		c := FileChange{Status: st[:1]}
		if (c.Status == "R" || c.Status == "C") && i+2 < len(f) {
			c.Old, c.Path = f[i+1], f[i+2]
			i += 2
		} else if i+1 < len(f) {
			c.Path = f[i+1]
			i++
		}
		files = append(files, c)
	}
	return files
}

var statusStyles = map[string]lipgloss.Style{
	"A": lipgloss.NewStyle().Foreground(lipgloss.Color("40")),
	"M": lipgloss.NewStyle().Foreground(lipgloss.Color("75")),
	"D": lipgloss.NewStyle().Foreground(lipgloss.Color("203")),
	"R": lipgloss.NewStyle().Foreground(lipgloss.Color("141")),
	"C": lipgloss.NewStyle().Foreground(lipgloss.Color("141")),
	"T": lipgloss.NewStyle().Foreground(lipgloss.Color("220")),
	"U": lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Bold(true),
	"?": lipgloss.NewStyle().Foreground(lipgloss.Color("44")),
}

// detailLines renders d for a side w cells wide: the message (wrapped), the people and dates,
// the hashes, then the changed files.
func detailLines(d *Details, w int) []string {
	w = max(w-1, 4) // one cell of margin on the left
	var lines []string
	add := func(s string) { lines = append(lines, " "+s) }
	wrap := func(s string, st lipgloss.Style) {
		if s == "" {
			add("")
			return
		}
		for _, l := range strings.Split(lipgloss.NewStyle().Width(w).Render(s), "\n") {
			add(st.Render(strings.TrimRight(l, " ")))
		}
	}

	subject, body, _ := strings.Cut(d.Message, "\n")
	wrap(subject, titleStyle)
	if body = strings.Trim(body, "\n"); body != "" {
		add("")
		for _, para := range strings.Split(body, "\n") {
			wrap(para, lipgloss.NewStyle())
		}
	}
	add("")
	wrap(d.Author+" <"+d.Email+">", dimStyle)
	add(dimStyle.Render(d.Time.Format("Jan 2, 2006 15:04")))
	if d.Committer != d.Author || d.CEmail != d.Email || !d.CTime.Equal(d.Time) {
		wrap("committed by "+d.Committer+", "+d.CTime.Format("Jan 2, 2006 15:04"), dimStyle)
	}
	add(dimStyle.Render("commit ") + hashStyle.Render(shortHash(d.Hash)))
	if len(d.Parents) > 0 {
		ps := make([]string, len(d.Parents))
		for i, p := range d.Parents {
			ps[i] = shortHash(p)
		}
		label := "parent "
		if len(ps) > 1 {
			label = "parents "
		}
		add(dimStyle.Render(label) + hashStyle.Render(strings.Join(ps, " ")))
	}

	add("")
	switch {
	case d.FilesError != "":
		add(errStyle.Render(d.FilesError))
	case len(d.Files) == 0:
		add(dimStyle.Render("no changed files"))
	default:
		n := fmt.Sprintf("Changed files (%d)", len(d.Files))
		if len(d.Parents) > 1 {
			n += dimStyle.Render(" vs first parent")
		}
		add(titleStyle.Render(n))
		for _, f := range d.Files {
			add(fileLine(f))
		}
	}
	return lines
}

// fileLine is "M dir/name": the status in its color, the folder dimmed, the name plain.
func fileLine(f FileChange) string {
	st, ok := statusStyles[f.Status]
	if !ok {
		st = lipgloss.NewStyle()
	}
	p := f.Path
	dir, name := path.Split(p)
	s := st.Render(f.Status) + " " + dimStyle.Render(dir) + name
	if f.Old != "" {
		s += dimStyle.Render(" ← " + f.Old)
	}
	return s
}

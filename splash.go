package main

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// splashMin is how long the splash stays up at least, so it doesn't just flash when the first
// load is quick. It stays as long as the load runs. Tests can change it per model (splashFor).
const splashMin = 600 * time.Millisecond

var splashLogo = []string{
	"████████╗ ██████╗ ██╗████████╗",
	"╚══██╔══╝██╔════╝ ██║╚══██╔══╝",
	"   ██║   ██║  ███╗██║   ██║   ",
	"   ██║   ██║   ██║██║   ██║   ",
	"   ██║   ╚██████╔╝██║   ██║   ",
	"   ╚═╝    ╚═════╝ ╚═╝   ╚═╝   ",
}

// cornerLogo is the small logo, shown at the top of the help.
var cornerLogo = []string{
	"╺┳╸ ┏━╸ ╻ ╺┳╸",
	" ┃  ┃╺┓ ┃  ┃ ",
	" ╹  ┗━┛ ╹  ╹ ",
}

// splashColors shades the logo top to bottom, from yellow into git's orange-red.
var okStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))

var splashColors = []lipgloss.Color{"220", "214", "208", "202", "196", "160"}

type splashDoneMsg struct{}

func splashCmd(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return splashDoneMsg{} })
}

// splashSteps lists what start-up does, in order; step i is done when done(m) says so.
var splashSteps = []struct {
	doing, done string
	finished    func(m *model) bool
}{
	{"Opening repository…", "Repository opened", func(m *model) bool { return m.root != "" }},
	{"Reading branches and tags…", "Branches and tags read", func(m *model) bool { return m.refsLoaded }},
	{"Reading commit log…", "Commit log read", func(m *model) bool { return m.refsLoaded && !m.log.loading && m.log.rev != "" }},
}

// splashStatus ticks off the finished steps and shows the current one with the spinner.
func (m *model) splashStatus() string {
	var lines []string
	current := true
	for _, st := range splashSteps {
		switch {
		case st.finished(m):
			lines = append(lines, okStyle.Render("✓ ")+dimStyle.Render(st.done))
		case current:
			lines = append(lines, m.spinner.View()+st.doing)
			current = false
		default:
			lines = append(lines, dimStyle.Render("  "+st.doing))
		}
	}
	return strings.Join(lines, "\n")
}

// splashHint is the extra line under the loading steps that says how to get better diffs; empty
// when delta is installed (or TGIT_DIFF turns it off).
func (m *model) splashHint() string {
	if !m.rend.hint {
		return ""
	}
	return "\n" + dimStyle.Render("Better diffs: "+deltaInstall)
}

// splashView centres the logo, the version and the loading state (or why tgit can't start).
func (m *model) splashView() string {
	var logo string
	if lipgloss.Width(splashLogo[0]) <= m.width {
		logo = strings.Join(logoLines(splashLogo), "\n")
	} else {
		logo = lipgloss.NewStyle().Bold(true).Foreground(splashColors[2]).Render("tgit")
	}

	status := dimStyle.Render("a git client in your terminal")
	switch {
	case m.fatal != nil:
		status = errStyle.Render(m.fatal.Error()) + "\n\n" + dimStyle.Render("press any key to quit")
	case m.loading():
		status = lipgloss.NewStyle().Align(lipgloss.Left).Render(m.splashStatus() + m.splashHint())
	case !m.splashMinDone:
		status = lipgloss.NewStyle().Align(lipgloss.Left).Render(m.splashStatus() + m.splashHint())
	}
	sub := version
	if m.root != "" {
		sub += " · " + m.root
	}
	content := lipgloss.JoinVertical(lipgloss.Center,
		logo,
		"",
		dimStyle.Render(sub),
		"",
		status,
	)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

// logoLines renders logo shaded like the splash.
func logoLines(logo []string) []string {
	lines := make([]string, len(logo))
	for i, l := range logo {
		c := splashColors[i*(len(splashColors)-1)/max(len(logo)-1, 1)]
		lines[i] = lipgloss.NewStyle().Bold(true).Foreground(c).Render(l)
	}
	return lines
}

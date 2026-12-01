package main

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// splashMin is how long the splash stays up at least, so it doesn't just flash when the first
// load is quick. It stays longer while that load is still running, but never past splashMax.
const (
	splashMin = 1200 * time.Millisecond
	splashMax = 3 * time.Second
)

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
var splashColors = []lipgloss.Color{"220", "214", "208", "202", "196", "160"}

type splashDoneMsg struct{}

type splashMaxMsg struct{}

func splashCmd() tea.Cmd {
	return tea.Tick(splashMin, func(time.Time) tea.Msg { return splashDoneMsg{} })
}

func splashMaxCmd() tea.Cmd {
	return tea.Tick(splashMax, func(time.Time) tea.Msg { return splashMaxMsg{} })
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
		status = m.spinner.View() + dimStyle.Render("reading the repository…")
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
		lipgloss.NewStyle().Width(min(m.width, 72)).Align(lipgloss.Center).Render(status),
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

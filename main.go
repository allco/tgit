package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

// version is set at release build time with -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	showVersion := flag.Bool("version", false, "print the version")
	noMouse := flag.Bool("no-mouse", false, "leave the mouse to the terminal (text selection)")
	update := flag.Bool("update", false, "update to the newest release, after asking")
	noUpdateCheck := flag.Bool("no-update-check", false, "don't look for newer releases")
	var help bool
	for _, name := range []string{"help", "h", "usage"} {
		flag.BoolVar(&help, name, false, "show this help")
	}
	flag.Usage = func() { printUsage(os.Stderr) }
	flag.Parse()
	if help {
		printUsage(os.Stdout)
		return
	}
	if *showVersion {
		fmt.Println("tgit", version)
		return
	}
	if *update {
		if err := updateCLI("tgit", version, os.Stdin, os.Stdout); err != nil {
			fail(err)
		}
		return
	}
	if flag.NArg() > 1 {
		fail(fmt.Errorf("one folder at most (tgit --help)"))
	}
	dir := "."
	if flag.NArg() == 1 {
		dir = flag.Arg(0)
	}

	opts := []tea.ProgramOption{tea.WithAltScreen(), tea.WithReportFocus()}
	if !*noMouse {
		opts = append(opts, tea.WithMouseCellMotion())
	}
	m := newModel(dir)
	m.noMouse = *noMouse
	m.upd = newUpdater("tgit", version, *noUpdateCheck || os.Getenv("TGIT_NO_UPDATE_CHECK") != "")
	if _, err := tea.NewProgram(m, opts...).Run(); err != nil {
		fail(err)
	}
	if m.fatal != nil {
		fail(m.fatal)
	}
	if m.upd.Restart != "" {
		fail(restart(m.upd.Restart))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "tgit:", err)
	os.Exit(1)
}

func printUsage(w io.Writer) {
	fmt.Fprintf(w, `tgit %s — a git client in your terminal.

Usage:
  tgit [folder]       open the repository the folder is in (default: the current folder)
  tgit --help | --usage | --version
  tgit --update

Options:
  --no-mouse        don't capture the mouse, so the terminal can select text
  --update          update to the newest release, after asking
  --no-update-check don't look for newer releases (or set TGIT_NO_UPDATE_CHECK=1)
  -h, --help, --usage
                    show this help
  --version         print the version

The frame has three sides: the branch tree (HEAD, local, remote, tags), the log of the branch
selected there, and the details of the selected commit (message, changed files). Selecting a
branch doesn't check it out. tgit looks for a newer release at start and once a day; the
status line shows one, and u updates (after asking).

Keys:
  tab, shift+tab    next / previous side: branches, log, details
  up/down, k/j      move; the log follows the tree, the details follow the log
  pgup/pgdn         move by a page
  home/end, g/G     go to the top / bottom
  left/right, h/l   close / open a folder; right goes from a branch to its log, and from
                    the log to the details; left goes back
  enter, space      open / close a folder
  / or `+"`"+`            filter the tree or the log; a space matches anything (in the box:
                    type, up/down move the list, enter keeps the filter, esc clears it)
  esc               clear the filter, or turn the mouse back on
  m                 mouse off / on; off leaves it to the terminal, so text can be selected
  < >, =            shrink / grow the focused side (or drag a border); = resets the sizes
                    (details under the log: the log and details change the split's height)
  r                 reload branches and the log
  u                 update to a newer release, when the status line shows one
  ?                 help
  q, ctrl+c         quit
`, version)
}

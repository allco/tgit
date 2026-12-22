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

The frame has these sides: the branch tree (HEAD, local, remote, tags), the log of the branch
selected there, the commit side (the message and people, over the changed files as a tree) and
the diff of the selected file. Wide terminals (130 columns and more) put the commit side right
of the log and the diff under all three; narrower ones put the commit side under the log, with
the diff as its other tab (enter on a file, esc back). When the log shows the checked-out branch
or HEAD and the work tree has changes, its first row is "Uncommitted changes": its files are
grouped as staged, unstaged and untracked, each with its diff. tgit only reads; it changes
nothing in the repository. Selecting a branch doesn't check it out. tgit looks for a newer
release at start and once a day; the status line shows one, and u updates (after asking).

Diffs: if delta (https://github.com/dandavison/delta) is installed, the diff of a file is drawn by
it; else by tgit itself. To get it: brew install git-delta
(other platforms: https://dandavison.github.io/delta/installation.html). x switches between the
two in the session. TGIT_DIFF chooses: off (or builtin, none) is tgit's own diff, delta forces
delta, and any other value is a command line (split like a shell would, no shell runs) used in
place of delta: it gets the raw unified diff of one file on stdin and must print the coloured
diff on stdout, one output line for each input line. If it fails, times out (5 s) or prints a
different number of lines, tgit's own diff is shown and the title says so.

Keys:
  tab, shift+tab    next / previous side: branches, log, files, diff
  up/down, k/j      move; the log follows the tree, the files the log, the diff the files;
                    in the diff, scroll
  pgup/pgdn         move by a page
  home/end, g/G     go to the top / bottom
  left/right, h/l   close / open a folder; right goes on from a branch to the log, the files
                    and the diff; left goes back
  enter, space      open / close a folder; on a file, show its diff (esc goes back)
  H                 go to HEAD: select the checked-out branch, show its log and put the cursor
                    on the uncommitted changes (or the newest commit)
  n, p              next / previous file (in the files and in the diff)
  ], [              next / previous hunk (in the diff)
  w                 wrap long lines in the diff, or cut them
  f                 the diff shows the whole file, or only the changes
  x                 draw the diff with delta / with tgit's own renderer (see Diffs above)
  z                 show the diff full screen / bring the other sides back
  / or `+"`"+`            filter the tree or the log; a space matches anything (in the box:
                    type, up/down move the list, enter keeps the filter, esc clears it)
  esc               clear the filter, or turn the mouse back on
  m                 mouse off / on; off leaves it to the terminal, so text can be selected
  < >, =            shrink / grow the focused side (or drag a border); = resets the sizes
                    (the diff and the log change the height of the split between them)
  + -               in the files: grow / shrink them against the commit info above them
  r                 reload branches, the log and the uncommitted changes (tgit also
                    checks the disk every 3 seconds and reloads what changed)
  u                 update to a newer release, when the status line shows one
  ?                 help
  q, ctrl+c         quit
`, version)
}

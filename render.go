package main

// The optional external renderer of the Diff pane. tgit draws diffs itself; when `delta` is
// installed (or TGIT_DIFF names another command) the diff of one file is piped through it and
// its colours are drawn instead. Whatever goes wrong, the built-in renderer takes over.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// deltaInstall is what the hints tell to run, and where the other platforms are described.
const (
	deltaInstall = "brew install git-delta"
	deltaDocsURL = "https://dandavison.github.io/delta/installation.html"
)

// deltaArgs are the flags tgit gives delta: ignore the user's gitconfig, never page, colour the
// lines of the diff as they are (no file or hunk boxes, no line numbers of its own), so the
// output has one line for every line of input.
var deltaArgs = []string{"--no-gitconfig", "--paging=never", "--color-only", "--line-numbers=false"}

// diffRenderer says what can draw diffs besides tgit itself.
type diffRenderer struct {
	cmd   []string // the command; nil when there is none
	label string   // its short name, shown in the title
	note  string   // why there is none, when it was asked for (TGIT_DIFF=delta)
	hint  bool     // advertise delta: it isn't installed and TGIT_DIFF isn't off
}

func (r diffRenderer) available() bool { return len(r.cmd) > 0 }

// ext is the key part of the command, "" for the built-in renderer.
func (r diffRenderer) ext() string { return strings.Join(r.cmd, "\x1f") }

// detectRenderer reads TGIT_DIFF: off (builtin, none) forces the built-in diff; delta, or nothing,
// looks for delta; anything else is a command line used in place of delta.
func detectRenderer(env string, look func(string) (string, error)) diffRenderer {
	env = strings.TrimSpace(env)
	switch strings.ToLower(env) {
	case "off", "builtin", "none":
		return diffRenderer{}
	case "", "delta":
		path, err := look("delta")
		if err != nil {
			r := diffRenderer{hint: true}
			if env != "" {
				r.note = "TGIT_DIFF=delta, but delta is not installed: using the built-in diff"
			}
			return r
		}
		return diffRenderer{cmd: append([]string{path}, deltaArgs...), label: "delta"}
	}
	words, err := splitWords(env)
	if err != nil || len(words) == 0 {
		return diffRenderer{note: "TGIT_DIFF is not a command line: using the built-in diff"}
	}
	return diffRenderer{cmd: words, label: strings.TrimSuffix(filepath.Base(words[0]), filepath.Ext(words[0]))}
}

// splitWords cuts a command line into words like a shell would, without running one: spaces
// separate, single and double quotes group, a backslash escapes (not inside single quotes).
func splitWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in, quote := false, rune(0)
	esc := false
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc, in = true, true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if quote != 0 || esc {
		return nil, errors.New("unfinished quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// envRenderer is the renderer for this run.
func envRenderer() diffRenderer { return detectRenderer(os.Getenv("TGIT_DIFF"), exec.LookPath) }

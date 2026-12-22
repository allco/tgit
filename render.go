package main

// The optional external renderer of the Diff pane. tgit draws diffs itself; when `delta` is
// installed (or TGIT_DIFF names another command) the diff of one file is piped through it and
// its colours are drawn instead. Whatever goes wrong, the built-in renderer takes over.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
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

// extTimeout is how long the renderer may take for one file.
const extTimeout = 5 * time.Second

// extLine is one line of the renderer's output, made safe to draw.
type extLine struct {
	text string // text with colours (SGR sequences only)
	fill string // the colour state where the line asked to erase to its end ("" for none)
}

// runExt pipes the lines of a diff through the command and returns its output as one line for
// each input line. An error says why the renderer can't be used for this diff.
func runExt(cmd []string, lines []string) ([]extLine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), extTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, cmd[0], cmd[1:]...)
	c.Stdin = strings.NewReader(strings.Join(lines, "\n") + "\n")
	c.WaitDelay = time.Second
	var out bytes.Buffer
	c.Stdout = &out
	if err := c.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("timed out")
		}
		return nil, err
	}
	text := strings.TrimRight(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n")
	got := strings.Split(text, "\n")
	if len(got) != len(lines) {
		return nil, fmt.Errorf("%d lines out for %d in", len(got), len(lines))
	}
	res := make([]extLine, len(got))
	for i, l := range got {
		res[i].text, res[i].fill = safeANSI(l)
	}
	return res, nil
}

// safeANSI keeps the colours (SGR sequences) of a line and drops everything else a terminal would
// act on: cursor moves, links, titles, control characters. An erase-to-end-of-line is dropped
// too, but the colour in force there is returned, so the row can be filled with it.
func safeANSI(s string) (text, fill string) {
	var b strings.Builder
	active := ""
	plain := 0
	flush := func(end int) {
		if end > plain {
			b.WriteString(clean(s[plain:end]))
		}
	}
	for i := 0; i < len(s); {
		if s[i] != 0x1b {
			i++
			continue
		}
		flush(i)
		i++
		switch {
		case i < len(s) && s[i] == '[': // CSI
			j := i + 1
			for j < len(s) && s[j] >= 0x20 && s[j] <= 0x3f {
				j++
			}
			if j >= len(s) {
				i = len(s)
				break
			}
			params, final := s[i+1:j], s[j]
			switch {
			case final == 'm' && strings.Trim(params, "0123456789;:") == "":
				seq := "\x1b[" + params + "m"
				b.WriteString(seq)
				if p := strings.Trim(params, "0;"); p == "" {
					active = ""
				} else {
					active += seq
				}
			case final == 'K' && (params == "" || params == "0"):
				fill = active
			}
			i = j + 1
		case i < len(s) && s[i] == ']': // OSC: up to BEL or ESC \
			j := i + 1
			for j < len(s) && s[j] != 0x07 && !(s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\') {
				j++
			}
			if j < len(s) && s[j] == 0x1b {
				j++
			}
			i = j + 1
		default: // another escape: drop it and the byte that goes with it
			i++
		}
		plain = min(i, len(s))
	}
	flush(len(s))
	return b.String(), fill
}

// sgrAfter is the colour state at the end of text that started in state in.
func sgrAfter(in, text string) string {
	active := in
	for i := 0; i+1 < len(text); i++ {
		if text[i] != 0x1b || text[i+1] != '[' {
			continue
		}
		j := i + 2
		for j < len(text) && text[j] != 'm' {
			j++
		}
		if j >= len(text) {
			break
		}
		if p := strings.Trim(text[i+2:j], "0;"); p == "" {
			active = ""
		} else {
			active += text[i : j+1]
		}
		i = j
	}
	return active
}

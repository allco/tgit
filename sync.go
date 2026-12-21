package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A snapshot is what the periodic check compares: a hash of the refs and HEAD, and one of the
// work tree. It is cheap: three git calls and a stat per changed file.
type snapshot struct {
	refs string // for-each-ref, HEAD
	tree string // status, with the size and time of every changed file
}

func (s snapshot) empty() bool { return s == snapshot{} }

func sum(parts ...string) string {
	h := sha256.New()
	for _, p := range parts {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// takeSnapshot reads the state of the repository. Status alone does not notice a file that is
// edited again while it is already modified, so the size and mtime of each listed file go in.
func takeSnapshot(root string) (snapshot, error) {
	refs, err := git(root, "for-each-ref", "--format="+refFormat, "refs/heads", "refs/remotes", "refs/tags")
	if err != nil {
		return snapshot{}, err
	}
	head, _ := git(root, "symbolic-ref", "-q", "HEAD")
	hash, _ := git(root, "rev-parse", "-q", "--verify", "HEAD^{commit}")
	st, err := git(root, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return snapshot{}, err
	}
	var files strings.Builder
	for _, f := range strings.Split(string(st), "\x00") {
		if len(f) > 3 && f[2] == ' ' {
			if fi, err := os.Lstat(filepath.Join(root, f[3:])); err == nil {
				fmt.Fprintf(&files, "%s %d %d\n", f[3:], fi.Size(), fi.ModTime().UnixNano())
			}
		}
	}
	return snapshot{
		refs: sum(string(refs), string(head), string(hash)),
		tree: sum(string(st), files.String()),
	}, nil
}

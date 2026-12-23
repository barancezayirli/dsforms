package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// version is a file at one place of the history: the id git gives its content, "" when it is not there. known is false
// when nobody can say what it should be: two accepted changes that git can't put together by itself.
type version struct {
	id    string
	known bool
}

// idOf is the id git gives to a file with this content.
func idOf(data []byte) string {
	sum := sha1.Sum(append(fmt.Appendf(nil, "blob %d\x00", len(data)), data...))
	return hex.EncodeToString(sum[:])
}

// branch is the commits since a base, and where two of them left each other: asked of git once for all files.
type branch struct {
	root    string
	parents map[string][]string // of the branch's own commits alone
	forks   map[string]string
	files   map[string]map[string]string // a commit -> its files, by path -> id
	made    map[string][]byte            // what a merge here made, by id
}

func readBranch(root, base string) *branch {
	b := &branch{root, map[string][]string{}, map[string]string{}, map[string]map[string]string{}, map[string][]byte{}}
	for _, l := range gitLines(root, "rev-list", "--parents", base+"..HEAD") {
		ids := strings.Fields(l)
		b.parents[ids[0]] = ids[1:]
	}
	return b
}

func (b *branch) has(commit string) bool { _, ok := b.parents[commit]; return ok }

func (b *branch) fork(ours, theirs string) string {
	at, ok := b.forks[ours+theirs]
	if !ok {
		at = strings.TrimSpace(gitText(b.root, "merge-base", ours, theirs))
		b.forks[ours+theirs] = at
	}
	return at
}

func (b *branch) at(commit, path string) version {
	files, ok := b.files[commit]
	if !ok {
		files = map[string]string{}
		for _, l := range strings.Split(gitText(b.root, "ls-tree", "-r", "-z", commit), "\x00") {
			about, path, _ := strings.Cut(l, "\t")
			if f := strings.Fields(about); len(f) == 3 {
				files[path] = f[2]
			}
		}
		b.files[commit] = files
	}
	return version{files[path], true}
}

func (b *branch) read(v version) ([]byte, error) {
	if data, ok := b.made[v.id]; ok {
		return data, nil
	}
	return gitBytes(b.root, "cat-file", "blob", v.id)
}

// approved follows one test file through a branch: what test authors wrote or accepted there, and nothing else.
type approved struct {
	*branch
	path     string
	authored map[string]bool // the commits whose content of the file is a test author's
	memo     map[string]version
}

// of is what the file should be at a commit. Before the branch, and where a test author wrote or accepted it, that is
// what it is. Any other commit leaves it as it should have been; a merge puts together what it should be on both sides.
func (a *approved) of(commit string) version {
	if v, ok := a.memo[commit]; ok {
		return v
	}
	var v version
	switch up := a.parents[commit]; {
	case a.authored[commit], len(up) == 0: // none is known of a commit before the branch
		v = a.at(commit, a.path)
	case len(up) == 1:
		v = a.of(up[0])
	case len(up) == 2:
		ours, theirs := a.of(up[0]), a.of(up[1])
		if ours == theirs {
			v = ours
			break
		}
		if from := a.fork(up[0], up[1]); from != "" {
			v = a.merge(a.of(from), ours, theirs)
		}
	}
	a.memo[commit] = v
	return v
}

func (a *approved) merge(from, ours, theirs version) version {
	switch {
	case ours == from:
		return theirs
	case theirs == from:
		return ours
	case from.id == "" || ours.id == "" || theirs.id == "":
		return version{}
	}
	dir, err := os.MkdirTemp("", "wf-merge-")
	if err != nil {
		return version{}
	}
	defer os.RemoveAll(dir)
	names := []string{filepath.Join(dir, "ours"), filepath.Join(dir, "from"), filepath.Join(dir, "theirs")}
	for i, side := range []version{ours, from, theirs} {
		data, err := a.read(side)
		if err != nil || os.WriteFile(names[i], data, 0o600) != nil {
			return version{}
		}
	}
	// It fails when the two changes meet.
	out, err := gitBytes(a.root, append([]string{"merge-file", "-p"}, names...)...)
	if err != nil {
		return version{}
	}
	v := version{idOf(out), true}
	a.made[v.id] = out
	return v
}

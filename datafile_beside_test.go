package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An owner who sets a path by hand and gets an empty app learns from the log where the
// data lies that the app had before. It starts all the same: the path was chosen.
func TestANewDataFileBesideAnOlderOneIsSaidInTheLog(t *testing.T) { // GRD-R5, M5
	t.Parallel()
	built := forAnyFolder(t)
	const chosen = "chosen.db"
	for _, tc := range []struct {
		name, set string
		beside    []string
		said      []string // of these files, and of no other
	}{
		{"the file of an older install", "data/" + chosen, []string{oldData}, []string{oldData}},
		{"the app's own new name, set by hand", "data/" + newData, []string{oldData}, []string{oldData}},
		{"set as an address", "file:data/" + chosen, []string{oldData}, []string{oldData}},
		{"a copy that a restore set aside", "data/" + chosen, []string{oldParked}, []string{oldParked}},
		{"such a copy of a newer install", "data/" + chosen, []string{newParked}, []string{newParked}},
		{"the file of a newer install", "data/" + chosen, []string{newData}, []string{newData}},
		{"a file and a copy", "data/" + chosen, []string{oldData, oldParked}, []string{oldData, oldParked}},
		{"nothing", "data/" + chosen, nil, nil},
		{"files of somebody else", "data/" + chosen, []string{"photos.db", "chosen.db.old"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := newProgram(t, built)
			p.db = tc.set
			before := map[string]string{}
			for _, name := range tc.beside {
				dataFile(t, p.data(name), "ada")
				before[name] = contentOf(t, p.data(name))
			}
			site := p.start(t)
			signIn(t, site, "admin", "admin") // it is a new one
			log := p.logged()
			for _, name := range []string{oldData, oldParked, newData, newParked, "photos.db", "chosen.db.old"} {
				if "data/"+name == strings.TrimPrefix(tc.set, "file:") {
					continue // it may name its own
				}
				// The whole name: that of a copy begins with that of the file.
				names := regexp.MustCompile(regexp.QuoteMeta(filepath.Join("data", name)) + `(?:[^\w.-]|[.]?(?:\s|$))`).MatchString(log)
				if want := strings.Contains("|"+strings.Join(tc.said, "|")+"|", "|"+name+"|"); names != want {
					t.Errorf("M5 the log names data/%s: %v, want %v:\n%s", name, names, want, log)
				}
			}
			for name, content := range before {
				if now, err := os.ReadFile(p.data(name)); err != nil || string(now) != content {
					t.Errorf("M5 the start changed data/%s (%v)", name, err)
				}
			}
		})
	}
}

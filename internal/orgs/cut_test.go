package orgs_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// What a restore that was cut off left of an organization goes with it (T29 of phase 3): its note
// in the folder of the service, and the copy that the note names. PAY-R21 has all of it deleted,
// and nothing of anybody else, whatever stands in the note.

func TestTheNoteOfARestoreTakesItsOwnCopyAlone(t *testing.T) { // PAY-R21, PAY-AC37
	t.Parallel()
	type files map[string]string // what is in the folder of the copies, and what is left of it
	const own, theirs = "before-restore-acme-20270315.db", "before-restore-acme2-20270315.db"
	all := files{own: "zz", own + "-wal": "zz", own + "2": "zz", theirs: "zz", "formward-backup.db": "zz"}
	kept := files{own + "2": "zz", theirs: "zz", "formward-backup.db": "zz"}
	for what, tt := range map[string]struct {
		note func(copies, dir string) string
		left files
	}{
		"its own copy":             {func(copies, _ string) string { return `{"kept": "` + filepath.Join(copies, own) + `"}` }, kept},
		"its own copy, gone since": {func(copies, _ string) string { return `{"kept": "` + filepath.Join(copies, "gone", own) + `"}` }, all},
		"another's copy":           {func(copies, _ string) string { return `{"kept": "` + filepath.Join(copies, theirs) + `"}` }, all},
		"another's database":       {func(_, dir string) string { return `{"kept": "` + filepath.Join(dir, "orgs", "acme2.db") + `"}` }, all},
		"a copy of the whole service": {func(copies, _ string) string {
			return `{"kept": "` + filepath.Join(copies, "formward-backup.db") + `"}`
		}, all},
		"a file with a longer name": {func(copies, _ string) string { return `{"kept": "` + filepath.Join(copies, own+"2") + `"}` }, all},
		"the folder of the copies":  {func(copies, _ string) string { return `{"kept": "` + copies + `"}` }, all},
		"no copy":                   {func(string, string) string { return `{}` }, all},
		"a copy, and is cut off":    {func(copies, _ string) string { return `{"kept": "` + filepath.Join(copies, own) + `"` }, all},
		"nothing":                   {func(string, string) string { return "" }, all},
	} {
		t.Run("it names "+what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, nil, "acme", "acme2")
			w.marks("acme2", "f-theirs")
			copies := t.TempDir()
			write := func(folder string, all files) {
				for name, content := range all {
					w.must(os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600))
				}
			}
			write(copies, all)
			write(w.dir, files{"restoring-acme": tt.note(copies, w.dir), "restoring-acme.next": "{", "restoring-acme2": `{"kept": "` + filepath.Join(copies, theirs) + `"}`})
			if err := w.removes("acme"); err != nil {
				t.Fatalf("PAY-AC37 %v", err)
			}
			for name := range all {
				_, wanted := tt.left[name]
				if is := there(t, filepath.Join(copies, name)); is != wanted {
					t.Errorf("PAY-AC37 %s is there: %v, want %v", name, is, wanted)
				}
			}
			for name, want := range map[string]bool{"restoring-acme": false, "restoring-acme.next": false, "restoring-acme2": true} {
				if is := there(t, filepath.Join(w.dir, name)); is != want {
					t.Errorf("PAY-AC37 the note %s is there: %v, want %v", name, is, want)
				}
			}
			if got := w.has("acme2"); got != "f-theirs" {
				t.Errorf("ORG-R6 the other one holds %q", got)
			}
		})
	}
}

func there(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

// TestACopyThatStaysIsNamedStill: the note goes after its copy, or nobody would ever find it.
func TestACopyThatStaysIsNamedStill(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root may delete everything")
	}
	w := newWorld(t, nil, "acme")
	copies := t.TempDir()
	kept, note := filepath.Join(copies, "before-restore-acme-1.db"), filepath.Join(w.dir, "restoring-acme")
	w.must(os.WriteFile(kept, []byte("zz"), 0o600))
	w.must(os.WriteFile(note, []byte(`{"kept": "`+kept+`"}`), 0o600))
	lets := func(rights fs.FileMode) { w.must(os.Chmod(copies, rights)) }
	lets(0o500)
	t.Cleanup(func() { _ = os.Chmod(copies, 0o700) })
	if err := w.removes("acme"); err == nil || !there(t, note) {
		t.Errorf("PAY-AC37 with the copy still there it says %v, and its note is there: %v", err, there(t, note))
	}
	lets(0o700)
	if err := w.removes("acme"); err != nil || there(t, note) || there(t, kept) {
		t.Errorf("PAY-AC37 asked again it says %v; the note is there: %v, the copy: %v", err, there(t, note), there(t, kept))
	}
}

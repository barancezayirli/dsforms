package config

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/store"
)

// Every refusal is followed here to the word, on real databases: each file it
// names is there, and an app that is started after doing what it says has every
// message. dbpath_test.go decides when there is a refusal.

// install is what one install had: its files by what is added to the data file's
// name, and what is in them all together.
type install struct {
	files map[string]string
	holds []string
}

// installs makes one of each kind once. Each has something in its log or journal
// that the data file does not have without it.
func installs(t *testing.T) (logged, journaled, another install) {
	t.Helper()
	contents := func(path string, parts ...string) map[string]string {
		files := map[string]string{}
		for _, part := range parts {
			content, err := os.ReadFile(path + part)
			if err != nil {
				t.Fatal(err)
			}
			files[part] = string(content)
		}
		return files
	}
	newStore := func(mark string) (*store.Store, string) {
		path := filepath.Join(t.TempDir(), "x.db")
		s, err := store.New(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.CreateForm(store.Form{ID: mark, Name: mark}); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateSubmission(store.Submission{ID: mark + "-early", FormID: mark, RawData: "{}"}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			t.Fatal(err)
		}
		if err := s.CreateSubmission(store.Submission{ID: mark + "-late", FormID: mark, RawData: "{}"}); err != nil {
			t.Fatal(err)
		}
		return s, path
	}
	withLog := func(mark string) install {
		s, path := newStore(mark)
		defer s.Close()
		return install{contents(path, "", "-wal"), []string{mark, mark + "-early", mark + "-late"}}
	}
	logged, another = withLog("mine"), withLog("another")
	s, path := newStore("mine")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	dirstate.HalfWritten(t, path)
	journaled = install{contents(path, "", "-journal"), logged.holds}
	return logged, journaled, another
}

// started starts an app on the chosen file, and gives what is in it.
func started(t *testing.T, file DataFile) []string {
	t.Helper()
	for _, name := range file.ParkedCopies() {
		if _, err := os.Lstat(name); err != nil {
			t.Errorf("the start warns of a file that is not there: %v", err)
		}
	}
	open := store.Open
	if file.New {
		open = store.New
	}
	s, err := open(file.Path)
	if err != nil {
		t.Fatalf("the app does not start: %v", err)
	}
	defer s.Close()
	var state string
	if err := s.DB().QueryRow("PRAGMA integrity_check").Scan(&state); err != nil || state != "ok" {
		t.Fatalf("the data file is not whole: %.200q, %v", state, err)
	}
	rows, err := s.DB().Query("SELECT id FROM forms UNION ALL SELECT id FROM submissions ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return ids
}

// TestDoingWhatARefusalSaysBringsEverythingBack is GRD-AC10 and GRD-R5.
func TestDoingWhatARefusalSaysBringsEverythingBack(t *testing.T) {
	const aside = ".rollback"
	logged, journaled, another := installs(t)
	newDatabase := filepath.Join(t.TempDir(), "x.db")
	dirstate.HalfMade(t, newDatabase)
	halfMade, err := os.ReadFile(newDatabase + "-journal")
	if err != nil {
		t.Fatal(err)
	}

	mine, theirs := logged.holds, another.holds
	log, journal := logged.files["-wal"], journaled.files["-journal"]
	type files map[string]string // F is the data file's name, O the one of the other name
	for _, tc := range []struct {
		name      string
		files     files
		elsewhere string              // what the owner has moved away, for "put back"
		movedBack bool                // the owner moved F.rollback back to F
		want      map[string][]string // by the file a way is for: F, O, or "" for the only one
		says      []string
		never     []string
	}{
		{name: "the file and its log are set aside",
			files: files{"F" + aside: logged.files[""], "F" + aside + "-wal": log},
			want:  map[string][]string{"": mine}},
		{name: "the same, and an empty file is in its place",
			files: files{"F": "", "F" + aside: logged.files[""], "F" + aside + "-wal": log},
			want:  map[string][]string{"": mine}},
		{name: "the file is set aside, its log not yet",
			files: files{"F" + aside: logged.files[""], "F-wal": log},
			want:  map[string][]string{"": mine},
			says:  []string{"ove F.rollback back to F. Leave F-wal where it is."}, never: []string{"another folder", "Put "}},
		{name: "the file and its journal are set aside",
			files: files{"F" + aside: journaled.files[""], "F" + aside + "-journal": journal},
			want:  map[string][]string{"": mine}},
		{name: "the file is set aside, its journal not yet",
			files: files{"F" + aside: journaled.files[""], "F-journal": journal},
			want:  map[string][]string{"": mine},
			says:  []string{"ove F.rollback back to F. Leave F-journal where it is."}, never: []string{"another folder", "Put "}},

		// An older version can have made a file since, which its owner removed,
		// and left what was beside it. The log set aside is the right one.
		{name: "the file and its log are set aside, and a log of another file is there",
			files: files{"F" + aside: logged.files[""], "F" + aside + "-wal": log, "F-wal": another.files["-wal"]},
			want:  map[string][]string{"": mine}},
		// Or it was stopped while it made one. That journal would empty the file.
		{name: "the file is set aside, and a new one was only begun",
			files: files{"F": "", "F-journal": string(halfMade), "F" + aside: logged.files[""]},
			want:  map[string][]string{"": {"mine", "mine-early"}}},

		{name: "the log is there without its file", files: files{"F-wal": log}, elsewhere: logged.files[""],
			want: map[string][]string{"": mine}},
		{name: "the journal is there without its file", files: files{"F-journal": journal}, elsewhere: journaled.files[""],
			want: map[string][]string{"": mine}},
		{name: "the log set aside is there without its file", files: files{"F" + aside + "-wal": log}, elsewhere: logged.files[""],
			want: map[string][]string{"": mine}},
		{name: "the journal set aside is there without its file", files: files{"F" + aside + "-journal": journal}, elsewhere: journaled.files[""],
			want: map[string][]string{"": mine}},

		{name: "the file was moved back, its log not",
			files: files{"F": logged.files[""], "F" + aside + "-wal": log}, movedBack: true,
			want: map[string][]string{"": mine}},
		{name: "the file was moved back, its journal not",
			files: files{"F": journaled.files[""], "F" + aside + "-journal": journal}, movedBack: true,
			want: map[string][]string{"": mine}},
		// The start warned of F.rollback and its log, and the owner deleted the
		// first of the two.
		{name: "the restored file is in use, and only the old log is still aside",
			files: files{"F": another.files[""], "F" + aside + "-wal": log},
			want:  map[string][]string{"": {"another", "another-early"}}},
		{name: "the restored file is in use, and only the old journal is still aside",
			files: files{"F": another.files[""], "F" + aside + "-journal": journal},
			want:  map[string][]string{"": {"another", "another-early"}}},
		// The file has been in use since, and has a newer log of its own.
		{name: "the log set aside is beside a file with a log",
			files: files{"F": another.files[""], "F-wal": another.files["-wal"], "F" + aside + "-wal": log}, movedBack: true,
			want: map[string][]string{"": theirs}},

		{name: "both files are there",
			files: files{"F": logged.files[""], "F-wal": log, "O": another.files[""], "O-wal": another.files["-wal"]},
			want:  map[string][]string{"F": mine, "O": theirs}},
		{name: "a file, and the other one set aside",
			files: files{"O": another.files[""], "O-wal": another.files["-wal"], "F" + aside: logged.files[""], "F" + aside + "-wal": log},
			want:  map[string][]string{"F": mine, "O": theirs}},
		{name: "a file, and the other one set aside with its journal",
			files: files{"O": another.files[""], "O-wal": another.files["-wal"], "F" + aside: journaled.files[""], "F" + aside + "-journal": journal},
			want:  map[string][]string{"F": mine, "O": theirs}},
		{name: "a file, and the other one set aside, its log not yet",
			files: files{"O": another.files[""], "O-wal": another.files["-wal"], "F" + aside: logged.files[""], "F-wal": log},
			want:  map[string][]string{"F": mine, "O": theirs}},
		{name: "a file, and only the log of the other one set aside",
			files: files{"O": another.files[""], "O-wal": another.files["-wal"], "F" + aside + "-wal": log},
			want:  map[string][]string{"O": theirs}},
		{name: "both are set aside",
			files: files{"F" + aside: logged.files[""], "F" + aside + "-wal": log, "O" + aside: another.files[""], "O" + aside + "-wal": another.files["-wal"]},
			want:  map[string][]string{"F": mine, "O": theirs}},
	} {
		for _, chosen := range []struct {
			how, file, other string
			set              bool
		}{
			{"the old name, no path set", oldFile, newFile, false},
			{"the new name, no path set", newFile, oldFile, false},
			{"a path that is set", thirdFile, "", true},
		} {
			// The one of the two that is not there cannot be told from none.
			other := slices.ContainsFunc(slices.Collect(maps.Keys(tc.files)), func(name string) bool { return name[0] == 'O' })
			if other && chosen.file != oldFile && tc.name != "a file, and the other one set aside, its log not yet" || other && chosen.set {
				continue
			}
			t.Run("GRD-AC10 "+tc.name+": "+chosen.how, func(t *testing.T) {
				full := func(dir, name string) string {
					if name[0] == 'O' {
						return filepath.Join(dir, chosen.other) + name[1:]
					}
					return filepath.Join(dir, chosen.file) + name[1:]
				}
				t.Setenv("DB_PATH", "")
				ways := 1
				for way := 0; way < ways; way++ {
					dir := dataFolder(t)
					for name, content := range tc.files {
						if err := os.WriteFile(full(dir, name), []byte(content), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					t.Setenv("DB_PATH", "")
					if chosen.set {
						t.Setenv("DB_PATH", full(dir, "F"))
					}

					var last string
					var taken dirstate.Advice
					var file DataFile
					for round := 0; ; round++ {
						var err error
						if file, err = ResolveDBPath(); err == nil {
							break
						}
						if round == 3 || err.Error() == last {
							t.Fatalf("after doing what it says it still says:\n%v", err)
						}
						last = err.Error()
						dirstate.NamesWhatIsThere(t, last)
						if round == 0 {
							for _, want := range tc.says {
								if want = strings.ReplaceAll(want, "F", full(dir, "F")); !strings.Contains(last, want) {
									t.Errorf("it does not say %q:\n%s", want, last)
								}
							}
							for _, bad := range tc.never {
								if strings.Contains(last, bad) {
									t.Errorf("it also says %q:\n%s", bad, last)
								}
							}
						}
						advised := dirstate.Advised(t, last, tc.movedBack)
						if round == 0 {
							ways, taken = len(advised), advised[way]
						} else if i := slices.IndexFunc(advised, func(a dirstate.Advice) bool { return a.Uses == full(dir, "F") }); i >= 0 && taken.Uses == "" {
							taken = advised[i]
						} else {
							taken = advised[0]
						}
						set := taken.Do(t, func(name string) {
							if name != full(dir, "F") || tc.elsewhere == "" {
								t.Fatalf("it says to put %s back, which its owner does not have", name)
							}
							if err := os.WriteFile(name, []byte(tc.elsewhere), 0o600); err != nil {
								t.Fatal(err)
							}
						})
						if set != "" {
							t.Setenv("DB_PATH", set)
						}
						if taken.Other {
							break
						}
					}
					if last == "" {
						t.Fatal("it is not refused")
					}
					if taken.Other { // for who does not need it: the app starts
						if file, err := ResolveDBPath(); err != nil {
							t.Errorf("it still refuses: %v", err)
						} else {
							started(t, file)
						}
						continue
					}
					uses := ""
					for _, name := range []string{"F", "O"} {
						if chosen.other != "" && len(tc.want[name]) > 0 && taken.Uses == full(dir, name) {
							uses = name
						}
					}
					want := tc.want[uses]
					if uses == "" && taken.Uses != "" || want == nil {
						t.Fatalf("it has a way to use %q, which nobody expects:\n%s", taken.Uses, last)
					}
					if got := started(t, file); !slices.Equal(got, want) {
						t.Errorf("after doing what it says the app has %q, want %q. It said:\n%s", got, want, last)
					}
				}
			})
		}
	}
}

// TestANewInstallThatWasStoppedWhileItWasMade is GRD-R5: the file has nothing in
// it, and a journal that says so. There is nothing to lose, and the app starts.
func TestANewInstallThatWasStoppedWhileItWasMade(t *testing.T) {
	for _, set := range []string{"", oldFile, newFile, thirdFile} {
		name := set
		if set == "" {
			name = newFile
		}
		t.Run("GRD-R5 the path is set to "+set, func(t *testing.T) {
			dir := dataFolder(t)
			t.Setenv("DB_PATH", "")
			if set != "" {
				t.Setenv("DB_PATH", filepath.Join(dir, set))
			}
			dirstate.HalfMade(t, filepath.Join(dir, name))
			file, err := ResolveDBPath()
			if err != nil {
				t.Fatalf("it is refused: %v", err)
			}
			if got := started(t, file); len(got) != 0 {
				t.Errorf("it holds %q", got)
			}
		})
	}
}

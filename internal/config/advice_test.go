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
func installs(t *testing.T) (logged, journaled, both, another, old install) {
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
		if _, err := s.TakeSubmission(store.Submission{ID: mark + "-early", FormID: mark, RawData: "{}"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			t.Fatal(err)
		}
		if _, err := s.TakeSubmission(store.Submission{ID: mark + "-late", FormID: mark, RawData: "{}"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
		return s, path
	}
	withLog := func(mark string) install {
		s, path := newStore(mark)
		defer s.Close()
		return install{contents(path, "", "-wal"), []string{mark, mark + "-early", mark + "-late"}}
	}
	logged, another, old = withLog("mine"), withLog("another"), withLog("old")
	s, path := newStore("mine")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	dirstate.HalfWritten(t, path)
	journaled = install{contents(path, "", "-journal"), logged.holds}

	if s, path = newStore("mine"); s.Close() != nil {
		t.Fatal("the file was not closed")
	}
	dirstate.HalfWritten(t, path)
	dirstate.AddLog(t, path, "INSERT INTO forms (id, name) VALUES ('mine-last', 'mine')")
	both = install{contents(path, "", "-journal", "-wal"), []string{"mine", "mine-early", "mine-last", "mine-late"}}
	return logged, journaled, both, another, old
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
	logged, journaled, both, another, _ := installs(t)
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

		// Both are the file's, and a restore moves one after the other.
		{name: "the file, its journal and its log are set aside",
			files: files{"F" + aside: both.files[""], "F" + aside + "-journal": both.files["-journal"], "F" + aside + "-wal": both.files["-wal"]},
			want:  map[string][]string{"": both.holds}},
		{name: "the file and its journal are set aside, its log not yet",
			files: files{"F" + aside: both.files[""], "F" + aside + "-journal": both.files["-journal"], "F-wal": both.files["-wal"]},
			want:  map[string][]string{"": both.holds},
			says:  []string{"Leave F-wal where it is."}, never: []string{"another folder", "Put "}},
		{name: "the file is set aside, its journal and its log not yet",
			files: files{"F" + aside: both.files[""], "F-journal": both.files["-journal"], "F-wal": both.files["-wal"]},
			want:  map[string][]string{"": both.holds},
			says:  []string{"Leave F-journal where it is.", "Leave F-wal where it is."}, never: []string{"another folder", "Put "}},
		{name: "the file and its log are set aside, its journal is back already",
			files: files{"F" + aside: both.files[""], "F-journal": both.files["-journal"], "F" + aside + "-wal": both.files["-wal"]},
			want:  map[string][]string{"": both.holds},
			says:  []string{"Leave F-journal where it is."}, never: []string{"another folder", "Put "}},
		{name: "the file and its journal are set aside, and a journal of another file is there",
			files: files{"F" + aside: journaled.files[""], "F" + aside + "-journal": journal, "F-journal": string(halfMade)},
			want:  map[string][]string{"": mine}},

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
		// Only a log of the same kind says that the file has been in use since.
		{name: "the file is back and has its journal, its log is still aside", movedBack: true,
			files: files{"F": both.files[""], "F-journal": both.files["-journal"], "F" + aside + "-wal": both.files["-wal"]},
			want:  map[string][]string{"": both.holds}, says: []string{"If you moved F.rollback back to F"}},
		{name: "the file is back and has its log, its journal is still aside", movedBack: true,
			files: files{"F": both.files[""], "F-wal": both.files["-wal"], "F" + aside + "-journal": both.files["-journal"]},
			want:  map[string][]string{"": both.holds}, says: []string{"If you moved F.rollback back to F"}},
		{name: "a restored file has a journal, and an old log is still aside",
			files: files{"F": journaled.files[""], "F-journal": journal, "F" + aside + "-wal": another.files["-wal"]},
			want:  map[string][]string{"": mine}, says: []string{"If you moved F.rollback back to F"}},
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

// TestDoingWhatARefusalSaysAboutALink is GRD-AC10: the data file's place is a link,
// and files stand beside the link and beside what it leads to. What belongs to one
// name is never put with the other's: whatever is done, the link stays a link, and
// the app has all of one install and nothing of another.
func TestDoingWhatARefusalSaysAboutALink(t *testing.T) {
	logged, journaled, both, another, old := installs(t)
	const target = "away/real.db"
	whole := func(i install) []string { return i.holds[:len(i.holds)-1] } // without its log
	for _, tc := range []struct {
		name      string
		files     map[string]string // LINK is the link's name
		back      string            // the file its owner has, for "put back"; logged's when ""
		movedBack bool
		names     []string   // what the first refusal must name
		main      []string   // what the app has after the first way
		others    [][]string // and after the others, each of which there must be
	}{
		{name: "the target was moved back, its log not, and an old copy is beside the link", movedBack: true,
			files: map[string]string{target: logged.files[""], target + ".rollback-wal": logged.files["-wal"], "LINK.rollback": old.files[""]},
			names: []string{target + ".rollback-wal"}, main: logged.holds},
		{name: "the target was restored, the old log is aside, and an old copy is beside the link",
			files: map[string]string{target: another.files[""], target + ".rollback-wal": logged.files["-wal"], "LINK.rollback": old.files[""]},
			names: []string{target + ".rollback-wal"}, main: whole(another)},
		{name: "a copy is beside the link, and a log beside the missing target",
			files: map[string]string{target + "-wal": logged.files["-wal"], "LINK.rollback": old.files[""]},
			names: []string{target + "-wal", "LINK.rollback"}, main: logged.holds, others: [][]string{whole(old)}},
		{name: "a copy with its log is beside the link, and a log beside the missing target",
			files: map[string]string{target + "-wal": logged.files["-wal"], "LINK.rollback": old.files[""], "LINK.rollback-wal": old.files["-wal"]},
			names: []string{target + "-wal", "LINK.rollback", "LINK.rollback-wal"}, main: logged.holds, others: [][]string{old.holds}},
		{name: "a copy is beside the link, and a journal beside the missing target", back: journaled.files[""],
			files: map[string]string{target + "-journal": journaled.files["-journal"], "LINK.rollback": old.files[""]},
			names: []string{target + "-journal", "LINK.rollback"}, main: journaled.holds, others: [][]string{whole(old)}},
		// What is beside the link is the copy's own, unless that has one aside too.
		{name: "a copy and its log are beside the link, and the target is missing",
			files: map[string]string{"LINK.rollback": old.files[""], "LINK-wal": old.files["-wal"]},
			names: []string{"LINK-wal", "LINK.rollback"}, main: whole(logged), others: [][]string{old.holds}},
		{name: "a copy and its journal are beside the link, and the target is missing", back: another.files[""],
			files: map[string]string{"LINK.rollback": journaled.files[""], "LINK-journal": journaled.files["-journal"]},
			names: []string{"LINK-journal", "LINK.rollback"}, main: whole(another), others: [][]string{journaled.holds}},
		{name: "a copy with its log, and the log of another file, are beside the link, and the target is missing",
			files: map[string]string{"LINK.rollback": old.files[""], "LINK.rollback-wal": old.files["-wal"], "LINK-wal": another.files["-wal"]},
			names: []string{"LINK-wal", "LINK.rollback", "LINK.rollback-wal"}, main: whole(logged), others: [][]string{old.holds}},
		// The owner moved the file to where the link leads, and not its log. It is
		// that file's only until the file is next used: only the owner knows.
		{name: "the log was left beside the link, and the target is missing", movedBack: true,
			files: map[string]string{"LINK-wal": logged.files["-wal"]},
			names: []string{"LINK-wal"}, main: logged.holds},
		{name: "the journal was left beside the link, and the target is missing", movedBack: true, back: journaled.files[""],
			files: map[string]string{"LINK-journal": journaled.files["-journal"]},
			names: []string{"LINK-journal"}, main: journaled.holds},
		{name: "a log of another file is beside the link, and the target is missing",
			files: map[string]string{"LINK-wal": another.files["-wal"]},
			names: []string{"LINK-wal"}, main: whole(logged)},
		// The same with the target there: once the app has started, the log is of no
		// use any more. Only a log of the same kind says that it has.
		{name: "the log was left beside the link, and the target is there", movedBack: true,
			files: map[string]string{target: logged.files[""], "LINK-wal": logged.files["-wal"]},
			names: []string{"LINK-wal", target}, main: logged.holds},
		{name: "the journal was left beside the link, and the target is there", movedBack: true,
			files: map[string]string{target: journaled.files[""], "LINK-journal": journaled.files["-journal"]},
			names: []string{"LINK-journal", target}, main: journaled.holds},
		{name: "the journal was left beside the link, and the target is there with its log", movedBack: true,
			files: map[string]string{target: both.files[""], target + "-wal": both.files["-wal"], "LINK-journal": both.files["-journal"]},
			names: []string{"LINK-journal", target}, main: both.holds},
		{name: "a log of another file is beside the link, and the target is there",
			files: map[string]string{target: logged.files[""], "LINK-wal": another.files["-wal"]},
			names: []string{"LINK-wal", target}, main: whole(logged)},
		{name: "a journal of another file is beside the link, and the target is there",
			files: map[string]string{target: another.files[""], "LINK-journal": journaled.files["-journal"]},
			names: []string{"LINK-journal", target}, main: whole(another)},
		{name: "a copy with its log is beside the missing target, and an old log beside the link",
			files: map[string]string{target + ".rollback": logged.files[""], target + ".rollback-wal": logged.files["-wal"], "LINK-wal": old.files["-wal"]},
			names: []string{target + ".rollback", target + ".rollback-wal"}, main: logged.holds},
		{name: "only a copy is beside the link, and the target is missing",
			files: map[string]string{"LINK.rollback": old.files[""]},
			names: []string{"LINK.rollback"}, main: whole(old)},
		{name: "only a copy with its log is beside the link, and the target is missing",
			files: map[string]string{"LINK.rollback": old.files[""], "LINK.rollback-wal": old.files["-wal"]},
			names: []string{"LINK.rollback", "LINK.rollback-wal"}, main: old.holds},
	} {
		for _, chosen := range []struct {
			how, file string
			set       bool
		}{
			{"the old name, no path set", oldFile, false},
			{"a path that is set", thirdFile, true},
		} {
			t.Run("GRD-AC10 "+tc.name+": "+chosen.how, func(t *testing.T) {
				ways, missing := 1, slices.Clone(tc.others)
			nextWay:
				for way := 0; way < ways; way++ {
					dir := dataFolder(t)
					real, link := filepath.Join(dir, target), filepath.Join(dir, chosen.file)
					if err := os.Mkdir(filepath.Dir(real), 0o700); err != nil {
						t.Fatal(err)
					}
					full := func(name string) string {
						return filepath.Join(dir, strings.Replace(name, "LINK", chosen.file, 1))
					}
					for name, content := range tc.files {
						if err := os.WriteFile(full(name), []byte(content), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					if err := os.Symlink(real, link); err != nil {
						t.Fatal(err)
					}
					t.Setenv("DB_PATH", "")
					if chosen.set {
						t.Setenv("DB_PATH", link)
					}

					var file DataFile
					var said string
					round := 0
					for ; ; round++ {
						var err error
						if file, err = ResolveDBPath(); err == nil {
							break
						}
						if round > 0 && way > 0 && len(tc.others) == 0 {
							continue nextWay // for who does not need the log; the target is still missing
						}
						if round == 3 || err.Error() == said {
							t.Fatalf("after doing what it says it still says:\n%v", err)
						}
						said = err.Error()
						dirstate.NamesWhatIsThere(t, said)
						advised, take := dirstate.Advised(t, said, tc.movedBack), 0
						if round == 0 {
							for _, name := range tc.names {
								if !strings.Contains(said, full(name)) {
									t.Errorf("it does not name %s:\n%s", name, said)
								}
							}
							ways, take = len(advised), way
						}
						set := advised[take].Do(t, func(name string) {
							if name != real {
								t.Fatalf("it says to put %s back; its owner has only %s:\n%s", name, real, said)
							}
							back := tc.back
							if back == "" {
								back = logged.files[""]
							}
							if err := os.WriteFile(real, []byte(back), 0o600); err != nil {
								t.Fatal(err)
							}
						})
						if set != "" {
							t.Setenv("DB_PATH", set)
						}
						if to, err := os.Readlink(link); err != nil || to != real {
							t.Fatalf("after doing what it says the link leads to %q, %v. It said:\n%s", to, err, said)
						}
					}
					if said == "" {
						t.Fatal("it is not refused")
					}
					want := [][]string{tc.main}
					if way > 0 {
						want = append(want, tc.others...)
					}
					got := started(t, file)
					if !slices.ContainsFunc(want, func(one []string) bool { return slices.Equal(one, got) }) {
						t.Errorf("after way %d the app has %q, want one of %q. The last it said:\n%s", way+1, got, want, said)
					}
					if round == 1 { // one refusal said all of it
						missing = slices.DeleteFunc(missing, func(one []string) bool { return slices.Equal(one, got) })
					}
				}
				if len(missing) > 0 {
					t.Errorf("the first refusal does not say how to have %q", missing)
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

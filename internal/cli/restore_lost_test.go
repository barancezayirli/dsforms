package cli

import (
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// An organization whose database file is gone, which is what a copy is for. The service is
// open meanwhile, and answers for it as for any whose file is missing, until the whole
// restored database is there: never one without the rows, which would take a visitor's
// message and lose it. What is at that path is never removed by the command.

// lose takes the file away. Nobody has it open.
func (s *story) lose() {
	s.t.Helper()
	s.must(os.Remove(s.file(s.box)))
}

// orgsFolder is the names in the folder of the organizations.
func (s *story) orgsFolder() []string { return namesIn(s.t, filepath.Dir(s.file(s.box))) }

// uncounted leaves the counts of the months out: those of a lost file are in no file.
func uncounted(k kept) kept {
	out := maps.Clone(k)
	delete(out, ofNow)
	return out
}

// lostAddresses is addresses without those of what was made since the copy. What that was is
// only in the lost file: the round notes them as gone.
func lostAddresses(all string) string {
	return strings.Join(slices.DeleteFunc(strings.Fields(all), func(one string) bool {
		id, _, _ := strings.Cut(one, ":")
		return slices.Contains([]string{"f-new", "w-new", "f-making"}, id)
	}), " ")
}

// beforeRestores are the copies of what restores replaced.
func (s *story) beforeRestores() []string {
	s.t.Helper()
	return slices.DeleteFunc(s.inBackups(), func(name string) bool { return strings.HasPrefix(name, wholeName) })
}

// foundWhole is whether there is a database at the path of the lost one, in the folder of a
// service that nobody has open, and fails when it is not all that the copy has.
func (s *story) foundWhole(when, dir string) (there bool) {
	s.t.Helper()
	path := (&hosted{t: s.t, dir: dir}).file(s.box)
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return false
	}
	at := filepath.Join(s.t.TempDir(), "found.db") // opening it changes the files beside it
	for _, of := range []string{"", "-wal"} {
		content, err := os.ReadFile(path + of)
		if of != "" && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		s.must(errors.Join(err, os.WriteFile(at+of, content, 0o600)))
	}
	if made := s.says(at, tables); !strings.Contains(made, "forms") {
		s.t.Fatalf("ORG-AC31 %s there is a database without any table at the path of the lost one: %q", when, made)
	}
	if diff := isBack(s.was, uncounted(s.kept(at)), nil); diff != "" {
		s.t.Fatalf("ORG-AC31 %s there is a database at the path of the lost one that is not the whole copy:\n%s", when, diff)
	}
	return true
}

// lostIsBack is all that a restore of a lost one comes to. names is what was in the folder of
// the organizations before, without it.
func (s *story) lostIsBack(when string, names []string) {
	s.t.Helper()
	if !s.foundWhole(when, s.dir) {
		s.t.Fatalf("ORG-AC31 %s there is no database", when)
	}
	if got := s.addresses(); lostAddresses(got) != lostAddresses(addressesThen) {
		s.t.Errorf("ORG-AC31 %s its addresses are %s, want %s", when, got, addressesThen)
	}
	want := slices.Sorted(slices.Values(append(slices.Clone(names), s.box+".db")))
	if got := s.orgsFolder(); !slices.Equal(got, want) {
		s.t.Errorf("ORG-AC31 %s the folder of the organizations has %q, want %q", when, got, want)
	}
}

// TestAnOrganizationWhoseDatabaseIsGoneIsPutBack, whole, and nothing is kept of what was not
// there. The service goes on with it.
func TestAnOrganizationWhoseDatabaseIsGoneIsPutBack(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.lose()
	names, before := s.orgsFolder(), s.everything()
	said := s.isPutBackLost(names)
	for _, want := range []string{s.box, "2027-03-15 03:30", fmt.Sprint(boxForms, " forms"), fmt.Sprint(boxMessages, " messages")} {
		if !strings.Contains(said, want) {
			t.Errorf("ORG-AC31 it says %q, and not %q", said, want)
		}
	}
	if kept := s.beforeRestores(); len(kept) > 0 || strings.Contains(said, "before-restore") {
		t.Errorf("ORG-AC31 there was nothing, and a copy of it is in %q; it says %q", kept, said)
	}
	if strings.Contains(said, "cut off") {
		t.Errorf("ORG-AC31 it says %q, and no other was cut off", said)
	}
	if info, err := os.Lstat(s.file(s.box)); err != nil || info.Mode() != 0o600 {
		t.Errorf("L1 the database is %v, %v; want -rw-------", info, err)
	}
	for name, had := range before {
		if name == "service.db" {
			delete(had, "addresses")
		}
		if diff := differs(had, s.everything()[name], slices.Collect(maps.Keys(had))...); diff != "" {
			t.Errorf("ORG-AC31 %s changed:\n%s", name, diff)
		}
	}
	own := s.opens(s.box)
	s.finds(own, "zz-chair", "zz-since")
	s.must(own.Close())
	works(t, "backup", "create")
}

// TestALostOneHasItsCountsBack: what was counted for it is in the main database too, and a
// limit goes by it. A month that is full stays full.
func TestALostOneHasItsCountsBack(t *testing.T) { // ORG-AC31, ORG-AC27
	s := newStory(t)
	s.lose()
	s.does(s.main(), "DELETE FROM usage WHERE organization_id = '"+s.box+"'")
	var counted []record
	for _, m := range monthsNow {
		if m["accepted"] != "0" {
			counted = append(counted, m)
			s.puts(s.main(), "usage", record{"organization_id": s.box, "month": m["month"], "accepted": m["accepted"], "held": m["held"]})
		}
	}
	works(t, "org", "restore", s.box, s.given)
	if diff := differs(kept{ofNow: counted}, s.kept(s.file(s.box)), ofNow); diff != "" {
		t.Errorf("ORG-AC31 its counts are not those of now:\n%s", diff)
	}
}

func (s *story) isPutBackLost(names []string) (said string) {
	s.t.Helper()
	said = works(s.t, "org", "restore", s.box, s.given)
	s.lostIsBack("after it", names)
	return said
}

// TestARefusedCopyMakesNoDatabaseOfALostOne: left there, an empty one reads as an organization
// that has nothing.
func TestARefusedCopyMakesNoDatabaseOfALostOne(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.lose()
	own := func(folder string) string { return inside(t, folder, s.box+".db") }
	names, addresses, copies := s.orgsFolder(), s.addresses(), dirstate.Of(t, s.backups)
	for says, breaks := range map[string]func(folder string){
		"newer version":        func(folder string) { s.does(own(folder), "CREATE TABLE zz_next (id TEXT PRIMARY KEY)") },
		"another organization": func(folder string) { s.must(os.Rename(inside(t, folder, s.acme+".db"), own(folder))) },
		"damaged":              func(folder string) { damages(s.offices, own(folder)) },
		"has no copy":          func(folder string) { s.must(os.Remove(own(folder))) },
	} {
		folder := t.TempDir()
		s.must(os.CopyFS(folder, os.DirFS(s.given)))
		breaks(folder)
		out, errOut, code := run("org", "restore", s.box, folder)
		if code != 1 || out != "" || !strings.Contains(errOut, says) {
			t.Errorf("ORG-AC31 it ended with %d, %q and %q; want a refusal with %q", code, out, errOut, says)
		}
		if got := s.orgsFolder(); !slices.Equal(got, names) || s.addresses() != addresses || dirstate.Of(t, s.backups) != copies {
			t.Errorf("ORG-AC31 refused with %q it leaves %q, want %q; its addresses are %s, and were %s", says, got, names, s.addresses(), addresses)
		}
	}
	if said := s.isPutBackLost(names); strings.Contains(said, "cut off") {
		t.Errorf("ORG-AC31 after refusals it says %q, and none was cut off", said)
	}
}

// hasTables is whether a database that a halted command makes has its tables, and can be read.
func (s *story) hasTables(path string) bool {
	s.t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(path, "mode=ro"))
	s.must(err)
	defer db.Close()
	var n int
	return db.QueryRow("SELECT count(*) FROM filter_rules").Scan(&n) == nil
}

// TestALogWithoutItsDatabaseIsNotTouched: SQLite would take what it holds for the new
// database's, and it can be all that there still is of the lost one.
func TestALogWithoutItsDatabaseIsNotTouched(t *testing.T) { // ORG-AC31
	for _, ending := range []string{"-wal", "-journal"} {
		s := newStory(t)
		s.lose()
		names, before, copies := s.orgsFolder(), s.everything(), dirstate.Of(t, s.backups)
		beside, held := s.file(s.box)+ending, "zz-what-was-written-last"
		s.must(os.WriteFile(beside, []byte(held), 0o600))
		out, errOut, code := run("org", "restore", s.box, s.given)
		if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, beside) {
			t.Errorf("ORG-AC31 with a %s and no database it ended with %d, %q and %q; want a refusal that names it", ending, code, out, errOut)
		}
		if is, err := os.ReadFile(beside); err != nil || string(is) != held {
			t.Errorf("ORG-AC31 the %s is %q, %v; want it as it was", ending, is, err)
		}
		s.must(os.Rename(beside, filepath.Join(t.TempDir(), "kept")))
		if got, same := s.orgsFolder(), dirstate.Of(t, s.backups) == copies; !slices.Equal(got, names) || !same || s.noted() {
			t.Errorf("ORG-AC31 refused for a %s it leaves %q, want %q; the copies are as they were: %v; it is noted: %v", ending, got, names, same, s.noted())
		}
		if diff := s.changedSince(before); diff != "" {
			t.Errorf("ORG-AC31 refused for a %s it changed:\n%s", ending, diff)
		}
		if said := s.isPutBackLost(names); strings.Contains(said, "cut off") {
			t.Errorf("ORG-AC31 once the %s was moved away it says %q, and none was cut off", ending, said)
		}
	}
}

// TestADatabaseWhoseRowsAreInItsLogGetsNoPlace: somebody has it open while it is made, a program
// that looks through all files for one, and then a part of it stays in its log. The file alone,
// at the place of the lost one, would be a database without its rows.
func TestADatabaseWhoseRowsAreInItsLogGetsNoPlace(t *testing.T) { // ORG-AC31
	untilEnough(t, func(s *story) string {
		s.lose()
		names := s.orgsFolder()
		p := begins(t, "org", "restore", s.box, s.given)
		making := ""
		p.halts([]string{filepath.Dir(s.file(s.box))}, func() bool {
			for _, name := range s.orgsFolder() {
				if !slices.Contains(names, name) && strings.HasSuffix(name, ".db") {
					making = filepath.Join(filepath.Dir(s.file(s.box)), name)
				}
			}
			return making == "" || p.midway(making) || !s.hasTables(making)
		})
		if p.ended {
			return "it was not seen while it made the database"
		}
		reads, err := sql.Open("sqlite", sqlfile.Address(making, "mode=ro"))
		s.must(err)
		defer reads.Close()
		tx, err := reads.Begin()
		s.must(err)
		defer tx.Rollback()
		var n int
		s.must(tx.QueryRow("SELECT count(*) FROM forms").Scan(&n))
		if n != 0 {
			return "every row was in it already"
		}
		p.signal(syscall.SIGCONT)
		out, errOut, code := p.ends()
		if code != 1 || out != "" || !strings.Contains(errOut, "nothing was changed") {
			t.Errorf("ORG-AC31 what was made has a part in its log, and it ended with %d, %q and %q", code, out, errOut)
		}
		if got := s.orgsFolder(); !slices.Equal(got, names) {
			t.Errorf("ORG-AC31 it leaves %q, want %q", got, names)
		}
		s.must(errors.Join(tx.Rollback(), reads.Close()))
		s.isPutBackLost(names)
		return ""
	})
}

// mains is the files of the main database.
func (s *story) mains() []string { return []string{s.main(), s.main() + "-wal", s.main() + "-journal"} }

// databases is names without what SQLite has beside a database.
func databases(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool {
		return strings.HasSuffix(name, "-wal") || strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, "-journal")
	})
}

// TestALostOneIsThereWholeOrNotAtAll: at whatever step the command is looked at, or killed. Run
// again it does what is left, says which it was, and clears away what the other had begun. A
// message that was stored in between is not lost.
func TestALostOneIsThereWholeOrNotAtAll(t *testing.T) { // ORG-AC31
	type image struct {
		dir, backups, addresses string
		there, noted            bool
		beside                  int // files
	}
	var s *story
	var images []image
	var names []string
	untilEnough(t, func(one *story) string {
		s, images = one, nil
		s.lose()
		s.must(s.Close())
		names = s.orgsFolder()
		known := map[string]int{}
		looks, main, addresses := 0, "", ""
		p := begins(t, "org", "restore", s.box, s.given)
		p.halts([]string{s.dir, s.backups}, func() bool {
			looks++
			when := fmt.Sprintf("at step %d", looks)
			i := image{there: s.foundWhole(when, s.dir)}
			for _, name := range s.orgsFolder() {
				// A log left at that path by one that is killed would be taken for the next one's.
				if beside, of := strings.CutPrefix(name, s.box+".db"); of && beside != "" && !i.there {
					t.Fatalf("ORG-AC31 %s there is %s, and no database", when, name)
				}
			}
			// What is in the main database changes only with its files.
			if files := seen(t, s.mains()); files != main {
				main = files
				state := t.TempDir()
				s.must(os.CopyFS(state, os.DirFS(s.dir)))
				addresses = (&story{offices: &offices{hosted: &hosted{t: t, dir: state}, box: s.box}}).addresses()
			}
			i.addresses, i.noted = addresses, s.noted()
			// Kept are those that differ in which files there are, each with the most that SQLite had
			// beside them.
			mine, copies := s.orgsFolder(), s.inBackups()
			i.beside = len(mine) + len(copies)
			as := fmt.Sprint(i.there, i.noted, i.addresses, databases(mine), databases(copies), databases(namesIn(t, s.dir)))
			at, is := known[as]
			if is && images[at].beside >= i.beside {
				return true
			}
			i.dir, i.backups = t.TempDir(), t.TempDir()
			s.must(errors.Join(os.CopyFS(i.dir, os.DirFS(s.dir)), os.CopyFS(i.backups, os.DirFS(s.backups))))
			if is {
				images[at] = i
			} else {
				known[as] = len(images)
				images = append(images, i)
			}
			return true
		})
		if out, errOut, code := p.said(); code != 0 {
			t.Fatalf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
		}
		s.lostIsBack("after it", names)
		without := len(slices.DeleteFunc(slices.Clone(images), func(i image) bool { return i.there }))
		if without < 2 || without == len(images) {
			return fmt.Sprintf("of %d looks %d were kept before it was there and %d after it", looks, without, len(images)-without)
		}
		return ""
	})
	for n, i := range images {
		t.Run(fmt.Sprintf("%d, and it was there: %v", n+1, i.there), func(t *testing.T) {
			s := &story{offices: &offices{hosted: &hosted{t: t, dir: s.dir}, backups: s.backups, box: s.box}, given: s.given, was: s.was, since: s.since}
			s.must(errors.Join(os.RemoveAll(s.dir), os.RemoveAll(s.backups), os.CopyFS(s.dir, os.DirFS(i.dir)), os.CopyFS(s.backups, os.DirFS(i.backups))))
			s.at(later.Add(time.Minute))
			if i.there {
				s.puts(s.file(s.box), "submissions", record{"id": "m-between", "form_id": "f-stays", "data": `{"message":"zz-between"}`})
			}
			out, errOut, code := run("org", "restore", s.box, s.given)
			if code != 0 || errOut != "" {
				t.Fatalf("ORG-AC31 run again it ended with %d, %q and %q", code, out, errOut)
			}
			if i.there && strings.Contains(out, "nothing was changed") || !i.there && strings.Contains(out, "in place") ||
				i.there && lostAddresses(i.addresses) != lostAddresses(addressesThen) && !strings.Contains(out, "in place") {
				t.Errorf("ORG-AC31 the database was there: %v, its addresses were %s, and run again it says %q", i.there, i.addresses, out)
			}
			came := !i.there
			for _, one := range append(slices.Collect(maps.Values(s.copiesSince())), s.kept(s.file(s.box))) {
				came = came || slices.ContainsFunc(one["submissions"], func(r record) bool { return r["id"] == "m-between" })
			}
			if live := s.says(s.file(s.box), "SELECT id FROM submissions WHERE id = 'm-between'") != ""; live != (i.there && i.noted) {
				t.Errorf("ORG-AC31 it was in place: %v, and not at its end: %v; run again, the message that came in between is still there: %v", i.there, i.noted, live)
			} else if live {
				s.saysItIsFinished(out, "")
			}
			if !came {
				t.Errorf("ORG-AC31 the message that came after it was killed is nowhere; there are %q", s.inBackups())
			}
			s.does(s.file(s.box), "DELETE FROM submissions WHERE id = 'm-between'")
			s.lostIsBack("run again", names)
		})
	}
}

// TestADatabaseThatCameMeanwhileIsNotTouched: somebody found the lost file and put it there while
// the command was at work, whenever it had done something and went on to a database. The command
// says so, and leaves nothing of its own.
func TestADatabaseThatCameMeanwhileIsNotTouched(t *testing.T) { // ORG-AC31
	first := newStory(t)
	first.lose()
	first.must(first.Close())
	at := t.TempDir()
	first.must(os.CopyFS(at, os.DirFS(first.dir)))
	names, meanwhile := first.orgsFolder(), 0
	theirs := []byte(strings.Repeat("somebody's ", 1000))
	for n := 1; ; n++ {
		s := *first
		s.hosted = &hosted{t: t, dir: t.TempDir()}
		s.must(os.CopyFS(s.dir, os.DirFS(at)))
		t.Setenv("HOSTED_DIR", s.dir)
		addresses := s.addresses()
		steps, came, begun, last := 0, false, false, ""
		// A step is another file that is there, or gone, or the turn of the main database, seen as the
		// next file is opened or written to.
		step := func(string) bool {
			if came {
				return false
			}
			is := fmt.Sprint(namesIn(t, s.dir), s.orgsFolder(), s.inBackups(), turnAt(t, s.main()) != nil)
			if is == last {
				return false
			}
			last = is
			if steps++; steps < n {
				return false
			}
			// It takes its place in one step, and never that of another.
			begun = len(s.orgsFolder()) > len(names)
			other := filepath.Join(t.TempDir(), "found.db")
			s.must(os.WriteFile(other, theirs, 0o600))
			if err := os.Link(other, s.file(s.box)); errors.Is(err, fs.ErrExist) {
				steps = -1000 // the restored one is there
				return false
			} else {
				s.must(err)
			}
			came = true
			return false
		}
		var out, errOut string
		var code int
		moments{commit: step, open: func(path string) error {
			if path != s.main() { // which a step opens itself
				step(path)
			}
			return nil
		}}.during(func() {
			out, errOut, code = run("org", "restore", s.box, s.given)
		})
		if !came {
			if code != 0 {
				t.Fatalf("ORG-AC31 nothing came meanwhile, and it ended with %d, %q and %q", code, out, errOut)
			}
			break
		}
		when := fmt.Sprintf("with one that came at step %d", n)
		if content, err := os.ReadFile(s.file(s.box)); err != nil || string(content) != string(theirs) {
			t.Fatalf("ORG-AC31 %s it is not as it came: %d bytes, %v", when, len(content), err)
		}
		if code != 1 || out != "" || !strings.HasPrefix(errOut, "Error") {
			t.Errorf("ORG-AC31 %s it ended with %d, %q and %q; want an error", when, code, out, errOut)
		}
		if begun {
			meanwhile++
			if !strings.Contains(errOut, "meanwhile") {
				t.Errorf("ORG-AC31 %s it says %q, and not that one came meanwhile", when, errOut)
			}
		}
		if got := s.addresses(); got != addresses {
			t.Errorf("ORG-AC31 %s its addresses are %s, and were %s", when, got, addresses)
		}
		s.must(os.Remove(s.file(s.box)))
		if got := s.orgsFolder(); !slices.Equal(got, names) {
			t.Errorf("ORG-AC31 %s it leaves %q, want %q", when, got, names)
		}
		if s.noted() {
			t.Errorf("ORG-AC31 %s it is noted as cut off, and it was not", when)
		}
		if n > 1 && meanwhile != 1 {
			continue // it is as the one before
		}
		if said := s.isPutBackLost(names); strings.Contains(said, "in place") || strings.Contains(said, "cut off") {
			t.Errorf("ORG-AC31 %s nothing was put back, and the next one says %q", when, said)
		}
	}
	if meanwhile == 0 && !t.Failed() {
		t.Error("none came once the command had begun its own, so this tests little")
	}
}

// TestALostOneWhoseQuestionsAreRefused: a failure takes nothing away that is there. It says
// whether the copy is in place, and run again it does the rest.
func TestALostOneWhoseQuestionsAreRefused(t *testing.T) { // ORG-AC31
	first := newStory(t)
	first.lose()
	first.must(first.Close())
	at := t.TempDir()
	first.must(os.CopyFS(at, os.DirFS(first.dir)))
	names := first.orgsFolder()
	for _, of := range []string{"the main database", "the organization's"} {
		for n := 1; ; n++ {
			s := *first
			s.hosted = &hosted{t: t, dir: t.TempDir()}
			s.must(os.CopyFS(s.dir, os.DirFS(at)))
			t.Setenv("HOSTED_DIR", s.dir)
			path := s.main()
			if of != "the main database" {
				path = s.file(s.box)
			}
			when := fmt.Sprintf("with question %d to %s refused, and all after it,", n, of)
			var out, errOut string
			var code int
			asked := dbfail.WatchFile(t, path).During(func(at int) bool { return at >= n }, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
			if asked < n { // of a file that is made elsewhere nothing may be asked at its path
				if of == "the main database" && n < 3 {
					t.Fatalf("it asks %s %d times: this does not reach it", of, asked)
				}
				break
			}
			if n > 40 {
				t.Fatalf("it asks %s more than %d times", of, n)
			}
			there := s.foundWhole(when, s.dir)
			known := !strings.Contains(errOut, "not known")
			if code != 1 || out != "" || known && (strings.Contains(errOut, "in place") != there || strings.Contains(errOut, "nothing was changed") && there) {
				t.Errorf("ORG-AC31 %s it is there: %v, and the command ended with %d, %q and %q", when, there, code, out, errOut)
			}
			works(t, "org", "restore", s.box, s.given)
			s.lostIsBack(when+" and run again", names)
		}
	}
}

// TestALostOneInPlaceWhoseAddressesAreNot: the main database refuses its write once the file is
// there. The file stays, the command says that it is in place, and run again it does the rest.
func TestALostOneInPlaceWhoseAddressesAreNot(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.lose()
	names, refused := s.orgsFolder(), 0
	var out, errOut string
	var code int
	refusesCommits(func(path string) bool {
		if _, err := os.Lstat(s.file(s.box)); path != s.main() || err != nil {
			return false
		}
		refused++
		return true
	}, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
	if refused == 0 {
		t.Fatalf("no write of the main database was refused once the file was there, so this tests nothing: %d, %q, %q", code, out, errOut)
	}
	if !s.foundWhole("with its addresses refused", s.dir) {
		t.Fatalf("ORG-AC31 the file that was in place is gone, and it says %q", errOut)
	}
	if code != 1 || out != "" || !strings.Contains(errOut, "in place") || strings.Contains(errOut, "nothing was changed") || !strings.Contains(errOut, "same command again") {
		t.Errorf("ORG-AC31 it ended with %d, %q and %q; want that the copy is in place, and what to do next", code, out, errOut)
	}
	if said := s.isPutBackLost(names); !strings.Contains(said, "in place") {
		t.Errorf("ORG-AC31 run again it says %q, and not that the copy was in place", said)
	}
}

// TestALostOneWhoseWriteIsNotMade: the disk refuses the last step of a write to a database of it,
// wherever that is made. Nothing is there then, nor anything of it.
func TestALostOneWhoseWriteIsNotMade(t *testing.T) { // ORG-AC31
	first := newStory(t)
	first.lose()
	first.must(first.Close())
	at := t.TempDir()
	first.must(os.CopyFS(at, os.DirFS(first.dir)))
	names := first.orgsFolder()
	for n := 1; ; n++ {
		s := *first
		s.hosted = &hosted{t: t, dir: t.TempDir()}
		s.must(os.CopyFS(s.dir, os.DirFS(at)))
		t.Setenv("HOSTED_DIR", s.dir)
		asked := 0
		var out, errOut string
		var code int
		refusesCommits(func(path string) bool {
			if filepath.Dir(path) != filepath.Dir(s.file(s.box)) {
				return false
			}
			asked++
			return asked == n
		}, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
		if asked < n {
			if n == 1 {
				t.Fatal("it writes to no database in the folder of the organizations, so this tests nothing")
			}
			s.lostIsBack("with none refused", names)
			return
		}
		when := fmt.Sprintf("with write %d refused", n)
		if there := s.foundWhole(when, s.dir); there {
			t.Logf("%s it is there all the same", when) // one after it was in place
			continue
		}
		if code != 1 || out != "" || strings.Contains(errOut, "in place") || strings.Contains(errOut, "not known") {
			t.Errorf("ORG-AC31 %s it ended with %d, %q and %q; want an error, and that it is not there", when, code, out, errOut)
		}
		if got := s.orgsFolder(); !slices.Equal(got, names) {
			t.Errorf("ORG-AC31 %s it leaves %q, want %q", when, got, names)
		}
	}
}

// TestTheRoundWhileALostOneIsPutBack: an address of a form that comes back is not taken back for
// a database that has not got it yet.
func TestTheRoundWhileALostOneIsPutBack(t *testing.T) { roundMeanwhile(t, true) } // ORG-AC31, ORG-AC19

// TestARestoreStopsWhereItCanNotTell: a note of an earlier one that can't be read, and a
// file that is a database in use, which has a part of itself in its log.
func TestARestoreStopsWhereItCanNotTell(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	given := o.copies()
	o.goesOn()
	o.must(os.WriteFile(cutPath(o.dir, o.box), []byte("{"), 0o600))
	o.failsToPutBack(given, "the note of an earlier restore")
	o.must(os.Remove(cutPath(o.dir, o.box)))

	inUse := inside(t, given, o.box+".db")
	o.must(os.WriteFile(inUse+"-wal", []byte("more"), 0o600))
	o.failsToPutBack(given, "is not a copy: it is a database in use")
	o.failsToPutBack(inUse, "is not a copy: it is a database in use")
}

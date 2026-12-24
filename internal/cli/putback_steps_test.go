package cli

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/dbfail"
	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// "formward org restore" while others are at work, and killed at each of its steps. A step is
// seen from outside (stepped_test.go), so these hold however it is done.

// story is Boxworks before and after a restore that a test does step by step.
type story struct {
	*offices
	given string
	was   kept // of the copy
	since kept // what there is until it is put back
}

// madeStory is the folders that every story gets a copy of: of the service, and of its copies.
var madeStory struct {
	dir, copies string
	story
}

func newStory(t *testing.T) *story {
	t.Helper()
	if madeStory.dir == "" {
		s := &story{offices: newOffices(t)}
		s.was = s.kept(s.file(s.box))
		s.given = filepath.Base(s.copies())
		s.goesOn()
		s.since = content(s.kept(s.file(s.box)))
		s.must(s.Close())
		dir, err := os.MkdirTemp(os.Getenv(forThisRun), "story-")
		s.must(errors.Join(err, os.CopyFS(filepath.Join(dir, "service"), os.DirFS(s.dir)), os.CopyFS(filepath.Join(dir, "copies"), os.DirFS(s.backups))))
		madeStory.dir, madeStory.copies, madeStory.story = filepath.Join(dir, "service"), filepath.Join(dir, "copies"), *s
	}
	s := madeStory.story
	backups := filepath.Join(t.TempDir(), "copies")
	s.offices = s.in(t, madeStory.dir, backups, later)
	s.must(os.CopyFS(backups, os.DirFS(madeStory.copies)))
	s.given = filepath.Join(backups, s.given)
	return &s
}

// state is whether Boxworks is as before or as after it, and fails when it is neither.
func (s *story) state(when string, is kept) (put bool) {
	s.t.Helper()
	old := differs(s.since, content(is))
	if old == "" {
		return false
	}
	if diff := isBack(s.was, is, monthsNow); diff != "" {
		s.t.Fatalf("ORG-AC31 %s Boxworks is neither as before:\n%s\nnor as the copy has it:\n%s", when, old, diff)
	}
	return true
}

// untilEnough does something over with a new story, up to five times: on a busy computer the
// command can go so far between two looks that a moment this is about goes by. do says what it
// missed.
func untilEnough(t *testing.T, do func(s *story) (missed string)) {
	t.Helper()
	missed := ""
	for range 5 {
		if missed = do(newStory(t)); missed == "" || t.Failed() {
			return
		}
	}
	t.Fatalf("five times %s, so this tests little", missed)
}

// midway is whether the command was halted within a write to one of these, where a reader waits
// for the end of it: of a program that goes on that is a moment, and nothing is asked of it.
func midway(t *testing.T, paths ...string) bool {
	t.Helper()
	for _, path := range paths {
		db, err := sql.Open("sqlite", "file:"+path+"?mode=rw&_pragma=busy_timeout(0)")
		if err != nil {
			t.Fatal(err)
		}
		var n int
		err = errors.Join(db.QueryRow("SELECT count(*) FROM sqlite_master").Scan(&n), db.Close())
		var coded interface{ Code() int }
		if errors.As(err, &coded) && (dbconn.Busy(err) || coded.Code() == 15) { // SQLITE_PROTOCOL
			return true
		} else if err != nil {
			t.Fatal(err)
		}
	}
	return false
}

// without leaves one message out.
func without(k kept, message string) kept {
	out := content(k)
	out["submissions"] = slices.DeleteFunc(slices.Clone(out["submissions"]), func(r record) bool { return r["id"] == message })
	return out
}

// copiesSince is every database in the folder for copies that no copy of the service has, by its
// path below that folder.
func (s *story) copiesSince() map[string]kept {
	s.t.Helper()
	out := map[string]kept{}
	s.must(filepath.WalkDir(s.backups, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && strings.HasPrefix(d.Name(), wholeName):
			return filepath.SkipDir
		case strings.HasSuffix(path, ".db"):
			out[strings.TrimPrefix(path, s.backups+"/")] = nil
		}
		return nil
	}))
	for name := range out {
		if !strings.HasPrefix(name, ".") { // one that is not finished may be anything
			out[name] = s.kept(filepath.Join(s.backups, name))
		}
	}
	return out
}

// TestARestoreThatIsKilled leaves the old or the new, whole, at whatever step. Run again it says
// which of them it had come to, and ends with all of it done. What was there, and what came in
// between, is not lost.
func TestARestoreThatIsKilled(t *testing.T) { // ORG-AC31
	var s *story
	type image struct {
		dir, backups, addresses string
		put, noted              bool
		names                   []string
	}
	var images []image
	untilEnough(t, func(one *story) string {
		s = one
		s.must(s.Close()) // the files are copied and put back below, and a service would have them open
		images = nil
		known := map[string]bool{}
		looks := 0
		p := begins(t, "org", "restore", s.box, s.given)
		p.halts([]string{s.dir, s.backups}, func() bool {
			looks++
			// It is looked at in a copy, as the next program finds it: a halted one keeps its locks.
			i := image{names: s.inBackups()}
			left := &story{offices: &offices{hosted: &hosted{t: t, dir: t.TempDir()}, box: s.box}, was: s.was, since: s.since}
			for _, path := range []string{s.main(), s.file(s.box)} {
				to := filepath.Join(left.dir, strings.TrimPrefix(path, s.dir))
				s.must(os.MkdirAll(filepath.Dir(to), 0o700))
				for _, of := range []string{"", "-wal"} {
					content, err := os.ReadFile(path + of)
					if errors.Is(err, fs.ErrNotExist) {
						continue
					}
					s.must(errors.Join(err, os.WriteFile(to+of, content, 0o600)))
				}
			}
			i.put, i.addresses = left.state(fmt.Sprintf("killed at step %d", looks), left.kept(left.file(s.box))), left.addresses()
			i.noted = s.noted()
			if as := fmt.Sprint(i.put, i.addresses, i.names, i.noted); !known[as] {
				known[as] = true
				i.dir, i.backups = t.TempDir(), t.TempDir()
				s.must(errors.Join(os.CopyFS(i.dir, os.DirFS(s.dir)), os.CopyFS(i.backups, os.DirFS(s.backups))))
				images = append(images, i)
			}
			return true
		})
		out, errOut, code := p.said()
		if code != 0 {
			t.Fatalf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
		}
		olds, news := 0, 0
		for _, i := range images {
			if i.put {
				news++
			} else {
				olds++
			}
		}
		if olds < 2 || news < 1 {
			return fmt.Sprintf("of %d looks %d were kept before the write and %d after it", looks, olds, news)
		}
		return ""
	})
	for n, i := range images {
		t.Run(fmt.Sprintf("%d, and it was put back: %v", n+1, i.put), func(t *testing.T) {
			s := &story{offices: &offices{hosted: &hosted{t: t, dir: s.dir}, backups: s.backups, box: s.box}, given: s.given, was: s.was, since: s.since}
			s.must(errors.Join(os.RemoveAll(s.dir), os.RemoveAll(s.backups), os.CopyFS(s.dir, os.DirFS(i.dir)), os.CopyFS(s.backups, os.DirFS(i.backups))))
			s.at(later.Add(time.Minute))
			s.puts(s.file(s.box), "submissions", record{"id": "m-between", "form_id": "f-stays", "data": `{"message":"zz-between"}`})
			out, errOut, code := run("org", "restore", s.box, s.given)
			if code != 0 || errOut != "" {
				t.Fatalf("ORG-AC31 run again it ended with %d, %q and %q", code, out, errOut)
			}
			for _, says := range []struct {
				words string
				must  bool // or may
				may   bool
			}{
				{"cut off", len(i.names) > 1 && (!i.put || i.addresses != addressesThen), true},
				{"nothing was changed", !i.put && len(i.names) > 1, !i.put},
				{"in place", i.put && i.addresses != addressesThen, i.put},
			} {
				if has := strings.Contains(out, says.words); says.must && !has || has && !says.may {
					t.Errorf("ORG-AC31 it was put back: %v, its addresses were %s, and in the folder were %q; run again it says %q, and %q in it: %v", i.put, i.addresses, i.names, out, says.words, has)
				}
			}
			is := s.kept(s.file(s.box))
			if diff := isBack(s.was, without(is, "m-between"), monthsNow); diff != "" {
				t.Errorf("ORG-AC31 run again, Boxworks is not what the copy has:\n%s", diff)
			}
			if got := s.addresses(); got != addressesThen {
				t.Errorf("ORG-AC31 its addresses are %s, want %s", got, addressesThen)
			}
			had, came := false, slices.ContainsFunc(is["submissions"], func(r record) bool { return r["id"] == "m-between" })
			for _, one := range s.copiesSince() {
				if one == nil {
					continue
				}
				had = had || differs(s.since, without(one, "m-between")) == ""
				came = came || slices.ContainsFunc(one["submissions"], func(r record) bool { return r["id"] == "m-between" })
			}
			// One that has its copy in place and is not at its end is finished, and not made again.
			if live := slices.ContainsFunc(is["submissions"], func(r record) bool { return r["id"] == "m-between" }); live != (i.put && i.noted) {
				t.Errorf("ORG-AC31 it was put back: %v, and not at its end: %v; run again, the message that came in between is still there: %v", i.put, i.noted, live)
			} else if live {
				s.saysItIsFinished(out, s.replaced(out, s.given))
			}
			if !had || !came {
				t.Errorf("ORG-AC31 what was there until then is in a copy: %v; the message that came after it was killed is anywhere: %v; there are %q", had, came, s.inBackups())
			}
		})
	}
}

// noted is whether there is a note of a restore that is not at its end.
func (s *story) noted() bool {
	s.t.Helper()
	_, err := os.Lstat(cutPath(s.dir, s.box))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.t.Fatal(err)
	}
	return err == nil
}

// saysItIsFinished: the rest of an earlier restore is done, and no other was made. kept is the
// copy of what that one replaced, "" where there was nothing.
func (s *story) saysItIsFinished(said, kept string) {
	s.t.Helper()
	for _, want := range []string{"in place", "second time", "same command", kept} {
		if !strings.Contains(said, want) {
			s.t.Errorf("ORG-AC31 the rest of an earlier restore was done, and it says %q, and not %q", said, want)
		}
	}
	if strings.Contains(said, "Put back organization") || strings.Contains(said, "came back") {
		s.t.Errorf("ORG-AC31 the rest of an earlier restore was done and no more, and it says %q", said)
	}
	if s.noted() {
		s.t.Error("ORG-AC31 the rest of an earlier restore was done, and it is still noted as cut off")
	}
}

// writes stores a message as a visitor's is, or is told at once that somebody else has the turn.
func (s *story) writes(db *sql.DB, id string) (thanked bool) {
	s.t.Helper()
	err := func() error {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		for _, one := range []string{
			"INSERT INTO submissions (id, form_id, data) VALUES ('" + id + `', 'f-stays', '{"message":"zz"}')`,
			"UPDATE tally SET accepted = accepted + 1 WHERE month = '2027-03'",
		} {
			if _, err := tx.Exec(one); err != nil {
				return err
			}
		}
		return tx.Commit()
	}()
	if err != nil && !dbconn.Busy(err) {
		s.t.Fatalf("ORG-AC31 a visitor's message meanwhile: %v", err)
	}
	return err == nil
}

// TestAVisitorWhileAnOrganizationIsPutBack: whoever was told that their message is stored finds
// it there afterwards, or in the copy of what was replaced, and it is counted. At some moments
// they have to try again. Whoever reads sees the old or the new, and never some of each.
func TestAVisitorWhileAnOrganizationIsPutBack(t *testing.T) { // ORG-AC31
	untilEnough(t, func(s *story) string {
		db, err := sql.Open("sqlite", "file:"+s.file(s.box)+"?mode=rw&_pragma=busy_timeout(0)&_pragma=foreign_keys(1)&_txlock=immediate")
		s.must(err)
		defer db.Close()
		rowsOf(t, db) // it stays open, as the service has it: whoever comes first makes its log ready
		var thanked []string
		n, refused, put := 0, 0, false
		p := begins(t, "org", "restore", s.box, s.given)
		p.halts([]string{s.dir, s.backups}, func() bool {
			if midway(t, s.file(s.box)) {
				return true
			}
			n++
			// Without the visitors' own, and with the counts as they were without them.
			is := rowsOf(t, db)
			for _, r := range is[ofNow] {
				if r["month"] == "2027-03" {
					r["accepted"] = "8"
				}
			}
			for _, id := range thanked {
				is = without(is, id)
			}
			if now := s.state(fmt.Sprintf("read at step %d", n), is); put && !now {
				t.Error("ORG-AC31 whoever reads sees the old after the new")
			} else {
				put = now
			}
			if id := fmt.Sprint("m-v", n); s.writes(db, id) {
				thanked = append(thanked, id)
			} else {
				refused++
			}
			return true
		})
		out, errOut, code := p.said()
		if code != 0 {
			t.Fatalf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
		}
		there := s.says(s.file(s.box), "SELECT id FROM submissions") + " " +
			s.says(s.fileOf(s.replaced(out, s.given), s.box), "SELECT id FROM submissions")
		for _, id := range thanked {
			if !slices.Contains(strings.Fields(there), id) {
				t.Errorf("ORG-AC31 the message %s was stored, and is neither there nor in the copy of what was replaced", id)
			}
		}
		if got, want := s.says(s.file(s.box), "SELECT accepted FROM tally WHERE month = '2027-03'"), fmt.Sprint(8+len(thanked)); got != want {
			t.Errorf("ORG-AC31 %s messages are counted, want %s", got, want)
		}
		if len(thanked) < 1 || refused < 1 {
			return fmt.Sprintf("of %d visitors %d were thanked and %d refused", n, len(thanked), refused)
		}
		return ""
	})
}

// outside is the mail server and the chat of an organization. It keeps what it is given.
type outside struct {
	mu   sync.Mutex
	told []string
}

func (o *outside) take(what string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.told = append(o.told, what)
	return nil
}

func (o *outside) all() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(slices.Sorted(slices.Values(o.told)), ", ")
}

func (o *outside) SendNotification(f store.Form, m store.Submission) error {
	return o.take("email " + f.EmailTo + " " + m.ID)
}
func (o *outside) SendLetter(to, _ string, _ letter.Letter) error { return o.take("letter " + to) }

type chat struct{ *outside }

func (c chat) Send(f store.Form, m store.Submission) error {
	return c.take("chat " + f.WebhookURL + " " + m.ID)
}

// background is what the service does of itself, for Boxworks alone.
type background struct {
	*ofservice.Background
	*outside
	settled func()
}

func (s *story) background() background {
	s.t.Helper()
	// Another program beside the commands.
	main, err := service.Open(s.dir)
	s.must(err)
	main.Now = func() time.Time { return now() }
	work := new(underway.Work)
	main.Work = work
	all := orgs.New(orgs.Options{Dir: s.dir, Limits: orgs.Limits{Open: 3, Idle: time.Hour, Connections: 2}, Work: work,
		Now: main.Now, IDs: func() ([]string, error) { return []string{s.box}, nil },
		Ready: func(o *orgs.Org) error { o.Store.DB().SetMaxIdleConns(0); return nil }})
	main.DB().SetMaxIdleConns(0) // so that whoever watches the file sees each question
	told := new(outside)
	b := background{outside: told, settled: func() {
		ctx, done := context.WithTimeout(context.Background(), support.Hangs)
		defer done()
		if left := work.Wait(ctx); len(left) > 0 {
			s.t.Errorf("after %v these are under way: %v", support.Hangs, left)
		}
	}}
	b.Background = ofservice.NewBackground(ofservice.BackgroundOptions{Main: main, Orgs: all, Work: work, Now: main.Now, Webhook: chat{told},
		Emails: func(string) ofservice.Emails { return told }})
	s.t.Cleanup(func() {
		work.Stop()
		b.settled()
		if err := errors.Join(all.Close(), main.Close()); err != nil {
			s.t.Error(err)
		}
	})
	return b
}

// allows is how many messages a month Boxworks has.
func (s *story) allows(messages string) {
	s.t.Helper()
	works(s.t, "org", "extra", s.box, "messages="+messages, "until=2030-12-31", "why=zz")
}

// TestAfterARestoreNothingOfTheCopyGoesOut: what was owed when it was made is told to nobody. What
// waited then goes in as ever, the oldest first, counts in the month in which it began to wait,
// and is told of. The rest goes when its month is over.
func TestAfterARestoreNothingOfTheCopyGoesOut(t *testing.T) { // ORG-AC31, ORG-AC20, ORG-AC23, ORG-AC27
	s := newStory(t)
	s.allows("8")
	s.putsBack(s.given)
	b := s.background()
	round := func() {
		t.Helper()
		b.LookAtChanges(context.Background())
		b.Round(context.Background())
		b.settled()
	}
	const where = `SELECT id || ':' || CASE is_held WHEN 0 THEN 'in' WHEN 1 THEN 'held' ELSE 'waits' END FROM submissions
		UNION ALL SELECT id || ':' || CASE waits_until WHEN '' THEN 'in' ELSE 'waits' END FROM waitlist_entries ORDER BY 1`
	is := func(when, want, told string) {
		t.Helper()
		if got := s.says(s.file(s.box), where); got != want {
			t.Errorf("ORG-AC31 %s there is %s, want %s", when, got, want)
		}
		if got := b.all(); got != told {
			t.Errorf("ORG-AC31 %s these were told: %q, want %q", when, got, told)
		}
	}
	round()
	is("with a full month", "m-back:in m-held:held m-in:in m-owed:in m-waits:waits s-in:in s-owed:in s-waits:waits", "")
	if got := s.addresses(); got != addressesThen {
		t.Errorf("ORG-AC31 after the round its addresses are %s, want %s", got, addressesThen)
	}
	own := s.opens(s.box)
	if left, err := own.NextPendingDeliveries(10); err != nil || len(left) > 0 {
		t.Errorf("ORG-AC31 %d emails to a waitlist are still to be sent, %v", len(left), err)
	}
	s.must(own.Close())

	s.allows("9")
	round()
	told := "chat https://hook.example/zz m-waits, email eve@people.example m-waits"
	is("with room for one", "m-back:in m-held:held m-in:in m-owed:in m-waits:in s-in:in s-owed:in s-waits:waits", told)
	if got := s.says(s.file(s.box), "SELECT accepted FROM tally WHERE month = '2027-03'"); got != "9" {
		t.Errorf("ORG-AC27 %s are counted in the month it began to wait in, want 9", got)
	}
	s.at(time.Date(2027, time.April, 12, 3, 30, 0, 0, time.UTC))
	s.must(s.RoundDone(now().Add(-24 * time.Hour)))
	round()
	is("a month later", "m-back:in m-in:in m-owed:in m-waits:in s-in:in s-owed:in", told)
}

// TestTheRoundWhileAnOrganizationIsPutBack: the restore comes at each moment of a night's round,
// between two of its questions. The two are done one after the other: nothing of the copy is let
// in, deleted or told of by what the round read before it, and no address of it is taken back.
func TestTheRoundWhileAnOrganizationIsPutBack(t *testing.T) { // ORG-AC31, ORG-AC23, ORG-AC19
	roundMeanwhile(t, false)
}

// roundMeanwhile is a restore at each moment of a round, also of one whose database is lost:
// that one the round can't open until it is back, and says so.
func roundMeanwhile(t *testing.T, lost bool) {
	first, months, room, moments := newStory(t), monthsNow, "8", 5
	if lost {
		months, room, moments = nil, "0", 2 // nobody has the counts of a lost file
	}
	first.allows(room)
	first.must(first.Close())
	// Some of what is there now is due to go, and nothing of the copy is.
	first.puts(first.file(first.box), "submissions", record{"id": "m-old", "form_id": "f-stays", "data": "{}", "is_held": "2", "notified": "0",
		"created_at": "2027-02-10 03:04:05", "waits_until": "2027-03-10 03:04:05"})
	if lost {
		first.lose()
	}
	at := t.TempDir()
	first.must(errors.Join(os.CopyFS(at, os.DirFS(first.dir))))
	for n := 1; ; n++ {
		s := *first
		s.hosted = &hosted{t: t, dir: t.TempDir()}
		s.must(os.CopyFS(s.dir, os.DirFS(at)))
		t.Setenv("HOSTED_DIR", s.dir)
		s.backups = t.TempDir()
		t.Setenv("BACKUP_LOCAL_DIR", s.backups)
		b := s.background()
		asked := dbfail.WatchFile(t, s.main())
		var p *process
		all := 0
		night := logged(t, func() {
			all = asked.During(func(at int) bool {
				if at == n {
					p = begins(t, "org", "restore", s.box, s.given)
					p.endsSoon(time.Second)
				}
				return false
			}, func() { b.Round(context.Background()); b.settled() })
		})
		if p == nil { // it has no such moment
			if n <= moments {
				t.Fatalf("the round asks the main database %d times, so this tests little", all)
			}
			break
		}
		if out, errOut, code := p.ends(); code != 0 {
			t.Fatalf("ORG-AC31 at moment %d it ended with %d, %q and %q", n, code, out, errOut)
		}
		is := s.kept(s.file(s.box))
		if lost {
			is = uncounted(is)
		}
		if diff := isBack(s.was, is, months); diff != "" {
			t.Errorf("ORG-AC31 put back at moment %d of a round, Boxworks is not what the copy has:\n%s", n, diff)
		}
		if got := s.addresses(); got != addressesThen && !lost || lost && lostAddresses(got) != lostAddresses(addressesThen) {
			t.Errorf("ORG-AC31 at moment %d its addresses are %s, want %s", n, got, addressesThen)
		}
		if got := b.all(); got != "" {
			t.Errorf("ORG-AC31 at moment %d these were told: %s", n, got)
		}
		// Whoever has a database open can't write where another program made or dropped a table of it.
		if !lost && !strings.Contains(night, " failed 0,") {
			t.Errorf("ORG-AC31 put back at moment %d, the round itself failed: %s", n, night)
		}
	}
}

// TestTwoRestoresAtOnce are done one after the other: what is there is one of the two, whole, and
// the copy that each keeps is what it replaced.
func TestTwoRestoresAtOnce(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.at(later.Add(time.Hour))
	second := s.copies() // of what there is now
	s.does(s.file(s.box), "DELETE FROM submissions", "DELETE FROM waitlists")
	p, q := begins(t, "org", "restore", s.box, s.given), begins(t, "org", "restore", s.box, second)
	said := map[*process]string{}
	for _, one := range []*process{p, q} {
		out, errOut, code := one.ends()
		if code != 0 {
			t.Fatalf("ORG-AC31 one of two ended with %d, %q and %q", code, out, errOut)
		}
		if strings.Contains(out, "cut off") {
			t.Errorf("ORG-AC31 one of two at once says %q, and none was cut off", out)
		}
		said[one] = out
	}
	is := s.kept(s.file(s.box))
	first := isBack(s.was, is, monthsNow)
	last, before, addresses := p, q, addressesThen
	replaced := s.since // by whoever came last: what the other had put there
	if first != "" {
		if diff := isBack(s.since, is, monthsNow); diff != "" {
			t.Fatalf("ORG-AC31 after two at once Boxworks is neither\n%s\nnor\n%s", first, diff)
		}
		last, before, replaced = q, p, s.was
		addresses = "f-back:1 f-half:1 f-lost:1 f-making:0 f-new:0 f-stays:0 w-back:1 w-new:0 w-stays:0"
	}
	if got := s.addresses(); got != addresses {
		t.Errorf("ORG-AC31 after two at once its addresses are %s, want %s", got, addresses)
	}
	if diff := isBack(replaced, s.kept(s.fileOf(s.kepts(said[last]), s.box)), monthsNow); diff != "" {
		t.Errorf("ORG-AC31 the second one kept not what the first had put there:\n%s", diff)
	}
	if rows := s.kept(s.fileOf(s.kepts(said[before]), s.box)); len(rows["submissions"]) != 0 || len(rows["waitlists"]) != 0 {
		t.Errorf("ORG-AC31 the first one kept not what was there before both: %v", rows["submissions"])
	}
}

// kepts is replaced, for a command that was given either copy.
func (s *story) kepts(said string) string {
	s.t.Helper()
	return s.replaced(said, filepath.Join(s.backups, wholeName))
}

// TestACopyOfTheServiceWhileAnOrganizationIsPutBack has the organization as before or as after it,
// and an address for every form in it.
func TestACopyOfTheServiceWhileAnOrganizationIsPutBack(t *testing.T) { // ORG-AC31
	untilEnough(t, func(s *story) string {
		open := s.opens(s.box) // by the service, or who reads waits for a halted program
		defer open.Close()
		var beside []*process
		names := ""
		p := begins(t, "org", "restore", s.box, s.given)
		p.halts([]string{s.dir, s.backups}, func() bool {
			if midway(t, s.main(), s.file(s.box)) {
				return true
			}
			// One each time that it has done something with the addresses or the folder.
			if is := s.addresses() + fmt.Sprint(len(s.inBackups())-len(s.whole()), s.state("beside a copy", s.kept(s.file(s.box)))); is != names && len(beside) < 3 {
				names = is
				s.at(later.Add(time.Duration(len(beside)+1) * time.Minute))
				one := begins(t, "backup", "create")
				one.endsSoon(300 * time.Millisecond) // most wait for the halted one
				beside = append(beside, one)
			}
			return true
		})
		if out, errOut, code := p.said(); code != 0 {
			t.Fatalf("ORG-AC31 it ended with %d, %q and %q", code, out, errOut)
		}
		for _, one := range beside {
			if out, errOut, code := one.ends(); code != 0 {
				t.Fatalf("ORG-AC31 a copy beside it ended with %d, %q and %q", code, out, errOut)
			}
		}
		for _, name := range s.whole() {
			folder := filepath.Join(s.backups, name)
			if folder == s.given {
				continue
			}
			box := s.kept(inside(t, folder, s.box+".db"))
			s.state("in a copy", box)
			addresses := strings.Fields(s.says(filepath.Join(folder, "service.db"), "SELECT id FROM addresses"))
			for _, form := range strings.Fields(box.ids("forms") + " " + box.ids("waitlists")) {
				if !slices.Contains(addresses, form) {
					t.Errorf("ORG-AC31 in a copy that was made meanwhile %s has no address", form)
				}
			}
		}
		if len(beside) < 2 {
			return fmt.Sprintf("%d copies were made beside it", len(beside))
		}
		return ""
	})
}

// TestARestoreWhoseQuestionsAreRefused says so, and nothing is changed: the old is there, whole,
// or, where it was in place, the new. Run again it does all of it.
func TestARestoreWhoseQuestionsAreRefused(t *testing.T) { // ORG-AC31
	first := newStory(t)
	first.must(first.Close())
	at := t.TempDir()
	first.must(os.CopyFS(at, os.DirFS(first.dir)))
	for _, of := range []string{"the main database", "the organization's"} {
		for n := 1; ; n++ {
			s := *first
			s.hosted = &hosted{t: t, dir: t.TempDir()}
			s.must(os.CopyFS(s.dir, os.DirFS(at)))
			t.Setenv("HOSTED_DIR", s.dir)
			s.backups = t.TempDir()
			t.Setenv("BACKUP_LOCAL_DIR", s.backups)
			path := s.main()
			if of != "the main database" {
				path = s.file(s.box)
			}
			when := fmt.Sprintf("with question %d to %s refused, and all after it,", n, of)
			var out, errOut string
			var code int
			asked := dbfail.WatchFile(t, path).During(func(at int) bool { return at >= n }, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
			if asked < n {
				if n < 3 {
					t.Fatalf("it asks %s %d times: this does not reach it", of, asked)
				}
				break
			}
			if n > 40 {
				t.Fatalf("it asks %s more than %d times", of, n)
			}
			s.failed(when, out, errOut, code)
			s.isPutBack(when + " and run again")
		}
	}
}

// TestARestoreWhoseWriteIsNotMade: the disk refuses the last step of the one write. Where the
// database can be read then, nothing was changed, and nothing is left of it. Where it can't, it
// is not known whether the write was made: the command says that and what to do, and takes
// nothing away, or it could be the only one that knows. The next run finds out, and does it.
func TestARestoreWhoseWriteIsNotMade(t *testing.T) { // ORG-AC31
	for name, readable := range map[string]bool{"and it can be read": true, "and nor can it be read": false} {
		t.Run(name, func(t *testing.T) {
			s := newStory(t)
			s.must(s.Close())
			copies := s.inBackups()
			// It stays open until the end: closing it takes the locks of this program away.
			file, err := os.OpenFile(s.file(s.box), os.O_RDWR, 0)
			s.must(err)
			t.Cleanup(func() { _ = file.Close() })
			head := make([]byte, 16)
			_, err = file.ReadAt(head, 0)
			s.must(err)
			refused := 0
			var out, errOut string
			var code int
			refusesCommits(func(path string) bool {
				if path != s.file(s.box) || len(s.inBackups()) == len(copies) {
					return false // before what is there is copied
				}
				if refused++; !readable {
					if _, err := file.WriteAt([]byte("zz-disk, zz-disk"), 0); err != nil {
						t.Error(err)
					}
				}
				return true
			}, func() { out, errOut, code = run("org", "restore", s.box, s.given) })
			if left := s.inBackups(); !readable { // and it still can't be
				again, sayAgain, code := run("org", "restore", s.box, s.given)
				if code != 1 || again != "" || strings.Contains(sayAgain, "nothing was changed") || !slices.Equal(s.inBackups(), left) {
					t.Errorf("ORG-AC31 run again before it can be read it ended with %d, %q and %q, and leaves %q of %q", code, again, sayAgain, s.inBackups(), left)
				}
			}
			_, err = file.WriteAt(head, 0)
			s.must(err)
			if refused != 1 {
				t.Fatalf("of its writes %d were refused, so this tests nothing: %q", refused, errOut)
			}
			known := s.failed("with its write refused "+name, out, errOut, code)
			if known != readable {
				t.Errorf("ORG-AC31 the database can be read: %v, and it says %q", readable, errOut)
			}
			if left := s.inBackups(); readable && !slices.Equal(left, copies) {
				t.Errorf("ORG-AC31 nothing was changed, and it leaves %q", left)
			}
			if said := s.isPutBack("run again"); strings.Contains(said, "cut off") == readable {
				t.Errorf("ORG-AC31 the database could be read: %v, and run again it says %q", readable, said)
			}
		})
	}
}

// failed is a restore that ended with an error. It says one of three things of the copy: that
// it is in place, where it is; that nothing was changed, where nothing was; or that it is not
// known. Then nothing was removed: what was there is in a copy, and what to do next is said.
func (s *story) failed(when, out, errOut string, code int) (known bool) {
	s.t.Helper()
	if code != 1 || !strings.HasPrefix(errOut, "Error") {
		s.t.Errorf("ORG-AC31 %s it ended with %d, %q and %q", when, code, out, errOut)
	}
	put := s.state(when, s.kept(s.file(s.box)))
	answers := map[string]bool{}
	for _, words := range []string{"in place", "nothing was changed", "not known"} {
		answers[words] = strings.Contains(out+errOut, words)
	}
	if answers["not known"] {
		if answers["in place"] || answers["nothing was changed"] || strings.Contains(errOut, "was not put back") {
			s.t.Errorf("ORG-AC31 %s it is not known whether the copy is in place, and it says %q too", when, errOut)
		}
		if !strings.Contains(errOut, "same command again") {
			s.t.Errorf("ORG-AC31 %s it says %q, and not what to do next", when, errOut)
		}
		if !slices.ContainsFunc(slices.Collect(maps.Values(s.copiesSince())), func(k kept) bool { return k != nil && differs(s.since, content(k)) == "" }) {
			s.t.Errorf("ORG-AC31 %s it is not known whether the copy is in place, and what was there is in none of %q", when, s.inBackups())
		}
		return false
	}
	if answers["in place"] != put || answers["nothing was changed"] && put {
		s.t.Errorf("ORG-AC31 %s the copy is in place: %v, and it says %q", when, put, errOut)
	}
	return true
}

// isPutBack runs the command once more, which does all that is left.
func (s *story) isPutBack(when string) (said string) {
	s.t.Helper()
	said = works(s.t, "org", "restore", s.box, s.given)
	if diff := isBack(s.was, s.kept(s.file(s.box)), monthsNow); diff != "" || s.addresses() != addressesThen {
		s.t.Errorf("ORG-AC31 %s its addresses are %s, and:\n%s", when, s.addresses(), diff)
	}
	return said
}

// TestARestoreWhoseAddressesCanNotBeWritten: the main database takes one of them not. That is no
// success, and once it does the command ends what it began.
func TestARestoreWhoseAddressesCanNotBeWritten(t *testing.T) { // ORG-AC31
	s := newStory(t)
	s.must(s.Close())
	makes := s.says(s.main(), "SELECT sql FROM sqlite_master WHERE name = 'addresses'")
	is := func(sql string) {
		t.Helper()
		s.does(s.main(), "PRAGMA writable_schema = ON", "UPDATE sqlite_master SET sql = '"+strings.ReplaceAll(sql, "'", "''")+"' WHERE name = 'addresses'",
			"PRAGMA writable_schema = RESET")
	}
	is(strings.Replace(makes, "id <> ''", "id <> '' AND id <> 'f-lost'", 1))
	out, errOut, code := run("org", "restore", s.box, s.given)
	s.failed("with an address that can't be written", out, errOut, code)
	if got := s.addresses(); strings.Contains(got, "f-lost") {
		t.Fatalf("its addresses are %s, so this tests nothing", got)
	}
	is(makes)
	s.isPutBack("once the address can be written")
}

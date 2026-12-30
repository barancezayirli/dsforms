package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A data file from before the tags, and one that the version before opens again (T47; TAG-R13,
// design §2). That version knows seven columns of a step and none of these. Its statements stand
// here as they were released.

// withoutTags are the statements that make a file as the version before left it. Its tables are
// made as they were released, whatever stands in the ones of this version.
var withoutTags = []string{`PRAGMA foreign_keys = OFF;
	DROP TABLE tags;
	CREATE TABLE zz (
		id      TEXT PRIMARY KEY,
		form_id TEXT NOT NULL REFERENCES forms(id) ON DELETE CASCADE,
		place   INTEGER NOT NULL,
		kind    TEXT NOT NULL,
		is_on   INTEGER NOT NULL DEFAULT 1,
		target  TEXT NOT NULL DEFAULT '',
		fields  TEXT NOT NULL DEFAULT '{}'
	);
	INSERT INTO zz SELECT id, form_id, place, kind, is_on, target, fields FROM steps ORDER BY rowid;
	DROP TABLE steps;
	ALTER TABLE zz RENAME TO steps;
	CREATE INDEX idx_steps_form_id ON steps(form_id, place);
	CREATE TABLE zz (
		form_id TEXT PRIMARY KEY REFERENCES forms(id) ON DELETE CASCADE,
		id      TEXT NOT NULL UNIQUE,
		link    TEXT NOT NULL DEFAULT '',
		name    TEXT NOT NULL DEFAULT '',
		size    INTEGER NOT NULL DEFAULT 0,
		file    TEXT NOT NULL DEFAULT '',
		subject TEXT NOT NULL DEFAULT '',
		body    TEXT NOT NULL DEFAULT '',
		since   DATETIME NOT NULL DEFAULT ''
	);
	INSERT INTO zz SELECT form_id, id, link, name, size, file, subject, body, since FROM freebies ORDER BY rowid;
	DROP TABLE freebies;
	ALTER TABLE zz RENAME TO freebies;
	ALTER TABLE runs DROP COLUMN for_tag`}

// theVersionBefore is what the version before does with a file.
type theVersionBefore struct {
	t    *testing.T
	path string
}

func (v theVersionBefore) does(statement string, args ...any) {
	v.t.Helper()
	db, err := support.Open(v.path)
	if err != nil {
		v.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(statement, args...); err != nil {
		v.t.Fatalf("the version before: %s: %v", statement, err)
	}
}

// takes lets a message in.
func (v theVersionBefore) takes(id string, at time.Time) {
	v.t.Helper()
	v.does("INSERT INTO submissions (id, form_id, data, created_at) VALUES (?, 'f1', '{}', ?)", id, stamp(at))
	v.does("INSERT INTO runs (id, submission_id, step_id, kind, place) SELECT hex(randomblob(9)), ?, id, kind, place FROM steps "+
		"WHERE form_id = ? AND is_on = 1 AND kind <> 'page' AND CASE kind WHEN 'email' THEN ? ELSE ? END ORDER BY place, rowid", id, "f1", true, true)
}

// adds makes a step as it does.
func (v theVersionBefore) adds(id, kind, target string) {
	v.t.Helper()
	v.does("INSERT INTO steps (id, form_id, place, kind, is_on, target, fields) VALUES (?, 'f1', 9, ?, 1, ?, '{}')", id, kind, target)
}

func TestTheStepsFromBeforeRunForEveryMessage(t *testing.T) { // TAG-R13
	t.Parallel()
	for kind, open := range kindsOfFile {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "data.db")
			b := opened(t, open, path)
			b.must(b.CreateForm(Form{ID: "f1", Name: "f1"}))
			b.has("f1", mailTo, chatTo, hookTo, "-discord https://discord.example/a", "twenty", "waitlist w1", "page /thanks")
			b.must(b.SaveFreebie(Freebie{FormID: "f1", Link: "https://boxworks.example/guide", Name: "The guide", Since: b.now}, nil))
			b.must(second(b.TakeSubmission(b.typed("old", "f1"), NoLimit())))
			steps := b.listedNow("f1")
			b.must(b.Close())
			asItWas(t, path, withoutTags...)
			content, err := os.ReadFile(path)
			b.must(err)

			b = opened(t, open, path)
			b.want("TAG-R13 the steps", b.listedNow("f1"), steps)
			all, err := b.Steps("f1")
			b.must(err)
			for _, one := range all {
				if one.OnlyTag != "" || one.Waits || one.AddedBy != "" || !one.AddedAt.IsZero() {
					t.Errorf("TAG-R13 a step from before is %+v, want one for every message that waits for nobody", one)
				}
			}
			if given, err := b.Freebie("f1"); err != nil || given.Link != "https://boxworks.example/guide" || given.LinkWaits != "" || given.LinkBy != "" || given.LinkName != "" || !given.LinkAt.IsZero() {
				t.Errorf("TAG-R13 it gives %+v, %v; want the link of before", given, err)
			}
			b.want("TAG-R13 what waited", b.runOf("old", StepEmail).State, RunWaits)
			b.want("TAG-R13 the tags", b.tagged("old"), "")
			b.must(second(b.Tag("old", forLead, false, b.now)))
			b.want("TAG-R13 one from before takes a tag", b.tagged("old"), forLead)
			b.later()
			b.must(second(b.TakeSubmission(b.typed("new", "f1"), NoLimit())))
			for _, one := range []StepKind{StepEmail, StepSlack, StepWebhook, StepTwenty, StepWaitlist} {
				b.want("TAG-R13 a new message has a run", b.runOf("new", one).State, RunWaits)
			}
			b.must(b.Close())
			again := opened(t, open, path)
			again.want("TAG-R13 after a second start", again.tagged("old"), forLead)

			// Two programs that open it for the first time, such as the server and a command.
			both := filepath.Join(t.TempDir(), "both.db")
			b.must(os.WriteFile(both, content, 0o600))
			said, gate := make([]error, 3), support.Shut()
			if came, err := gate.Rush(len(said), func(n int) {
				gate.Pass()
				s, err := open(both)
				if err == nil {
					err = s.Close()
				}
				said[n] = err
			}); err != nil || came != len(said) || errors.Join(said...) != nil {
				t.Fatalf("TAG-R13 %d opened it at once: %v, %v", came, err, errors.Join(said...))
			}
			again = opened(t, open, both)
			again.want("TAG-R13 opened by three at once", again.listedNow("f1"), steps)
		})
	}
}

// TestAStepForATagIsOffInTheVersionBefore, and so is one that waits, whatever is done there: a tag
// that nobody sees there must not become every message.
func TestAStepForATagIsOffInTheVersionBefore(t *testing.T) { // TAG-R13, TAG-R6, design §2
	t.Parallel()
	b, path := inFile(t)
	b.has("f1", hookTo)
	ids := b.hasFor(forLead, "f1", mailTo, "-slack https://hooks.example/off")
	ids = append(ids, b.waitsFor("", "f1", "discord https://discord.example/waits")...)
	b.comes("m1", 9)
	b.tags("m1", forLead)
	before := theVersionBefore{t, path}

	before.takes("there", b.later())
	b.want("TAG-R13 the runs there", b.ran("there"), "webhook waits 0")
	b.want("TAG-R13 its own address there", value(t, b.Store, "SELECT email_to FROM forms WHERE id = 'f1'"), "")
	b.want("TAG-R13 the steps that it finds on", value(t, b.Store, "SELECT group_concat(kind) FROM steps WHERE is_on = 1"), "webhook")

	// Its page shows them as off. Somebody turns all on, moves one, and adds one.
	before.does("UPDATE steps SET is_on = 1 WHERE form_id = 'f1'")
	before.does("UPDATE steps SET place = 7 WHERE id = ?", ids[0])
	before.adds("zz-new", "twenty", "")
	before.takes("there too", b.later())
	b.must(b.Close())
	b = &box{Store: openWork(t, path), t: t, now: b.now}
	quiet := func(when string) {
		t.Helper()
		id := "m " + when
		b.later()
		b.must(second(b.TakeSubmission(b.typed(id, "f1"), NoLimit())))
		b.want("TAG-R13 "+when+" a message without the tag", b.ran(id), "webhook waits 0, twenty waits 0")
		all, err := b.Steps("f1")
		b.must(err)
		for _, one := range all {
			if waits := one.ID == ids[2]; one.Waits != waits || waits && one.On || (one.OnlyTag == forLead) != (one.ID == ids[0] || one.ID == ids[1]) {
				t.Errorf("TAG-R13 %s the step is %+v", when, one)
			}
		}
	}
	quiet("opened by this version again")
	b.comes("m2", 99)
	b.tags("m2", forLead)
	b.want("TAG-R13 with the tag, the step for it runs", b.runOf("m2", StepEmail).State, RunWaits)

	// And back once more: what was turned on there is off there again.
	b.must(b.Close())
	before.takes("there again", b.later())
	b = &box{Store: openWork(t, path), t: t, now: b.now}
	b.want("TAG-R13 there for the second time", b.ran("there again"), "webhook waits 0, twenty waits 0")
	quiet("opened by this version for the third time")
}

// TestATagGoesWithItsMessageInTheVersionBefore: the table says so itself.
func TestATagGoesWithItsMessageInTheVersionBefore(t *testing.T) { // TAG-R13
	t.Parallel()
	b, path := inFile(t)
	b.comes("m1", 9)
	b.tags("m1", forLead)
	kept := dbfail.Keep(t, b.DB())
	theVersionBefore{t, path}.does("PRAGMA foreign_keys = ON; DELETE FROM submissions WHERE id = 'm1'")
	if kept.Changed() == "" {
		t.Fatal("nothing was deleted, so this tests nothing")
	}
	b.want("TAG-R13 the tags of a message deleted there", b.tagRows("m1"), 0)
	b.comes("m2", 9)
	b.want("TAG-R1 a new message", b.tagged("m2"), "")
	b.want("TAG-R1 the tags in the inbox", fmt.Sprint(must2(tagCounts(b.Store, "f1"))), "{[] false}")
}

// TestWhatTheVersionBeforeSwitchesOnMeanwhileRunsForNobody: both can have the file open, as while an
// update is rolled out, and that version switches on whatever it shows as off.
func TestWhatTheVersionBeforeSwitchesOnMeanwhileRunsForNobody(t *testing.T) { // TAG-R13, TAG-R3, TAG-R6, I1
	t.Parallel()
	for name, gives := range notOfAll {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, path := inFile(t)
			b.must(b.SaveBasics("f1", "Quotes", ""))
			gives(b, "f1", "email zz@lead.example", "slack https://hooks.example/zz")
			b.has("f1", "discord https://discord.example/own")
			ids, before := b.stepIDs("f1"), theVersionBefore{t, path}
			// It writes this of one step or, with its page of a form, of all.
			before.does("UPDATE steps SET is_on = 1 WHERE id IN (?, ?)", ids[0], ids[1])
			before.does("UPDATE steps SET is_on = 1 WHERE form_id = 'f1'")
			waits := strings.HasPrefix(name, "waiting")

			b.later()
			b.must(second(b.TakeSubmission(b.typed("m1", "f1"), NoLimit())))
			b.must(second(b.TakeHeldSubmission(b.typed("held", "f1"), 9, 6, reasons, NoLimit())))
			b.must(second(b.ReleaseHeld([]string{"held"}, NoLimit())))
			for _, id := range []string{"m1", "held"} {
				b.want("TAG-R13 a new message has", b.ran(id), "discord waits 0")
			}
			b.must(b.SaveBasics("f1", "Renamed", "")) // which writes them for the version before
			for place, got := range b.ownSettings("f1") {
				if want := []string{"", "https://discord.example/own", ""}; !slices.Equal(got, want) {
					t.Errorf("TAG-R13 %s has the settings %q, want %q", place, got, want)
				}
			}
			all, err := b.Steps("f1")
			b.must(err)
			for _, one := range all[:2] {
				if one.Waits != waits || waits && one.On {
					t.Errorf("TAG-R13 the step is %+v, want it as this version left it", one)
				}
			}
			b.tags("m1", forLead)
			want := "email waits 0, slack waits 0, discord waits 0"
			if waits {
				want = "discord waits 0"
			}
			if got := strings.Split(b.ran("m1"), ", "); !sameOf(got, strings.Split(want, ", ")) {
				t.Errorf("TAG-R13 with the tag it has %q, want %q", got, want)
			}
		})
	}
}

// sameOf says whether two lists have the same in them, in whatever order.
func sameOf(a, b []string) bool {
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

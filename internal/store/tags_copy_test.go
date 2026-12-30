package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Tags, steps for one and what waits are in a copy, and come back with it (T47; TAG-AC3).

// withTags has something in everything that is new.
func (b *box) withTags() {
	b.t.Helper()
	b.has("f1", chatTo)
	b.hasFor(forLead, "f1", mailTo, "-webhook https://crm.example/off")
	b.waitsFor("big order", "f1", hookTo)
	b.waitsFor("", "f2", "email waits@example.com")
	b.must(b.SaveFreebie(Freebie{FormID: "f1", Link: "https://boxworks.example/guide", Name: "The guide", Since: b.now}, nil))
	b.must(second(b.DB().Exec("UPDATE freebies SET link_waits = 'https://boxworks.example/new', link_name = 'The new guide', link_by = ?, link_at = ?", anAgent, stamp(b.now))))
	b.comes("m1", 99)
	b.comes("m2", 99)
	b.comes("spam", 99)
	b.tags("m1", "Sales Lead")
	b.must(second(b.Tag("m1", "big order", true, b.later())))
	b.tags("spam", "sales lead")
	b.marked("spam")
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
	if given, err := b.Freebie("f1"); err != nil || given.LinkName != "The new guide" || given.LinkAt.IsZero() {
		b.t.Fatalf("TAG-R6 the link that waits is %+v, %v; want its name and its time", given, err)
	}
}

// all that is new, as the store says it.
func (b *box) taggedAll() string {
	b.t.Helper()
	var out []string
	for _, form := range []string{"f1", "f2"} {
		all, err := b.Steps(form)
		b.must(err)
		for _, one := range all {
			out = append(out, fmt.Sprintf("%s %s on %v for %q waits %v by %q at %v", one.Kind, one.Target, one.On, one.OnlyTag, one.Waits, one.AddedBy, one.AddedAt.Unix()))
		}
	}
	all, err := b.TagsOf([]string{"m1", "m2", "spam"})
	b.must(err)
	for _, id := range []string{"m1", "m2", "spam"} {
		for _, one := range all[id] {
			out = append(out, fmt.Sprintf("%s has %s (%s) by an agent %v at %v", id, one.Name, one.Key, one.ByAgent, one.At.Unix()))
		}
	}
	given, err := b.Freebie("f1")
	b.must(err)
	return strings.Join(append(out, fmt.Sprintf("%s called %s, and %s called %s by %s at %v", given.Link, given.Name, given.LinkWaits, given.LinkName, given.LinkBy, given.LinkAt.Unix())), "\n")
}

func TestTagsAndWhatWaitsComeBackWithACopy(t *testing.T) { // TAG-AC3
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.withTags()
		was := b.taggedAll()
		copied := b.copied()

		b.untags("m1", "sales lead", "big order")
		b.tags("m2", "since then")
		for _, id := range b.stepIDs("f1") {
			b.must(b.RemoveStep(id))
		}
		b.must(b.RemoveFreebie("f1"))
		back(copied)

		if now := b.taggedAll(); now != was {
			t.Errorf("TAG-AC3 after the copy was put back:\n%s\nwant\n%s", now, was)
		}
		b.want("TAG-AC3 what its steps did", b.runOf("m1", StepEmail).State, RunIsDone)
		b.want("TAG-AC3 what goes out by itself", b.due(), "")
		// All goes on as before: the tag that was there makes nothing run again, and a new one does.
		if added, err := b.Tag("m1", "SALES LEAD", false, b.later()); added || err != nil {
			t.Errorf("TAG-AC3 the tag that came back, once more: %v, %v", added, err)
		}
		b.comes("m3", 99)
		b.want("TAG-AC3 a message without the tag", b.runOf("m3", StepSlack).State, RunWaits)
		b.tags("m3", forLead)
		b.want("TAG-AC3 a message with the tag", b.runOf("m3", StepEmail).State, RunWaits)
		if strings.Contains(b.ran("m3"), "webhook") {
			t.Errorf("TAG-AC3 what waited, or was off, runs after the copy: %s", b.ran("m3"))
		}
	})
}

// TestACopyFromBeforeTheTagsIsTaken: every step of it is for every message.
func TestACopyFromBeforeTheTagsIsTaken(t *testing.T) { // TAG-AC3, TAG-R13
	t.Parallel()
	for kind, open := range kindsOfFile {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			b := opened(t, open, filepath.Join(t.TempDir(), "data.db"))
			b.must(b.CreateForm(Form{ID: "f1", Name: "f1"}))
			b.has("f1", mailTo, chatTo)
			b.comes("m1", 99)
			steps, copied := b.listedNow("f1"), b.copied()
			asItWas(t, copied, withoutTags...)
			b.hasFor(forLead, "f1", hookTo)
			b.tags("m1", forLead)
			if kind == "an install" {
				b.must(b.BringUpToDate(copied))
				b.must(b.Usable(copied))
				b.must(b.CopyFrom(copied))
			} else {
				b.must(putsBack["on the hosted service"](b, copied))
			}
			b.want("TAG-AC3 the steps", b.listedNow("f1"), steps)
			b.want("TAG-AC3 the tags", b.tagged("m1"), "")
			b.comes("m2", 99)
			b.tags("m2", forLead)
			b.want("TAG-AC3 a new message with a tag", b.ran("m2"), "email waits 0, slack waits 0")
		})
	}
}

// TestACopyThatSaysThatAWaitingStepIsOnIsNotBelieved: whoever wrote it so by hand gets no step past
// the person who is to turn it on.
func TestACopyThatSaysThatAWaitingStepIsOnIsNotBelieved(t *testing.T) { // TAG-R6, TAG-AC3, I2
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.waitsFor("", "f1", mailTo)
		b.waitsFor(forLead, "f1", chatTo, hookTo)
		b.comes("m1", 99)
		b.tags("m1", forLead)
		b.want("the runs before", b.ran("m1"), "")
		copied := b.copied()
		asItWas(t, copied, `UPDATE steps SET is_on = 1, on_for_tag = 1;
			INSERT INTO runs (id, submission_id, step_id, kind, place, state) SELECT 'run-' || kind, 'm1', id, kind, place, CASE kind WHEN 'slack' THEN 'waits' ELSE 'failed' END FROM steps`)
		back(copied)

		b.want("TAG-R6 the steps", b.listedNow("f1"), "waiting email ada@example.com, waiting slack https://hooks.example/a for sales lead, waiting webhook https://crm.example/in for sales lead")
		for _, kind := range []StepKind{StepEmail, StepSlack, StepWebhook} {
			run := b.runOf("m1", kind)
			b.want("TAG-R6 tried again by hand", must2(b.AgainRun(run.ID, b.now)), false)
			if _, _, mine, err := b.ClaimRun(run.ID, b.now); mine || err != nil {
				t.Errorf("TAG-R6 a worker has the %s: %v, %v", kind, mine, err)
			}
		}
		b.comes("m2", 99)
		b.tags("m2", forLead)
		b.want("TAG-R6 a new message with the tag", b.ran("m2"), "")
	})
}

// TestACopyThatIsWrongAboutATagIsRefused as one is that is wrong about a freebie.
func TestACopyThatIsWrongAboutATagIsRefused(t *testing.T) { // TAG-AC3, I2, E6
	t.Parallel()
	named := func(key, name string) string {
		return fmt.Sprintf("UPDATE tags SET key = %s, name = %s WHERE submission_id = 'm1'", key, name)
	}
	stepFor := func(key string) string { return "UPDATE steps SET only_tag = " + key + " WHERE kind = 'slack'" }
	tagged := func(n int) string {
		return fmt.Sprintf("DELETE FROM tags; WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < %d) "+
			"INSERT INTO tags (submission_id, form_id, key, name) SELECT 'm1', 'f1', 'tag ' || i, 'Tag ' || i FROM n", n)
	}
	for whose, by := range looksAt {
		s, err := by.open(filepath.Join(t.TempDir(), "data.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		b := &box{Store: s, t: t, now: noon}
		b.must(s.CreateForm(Form{ID: "f1", Name: "f1"}))
		b.must(s.CreateForm(Form{ID: "f2", Name: "f2"}))
		b.hasFor("Müşteri", "f1", mailTo)
		b.waitsFor(forLead, "f1", chatTo)
		b.has("f1", "page /thanks")
		b.comes("m1", 9)
		b.tags("m1", "Müşteri")
		content, err := os.ReadFile(b.copied())
		b.must(err)
		for what, tc := range map[string]struct {
			do    string
			sound bool
		}{
			"as it was made":                    {"SELECT 1", true},
			"ten tags on a message":             {tagged(10), true},
			"eleven tags on a message":          {tagged(11), false},
			"a tag in capitals":                 {named("'müşteri'", "'MÜŞTERİ'"), true},
			"a key of another name":             {named("'müşteri'", "'Lead'"), false},
			"a key in capitals":                 {named("'Müşteri'", "'Müşteri'"), false},
			"a key that is no text":             {named("CAST('müşteri' AS BLOB)", "'Müşteri'"), false},
			"a name that is no text":            {named("'müşteri'", "CAST('Müşteri' AS BLOB)"), false},
			"no name":                           {named("''", "''"), false},
			"a name of blanks":                  {named("''", "'  '"), false},
			"a name with two blanks":            {named("'a b'", "'a  b'"), false},
			"a name with a blank at its end":    {named("'lead'", "'lead '"), false},
			"a name with a line break":          {named("'a' || char(10) || 'b'", "'a' || char(10) || 'b'"), false},
			"a name that turns the direction":   {named("'a' || char(8238) || 'b'", "'a' || char(8238) || 'b'"), false},
			"a name of 41 letters":              {named("'"+strings.Repeat("a", 41)+"'", "'"+strings.Repeat("a", 41)+"'"), false},
			"a name that is a formula":          {named("'=1+1'", "'=1+1'"), false},
			"a name of a sign alone":            {named("'-'", "'-'"), false},
			"a name with its marks apart":       {named("'müşteri'", "'Mu' || char(776) || 'şteri'"), false},
			"a tag of another form":             {"UPDATE tags SET form_id = 'f2'", false},
			"a tag of no form":                  {"UPDATE tags SET form_id = 'zz'", false},
			"a step for a tag in capitals":      {stepFor("'Sales Lead'"), false},
			"a step for a tag of blanks":        {stepFor("' '"), false},
			"a step for a tag with a break":     {stepFor("'sales' || char(10) || 'lead'"), false},
			"a step for a tag of 41 letters":    {stepFor("'" + strings.Repeat("a", 41) + "'"), false},
			"a step for a tag with marks apart": {stepFor("'mu' || char(776) || 'şteri'"), false},
			"a step for a tag that is no text":  {stepFor("CAST('sales lead' AS BLOB)"), false},
			"a step for another tag":            {stepFor("'a new one'"), true},
			"a page for a tag":                  {"UPDATE steps SET only_tag = 'sales lead' WHERE kind = 'page'", false},
		} {
			given := filepath.Join(t.TempDir(), "given.db")
			b.must(errors.Join(os.WriteFile(given, content, 0o600), support.AFreebie{What: what, Do: tc.do}.Make(given)))
			switch err := by.usable(given); {
			case tc.sound && err != nil:
				t.Errorf("TAG-AC3 %s, %s: %v, want it to be taken", whose, what, err)
			case !tc.sound && !errors.Is(err, sqlfile.ErrWrongValue):
				t.Errorf("TAG-AC3 %s, %s: %v, want %v", whose, what, err, sqlfile.ErrWrongValue)
			}
		}
	}
}

// TestACopyEndsWhatLostItsTagAsLeftOut: it was under way as the copy was made. It has not failed, so
// that nobody is asked to try it again.
func TestACopyEndsWhatLostItsTagAsLeftOut(t *testing.T) { // TAG-AC3, E3
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.has("f1", chatTo)
		b.hasFor(forLead, "f1", mailTo)
		for _, id := range []string{"m1", "m2"} {
			b.comes(id, 99)
			b.tags(id, forLead)
			b.claims(id, StepEmail)
			b.untags(id, forLead)
		}
		b.marked("m2")
		back(b.copied())
		b.want("TAG-AC3 its runs", b.ran("m1"), "slack failed copy 0, email left_out untagged 1")
		b.want("TAG-AC3 to be done", b.due(), "")
		b.release(99, "m2")
		b.want("TAG-AC3 to be done once it is no spam", b.due(), "m2 slack")
	})
}

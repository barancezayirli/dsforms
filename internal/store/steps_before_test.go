package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A data file from before the steps gets them from its three old settings, once, and the older
// version still finds those when somebody goes back (T32 of phase 4; ACT-AC8, ACT-R4, design §2,
// GRD-R9). The whole program on the files of 1.1.0 and 1.3.0 is in upgrade_steps_test.go.

// kinds of a data file, both of which are opened by an update.
var kindsOfFile = map[string]func(string) (*Store, error){"an install": New, "an organization": OpenWork}

// fromBefore is a data file as the version before leaves it, with what the statements put in.
func fromBefore(t *testing.T, open func(string) (*Store, error), statements ...string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "data.db")
	s, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	asItWas(t, path, append([]string{"DROP TABLE runs", "DROP TABLE steps", "ALTER TABLE forms DROP COLUMN steps_made"}, statements...)...)
	return path
}

// asItWas changes a file past the store.
func asItWas(t *testing.T, path string, statements ...string) {
	t.Helper()
	db, err := support.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, one := range statements {
		if _, err := db.Exec(one); err != nil {
			t.Fatalf("%s: %v", one, err)
		}
	}
}

// oldForm is the statement of a form as it was set before.
func oldForm(id, email, url, format, page string) string {
	quoted := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	return "INSERT INTO forms (id, name, email_to, webhook_url, webhook_format, redirect) VALUES (" +
		strings.Join([]string{quoted(id), quoted(id), quoted(email), quoted(url), quoted(format), quoted(page)}, ", ") + ")"
}

// opened is a data file that this version opens.
func opened(t *testing.T, open func(string) (*Store, error), path string) *box {
	t.Helper()
	s, err := open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return &box{Store: s, t: t, now: time.Now().UTC().Truncate(time.Second)}
}

// settingsBefore are forms from before, and the steps each of them had been all along.
var settingsBefore = map[string]struct{ email, url, format, page, steps string }{
	"nothing":                      {},
	"an email alone":               {email: "ada@example.com", steps: "email ada@example.com"},
	"Slack":                        {url: "https://hooks.example/a", format: "slack", steps: "slack https://hooks.example/a"},
	"Discord":                      {url: "https://discord.example/a", format: "discord", steps: "discord https://discord.example/a"},
	"a webhook":                    {url: "https://crm.example/in?a=1&b=2", format: "generic", steps: "webhook https://crm.example/in?a=1&b=2"},
	"a webhook without a kind":     {url: "https://crm.example/in", steps: "webhook https://crm.example/in"},
	"a kind that is none":          {url: "https://crm.example/in", format: "Slack ", steps: "webhook https://crm.example/in"},
	"a kind without an address":    {format: "slack"},
	"a page":                       {page: "/thanks", steps: "page /thanks"},
	"a page of another site":       {page: "https://acme.example/thanks", steps: "page https://acme.example/thanks"},
	"an address with a dot at end": {email: "ada@example.com.", steps: "email ada@example.com"}, // as it was read until now
	"an address typed oddly":       {email: ` "O'Brien, Ada" <Ada@Example.com> `, steps: `email  "O'Brien, Ada" <Ada@Example.com> `},
	"all three":                    {email: "ada@example.com", url: "https://hooks.example/a", format: "slack", page: "/thanks", steps: "email ada@example.com, slack https://hooks.example/a, page /thanks"},
}

func allBefore() (statements []string) {
	for name, one := range settingsBefore {
		statements = append(statements, oldForm(name, one.email, one.url, one.format, one.page))
	}
	return statements
}

// areSteps fails unless each form has the steps that its old settings were.
func areSteps(t *testing.T, when string, b *box) {
	t.Helper()
	for name, one := range settingsBefore {
		b.want("ACT-AC8 "+when+", with "+name+" the steps", b.listed(name), one.steps)
	}
}

func TestTheOldSettingsAreSteps(t *testing.T) { // ACT-AC8, ACT-R4
	t.Parallel()
	for kind, open := range kindsOfFile {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			path := fromBefore(t, open, allBefore()...)
			b := opened(t, open, path)
			areSteps(t, "after the update", b)
			for name, one := range settingsBefore {
				f, err := b.GetForm(name)
				b.must(err)
				want := Form{ID: name, Name: name, EmailTo: strings.TrimSuffix(one.email, "."), WebhookURL: one.url, Redirect: one.page, Trap: UsualTrap}
				if one.url != "" {
					want.WebhookFormat = f.WebhookFormat // one of three, asked with SentAs
				}
				f.CreatedAt, f.SpamThreshold = time.Time{}, 0
				if one.url == "" {
					f.WebhookFormat = ""
				}
				b.want("ACT-AC8 with "+name+" the form", fmt.Sprintf("%+v", f), fmt.Sprintf("%+v", want))
				as := strings.TrimSpace(strings.Split(one.steps+",", ",")[0])
				for _, chat := range []string{"slack", "discord"} {
					if one.format == chat && one.url != "" && f.SentAs() != chat {
						t.Errorf("ACT-AC8 %s (%s) is sent as %s", name, as, f.SentAs())
					}
				}
			}
			// What the owner did since is not undone by the next start.
			all, err := b.Steps("all three")
			b.must(err)
			b.must(b.RemoveStep(all[0].ID))
			b.must(b.Close())
			again := opened(t, open, path)
			again.want("ACT-AC8 after a second start", again.listed("all three"), "slack https://hooks.example/a, page /thanks")
			again.want("ACT-AC8 after a second start", again.listed("an email alone"), "email ada@example.com")
		})
	}
}

// TestTheUpdateIsCutOff: at each step it writes and at each form it is done with. A program that
// ends there leaves what was written whole until then. The next start finishes it.
func TestTheUpdateIsCutOff(t *testing.T) { // ACT-AC8
	t.Parallel()
	path := filepath.Join(t.TempDir(), "data.db")
	s := openWork(t, path) // so the tables are there, and no form was looked at
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	asItWas(t, path, allBefore()...)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	steps := 0
	for _, one := range settingsBefore {
		if one.steps != "" {
			steps += strings.Count(one.steps, ", ") + 1
		}
	}
	steps-- // the odd address has a ", " of its own
	var ends []string
	for n := range steps {
		ends = append(ends, fmt.Sprintf("CREATE TRIGGER zz BEFORE INSERT ON steps WHEN (SELECT count(*) FROM steps) = %d BEGIN SELECT RAISE(ABORT, 'zz-off'); END", n))
	}
	for n := range settingsBefore {
		ends = append(ends, "CREATE TRIGGER zz BEFORE UPDATE OF steps_made ON forms WHEN NEW.id = '"+n+"' BEGIN SELECT RAISE(ABORT, 'zz-off'); END")
	}
	for _, end := range ends {
		path := filepath.Join(t.TempDir(), "data.db")
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		asItWas(t, path, end)
		if s, err := OpenWork(path); err == nil || !strings.Contains(err.Error(), "zz-off") {
			if err == nil {
				s.Close()
			}
			t.Fatalf("ACT-AC8 it is cut off by %s, and opening it says %v; want the reason", end, err)
		}
		asItWas(t, path, "DROP TRIGGER zz")
		b := opened(t, OpenWork, path)
		areSteps(t, "cut off by "+end, b)
		b.must(b.Close())
	}
}

// TestTwoProgramsBeginTheUpdate: such as the server and a command beside it.
func TestTwoProgramsBeginTheUpdate(t *testing.T) { // ACT-AC8
	t.Parallel()
	for round := range 5 {
		path := fromBefore(t, OpenWork, allBefore()...)
		said := make([]error, 3)
		both := support.Shut()
		if came, err := both.Rush(len(said), func(n int) {
			both.Pass()
			s, err := OpenWork(path)
			if err == nil {
				err = s.Close()
			}
			said[n] = err
		}); err != nil || came != len(said) {
			t.Fatalf("%d began: %v", came, err)
		}
		if err := errors.Join(said...); err != nil {
			t.Fatalf("ACT-AC8 round %d: %v", round, err)
		}
		areSteps(t, "begun by three at once", opened(t, OpenWork, path))
	}
}

// oldMessage is the statement of a message as the version before left it.
func oldMessage(id string, came time.Time, columns string) string {
	set := ""
	if columns != "" {
		set = "; UPDATE submissions SET " + columns + " WHERE id = '" + id + "'"
	}
	return "INSERT INTO submissions (id, form_id, data, created_at) VALUES ('" + id + "', 'f', '{\"message\":\"zz\"}', '" + dbconn.Timestamp(came) + "')" + set
}

// TestWhatWasOwedBeforeTheUpdate: a message that was told of is never told of again. One whose
// notice had failed goes on, but on an install only for a day: the first start sends no old
// notices.
func TestWhatWasOwedBeforeTheUpdate(t *testing.T) { // ACT-AC8, GRD-R3
	t.Parallel()
	const both = "email waits 0, slack waits 0"
	now := time.Now().UTC().Truncate(time.Second)
	fresh, old := now.Add(-23*time.Hour), now.Add(-25*time.Hour)
	for name, tc := range map[string]struct {
		came             time.Time
		columns          string
		install, organiz string // its runs after the update
		restored         string // and after it was marked as spam, or was all along, and given back
	}{
		"told of":                            {came: old},
		"told of, and marked as spam":        {came: old, columns: "is_held = 1, notified = 1, chat_notice = 2"},
		"told of long ago, and marked":       {came: old, columns: "is_held = 1, notified = 1"},
		"held by the filter":                 {came: old, columns: "is_held = 1, notified = 0", restored: both},
		"its email had failed, today":        {came: fresh, columns: "notified = 0, chat_notice = 2, send_tries = 1", install: "email waits", organiz: "email waits"},
		"its chat had failed, today":         {came: fresh, columns: "notified = 1, chat_notice = 1", install: "slack waits", organiz: "slack waits"},
		"both had failed, today":             {came: fresh, columns: "notified = 0, chat_notice = 1", install: "email waits, slack waits", organiz: "email waits, slack waits"},
		"both had failed, the day before":    {came: old, columns: "notified = 0, chat_notice = 1", install: "email failed old, slack failed old", organiz: "email waits, slack waits"},
		"somebody was at it, the day before": {came: old, columns: "notified = 0, sending_until = '" + dbconn.Timestamp(now.Add(time.Minute)) + "'", install: "email failed old", organiz: "email waits"},
	} {
		for kind, open := range kindsOfFile {
			t.Run(name+", in "+kind, func(t *testing.T) {
				t.Parallel()
				path := fromBefore(t, open, append([]string{oldForm("f", "ada@example.com", "https://hooks.example/a", "slack", "/thanks")},
					strings.Split(oldMessage("m", tc.came, tc.columns), "; ")...)...)
				b := opened(t, open, path)
				var is []string
				all, err := b.Runs("m")
				b.must(err)
				due := 0
				for _, one := range all {
					is = append(is, strings.TrimSpace(fmt.Sprint(one.Kind, " ", one.State, " ", one.Why)))
					if one.State == RunWaits {
						due++
					}
				}
				want := tc.organiz
				if kind == "an install" {
					want = tc.install
				}
				b.want("ACT-AC8 its runs after the update", strings.Join(is, ", "), want)
				b.now = b.now.Add(time.Hour)
				runs, _, err := b.DueRuns(b.now, 0)
				b.must(err)
				b.want("ACT-AC8 how many go out by themselves", len(runs), due)
				if want != "" {
					return
				}
				if !strings.Contains(tc.columns, "is_held = 1") {
					b.must(second(b.HoldByHand("m", "ada", NoLimit())))
				}
				b.must(second(b.ReleaseHeld([]string{"m"}, NoLimit())))
				b.want("ACT-AC8 its runs once it is given back", b.ran("m"), tc.restored)
			})
		}
	}
	t.Run("it waited over the limit", func(t *testing.T) {
		t.Parallel()
		path := fromBefore(t, OpenWork, oldForm("f", "ada@example.com", "https://hooks.example/a", "slack", "/thanks"),
			"INSERT INTO submissions (id, form_id, data, is_held, notified, waits_until) VALUES ('m', 'f', '{}', 2, 0, '"+dbconn.Timestamp(now.AddDate(0, 0, 9))+"')")
		b := opened(t, OpenWork, path)
		b.want("ACT-AC7 while it waits", b.due(), "")
		b.must(second(b.ReleaseWaiting(NoLimit())))
		b.want("ACT-AC7 its runs once it is freed", b.ran("m"), both)
	})
}

// TestTheVersionBeforeFindsItsSettings: whatever is done to the steps, the old columns say the
// first active one of each kind, as the upgrade guide promises whoever goes back.
func TestTheVersionBeforeFindsItsSettings(t *testing.T) { // ACT-R4, GRD-R9
	t.Parallel()
	b := inMemoryBox(t)
	old := func(when, email, url, as, page string) {
		t.Helper()
		var f Form
		b.must(b.DB().QueryRow("SELECT email_to, webhook_url, webhook_format, redirect FROM forms WHERE id = 'f1'").Scan(&f.EmailTo, &f.WebhookURL, &f.WebhookFormat, &f.Redirect))
		b.want("ACT-R4 "+when+" the version before finds", []string{f.EmailTo, f.WebhookURL, f.SentAs(), f.Redirect}, []string{email, url, as, page})
	}
	ids := b.has("f1", "email a@example.com", "email b@example.com", "slack https://hooks.example/a", "webhook https://crm.example/in", "page /thanks")
	old("after they were added", "a@example.com", "https://hooks.example/a", "slack", "/thanks")
	b.must(b.SaveStep(Step{ID: ids[0], Kind: StepEmail, On: false, Target: "a@example.com"}))
	old("with the first email off", "b@example.com", "https://hooks.example/a", "slack", "/thanks")
	b.must(b.MoveStep(ids[3], 1))
	old("with the webhook on top", "b@example.com", "https://crm.example/in", "generic", "/thanks")
	b.must(b.SaveStep(Step{ID: ids[3], Kind: StepDiscord, On: true, Target: "https://discord.example/a"}))
	old("with the webhook made Discord", "b@example.com", "https://discord.example/a", "discord", "/thanks")
	b.must(errors.Join(b.RemoveStep(ids[3]), b.RemoveStep(ids[4])))
	old("without that and the page", "b@example.com", "https://hooks.example/a", "slack", "")
	b.must(errors.Join(b.RemoveStep(ids[2]), b.RemoveStep(ids[1])))
	old("with an email that is off alone", "", "", "generic", "")
	b.must(b.SaveStep(Step{ID: ids[0], Kind: StepEmail, On: true, Target: "c@example.com"}))
	old("with it on again", "c@example.com", "", "generic", "")
}

// TestNothingButTheUpdateReadsTheOldSettings: they are changed past the program, as the version
// before does, and nothing it is asked says so.
func TestNothingButTheUpdateReadsTheOldSettings(t *testing.T) { // ACT-R4, GRD-R9
	t.Parallel()
	w := aWorld(t)
	ids := (&box{Store: w.Store, t: t}).has("f1", chatTo, "page /thanks")
	if _, err := w.DB().Exec("UPDATE forms SET email_to = 'zz-old@example.com', webhook_url = 'https://zz-old.example', webhook_format = 'zz-old', redirect = '/zz-old'"); err != nil {
		t.Fatal(err)
	}
	asked := 0
	for name, ask := range reads(access.AllForms()) {
		said, err := ask(w)
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
		if asked++; strings.Contains(fmt.Sprintf("%+v", said), "zz-old") {
			t.Errorf("ACT-R4 %s reads the settings of the version before: %.300v", name, said)
		}
	}
	if asked < 20 {
		t.Fatalf("%d methods were asked", asked)
	}
	f, err := w.GetForm("f1")
	if err != nil || f.EmailTo != "ada@example.com" || f.WebhookURL != "https://hooks.example/a" || f.SentAs() != "slack" || f.Redirect != "/thanks" {
		t.Errorf("ACT-R4 the form is %+v, %v; want what its steps say", f, err)
	}
	b := &box{Store: w.Store, t: t, now: time.Now()}
	b.must(second(b.TakeSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}"}, NoLimit())))
	for _, one := range []struct {
		kind StepKind
		want string
	}{{StepEmail, "ada@example.com"}, {StepSlack, "https://hooks.example/a"}} {
		b.want("ACT-R4 it is sent to", b.claims("new", one.kind).Target, one.want)
	}
	telling, err := w.FormsTellingAny([]string{"zz-old@example.com"})
	b.must(err)
	b.want("ACT-R4 forms that write to it", len(telling), 0)
	b.must(w.RemoveStep(ids[1]))
}

// TestNothingThatWaitedInACopyGoesOutByItself: neither from a copy of the version before nor
// from one of this. What was held is told of when it is given back.
func TestNothingThatWaitedInACopyGoesOutByItself(t *testing.T) { // ACT-R4, ACT-R7, E44
	t.Parallel()
	const held = "INSERT INTO submissions (id, form_id, data, is_held, notified) VALUES ('held', 'f', '{}', 1, 0)"
	copies := map[string]struct {
		put  func(b *box)
		want string // of the message in the inbox
	}{
		"of the version before": {nil, "email failed copy, slack failed copy"},
		"of this version": {func(b *box) {
			b.must(b.CreateForm(Form{ID: "f", Name: "f"}))
			b.has("f", mailTo, chatTo, hookTo, "discord https://discord.example/a", "discord https://discord.example/b")
			b.must(second(b.TakeSubmission(Submission{ID: "in", FormID: "f", RawData: "{}"}, NoLimit())))
			b.must(second(b.TakeHeldSubmission(Submission{ID: "held", FormID: "f", RawData: "{}"}, 9, 5, nil, NoLimit())))
			all, err := b.Runs("in")
			b.must(err)
			for i, ends := range []func(id string) error{
				nil,                               // it is under way
				func(string) error { return nil }, // it waits, and was never begun
				func(id string) error { return b.RunFailed(id, "", "No answer", b.now, b.now.Add(time.Hour)) }, // it is to be tried again
				func(id string) error { return b.RunFailed(id, WhyRefused, "It is gone", b.now, time.Time{}) },
				func(id string) error { return b.RunDone(id, "Sent", b.now) },
			} {
				if i == 1 {
					continue
				}
				_, _, mine, err := b.ClaimRun(all[i].ID, b.now)
				b.must(err)
				if !mine {
					t.Fatalf("run %d is not to be had", i)
				}
				if ends != nil {
					b.must(ends(all[i].ID))
				}
			}
		}, "email failed copy, slack failed copy, webhook failed copy, discord failed refused, discord done"},
	}
	for name, copied := range copies {
		for kind, open := range kindsOfFile {
			t.Run(name+", in "+kind, func(t *testing.T) {
				t.Parallel()
				var given string
				if copied.put == nil {
					given = fromBefore(t, open, oldForm("f", "ada@example.com", "https://hooks.example/a", "slack", ""), held,
						"INSERT INTO submissions (id, form_id, data, notified, chat_notice) VALUES ('in', 'f', '{}', 0, 1)")
				} else {
					given = filepath.Join(t.TempDir(), "given.db")
					b := opened(t, open, given)
					copied.put(b)
					b.must(b.Close())
				}
				b := opened(t, open, filepath.Join(t.TempDir(), "mine.db"))
				if kind == "an install" {
					b.must(b.BringUpToDate(given))
					b.must(b.Usable(given))
					b.must(b.CopyFrom(given))
				} else {
					r := Restoring{Store: b.Store}
					r.Put = func(path string) error {
						return second(r.Replace(path, func() error { return nil }, func(_, _ []Named) (Replacement, error) { return Replacement{}, nil }))
					}
					b.must(r.BringUpToDate(given))
					b.must(r.Usable(given))
					b.must(r.CopyFrom(given))
				}
				b.now = b.now.AddDate(0, 0, 1)
				b.want("ACT-R4 that go out by themselves", b.due(), "")
				var is []string
				all, err := b.Runs("in")
				b.must(err)
				for _, one := range all {
					is = append(is, strings.TrimSpace(fmt.Sprint(one.Kind, " ", one.State, " ", one.Why)))
				}
				if b.want("ACT-R4 of the message in the inbox", strings.Join(is, ", "), copied.want); len(all) == 0 {
					return
				}
				mine, err := b.AgainRun(all[0].ID, b.now)
				b.must(err)
				b.want("ACT-R7 it can be tried again", mine, true)
				b.want("ACT-R7 and it alone is", b.due(), "in email")
				b.must(second(b.ReleaseHeld([]string{"held"}, NoLimit())))
				if got := b.ran("held"); !strings.HasPrefix(got, "email waits 0, slack waits 0") {
					t.Errorf("ACT-R4 what was held is given back with the runs %q; want one of each step", got)
				}
			})
		}
	}
}

// TestAFormIsSavedAsAnOldPageDoes: its settings page still has one address, one webhook and one
// page. A step that was not changed there keeps its id, and so its runs.
func TestAFormIsSavedAsAnOldPageDoes(t *testing.T) { // ACT-R4, E8
	t.Parallel()
	b := inMemoryBox(t)
	is := Form{ID: "f3", Name: "New", EmailTo: "ada@example.com", WebhookURL: "https://hooks.example/a", WebhookFormat: "slack", Redirect: "/thanks"}
	b.must(b.CreateForm(is))
	b.want("ACT-R4 a new form has the steps", b.listed("f3"), "email ada@example.com, slack https://hooks.example/a, page /thanks")
	b.has("f3", "email second@example.com", "-webhook https://crm.example/in")
	const others = ", email second@example.com, -webhook https://crm.example/in"
	idsNow := func() (ids []string) {
		all, err := b.Steps("f3")
		b.must(err)
		for _, one := range all {
			ids = append(ids, one.ID)
		}
		return ids
	}
	ids := idsNow()
	for _, tc := range []struct {
		what   string
		change func(*Form)
		steps  string
		same   bool // each step keeps its id
	}{
		{"nothing changed", func(*Form) {}, "email ada@example.com, slack https://hooks.example/a, page /thanks" + others, true},
		{"another address", func(f *Form) { f.EmailTo = "new@example.com" }, "email new@example.com, slack https://hooks.example/a, page /thanks" + others, true},
		{"Slack made Discord", func(f *Form) { f.WebhookURL, f.WebhookFormat = "https://discord.example/a", "discord" }, "email new@example.com, discord https://discord.example/a, page /thanks" + others, true},
		{"no page", func(f *Form) { f.Redirect = "" }, "email new@example.com, discord https://discord.example/a" + others, false},
	} {
		tc.change(&is)
		b.must(b.SaveBasics(is.ID, is.Name, is.EmailTo))
		b.must(b.SaveStrictness(is.ID, is.SpamThreshold))
		b.must(b.SaveAfterSubmit(is.ID, is.Redirect, is.WebhookURL, is.WebhookFormat))
		b.want("ACT-R4 "+tc.what+", the steps", b.listed("f3"), tc.steps)
		if tc.same {
			b.want("ACT-R4 "+tc.what+", their ids", idsNow(), ids)
		}
	}
}

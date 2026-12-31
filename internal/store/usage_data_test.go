package store

import (
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/weekly"
)

// The usage data of an install as the database keeps it, and what a report counts (T70 of phase 6; LCH-R8, LCH-AC8, E18). When one
// is due is in internal/weekly, and that one goes is tested there with this store. What is expected comes from E18: a copy
// that is put back comes back off, an update leaves it off.

var aMorning = time.Date(2026, time.December, 15, 9, 30, 0, 0, time.UTC)

// usage is how it stands.
func usage(t *testing.T, s *Store) weekly.State {
	t.Helper()
	is, err := s.UsageData()
	if err != nil {
		t.Fatal(err)
	}
	return is
}

// takes has s take the turn, and fails unless that says want.
func takes(t *testing.T, s *Store, when string, now time.Time, want bool) {
	t.Helper()
	if mine, err := s.TakeWeekly(now); err != nil || mine != want {
		t.Errorf("E18 %s: the turn is had: %v, %v, want %v", when, mine, err, want)
	}
}

func openAt(t *testing.T, path string) *Store {
	t.Helper()
	s, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// TestUsageDataIsOffUntilItIsTurnedOn, and each step of a report stays over a restart.
func TestUsageDataIsOffUntilItIsTurnedOn(t *testing.T) { // LCH-R8, LCH-AC8, E18
	t.Parallel()
	path := dbfail.NewFile(t)
	s := openAt(t, path)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	stands := func(when string, want weekly.State) {
		t.Helper()
		again := openAt(t, path)
		for _, one := range []*Store{s, again} {
			is := usage(t, one)
			if is.On != want.On || is.Sent != want.Sent || is.Failed != want.Failed || !is.SentAt.Equal(want.SentAt) || !is.Tried.Equal(want.Tried) {
				t.Errorf("E18 %s there stands %+v, want %+v", when, is, want)
			}
		}
		must(again.Close())
	}
	stands("on a new install", weekly.State{})
	takes(t, s, "while it is off", aMorning, false)
	must(s.SendUsageData(false))
	stands("turned off where it was off", weekly.State{})

	must(s.SendUsageData(true))
	stands("turned on", weekly.State{On: true})
	takes(t, s, "the first", aMorning, true)
	stands("with one on its way", weekly.State{On: true, Tried: aMorning})
	takes(t, s, "with one on its way", aMorning, false)
	must(s.KeepWeekly("{\n  \"zz\": 1\n}", aMorning.Add(3*time.Second)))
	taken := weekly.State{On: true, Sent: "{\n  \"zz\": 1\n}", SentAt: aMorning.Add(3 * time.Second), Tried: aMorning}
	stands("once it was taken", taken)

	later := aMorning.AddDate(0, 0, 8)
	takes(t, s, "a week later", later, true)
	must(s.FailWeekly())
	taken.Tried, taken.Failed = later, true
	stands("once the next one failed", taken)
	takes(t, s, "the day after it", later.Add(25*time.Hour), true)
	must(s.KeepWeekly("{}", later.Add(25*time.Hour)))
	stands("once that was taken", weekly.State{On: true, Sent: "{}", SentAt: later.Add(25 * time.Hour), Tried: later.Add(25 * time.Hour)})

	must(s.SendUsageData(true))
	stands("turned on where it was on", weekly.State{On: true, Sent: "{}", SentAt: later.Add(25 * time.Hour), Tried: later.Add(25 * time.Hour)})
	must(s.SendUsageData(false))
	if is := usage(t, s); is.On {
		t.Errorf("E18 turned off there stands %+v", is)
	}
	takes(t, s, "a year after it was turned off", later.AddDate(1, 0, 0), false)
	must(s.SendUsageData(true))
	stands("turned on again", weekly.State{On: true})
}

// TestWhatComesLateTurnsNothingOn: the owner turned it off while one was on its way.
func TestWhatComesLateTurnsNothingOn(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	for what, late := range map[string]func(s *Store) error{
		"it was taken": func(s *Store) error { return s.KeepWeekly("{}", aMorning) },
		"it failed":    (*Store).FailWeekly,
	} {
		s := openAt(t, dbfail.NewFile(t))
		if err := s.SendUsageData(true); err != nil {
			t.Fatal(err)
		}
		takes(t, s, what, aMorning, true)
		if err := s.SendUsageData(false); err != nil {
			t.Fatal(err)
		}
		if err := late(s); err != nil {
			t.Errorf("E18 %s after it was turned off: %v", what, err)
		}
		if is := usage(t, s); is.On {
			t.Errorf("E18 %s, and it is on again: %+v", what, is)
		}
	}
}

// TestOfManyAtOnceOneHasTheTurn: two programs on one file, each with some who ask.
func TestOfManyAtOnceOneHasTheTurn(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db") // as two programs have it
	both := []*Store{openAt(t, path), openAt(t, path)}
	if err := both[0].SendUsageData(true); err != nil {
		t.Fatal(err)
	}
	for week := range 10 {
		var all sync.WaitGroup
		var mu sync.Mutex
		had := 0
		for n := range 8 {
			all.Go(func() {
				mine, err := both[n%2].TakeWeekly(aMorning.AddDate(0, 0, 8*week))
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					t.Error(err)
				}
				if mine {
					had++
				}
			})
		}
		all.Wait()
		if had != 1 {
			t.Fatalf("E18 in week %d of eight at once %d had the turn, want one", week, had)
		}
	}
}

// TestACopyThatIsPutBackIsOff, however the copy and what runs stood, and shows nothing that some other install sent.
func TestACopyThatIsPutBackIsOff(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	for _, copyOn := range []bool{true, false} {
		for _, wasOn := range []bool{true, false} {
			t.Run(fmt.Sprintf("the copy %v, the install %v", copyOn, wasOn), func(t *testing.T) {
				t.Parallel()
				dir := t.TempDir()
				make := func(name string, on bool) string {
					path := filepath.Join(dir, name)
					s, err := New(path)
					if err != nil {
						t.Fatal(err)
					}
					if err := s.CreateForm(Form{ID: "of-" + name, Name: "Contact"}); err != nil {
						t.Fatal(err)
					}
					if on {
						if err := s.SendUsageData(true); err != nil {
							t.Fatal(err)
						}
						takes(t, s, "before the copy", aMorning, true)
						if err := s.KeepWeekly("{}", aMorning); err != nil {
							t.Fatal(err)
						}
					}
					if err := s.Close(); err != nil {
						t.Fatal(err)
					}
					return path
				}
				given := make("given.db", copyOn)
				s := openAt(t, make("own.db", wasOn))
				if err := s.CopyFrom(given); err != nil {
					t.Fatal(err)
				}
				if _, err := s.GetForm("of-given.db"); err != nil {
					t.Fatalf("the copy was not put in, so this tests nothing: %v", err)
				}
				if is := usage(t, s); is != (weekly.State{}) {
					t.Errorf("E18 after a copy was put back there stands %+v, want off", is)
				}
				takes(t, s, "after a copy was put back", aMorning.AddDate(1, 0, 0), false)
			})
		}
	}
}

// TestAReportCountsWhatIsInUse, each feature by itself: what is there but off, waits for a person or was lost isn't in use.
func TestAReportCountsWhatIsInUse(t *testing.T) { // LCH-R8, LCH-AC8, E18
	t.Parallel()
	message := func(id string) Submission { return Submission{ID: id, FormID: "f1", RawData: `{"message":"zz-word"}`} }
	sql := func(does string) func(s *Store) error {
		return func(s *Store) error { return second(s.DB().Exec(does)) }
	}
	step := func(one Step) func(s *Store) error {
		one.FormID = "f1"
		return func(s *Store) error { return second(s.AddStep(one)) }
	}
	waits := func(kind StepKind) func(s *Store) error {
		return sql("INSERT INTO steps (id, form_id, place, kind, is_on, target, waits, added_by, added_at) VALUES ('zz-asks', 'f1', 7, '" + string(kind) + "', 0, 'https://hooks.example/w', 1, 'An agent', '2027-01-02 03:04:05')")
	}
	for _, tt := range []struct {
		what     string
		does     func(s *Store) error
		forms    int64
		messages int64
		features []weekly.Feature
	}{
		{"one form", nil, 1, 0, nil},
		{"two forms", func(s *Store) error { return s.CreateForm(Form{ID: "f2", Name: "zz-name"}) }, 2, 0, nil},
		{"a form that was deleted", func(s *Store) error { return s.DeleteForm("f1") }, 0, 0, nil},
		{"a message", func(s *Store) error { return second(s.TakeSubmission(message("s1"), NoLimit())) }, 1, 1, nil},
		{"one in quarantine", func(s *Store) error {
			return second(s.TakeHeldSubmission(message("s1"), 9, 6, []SpamSignal{{Check: "markup", Field: "message", Match: "x", Weight: 9}}, NoLimit()))
		}, 1, 0, nil},
		{"a waitlist", func(s *Store) error { return s.CreateWaitlist(Waitlist{ID: "w1", Name: "zz-name"}) }, 1, 0, []weekly.Feature{weekly.Waitlists}},
		{"a freebie", sql("INSERT INTO freebies (form_id, id, link, subject, body, since) VALUES ('f1', 'zz', 'https://zz.example/list', 'Yours', 'Here', '2027-01-02 03:04:05')"), 1, 0, []weekly.Feature{weekly.Freebies}},
		{"one that waits for a person", sql("INSERT INTO freebies (form_id, id, subject, body, link_waits, link_name, link_by, link_at) VALUES ('f1', 'zz', 'Yours', 'Here', 'https://zz.example/list', 'A list', 'An agent', '2027-01-02 03:04:05')"), 1, 0, nil},
		{"fields of its own", func(s *Store) error {
			return s.SaveFields("f1", fields.Rules{List: []fields.Field{{Name: "zz-name", Kind: fields.Text}}}, UsualTrap)
		}, 1, 0, []weekly.Feature{weekly.Fields}},
		{"any field again", func(s *Store) error { return s.SaveFields("f1", fields.Rules{Any: true}, UsualTrap) }, 1, 0, nil},
		{"a tag", func(s *Store) error {
			if err := second(s.TakeSubmission(message("s1"), NoLimit())); err != nil {
				return err
			}
			return second(s.Tag("s1", "zz-tag", false, time.Now()))
		}, 1, 1, []weekly.Feature{weekly.Tags}},
		{"a filter rule", func(s *Store) error {
			return second(s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "zz.example", ""))
		}, 1, 0, []weekly.Feature{weekly.Rules}},
		{"a step to Slack", step(Step{Kind: StepSlack, On: true, Target: "https://hooks.slack.com/services/zz"}), 1, 0, []weekly.Feature{weekly.Chats}},
		{"a step to Discord", step(Step{Kind: StepDiscord, On: true, Target: "https://discord.com/api/webhooks/1/zz"}), 1, 0, []weekly.Feature{weekly.Chats}},
		{"a step to Slack that is off", step(Step{Kind: StepSlack, Target: "https://hooks.slack.com/services/zz"}), 1, 0, nil},
		{"one that waits for a person ", waits(StepSlack), 1, 0, nil},
		{"a webhook", step(Step{Kind: StepWebhook, On: true, Target: "https://zz.example/hook"}), 1, 0, []weekly.Feature{weekly.Webhooks}},
		{"a webhook that waits for a person", waits(StepWebhook), 1, 0, nil},
		{"a step that sends an email", step(Step{Kind: StepEmail, On: true, Target: "zz@people.example"}), 1, 0, nil}, // the settings say whether any goes
		{"Twenty", func(s *Store) error { return s.Connect(aConnection(1, time.Now())) }, 1, 0, []weekly.Feature{weekly.Twenty}},
		{"Twenty, which was lost", func(s *Store) error {
			c := aConnection(1, time.Now())
			if err := s.Connect(c); err != nil {
				return err
			}
			return second(s.LoseConnection(StepTwenty, c.Key, "zz-why", time.Now()))
		}, 1, 0, nil},
	} {
		t.Run(tt.what, func(t *testing.T) {
			t.Parallel()
			s := openAt(t, dbfail.NewFile(t))
			if err := s.CreateForm(Form{ID: "f1", Name: "zz-name"}); err != nil {
				t.Fatal(err)
			}
			if tt.does != nil {
				if err := tt.does(s); err != nil {
					t.Fatal(err)
				}
			}
			got, err := s.InUse()
			if err != nil {
				t.Fatal(err)
			}
			if got.Version != "" || got.Forms != tt.forms || got.Messages != tt.messages || !slices.Equal(got.Features, tt.features) {
				t.Errorf("LCH-R8 with %s a report counts %+v, want %d forms, %d messages and %q", tt.what, got, tt.forms, tt.messages, tt.features)
			}
		})
	}
}

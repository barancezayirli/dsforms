package store

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/screen"
)

// T15-AC2: what the data can't give is an error, never an empty list or a zero, and a
// write that fails is not there at all. That is asked of every method of the store, a new
// one too, without knowing which queries it makes.

// world is a store with something in every table, and what is needed to ask for it.
type world struct {
	*Store
	rule                    string
	delivery, failed, begun string // one waits, one was given up, one is under way
	mark                    HeldMark
	link, leftLink          string // of amir, who is on the waitlist, and of dana, who left it
	given                   Freebie
}

func aWorld(t *testing.T) *world {
	t.Helper()
	s, err := New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	w := &world{Store: s}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(s.CreateForm(Form{ID: "f1", Name: "Contact", EmailTo: "ada@example.com"}))
	must(s.CreateForm(Form{ID: "f2", Name: "Orders"}))
	seen := time.Now().Add(-3 * time.Hour)
	for i := range 3 {
		must(second(s.TakeSubmission(Submission{ID: fmt.Sprint("s", i), FormID: "f1", RawData: `{"message":"a price list"}`, CreatedAt: seen.Add(time.Duration(i) * time.Minute)}, NoLimit())))
	}
	must(s.MarkRead("s0"))
	signals := []SpamSignal{{Check: "markup", Field: "message", Match: "[url=", Weight: 9}}
	for i := range 3 {
		held := Submission{ID: fmt.Sprint("h", i), FormID: "f1", RawData: `{"message":"buy"}`, CreatedAt: seen.Add(time.Duration(i) * time.Minute)}
		if i < 2 {
			must(second(s.TakeHeldSubmission(held, 9, 6, signals, NoLimit())))
			continue
		}
		_, err := s.TakeHeldSubmission(held, 9, 6, signals, roomy()) // it has a last day of its own
		must(err)
	}
	w.mark, err = s.NewestHeld()
	must(err)
	// Something came in to the first form that nobody was told of.
	_, err = s.DB().Exec(`UPDATE forms SET came_in = '{"in":2,"last":"2999-01-01T00:00:00Z"}' WHERE id = 'f1'`)
	must(err)
	rule, err := s.AddFilterRule(screen.KindBlock, screen.TypeDomain, "spam.example", "")
	must(err)
	w.rule = rule.ID

	must(s.Connect(aConnection(1, seen)))
	ended := aConnection(3, seen) // one that holds no more, of a kind that has none in the program
	ended.Kind = StepWebhook
	must(s.Connect(ended))
	must(second(s.LoseConnection(StepWebhook, ended.Key, "zz-why", seen)))
	must(s.CreateWaitlist(Waitlist{ID: "w1", Name: "Launch"}))
	for _, name := range []string{"amir", "bea", "chen"} {
		_, err := s.TakeEntry(WaitlistEntry{ID: name, WaitlistID: "w1", Email: name + "@example.com", RawData: `{"name":"` + name + `"}`}, NoLimit())
		must(err)
	}
	_, err = s.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News", Body: "Soon."}, nil)
	must(err)
	waiting, err := s.NextPendingDeliveries(9)
	must(err)
	w.delivery, w.failed, w.begun = waiting[0].ID, waiting[1].ID, waiting[2].ID
	must(s.MarkDeliveryFailed(w.failed, "550 no such mailbox", 1, time.Time{}))
	_, err = s.StartDelivery(w.begun)
	must(err)
	// The first form gives a file in two pieces, which the first message got.
	_, err = s.DB().Exec(`INSERT INTO freebies (form_id, id, name, size, file, subject, body, since) VALUES ('f1', 'zz-given', 'list.pdf', 6, 'zz-file', 'Your list', 'Hello', '2027-01-02 03:04:05');
		INSERT INTO freebie_files (freebie_id, file, piece, bytes) VALUES ('zz-given', 'zz-file', 1, x'010203'), ('zz-given', 'zz-file', 2, x'040506');
		INSERT INTO gifts (submission_id, form_id, freebie_id, name, email, key, on_page, until) VALUES ('s0', 'f1', 'zz-given', 'Ada', 'ada@example.com', 'zz-key', 1, '2999-01-02 03:04:05');
		INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries) VALUES ('zz-gift', 's0', 'freebie', 'freebie', 10, 'failed', 'refused', 1)`)
	must(err)
	_, err = s.DB().Exec("UPDATE freebies SET link_waits = 'https://zz.example/list', link_name = 'The list', link_by = 'An agent of ada', link_at = '2027-01-03 03:04:05'")
	must(err)
	w.given, err = s.Freebie("f1")
	must(err)
	_, err = s.TakeEntry(WaitlistEntry{ID: "dana", WaitlistID: "w1", Email: "dana@example.com"}, NoLimit())
	must(err)
	w.link, err = s.LeaveKey("w1", "amir@example.com")
	must(err)
	w.leftLink, err = s.LeaveKey("w1", "dana@example.com")
	must(err)
	must(s.Leave("w1", w.leftLink, time.Now()))
	// Its usage data is on, one report was taken long ago, and the one of the turn zz-turn is on its way for as long.
	_, err = s.DB().Exec("INSERT INTO settings (name, value) VALUES (?, 'on'), (?, '{}'), (?, '2026-01-02 03:04:05'), (?, '2026-01-10 03:04:05'), (?, 'zz-turn'), (?, '{zz}')",
		usageData, usageSent, usageSentAt, usageTried, usageTurn, usageGoing)
	must(err)
	return w
}

// roomy is an Allowance with room for all of a test.
// someChosen has the first form accept two fields only.
func (w *world) someChosen(t *testing.T) {
	t.Helper()
	if err := w.SaveFields("f1", fields.Rules{List: []fields.Field{{Name: "name", Kind: fields.Text, Required: true}, {Name: "message", Kind: fields.Long}}}, UsualTrap); err != nil {
		t.Fatal(err)
	}
}

// chosenAnew is what the first form accepts after somebody saves it again.
var chosenAnew = fields.Rules{List: []fields.Field{{Name: "email", Kind: fields.Email, Required: true}, {Name: "name", Kind: fields.Text}, {Name: "quantity", Kind: fields.Number}}}

func roomy() Allowance { return Allow(time.Now(), 1000, 1000, 14) }

func second[T any](_ T, err error) error        { return err }
func third[T, U any](_ T, _ U, err error) error { return err }

// someOwed leaves s1 to be told of, s2 as somebody is at telling of it, chen owed a
// confirmation, bea as somebody is at sending hers, and amir as one that is owed his and whose
// sending was cut off.
func (w *world) someOwed(t *testing.T) {
	t.Helper()
	for _, one := range []string{
		"UPDATE submissions SET notified = 0, chat_notice = 1 WHERE id IN ('s1', 's2')",
		"UPDATE submissions SET sending_until = '9999-01-01 00:00:00' WHERE id = 's2'",
		"UPDATE waitlist_entries SET confirm_owed = 1 WHERE id = 'chen'",
		"UPDATE waitlist_entries SET sending_until = '9999-01-01 00:00:00' WHERE id = 'bea'",
		"UPDATE waitlist_entries SET confirm_owed = 1, sending_until = '9999-01-01 00:00:00' WHERE id = 'amir'",
		"INSERT INTO steps (id, form_id, place, kind, target) VALUES ('zz-one', 'f1', 8, 'email', 'ada@example.com'), ('zz-two', 'f1', 9, 'slack', 'https://hooks.example/a')",
		"INSERT INTO runs (id, submission_id, step_id, kind, place) VALUES ('zz-waits', 's0', 'zz-one', 'email', 8)",
		"INSERT INTO runs (id, submission_id, step_id, kind, place, tries, claimed_until) VALUES ('zz-begun', 's1', 'zz-one', 'email', 8, 1, '9999-01-01 00:00:00')",
		"INSERT INTO steps (id, form_id, place, kind) VALUES ('zz-crm', 'f1', 10, 'twenty')",
		"INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries) VALUES ('zz-missed', 's1', 'zz-crm', 'twenty', 10, 'failed', 'tries', 5)",
		"INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries) VALUES ('zz-failed', 's1', 'zz-two', 'slack', 9, 'failed', 'tries', 5)",
	} {
		if _, err := w.DB().Exec(one); err != nil {
			t.Fatal(err)
		}
	}
}

// someTagged leaves a tag on s0 and two on s1, a step for the first that has not run for s2, and
// one that waits.
func (w *world) someTagged(t *testing.T) {
	t.Helper()
	for _, one := range []string{
		"INSERT INTO tags (submission_id, form_id, key, name, by_agent, tagged_at) VALUES ('s0', 'f1', 'zz-tag', 'ZZ-tag', 0, '2027-01-02 03:04:05'), " +
			"('s1', 'f1', 'zz-tag', 'ZZ-tag', 1, '2027-01-02 03:04:05'), ('s1', 'f1', 'other', 'Other', 0, '2027-01-02 03:04:06')",
		"INSERT INTO steps (id, form_id, place, kind, is_on, target, only_tag, on_for_tag) VALUES ('zz-tagged', 'f1', 6, 'slack', 0, 'https://hooks.example/t', 'zz-tag', 1)",
		"INSERT INTO runs (id, submission_id, step_id, kind, place) VALUES ('zz-of-tag', 's0', 'zz-tagged', 'slack', 6)",
		"INSERT INTO steps (id, form_id, place, kind, is_on, target, waits, added_by, added_at) VALUES ('zz-asks', 'f1', 7, 'slack', 0, 'https://hooks.example/w', 1, 'An agent of ada', '2027-01-02 03:04:05')",
	} {
		if _, err := w.DB().Exec(one); err != nil {
			t.Fatal(err)
		}
	}
}

// asks is the step that waits, as it was shown.
func (w *world) asks() Step {
	return Step{ID: "zz-asks", FormID: "f1", Place: 7, Kind: StepSlack, Target: "https://hooks.example/w", Waits: true}
}

// reads is every method that only reads, and what it answers whoever may see some forms.
func reads(all access.FormScope) map[string]func(w *world) (any, error) {
	return map[string]func(w *world) (any, error){
		"SubmissionsPerDay":        func(w *world) (any, error) { return w.SubmissionsPerDay(7, all) },
		"SubmissionsPerFormPerDay": func(w *world) (any, error) { return w.SubmissionsPerFormPerDay(7) },
		"PerFormStats":             func(w *world) (any, error) { return w.PerFormStats(all) },
		"RecentSubmissions":        func(w *world) (any, error) { return w.RecentSubmissions(5) },
		"TopSpamSignals":           func(w *world) (any, error) { return w.TopSpamSignals(7, all) },
		"HeldSince":                func(w *world) (any, error) { held, total, err := w.HeldSince(7, all); return []int{held, total}, err },
		"GetBroadcast":             func(w *world) (any, error) { return w.GetBroadcast("b1") },
		"GetBroadcastSummary":      func(w *world) (any, error) { return w.GetBroadcastSummary("b1") },
		"ListBroadcasts":           func(w *world) (any, error) { return w.ListBroadcasts("w1") },
		"FailedTries":              func(w *world) (any, error) { return w.FailedTries("b1") },
		"ListFailedDeliveries":     func(w *world) (any, error) { return w.ListFailedDeliveries("b1", 9) },
		"NextTries":                func(w *world) (any, error) { return w.NextTries("b1", time.Now()) },
		"NextPendingDeliveries":    func(w *world) (any, error) { return w.NextPendingDeliveries(9) },
		"DeliveryRecipient":        func(w *world) (any, error) { return w.DeliveryRecipient(w.delivery) },
		"HasPendingDeliveries":     func(w *world) (any, error) { return w.HasPendingDeliveries("b1") },
		"ListSendingBroadcasts":    func(w *world) (any, error) { return w.ListSendingBroadcasts() },
		"Contents":                 func(w *world) (any, error) { return w.Contents() },
		"ListFilterRules":          func(w *world) (any, error) { return w.ListFilterRules() },
		"GetForm":                  func(w *world) (any, error) { return w.GetForm("f1") },
		"FieldRules":               func(w *world) (any, error) { return w.FieldRules("f1") },
		"AddressRules":             func(w *world) (any, error) { return w.AddressRules([]string{"f1"}) },
		"Postal":                   func(w *world) (any, error) { return w.Store.Postal() },
		"NameChosen":               func(w *world) (any, error) { on, chosen, err := w.NameChosen(); return []bool{on, chosen}, err },
		"UsageData":                func(w *world) (any, error) { return w.UsageData() },
		"InUse":                    func(w *world) (any, error) { return w.InUse() },
		"Accepting": func(w *world) (any, error) {
			rules, trap, err := w.Accepting("f1")
			return []any{rules, trap}, err
		},
		"ListForms":            func(w *world) (any, error) { return w.ListForms(all) },
		"FormsTellingAny":      func(w *world) (any, error) { return w.FormsTellingAny([]string{"ada@example.com"}) },
		"Forms":                func(w *world) (any, error) { return w.Forms(all) },
		"NewestHeld":           func(w *world) (any, error) { return w.NewestHeld() },
		"HeldSubmissions":      func(w *world) (any, error) { return w.HeldSubmissions(all, 9, 0) },
		"HeldSubmissionsWhere": func(w *world) (any, error) { return w.HeldSubmissionsWhere(HeldFilter{Forms: all}, 9, 0) },
		"CountHeld":            func(w *world) (any, error) { return w.CountHeld(HeldFilter{Forms: all}) },
		"GetHeldSubmission":    func(w *world) (any, error) { return w.GetHeldSubmission("h1") },
		"HeldCount":            func(w *world) (any, error) { return w.HeldCount() },
		"SubmissionSignals":    func(w *world) (any, error) { return w.SubmissionSignals("h1") },
		"NavCounts":            func(w *world) (any, error) { return w.NavCounts(all) },
		"HeldCountForForm":     func(w *world) (any, error) { return w.HeldCountForForm("f1") },
		"Neighbours": func(w *world) (any, error) {
			newer, older, at, of, err := w.Neighbours("f1", "s1", AnyTag())
			return []any{newer, older, at, of}, err
		},
		"Neighbours, by a tag": func(w *world) (any, error) {
			newer, older, at, of, err := w.Neighbours("f1", "s1", TagFilter{Key: "zz-tag"})
			return []any{newer, older, at, of}, err
		},
		"ListSubmissionsFiltered, by a tag": func(w *world) (any, error) {
			return w.ListSubmissionsFiltered("f1", ReadAny, TagFilter{Key: "zz-tag"}, all, 9, 0)
		},
		"TagsOf":                  func(w *world) (any, error) { return w.TagsOf([]string{"s0", "s1"}) },
		"CountFiltered":           func(w *world) (any, error) { return w.CountFiltered("f1", TagFilter{Key: "zz-tag"}) },
		"TagCounts":               func(w *world) (any, error) { return tagCounts(w.Store, "f1") },
		"HowManyTags":             func(w *world) (any, error) { return w.HowManyTags("f1") },
		"SearchSubmissions":       func(w *world) (any, error) { return w.SearchSubmissions("price", all, 9) },
		"ListSubmissions":         func(w *world) (any, error) { return w.ListSubmissions("f1") },
		"ListSubmissionsFiltered": func(w *world) (any, error) { return w.ListSubmissionsFiltered("f1", ReadAny, AnyTag(), all, 9, 0) },
		"ListSubmissionsAfter": func(w *world) (any, error) {
			return w.ListSubmissionsAfter("f1", ReadAny, AnyTag(), all, Place{At: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)}, 9, 0)
		},
		"CountAllSubmissions":      func(w *world) (any, error) { return w.CountAllSubmissions(all) },
		"GetSubmission":            func(w *world) (any, error) { return w.GetSubmission("s1") },
		"ListSubmissionsPaged":     func(w *world) (any, error) { return w.ListSubmissionsPaged("f1", 9, 0) },
		"CountSubmissions":         func(w *world) (any, error) { return w.CountSubmissions("f1") },
		"UnreadCount":              func(w *world) (any, error) { return w.UnreadCount("f1") },
		"AcceptedBefore":           func(w *world) (any, error) { return w.AcceptedBefore("s1") },
		"GetWaitlist":              func(w *world) (any, error) { return w.GetWaitlist("w1") },
		"ListWaitlists":            func(w *world) (any, error) { return w.ListWaitlists() },
		"NextPosition":             func(w *world) (any, error) { return w.NextPosition("w1") },
		"CountEntries":             func(w *world) (any, error) { return w.CountEntries("w1") },
		"ListEntriesPaged":         func(w *world) (any, error) { return w.ListEntriesPaged("w1", 9, 0) },
		"ListEntries":              func(w *world) (any, error) { return w.ListEntries("w1") },
		"Tally":                    func(w *world) (any, error) { return w.Tally(time.Now().UTC().Format("2006-01")) },
		"Waiting":                  func(w *world) (any, error) { return w.Waiting(all) },
		"LetInSince":               func(w *world) (any, error) { return w.LetInSince(time.Time{}) },
		"OldestWaiting":            func(w *world) (any, error) { return w.OldestWaiting("f1") },
		"GoesIn":                   func(w *world) (any, error) { return w.GoesIn("h1", roomy()) },
		"Claimed":                  func(w *world) (any, error) { return w.Claimed(time.Now()) },
		"Steps":                    func(w *world) (any, error) { return w.Steps("f1") },
		"Runs":                     func(w *world) (any, error) { return w.Runs("s1") },
		"RunsOf":                   func(w *world) (any, error) { return w.RunsOf("s1") },
		"Missed":                   func(w *world) (any, error) { return w.Missed(StepTwenty) },
		"FormsWithStep":            func(w *world) (any, error) { return w.FormsWithStep(StepTwenty) },
		"Connection":               func(w *world) (any, error) { c, _, err := w.Connection(StepTwenty); return c, err },
		"Failing":                  func(w *world) (any, error) { return w.Failing("f1") },
		"DueRuns":                  func(w *world) (any, error) { runs, _, err := w.DueRuns(time.Now(), 0); return runs, err },
		"NextRun":                  func(w *world) (any, error) { at, _, err := w.NextRun(); return at, err },
		"OwedEntries":              func(w *world) (any, error) { ids, _, err := w.OwedEntries(0); return ids, err },
		"CountSubscribed":          func(w *world) (any, error) { return w.CountSubscribed("w1") },
		"Left":                     func(w *world) (any, error) { return w.Left("w1", "dana@example.com") },
		"Linked":                   func(w *world) (any, error) { return w.Linked("w1", w.leftLink) },
		"EntryOf":                  func(w *world) (any, error) { return w.EntryOf("w1", "amir@example.com") },
		"FormsOfWaitlist":          func(w *world) (any, error) { return w.FormsOfWaitlist("w1") }, // T37
		"LeaveKey, of who has one": func(w *world) (any, error) { return w.LeaveKey("w1", "amir@example.com") },
		"Freebie":                  func(w *world) (any, error) { return w.Freebie("f1") },
		"MadeBy":                   func(w *world) (any, error) { return w.MadeBy("zz-token", "Contact", time.Time{}) },
		"HasMessages":              func(w *world) (any, error) { return w.HasMessages("f2") },
		"LastMessages":             func(w *world) (any, error) { return w.LastMessages(Place{}, 10) },
		"Gift":                     func(w *world) (any, error) { return w.Gift("f1", "zz-key") },
		"GiftOf":                   func(w *world) (any, error) { return w.GiftOf("s0") },
		"GiftMail": func(w *world) (any, error) {
			g, _, err := w.GiftMail("s0")
			return g, err
		},
		"GiftLines": func(w *world) (any, error) {
			lines, _, err := w.GiftLines("f1", 0, 10, time.Now())
			return lines, err
		},
		"LinksAtWork":     func(w *world) (any, error) { return w.LinksAtWork([]string{"s0"}, time.Now()) },
		"HeldLinksAtWork": func(w *world) (any, error) { return w.HeldLinksAtWork(time.Now()) },
		"HasByAnother":    func(w *world) (any, error) { return w.HasByAnother("s0", time.Now()) },
		"FreebieFile": func(w *world) (any, error) {
			var out bytes.Buffer
			err := w.FreebieFile(w.given, &out)
			return out.Bytes(), err
		},
	}
}

func methods() map[string]dbfail.Method[*world] {
	all := access.AllForms()
	writes := map[string]func(w *world) error{
		"BroadcastToWaitlist": func(w *world) error {
			return second(w.BroadcastToWaitlist(Broadcast{ID: "b2", WaitlistID: "w1", Subject: "More"}, nil))
		},
		"StartDelivery":      func(w *world) error { return second(w.StartDelivery(w.delivery)) },
		"ReturnDelivery":     func(w *world) error { return w.ReturnDelivery(w.begun) },
		"SettleDeliveries":   func(w *world) error { return w.SettleDeliveries() },
		"MarkDeliverySent":   func(w *world) error { return w.MarkDeliverySent(w.delivery) },
		"MarkDeliveryFailed": func(w *world) error { return w.MarkDeliveryFailed(w.delivery, "550 no", 3, time.Time{}) },
		"MarkBroadcastDone":  func(w *world) error { return w.MarkBroadcastDone("b1") },
		"AddFilterRule": func(w *world) error {
			return second(w.AddFilterRule(screen.KindAllow, screen.TypeEmail, "b@example.com", ""))
		},
		"DeleteFilterRule": func(w *world) error { return second(w.DeleteFilterRule(w.rule)) },
		"Connect":          func(w *world) error { return w.Connect(aConnection(2, time.Now())) },
		"Disconnect":       func(w *world) error { return w.Disconnect(StepTwenty) },
		"LoseConnection":   func(w *world) error { return second(w.LoseConnection(StepTwenty, "zz-key-1", "zz-why", time.Now())) },
		"ConnectionHolds":  func(w *world) error { return w.ConnectionHolds(StepWebhook, "zz-key-3") },
		"TryMissed":        func(w *world) error { return second(w.TryMissed(StepTwenty)) },
		"CreateForm":       func(w *world) error { return w.CreateForm(Form{ID: "f3", Name: "New"}) },
		"SaveFields":       func(w *world) error { return w.SaveFields("f1", chosenAnew, "zz-trap") },
		"MakeForm": func(w *world) error {
			return w.MakeForm(Form{ID: "f3", Name: "New", Trap: "zz-trap"}, chosenAnew, "zz-token", time.Now())
		},
		"SwitchOnAgentStep": func(w *world) error {
			return second(w.SwitchOnAgentStep("f1", "zz-asks", func([]Step, bool) bool { return true }))
		},
		"ChangeForm": func(w *world) error {
			return w.ChangeForm("f1", Change{Shape: func(now FormNow) (Form, fields.Rules, bool, error) { return now.Form, chosenAnew, true, nil }})
		},
		"AddAgentStep": func(w *world) error {
			_, _, err := w.AddAgentStep(Step{FormID: "f1", Kind: StepWebhook, Target: "https://hooks.example/zz"}, func(Step, Step) bool { return false }, func(one Step, _ []Step, _ bool) Step { return one })
			return err
		},
		"SetWaitingLink": func(w *world) error {
			_, err := w.SetWaitingLink(Freebie{FormID: "f1", Link: "https://shop.example/zz", Subject: "Yours", Text: "Here."}, func(_, asked Freebie) Freebie { return asked })
			return err
		},
		"SaveBasics":     func(w *world) error { return w.SaveBasics("f1", "Renamed", "bea@example.com") },
		"SaveBasicsSeen": func(w *world) error { return w.SaveBasicsSeen("f1", "Renamed", "bea@example.com", "ada@example.com") },
		"SaveStrictness": func(w *world) error { return w.SaveStrictness("f1", 4) },
		"SaveReady": func(w *world) error {
			return w.SaveReady("f1", "Ask us", "Ask", "Thank you", "dark")
		},
		"StopTelling":        func(w *world) error { return second(w.StopTelling("ada@example.com")) },
		"DeleteForm":         func(w *world) error { return w.DeleteForm("f1") },
		"ClearShownHeld":     func(w *world) error { return third(w.ClearShownHeld(w.mark)) },
		"ClearHeld":          func(w *world) error { return second(w.ClearHeld(HeldFilter{Forms: all}, 3)) },
		"DeleteHeld":         func(w *world) error { return second(w.DeleteHeld([]string{"h0", "h1"}, all)) },
		"PurgeHeldOlderThan": func(w *world) error { return second(w.PurgeHeldOlderThan(time.Now())) },
		"MarkRead":           func(w *world) error { return w.MarkRead("s1") },
		"MarkUnread":         func(w *world) error { return w.MarkUnread("s0") },
		"MarkAllRead":        func(w *world) error { return w.MarkAllRead("f1") },
		"MarkFilteredRead":   func(w *world) error { return w.MarkFilteredRead("f1", TagFilter{Key: "zz-tag"}) },
		"DeleteSubmission":   func(w *world) error { return w.DeleteSubmission("s1") },
		"DeleteSubmissions":  func(w *world) error { return second(w.DeleteSubmissions("f1", []string{"s0", "s1"})) },
		"CreateWaitlist":     func(w *world) error { return w.CreateWaitlist(Waitlist{ID: "w2", Name: "New"}) },
		"UpdateWaitlist":     func(w *world) error { return w.UpdateWaitlist(Waitlist{ID: "w1", Name: "Renamed"}) },
		"DeleteWaitlist":     func(w *world) error { return w.DeleteWaitlist("w1") },
		"DeleteEntry":        func(w *world) error { return w.DeleteEntry("w1", "chen") },
		"TakeSubmission": func(w *world) error {
			return second(w.TakeSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}", RuleID: w.rule}, roomy()))
		},
		"TakeSubmission, of one that waits": func(w *world) error {
			return second(w.TakeSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}"}, Allow(time.Now(), 0, 0, 14)))
		},
		"TakeHeldSubmission": func(w *world) error {
			return second(w.TakeHeldSubmission(Submission{ID: "new", FormID: "f1", RawData: "{}", RuleID: w.rule}, 9, 6,
				[]SpamSignal{{Check: "markup", Field: "a", Match: "x", Weight: 4}, {Check: "repeat", Field: "b", Match: "y", Weight: 5}}, roomy()))
		},
		"TakeEntry": func(w *world) error {
			return second(w.TakeEntry(WaitlistEntry{ID: "new", WaitlistID: "w1", Email: "new@example.com"}, roomy()))
		},
		"TakeEntry, of who left": func(w *world) error {
			return second(w.TakeEntry(WaitlistEntry{ID: "new", WaitlistID: "w1", Email: "dana@example.com"}, roomy()))
		},
		"DeleteEntry, of who left": func(w *world) error { return w.DeleteEntry("w1", "dana") },
		"LeaveKey":                 func(w *world) error { return second(w.LeaveKey("w1", "chen@example.com")) },
		"Leave":                    func(w *world) error { return w.Leave("w1", w.link, time.Now()) },
		"JoinAgain":                func(w *world) error { return w.JoinAgain("w1", w.leftLink) },
		"HoldByHand":               func(w *world) error { return second(w.HoldByHand("s1", "ada", roomy())) },
		"ReleaseHeld":              func(w *world) error { return second(w.ReleaseHeld([]string{"h0", "h1", "h2"}, roomy())) },
		"ReleaseWaiting":           func(w *world) error { return second(w.ReleaseWaiting(roomy())) },
		"TellCameIn":               func(w *world) error { return second(w.TellCameIn("f1", "", "someone", always, time.Now())) },
		"DropWaiting":              func(w *world) error { return second(w.DropWaiting(time.Now().AddDate(0, 2, 0))) },
		"DropHeld":                 func(w *world) error { return second(w.DropHeld(time.Now().AddDate(0, 0, 15))) },
		"ClaimEntry":               func(w *world) error { return third(w.ClaimEntry("chen", time.Now(), 2)) },
		"UnclaimEntry":             func(w *world) error { return w.UnclaimEntry("bea") },
		"EntrySent":                func(w *world) error { return w.EntrySent("chen") },
		"EntryFailed":              func(w *world) error { return second(w.EntryFailed("chen")) },
		"AddStep": func(w *world) error {
			return second(w.AddStep(Step{FormID: "f1", Kind: StepEmail, On: true, Target: "new@example.com"}))
		},
		"SaveStep": func(w *world) error {
			return w.SaveStep(Step{ID: "zz-one", Kind: StepEmail, Target: "other@example.com"})
		},
		"AddStep, for a tag": func(w *world) error {
			return second(w.AddStep(Step{FormID: "f1", Kind: StepEmail, On: true, Target: "new@example.com", OnlyTag: "zz-tag"}))
		},
		"TurnOn": func(w *world) error { return second(w.TurnOn(w.asks())) },
		"ChangeStep": func(w *world) error {
			return w.ChangeStep(Step{ID: "zz-one", Target: "other@example.com", OnlyTag: "zz-tag"})
		},
		"ChangeStep, of a tag": func(w *world) error {
			return w.ChangeStep(Step{ID: "zz-tagged", Target: "https://hooks.example/t", OnlyTag: "other"})
		},
		"Tag":   func(w *world) error { return second(w.Tag("s2", "zz-tag", false, time.Now())) },
		"Untag": func(w *world) error { return second(w.Untag("s0", "zz-tag", time.Now())) },
		"ChangeStep, of Twenty": func(w *world) error {
			return w.ChangeStep(Step{ID: "zz-crm", Fields: MapTo([]Mapped{{From: "email", To: ToEmail}})})
		},
		"SwitchOnStep":  func(w *world) error { return w.SwitchOnStep("zz-one") },
		"SwitchOffStep": func(w *world) error { return w.SwitchOffStep("zz-one") },
		"ShiftStep":     func(w *world) error { return w.ShiftStep("zz-two", -1) },
		"MoveStep":      func(w *world) error { return w.MoveStep("zz-two", 1) },
		"RemoveStep":    func(w *world) error { return w.RemoveStep("zz-one") },
		"ClaimRun":      func(w *world) error { _, _, _, err := w.ClaimRun("zz-waits", time.Now()); return err },
		"RunDone":       func(w *world) error { return w.RunDone("zz-begun", "Sent", time.Now()) },
		"RunFailed": func(w *world) error {
			return w.RunFailed("zz-begun", "", "No answer", time.Now(), time.Now().Add(time.Minute))
		},
		"RunLeftOut":          func(w *world) error { return w.RunLeftOut("zz-begun", WhyPlan, "", time.Now()) },
		"RunPutBack":          func(w *world) error { return w.RunPutBack("zz-begun", time.Time{}) },
		"AgainRun":            func(w *world) error { return second(w.AgainRun("zz-failed", time.Now())) },
		"OweConfirmation":     func(w *world) error { return w.OweConfirmation("bea") },
		"OweTried":            func(w *world) error { return w.OweTried("bea") },
		"SettleConfirmations": func(w *world) error { return w.SettleConfirmations() },
		"SaveFreebie": func(w *world) error {
			return w.SaveFreebie(Freebie{FormID: "f1", Name: "new.pdf", Subject: "New", Since: time.Now()}, strings.NewReader("new"))
		},
		"SaveFreebie, of its words": func(w *world) error {
			return w.SaveFreebie(Freebie{FormID: "f1", Subject: "New", Since: time.Now()}, nil)
		},
		"RemoveFreebie": func(w *world) error { return w.RemoveFreebie("f1") },
		"TurnOnLink":    func(w *world) error { return second(w.TurnOnLink(w.given)) },
		"DropLink":      func(w *world) error { return w.DropLink("f1") },
		"ChooseName":    func(w *world) error { return w.ChooseName(true) },
		"EmailKey":      func(w *world) error { return second(w.EmailKey("s0")) },
		"SendUsageData": func(w *world) error { return w.SendUsageData(false) },
		"TakeWeekly":    func(w *world) error { return second(w.TakeWeekly(time.Now())) },
		"KeepWeekly":    func(w *world) error { return w.KeepWeekly("zz-turn") },
		"FailWeekly":    func(w *world) error { return w.FailWeekly("zz-turn") },
		"GoesWeekly":    func(w *world) error { return second(w.GoesWeekly("zz-turn", "{zz2}")) },
		"SendFreebieAgain": func(w *world) error {
			_, _, err := w.SendFreebieAgain("f1", "s0", time.Now())
			return err
		},
	}
	out := map[string]dbfail.Method[*world]{
		// Asked again: there is nothing to do, or something was seen before.
		// ReleaseHeld passes over what is not held, and GetHeldSubmission says why.
		"ReleaseHeld, of one that is not held": {Ask: func(w *world) error { return second(w.ReleaseHeld([]string{"s1", "gone"}, roomy())) }},
		"Tag, of one that is held":             {Ask: func(w *world) error { return second(w.Tag("h1", "zz-tag", false, time.Now())) }, Writes: true, Says: ErrTagHeld},
		"Tag, of one that is gone":             {Ask: func(w *world) error { return second(w.Tag("gone", "zz-tag", false, time.Now())) }, Writes: true, Says: ErrSubmissionGone},
		"HoldByHand, of one that is held":      {Ask: func(w *world) error { return second(w.HoldByHand("h1", "ada", roomy())) }, Writes: true, Says: ErrNotFound},
		"HoldByHand, of one that is gone":      {Ask: func(w *world) error { return second(w.HoldByHand("gone", "ada", roomy())) }, Writes: true, Says: ErrSubmissionGone},
	}
	for name, ask := range reads(access.AllForms()) {
		out[name] = dbfail.Method[*world]{Ask: func(w *world) error { return second(ask(w)) }}
	}
	for name, ask := range writes {
		out[name] = dbfail.Method[*world]{Ask: ask, Writes: true}
	}
	return out
}

// TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble holds the list above to be whole.
func TestEveryMethodOfTheStoreIsAskedWhatItSaysInTrouble(t *testing.T) { // T15-AC2
	t.Parallel()
	elsewhere := map[string]string{
		"Close": "ends it", "DB": "gives the handle",
		"BringUpToDate": "another file; internal/backup", "Usable": "another file; internal/backup", "CopyFrom": "another file; internal/backup",
	}
	people := reflect.TypeFor[*access.Accounts]()
	for i := range people.NumMethod() {
		elsewhere[people.Method(i).Name] = "about people; internal/access/failing_test.go"
	}
	for _, problem := range dbfail.Whole(reflect.TypeFor[*Store](), methods(), elsewhere) {
		t.Errorf("T15-AC2 %s", problem)
	}
}

// TestWhatTheDataCanNotGiveIsAnError: whichever query is refused, the method says so with
// the reason, and never that something isn't there. A write leaves everything as it was.
func TestWhatTheDataCanNotGiveIsAnError(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	w.someWait(t)
	w.someOwed(t)
	w.someChosen(t)
	w.someTagged(t)
	dbfail.Refused(t, w.DB(), w, methods())
}

// TestAWriteThatFailsHalfWayKeepsNothing: SQLite refuses to change one of the tables that
// a method writes to, after the method has written to another. It is an error with the
// reason, and nothing of the write is there.
func TestAWriteThatFailsHalfWayKeepsNothing(t *testing.T) { // T15-AC2
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	w := aWorld(t)
	w.someWait(t)
	w.someOwed(t)
	w.someChosen(t)
	w.someTagged(t)
	if half := dbfail.Half(t, w.DB(), w, methods()); half < 24 {
		t.Errorf("there are %d second tables, so this tests little of it", half)
	}
}

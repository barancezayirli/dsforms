package store

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// What an organization's database does with a message when its plan has limits: it goes to
// the inbox, waits, is held, or is held and hidden, and the month is counted with it.

// noon is the moment most of these tests begin at.
var noon = time.Date(2027, 3, 10, 12, 0, 0, 0, time.UTC)

// at is a moment in UTC, "2027-03-31 23:59:59".
func at(t testing.TB, when string) time.Time {
	t.Helper()
	moment, err := time.Parse(time.DateTime, when)
	if err != nil {
		t.Fatal(err)
	}
	return moment
}

// secret is in every word a visitor typed, too long to stand in a random key by chance, and visitor is the address they typed it at.
const secret, visitor = "qx7typed", "203.0.113.77"

// box is an organization's database with two forms and two waitlists, and a clock.
type box struct {
	*Store
	t   testing.TB
	now time.Time
}

func newBox(t testing.TB, path string) *box {
	t.Helper()
	s, err := OpenWork(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	b := &box{Store: s, t: t, now: noon}
	for _, id := range []string{"f1", "f2"} {
		b.must(s.CreateForm(Form{ID: id, Name: "Form " + id}))
	}
	for _, id := range []string{"w1", "w2"} {
		b.must(s.CreateWaitlist(Waitlist{ID: id, Name: "List " + id}))
	}
	return b
}

func inMemoryBox(t testing.TB) *box { return newBox(t, ":memory:") }

// inFile is one that several programs can open.
func inFile(t testing.TB) (b *box, path string) {
	path = filepath.Join(t.TempDir(), "work.db")
	return newBox(t, path), path
}

func (b *box) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

// want fails unless the two are the same when they are printed.
func (b *box) want(what string, got, want any) {
	b.t.Helper()
	if g, w := short(got), short(want); g != w {
		b.t.Errorf("%s: %s, want %s", what, g, w)
	}
}

// later puts the clock on by a minute, so that no two come in one second.
func (b *box) later() time.Time {
	b.now = b.now.Add(time.Minute)
	return b.now
}

// limits is an Allowance at the time of the clock, with 14 days for a held one.
func (b *box) limits(messages, held int) Allowance { return Allow(b.now, messages, held, 14) }

// typed is a message as its visitor sent it now.
func (b *box) typed(id, form string) Submission {
	return Submission{
		ID: id, FormID: form, IP: visitor, CreatedAt: b.now,
		RawData: fmt.Sprintf(`{"%[1]sfield":"%[1]s","email":"%[1]s-%[2]s@example.com","message":"%[1]sword %[2]s"}`, secret, id),
	}
}

var reasons = []SpamSignal{
	{Check: "markup", Field: secret + "field", Match: secret + "match", Weight: 5},
	{Check: "repeat", Field: "message", Match: secret + "again", Weight: 4},
}

// comes is a message a minute later, with room for so many a month.
func (b *box) comes(id string, messages int) Outcome {
	b.t.Helper()
	b.later()
	out, err := b.TakeSubmission(b.typed(id, "f1"), b.limits(messages, 100))
	b.must(err)
	return out
}

// spam is a message the filter holds a minute later, when so many held ones can be read.
func (b *box) spam(id string, held int) Outcome {
	b.t.Helper()
	b.later()
	out, err := b.TakeHeldSubmission(b.typed(id, "f1"), 9, 6, reasons, b.limits(0, held))
	b.must(err)
	return out
}

// joins is a sign-up a minute later, with room for so many a month.
func (b *box) joins(id string, messages int) Joined {
	b.t.Helper()
	b.later()
	j, err := b.TakeEntry(b.person(id, "w1"), b.limits(messages, 100))
	b.must(err)
	return j
}

func (b *box) person(id, list string) WaitlistEntry {
	return WaitlistEntry{ID: id, WaitlistID: list, Email: secret + "-" + id + "@example.com", IP: visitor, CreatedAt: b.now,
		RawData: fmt.Sprintf(`{"name":"%s %s"}`, secret, id)}
}

func (b *box) release(messages int, ids ...string) Released {
	b.t.Helper()
	r, err := b.ReleaseHeld(ids, b.limits(messages, 100))
	b.must(err)
	return r
}

func (b *box) letIn(messages int) LetIn {
	b.t.Helper()
	in, err := b.ReleaseWaiting(b.limits(messages, 100))
	b.must(err)
	return in
}

func idsOf(subs []Submission) string {
	return strings.Join(subIDs(subs), " ")
}

// short is v as these tests write it: what was let in by its ids, "m1 m2|p1", what was given
// back as "h1, 2 wait", and counts as "3/1".
func short(v any) string {
	switch v := v.(type) {
	case LetIn:
		var people []string
		for _, e := range v.Entries {
			people = append(people, e.ID)
		}
		return idsOf(v.Messages) + "|" + strings.Join(people, " ")
	case Released:
		return fmt.Sprintf("%s, %d wait", idsOf(v.In), v.Waiting)
	case Tally:
		return fmt.Sprintf("%d/%d", v.Accepted, v.Held)
	}
	return fmt.Sprint(v)
}

// waiting is how many wait.
func (b *box) waiting() (n int) {
	b.t.Helper()
	days, err := b.Waiting(access.AllForms())
	b.must(err)
	for _, day := range days {
		n += day.Count
	}
	return n
}

// sees is all there is, each list from the oldest: the inbox, the quarantine with a "?" for
// what is hidden, the people on the waitlists, how many wait, and the counts of the month.
func (b *box) sees() string {
	b.t.Helper()
	inbox, err := b.ListSubmissionsFiltered("", ReadAny, AnyTag(), access.AllForms(), 10000, 0)
	b.must(err)
	slices.Reverse(inbox)
	quarantine, err := b.HeldSubmissions(access.AllForms(), 10000, 0)
	b.must(err)
	slices.Reverse(quarantine)
	held := subIDs(quarantine)
	for i, sub := range quarantine {
		if sub.Hidden {
			held[i] += "?"
		}
	}
	var people []string
	for _, list := range []string{"w1", "w2"} {
		on, err := b.ListEntriesPaged(list, 10000, 0)
		b.must(err)
		for _, e := range on {
			people = append(people, e.ID)
		}
	}
	counts, err := b.Tally(b.now.UTC().Format("2006-01"))
	b.must(err)
	return fmt.Sprintf("in %s; held %s; people %s; %d wait; %v", idsOf(inbox), strings.Join(held, " "), strings.Join(people, " "), b.waiting(), short(counts))
}

func TestTheOnesAfterTheLastOfTheMonthWait(t *testing.T) { // ORG-AC19, ORG-D3
	t.Parallel()
	b := inMemoryBox(t)
	b.want("ORG-AC19 the first", b.comes("m1", 3), InInbox)
	b.want("ORG-D3 a sign-up counts like a message", b.joins("p1", 3), Joined{Position: 1})
	b.want("ORG-AC19 the last there is room for", b.comes("m2", 3), InInbox)
	b.want("ORG-AC19 the one after it", b.comes("m3", 3), Waits)
	b.want("ORG-D3 a sign-up over the limit has its position", b.joins("p2", 3), Joined{Position: 2, Waits: true})
	b.want("ORG-AC19 one more", b.comes("m4", 3), Waits)
	b.want("ORG-AC19 all there is", b.sees(), "in m1 m2; held ; people p1; 3 wait; 3/0")
	b.want("ORG-AC19 with a bigger plan the next one is let in, before those that wait are", b.comes("m5", 4), InInbox)
	b.want("ORG-AC19 and the next waits again", b.comes("m6", 4), Waits)
	b.want("ORG-AC19 all there is", b.sees(), "in m1 m2 m5; held ; people p1; 4 wait; 4/0")
}

// TestWhereItGoes is each kind of what comes with each kind of room, one of them used.
func TestWhereItGoes(t *testing.T) { // ORG-AC19, ORG-AC21, ORG-AC29, ORG-D3
	t.Parallel()
	const in, over, install = "in the inbox/held/false/2/2", "waits/held, and can't be read/true/1/1", "in the inbox/held/false/1/1"
	for what, tc := range map[string]struct {
		a    Allowance
		want string // a message / a held one / whether a sign-up waits / the tally of messages / of held ones
	}{
		"room for one more":             {Allow(noon, 2, 2, 14), in},
		"room for many more":            {Allow(noon, 900, 900, 14), in},
		"room for messages alone":       {Allow(noon, 2, 1, 14), "in the inbox/held, and can't be read/false/2/1"},
		"room for held ones alone":      {Allow(noon, 1, 2, 14), "waits/held/true/1/2"},
		"full":                          {Allow(noon, 1, 1, 14), over},
		"more used than the plan has":   {Allow(noon, 0, 0, 14), over},
		"numbers below zero":            {Allow(noon, -1, -1, -1), over},
		"an install":                    {NoLimit(), install},
		"an Allowance nobody asked for": {Allowance{}, over},
	} {
		message, held, person := inMemoryBox(t), inMemoryBox(t), inMemoryBox(t)
		message.comes("m1", 1)
		held.spam("h1", 1)
		person.comes("m1", 1)

		gone, err := message.TakeSubmission(message.typed("m2", "f1"), tc.a)
		message.must(err)
		kept, err := held.TakeHeldSubmission(held.typed("h2", "f1"), 9, 6, reasons, tc.a)
		held.must(err)
		joined, err := person.TakeEntry(person.person("p1", "w1"), tc.a)
		person.must(err)
		if joined.Position != 1 || joined.Already {
			t.Errorf("ORG-D3 with %s a sign-up is told %+v, want position 1", what, joined)
		}
		a, err := message.Tally("2027-03")
		message.must(err)
		h, err := held.Tally("2027-03")
		held.must(err)
		p, err := person.Tally("2027-03")
		person.must(err)
		message.want("ORG-AC19 with "+what, fmt.Sprintf("%s/%s/%v/%d/%d", gone, kept, joined.Waits, a.Accepted, h.Held), tc.want)
		message.want("ORG-D3 with "+what+", sign-ups are counted as messages", p, a)
		message.want("ORG-R12 with "+what+", held ones are not counted as messages", h.Accepted, 0)

		// Nothing is lost, whatever the room.
		message.want("ORG-AC19 with "+what+", messages stored", value(t, message.Store, "SELECT COUNT(*) FROM submissions"), 2)
		held.want("ORG-AC21 with "+what+", held ones stored", value(t, held.Store, "SELECT COUNT(*) FROM submissions WHERE is_held = 1"), 2)
		person.want("ORG-D3 with "+what+", sign-ups stored", value(t, person.Store, "SELECT COUNT(*) FROM waitlist_entries"), 1)
	}
}

// value is what one question to the database itself answers.
func value(t testing.TB, s *Store, query string, args ...any) string {
	t.Helper()
	var v string
	if err := s.DB().QueryRow(query, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v
}

// TestAStepLetsInWhoWaitsForRoom: the message that it goes with was counted, so its person takes no other
// place of the month, and nobody else who waits comes in with them. Whoever types their address on the
// website again goes on waiting.
func TestAStepLetsInWhoWaitsForRoom(t *testing.T) { // ACT-AC22, E12, E25
	t.Parallel()
	b := inMemoryBox(t)
	b.joins("p1", 1)
	b.joins("p2", 1)
	b.joins("p3", 1)
	first, third := b.person("p1", "w1").Email, b.person("p3", "w1").Email
	is := func() string {
		counts, err := b.Tally(b.now.UTC().Format("2006-01"))
		b.must(err)
		return fmt.Sprintf("%s; %d wait; %s", b.onIt(), b.waiting(), short(counts))
	}
	b.want("all there is", is(), "1 "+first+"; 2 wait; 1/0")
	again := func(id string, by JoinedBy, limits Allowance) Joined {
		b.later()
		e := b.person("p3", "w1")
		e.ID, e.Email, e.By = id, strings.ToUpper(e.Email), by
		j, err := b.TakeEntry(e, limits)
		b.must(err)
		return j
	}
	b.want("ORG-AC19 by the website", again("site", ThePerson, b.limits(1, 100)), Joined{Position: 3, Already: true, Waits: true})
	j := again("step", AStep, Allowance{})
	if j.Waits || j.Position != 3 || j.Left || j.TakenOff {
		t.Errorf("ACT-AC22 by a step it is %+v, want number 3, who waits no more", j)
	}
	b.want("ACT-AC22 all there is", is(), "1 "+first+", 3 "+third+"; 1 wait; 1/0")
	for range 2 {
		b.must(second(b.DropWaiting(b.now.AddDate(0, 2, 0))))
		b.want("ACT-AC22 after the last day of those who wait", is(), "1 "+first+", 2 "+third+"; 0 wait; 1/0")
		b.want("ACT-AC22 and with room for all there comes in", b.letIn(99), "|")
	}
}

// TestTheZeroAllowanceLosesNothing: whoever forgets to ask has everything wait, for a whole
// month, and held ones kept as an install keeps them.
func TestTheZeroAllowanceLosesNothing(t *testing.T) { // ORG-R13
	t.Parallel()
	b := inMemoryBox(t)
	b.now = time.Now().UTC().Truncate(time.Second)
	_, err := b.TakeSubmission(b.typed("m1", "f1"), Allowance{})
	b.must(err)
	_, err = b.TakeEntry(b.person("p1", "w1"), Allowance{})
	b.must(err)
	_, err = b.TakeHeldSubmission(b.typed("h1", "f1"), 9, 6, reasons, Allowance{})
	b.must(err)
	n, err := b.DropWaiting(b.now.AddDate(0, 0, 27))
	b.want("ORG-R13 after 27 days of waiting there went", fmt.Sprint(n, err), "0 <nil>")
	n, err = b.DropHeld(b.now.AddDate(1, 0, 0))
	b.want("ORG-R14 of held ones without a last day there went", fmt.Sprint(n, err), "0 <nil>")
	n, err = b.PurgeHeldOlderThan(b.now.Add(-time.Hour))
	b.want("ORG-R14 of held ones that are new there went", fmt.Sprint(n, err), "0 <nil>")
	b.want("ORG-R13 all there is", b.sees(), "in ; held h1?; people ; 2 wait; 0/0")
	in, err := b.ReleaseWaiting(Allowance{})
	b.want("ORG-R13 it lets in", fmt.Sprint(short(in), err), "|<nil>")
	r, err := b.ReleaseHeld([]string{"h1"}, Allowance{})
	b.want("ORG-R13 a held one given back", fmt.Sprint(short(r), err), ", 1 wait<nil>")
	_, err = b.PurgeHeldOlderThan(b.now.Add(time.Hour))
	b.must(err)
	b.want("ORG-R13 all there is", b.sees(), "in ; held ; people ; 3 wait; 0/0")
}

func TestTheMonthIsTheOneInUTC(t *testing.T) { // ORG-R12
	t.Parallel()
	b := inMemoryBox(t)
	east, west := time.FixedZone("", 14*3600), time.FixedZone("", -12*3600)
	take := func(id string, now time.Time) Outcome {
		out, err := b.TakeSubmission(Submission{ID: id, FormID: "f1", RawData: "{}", CreatedAt: now}, Allow(now, 1, 1, 14))
		b.must(err)
		return out
	}
	// In the east it is April already, in the west still March.
	b.want("ORG-R12 the first of March", take("m1", at(t, "2027-03-31 23:59:58").In(east)), InInbox)
	b.want("ORG-R12 the second of March", take("m2", at(t, "2027-03-31 23:59:59").In(east)), Waits)
	b.want("ORG-R12 the first of April", take("m3", at(t, "2027-04-01 00:00:00").In(west)), InInbox)
	b.want("ORG-R12 the second of April", take("m4", at(t, "2027-04-01 00:00:01").In(west)), Waits)
	b.want("ORG-R12 the same month a year later", take("m5", at(t, "2028-03-31 12:00:00")), InInbox)
	for month, want := range map[string]string{"2027-03": "1/0", "2027-04": "1/0", "2028-03": "1/0", "2027-05": "0/0"} {
		got, err := b.Tally(month)
		b.must(err)
		b.want("ORG-R12 the count of "+month, got, want)
	}
}

func TestAWaveOfSpamTakesNoneOfTheMonth(t *testing.T) { // ORG-AC22, ORG-AC21, ORG-D2
	t.Parallel()
	b := inMemoryBox(t)
	var stored, want []string
	for i := range 40 {
		id := fmt.Sprintf("h%02d", i)
		outcome, mark := HeldHidden, "?"
		if i < 3 {
			outcome, mark = Held, ""
		}
		b.want("ORG-AC21 number "+id, b.spam(id, 3), outcome)
		stored, want = append(stored, id), append(want, id+mark)
	}
	b.want("ORG-AC22 the next real message", b.comes("m1", 1), InInbox)
	b.want("ORG-AC22 all there is", b.sees(), "in m1; held "+strings.Join(want, " ")+"; people ; 0 wait; 1/3")

	b.now = at(t, "2027-04-01 00:00:00")
	b.want("ORG-D2 a new month has its own allowance", b.spam("h40", 3), Held)
	_, err := b.DeleteHeld(stored, access.AllForms())
	b.must(err)
	b.want("ORG-R14 the new month", b.sees(), "in m1; held h40; people ; 0 wait; 0/1")
}

// TestDeletingGivesNothingBack, by any way there is to delete.
func TestDeletingGivesNothingBack(t *testing.T) { // ORG-R12, ORG-R14, ORG-AC21
	t.Parallel()
	all := access.AllForms()
	for what, remove := range map[string]func(b *box) error{
		"messages one by one": func(b *box) error {
			b.must(b.DeleteSubmission("m1"))
			return b.DeleteSubmission("m2")
		},
		"messages at once":           func(b *box) error { return second(b.DeleteSubmissions("f1", []string{"m1", "m2"})) },
		"a form with all of its own": func(b *box) error { b.must(b.DeleteForm("f1")); return b.CreateForm(Form{ID: "f1", Name: "Again"}) },
		"a waitlist with all of its own": func(b *box) error {
			b.must(b.DeleteWaitlist("w1"))
			return b.CreateWaitlist(Waitlist{ID: "w1", Name: "Again"})
		},
		"a sign-up":                     func(b *box) error { return b.DeleteEntry("w1", "p1") },
		"held ones by hand":             func(b *box) error { return second(b.DeleteHeld([]string{"h1", "h2"}, all)) },
		"the whole quarantine":          func(b *box) error { return second(b.ClearHeld(HeldFilter{Forms: all}, 3)) },
		"held ones whose days are over": func(b *box) error { return second(b.DropHeld(b.now.AddDate(1, 0, 0))) },
		"what waited":                   func(b *box) error { return second(b.DropWaiting(b.now.AddDate(1, 0, 0))) },
	} {
		b := inMemoryBox(t)
		b.comes("m1", 3)
		b.comes("m2", 3)
		b.joins("p1", 3)
		b.comes("m3", 3)
		for _, id := range []string{"h1", "h2", "h3"} {
			b.spam(id, 2)
		}
		before := b.sees()
		b.want("ORG-R12 to begin with", before, "in m1 m2; held h1 h2 h3?; people p1; 1 wait; 3/2")
		b.must(remove(b))
		if after := b.sees(); after == before || !strings.HasSuffix(after, "; 3/2") {
			t.Errorf("ORG-R12 %s are deleted, and then it is %q; want less than %q with the same counts", what, after, before)
		}
		if held, err := b.HeldSubmissions(all, 9, 0); err != nil || slices.ContainsFunc(held, func(s Submission) bool { return s.ID == "h3" && !s.Hidden }) {
			t.Errorf("ORG-R14 %s are deleted, and that opened a hidden one: %v", what, err)
		}
		b.want("ORG-R12 the next message after "+what, b.comes("m9", 3), Waits)
		b.want("ORG-R14 the next held one after "+what, b.spam("h9", 2), HeldHidden)
	}
}

// TestOneMessageIsCountedOnce, however often it goes to the quarantine and back.
func TestOneMessageIsCountedOnce(t *testing.T) { // ORG-R12, ORG-AC19
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 2)
	b.spam("h1", 5)
	for range 3 {
		for _, id := range []string{"m1", "h1"} {
			if id == "m1" {
				_, err := b.HoldByHand(id, "ada", b.limits(2, 5))
				b.must(err)
			}
			b.release(2, id)
		}
		b.want("ORG-R12 back in the inbox", b.sees(), "in m1 h1; held ; people ; 0 wait; 2/1")
		_, err := b.HoldByHand("h1", "ada", b.limits(2, 5))
		b.must(err)
		b.want("ORG-R12 held by hand", b.sees(), "in m1; held h1; people ; 0 wait; 2/1")
		b.want("ORG-R12 the month is full all the same", b.comes("x", 2), Waits)
		b.must(second(b.DropWaiting(b.now.AddDate(1, 0, 0))))
		// Its place is its own: it does not wait though the month is full.
		b.want("ORG-R12 given back", b.release(2, "h1"), "h1, 0 wait")
	}
	// In another month too.
	_, err := b.HoldByHand("m1", "ada", b.limits(2, 5))
	b.must(err)
	b.now = at(t, "2027-04-02 08:00:00")
	b.want("ORG-R12 given back a month later", b.release(0, "m1"), "m1, 0 wait")
	b.want("ORG-R12 the new month", b.sees(), "in m1 h1; held ; people ; 0 wait; 0/0")
}

// TestHeldByHandStaysReadable: somebody could read it already. It takes nothing of the
// allowance for spam, and has the days of the plan.
func TestHeldByHandStaysReadable(t *testing.T) { // ORG-R14, ORG-AC23
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 9)
	b.spam("h1", 0)
	b.want("ORG-R14 a hidden one given back in a full month", b.release(1, "h1"), ", 1 wait")
	in := b.letIn(9)
	b.want("ORG-R14 let in", in, "h1|")
	if len(in.Messages) != 1 || in.Messages[0].Hidden || in.Messages[0].Data["message"] != secret+"word h1" {
		t.Errorf("ORG-R14 let in is %+v; want all of it", in.Messages)
	}
	for _, id := range []string{"m1", "h1"} {
		b.later()
		sub, err := b.HoldByHand(id, "ada", Allow(b.now, 9, 0, 5))
		b.must(err)
		if sub.ID != id || !sub.IsHeld || sub.Hidden || sub.Data["message"] != secret+"word "+id || !sub.HeldAt.Equal(b.now) {
			t.Errorf("ORG-R14 held by hand %s is %+v", id, sub)
		}
	}
	b.want("ORG-R14 all there is", b.sees(), "in ; held m1 h1; people ; 0 wait; 2/0")
	signals, err := b.SubmissionSignals("m1")
	b.must(err)
	b.want("ORG-R14 the reason of one held by hand", signals, "[{manual  ada 0}]")
	n, err := b.DropHeld(b.now.AddDate(0, 0, 5))
	b.want("ORG-AC23 five days after the second, and more after the first, there went", fmt.Sprint(n, err), "1 <nil>")
	b.want("ORG-R14 the filter's next one is above the allowance still", b.spam("h2", 0), HeldHidden)
}

// TestNotSpam: 40 are picked, and there is room for 3.
func TestNotSpam(t *testing.T) { // ORG-AC21, design E8
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 5)
	var picked []string
	for i := range 40 {
		id := fmt.Sprintf("h%02d", i)
		b.spam(id, 2)
		picked = append([]string{id}, picked...) // the page has the newest at the top
	}
	_, err := b.HoldByHand("m1", "ada", b.limits(5, 2))
	b.must(err)
	b.comes("m2", 5)
	b.now = at(t, "2027-03-31 10:00:00")
	picked = append(picked, "m1", "m2", "h07", "gone", "")
	r := b.release(5, picked...)
	b.want("ORG-AC21 with room for 3 more", r, "m1 h00 h01 h02, 37 wait")
	b.want("ORG-R14 so many took a place: m1 was counted when it came", r.Took, 3)
	for _, sub := range r.In {
		if sub.Data["message"] != secret+"word "+sub.ID || sub.IP != visitor || sub.Hidden || sub.IsHeld || sub.Read {
			t.Errorf("ORG-AC21 given back is %+v; want all of it, unread", sub)
		}
		if sub.Notified != (sub.ID == "m1") {
			t.Errorf("ORG-AC20 %s is given back with Notified %v; only what the filter held was never told of", sub.ID, sub.Notified)
		}
	}
	b.want("ORG-AC21 all there is", b.sees(), "in m1 h00 h01 h02 m2; held ; people ; 37 wait; 5/2")
	days, err := b.Waiting(access.AllForms())
	b.must(err)
	b.want("ORG-AC21 they wait for a month from now on", days, []WaitingDay{{FormID: "f1", Came: at(t, "2027-03-10 00:00:00"), Until: at(t, "2027-04-30 00:00:00"), Count: 37}})
	b.want("ORG-AC21 once more", b.release(5, picked...), ", 0 wait")
	b.want("ORG-AC21 more room", b.letIn(7), "h03 h04|")

	// Whatever it was counted as when it came, a released one counts when it is released.
	b.spam("h40", 9)
	b.now = at(t, "2027-04-02 10:00:00")
	april := b.release(1, "h40")
	b.want("ORG-R12 released in April", april, "h40, 0 wait")
	b.want("ORG-R12 so many took a place of April", april.Took, 1)
	b.want("ORG-R12 April", b.sees(), "in m1 h00 h01 h02 h03 h04 m2 h40; held ; people ; 35 wait; 1/0")
}

// TestHowLongAWaitingOneIsKept: for a month after it came, to the last day of a shorter one,
// never less, and one that is let in at that moment is not deleted.
func TestHowLongAWaitingOneIsKept(t *testing.T) { // ORG-AC23, design E11
	t.Parallel()
	for came, until := range map[string]string{
		"2026-12-20 09:30:00": "2027-01-20 09:30:00",
		"2027-01-31 23:59:59": "2027-02-28 23:59:59",
		"2027-01-28 00:00:00": "2027-02-28 00:00:00",
		"2028-01-30 12:00:00": "2028-02-29 12:00:00",
		"2027-02-28 12:00:00": "2027-03-28 12:00:00",
		"2027-03-31 12:00:00": "2027-04-30 12:00:00",
		"2027-07-31 12:00:00": "2027-08-31 12:00:00",
		"2027-12-31 12:00:00": "2028-01-31 12:00:00",
	} {
		b := inMemoryBox(t)
		b.comes("before", 1)
		b.spam("h1", 1)
		b.now = at(t, came).In(time.FixedZone("", -11*3600))
		b.must(second(b.TakeSubmission(b.typed("m1", "f1"), b.limits(0, 0))))
		b.must(second(b.TakeEntry(b.person("p1", "w1"), b.limits(0, 0))))
		b.want("ORG-AC23 one of "+came+" given back waits as well", b.release(0, "h1"), ", 1 wait")

		drops := func(now time.Time) string {
			n, err := b.DropWaiting(now)
			return fmt.Sprint(n, err)
		}
		last := at(t, until)
		b.want("ORG-AC23 of "+came+" there go a second before "+until, drops(last.Add(-time.Second)), "0 <nil>")
		b.want("ORG-AC23 of "+came+" there go at "+until, drops(last), "0 <nil>")
		days, err := b.Waiting(access.AllForms())
		b.must(err)
		for _, day := range days {
			b.want("ORG-AC23 one of "+came+" is kept until", day.Until, last.Truncate(24*time.Hour))
		}
		b.want("ORG-AC23 of "+came+" there go a second after "+until, drops(last.Add(time.Second)), "3 <nil>")
		b.want("ORG-AC23 of "+came+" there go once more", drops(last.AddDate(1, 0, 0)), "0 <nil>")
		inbox, err := b.ListSubmissions("f1")
		b.must(err)
		b.want("ORG-AC23 the inbox", idsOf(inbox), "before")
	}
}

func TestOneLetInAsItsMonthEndsStays(t *testing.T) { // ORG-AC20
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 0)
	b.joins("p1", 0)
	b.now = b.now.AddDate(0, 3, 0) // nobody came by to delete it
	b.want("ORG-AC20 it is let in", b.letIn(2), "m1|p1")
	b.must(second(b.DropWaiting(b.now)))
	b.want("ORG-AC20 all there is", b.sees(), "in m1; held ; people p1; 0 wait; 0/0")
}

// TestANewMonthAloneFreesNone: what waits counts in the month in which it began to, and that
// one is full until there is more room than it had.
func TestANewMonthAloneFreesNone(t *testing.T) { // ORG-D4, ORG-AC20
	t.Parallel()
	b := inMemoryBox(t)
	for _, id := range []string{"m1", "m2", "m3", "m4", "m5"} {
		b.comes(id, 2)
	}
	b.spam("h1", 9)
	b.want("ORG-D4 a held one given back in a full month", b.release(2, "h1"), ", 1 wait")
	b.want("ORG-D4 with the same plan", b.letIn(2), "|")
	b.now = at(t, "2027-04-01 00:00:00")
	b.want("ORG-D4 in a new month with the same plan", b.letIn(2), "|")
	b.want("ORG-D4 with a smaller plan", b.letIn(1), "|")
	b.want("ORG-D4 the new month has its own places", b.comes("a1", 2), InInbox)
	b.want("ORG-D4 with one more", b.letIn(3), "m3|")
	b.want("ORG-D4 with one more, asked again", b.letIn(3), "|")
	b.want("ORG-D4 April", b.sees(), "in m1 m2 m3 a1; held ; people ; 3 wait; 1/0")
	march, err := b.Tally("2027-03")
	b.must(err)
	b.want("ORG-D4 March", march, "3/1")
	b.want("ORG-D4 with a much bigger plan", b.letIn(50), "m4 m5 h1|")
	b.want("ORG-D4 April has as many as came in it", b.sees(), "in m1 m2 m3 m4 m5 h1 a1; held ; people ; 0 wait; 1/0")
}

// TestAskingWhetherSomebodyHasRoomLetsNobodyIn: it says yes exactly where letting in would let in,
// writes nothing, and begins nothing.
func TestAskingWhetherSomebodyHasRoomLetsNobodyIn(t *testing.T) { // T32 of phase 4, ACT-AC14, ORG-AC20
	t.Parallel()
	for what, one := range map[string]struct {
		waits func(b *box)
		room  int
		want  bool
	}{
		"nobody waits":                     {func(*box) {}, 9, false},
		"a message waits, and has no room": {func(b *box) { b.comes("m2", 1) }, 1, false},
		"a message waits, and has room":    {func(b *box) { b.comes("m2", 1) }, 2, true},
		"a sign-up waits, and has no room": {func(b *box) { b.joins("p1", 1) }, 1, false},
		"a sign-up waits, and has room":    {func(b *box) { b.joins("p1", 1) }, 2, true},
		"one is held alone":                {func(b *box) { b.spam("h1", 9) }, 9, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			b.comes("m1", 1)
			one.waits(b)
			before, changes := b.sees(), value(t, b.Store, "SELECT total_changes()")
			says, begun := false, false
			in, err := b.ReleaseWaiting(b.limits(one.room, 100).Asking(&says).Around(func() func() { begun = true; return func() {} }))
			b.must(err)
			b.want("ACT-AC14 whether somebody has room", says, one.want)
			b.want("ACT-AC14 asking let in", in, "|")
			b.want("ACT-AC14 asking began something", begun, false)
			b.want("ACT-AC14 changed rows", value(t, b.Store, "SELECT total_changes()"), changes)
			b.want("ACT-AC14 after asking there is", b.sees(), before)
			b.want("ORG-AC20 letting in lets somebody in", short(b.letIn(one.room)) != "|", one.want)
		})
	}
}

// TestMoreRoomLetsTheOldestIn, of all forms and waitlists together, and each is given out
// once with all there is to send.
func TestMoreRoomLetsTheOldestIn(t *testing.T) { // ORG-AC20, design E9
	t.Parallel()
	b := inMemoryBox(t)
	take := func(id, to string) {
		b.later()
		if strings.HasPrefix(to, "w") {
			b.must(second(b.TakeEntry(b.person(id, to), b.limits(1, 0))))
			return
		}
		b.must(second(b.TakeSubmission(b.typed(id, to), b.limits(1, 0))))
	}
	take("m1", "f1")
	came := b.now.Add(time.Minute)
	// The ids go against the order they came in.
	for _, one := range [][2]string{{"z2", "f2"}, {"y3", "w2"}, {"x4", "f1"}, {"w5", "w1"}, {"v6", "w1"}, {"u7", "f2"}} {
		take(one[0], one[1])
	}
	b.want("ORG-AC20 one place more, and a new message takes it", b.comes("m9", 2), InInbox)
	b.want("ORG-AC20 then there is none", b.letIn(2), "|")
	in := b.letIn(6)
	b.want("ORG-AC20 four places more", in, "z2 x4|y3 w5")
	b.want("ORG-AC20 all there is", b.sees(), "in m1 z2 x4 m9; held ; people w5 y3; 2 wait; 6/0")
	if len(in.Messages) == 2 && len(in.Entries) == 2 {
		m, p := in.Messages[0], in.Entries[1]
		if m.FormID != "f2" || m.Data["message"] != secret+"word z2" || m.IP != visitor || !m.CreatedAt.Equal(came) || m.Read || m.IsHeld || m.Notified {
			t.Errorf("ORG-AC20 let in is %+v; want all of it, unread and not told of yet", m)
		}
		if p.WaitlistID != "w1" || p.Email != secret+"-w5@example.com" || p.Data["name"] != secret+" w5" || p.Position != 1 || !p.CreatedAt.Equal(came.Add(3*time.Minute)) {
			t.Errorf("ORG-AC20 let in is %+v; want all of it, with the position it was told", p)
		}
	}
	got, err := b.GetSubmission("z2")
	b.must(err)
	b.want("ORG-AC20 it can be read, unread and in its place", fmt.Sprintf("%s, %v, %v", got.Data["message"], got.Read, got.CreatedAt.Equal(came)), secret+"word z2, false, true")
	if found, err := b.SearchSubmissions(secret+"word", access.AllForms(), 50); err != nil || len(found) != 4 {
		t.Errorf("ORG-AC20 a search finds %d, %v; want the four in the inbox", len(found), err)
	}
	b.want("ORG-AC20 asked again", b.letIn(6), "|")
	rest, err := b.ReleaseWaiting(NoLimit())
	b.must(err)
	b.want("ORG-AC20 without a limit", rest, "u7|v6")
	b.want("ORG-AC20 all there is", b.sees(), "in m1 z2 x4 u7 m9; held ; people w5 v6 y3; 0 wait; 6/0")
}

// TestAFullMonthKeepsNoOtherBack: in March more wait than there is room for, and in April
// many more. A piece is whole then: whoever lets in goes on only after a whole one, so that
// what is left out for those of March would stay.
func TestAFullMonthKeepsNoOtherBack(t *testing.T) { // ORG-AC20, ORG-D4, design E9
	t.Parallel()
	const each, room = 60, 60
	b := inMemoryBox(t)
	b.comes("m", 0)
	b.joins("s", 0)
	b.clones("submissions", "m", each-1, "")
	b.clones("waitlist_entries", "s", each-1, ", email = 'p' || n || '@example.com'")
	b.now = at(t, "2027-04-02 12:00:00")
	b.comes("a", 0)
	b.clones("submissions", "a", each-1, "")
	months := map[string]int{}
	in := b.letIn(room)
	for _, sub := range in.Messages {
		months[sub.CreatedAt.Format("January")]++
	}
	months["March"] += len(in.Entries)
	b.want("ORG-AC20 let in are", months, map[string]int{"March": room, "April": Piece - room})
	b.want("ORG-AC20 the piece after it", len(b.letIn(room).Messages), each-(Piece-room))
	b.want("ORG-AC20 those that wait", b.waiting(), 2*each-room)
}

// TestWhatWaitsIsToldByTheDay, and by nothing else.
func TestWhatWaitsIsToldByTheDay(t *testing.T) { // ORG-AC20, ORG-AC19
	t.Parallel()
	b := inMemoryBox(t)
	for i, one := range []struct{ when, to string }{
		{"2027-03-11 23:59:59", "f1"}, {"2027-03-11 00:00:00", "f1"}, {"2027-03-12 00:00:00", "f1"},
		{"2027-01-30 10:00:00", "f2"}, {"2027-01-31 10:00:00", "f2"}, {"2027-03-11 08:00:00", "f2"},
		{"2027-03-11 09:00:00", "w1"}, {"2027-03-11 10:00:00", "w1"},
	} {
		b.now = at(t, one.when)
		if id := fmt.Sprint("x", i); one.to == "w1" {
			b.must(second(b.TakeEntry(b.person(id, one.to), b.limits(0, 0))))
		} else {
			b.must(second(b.TakeSubmission(b.typed(id, one.to), b.limits(0, 0))))
		}
	}
	day := func(form, list, came, until string, n int) WaitingDay {
		return WaitingDay{form, list, at(t, came+" 00:00:00"), at(t, until+" 00:00:00"), n}
	}
	f2 := []WaitingDay{day("f2", "", "2027-01-30", "2027-02-28", 1), day("f2", "", "2027-01-31", "2027-02-28", 1), day("f2", "", "2027-03-11", "2027-04-11", 1)}
	f1 := []WaitingDay{day("f1", "", "2027-03-11", "2027-04-11", 2), day("f1", "", "2027-03-12", "2027-04-12", 1)}
	list := day("", "w1", "2027-03-11", "2027-04-11", 2)
	for _, tc := range []struct {
		what  string
		forms access.FormScope
		want  []WaitingDay
	}{
		{"of all", access.AllForms(), append(slices.Clone(f2), f1[0], f1[1], list)},
		{"of one form", access.OnlyForms([]string{"f1"}), f1},
		{"of the other", access.OnlyForms([]string{"f2"}), f2},
		{"of no form", access.FormScope{}, nil},
	} {
		got, err := b.Waiting(tc.forms)
		b.must(err)
		for i := 1; i < len(got); i++ {
			if got[i].Until.Before(got[i-1].Until) {
				t.Errorf("ORG-AC20 %s: %v goes before %v, and stands after it", tc.what, got[i], got[i-1])
			}
		}
		byAll := func(a, b WaitingDay) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) }
		slices.SortFunc(got, byAll)
		slices.SortFunc(tc.want, byAll)
		b.want("ORG-AC20 what waits "+tc.what, got, tc.want)
	}
}

// TestTheOldestThatWaits is of the messages that wait for one form, and of nothing else that is
// there or was.
func TestTheOldestThatWaits(t *testing.T) { // ORG-R16
	t.Parallel()
	b := inMemoryBox(t)
	oldest := func(when, form, want string) {
		t.Helper()
		got, err := b.OldestWaiting(form)
		b.must(err)
		if is := map[bool]string{true: "none"}[got.IsZero()]; is == "" && got.UTC().Format(time.DateTime) != want || is != "" && want != is {
			t.Errorf("ORG-R16 %s the oldest that waits for %s came %v, want %s", when, form, got, want)
		}
	}
	comes := func(when, id, form string, messages int, want Outcome) {
		t.Helper()
		b.now = at(t, when)
		out, err := b.TakeSubmission(b.typed(id, form), b.limits(messages, 100))
		b.must(err)
		b.want("what becomes of "+id, out, want)
	}
	oldest("with nothing there", "f1", "none")
	comes("2027-03-01 10:00:00", "in", "f1", 1, InInbox)
	b.now = at(t, "2027-03-02 10:00:00")
	out, err := b.TakeHeldSubmission(b.typed("held", "f1"), 9, 5, reasons, b.limits(1, 100))
	b.must(err)
	b.want("what becomes of held", out, Held)
	oldest("with one in the inbox and one held", "f1", "none")
	b.now = at(t, "2027-03-03 10:00:00")
	b.must(second(b.TakeEntry(b.person("someone", "w1"), b.limits(0, 0))))
	comes("2027-03-04 10:00:00", "theirs", "f2", 1, Waits)
	oldest("with older ones of others", "f1", "none")
	comes("2027-03-06 10:00:00", "second", "f1", 1, Waits)
	comes("2027-03-05 09:08:07", "first", "f1", 1, Waits)
	comes("2027-03-07 10:00:00", "third", "f1", 1, Waits)
	oldest("with three that wait", "f1", "2027-03-05 09:08:07")
	oldest("with three that wait for the other", "f2", "2027-03-04 10:00:00")
	oldest("of no form", "f9", "none")
	b.must(second(b.DB().Exec("DELETE FROM submissions WHERE id = 'first'")))
	oldest("once the first is gone", "f1", "2027-03-06 10:00:00")
	// What waits goes in, the oldest first: the sign-up, the other form's, and one of this one.
	b.letIn(4)
	oldest("once one is let in", "f1", "2027-03-07 10:00:00")
	oldest("once its only one is let in", "f2", "none")
	b.letIn(9)
	oldest("once all are let in", "f1", "none")
}

// TestASignUpOverTheLimitKeepsItsPosition: the one it was told holds on the list, before and
// after it is let in, and signing up again changes nothing.
func TestASignUpOverTheLimitKeepsItsPosition(t *testing.T) { // ORG-D3
	t.Parallel()
	b := inMemoryBox(t)
	b.joins("p1", 1)
	b.want("ORG-D3 the second", b.joins("p2", 1), Joined{Position: 2, Waits: true})
	b.want("ORG-D3 the third, with room again", b.joins("p3", 2), Joined{Position: 3})
	b.want("ORG-D3 the fourth", b.joins("p4", 2), Joined{Position: 4, Waits: true})
	positions := func() string {
		var all []string
		people, err := b.ListEntriesPaged("w1", 50, 0)
		b.must(err)
		for _, e := range people {
			all = append(all, fmt.Sprint(e.ID, "=", e.Position))
		}
		newest, err := b.ListEntries("w1")
		b.must(err)
		for i, e := range newest {
			if other := people[len(people)-1-i]; e.ID != other.ID || e.Position != other.Position {
				t.Errorf("ORG-D3 one list has %s at %d, the other %s at %d", e.ID, e.Position, other.ID, other.Position)
			}
		}
		return strings.Join(all, " ")
	}
	b.want("ORG-D3 the list", positions(), "p1=1 p3=3")

	again := func(typed string, a Allowance) Joined {
		e := b.person("again", "w1")
		e.Email = typed
		j, err := b.TakeEntry(e, a)
		b.must(err)
		return j
	}
	b.want("ORG-D3 the second once more, in capitals and with room", again("QX7TYPED-P2@Example.com", b.limits(9, 9)), Joined{Position: 2, Already: true, Waits: true})
	b.want("ORG-D3 the first once more, without room", again(secret+"-p1@example.com", b.limits(0, 0)), Joined{Position: 1, Already: true})
	j, err := b.TakeEntry(WaitlistEntry{ID: "again", WaitlistID: "w1", Email: secret + "-p2@example.com"}, NoLimit())
	b.must(err)
	b.want("ORG-D3 the second once more, without any limit", j, Joined{Position: 2, Already: true, Waits: true})
	b.want("ORG-D3 all there is", b.sees(), "in ; held ; people p1 p3; 2 wait; 2/0")

	n, err := b.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News"}, nil)
	b.want("ORG-D3 an email goes to", fmt.Sprint(n, err), "2 <nil>")
	b.want("ORG-D3 let in", b.letIn(4), "|p2 p4")
	b.want("ORG-D3 the list", positions(), "p1=1 p2=2 p3=3 p4=4")
}

func TestAWaitlistOnWhichAllWaitHasNobody(t *testing.T) { // ORG-D3
	t.Parallel()
	b := inMemoryBox(t)
	b.joins("p1", 0)
	if n, err := b.BroadcastToWaitlist(Broadcast{ID: "b1", WaitlistID: "w1", Subject: "News"}, nil); err != ErrNobody || n != 0 {
		t.Errorf("ORG-D3 an email goes to %d, %v; want %v", n, err, ErrNobody)
	}
	b.want("ORG-D3 emails to send", value(t, b.Store, "SELECT COUNT(*) FROM deliveries"), 0)

	// Somebody who left and signs up again, and waits, is nobody an earlier email knows.
	b.joins("p2", 1)
	b.must(second(b.BroadcastToWaitlist(Broadcast{ID: "b2", WaitlistID: "w1", Subject: "News"}, nil)))
	sent := value(t, b.Store, "SELECT id FROM deliveries")
	b.must(b.MarkDeliverySent(sent))
	b.must(b.DeleteEntry("w1", "p2"))
	b.want("ORG-D3 again, in a full month", b.joins("p2", 1), Joined{Position: 2, Waits: true})
	b.want("ORG-D3 who the earlier email went to", must2(b.DeliveryRecipient(sent)), Recipient{Waitlist: "List w1"})
}

// TestHeldForTheDaysOfThePlan: the days it had when it was held, whatever the plan has now.
func TestHeldForTheDaysOfThePlan(t *testing.T) { // ORG-AC23, design E10
	t.Parallel()
	b := inMemoryBox(t)
	hold := func(id string, days int) {
		b.must(second(b.TakeHeldSubmission(b.typed(id, "f1"), 9, 6, reasons, Allow(b.now, 9, 1, days))))
	}
	hold("fourteen", 14)
	hold("hidden", 14)
	hold("three", 3)
	hold("ninety", 90)
	hold("none", 0)
	b.must(second(b.TakeHeldSubmission(b.typed("as before", "f1"), 9, 6, reasons, NoLimit())))
	start := b.now
	sweep := func(now time.Time) string {
		t.Helper()
		b.must(second(b.DropHeld(now)))
		b.must(second(b.PurgeHeldOlderThan(now.AddDate(0, 0, -30)))) // as an install does every day
		held, err := b.HeldSubmissions(access.AllForms(), 50, 0)
		b.must(err)
		left := subIDs(held)
		slices.Sort(left)
		return strings.Join(left, ", ")
	}
	for _, tc := range []struct {
		after time.Duration
		want  string
	}{
		{0, "as before, fourteen, hidden, ninety, none, three"},
		{time.Second, "as before, fourteen, hidden, ninety, three"},
		{3 * 24 * time.Hour, "as before, fourteen, hidden, ninety, three"},
		{3*24*time.Hour + time.Second, "as before, fourteen, hidden, ninety"},
		{14 * 24 * time.Hour, "as before, fourteen, hidden, ninety"},
		{14*24*time.Hour + time.Second, "as before, ninety"},
		{30 * 24 * time.Hour, "as before, ninety"},
		{30*24*time.Hour + time.Second, "ninety"},
		{90 * 24 * time.Hour, "ninety"},
		{90*24*time.Hour + time.Second, ""},
	} {
		b.want(fmt.Sprintf("ORG-AC23 held %s after", tc.after), sweep(start.Add(tc.after)), tc.want)
	}
}

// TestTheDaysOfAHeldOneEndNothingElse: once it is in the inbox, or waits, they mean nothing.
func TestTheDaysOfAHeldOneEndNothingElse(t *testing.T) { // ORG-AC23
	t.Parallel()
	b := inMemoryBox(t)
	b.spam("h1", 9)
	b.spam("h2", 9)
	b.release(1, "h1", "h2")
	n, err := b.DropHeld(b.now.AddDate(9, 0, 0))
	b.want("ORG-AC23 there went", fmt.Sprint(n, err), "0 <nil>")
	b.want("ORG-AC23 all there is", b.sees(), "in h1; held ; people ; 1 wait; 1/2")
	// Held again it has the days from then on.
	b.now = b.now.AddDate(0, 0, 20)
	b.must(second(b.HoldByHand("h1", "ada", b.limits(9, 9))))
	n, err = b.DropHeld(b.now.AddDate(0, 0, 14))
	b.want("ORG-AC23 held again, on its last day there went", fmt.Sprint(n, err), "0 <nil>")
}

// TestAStoredOneIsWhole: what the inbox has of a message is the same whether there was a
// limit, and whether it waited first.
func TestAStoredOneIsWhole(t *testing.T) { // ORG-AC19, ORG-AC20
	t.Parallel()
	for what, a := range map[string]func(b *box) Allowance{
		"an install":            func(*box) Allowance { return NoLimit() },
		"with room":             func(b *box) Allowance { return b.limits(5, 5) },
		"without room at first": func(b *box) Allowance { return b.limits(0, 0) },
	} {
		b := inMemoryBox(t)
		rule, err := b.AddFilterRule("allow", "domain", "example.com", "")
		b.must(err)
		sub := b.typed("m1", "f1")
		sub.SpamScore, sub.HeldThreshold, sub.RuleID = 4, 7, rule.ID
		b.must(second(b.TakeSubmission(sub, a(b))))
		held := b.typed("h1", "f1")
		held.RuleID = rule.ID
		b.must(second(b.TakeHeldSubmission(held, 11, 6, reasons, a(b))))
		b.letIn(4)

		m, err := b.GetSubmission("m1")
		b.must(err)
		hits := 2 // the message and the held one
		if what == "without room at first" {
			hits = 0 // a rule that names a sender would tell whose they are, then and later
		}
		b.want("ORG-AC19 "+what+": the messages counted on the rule", b.hits(), hits)
		if m.RawData != sub.RawData || m.IP != visitor || !m.CreatedAt.Equal(noon) || m.SpamScore != 4 || m.HeldThreshold != 7 || m.Read || m.IsHeld || !m.HeldAt.IsZero() || m.Hidden {
			t.Errorf("ORG-AC19 %s: the message is %+v", what, m)
		}
		r, err := b.ReleaseHeld([]string{"h1"}, NoLimit())
		b.must(err)
		b.want("ORG-AC21 "+what+": given back", r, "h1, 0 wait")
		b.want("ORG-AC21 "+what+": the messages counted on the rule, once it is given back", b.hits(), hits)
		h, err := b.GetSubmission("h1")
		b.must(err)
		if h.RawData != held.RawData || h.IP != visitor || !h.CreatedAt.Equal(noon) || h.SpamScore != 11 || h.HeldThreshold != 6 || h.Hidden || h.Notified {
			t.Errorf("ORG-AC21 %s: the held one is %+v", what, h)
		}
		signals, err := b.SubmissionSignals("h1")
		b.must(err)
		b.want("ORG-AC21 "+what+": the reasons, once it can be read", signals, reasons)
	}
	b := inMemoryBox(t)
	for what, err := range map[string]error{
		"a message":                    second(b.TakeSubmission(Submission{ID: "x", FormID: "nowhere", RawData: "{}"}, b.limits(5, 5))),
		"one that would wait":          second(b.TakeSubmission(Submission{ID: "x", FormID: "nowhere", RawData: "{}"}, b.limits(0, 0))),
		"a held one":                   second(b.TakeHeldSubmission(Submission{ID: "x", FormID: "nowhere", RawData: "{}"}, 9, 6, reasons, b.limits(5, 5))),
		"a sign-up":                    second(b.TakeEntry(WaitlistEntry{ID: "x", WaitlistID: "nowhere", Email: "a@example.com"}, b.limits(5, 5))),
		"a sign-up without an address": second(b.TakeEntry(WaitlistEntry{ID: "x", WaitlistID: "w1"}, b.limits(5, 5))),
	} {
		if err == nil {
			t.Errorf("ORG-AC19 %s that can't be stored is taken", what)
		}
	}
	b.want("ORG-R12 of those nothing is counted", b.sees(), "in ; held ; people ; 0 wait; 0/0")
}

// hits is how many messages are counted on the one rule there is.
func (b *box) hits() int {
	b.t.Helper()
	rules, err := b.ListFilterRules()
	b.must(err)
	if len(rules) != 1 {
		b.t.Fatalf("the rules are %+v, want one", rules)
	}
	return rules[0].Hits
}

// TestARuleCountsWhatCouldBeReadWhenItCame, and no other, whatever becomes of it: a count
// that goes up would tell whose message it is.
func TestARuleCountsWhatCouldBeReadWhenItCame(t *testing.T) { // ORG-AC19, ORG-AC21
	t.Parallel()
	b := inMemoryBox(t)
	rule, err := b.AddFilterRule("block", "domain", "example.com", "")
	b.must(err)
	spam := func(id string, held int) {
		b.later()
		sub := b.typed(id, "f1")
		sub.RuleID = rule.ID
		b.must(second(b.TakeHeldSubmission(sub, 9, 6, reasons, b.limits(0, held))))
	}
	message := func(id string, messages int) {
		b.later()
		sub := b.typed(id, "f1")
		sub.RuleID = rule.ID
		b.must(second(b.TakeSubmission(sub, b.limits(messages, 0))))
	}
	for _, step := range []struct {
		what string
		do   func()
		want int
	}{
		{"one that can't be read is held", func() { spam("h1", 0) }, 0},
		{"another one", func() { spam("h2", 0) }, 0},
		{"a message waits", func() { message("m1", 0) }, 0},
		{"the first is given back", func() { b.release(1, "h1") }, 0},
		{"the second is, and waits", func() { b.release(1, "h2") }, 0},
		{"both that wait are let in", func() { b.letIn(3) }, 0},
		{"one is held by hand", func() { b.must(second(b.HoldByHand("h1", "ada", b.limits(3, 0)))) }, 0},
		{"and given back", func() { b.release(3, "h1") }, 0},
		{"one that can be read is held", func() { spam("h3", 1) }, 1},
		{"it is given back, and waits", func() { b.release(3, "h3") }, 1},
		{"it is let in", func() { b.letIn(4) }, 1},
		{"a message comes in", func() { message("m2", 5) }, 2},
	} {
		step.do()
		b.want("ORG-AC21 "+step.what+": counted on the rule", b.hits(), step.want)
	}
	b.want("ORG-AC21 all there is", b.sees(), "in h1 h2 m1 h3 m2; held ; people ; 0 wait; 5/1")
}

// TestInOneSecondTheFirstStoredIsTheOldest: a time says no more than the second, so many can
// have the same one. The ids go against the order they came in.
func TestInOneSecondTheFirstStoredIsTheOldest(t *testing.T) { // ORG-AC20, ORG-AC21
	t.Parallel()
	b := inMemoryBox(t)
	full := b.limits(0, 0)
	for _, id := range []string{"z", "m", "a", "k"} {
		b.must(second(b.TakeHeldSubmission(b.typed("h"+id, "f1"), 9, 6, reasons, full)))
	}
	b.want("ORG-AC21 given back, with room for two", b.release(2, "ha", "hk", "hm", "hz"), "hz hm, 2 wait")
	b.want("ORG-AC20 one more", b.letIn(3), "ha|")
	b.want("ORG-AC20 the last", b.letIn(4), "hk|")

	b = inMemoryBox(t)
	for _, id := range []string{"z", "m", "a", "k"} {
		b.must(second(b.TakeSubmission(b.typed("m"+id, "f1"), full)))
	}
	for i := 1; i <= 4; i++ {
		b.want(fmt.Sprintf("ORG-AC20 message %d", i), b.letIn(i), []string{"mz|", "mm|", "ma|", "mk|"}[i-1])
	}

	b = inMemoryBox(t)
	for i, id := range []string{"z", "m", "a", "k"} { // of two waitlists
		b.must(second(b.TakeEntry(b.person("p"+id, []string{"w2", "w1"}[i%2]), full)))
	}
	for i := 1; i <= 4; i++ {
		b.want(fmt.Sprintf("ORG-AC20 sign-up %d", i), b.letIn(i), []string{"|pz", "|pm", "|pa", "|pk"}[i-1])
	}

	// Between a message and a sign-up the order is a fixed one: neither the ids, nor which of
	// them was stored first, nor what else is stored change it.
	var first []string
	for _, ids := range [][2]string{{"a", "b"}, {"b", "a"}} {
		for _, messageFirst := range []bool{true, false} {
			b := inMemoryBox(t)
			if messageFirst {
				b.must(second(b.TakeEntry(b.person("before", "w1"), NoLimit())))
			} else {
				b.must(second(b.TakeSubmission(b.typed("before", "f1"), NoLimit())))
			}
			message := func() { b.must(second(b.TakeSubmission(b.typed(ids[0], "f1"), full))) }
			signUp := func() { b.must(second(b.TakeEntry(b.person(ids[1], "w1"), full))) }
			if messageFirst {
				message()
				signUp()
			} else {
				signUp()
				message()
			}
			in := b.letIn(1)
			first = append(first, fmt.Sprint(len(in.Messages), "+", len(in.Entries)))
		}
	}
	if slices.Sort(first); first[0] != first[3] || first[0] != "1+0" && first[0] != "0+1" {
		t.Errorf("ORG-AC20 of a message and a sign-up in one second there are let in first %q; want the same kind each time", first)
	}
}

// TestAnInstallOnlyGainsWhatStaysEmpty: any number comes, goes to the quarantine and back,
// and none of what the plans need is ever written.
func TestAnInstallOnlyGainsWhatStaysEmpty(t *testing.T) { // ORG-AC29, ORG-R18
	t.Parallel()
	b := &box{Store: mustNew(t), t: t, now: noon}
	b.must(b.CreateForm(Form{ID: "f1", Name: "Contact"}))
	b.must(b.CreateWaitlist(Waitlist{ID: "w1", Name: "Launch"}))
	for i := range 30 {
		b.later()
		n := fmt.Sprintf("%02d", i)
		inbox, err := b.TakeSubmission(b.typed("m"+n, "f1"), NoLimit())
		b.must(err)
		held, err := b.TakeHeldSubmission(b.typed("h"+n, "f1"), 9, 6, reasons, NoLimit())
		b.must(err)
		joined, err := b.TakeEntry(b.person("p"+n, "w1"), NoLimit())
		b.must(err)
		b.want("ORG-AC29 number "+n, fmt.Sprint(inbox, held, joined), fmt.Sprint(InInbox, Held, Joined{Position: i + 1}))
	}
	b.must(second(b.HoldByHand("m01", "ada", NoLimit())))
	b.must(second(b.HoldByHand("m02", "ada", NoLimit())))
	b.want("ORG-AC29 given back", must2(b.ReleaseHeld([]string{"m01", "h03"}, NoLimit())), "m01 h03, 0 wait")
	b.must(second(b.ReleaseHeld([]string{"h04"}, NoLimit())))

	for _, empty := range []string{
		"submissions WHERE waits_until != ''", "submissions WHERE held_until != ''", "submissions WHERE unread_text != 0",
		"waitlist_entries WHERE waits_until != ''", "tally",
	} {
		b.want("ORG-AC29 rows in "+empty, value(t, b.Store, "SELECT COUNT(*) FROM "+empty), 0)
	}
	b.want("ORG-AC29 what waits", b.waiting(), 0)
	b.want("ORG-AC29 what a night drops of its own days", must2(b.DropHeld(b.now.AddDate(9, 0, 0))), 0)
	b.want("ORG-AC29 what a night drops of what waits", must2(b.DropWaiting(b.now.AddDate(9, 0, 0))), 0)
	held, err := b.HeldCount()
	b.must(err)
	b.want("ORG-AC29 held", held, 29)
	b.want("ORG-AC29 after them", must2(b.PurgeHeldOlderThan(time.Now().AddDate(9, 0, 0))), held)
}

// must2 is an answer without its error, or the error in its place.
func must2[T any](v T, err error) any {
	if err != nil {
		return err
	}
	return v
}

// TestTheVersionBeforeShowsNothingOfWhatWaits: the questions it asks, on a file of this one.
// What it asks for sign-ups names no state at all, so there it can't be kept from it, and
// neither can the text of a hidden held one: only an organization's file ever has either.
func TestTheVersionBeforeShowsNothingOfWhatWaits(t *testing.T) { // ORG-AC19, ORG-AC29
	t.Parallel()
	b := inMemoryBox(t)
	b.comes("m1", 1)
	b.spam("h1", 9)
	b.spam("h2", 9)
	b.comes("m2", 1)
	b.want("ORG-AC21 given back in a full month", b.release(1, "h2"), ", 1 wait")
	for question, want := range map[string]string{
		"SELECT group_concat(id) FROM submissions WHERE form_id = 'f1' AND is_held = 0":                                                                         "m1",
		"SELECT group_concat(id) FROM submissions WHERE is_held = 1":                                                                                            "h1",
		"SELECT COUNT(*) FROM submissions WHERE read = 0 AND is_held = 0":                                                                                       "1",
		"SELECT group_concat(s.id) FROM submissions_fts x JOIN submissions s ON s.rowid = x.rowid WHERE submissions_fts MATCH 'qx7typedword' AND s.is_held = 0": "m1",
	} {
		b.want("ORG-AC29 "+question, value(t, b.Store, question), want)
	}
}

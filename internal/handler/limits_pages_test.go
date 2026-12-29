package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// What the pages of an organization make of its plan: the boxes and the notices that Base
// puts on them, each with what it asks and what it does when that can't be read.

var errPlanUnread = errors.New("the plan can't be read")

// aPlan is that of an organization with a message a month and one form, both used up.
type aPlan struct {
	now    time.Time
	broken string // the question that fails
	asked  []string
	forms  int // more than the one

	noEmails   bool // else it has ten a month
	usedEmails int
}

func (p *aPlan) ask(what string) error {
	p.asked = append(p.asked, what)
	if p.broken == what {
		return errPlanUnread
	}
	return nil
}

func (p *aPlan) More() (More, error) {
	err := p.ask("more")
	if err != nil {
		return More{}, err
	}
	return More{Organization: "Boxworks", Contact: "hello@forms.example", Owners: []string{"ben@example.com"}}, nil
}

func (p *aPlan) InForce() (plan.InForce, error) {
	has := plan.Plan{Forms: 1 + p.forms, Messages: 1, Emails: 10}
	if p.noEmails {
		has.Emails = 0
	}
	return plan.InForce{Plan: has}, p.ask("in force")
}

func (p *aPlan) Room(limit plan.Limit) (plan.Room, error) {
	may, _ := p.InForce()
	return may.Room(limit, plan.Usage{Forms: 1, Messages: 1, Emails: p.usedEmails}), p.ask("room")
}

func (p *aPlan) Now() time.Time { return p.now }

func (p *aPlan) Joined(userID string) (time.Time, error) {
	return time.Time{}, p.ask("joined " + userID)
}

// ofAnOwner is a request of the owner of an organization, with what a browser says of it.
func ofAnOwner(headers map[string]string) *http.Request { return ofA(roles.Owner, headers) }

// ofA is ofAnOwner for somebody with another role.
func ofA(role roles.Role, headers map[string]string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/o/a/admin", nil)
	for name, value := range headers {
		r.Header.Set(name, value)
	}
	ctx := auth.WithUser(r.Context(), access.User{ID: "ada"})
	return r.WithContext(roles.With(ctx, roles.As(role)))
}

func onTheService(p *aPlan) *Base {
	return &Base{SecretKey: strings.Repeat("a", 32), Root: "/o/a", Hosted: true, Plan: p, Nav: &nilNavCounter{}}
}

// nextPage is the shell of the page that is opened after what w answered.
func nextPage(b *Base, w *httptest.ResponseRecorder) PageData {
	r := ofAnOwner(nil)
	for _, c := range w.Result().Cookies() {
		r.AddCookie(c)
	}
	return b.Shell(httptest.NewRecorder(), r, "Quarantine", "quarantine")
}

// TestTheNoticeOfNotSpamIsMadeIntoItsBox by whichever page is opened next, and shown by none
// as it is kept.
func TestTheNoticeOfNotSpamIsMadeIntoItsBox(t *testing.T) { // ORG-AC21, ORG-R14, limit.release.many
	t.Parallel()
	left := func(b *Base, sends, failed int) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		b.tellWaiting(w, store.Released{In: []store.Submission{{}}, Took: 1, Waiting: 2, Until: time.Date(2027, 1, 22, 0, 0, 0, 0, time.UTC)}, sends, failed)
		return w
	}
	p := &aPlan{now: time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)}
	b := onTheService(p)
	d := nextPage(b, left(b, 1, 1))
	if d.Flash != nil || d.Released == nil {
		t.Fatalf("the next page has the notice %v and the box %v", d.Flash, d.Released)
	}
	_, words := drawnBox(t, d.Released)
	for _, want := range []string{"1 message moved to the inbox, 2 wait for room", "The oldest took the last place of December.",
		"Its notification is on its way. 1 submission could not be restored."} {
		if !strings.Contains(words, want) {
			t.Errorf("the box does not say %q: %q", want, words)
		}
	}
	if d.Released["Kind"] != "error" || d.Released["Focus"] != true || d.Degraded {
		t.Errorf("the box is %v and takes the focus: %v; the page lacks something: %v", d.Released["Kind"], d.Released["Focus"], d.Degraded)
	}
	if _, words := drawnBox(t, nextPage(b, left(b, 0, 0)).Released); strings.Contains(words, "way") {
		t.Errorf("nothing is sent, and the box says %q", words)
	}
	for _, broken := range []string{"room", "more"} {
		b := onTheService(&aPlan{now: p.now, broken: broken})
		if d := nextPage(b, left(b, 0, 0)); d.Released == nil || !d.Degraded {
			t.Errorf("with %q unread the page has the box %v and says that something is missing: %v", broken, d.Released, d.Degraded)
		}
	}
	broken := httptest.NewRecorder()
	b.tell(broken, waitingNotice, "1 2")
	if d := nextPage(b, broken); d.Released != nil || d.Flash != nil || !d.Degraded {
		t.Errorf("of a notice that can't be read the page shows %v and %v, degraded: %v", d.Released, d.Flash, d.Degraded)
	}
	install := &Base{SecretKey: b.SecretKey, Nav: &nilNavCounter{}}
	if d := nextPage(install, left(install, 0, 0)); d.Released != nil || d.Flash != nil {
		t.Errorf("an install shows %v and %v of the notice", d.Released, d.Flash)
	}
}

// TestWhatCameInIsAskedForAPageThatIsSeen, and the emails that were missed are named for a
// day.
func TestWhatCameInIsAskedForAPageThatIsSeen(t *testing.T) { // ORG-AC20, ORG-R13, limit.waiting.released
	t.Parallel()
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	for what, c := range map[string]struct {
		list    string
		headers map[string]string
		many    int
		ago     time.Duration
		missed  bool
		fails   error
		want    string
		read    bool
	}{
		"several, today":      {many: 2, missed: true, want: "2 messages moved to your inbox. The emails you missed are on their way.", read: true},
		"one, today":          {many: 1, missed: true, want: "1 message moved to your inbox. The email you missed is on its way.", read: true},
		"a day ago":           {many: 2, ago: 24 * time.Hour, missed: true, want: "2 messages moved to your inbox.", read: true},
		"nobody is written":   {many: 2, want: "2 messages moved to your inbox.", read: true},
		"a waitlist":          {list: "w", many: 1, missed: true, want: "1 sign-up moved to your waitlist.", read: true},
		"nothing":             {read: true},
		"it can't be read":    {many: 2, fails: errPlanUnread},
		"a script behind":     {many: 2, headers: map[string]string{"Sec-Fetch-Dest": "empty"}, read: true},
		"fetched ahead":       {many: 2, headers: map[string]string{"Sec-Purpose": "prefetch"}, read: true},
		"fetched ahead, once": {many: 2, headers: map[string]string{"Purpose": "prefetch"}, read: true},
	} {
		p := &aPlan{now: now}
		told := 0
		box, read := onTheService(p).cameIn(ofAnOwner(c.headers), "f", c.list, func() bool { return c.missed },
			func(user string, since func() (time.Time, error), at time.Time) (store.CameIn, error) {
				told++
				if _, err := since(); err != nil || user != "ada" || !at.Equal(now) {
					t.Errorf("%s: told %q at %v, %v", what, user, at, err)
				}
				return store.CameIn{Many: c.many, Last: now.Add(-c.ago)}, c.fails
			})
		text, _ := box["Text"].(string)
		if text != c.want || read != c.read {
			t.Errorf("%s: it says %q, read: %v; want %q, %v", what, text, read, c.want, c.read)
		}
		if seen := c.headers == nil; (told == 1) != seen || seen && p.asked[0] != "joined ada" {
			t.Errorf("%s: it was asked %d times, and of the plan %q", what, told, p.asked)
		}
	}
}

// TestTheBoxOfWhatWaitsSaysWhetherItIsWhole: with a part of the plan unread the box stands
// with what is known.
func TestTheBoxOfWhatWaitsSaysWhetherItIsWhole(t *testing.T) { // ORG-AC20, ORG-R13, PAY-AC19
	t.Parallel()
	now := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	until := time.Date(2027, 1, 20, 0, 0, 0, 0, time.UTC)
	days := []store.WaitingDay{{WaitlistID: "w", Came: now, Until: until, Count: 2}}
	tally := func(string) (store.Tally, error) { return store.Tally{Accepted: 1}, nil }
	mails := func(may plan.InForce) bool { return may.Emails > 0 }
	for _, broken := range []string{"", "in force", "more"} {
		box, whole := onTheService(&aPlan{now: now, broken: broken}).waits(ofAnOwner(nil), tally, days, mails)
		_, words := drawnBox(t, box)
		if whole != (broken == "") || !strings.Contains(words, "2 sign-ups are waiting") ||
			strings.Contains(words, "get their email") != (broken != "in force") {
			t.Errorf("with %q unread it is whole: %v, and reads %q", broken, whole, words)
		}
	}
	box, whole := onTheService(&aPlan{now: now, usedEmails: 10}).waits(ofAnOwner(nil), tally, days, mails)
	if _, words := drawnBox(t, box); !whole || strings.Contains(words, "get their email") {
		t.Errorf("PAY-AC19 with all emails of the month used it is whole: %v, and reads %q", whole, words)
	}
	unread := func(string) (store.Tally, error) { return store.Tally{}, errPlanUnread }
	box, whole = onTheService(&aPlan{now: now}).Waiting(ofAnOwner(nil), unread, days)
	if _, words := drawnBox(t, box); whole || strings.Contains(words, "used") {
		t.Errorf("a month that can't be read is whole: %v, and reads %q", whole, words)
	}
	if box, whole := (&Base{}).waits(ofAnOwner(nil), tally, days, nil); box != nil || !whole {
		t.Errorf("an install has the box %v", box)
	}
	rows := onTheService(&aPlan{now: now}).waitingRows([]store.WaitingDay{
		{FormID: "f", Came: now.AddDate(0, -1, 3), Until: now.AddDate(0, 0, 3), Count: 1},
		{FormID: "f", Came: now, Until: until, Count: 2},
	})
	want := []WaitingRow{{Came: "December 22", Many: "2 messages", Until: "January 20"},
		{Came: "November 25", Many: "1 message", Until: "December 25", Soon: "in 3 days"}}
	if len(rows) != 2 || rows[0] != want[0] || rows[1] != want[1] {
		t.Errorf("the days are %+v, want %+v", rows, want)
	}
}

// TestAFullLimitHasItsBox, and one with room none. Where whom to ask can't be read the box
// stands without them: a page that left it out would offer what is refused at the press.
func TestAFullLimitHasItsBox(t *testing.T) { // ORG-AC18, limit.reached.shapes
	t.Parallel()
	const title = "You use 1 of 1 form "
	for what, c := range map[string]struct {
		of     *Base
		stands bool
		err    error
	}{
		"a full limit":                 {onTheService(&aPlan{}), true, nil},
		"whom to ask can't be read":    {onTheService(&aPlan{broken: "more"}), true, errPlanUnread},
		"how full it is can't be read": {onTheService(&aPlan{broken: "room"}), false, errPlanUnread},
		"a place left":                 {onTheService(&aPlan{forms: 1}), false, nil},
		"an install":                   {&Base{}, false, nil},
	} {
		box, err := c.of.noRoom(ofAnOwner(nil), plan.Forms)
		if (box != nil) != c.stands || !errors.Is(err, c.err) {
			t.Errorf("ORG-AC18 %s: the box %v, %v; want one: %v, and %v", what, box, err, c.stands, c.err)
			continue
		}
		if !c.stands {
			continue
		}
		if _, words := drawnBox(t, box); !strings.Contains(words, title) || strings.Contains(words, "Ask us") != (c.err == nil) {
			t.Errorf("ORG-AC18 %s: the box reads %q", what, words)
		}
	}
}

// TestSeveralThingsAreListedInASentence of Go: a comma between, a word before the last, and
// each set apart, so that the direction of one turns nothing beside it.
func TestSeveralThingsAreListedInASentence(t *testing.T) { // ORG-AC11, ORG-AC17
	t.Parallel()
	owners := []string{"a@example.com", "b@example.com", "c@example.com"}
	const a, b, c = "\u2068a@example.com\u2069", "\u2068b@example.com\u2069", "\u2068c@example.com\u2069"
	for n, want := range []string{"", a, a + " or " + b, a + ", " + b + " or " + c} {
		if got := NamedInWords(owners[:n], " or "); got != want {
			t.Errorf("ORG-AC11 %d owners are named as %q, want %q", n, got, want)
		}
	}
}

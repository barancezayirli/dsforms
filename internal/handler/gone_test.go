package handler

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
)

// What is gone is not found, in the words of a page, at each address behind the
// sign-in, and nothing else is touched by asking for it.
func TestWhatIsGoneIsNotFound(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	kept := dbfail.Keep(t, in.s.DB())
	for _, path := range []string{"/admin/forms/never", "/admin/forms/never/edit", "/admin/forms/never/export",
		"/admin/forms/never/submissions/s1", "/admin/forms/f1/submissions/never", "/admin/forms/f2/submissions/s1"} {
		if a := in.get(path); a.code != 404 || a.words == "" || strings.Contains(a.body, "The price list") {
			t.Errorf("T15-AC2 GET %s: %d, want a 404 page without the message", path, a.code)
		}
	}
	for path, form := range map[string]url.Values{
		"/admin/forms/never/edit":              {"name": {"Contact"}},
		"/admin/forms/never/edit?":             {"name": {""}}, // refused, and gone too
		"/admin/forms/never/delete":            nil,
		"/admin/submissions/never/delete":      nil,
		"/admin/users/never/delete":            nil,
		"/admin/waitlists/never/delete":        nil,
		"/admin/waitlists/w1/entries/x/delete": nil,
	} {
		if a := in.post(path, form); a.code != 404 || a.words == "" {
			t.Errorf("T15-AC2 POST %s: %d to %q, want a 404 page", path, a.code, a.to)
		}
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("T15-AC2 asking for what is gone changed this:\n%s", changed)
	}
}

// The question before a form is deleted says how many messages go with it.
func TestTheQuestionSaysWhatGoesWithAForm(t *testing.T) { // T15-AC2
	t.Parallel()
	for count, want := range map[figure]string{
		0:             "The address stops working. This cannot be undone.",
		1:             "Its 1 submission goes with it, and the address stops working. This cannot be undone.",
		2:             "Its 2 submissions go with it, and the address stops working. This cannot be undone.",
		unknownFigure: "Its submissions go with it, and the address stops working. This cannot be undone.",
	} {
		if got := (formEditData{Count: count}).DeleteQuestion(); got != want {
			t.Errorf("T15-AC2 with %v it asks %q, want %q", count, got, want)
		}
	}
}

// A held message that is on no shown page, and can't be read, is not said to be gone.
func TestAHeldMessageThatCantBeReadIsNotGone(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	q := dbfail.Watch(t, in.s.DB())
	var a answered
	q.Each(t, func() { a = in.get("/admin/quarantine?size=10&sel=never") }, func(refused string) {
		if strings.Contains(a.words, "no longer held") && a.code == 200 && !strings.Contains(a.words, "could not") && !strings.Contains(a.words, "can't be read") {
			t.Errorf("T15-AC2 %s the message is said to be gone, and nothing says that something failed: %s", refused, a.words)
		}
	})
	if a.code != 200 || !strings.Contains(a.words, "no longer held") {
		t.Errorf("T15-AC2 a message that is gone: %d %s", a.code, a.words)
	}
	// The same for one that is reported.
	q.Each(t, func() { a = in.post("/admin/quarantine/h1/report", nil) }, func(refused string) {
		if a.code == 404 {
			t.Errorf("T15-AC2 reported, %s: it is said to be gone", refused)
		}
	})
}

// A chat that is away takes nothing from the inbox: the message is there, and the
// visitor is thanked.
func TestAMessageStandsWhenTheChatIsAway(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	asked := make(chan string, 1)
	in.submit.Webhook = chatIsAway{asked}
	had, err := in.s.CountSubmissions("f1")
	if err != nil {
		t.Fatal(err)
	}
	if a := in.post("/f/f1", url.Values{"message": {"Please call me."}}); a.code != 302 {
		t.Errorf("T15-AC2 the visitor gets %d to %q, want the thank-you", a.code, a.to)
	}
	select {
	case <-asked:
	case <-time.After(20 * time.Second):
		t.Fatal("the chat was never asked")
	}
	if n, err := in.s.CountSubmissions("f1"); err != nil || n != had+1 {
		t.Errorf("T15-AC2 %d messages are there, %v, want %d", n, err, had+1)
	}
}

type chatIsAway struct{ asked chan string }

func (c chatIsAway) Send(_ store.Form, sub store.Submission) error {
	c.asked <- sub.ID
	return inTheWay{}
}

// Without the total the list still has all its pages: the second one shows what is
// on it, and the first says that there is a next.
func TestAListThatCantBeCountedKeepsItsPages(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	const all = 27 // two more than a page
	for i := range all {
		if _, err := in.s.TakeSubmission(store.Submission{ID: fmt.Sprint("m", i), FormID: "f", RawData: `{"message":"hello"}`}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	listed := func(a answered) int { return strings.Count(a.body, `name="ids"`) }
	q := dbfail.Watch(t, in.s.DB())
	for _, uncounted := range []bool{false, true} {
		var first, second answered
		var refused func(n int) bool
		if uncounted {
			refused = func(n int) bool { return n == 2 } // the form is the first query, its total the second
		}
		q.During(refused, func() { first = in.get("/admin/forms/f") })
		q.During(refused, func() { second = in.get("/admin/forms/f?page=2") })
		if listed(first) != 25 || listed(second) != 2 {
			t.Errorf("T15-AC2 uncounted %v: %d and %d messages on the pages, want 25 and 2", uncounted, listed(first), listed(second))
		}
		if !strings.Contains(first.body, "page=2") || strings.Contains(second.body, "page=3") {
			t.Errorf("T15-AC2 uncounted %v: a next page is offered on the first %v, on the last %v; want only on the first",
				uncounted, strings.Contains(first.body, "page=2"), strings.Contains(second.body, "page=3"))
		}
		if said := strings.Contains(first.words, dash); said != uncounted {
			t.Errorf("T15-AC2 uncounted %v: a dash stands for the total: %v", uncounted, said)
		}
	}
}

// The open message says that giving it back sends what was withheld. When its form
// can't be read nobody knows, and the page says that something is missing.
func TestAHeldMessageSaysWhatGivingItBackSends(t *testing.T) { // T15-AC2
	t.Parallel()
	in := newInside(t)
	in.quarantine.Webhook = newMockWebhookSender()
	in.fill()
	if _, err := in.s.TakeHeldSubmission(store.Submission{ID: "c1", FormID: "f1", RawData: "{}"}, 9, 6, nil, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	const sends = "sends the notification"
	page := func(id string) answered { return in.get("/admin/quarantine?sel=" + id) }
	chat, none := page("c1"), page("h1")
	if !strings.Contains(chat.words, sends) || strings.Contains(none.words, sends) {
		t.Errorf("T15-AC2 it says that it sends: %v for a form with a chat, %v for one without", strings.Contains(chat.words, sends), strings.Contains(none.words, sends))
	}
	q := dbfail.Watch(t, in.s.DB())
	var a answered
	q.Each(t, func() { a = page("c1") }, func(refused string) {
		if a.code == 200 && !strings.Contains(a.words, sends) && !admits.MatchString(a.words) {
			t.Errorf("T15-AC2 %s: it no longer says that it sends, nor that something is missing: %s", refused, a.words)
		}
	})
}

// goesAfterTheRead is the store of a message that somebody deletes right after it was
// read.
type goesAfterTheRead struct {
	AdminStore
	t *testing.T
}

func (s goesAfterTheRead) GetSubmission(id string) (store.Submission, error) {
	sub, err := s.AdminStore.GetSubmission(id)
	if err == nil {
		if err := s.AdminStore.DeleteSubmission(id); err != nil {
			s.t.Error(err)
		}
	}
	return sub, err
}

// A message that goes while its page is made is not there, in the words for one that
// never was: whole, and as the part that the inbox opens beside its list.
func TestAMessageThatGoesWhileItIsOpenedIsNotFound(t *testing.T) { // fix-end Q2, T15-AC2
	t.Parallel()
	for id, part := range map[string]string{"s2": "", "s3": "1"} { // both unread
		in, _ := newFilled(t)
		open := func(id string) answered {
			r := httptest.NewRequest("GET", "/admin/forms/f1/submissions/"+id, nil)
			if part != "" {
				r.Header.Set("X-Fragment", part)
			}
			return in.do(r)
		}
		never := open("never")
		in.forms.Store = goesAfterTheRead{in.s, t}
		if a := open(id); a.code != 404 || a.words != never.words || strings.Contains(a.body, "price list") || strings.Contains(a.body, "Thank you.") {
			t.Errorf("part %q: %d, %.300q, want 404 and %.300q", part, a.code, a.words, never.words)
		}
	}
}

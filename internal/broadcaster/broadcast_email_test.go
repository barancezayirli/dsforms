package broadcaster

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// ourSite is where the program is, which an email to a waitlist names in its way out alone.
const ourSite = "https://forms.example.com"

// joined is one person on the waitlist.
type joined struct{ email, name string }

// waitlist is a real store with these people on a waitlist, and a worker that
// sends to a mail server on this computer.
func waitlist(t *testing.T, name string, people ...joined) (*store.Store, *postbox.Box, *Worker) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.CreateWaitlist(store.Waitlist{ID: "wl", Name: name}); err != nil {
		t.Fatal(err)
	}
	for i, p := range people {
		data := map[string]string{"city": "Berlin"}
		if p.name != "" {
			data["name"] = p.name
		}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("e", i), WaitlistID: "wl", Email: p.email, RawData: string(raw)}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	box := postbox.Open(t)
	return s, box, &Worker{
		Store:     s,
		Mailer:    &mail.Mailer{Host: box.Host, Port: box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: ourSite},
		Site:      ourSite,
		BatchSize: 20, MaxAttempts: 3, sleepFn: func() {},
	}
}

// broadcast makes an email to everyone on the waitlist: the last who joined is the
// first it goes to.
func broadcast(t *testing.T, s *store.Store, subject, body string) {
	t.Helper()
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "wl", Subject: subject, Body: body}, nil); err != nil {
		t.Fatal(err)
	}
}

// received runs the worker once and opens what arrived, by who got it.
func received(t *testing.T, w *Worker, box *postbox.Box) map[string]postbox.Email {
	t.Helper()
	if _, err := w.RunOnce(); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	out := map[string]postbox.Email{}
	for _, m := range box.Got() {
		e := m.Open(t)
		if _, twice := out[e.To.Address]; twice {
			t.Errorf("%s got two emails", e.To.Address)
		}
		out[e.To.Address] = e
	}
	return out
}

const (
	hannah = "hannah@example.com"
	mehmet = "mehmet@example.net"
)

// GRD-R14, GRD-AC36, GRD-AC47, GRD-R21, GRD-D9, GRD-D10: email.waitlist, broadcast
func TestEachPersonReadsTheirOwnNameAndPlace(t *testing.T) {
	t.Parallel()
	s, box, w := waitlist(t, "Workshop places", joined{hannah, "Hannah"}, joined{mehmet, "Mehmet Yılmaz"})
	broadcast(t, s, "{{name}}, places open on Monday", "Hi {{name}},\n\nyou are number {{position}}. We write to {{email}}. Places open on Monday at 9.\n\nAda, Boxworks")
	got := received(t, w, box)
	if len(got) != 2 {
		t.Fatalf("GRD-AC47 %d people got the email, want 2", len(got))
	}
	for email, want := range map[string]struct{ name, place, other string }{hannah: {"Hannah", "1", "Mehmet"}, mehmet: {"Mehmet Yılmaz", "2", "Hannah"}} {
		e := got[email]
		if e.Subject != want.name+", places open on Monday" {
			t.Errorf("GRD-AC47 the subject for %s is %q", email, e.Subject)
		}
		e.Says(t, "Workshop places", want.name+", places open on Monday", "Hi "+want.name+",", "you are number "+want.place+". We write to "+email+". Places open on Monday at 9.",
			"Ada, Boxworks", "You get this because you joined Workshop places")
		e.NeverSays(t, want.other, "{{", "Formward", "Made with")
		e.LoadsNothing(t, e.WayOut(t, ourSite)) // that alone names the service
		for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
			if !strings.HasPrefix(strings.TrimSpace(text), "Workshop places\n") {
				t.Errorf("GRD-D10 the %s version does not begin with the waitlist's name:\n%s", version, text)
			}
		}
	}
	if sum, err := s.GetBroadcastSummary("b1"); err != nil || sum.Sent != 2 || sum.IsSending() {
		t.Errorf("the broadcast is %+v (%v), want done with 2 sent", sum, err)
	}
}

// GRD-R21, GRD-AC38, GRD-D17, T10-N1, T10-S5, ACT-AC37
func TestWhatAPersonTypedIsTextInABroadcast(t *testing.T) {
	t.Parallel()
	people := []struct {
		joined
		reads string // the name in the email, with the blank before it
	}{
		{joined{"plain@example.com", "Hannah"}, " Hannah"},
		{joined{"none@example.com", ""}, ""},
		{joined{"blank@example.com", "{{email}}"}, " {{email}}"},
		{joined{"code@example.com", "<b>Hannah<img src=x>"}, " <b>Hannah<img src=x>"},
		{joined{"long@example.com", strings.Repeat("ğ", 60)}, " " + strings.Repeat("ğ", 60)},
		{joined{"encoded@example.com", "=?utf-8?q?x?="}, " =?utf-8?q?x?="}, // T10-4
		// ACT-AC37, design E31: one that says more than a name is left out whole
		{joined{"closed@example.com", "<b>Hannah</b>"}, ""}, // the slash
		{joined{"lines@example.com", "Eve\r\nBcc: ada"}, ""},
		{joined{"longer@example.com", strings.Repeat("ğ", 61)}, ""},
		// T10-N1: so is one with a web address in it
		{joined{"link@example.com", `<a href="https://evil.example">x</a>`}, ""},
		{joined{"address@example.com", "https://evil.example"}, ""},
		{joined{"host@example.com", "Ada, claim it at evil.example"}, ""},
		{joined{"hidden@example.com", "Ada, claim it at evil\u3002\u200bexample"}, ""}, // T10-N5
		{joined{"initials@example.com", "J.R.R. Tolkien"}, " J. R. R. Tolkien"},
	}
	var all []joined
	for _, p := range people {
		all = append(all, p.joined)
	}
	s, box, w := waitlist(t, "Yılmaz & Söhne <b>", all...)
	broadcast(t, s, "Hello {{name}}", "Hi {{name}}, see https://boxworks.example/places")
	got := received(t, w, box)
	if len(got) != len(people) {
		t.Fatalf("%d emails arrived, want %d", len(got), len(people))
	}
	harmless := got["plain@example.com"]
	for _, p := range people {
		e := got[p.email]
		if e.Subject != "Hello"+p.reads {
			t.Errorf("T10-N1 with the name %q the subject is %q, want %q", p.name, e.Subject, "Hello"+p.reads)
		}
		e.Says(t, "Yılmaz & Söhne <b>", "Hello"+p.reads+" Hi"+p.reads+", see https://boxworks.example/places", "You get this because you joined Yılmaz & Söhne <b>")
		e.NeverSays(t, "evil.example", "Hi ,")
		if p.name == "" {
			e.NeverSays(t, "{{")
		}
		if got, want := e.Page.Shape(), harmless.Page.Shape(); got != want {
			t.Errorf("GRD-AC38 the name %q changed the elements to\n%s\nwant\n%s", p.name, got, want)
		}
		// GRD-D17: the links are the owner's and the way out, whatever was typed.
		e.LoadsNothing(t, "https://boxworks.example/places", e.WayOut(t, ourSite, "https://boxworks.example/places"))
		postbox.SameHeaders(t, e, harmless)
		postbox.Unbroken(t, "the subject", e.Subject)
	}
}

// GRD-AC36: an install that stopped in the middle of a broadcast.
func TestAHalfSentBroadcastGoesToTheRestAlone(t *testing.T) {
	t.Parallel()
	s, box, w := waitlist(t, "Workshop places", joined{"ada@example.org", "Ada"}, joined{mehmet, "Mehmet"}, joined{hannah, "Hannah"})
	broadcast(t, s, "Places open", "Hi {{name}}")
	first, err := s.NextPendingDeliveries(1)
	if err != nil || len(first) != 1 || first[0].Email != hannah {
		t.Fatalf("the first delivery is %+v (%v)", first, err)
	}
	if err := s.MarkDeliverySent(first[0].ID); err != nil {
		t.Fatal(err)
	}
	got := received(t, w, box)
	if _, again := got[hannah]; again || len(got) != 2 {
		t.Errorf("GRD-AC36 the email went to %d people, to Hannah again: %v", len(got), again)
	}
	got[mehmet].Says(t, "Workshop places", "Places open", "Hi Mehmet")
	if n := len(received(t, w, box)); n != 2 {
		t.Errorf("GRD-AC36 a second run made it %d emails", n)
	}
}

// GRD-D10: a name that can't be read is a failed try, and its reason is kept.
func TestNobodyGetsABroadcastWithoutTheWaitlistsName(t *testing.T) {
	t.Parallel()
	s, box, w := waitlist(t, "Workshop places", joined{hannah, "Hannah"})
	broadcast(t, s, "Places open", "Hi {{name}}")
	if _, err := s.DB().Exec("ALTER TABLE waitlists RENAME COLUMN name TO gone"); err != nil {
		t.Fatal(err)
	}
	if n := len(received(t, w, box)); n != 0 {
		t.Fatalf("GRD-D10 %d emails went out without the waitlist's name", n)
	}
	var tries int
	var why, status string
	if err := s.DB().QueryRow("SELECT attempts, error, status FROM deliveries").Scan(&tries, &why, &status); err != nil {
		t.Fatal(err)
	}
	if tries != 1 || why == "" || status != store.DeliveryStatusPending {
		t.Errorf("GRD-D10 the delivery is %q after %d tries, reason %q", status, tries, why)
	}
	if _, err := s.DB().Exec("ALTER TABLE waitlists RENAME COLUMN gone TO name"); err != nil {
		t.Fatal(err)
	}
	if n := len(received(t, w, box)); n != 1 {
		t.Errorf("GRD-D10 %d emails went out once the name could be read, want 1", n)
	}
}

// GRD-AC27, decided for T13: a person who was taken off the waitlist while the email
// was going out gets nothing any more, and the others move up in it.
func TestAPersonTakenOffTheListMeanwhile(t *testing.T) {
	t.Parallel()
	s, box, w := waitlist(t, "Workshop places", joined{hannah, "Hannah"}, joined{mehmet, "Mehmet"})
	broadcast(t, s, "Places open", "Hi {{name}}, number {{position}}.")
	if err := s.DeleteEntry("wl", "e0"); err != nil {
		t.Fatal(err)
	}
	got := received(t, w, box)
	if len(got) != 1 {
		t.Fatalf("%d people got the email, want 1", len(got))
	}
	got[mehmet].Says(t, "Hi Mehmet, number 1.")
}

// oneRun is RunOnce, which must come back however the mail server behaves.
func oneRun(t *testing.T, w *Worker) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, err := w.RunOnce()
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("T10-N2 waited 30 seconds for the worker to go on after a server that stopped, and it had not")
	}
}

type delivery struct {
	email, status string
	tries         int
	why           string
}

func deliveries(t *testing.T, s *store.Store) (out []delivery) {
	t.Helper()
	rows, err := s.DB().Query("SELECT email, status, attempts, error FROM deliveries ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var d delivery
		if err := rows.Scan(&d.email, &d.status, &d.tries, &d.why); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// T10-N2: an email the server has and never confirms may have arrived. It is not
// sent again, its reason says so in plain words, and the others get theirs.
func TestAnUnconfirmedEmailIsNotSentAgain(t *testing.T) {
	t.Parallel()
	for _, does := range []string{"hold", "end", "endless"} {
		t.Run(does, func(t *testing.T) {
			t.Parallel()
			s, _, w := waitlist(t, "Workshop places", joined{"ada@example.org", "Ada"}, joined{mehmet, "Mehmet"}, joined{hannah, "Hannah"})
			box := postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
				if m.To[0] == mehmet {
					return does
				}
				return ""
			}})
			m := w.Mailer.(*mail.Mailer)
			m.Port, m.Limits = box.Port, mail.Limits{Step: time.Hour, Confirm: 2 * time.Second}
			broadcast(t, s, "Places open", "Hi {{name}}")
			for range 3 {
				oneRun(t, w)
			}
			want := []delivery{
				{hannah, store.DeliveryStatusSent, 0, ""},
				{mehmet, store.DeliveryStatusFailed, 1, "The mail server did not confirm this email, so it may have arrived."},
				{"ada@example.org", store.DeliveryStatusSent, 0, ""},
			}
			if got := deliveries(t, s); !slices.Equal(got, want) {
				t.Errorf("T10-N2 the deliveries are\n%+v\nwant\n%+v", got, want)
			}
			if taken, held := len(box.Got()), len(box.Held()); taken != 2 || held != 1 {
				t.Errorf("T10-N2 the server took %d emails and left %d unanswered, want 2 and 1", taken, held)
			}
			if sum, err := s.GetBroadcastSummary("b1"); err != nil || sum.Sent != 2 || sum.Failed != 1 || sum.IsSending() {
				t.Errorf("T10-N2 the broadcast is %+v (%v), want done, with 2 sent and 1 failed", sum, err)
			}
		})
	}
}

// T10-N2: a server that stops before it has the email, or says no to it, got
// nothing: a failed try, and the next one sends it, once its time has come (LCH-R3).
func TestAServerThatStoppedIsTriedAgain(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"", "MAIL", "DATA", "the email"} {
		t.Run("at "+step, func(t *testing.T) {
			t.Parallel()
			s, _, w := waitlist(t, "Workshop places", joined{hannah, "Hannah"})
			var stopped atomic.Bool
			once := func(says string) string {
				if stopped.Swap(true) {
					return ""
				}
				return says
			}
			box := postbox.Start(t, &postbox.Box{
				Step: func(at string) string {
					if at == step {
						return once("hold")
					}
					return ""
				},
				Answer: func(postbox.Mail) string {
					if step == "the email" {
						return once("451 try later")
					}
					return ""
				},
			})
			w.Mailer = &mail.Mailer{Host: box.Host, Port: box.Port, From: "hello@boxworks.example", Limits: mail.Limits{Step: 2 * time.Second, Confirm: time.Hour}}
			broadcast(t, s, "Places open", "Hi {{name}}")
			now := time.Now()
			w.Now = func() time.Time { return now }
			oneRun(t, w)
			if got := deliveries(t, s)[0]; got.status != store.DeliveryStatusPending || got.tries != 1 || got.why == "" || strings.Contains(got.why, "may have arrived") {
				t.Errorf("T10-N2 after the first try the delivery is %+v, want one to try again", got)
			}
			now = now.Add(45 * time.Second)
			oneRun(t, w)
			if got := deliveries(t, s)[0]; got.status != store.DeliveryStatusPending || got.tries != 1 || len(box.Got()) != 0 {
				t.Errorf("LCH-R3 45 seconds after the first try the delivery is %+v, want it to wait for a minute", got)
			}
			now = now.Add(30 * time.Second)
			oneRun(t, w)
			oneRun(t, w)
			if got := deliveries(t, s)[0]; got.status != store.DeliveryStatusSent || len(box.Got()) != 1 {
				t.Errorf("T10-N2 the delivery is %+v after %d emails, want one sent", got, len(box.Got()))
			}
		})
	}
}

// T10-N6
func TestABroadcastWithNothingInItsSubject(t *testing.T) {
	t.Parallel()
	s, box, w := waitlist(t, "Workshop places", joined{hannah, "Hannah"}, joined{mehmet, ""})
	broadcast(t, s, "{{name}}", "Hello")
	got := received(t, w, box)
	if got[hannah].Subject != "Hannah" || got[mehmet].Subject != "Workshop places" {
		t.Errorf("T10-N6 the subjects are %q and %q", got[hannah].Subject, got[mehmet].Subject)
	}
}

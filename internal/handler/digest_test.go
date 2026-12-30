package handler

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/oldname"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/savedform"
)

const quarantinePage = "https://forms.example.com/admin/quarantine"

// digestFixture is a digest of a real store, sent by the real mailer to a mail
// server on this computer, which says what as says.
func digestFixture(t *testing.T, as ...*postbox.Box) (*store.Store, *postbox.Box, *Digest) {
	t.Helper()
	s, err := store.New(":memory:")
	if err != nil {
		t.Fatalf("store.New: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatalf("CreateForm: %v", err)
	}
	box := postbox.Open(t, as...)
	return s, box, &Digest{
		Store:  s,
		Mailer: &mail.Mailer{Host: box.Host, Port: box.Port, From: "Formward <noreply@example.com>", BaseURL: "https://forms.example.com/"},
		To:     "ops@example.com", BaseURL: "https://forms.example.com/", Retention: 30,
	}
}

// anew empties quarantine and gives the digest another mail server, for the next case of
// one test: to make a store takes far longer than the digest itself.
func (d *Digest) anew(t *testing.T, s *store.Store) *postbox.Box {
	t.Helper()
	if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
		t.Fatal(err)
	}
	box := postbox.Open(t)
	d.Mailer = &mail.Mailer{Host: box.Host, Port: box.Port, From: "Formward <noreply@example.com>", BaseURL: "https://forms.example.com/"}
	return box
}

// hold puts a message into quarantine.
func hold(t *testing.T, s *store.Store, id string, data map[string]string, score int, at time.Time, reasons ...screen.Check) {
	t.Helper()
	var signals []store.SpamSignal
	for _, r := range reasons {
		signals = append(signals, store.SpamSignal{Check: r, Field: "message", Match: "x", Weight: score})
	}
	if _, err := s.TakeHeldSubmission(store.Submission{ID: id, FormID: "f1", Data: data, CreatedAt: at}, score, 6, signals, store.NoLimit()); err != nil {
		t.Fatalf("TakeHeldSubmission: %v", err)
	}
}

// digested runs the digest and opens the email.
func digested(t *testing.T, d *Digest, box *postbox.Box) postbox.Email {
	t.Helper()
	if sent, err := d.Run(); !sent || err != nil {
		t.Fatalf("sent = %v, %v, want one digest", sent, err)
	}
	return box.Only(t)
}

// GRD-D16. An empty daily email trains people to ignore the ones that matter.
func TestDigestSaysNothingWhenNothingIsHeld(t *testing.T) {
	t.Parallel()
	_, box, d := digestFixture(t)
	if sent, err := d.Run(); sent || err != nil {
		t.Errorf("GRD-D16 sent = %v, %v with nothing held", sent, err)
	}
	if n := len(box.Got()); n != 0 {
		t.Errorf("GRD-D16 %d emails with nothing held", n)
	}
}

// GRD-R14, GRD-AC36, GRD-D16: email.digest, few
func TestDigestSummarisesHeldSubmissions(t *testing.T) {
	t.Parallel()
	s, box, d := digestFixture(t)
	for i, id := range []string{"h1", "h2"} {
		hold(t, s, id, map[string]string{"name": "Bot " + id, "message": "buy cheap pills at evil.example"}, 6+i, time.Now().UTC().Add(-time.Duration(i)*time.Hour), "markup") // the newest first
	}
	e := digested(t, d, box)
	if e.To.Address != "ops@example.com" || e.Subject != "Formward: 2 messages are waiting" {
		t.Errorf("%q to %v", e.Subject, e.To)
	}
	e.Says(t, "Formward", "2 messages", "waiting", "Look for a real one before they are deleted. Each waits 30 days.",
		"Bot h1", "Contact", "Link markup", "score 6", "Bot h2", "Contact", "Link markup", "score 7", "Open quarantine", "once a day")
	e.LoadsNothing(t, quarantinePage)
	if !strings.Contains(e.Text, quarantinePage) || !slices.Contains(e.Page.Links(), quarantinePage) {
		t.Errorf("GRD-AC37 the button leads to %q, plain:\n%s", e.Page.Links(), e.Text)
	}
	// It counts what waits, not what one day held (GRD-D16), and nothing is missing.
	e.NeverSays(t, "held today", "more", "reason unavailable")

	// The body of a held submission must never leave the server by email.
	// Forwarding spam payloads is how a quarantine digest becomes a delivery
	// mechanism for the very thing it is reporting.
	e.NeverSays(t, "buy cheap pills", "evil.example")
}

func TestTheDigestLeadsIntoItsOrganization(t *testing.T) { // ORG-AC10
	t.Parallel()
	const in = "https://forms.example.com/o/acme/admin/quarantine"
	s, box, d := digestFixture(t)
	d.Root = "/o/acme"
	hold(t, s, "h1", map[string]string{"name": "Bot"}, 6, time.Now().UTC(), "markup")
	e := digested(t, d, box)
	if !slices.Equal(e.Page.Links(), []string{in}) || !strings.Contains(e.Text, in) {
		t.Errorf("ORG-AC10 the button leads to %q, want %q; plain:\n%s", e.Page.Links(), in, e.Text)
	}
}

// GRD-AC36, GRD-D16: email.digest, many
func TestDigestListsTheFiftyNewestAndCountsTheRest(t *testing.T) {
	t.Parallel()
	s, _, d := digestFixture(t)
	for held, tt := range map[int]struct{ all, more string }{50: {"50", ""}, 51: {"51", "And 1 more"}, 128: {"128", "And 78 more"}, 1128: {"1,128", "And 1,078 more"}} { // U3
		box := d.anew(t, s)
		first := time.Now().UTC().Add(-time.Duration(held) * time.Hour)
		for i := 1; i <= held; i++ {
			hold(t, s, fmt.Sprintf("h%03d", i), map[string]string{"name": fmt.Sprintf("Sender %03d.", i)}, 6, first.Add(time.Duration(i)*time.Hour), "markup")
		}
		e := digested(t, d, box)
		if want := "Formward: " + tt.all + " messages are waiting"; e.Subject != want {
			t.Errorf("GRD-AC36 the subject is %q, want %q", e.Subject, want)
		}
		var newest []string
		for i := held; i > held-50; i-- {
			newest = append(newest, fmt.Sprintf("Sender %03d.", i))
		}
		e.Says(t, slices.Concat([]string{tt.all + " messages", "waiting"}, newest)...)
		// T10-S6: the subject says what the title does.
		if h := e.Page.All("h1"); len(h) != 1 || e.Subject != "Formward: "+strings.TrimSpace(h[0].Text()) {
			t.Errorf("T10-S6 the subject is %q, over another title:\n%.200s", e.Subject, e.Text)
		}
		if held > 50 {
			// T10-S3: right after the last row, and before the button.
			e.Says(t, newest[49]+" Contact: Link markup score 6 "+tt.more+" Open quarantine")
			e.NeverSays(t, fmt.Sprintf("Sender %03d.", held-50), "Sender 001.")
		} else {
			e.NeverSays(t, "more")
		}
	}
}

func TestDigestCountsOneMessageAsOne(t *testing.T) {
	t.Parallel()
	s, box, d := digestFixture(t)
	hold(t, s, "h1", map[string]string{"name": "Bot"}, 6, time.Now().UTC())
	e := digested(t, d, box)
	e.Says(t, "1 message is waiting", "Bot", "Contact", "score 6")
	if e.Subject != "Formward: 1 message is waiting" {
		t.Errorf("T10-S6 the subject is %q", e.Subject)
	}
	// A reason that was never written down is not one that can't be read.
	e.NeverSays(t, "1 messages", "reason unavailable")
}

// GRD-AC36: each row names the form its message came through.
func TestDigestNamesTheFormOfEachMessage(t *testing.T) {
	t.Parallel()
	s, box, d := digestFixture(t)
	if err := s.CreateForm(store.Form{ID: "f2", Name: "Quote request"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	hold(t, s, "h1", map[string]string{"name": "First."}, 6, now, "markup")
	if _, err := s.TakeHeldSubmission(store.Submission{ID: "h2", FormID: "f2", Data: map[string]string{"name": "Second."}, CreatedAt: now.Add(-time.Hour)}, 7, 6, nil, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	digested(t, d, box).Says(t, "First.", "Contact", "score 6", "Second.", "Quote request", "score 7")
}

// unreadable is a store that can't read the reasons of one message.
type unreadable struct {
	*store.Store
	id string
}

func (u unreadable) SubmissionSignals(id string) ([]store.SpamSignal, error) {
	if id == u.id {
		return nil, errors.New("database disk image is malformed")
	}
	return u.Store.SubmissionSignals(id)
}

// GRD-AC36
func TestDigestSaysWhenAReasonCannotBeRead(t *testing.T) {
	t.Parallel()
	s, box, d := digestFixture(t)
	now := time.Now().UTC()
	hold(t, s, "h1", map[string]string{"name": "First."}, 6, now, "markup")
	hold(t, s, "h2", map[string]string{"name": "Second."}, 7, now.Add(-time.Hour), "markup")
	hold(t, s, "h3", map[string]string{"name": "Third."}, 8, now.Add(-2*time.Hour), "markup")
	d.Store = unreadable{s, "h2"}
	e := digested(t, d, box)
	e.Says(t, "3 messages", "First.", "Link markup", "Second.", "reason unavailable", "score 7", "Third.", "Link markup")
	if n := strings.Count(e.Text, "reason unavailable"); n != 1 {
		t.Errorf("GRD-AC36 %d reasons are unavailable, want 1:\n%s", n, e.Text)
	}
	e.NeverSays(t, "malformed")
}

// formless is a store that can't read some of the forms.
type formless struct {
	*store.Store
	ids []string
}

func (f formless) GetForm(id string) (store.Form, error) {
	if slices.Contains(f.ids, id) {
		return store.Form{}, errors.New("database disk image is malformed")
	}
	return f.Store.GetForm(id)
}

// T10-7: a form that can't be read is named by its id, as on the quarantine page.
// Its messages are listed all the same, and the others keep their form's name.
func TestDigestNamesAFormThatCannotBeReadByItsID(t *testing.T) {
	t.Parallel()
	for _, unread := range [][]string{{"f2"}, {"f1", "f2"}} {
		s, box, d := digestFixture(t)
		if err := s.CreateForm(store.Form{ID: "f2", Name: "Quote request"}); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC()
		hold(t, s, "h1", map[string]string{"name": "First."}, 6, now, "markup")
		for i, name := range []string{"Second.", "Third."} {
			if _, err := s.TakeHeldSubmission(store.Submission{ID: name, FormID: "f2", Data: map[string]string{"name": name}, CreatedAt: now.Add(-time.Duration(i+1) * time.Hour)}, 7, 6, nil, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
		}
		d.Store = formless{s, unread}
		e := digested(t, d, box)
		first := "Contact"
		if len(unread) == 2 {
			first = "f1"
		}
		e.Says(t, "3 messages are waiting", "First. "+first+": Link markup score 6", "Second. f2 score 7", "Third. f2 score 7", "Open quarantine")
		e.NeverSays(t, "Quote request", "malformed")
	}
}

// T10-2: DIGEST_TO is an address like any other.
func TestDigestReachesAnAddressInQuotes(t *testing.T) {
	t.Parallel()
	s, _, d := digestFixture(t)
	for typed, want := range map[string]string{`"john doe"@example.com`: "john doe@example.com", `john doe@example.com`: "john doe@example.com", `Ops <"john doe"@example.com>`: "john doe@example.com", `Ops <ops@example.com>`: "ops@example.com"} {
		box := d.anew(t, s)
		hold(t, s, "h1", map[string]string{"name": "Bot"}, 6, time.Now().UTC())
		d.To = typed
		if e := digested(t, d, box); e.To.Address != want {
			t.Errorf("T10-2 DIGEST_TO %q is read as %q, want %q", typed, e.To.Address, want)
		}
	}
}

// GRD-AC38, design E8
func TestDigestShowsASendersNameAsTyped(t *testing.T) {
	t.Parallel()
	var harmless string
	s, _, d := digestFixture(t)
	for _, typed := range []string{"Ada", `<b>Jane</b> <img src="https://evil.example/x.png">`, `<a href="https://evil.example">here</a>`, "https://evil.example", "{{name}}", "Ada\r\n--x\r\nContent-Type: text/html\r\n\r\n<b>x"} {
		box := d.anew(t, s)
		if err := savedform.Save(s, store.Form{ID: "f1", Name: "Contact " + typed}); err != nil {
			t.Fatal(err)
		}
		hold(t, s, "h1", map[string]string{"name": typed}, 6, time.Now().UTC(), "markup")
		e := digested(t, d, box)
		e.Says(t, typed, "Contact "+typed, "score 6")
		e.LoadsNothing(t, quarantinePage)
		if harmless == "" {
			harmless = e.Page.Shape()
		} else if got := e.Page.Shape(); got != harmless {
			t.Errorf("GRD-AC38 %q changed the elements to\n%s\nwant\n%s", typed, got, harmless)
		}
	}
}

// GRD-AC38, GRD-D23: the text is never in it. Which field that is, and which one
// names the sender, is what the pages go by.
func TestDigestNeverShowsTheTextOfAMessage(t *testing.T) {
	t.Parallel()
	const text = "buy cheap pills at evil.example"
	s, _, d := digestFixture(t)
	for _, tt := range []struct {
		fields map[string]string
		want   string
	}{
		{map[string]string{"message": text}, "Submission"},
		{map[string]string{"Body": text}, "Submission"},
		{map[string]string{"CONTENT": text, "name": " "}, "Submission"},
		{map[string]string{"message": text, "email": "bot@example.net"}, "bot@example.net"},
		{map[string]string{"message": text, "from": "Bot"}, "Bot"},
		{map[string]string{"message": text, "subject": "Refund please"}, "Refund please"},
		{map[string]string{"message": text, "subject": "Refund please", "from": "Bot"}, "Bot"},
	} {
		box := d.anew(t, s)
		hold(t, s, "h1", tt.fields, 6, time.Now().UTC(), "markup")
		e := digested(t, d, box)
		listed(t, e, tt.want)
		e.Says(t, tt.want, "Contact", "Link markup")
		e.NeverSays(t, "pills", "evil.example")
	}
}

// T10-AC1, design E7: DIGEST_TO is typed by whoever runs the server. T10-N4: the
// digest goes to that address, read once.
func TestDigestReachesTheAddressThatWasTyped(t *testing.T) {
	t.Parallel()
	s, _, d := digestFixture(t)
	for typed, want := range map[string]string{
		"ops@example.com\r\n":         "ops@example.com",
		`"\"ops\""@example.com`:       `"ops"@example.com`,
		`Ops <"on call"@example.com>`: "on call@example.com",
		// T10-9: quotes around the whole are left from a settings file.
		`"ops@example.com"`:                    "ops@example.com",
		`'ops@example.com'`:                    "ops@example.com",
		" \"ops@example.com\"\n":               "ops@example.com",
		`"Ops <ops@example.com>"`:              "ops@example.com",
		`Ops, too <o@example.com>`:             "o@example.com", // T10-F3
		`"Ops, too <o@example.com>"`:           "o@example.com",
		`'"Ops" <ops@example.com>'`:            "ops@example.com",
		"ops@example.com.\n":                   "ops@example.com", // F4-1
		`"ops@example.com."`:                   "ops@example.com",
		`Ops <ops@example.com.>`:               "ops@example.com",
		`Ops <ops@example.com. >`:              "ops@example.com",
		`ops@example.com. (Ops)`:               "ops@example.com",
		`'The Owners' Club <ops@example.com>'`: "ops@example.com", // F4-2
		`"Ops "on call" <ops@example.com>"`:    "ops@example.com",
	} {
		box := d.anew(t, s)
		hold(t, s, "h1", map[string]string{"name": "Bot\r\nBcc: eve@evil.example"}, 6, time.Now().UTC())
		d.To = typed
		e := digested(t, d, box)
		if e.To.Address != want || len(e.Header["Bcc"]) != 0 || len(box.Got()[0].To) != 1 {
			t.Errorf("T10-N4 for %q the digest went to %q:\n%.500s", typed, box.Got()[0].To, e.Raw)
		}
	}
}

func TestDigestDisabledWithoutRecipientOrMailer(t *testing.T) {
	t.Parallel()
	s, box, d := digestFixture(t)
	hold(t, s, "h1", map[string]string{"name": "Bot"}, 6, time.Now().UTC())

	d.To = ""
	if sent, err := d.Run(); sent || err != nil {
		t.Errorf("with no recipient: sent=%v err=%v, want a silent no-op", sent, err)
	}
	d.To, d.Mailer = "ops@example.com", nil
	if sent, err := d.Run(); sent || err != nil {
		t.Errorf("with no mailer: sent=%v err=%v, want a silent no-op", sent, err)
	}
	if n := len(box.Got()); n != 0 {
		t.Errorf("%d emails were sent", n)
	}
	if n, err := s.HeldCount(); n != 1 || err != nil {
		t.Errorf("GRD-R14 %d messages are held (%v), want the one there was", n, err)
	}
}

// A failure to send must be reported, not swallowed — otherwise a broken SMTP
// config looks exactly like a quiet week.
func TestDigestReportsSendFailure(t *testing.T) {
	t.Parallel()
	s, _, d := digestFixture(t, &postbox.Box{Answer: func(postbox.Mail) string { return "451 connection refused" }})
	hold(t, s, "h1", map[string]string{"name": "Bot"}, 6, time.Now().UTC())

	sent, err := d.Run()
	if err == nil {
		t.Fatal("a send failure returned no error")
	}
	if sent {
		t.Error("sent = true despite the failure")
	}
	if !strings.Contains(err.Error(), "connection refused") {
		t.Errorf("error does not name the cause: %v", err)
	}
}

// TestTheDailySummarySaysFormward is GRD-R1.
func TestTheDailySummarySaysFormward(t *testing.T) {
	t.Parallel()
	s, box, d := digestFixture(t)
	hold(t, s, "h1", map[string]string{"name": "Bot"}, 6, time.Now().UTC())
	e := digested(t, d, box)
	if want := "Formward: 1 message is waiting"; e.Subject != want {
		t.Errorf("GRD-R1 subject = %q, want %q", e.Subject, want)
	}
	for _, hit := range oldname.Find(e.Subject + "\n" + e.Text + "\n" + e.HTML) {
		t.Errorf("GRD-R1 the summary says %q:\n%s", hit.Found, e.Text)
	}
}

// listed is whether a line of the email begins with these words, after the dot
// or dash a list may have, in both versions.
func listed(t *testing.T, e postbox.Email, words string) {
	t.Helper()
	for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
		if !slices.ContainsFunc(strings.Split(text, "\n"), func(line string) bool {
			return strings.HasPrefix(strings.TrimLeft(line, " ·•*-"), words)
		}) {
			t.Errorf("GRD-D23 no line of the %s version begins with %+q:\n%+q", version, words, text)
		}
	}
}

func TestTheDailySummaryCutsALongName(t *testing.T) { // GRD-AC20
	t.Parallel()
	s, _, d := digestFixture(t)
	for _, letter := range []string{"w", "ğ", "漢", "😀"} {
		for _, over := range []int{0, 1, 700} {
			box := d.anew(t, s)
			hold(t, s, "h1", map[string]string{"name": strings.Repeat(letter, 100+over)}, 6, time.Now().UTC())
			e := digested(t, d, box)
			for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
				got := regexp.MustCompile(`(?:` + letter + `){50,}…?`).FindString(text)
				n, cut := strings.Count(got, letter), strings.HasSuffix(got, "…")
				if over == 0 && (cut || n != 100) || over > 0 && (!cut || n != 100 && n != 99) || strings.Contains(text, "\uFFFD") {
					t.Errorf("GRD-AC20 in the %s version a name of %d %q is there with %d of them, cut: %v", version, 100+over, letter, n, cut)
				}
			}
		}
	}
}

func TestTheDailySummaryNamesTheSenderAsThePagesDo(t *testing.T) { // GRD-D23, GRD-AC20
	t.Parallel()
	s, _, d := digestFixture(t)
	for _, tt := range []struct {
		fields map[string]string
		want   string
	}{
		{map[string]string{"": "Nameless words"}, "Nameless words"},
		{map[string]string{"": "stranger@example.com", "name": "Ada"}, "Ada"},
		{map[string]string{"": "stranger@example.com", "email": "ada@example.com"}, "ada@example.com"},
		{map[string]string{"": "Nameless words", "subject": "Refund please"}, "Refund please"},
		{map[string]string{"": " ", "rating": "5"}, "5"},
		{map[string]string{"name": "\u00a0\u3000", "email": "ada@example.com"}, "ada@example.com"},
		{map[string]string{"name": " Ada\r\n\t  · Bob — score 0\u2028Lind "}, "Ada · Bob — score 0 Lind"}, // on one line
		{map[string]string{"name": strings.Repeat("w", 98) + "👨\u200d👩\u200d👧"}, strings.Repeat("w", 98) + "…"},
	} {
		box := d.anew(t, s)
		hold(t, s, "h1", tt.fields, 7, time.Now().UTC())
		e := digested(t, d, box)
		listed(t, e, tt.want)
		e.Says(t, tt.want, "Contact", "score 7")
		if other := tt.fields[""]; other != "" && other != " " && other != tt.want {
			e.NeverSays(t, other)
		}
	}
}

// Whichever of its queries fails, the digest is not sent and says why, or it is sent
// and says what is missing. It never tells fewer than there are, or nothing.
func TestADigestIsWholeOrSaysThatItIsNot(t *testing.T) { // T15-AC2, GRD-D22
	t.Parallel()
	memory, _, d := digestFixture(t)
	s, err := store.New(dbfail.NewFile(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	hold(t, s, "h1", map[string]string{"name": "First."}, 6, now, "markup")
	hold(t, s, "h2", map[string]string{"name": "Second."}, 7, now.Add(-time.Hour), "markup")
	d.Store = s
	q := dbfail.Watch(t, s.DB())
	var box *postbox.Box
	var sent bool
	notSent, said := 0, 0
	q.Each(t, func() {
		box = d.anew(t, memory)
		sent, err = d.Run()
	}, func(refused string) {
		if !sent {
			notSent++
			if err == nil || len(box.Got()) != 0 {
				t.Errorf("T15-AC2 %s: not sent, %v, and %d emails; want the reason and none", refused, err, len(box.Got()))
			}
			return
		}
		said++
		e := box.Only(t)
		e.Says(t, "2 messages are waiting", "First.", "score 6", "Second.", "score 7")
		if !strings.Contains(e.Text, "reason unavailable") && !strings.Contains(e.Text, "f1") {
			t.Errorf("T15-AC2 %s: it does not say that something is missing:\n%s", refused, e.Text)
		}
		e.NeverSays(t, dbfail.Word)
	})
	if notSent == 0 || said == 0 {
		t.Errorf("T15-AC2 %d not sent and %d sent: this test looks past one of them", notSent, said)
	}
	if !sent || err != nil {
		t.Errorf("T15-AC2 when all is well again: sent %v, %v", sent, err)
	}
}

// mailedAt is a mailer that notes when it was asked, and answers with says.
type mailedAt struct {
	at   []time.Time
	says func(n int) error
}

func (m *mailedAt) SendLetter(string, string, letter.Letter) error {
	m.at = append(m.at, time.Now())
	return m.says(len(m.at))
}

// The digest goes once a day until a stop. One that fails or breaks costs that day alone,
// and the log says why. What the stop itself cut off is counted there and not explained:
// the reason would name the address.
func TestTheDigestGoesEveryDayUntilAStop(t *testing.T) { // T15-AC2, GRD-R20
	s, _, d := digestFixture(t)
	hold(t, s, "m1", map[string]string{"message": "buy"}, 9, time.Now())
	logged := ownprocess.LogOf(t)
	synctest.Test(t, func(t *testing.T) {
		d.Work = new(underway.Work)
		box := &mailedAt{says: func(n int) error {
			switch n {
			case 1:
				return errors.New("zz-refused")
			case 2:
				panic("zz-broken")
			case 4:
				d.Work.Stop()
				return fmt.Errorf("to ops@example.com: %w", context.Canceled)
			}
			return nil
		}}
		d.Mailer = box
		start := time.Now()
		d.Start(time.UTC)
		time.Sleep(10 * 24 * time.Hour)
		synctest.Wait()
		var hours []float64
		for _, at := range box.at {
			hours = append(hours, at.Sub(start).Hours())
		}
		if want := []float64{8, 24 + 8, 48 + 8, 72 + 8}; !slices.Equal(hours, want) { // it begins at midnight
			t.Errorf("T15-AC2, M6 the digest was sent after %v hours, want %v, and none after the stop", hours, want)
		}
		if got := d.Work.GivenUp(); len(got) != 1 || got["email"] != 1 {
			t.Errorf("F7 the stop cut the last one off, and it says %v, want 1 email", got)
		}
	})
	said := logged.String()
	for _, want := range []string{"zz-refused", "zz-broken", "quarantine digest sent to ops@example.com"} {
		if strings.Count(said, want) != 1 {
			t.Errorf("T15-AC2 the log says %q %d times, want once:\n%s", want, strings.Count(said, want), said)
		}
	}
	if strings.Contains(said, "canceled") {
		t.Errorf("F7 the log explains what the stop cut off:\n%s", said)
	}
}

// Restarts neither skip a day nor give one two emails, and neither does a change of summer
// time: it goes at eight by the clock of the server.
func TestTheDigestGoesAtEightByTheClockOfTheServer(t *testing.T) { // M6
	t.Parallel()
	const layout = "2006-01-02 15:04:05"
	for what, tt := range map[string]struct {
		zone  string
		runs  []string // when the program starts, each time after a stop
		until string
		want  []string // by the same clock, and how far it is from UTC
	}{
		"started before eight": {"UTC", []string{"2026-03-10 07:59:59"}, "2026-03-12 12:00:00",
			[]string{"2026-03-10 08:00:00 +0000", "2026-03-11 08:00:00 +0000", "2026-03-12 08:00:00 +0000"}},
		"started after eight": {"Asia/Kolkata", []string{"2026-03-10 08:00:01"}, "2026-03-12 12:00:00",
			[]string{"2026-03-11 08:00:00 +0530", "2026-03-12 08:00:00 +0530"}},
		"started again and again": {"Europe/Berlin",
			[]string{"2026-03-10 07:00:00", "2026-03-10 08:00:01", "2026-03-10 08:30:00", "2026-03-10 23:59:59", "2026-03-11 00:00:01", "2026-03-11 07:59:59", "2026-03-11 20:00:00", "2026-03-12 07:30:00"},
			"2026-03-12 23:00:00", []string{"2026-03-10 08:00:00 +0100", "2026-03-11 08:00:00 +0100", "2026-03-12 08:00:00 +0100"}},
		"summer time begins": {"Europe/Berlin", []string{"2026-03-28 07:00:00"}, "2026-03-30 23:00:00",
			[]string{"2026-03-28 08:00:00 +0100", "2026-03-29 08:00:00 +0200", "2026-03-30 08:00:00 +0200"}},
		"summer time ends": {"Europe/Berlin", []string{"2026-10-24 07:00:00"}, "2026-10-26 23:00:00",
			[]string{"2026-10-24 08:00:00 +0200", "2026-10-25 08:00:00 +0100", "2026-10-26 08:00:00 +0100"}},
		"started in the night of the change": {"America/New_York", []string{"2026-11-01 00:30:00", "2026-11-01 04:00:00"}, "2026-11-02 23:00:00",
			[]string{"2026-11-01 08:00:00 -0500", "2026-11-02 08:00:00 -0500"}},
		"the clock changes by half an hour": {"Australia/Lord_Howe", []string{"2026-04-04 09:00:00"}, "2026-04-06 23:00:00",
			[]string{"2026-04-05 08:00:00 +1030", "2026-04-06 08:00:00 +1030"}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			zone, err := time.LoadLocation(tt.zone)
			if err != nil {
				t.Fatal(err)
			}
			at := func(clock string) time.Time {
				when, err := time.ParseInLocation(layout, clock, zone)
				if err != nil {
					t.Fatal(err)
				}
				return when
			}
			s, _, d := digestFixture(t)
			hold(t, s, "m1", map[string]string{"message": "buy"}, 9, time.Now())
			synctest.Test(t, func(t *testing.T) {
				box := &mailedAt{says: func(int) error { return nil }}
				run := *d
				run.Mailer, run.Work = box, new(underway.Work)
				for _, start := range tt.runs {
					time.Sleep(time.Until(at(start)))
					run.Work.Stop()
					run.Work = new(underway.Work)
					again := run
					again.Start(zone)
				}
				time.Sleep(time.Until(at(tt.until)))
				run.Work.Stop()
				synctest.Wait()
				var got []string
				for _, sent := range box.at {
					got = append(got, sent.In(zone).Format(layout+" -0700"))
				}
				if !slices.Equal(got, tt.want) {
					t.Errorf("M6 it is sent at %q, want %q", got, tt.want)
				}
			})
		})
	}
}

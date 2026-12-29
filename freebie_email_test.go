package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// The email that gives a freebie, on an install (T42 of phase 4). What the hosted service adds, and the
// 30 days of a key, are in hosted_freebie_email_test.go; a stop and a kill in freebie_stop_test.go.

func TestTheEmailGivesTheFreebieThroughOurOwnAddress(t *testing.T) { // ACT-AC34, E71, email.freebie.file, .link
	t.Parallel()
	const guide = "https://elsewhere.example/guide?size=a&b=%2F#top"
	for name, tc := range map[string]struct {
		gives  store.Freebie
		button string
	}{
		"a file":              {store.Freebie{Name: "Price list 2027.pdf"}, "Download Price list 2027.pdf"},
		"a file of markup":    {store.Freebie{Name: "<b>Größe</b> & co.pdf"}, "Download <b>Größe</b> & co.pdf"},
		"a link":              {store.Freebie{Link: guide, Name: "the guide"}, "Open the guide"},
		"a link with no name": {store.Freebie{Link: guide}, "Open"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			item := "ACT-AC34 " + name + ":"
			g.gives(tc.gives, priceList)
			g.asks("Elif", "elif@example.com")
			e := g.got(item, "elif@example.com", 1)[0]
			if e.Subject != theSubject || e.To.Address != "elif@example.com" || e.From.Address != "hello@boxworks.example" {
				t.Errorf("%s the email from %v to %v is called %q, want %q", item, e.From, e.To, e.Subject, theSubject)
			}
			path, key, button := giftIn(t, item, e)
			if button != tc.button && !(tc.gives.Name == "" && strings.HasPrefix(button, tc.button)) {
				t.Errorf("%s the button reads %q, want %q", item, button, tc.button)
			}
			// E71: on an install the form's name stands at the top and in the foot, as in the inbox.
			e.Says(t, "Quote request", theSubject, "Hi Elif,", "here is the price list you asked for. Write back if you have a question.", "Ada, Boxworks",
				button, "You get this because you filled in Quote request")
			e.NeverSays(t, "{{", "Formward", "elsewhere.example", "the price list, please", "waitlist", "unsubscribe")
			e.LoadsNothing(t, e.Page.Links()...)
			if !strings.Contains(e.HTML, "prefers-color-scheme: dark") && !strings.Contains(e.HTML, "prefers-color-scheme:dark") {
				t.Errorf("%s the email has no dark look", item)
			}
			page := must(t, newVisitor(t, g.r).get(path), http.StatusOK)
			if !strings.Contains(page.words, hereItIs) {
				t.Errorf("%s the address in it says %q", item, page.words)
			}
			if tc.gives.Link == "" {
				givesTheFile(t, g.r, item, e, tc.gives.Name, priceList)
			} else if got := hrefs(page, "Open"); len(got) != 1 || got[0] != guide {
				t.Errorf("%s the page behind it opens %q, want %q", item, got, guide)
			}
			// It has a key of its own: whoever reads the email doesn't learn the page of whoever filled it in.
			if value(t, g.s.DB(), "SELECT count(*) FROM gifts WHERE key = ?", key) != "0" {
				t.Errorf("%s the email has the key of the page", item)
			}
		})
	}
}

// TestAPageOpenedFromTheEmailTellsNobodyWhoseItIs: an email is sent on, and its link with it. Whoever filled in
// the form is still told where it goes.
func TestAPageOpenedFromTheEmailTellsNobodyWhoseItIs(t *testing.T) { // ACT-AC34, design E69
	t.Parallel()
	const who = "elif@example.com"
	for name, gives := range map[string]store.Freebie{
		"a file": {Name: "Price list 2027.pdf"}, "a link": {Link: "https://elsewhere.example/guide", Name: "the guide"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			g.gives(gives, priceList)
			first := g.asks("Elif", who)
			for _, how := range []string{"sent once", "asked for again", "sent again by hand"} {
				where, second := "ACT-AC34 "+name+", "+how, first
				emails := 1
				switch how {
				case "asked for again":
					second = g.asks("Elif", who)
				case "sent again by hand":
					theEmailIs(t, g.s.DB(), "failed", "tries")
					g.sendsAgain("ACT-AC38", who)
					emails = 2
				}
				for n, e := range g.got("ACT-AC34", who, emails) {
					page := opensGift(t, g.r, where, e)
					page.saysAll(t, where, came, hereItIs, gives.Name)
					for _, never := range []string{"@", "elif", "email", "also send"} {
						if strings.Contains(strings.ToLower(page.body), never) {
							t.Errorf("%s: the page of email %d has %q in it, and whoever it was sent on to reads it: %q", where, n+1, never, page.words)
						}
					}
				}
				if how == "sent again by hand" {
					continue // whether the page then speaks of it is ACT-AC33
				}
				own := newVisitor(t, g.r).get("/f/f1/thanks/" + value(t, g.s.DB(), "SELECT key FROM gifts WHERE submission_id = ?", second))
				own.saysAll(t, where+", on the page after sending", hereItIs, alsoSent+who)
			}
		})
	}
}

// TestTheBlanksOfTheEmailAreFilledIn. A subject that comes to nothing is the form's name (default).
func TestTheBlanksOfTheEmailAreFilledIn(t *testing.T) { // ACT-AC34
	t.Parallel()
	for _, tc := range []struct{ subject, text, name, isSubject, isText string }{
		{"{{name}}, your list", "Hi {{name}},", "Elif", "Elif, your list", "Hi Elif,"},
		{"For {{email}}", "To {{email}} and {{name}}: {{email}}", "Elif", "For elif@example.com", "To elif@example.com and Elif: elif@example.com"},
		{"Hi {{name}}, your list", "Hi {{name}},\nhello {{name}}!", "", "Hi, your list", "Hi, hello!"},
		{"{{name}}", "For you {{name}}", "", "Quote request", "For you"},
		{"No. {{position}}", "You are {{position}}, {{company}} {{ name }} {{Name}} {{}} {{name", "Elif", "No. {{position}}", "You are {{position}}, {{company}} {{ name }} {{Name}} {{}} {{name"},
		{"{{name}}", "{{name}}", "{{email}}", "{{email}}", "{{email}}"},
		{"<i>{{name}}</i>", "<i>{{name}}<!--", "<script>", "<i><script></i>", "<i><script><!--"},
	} {
		g := newGiving(t)
		item := fmt.Sprintf("ACT-AC34 %q and %q for %q:", tc.subject, tc.text, tc.name)
		g.gives(store.Freebie{Name: "list.pdf", Subject: tc.subject, Text: tc.text}, priceList)
		g.asks(tc.name, "elif@example.com")
		e := g.got(item, "elif@example.com", 1)[0]
		if e.Subject != tc.isSubject {
			t.Errorf("%s the subject is %q, want %q", item, e.Subject, tc.isSubject)
		}
		e.Says(t, tc.isText, "Download list.pdf", "You get this because you filled in Quote request")
		if len(e.Page.All("script", "i")) > 0 {
			t.Errorf("%s what was typed is markup in the email:\n%s", item, e.HTML)
		}
	}
}

// TestTheAddressInTheEmailSaysNothingMore: what somebody types behind a "+" is theirs, and stands in no
// email. It goes to the address as it was typed, and the owner's own words stay.
func TestTheAddressInTheEmailSaysNothingMore(t *testing.T) { // ACT-AC34, ACT-AC37, E31
	t.Parallel()
	for typed, shown := range map[string]string{
		"elif@example.com":                                 "elif@example.com",
		"Elif.Demir+list@example.com":                      "Elif.Demir@example.com",
		"elif+www.zz-prize.example/zz-now@example.com":     "elif@example.com",
		"elif+zz-one+zz-two@example.com":                   "elif@example.com",
		"elif.demir+zz-call.the.bank.now@mail.example.com": "elif.demir@mail.example.com",
	} {
		t.Run(typed, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			g.gives(store.Freebie{Name: "list.pdf", Subject: "For {{email}}", Text: "It went to {{email}}, ({{email}}). Write to ada+help@boxworks.example."}, priceList)
			g.asks("Elif", typed)
			e := g.got("ACT-AC34 to "+typed, typed, 1)[0]
			if got := g.box.Got()[0].To; !slices.Equal(got, []string{typed}) {
				t.Errorf("ACT-AC34 it goes to %q, want the address as typed, %q", got, typed)
			}
			if want := "For " + shown; e.Subject != want {
				t.Errorf("ACT-AC37 the subject is %q, want %q", e.Subject, want)
			}
			e.Says(t, "It went to "+shown+", ("+shown+"). Write to ada+help@boxworks.example.")
			e.NeverSays(t, "zz-", "+list")
		})
	}
}

// TestNothingTypedAddsAHeadToTheEmail: neither what the visitor typed nor what the owner did.
func TestNothingTypedAddsAHeadToTheEmail(t *testing.T) { // ACT-AC34, F-email
	t.Parallel()
	g := newGiving(t)
	g.gives(store.Freebie{Name: "list.pdf", Subject: "For {{name}} at {{email}}"}, priceList)
	g.asks("Elif", "harmless@example.com")
	harmless := g.got("ACT-AC34", "harmless@example.com", 1)[0]
	n := 0
	for _, end := range postbox.Breaks {
		n++
		to := fmt.Sprintf("elif%d@example.com", n)
		item := fmt.Sprintf("ACT-AC34 a name with %q:", end)
		g.asks("Elif"+end+"Bcc: eve@example.com"+end+end+"More", to)
		e := g.got(item, to, 1)[0]
		postbox.SameHeaders(t, e, harmless)
		postbox.Unbroken(t, item+" the subject", e.Subject)
		e.NeverSays(t, "Bcc", "eve@example.com")
	}
	before := len(g.box.Got())
	for _, address := range []string{
		"elif@example.com\r\nBcc: eve@example.com", "elif@example.com, eve@example.com", "elif@example.com;eve@example.com", "<elif@example.com> <eve@example.com>",
		"elif@example.com\neve@example.com", "elif@example.com@eve.example", "@example.com", "elif@", "elif", "\"", strings.Repeat("a", 5000) + "@example.com",
	} {
		// One that is no address at all is refused, and nothing is written of it.
		if _, a := fillsIn(t, g.r, len(address), "f1", chrome, typedBy("Elif", address).Encode()); a.status != http.StatusFound && a.status != http.StatusBadRequest {
			t.Errorf("ACT-AC34 the address %.60q is answered %d", address, a.status)
		}
	}
	g.settled()
	for _, m := range g.box.Got()[before:] {
		if e := m.Open(t); len(m.To) != 1 || strings.Contains(m.To[0], "eve") {
			t.Errorf("ACT-AC34 of an address that is no single one an email goes to %q, called %q", m.To, e.Subject)
		} else {
			postbox.SameHeaders(t, e, harmless)
		}
	}
	g.gives(store.Freebie{Name: "list.pdf", Subject: "Yours\r\nBcc: eve@example.com\r\n\r\nMore"}, priceList)
	g.asks("Elif", "last@example.com")
	e := g.got("ACT-AC34 a subject with a line break:", "last@example.com", 1)[0]
	postbox.SameHeaders(t, e, harmless)
	postbox.Unbroken(t, "ACT-AC34 the subject", e.Subject)
}

func TestAnEmailWithoutASubjectOrATextIsNotSaved(t *testing.T) { // ACT-AC34
	t.Parallel()
	g := newGiving(t)
	was := givenBy(t, g.s, "f1")
	for _, empty := range []string{"", " ", "\r\n\t", "\u200b\u00a0"} {
		for _, field := range []string{"subject", "text"} {
			typed := url.Values{"give": {"link"}, "link": {"https://boxworks.example/guide"}, "link_name": {"zz-typed"}, "subject": {"Yours"}, "text": {"Here"}}
			typed.Set(field, empty)
			a := g.v.post(itsFreebie, typed)
			marked := false
			for _, el := range a.elements {
				if el.attr("name") == field {
					marked = el.attr("aria-invalid") == "true" && el.attr("aria-describedby") != ""
				} else if el.attr("aria-invalid") == "true" {
					t.Errorf("ACT-AC34 with the %s left as %q the field %q is marked", field, empty, el.attr("name"))
				}
			}
			if a.status != http.StatusOK || !marked || !strings.Contains(a.body, "zz-typed") {
				t.Errorf("ACT-AC34 the %s is left as %q: %d to %q (marked: %v), want the page with why, and what was typed: %q", field, empty, a.status, a.to, marked, mainOf(a).words)
			}
			if now := givenBy(t, g.s, "f1"); now != was {
				t.Errorf("ACT-AC34 with the %s left as %q the freebie is %q now", field, empty, now)
			}
		}
	}
}

// TestAnEmailThatWaitsGivesWhatIsGivenThen: what changed meanwhile is in it, and what is gone is not sent.
func TestAnEmailThatWaitsGivesWhatIsGivenThen(t *testing.T) { // ACT-AC34, E8, E11, E33
	t.Parallel()
	for name, tc := range map[string]struct {
		changes func(g *giving)
		reads   func(t *testing.T, g *giving, e postbox.Email) // nil: none goes
		says    *regexp.Regexp                                 // the message then, nil where it is gone
	}{
		"replaced": {func(g *giving) { g.gives(store.Freebie{Name: "Price list 2028.pdf"}, []byte("the prices of 2028")) }, func(t *testing.T, g *giving, e postbox.Email) {
			e.Says(t, "Hi Elif,", "Download Price list 2028.pdf")
			e.NeverSays(t, "Price list 2027.pdf")
			givesTheFile(t, g.r, "ACT-AC34 replaced:", e, "Price list 2028.pdf", []byte("the prices of 2028"))
		}, regexp.MustCompile(`(?i)sent`)},
		"made a link": {func(g *giving) {
			g.gives(store.Freebie{Link: "https://boxworks.example/guide", Name: "the guide"}, nil)
		}, func(t *testing.T, g *giving, e postbox.Email) {
			e.Says(t, "Open the guide")
			e.NeverSays(t, "Download", "2027.pdf")
		}, regexp.MustCompile(`(?i)sent`)},
		"its words changed": {func(g *giving) {
			g.gives(store.Freebie{Name: "Price list 2027.pdf", Subject: "Another subject", Text: "Dear {{name}}"}, priceList)
		}, func(t *testing.T, g *giving, e postbox.Email) {
			if e.Subject != "Another subject" {
				t.Errorf("E8 the subject is %q, want what it says now", e.Subject)
			}
			e.Says(t, "Dear Elif", "Download")
			e.NeverSays(t, "here is the price list")
		}, regexp.MustCompile(`(?i)sent`)},
		"the form has another name": {func(g *giving) { g.sql("UPDATE forms SET name = 'Offers' WHERE id = 'f1'") }, func(t *testing.T, g *giving, e postbox.Email) {
			e.Says(t, "Offers", "You get this because you filled in Offers")
			e.NeverSays(t, "Quote request")
		}, regexp.MustCompile(`(?i)sent`)},
		"removed": {func(g *giving) {
			if err := g.s.RemoveFreebie("f1"); err != nil {
				g.t.Fatal(err)
			}
		}, nil, regexp.MustCompile(`(?i)\bno longer\b`)},
		"removed, and another one added": {func(g *giving) {
			if err := g.s.RemoveFreebie("f1"); err != nil {
				g.t.Fatal(err)
			}
			g.gives(store.Freebie{Name: "other.pdf"}, []byte("another"))
		}, nil, regexp.MustCompile(`(?i)\bno longer\b`)},
		"the message deleted": {func(g *giving) { g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions") }, nil, nil},
		"the form deleted": {func(g *giving) {
			if err := g.s.DeleteForm("f1"); err != nil {
				g.t.Fatal(err)
			}
		}, nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			item := "ACT-AC34 while the email waits, " + name + ":"
			g.mailSays("451 try again later")
			id := g.asks("Elif", "elif@example.com")
			if is := g.stands(id, 1); is != "waits 1" {
				t.Fatalf("%s the email is %q after its first try, so this shows nothing", item, is)
			}
			had := len(g.box.Got())
			tc.changes(g)
			g.mailSays("")
			g.startsAgain()
			sent := g.box.Got()[had:]
			switch {
			case tc.reads == nil && len(sent) > 0:
				t.Errorf("%s %d emails went out, want none", item, len(sent))
			case tc.reads != nil && len(sent) != 1:
				t.Fatalf("%s %d emails went out, want one", item, len(sent))
			case tc.reads != nil:
				tc.reads(t, g, sent[0].Open(t))
			}
			if tc.says != nil {
				if says := g.says(id); !tc.says.MatchString(says) {
					t.Errorf("%s the message says of it %q, want %v", item, says, tc.says)
				}
			}
			if left := value(t, g.s.DB(), "SELECT count(*) FROM runs WHERE state = 'waits'"); left != "0" {
				t.Errorf("%s %s emails still wait", item, left)
			}
		})
	}
}

// TestWhoeverIsLetInLaterGetsOneEmail, by one press or two, alone or among ticked ones. The visitor is
// not there any more, so the freebie comes by email alone.
func TestWhoeverIsLetInLaterGetsOneEmail(t *testing.T) { // ACT-AC35, E1, E29
	t.Parallel()
	g := newGiving(t)
	if _, err := g.s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "elif@example.com", ""); err != nil {
		t.Fatal(err)
	}
	_, a := fillsIn(t, g.r, 1, "f1", chrome, elif)
	if key := freebieKeyOf(t, "ACT-AC35 a held message", a.to); key != "" {
		t.Fatal("E2 the page of a held message has a key")
	}
	id := value(t, g.s.DB(), "SELECT id FROM submissions")
	g.startsAgain()
	g.got("ACT-AC35 while it is held", "elif@example.com", 0)
	if _, lines := g.whoGot(); len(lines) != 0 {
		t.Errorf("ACT-AC35 a held message is on the list of who got it: %q", lines[0].words)
	}
	g.sql("UPDATE submissions SET created_at = datetime('now', '-9 days'), held_at = datetime('now', '-9 days')")
	var both sync.WaitGroup
	for range 2 {
		who := admin(t, g.r)
		both.Go(func() { who.post("/admin/quarantine/"+id+"/restore", nil) })
	}
	both.Wait()
	g.settled()
	e := g.got("ACT-AC35 let in after nine days", "elif@example.com", 1)[0]
	givesTheFile(t, g.r, "ACT-AC35 let in after nine days", e, "Price list 2027.pdf", priceList)
	g.startsAgain()
	g.got("ACT-AC35 after the next start", "elif@example.com", 1)
	_, lines := g.whoGot()
	if one := lineFor(t, "E29", lines, "elif@example.com"); one.how != "email" || one.again != nil {
		t.Errorf("E29 let in later the line reads %q, want email alone", one.how)
	}
}

// TestSpamTakesTheEmailAwayAndNotSpamSendsIt, once.
func TestSpamTakesTheEmailAwayAndNotSpamSendsIt(t *testing.T) { // ACT-AC35, E10
	t.Parallel()
	g := newGiving(t)
	g.mailSays("451 try again later")
	id := g.asks("Elif", "elif@example.com")
	had := len(g.box.Got())
	g.isSpam(id)
	g.mailSays("")
	g.startsAgain()
	if n := len(g.box.Got()) - had; n != 0 {
		t.Fatalf("E10 %d emails went out for a message that is spam", n)
	}
	for n := range 3 { // spam and back again changes nothing more
		if a := g.v.post("/admin/quarantine/"+id+"/restore", nil); a.status != http.StatusSeeOther {
			t.Fatalf("\"Not spam\" is answered %d", a.status)
		}
		g.settled()
		if got := len(g.box.Got()) - had; got != 1 {
			t.Fatalf("E10 after \"Not spam\", time %d, %d emails went out, want one in all", n+1, got)
		}
		g.isSpam(id)
	}
}

// TestAMessageWithoutAnAddressSaysSo: the freebie was on the page, and nobody is written to.
func TestAMessageWithoutAnAddressSaysSo(t *testing.T) { // ACT-AC35
	t.Parallel()
	g := newGiving(t)
	for typed, of := range map[string]struct {
		fields url.Values
		later  map[string]string // those of one that is held, and let in then
	}{
		"no field":                      {fields: url.Values{"message": {"hello"}}},
		"an empty one":                  {fields: url.Values{"message": {"hello"}, "name": {"Elif"}, "email": {""}}},
		"blanks alone":                  {fields: url.Values{"message": {"hello"}, "name": {"Elif"}, "email": {"  \t"}}},
		"no field, let in later on":     {later: map[string]string{"message": "hello"}},
		"what is none, let in later on": {later: map[string]string{"message": "hello", "email": "elif at example"}},
		"two of them, let in later on":  {later: map[string]string{"message": "hello", "email": "elif@example.com, eve@example.com"}},
	} {
		var id string
		if of.later != nil {
			id = "later-" + strconv.Itoa(len(of.later["email"]))
			held(t, g.s, "f1", id, time.Hour, of.later)
			if a := g.v.post("/admin/quarantine/"+id+"/restore", nil); a.status != http.StatusSeeOther {
				t.Fatalf("\"Not spam\" is answered %d", a.status)
			}
		} else {
			id = g.sends(of.fields)
		}
		g.settled()
		if says := g.says(id); !regexp.MustCompile(`(?i)\bno address\b`).MatchString(says) {
			t.Errorf("ACT-AC35 with %s the message says of the freebie %q, want that it has no address", typed, says)
		}
	}
	if n := len(g.box.Got()); n != 0 {
		t.Errorf("ACT-AC35 %d emails went out, and nobody gave an address", n)
	}
}

// sameAddress is one address as people type it.
var sameAddress = []string{"elif@example.com", "Elif@Example.COM", "  elif@example.com\t", "elif+boxes@example.com", "ELIF+2@example.com", "Elif Demir <elif@example.com>", "elif+@example.com", "elif+a+b@example.com"}

// TestAnAddressThatAsksAgainGetsOneEmail, however it is typed, and the page gives it each time.
func TestAnAddressThatAsksAgainGetsOneEmail(t *testing.T) { // ACT-AC36, E30
	t.Parallel()
	asks := func(g *giving, n int, address string) {
		_, a := fillsIn(g.t, g.r, n, "f1", chrome, typedBy("Elif", address).Encode())
		if freebieKeyOf(g.t, "ACT-AC36", a.to) == "" {
			g.t.Errorf("ACT-AC36 asked with %q, time %d, the page has no key", address, n+1)
			return
		}
		if page := newVisitor(g.t, g.r).get(a.to); !strings.Contains(page.words, "Price list 2027.pdf") || !strings.Contains(page.words, alsoSent) {
			g.t.Errorf("ACT-AC36 asked with %q, time %d, the page says %q, want the freebie and that it is also sent", address, n+1, page.words)
		}
	}
	for name, all := range map[string]func(g *giving){
		"one after another": func(g *giving) {
			for n, address := range sameAddress {
				asks(g, n, address)
				g.settled()
			}
		},
		"all at once": func(g *giving) {
			var ends sync.WaitGroup
			for n, address := range sameAddress {
				ends.Go(func() { asks(g, n, address) })
			}
			ends.Wait()
		},
		"while the first is on its way": func(g *giving) {
			waits := g.mailWaits()
			asks(g, 0, sameAddress[0])
			for n, address := range sameAddress[1:] {
				asks(g, n+1, address)
			}
			waits.letGo()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			all(g)
			g.settled()
			g.startsAgain()
			if got := g.box.Got(); len(got) != 1 {
				t.Fatalf("ACT-AC36 one address asked %d times, %s, and %d emails went out, want one", len(sameAddress), name, len(got))
			}
			if n := value(t, g.s.DB(), "SELECT count(*) FROM submissions WHERE is_held = 0"); n != fmt.Sprint(len(sameAddress)) {
				t.Errorf("ACT-AC36 %s of %d messages are in the inbox", n, len(sameAddress))
			}
			// Somebody else gets theirs, also one whose address is nearly the same.
			for _, other := range []string{"elif@example.org", "elifdemir@example.com", "e.lif@example.com", "+elif@example.com"} {
				g.asks("Other", other)
				g.got("ACT-AC36 another address:", other, 1)
			}
		})
	}
}

// TestTwoProgramsOnOneFileSendOneEmail: as in the moment in which a new version takes over.
func TestTwoProgramsOnOneFileSendOneEmail(t *testing.T) { // ACT-AC36, E7
	t.Parallel()
	g := newGiving(t)
	g.mailSays("451 try again later")
	for n := range 4 {
		g.asks("Elif", sameAddress[n])
		g.asks("Priya", fmt.Sprintf("priya%d@example.com", n))
	}
	had := len(g.box.Got())
	g.mailSays("")
	g.sql("UPDATE runs SET not_before = '' WHERE state = 'waits'")
	path := value(t, g.s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'")
	twin, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeAll(t, twin) })
	second := &giving{followed: &followed{others: g.others, t: t, s: twin, box: g.box}}
	var both sync.WaitGroup
	for _, one := range []*giving{g, second} {
		both.Go(one.startsAgain)
	}
	both.Wait()
	count := map[string]int{}
	for _, m := range g.box.Got()[had:] {
		count[strings.ToLower(m.To[0])]++
	}
	total := 0
	for who, n := range count {
		total += n
		if n != 1 {
			t.Errorf("E7 %s has %d emails of two programs, want one", who, n)
		}
	}
	if total != 5 {
		t.Errorf("ACT-AC36 %d emails went out, want one for each of five people: %v", total, count)
	}
}

// TestWhoHasNoneGetsANewEmail: once the one before came to nothing, or gives nothing any more.
func TestWhoHasNoneGetsANewEmail(t *testing.T) { // ACT-AC36, E30
	t.Parallel()
	for name, tc := range map[string]struct {
		first string // what the mail server says to the first
		then  func(g *giving, id string)
		want  int // how many more go out when the address asks again
	}{
		"its email failed":                  {"550 no such mailbox", nil, 1},
		"its email was left out":            {"", func(g *giving, id string) { g.sql("UPDATE runs SET state = 'left_out', why = 'used_up'") }, 1},
		"another freebie was added":         {"", func(g *giving, _ string) { g.anotherOne() }, 1},
		"the message was deleted":           {"", func(g *giving, _ string) { g.sql("PRAGMA foreign_keys = ON", "DELETE FROM submissions") }, 1},
		"it has it, and its key works":      {"", nil, 0},
		"it has it, and it was replaced":    {"", func(g *giving, _ string) { g.gives(store.Freebie{Name: "new.pdf"}, []byte("new")) }, 0},
		"it has it, and the message is old": {"", func(g *giving, _ string) { g.sql("UPDATE submissions SET created_at = datetime('now', '-29 days')") }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			g.mailSays(tc.first)
			id := g.asks("Elif", "elif@example.com")
			g.mailSays("")
			if tc.then != nil {
				tc.then(g, id)
			}
			had := len(g.box.Got())
			for n := range 3 {
				g.asks("Elif", sameAddress[n])
				if got := len(g.box.Got()) - had; got != tc.want {
					t.Fatalf("ACT-AC36 %s: asked again %d times, %d more emails went out, want %d", name, n+1, got, tc.want)
				}
			}
		})
	}
}

// anotherOne removes the freebie and adds one that is new.
func (g *giving) anotherOne() {
	g.t.Helper()
	if err := g.s.RemoveFreebie("f1"); err != nil {
		g.t.Fatal(err)
	}
	g.gives(store.Freebie{Name: "other.pdf"}, []byte("another"))
}

// TestEachFormGivesByItself: one address gets the freebie of each form that it fills in.
func TestEachFormGivesByItself(t *testing.T) { // ACT-AC36
	t.Parallel()
	g := newGiving(t)
	aForm(t, g.s, "f2", "Contact")
	if err := g.s.SaveFreebie(store.Freebie{FormID: "f2", Name: "terms.pdf", Subject: "The terms", Text: "Here", Since: time.Now()}, bytes.NewReader([]byte("terms"))); err != nil {
		t.Fatal(err)
	}
	g.asks("Elif", "elif@example.com")
	if _, a := fillsIn(t, g.r, 9, "f2", chrome, elif); a.status != http.StatusFound {
		t.Fatalf("the second form answers %d", a.status)
	}
	g.settled()
	var both []string
	for _, e := range g.got("ACT-AC36 of two forms", "elif@example.com", 2) {
		both = append(both, e.Subject)
		if e.Subject == "The terms" {
			e.Says(t, "Contact", "You get this because you filled in Contact")
			givesTheFile(t, g.r, "ACT-AC36 the second form", e, "terms.pdf", []byte("terms"))
		}
	}
	if both[0] == both[1] {
		t.Errorf("ACT-AC36 both emails are called %q", both[0])
	}
}

// TestAFormWithAPageOfItsOwnersGivesByEmailAlone.
func TestAFormWithAPageOfItsOwnersGivesByEmailAlone(t *testing.T) { // ACT-AC34, E32
	t.Parallel()
	g := newGiving(t)
	g.has(store.Step{Kind: store.StepPage, On: true, Target: "https://boxworks.example/thanks"})
	g.asks("Elif", "elif@example.com")
	e := g.got("E32", "elif@example.com", 1)[0]
	page := must(t, opensGift(t, g.r, "E32", e), http.StatusOK)
	if !strings.Contains(page.words, "Price list 2027.pdf") {
		t.Errorf("E32 the address in the email says %q, want the freebie", page.words)
	}
	_, lines := g.whoGot()
	if one := lineFor(t, "E32", lines, "elif@example.com"); one.how != "email" {
		t.Errorf("E32 the line reads %q, want email alone", one.how)
	}
}

// TestTheEmailGoesBesideTheOtherSteps: it is one more step, whose trouble is its own.
func TestTheEmailGoesBesideTheOtherSteps(t *testing.T) { // ACT-AC34, ACT-R1
	t.Parallel()
	g := newGiving(t)
	g.has(g.to(store.StepSlack, "/slack"))
	g.has(emailTo("me@people.example"))
	g.answers("/slack", notFoundThere)
	id := g.asks("Elif", "elif@example.com")
	g.got("ACT-R1", "elif@example.com", 1)
	g.got("ACT-R1", "me@people.example", 1)
	h := g.opens(id)
	if len(h.lines) != 3 || !regexp.MustCompile(`(?i)freebie.*sent|sent.*freebie`).MatchString(g.says(id)) || strings.Contains(strings.ToLower(g.says(id)), "not sent") {
		t.Errorf("ACT-R1 the message says %q, want of three steps, and that the freebie was sent", h.words)
	}
	// What the visitor wrote is the owner's to read, and what the owner is told has no key of the visitor's.
	_, key, _ := giftIn(t, "ACT-R1", g.got("ACT-R1", "elif@example.com", 1)[0])
	if note := g.got("ACT-R1", "me@people.example", 1)[0]; strings.Contains(note.Raw, key) || strings.Contains(g.opens(id).body, key) {
		t.Error("ACT-AC34 the owner is shown the visitor's key")
	}
}

// TestAMailServerThatIsAwayIsTriedAgain, five times in all, and one that refuses is not.
func TestAMailServerThatIsAwayIsTriedAgain(t *testing.T) { // ACT-AC36, ACT-AC12
	t.Parallel()
	g := newGiving(t)
	g.mailSays("451 try again later")
	id := g.asks("Elif", "elif@example.com")
	for n := 2; n <= 5; n++ {
		g.startsAgain()
		want := fmt.Sprintf("waits %d", n)
		if n == 5 {
			want = "failed tries 5"
		}
		if is := g.stands(id, 1); is != want {
			t.Fatalf("ACT-AC12 after %d tries the email is %q, want %q", n, is, want)
		}
	}
	g.startsAgain()
	g.mailSays("550 no such mailbox")
	id = g.asks("Priya", "priya@example.com")
	if is := g.stands(id, 1); is != "failed refused 1" {
		t.Errorf("ACT-AC12 an address that does not exist is %q, want that it failed at the first try", is)
	}
}

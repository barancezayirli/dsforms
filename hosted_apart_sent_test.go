package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// howFarItIs is the sentence of an email that says of which organization it is, and how far it is.
var howFarItIs = regexp.MustCompile(`“[^”]*” (used|reached|has no) [^.]*\.`)

var someLink = regexp.MustCompile(`https?://[^"\\\s<>|)]+`)

// inChat are the forms that both have, and how each tells a chat.
var inChat = map[string]string{"Contact": "slack", "Sales": "discord", "Support": "generic"}

// dayOfOne is the day of one of the two, and what is to have gone out of it by now.
type dayOfOne struct {
	side
	h             *hosted
	name          string
	quiet         bool // its plan has no emails
	emails, chats int
	told          []string // what the emails of its limits say, each to every owner
}

// its gives it so many messages a month. Whatever else its plan has stays.
func (d *dayOfOne) its(messages int) {
	d.h.t.Helper()
	c := plan.Change{Messages: &messages}
	if d.quiet {
		c.Emails = number(0)
	}
	d.h.except(d.id, c)
}

// took is how many messages of this month it has taken.
func (d *dayOfOne) took() (n int) {
	d.h.t.Helper()
	d.h.in(d.id, func(s *store.Store) {
		tally, err := s.Tally(plan.Month(d.h.now().UTC()))
		if err != nil {
			d.h.t.Fatal(err)
		}
		n = tally.Accepted
	})
	return n
}

// writes has a visitor send a message, which is taken or waits.
func (d *dayOfOne) writes(n int, form, message string) {
	d.h.t.Helper()
	thanked(d.h.t, "a message", writes(d.h.t, d.h, n, "/f/"+d.mark+"-"+form, chrome, url.Values{"name": {"Jane"}, "email": {"jane@visitors.example"}, "message": {message + ", " + d.mark}}.Encode()))
}

// ownersHear says what both owners are told of a limit, in the words of the design, which
// have the numbers of this one and its name in quotes.
func (d *dayOfOne) ownersHear(format string, numbers ...any) {
	d.told = append(d.told, "\u201c"+d.name+"\u201d "+fmt.Sprintf(format, numbers...))
}

func (d *dayOfOne) nightFalls() {
	d.h.behind.Round(context.Background())
	d.h.behind.SendMail(context.Background())
}

func (d *dayOfOne) letsIn() {
	d.h.settled()
	d.its(100)
	d.h.behind.LookAtChanges(context.Background())
}

// theDayOf is what happens to one of the two in a day, in the order in which it does. With
// each so many emails go out that a plan may have or not, so many that every plan has, but for
// those about a limit, and so many chat messages.
var theDayOf = []struct {
	what                string
	planned, any, chats int
	do                  func(d *dayOfOne, n int)
}{
	{"messages from visitors", 3, 0, 3, func(d *dayOfOne, n int) {
		for name := range inChat {
			n++
			d.writes(n, name, "The same words")
		}
	}},
	{"a held one that is no spam", 1, 0, 1, func(d *dayOfOne, _ int) {
		must(d.h.t, d.h.as(d.who, d.id).post(rootOf(d.id)+"/admin/quarantine/"+d.mark+"-h1/restore", nil), http.StatusSeeOther)
	}},
	{"no room at all: a message and a sign-up wait", 0, 0, 0, func(d *dayOfOne, n int) {
		d.its(0)
		d.ownersHear("has no submissions in its plan.")
		d.writes(n, "Contact", "It waited")
		thanked(d.h.t, "a sign-up", writes(d.h.t, d.h, n+1, "/w/"+d.mark+"-s", chrome, "email=late@"+d.mark+".example"))
	}},
	{"they are let in", 2, 0, 1, func(d *dayOfOne, _ int) { d.letsIn() }},
	{"a sign-up", 1, 0, 0, func(d *dayOfOne, n int) {
		thanked(d.h.t, "a sign-up", writes(d.h.t, d.h, n, "/w/"+d.mark+"-s", chrome, "email=sam@"+d.mark+".example"))
	}},
	{"an email to a waitlist", 2, 0, 0, func(d *dayOfOne, _ int) {
		v := d.h.as(d.who, d.id)
		page := must(d.h.t, v.get(v.root+"/admin/waitlists/"+d.mark+"-s/broadcast"), http.StatusOK)
		news := url.Values{"subject": {"The doors"}, "body": {"They are open, " + d.mark}}
		if d.quiet {
			news.Set("people", "2")
			must(d.h.t, v.post(v.root+"/admin/waitlists/"+d.mark+"-s/broadcast", news), http.StatusOK) // the page again, which says why
			return
		}
		must(d.h.t, sendsLetter(d.h.t, v, page, news), http.StatusFound)
	}},
	{"an invite", 0, 1, 0, func(d *dayOfOne, _ int) {
		v := d.h.as(d.who, d.id)
		must(d.h.t, v.post(v.root+"/admin/members/invite", url.Values{"email": {"new@" + d.mark + ".example"}, "role": {"member"}}), http.StatusSeeOther)
	}},
	{"few are left, at the hour", 1, 0, 1, func(d *dayOfOne, n int) {
		all := d.took() + 2
		d.its(all)
		d.ownersHear("used %d of its %d submissions.", all-1, all)
		d.writes(n, "Contact", "One of the last")
	}},
	{"none is left and one waits, at the hour", 0, 0, 0, func(d *dayOfOne, n int) {
		all := d.took()
		d.its(all)
		d.ownersHear("reached %d submissions this month.", all)
		d.writes(n, "Contact", "One too many")
	}},
	{"a smaller plan, in the night", 0, 0, 0, func(d *dayOfOne, _ int) {
		all := d.took() - 1
		d.its(all)
		d.ownersHear("reached %d submissions this month.", all)
		d.nightFalls()
	}},
	{"it is let in", 1, 0, 1, func(d *dayOfOne, _ int) { d.letsIn() }},
	{"few are left, in the night", 0, 0, 0, func(d *dayOfOne, _ int) {
		all := d.took() + 1
		d.its(all)
		d.ownersHear("used %d of its %d submissions.", all-1, all)
		d.nightFalls()
	}},
	{"one more night", 0, 0, 0, func(d *dayOfOne, _ int) { d.nightFalls() }},
}

// TestWhatGoesOutIsOfOneAlone: every email and chat message of a day of two that are alike has
// the words, the numbers and the links of the one whose it is, and none of the other one. What
// the plan of one has no emails for goes out for the other one all the same.
func TestWhatGoesOutIsOfOneAlone(t *testing.T) { // ORG-AC9, ORG-AC10, ORG-AC24, ORG-AC25, ORG-R6, E1, E9
	t.Parallel()
	for what, quiet := range map[string]string{"both have emails": "", "Acme has none": "zz-acme", "Boxworks has none": "zz-box"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			goesOutOfOneAlone(t, quiet)
		})
	}
}

func goesOutOfOneAlone(t *testing.T, quiet string) {
	t.Helper()
	box, chat := postbox.Open(t), ownnet.New(t)
	chat.Name("hook.example", "93.184.215.14")
	var mu sync.Mutex
	told := map[string][]string{} // by the address of the chat
	chat.Serve("93.184.215.14:80", func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		told[r.URL.Path] = append(told[r.URL.Path], fmt.Sprint(r.Header, string(body)))
	})
	chats := func(mark string) []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string{}, told["/"+mark]...)
	}
	h := theService(t, func(d *hostedDeps) {
		withApps(d)
		withContact(d)
		d.sendsTo(box)
		d.guard.Lookup, d.guard.Connect = chat.Lookup, chat.Connect
		d.guard.Here = func() ([]net.Addr, error) { return nil, nil }
		if quiet != "" { // before the start, or what it owes since before is sent at once
			lasts, err := plan.NewException(plan.Change{Emails: number(0)}, time.Now().AddDate(1, 0, 0))
			if err == nil {
				id := value(t, d.main.DB(), "SELECT id FROM organizations WHERE instr(name, ?) > 0", quiet)
				err = d.main.SetException(service.Exception{Organization: id, Exception: lasts, Why: "a test"})
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	})
	h.becomes(h.mia, h.acme, roles.Owner) // whoever owns both hears of both, and no admin or member of any
	h.becomes(h.mia, h.box, roles.Owner)
	h.joinsAs(h.ben, h.acme, h.ada, service.Admin) // so an email to him about it is one too many
	h.joinsAs(h.ada, h.box, h.ben, service.Admin)
	days := []*dayOfOne{
		{h: h, side: side{id: h.acme, mark: "zz-acme", who: h.ada}, name: h.nameOf(h.acme)},
		{h: h, side: side{id: h.box, mark: "zz-box", who: h.ben}, name: h.nameOf(h.box)},
	}
	for i, one := range days {
		one.quiet = one.mark == quiet
		other := days[1-i]
		one.strange = []string{other.mark, other.id, other.who.Username, map[string]string{h.acme: "Acme", h.box: "Boxworks"}[other.id]}
		h.addsWaitlist(one.id, store.Waitlist{ID: one.mark + "-s", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Welcome, " + one.mark})
		for name, kind := range inChat {
			h.addsForm(one.id, store.Form{ID: one.mark + "-" + name, Name: name, EmailTo: "team@" + one.mark + ".example", WebhookURL: "http://hook.example/" + one.mark, WebhookFormat: kind})
		}
		if err := support.HadBefore(h.main.DB(), one.id, "team@"+one.mark+".example"); err != nil {
			t.Fatal(err)
		}
		h.in(one.id, func(s *store.Store) {
			f, err := s.GetForm(one.mark + "-f")
			if err == nil {
				f.EmailTo, f.WebhookURL, f.WebhookFormat = "team@"+one.mark+".example", "http://hook.example/"+one.mark, "slack"
				err = savedform.Save(s, f)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
		one.its(100)
		if !one.quiet {
			one.emails = 2 // of the letter that each owes since before
		}
	}
	for n := range 2 { // so that no number of one is that of the other
		days[1].writes(9000+n, "Contact", "One more")
		days[1].chats++
		if !days[1].quiet {
			days[1].emails++
		}
	}
	h.settled()
	// sentTo is what went out to those who have to do with one. People on both waitlists have one
	// address, and so has whoever owns both: what they get says itself whose it is.
	owners := []string{h.ada.Username, h.ben.Username, h.mia.Username}
	sentTo := func(one *dayOfOne) (all []postbox.Mail) {
		for _, m := range box.Got() {
			to := strings.Join(m.To, " ")
			if strings.Contains(to, "@"+one.mark+".example") || strings.Contains(m.Raw, "Subject: News "+one.mark) ||
				slices.ContainsFunc(owners, func(who string) bool { return strings.Contains(to, who) }) && strings.Contains(m.Open(t).Text, one.mark) {
				all = append(all, m)
			}
		}
		return all
	}
	missing := false
	for n, step := range theDayOf {
		if missing {
			break // what went out says why
		}
		for i, one := range days {
			heard := len(one.told)
			step.do(one, 100*n+50*i)
			one.emails += step.any + 2*(len(one.told)-heard)
			one.chats += step.chats
			if !one.quiet {
				one.emails += step.planned
			}
		}
		h.settled()
		for _, one := range days {
			if err := support.Until(fmt.Sprintf("after %q, %d emails and %d chat messages of %s", step.what, one.emails, one.chats, one.mark), func() (bool, string, error) {
				e, c := len(sentTo(one)), len(chats(one.mark))
				return e >= one.emails && c >= one.chats, fmt.Sprintf("%d and %d", e, c), nil
			}); err != nil {
				t.Error(err)
				missing = true
				break
			}
		}
	}
	h.settled()
	for _, m := range box.Got() {
		if found := speaksOfTheRunner(allOf(m.Open(t))); len(found) > 0 {
			t.Errorf("ORG-AC29 the email %q to %s says %s", m.Open(t).Subject, m.To, found)
		}
	}
	if all := len(box.Got()); all != days[0].emails+days[1].emails {
		t.Errorf("ORG-AC9 %d emails went out in all, want %d of zz-acme and %d of zz-box", all, days[0].emails, days[1].emails)
	}
	for _, one := range days {
		is := func(what, text string, links []string) {
			if !strings.Contains(text, one.mark) {
				t.Errorf("%s of %s has nothing of it, so whose it is nobody knows: %.500q", what, one.mark, text)
			}
			for _, strange := range one.strange {
				if strings.Contains(text, strange) || strings.Contains(fmt.Sprint(links), strange) {
					t.Errorf("ORG-AC9 %s of %s has %q of the other one:\n%s", what, one.mark, strange, text)
				}
			}
			for _, link := range links {
				if path, ours := strings.CutPrefix(link, site); ours && strings.Contains(path, "/admin") && !isIn(rootOf(one.id), path) {
					t.Errorf("ORG-AC10 %s of %s leads to %s, want an address in it", what, one.mark, link)
				}
			}
		}
		linked, heard := 0, map[string][]string{}
		for _, m := range sentTo(one) {
			e := m.Open(t)
			links := e.Page.Links()
			linked += strings.Count(fmt.Sprint(links), rootOf(one.id)+"/admin")
			if to := strings.Join(m.To, " "); slices.Contains(owners, to) {
				heard[to] = append(heard[to], howFarItIs.FindString(bare(e.Text)))
			}
			is(fmt.Sprintf("the email %q to %v", e.Subject, m.To), fmt.Sprint(m.From, m.To, m.Raw, e.Subject, e.Text, e.Page.Text()), links)
		}
		slices.Sort(one.told)
		for _, who := range []string{one.who.Username, h.mia.Username} {
			if slices.Sort(heard[who]); !slices.Equal(heard[who], one.told) {
				t.Errorf("ORG-AC24 %s heard of the limits of %s:\n%s\nwant:\n%s", who, one.mark, strings.Join(heard[who], "\n"), strings.Join(one.told, "\n"))
			}
		}
		if linked == 0 && !one.quiet {
			t.Errorf("no email of %s leads to a page of it, so this tests no link", one.mark)
		}
		for _, text := range chats(one.mark) {
			plain := strings.ReplaceAll(text, `\`, "") // Discord is sent "zz\\-acme"
			is("a chat message", plain, someLink.FindAllString(plain, -1))
		}
		if n := len(chats(one.mark)); n != one.chats {
			t.Errorf("ORG-AC9 the chat of %s was told %d times, want %d", one.mark, n, one.chats)
		}
	}
	if len(told) != 2 {
		t.Errorf("chats at %d addresses were told, want two", len(told))
	}
}

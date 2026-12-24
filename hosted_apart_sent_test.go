package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/ownnet"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

var someLink = regexp.MustCompile(`https?://[^"\\\s<>|)]+`)

// inChat are the forms that both have, and how each tells a chat.
var inChat = map[string]string{"Contact": "slack", "Sales": "discord", "Support": "generic"}

// theDayOf is what happens to one of the two in a day, in the order in which it does, and how
// many emails and chat messages go out by themselves with each.
var theDayOf = []struct {
	what          string
	emails, chats int
	do            func(h *hosted, one side, n int)
}{
	{"messages from visitors", 3, 3, func(h *hosted, one side, n int) {
		for name := range inChat {
			n++
			thanked(h.t, "a message", writes(h.t, h, n, "/f/"+one.mark+"-"+name, chrome, "name=Jane&email=jane@visitors.example&message=The+same+words,+"+one.mark))
		}
	}},
	{"a held one that is no spam", 1, 1, func(h *hosted, one side, _ int) {
		must(h.t, h.as(one.who, one.id).post(rootOf(one.id)+"/admin/quarantine/"+one.mark+"-h1/restore", nil), http.StatusSeeOther)
	}},
	{"a message and a sign-up that waited and are let in", 2, 1, func(h *hosted, one side, n int) {
		h.except(one.id, plan.Change{Messages: number(0)})
		thanked(h.t, "a message", writes(h.t, h, n, "/f/"+one.mark+"-Contact", chrome, "message=It+waited,+"+one.mark))
		thanked(h.t, "a sign-up", writes(h.t, h, n+1, "/w/"+one.mark+"-s", chrome, "email=late@"+one.mark+".example"))
		h.settled()
		h.except(one.id, plan.Change{Messages: number(100)})
		h.behind.LookAtChanges(context.Background())
	}},
	{"a sign-up", 1, 0, func(h *hosted, one side, n int) {
		thanked(h.t, "a sign-up", writes(h.t, h, n, "/w/"+one.mark+"-s", chrome, "email=sam@"+one.mark+".example"))
	}},
	{"an email to a waitlist", 2, 0, func(h *hosted, one side, _ int) {
		v := h.as(one.who, one.id)
		page := must(h.t, v.get(v.root+"/admin/waitlists/"+one.mark+"-s/broadcast"), http.StatusOK)
		must(h.t, sendsLetter(h.t, v, page, url.Values{"subject": {"The doors"}, "body": {"They are open, " + one.mark}}), http.StatusFound)
	}},
	{"an invite", 1, 0, func(h *hosted, one side, _ int) {
		v := h.as(one.who, one.id)
		must(h.t, v.post(v.root+"/admin/members/invite", url.Values{"email": {"new@" + one.mark + ".example"}, "role": {"member"}}), http.StatusSeeOther)
	}},
	// LIMIT EMAILS (T14): 80 %, a full month and what waits are one more step here each.
	{"the round of the night", 0, 0, func(h *hosted, _ side, _ int) {
		h.behind.Round(context.Background())
		h.behind.SendMail(context.Background())
	}},
}

// TestWhatGoesOutIsOfOneAlone: every email and chat message of a day of two that are alike has
// the words and the links of the one whose it is, and none of the other one.
func TestWhatGoesOutIsOfOneAlone(t *testing.T) { // ORG-AC9, ORG-AC10, ORG-R6, E1, E9
	t.Parallel()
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
	})
	sides := []side{{id: h.acme, mark: "zz-acme", who: h.ada}, {id: h.box, mark: "zz-box", who: h.ben}}
	emails := map[string]int{}
	for i, one := range sides {
		other := sides[1-i]
		sides[i].strange = []string{other.mark, other.id, other.who.Username, map[string]string{h.acme: "Acme", h.box: "Boxworks"}[other.id]}
		h.addsWaitlist(one.id, store.Waitlist{ID: one.mark + "-s", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Welcome, " + one.mark})
		for name, kind := range inChat {
			h.addsForm(one.id, store.Form{ID: one.mark + "-" + name, Name: name, EmailTo: "team@" + one.mark + ".example", WebhookURL: "http://hook.example/" + one.mark, WebhookFormat: kind})
		}
		h.in(one.id, func(s *store.Store) {
			f, err := s.GetForm(one.mark + "-f")
			if err == nil {
				f.EmailTo, f.WebhookURL, f.WebhookFormat = "team@"+one.mark+".example", "http://hook.example/"+one.mark, "slack"
				err = s.UpdateForm(f)
			}
			if err != nil {
				t.Fatal(err)
			}
		})
		emails[one.mark] = 2 // of the letter that each owes since before
	}
	// sentTo is what went out to those who have to do with one. People on both waitlists have one
	// address: what they get says itself whose it is.
	sentTo := func(mark string) (all []postbox.Mail) {
		for _, m := range box.Got() {
			if strings.Contains(fmt.Sprint(m.To), "@"+mark+".example") || strings.Contains(m.Raw, "Subject: News "+mark) {
				all = append(all, m)
			}
		}
		return all
	}
	inChats, missing := map[string]int{}, false
	for n, step := range theDayOf {
		if missing {
			break // what went out says why
		}
		for i, one := range sides {
			step.do(h, one, 100*n+50*i)
			emails[one.mark] += step.emails
			inChats[one.mark] += step.chats
		}
		h.settled()
		for _, one := range sides {
			if err := support.Until(fmt.Sprintf("after %s, %d emails and %d chat messages of %s", step.what, emails[one.mark], inChats[one.mark], one.mark), func() (bool, string, error) {
				e, c := len(sentTo(one.mark)), len(chats(one.mark))
				return e >= emails[one.mark] && c >= inChats[one.mark], fmt.Sprintf("%d and %d", e, c), nil
			}); err != nil {
				t.Error(err)
				missing = true
				break
			}
		}
	}
	h.settled()
	if all := len(box.Got()); all != emails["zz-acme"]+emails["zz-box"] {
		t.Errorf("ORG-AC9 %d emails went out in all, want %v", all, emails)
	}
	for _, one := range sides {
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
		linked := 0
		for _, m := range sentTo(one.mark) {
			e := m.Open(t)
			links := e.Page.Links()
			linked += strings.Count(fmt.Sprint(links), rootOf(one.id)+"/admin")
			is(fmt.Sprintf("the email %q to %v", e.Subject, m.To), fmt.Sprint(m.From, m.To, m.Raw, e.Subject, e.Text, e.Page.Text()), links)
		}
		if linked == 0 {
			t.Errorf("no email of %s leads to a page of it, so this tests no link", one.mark)
		}
		for _, text := range chats(one.mark) {
			plain := strings.ReplaceAll(text, `\`, "") // Discord is sent "zz\\-acme"
			is("a chat message", plain, someLink.FindAllString(plain, -1))
		}
		if n := len(chats(one.mark)); n != inChats[one.mark] {
			t.Errorf("ORG-AC9 the chat of %s was told %d times, want %d", one.mark, n, inChats[one.mark])
		}
	}
	if len(told) != 2 {
		t.Errorf("chats at %d addresses were told, want two", len(told))
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// How a message goes all the way (T46 of phase 4; ACT-AC48, ACT-AC50): from a ready-made form on another
// site through every kind of step to the freebie. An install and the hosted service have the same world
// outside. On an install wholeWay makes both. On the service:
//
//	o := newBeyond(t)
//	h := theService(t, func(d *hostedDeps) { d.guard = o.Guard(); d.sendsTo(o.box) … })
//	h.twentyOf(h.acme, "f1", h.ada, o.Twenty, func(c *crm) { o.everything(c, "f1", list, priceList) })
//
// There theOwner has to have said yes (support.HadBefore), the list is made with h.addsWaitlist, and the
// plan has to have Twenty, the freebie and emails.

// theOwner is whom a message is told to by email.
const theOwner = "sales@boxworks.example"

// theWholeWay is each way that somebody's message goes out, in the order of the lines on its page. "email"
// is the one to theOwner, "waitlist" the confirmation, and "freebie" the email with it.
var theWholeWay = []string{"email", "slack", "discord", "webhook", "waitlist", "twenty", "freebie"}

// beyond is all that a message reaches beyond the program: a Twenty, two chats, a webhook and a mail server.
type beyond struct {
	*twentytest.Twenty
	t   *testing.T
	box *postbox.Box

	mu   sync.Mutex
	at   map[string]string // the address of each but the mail server
	says map[string]int    // the status that one answers instead of taking it
	met  map[string]func(text string)
	came map[string][]string // what the chats and the webhook took

	// near is called as something is about to be taken by one of them, and once it was, before they say so.
	// With true they say nothing: whoever sent it is gone.
	near   func(who string, taken bool) (gone bool)
	isNear sync.WaitGroup // its calls that are not over
}

// newBeyond is a world in a network of the test's own, over https alone, as the service reaches it. Its mail
// server knows nobody whose address begins with "nobody".
func newBeyond(t *testing.T) *beyond {
	t.Helper()
	o := &beyond{Twenty: twentyForTheService(t), t: t, at: map[string]string{"twenty": twentyOverHTTPS}, says: map[string]int{}, met: map[string]func(string){}, came: map[string][]string{}}
	for i, who := range []string{"slack", "discord", "webhook"} {
		name, number := who+".example.com", fmt.Sprintf("93.184.215.%d", 20+i)
		o.Net.Name(name, number)
		o.Net.ServeWith(certOfTwenty, number+":443", o.takes(who))
		o.at[who] = "https://" + name + "/zz-" + who
	}
	o.Before = func(twentytest.Request) http.HandlerFunc {
		if status := o.answer("twenty", ""); status > 0 {
			return twentytest.Page(status, "text/plain", "zz-not-now")
		}
		if o.isGone("twenty", false) {
			return twentytest.Lost
		}
		return nil
	}
	o.After = func(twentytest.Request) http.HandlerFunc {
		if o.isGone("twenty", true) {
			return twentytest.Lost
		}
		return nil
	}
	o.box = postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		switch status := o.answer("mail", m.Raw); {
		case status > 0:
			return fmt.Sprint(status, " not now")
		case strings.HasPrefix(m.To[0], "nobody"):
			return "550 no such person"
		case o.isGone("mail", false):
			return "421 not taken"
		case o.isGone("mail", true):
			return "hold"
		}
		return ""
	}})
	return o
}

// onThisComputer has the same world stand at ports of this computer, for a program that runs by itself.
func (o *beyond) onThisComputer() *beyond {
	o.t.Helper()
	for who := range o.at {
		h := o.takes(who)
		if who == "twenty" {
			h = o.Handler().ServeHTTP
		}
		srv := httptest.NewServer(h)
		o.t.Cleanup(srv.Close)
		o.at[who] = srv.URL
		if who != "twenty" {
			o.at[who] += "/zz-" + who
		}
	}
	return o
}

func (o *beyond) takes(who string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if status := o.answer(who, ""); status > 0 {
			w.WriteHeader(status)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return // it was cut off, so nothing is taken
		}
		if o.isGone(who, false) {
			twentytest.Lost(w, r)
		}
		o.mu.Lock()
		o.came[who] = append(o.came[who], string(body))
		o.mu.Unlock()
		if o.isGone(who, true) {
			twentytest.Lost(w, r)
		}
	}
}

// got is what one of them took until now.
func (o *beyond) got(who string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.came[who])
}

func (o *beyond) isGone(who string, taken bool) bool {
	o.mu.Lock()
	near := o.near
	if near != nil {
		o.isNear.Add(1)
		defer o.isNear.Done()
	}
	o.mu.Unlock()
	return near != nil && near(who, taken)
}

// meets has something done each time that one of them is asked, before it answers. Of an email it gets the
// text. nil ends that.
func (o *beyond) meets(who string, do func(text string)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.met[who] = do
}

func (o *beyond) answer(who, text string) int {
	o.mu.Lock()
	do := o.met[who]
	o.mu.Unlock()
	if do != nil {
		do(text)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.says[who]
}

// answers has one of them ("slack", "discord", "webhook", "twenty", or "mail" for every email) answer this
// status and take nothing, until it is 0 again. 404, and 550 by mail, no later try will change.
func (o *beyond) answers(who string, status int) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.says[who] = status
}

// answersAll has each of them take everything again.
func (o *beyond) answersAll() {
	o.mu.Lock()
	defer o.mu.Unlock()
	clear(o.says)
}

// nears sets near, which each of them asks from then on. nil ends that, and waits for the calls that are not over.
func (o *beyond) nears(near func(who string, taken bool) (gone bool)) {
	o.mu.Lock()
	o.near = near
	o.mu.Unlock()
	if near == nil {
		o.isNear.Wait()
	}
}

// ---- what a form does ----

// everything connects Twenty, and gives a form every kind of step but a page of its owner's, in the order
// of theWholeWay, and a file to give. The waitlist is there, and sends a confirmation.
func (o *beyond) everything(c *crm, form, list string, file []byte) {
	o.t.Helper()
	ofSteps(o.t, c.s, form, "email "+theOwner, "slack "+o.at["slack"], "discord "+o.at["discord"], "webhook "+o.at["webhook"], "waitlist "+list)
	if _, there, err := c.s.Connection(store.StepTwenty); err != nil {
		o.t.Fatal(err)
	} else if !there {
		c.connects(c.Key)
	}
	c.savesPeople(form)
	givesFile(o.t, c.s, form, "Price list 2027.pdf", file)
}

// confirmsWith is a waitlist that sends a confirmation.
func confirmsWith(id, name string) store.Waitlist {
	return store.Waitlist{ID: id, Name: name, ConfirmSubject: "You are in", ConfirmBody: "Hi {{name}}, you are number {{position}}."}
}

// wholeWay is an install with such a world, whose form f1, "Quote request", does everything. Nobody looks
// for what is due by itself: each step is tried once, as its message is let in. Without a mail server the
// steps are the same.
func wholeWay(t *testing.T, mails bool, file []byte, more ...func(*serverDeps)) (*beyond, *crm) {
	t.Helper()
	o, d := newBeyond(t), serverDeps{}
	d.cfg.RateBurst, d.cfg.RatePerMinute = 10000, 10000
	if mails {
		m := &mail.Mailer{Host: o.box.Host, Port: o.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: site}
		d.mailer, d.sendMailer = m, m
	}
	for _, change := range more {
		change(&d)
	}
	c := startCRM(t, o.Twenty, routerWith, d)
	c.address, c.box = o.at["twenty"], o.box
	if err := c.s.CreateWaitlist(confirmsWith("w1", "Workshop places")); err != nil {
		t.Fatal(err)
	}
	o.everything(c, "f1", "w1", file)
	return o, c
}

// ---- a message ----

// fillsInThere opens a ready-made form in a frame on another site, as the nth visitor, each from a computer
// of their own, and sends it. It gives where they land.
func fillsInThere(t *testing.T, r http.Handler, n int, form string, typed url.Values) (*visitor, answer) {
	t.Helper()
	v := newVisitor(t, from{fmt.Sprintf("2001:db8:46::%x", n+1), r})
	_, sent := readyForm(t, v, form)
	maps.Copy(sent, typed)
	return v, v.lands(must(t, v.sends("/f/"+url.PathEscape(form), chrome, urlencoded, sent.Encode()), http.StatusFound))
}

// ---- what came of it ----

// reached is what came out of the messages of one address, by way: the text that each took. A part of
// another address counts for it too, so a test gives its people addresses that are no part of each other's.
func (o *beyond) reached(address string) map[string][]string {
	o.t.Helper()
	out := map[string][]string{}
	o.mu.Lock()
	for who, all := range o.came {
		for _, body := range all {
			if text := o.read(who, body); strings.Contains(text, address) {
				out[who] = append(out[who], text)
			}
		}
	}
	o.mu.Unlock()
	for _, m := range o.box.Got() {
		e, way := m.Open(o.t), "waitlist"
		switch {
		case len(m.To) != 1:
			o.t.Errorf("an email goes to %q, want one address", m.To)
			continue
		case m.To[0] == theOwner && strings.Contains(e.Text, address):
			way = "email"
		case m.To[0] != address:
			continue
		case strings.Contains(e.Text, "/thanks/"):
			way = "freebie"
		}
		out[way] = append(out[way], e.Text)
	}
	of := map[string]bool{}
	for _, one := range o.Live(twentytest.People) {
		of[one.ID()] = one.Text("emails.primaryEmail") == address
	}
	for _, link := range o.Live(twentytest.NoteTargets) {
		for _, note := range o.Live(twentytest.Notes) {
			if of[link.Text("targetPersonId")] && link.Text("noteId") == note.ID() {
				out["twenty"] = append(out["twenty"], o.NoteText(note))
			}
		}
	}
	return out
}

// read is every text in what one of them was sent, as it shows it: Slack has signs of HTML written out, and
// Discord a backslash before each that it would read.
func (o *beyond) read(who, body string) string {
	o.t.Helper()
	var sent any
	if err := json.Unmarshal([]byte(body), &sent); err != nil {
		o.t.Errorf("what %s was sent is no JSON: %v in %.300q", who, err, body)
	}
	var texts []string
	var walk func(any)
	walk = func(one any) {
		switch one := one.(type) {
		case string:
			texts = append(texts, one)
		case []any:
			for _, each := range one {
				walk(each)
			}
		case map[string]any:
			for _, name := range slices.Sorted(maps.Keys(one)) {
				texts = append(texts, name)
				walk(one[name])
			}
		}
	}
	walk(sent)
	text := strings.Join(texts, "\n")
	switch who {
	case "slack":
		return html.UnescapeString(text)
	case "discord":
		return strings.ReplaceAll(text, `\`, "")
	}
	return text
}

// has fails unless what somebody wrote came out once by each of these ways, and by no other.
func (o *beyond) has(item, address string, ways ...string) {
	o.t.Helper()
	got := o.reached(address)
	for _, way := range theWholeWay {
		want := 0
		if slices.Contains(ways, way) {
			want = 1
		}
		if len(got[way]) != want {
			o.t.Errorf("%s of %s there are %d by %q, want %d: %.300q", item, address, len(got[way]), way, want, got[way])
		}
	}
}

// saysTheWay fails unless the page of a message has a line for each of theWholeWay, in its order: done, and
// with nothing to press. but has what is said instead by the ways that are not done, as a pattern.
func saysTheWay(t *testing.T, item string, h happened, but map[string]string) {
	t.Helper()
	for n, way := range theWholeWay {
		one := h.lineOf(t, item, n+1, len(theWholeWay))
		if says, not := but[way]; not {
			if one.done || !regexp.MustCompile(says).MatchString(one.words) {
				t.Errorf("%s the line of %s reads %q (done: %v), want %s of one that is not done", item, way, one.words, one.done, says)
			}
		} else if !one.done || one.again != nil {
			t.Errorf("%s the line of %s reads %q (done: %v, a button: %v), want one that is done", item, way, one.words, one.done, one.again != nil)
		}
	}
}

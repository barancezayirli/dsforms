package main

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/webhook"
)

// What happens after a submit, as its pages show it (T34 of phase 4; drawn in planning/design/
// batch-3, form.actions and form.action). A test follows the links and presses the buttons by
// their words, as a browser without scripts does.
//
//	/admin/forms/{form}/after                 the list
//	/admin/forms/{form}/after/new             which kind to add
//	/admin/forms/{form}/after/new/{kind}      the page of a new one
//	/admin/forms/{form}/after/{step}          the page of one that is there
//	/admin/forms/{form}/after/{step}/on       its switch
//	/admin/forms/{form}/after/{step}/move     its place
//	/admin/forms/{form}/after/{step}/remove   asks first

const (
	saveAction  = "Save action"
	sendATest   = "Send a test"
	seeOurPage  = "See our page"
	addAction   = "Add an action"
	landsOurs   = "Our thank-you page"
	landsOwn    = "A page of your own"
	goneAction  = "This action is no longer there"
	waitsInbox  = "Nothing else yet. The message waits in the inbox."
	cameThrough = "The test arrived."
	notArrived  = "The test did not arrive."
	eachAsJSON  = "We send each message there as JSON."
	startHTTPS  = "Start the address with https://"
)

// anAction is a kind of step as the pages name it.
type anAction struct {
	kind  store.StepKind
	pick  string // on the page where one is picked, and over its own page
	hint  string
	field string
	good  string // what can be typed there
	tried bool   // it has a test
}

// theKinds are those of this version, in the order in which they are drawn. A waitlist is chosen,
// by its id: a test that chooses one makes it (hasPlaces). One whose page has no field to type
// into or to choose from has none here.
var theKinds = []anAction{
	{store.StepEmail, "Send an email", "to you or a colleague", "To", "sales@example.com", true},
	{store.StepTwenty, "Save in Twenty", "the person, as a contact", "", "", true},
	{store.StepSlack, "Post to Slack", "in a channel", "Webhook address", "https://hooks.slack.example/services/T0/zzslack1", true},
	{store.StepDiscord, "Post to Discord", "in a channel", "Webhook address", "https://discord.example/api/webhooks/1/zzdisco2", true},
	{store.StepWaitlist, "Add to a waitlist", "one of yours", "Waitlist", "zz-places", false},
	{store.StepWebhook, "Send to a webhook", "as JSON, to any address", "Address", "https://crm.example/in?key=zzcrm3&a=1", true},
	{store.StepPage, "Show a page", "where the visitor lands", "Address", "https://shop.example/thanks?a=1&b=2", false},
}

// typedKinds are those of theKinds whose target is typed: the others have pages of their own
// (twenty_fields_test.go).
func typedKinds() []anAction {
	return slices.DeleteFunc(slices.Clone(theKinds), func(k anAction) bool { return k.field == "" })
}

func kindNamed(kind store.StepKind) anAction {
	return theKinds[slices.IndexFunc(theKinds, func(k anAction) bool { return k.kind == kind })]
}

// goOut are the kinds that send a message away and have a test, and toAddresses those of them that
// send it to the address of a chat or a webhook.
func goOut() []anAction {
	return slices.DeleteFunc(typedKinds(), func(k anAction) bool { return !k.tried })
}

func toAddresses() []anAction {
	return slices.DeleteFunc(goOut(), func(k anAction) bool { return k.kind == store.StepEmail })
}

// hasPlaces makes the waitlist that the step of theKinds chooses.
func hasPlaces(t *testing.T, s *store.Store) {
	t.Helper()
	aWaitlist(t, s, kindNamed(store.StepWaitlist).good, "Workshop places", 0)
}

// onList is a step as the list shows it.
type onList struct {
	at          string // the address of its page
	title, says string
	tags        []string
	on, off     bool // as its switch says; neither where it has none
	part        answer
}

var (
	aStep     = regexp.MustCompile(`<li[^>]*\bclass="step( off)?"`)
	firstLine = regexp.MustCompile(`<li[^>]*\bclass="step start"`)
)

// listOf is the steps that a list shows, from top to bottom.
func listOf(a answer) (all []onList) {
	inside := func(row answer, open string) string {
		one, _ := block(row, open, regexp.MustCompile(open))
		return bare(one.words)
	}
	for _, at := range aStep.FindAllStringIndex(a.body, -1) {
		row, _ := block(piece(a, "", a.body[at[0]:]), "a step", aStep)
		one := onList{part: row, title: inside(row, `<strong\b`), says: inside(row, `<small\b`)}
		for _, tag := range regexp.MustCompile(`<span class="tag\b`).FindAllStringIndex(row.body, -1) {
			one.tags = append(one.tags, inside(piece(row, "", row.body[tag[0]:]), `<span class="tag\b`))
		}
		for _, el := range row.elements {
			if el.name == "a" && one.at == "" {
				one.at = el.attr("href")
			}
			if el.attr("role") == "switch" {
				one.on, one.off = el.attr("aria-checked") == "true", el.attr("aria-checked") == "false"
			}
		}
		all = append(all, one)
	}
	return all
}

// flow is a form's list in words: each step by its kind, "-" before one that is off.
func flow(t *testing.T, s *store.Store, form string) string {
	t.Helper()
	all, err := s.Steps(form)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i, one := range all {
		if one.Place != i+1 {
			t.Errorf("ACT-AC4 step %d of %s has the place %d", i+1, form, one.Place)
		}
		off := "-"
		if one.On {
			off = ""
		}
		out = append(out, off+string(one.Kind)+" "+one.Target)
	}
	return strings.Join(out, ", ")
}

// ofSteps gives a form these steps, from top to bottom, as flow says them.
func ofSteps(t *testing.T, s *store.Store, form string, list ...string) (ids []string) {
	t.Helper()
	for _, one := range list {
		kind, target, _ := strings.Cut(one, " ")
		kind, off := strings.CutPrefix(kind, "-")
		made, err := s.AddStep(store.Step{FormID: form, Kind: store.StepKind(kind), On: !off, Target: target})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, made.ID)
	}
	return ids
}

// theList opens the list of a form.
func (v *visitor) theList(form string) answer {
	v.t.Helper()
	return plainly(v.at("/forms/" + form + "/after"))
}

// stepAt is the nth step of a list, from 1.
func (v *visitor) stepAt(page answer, n int) onList {
	v.t.Helper()
	all := listOf(page)
	if len(all) < n {
		v.t.Fatalf("%s shows %d steps, and not %d: %.600s", page.path, len(all), n, page.reads())
	}
	return all[n-1]
}

// opensStep opens the page of the nth step of a form, by its link in the list.
func (v *visitor) opensStep(form string, n int) answer {
	v.t.Helper()
	return plainly(must(v.t, v.get(v.stepAt(v.theList(form), n).at), http.StatusOK))
}

// adds opens the page of a new step of a kind, by the links that lead there.
func (v *visitor) adds(form string, kind anAction) answer {
	v.t.Helper()
	pick := plainly(must(v.t, v.get(v.theList(form).link(v.t, addAction)), http.StatusOK))
	all := hrefs(mainOf(pick), kind.pick)
	if len(all) != 1 {
		v.t.Fatalf("%s leads to %q at %q, want one page: %.600s", pick.path, kind.pick, all, pick.reads())
	}
	return plainly(must(v.t, v.get(all[0]), http.StatusOK))
}

// presses presses the button of a step whose name begins with these words, as the page showed it.
func (v *visitor) presses(page answer, row onList, words string) answer {
	v.t.Helper()
	for _, name := range buttonsOf(row.part) {
		if strings.HasPrefix(name, words) {
			at := page
			if row.part.buttonOf(name) != nil {
				at = row.part
			}
			return v.press(at, name, nil)
		}
	}
	v.t.Fatalf("the step %q of %s has no button %q, but %q", row.title, page.path, words, buttonsOf(row.part))
	return answer{}
}

// turns presses the switch of a step, as the page showed it.
func (v *visitor) turns(page answer, row onList) answer {
	v.t.Helper()
	for _, at := range buttonsAt(row.part) {
		one := piece(row.part, "a button", row.part.body[at[0]:at[1]])
		if one.elements[0].attr("role") == "switch" {
			return v.presses(page, row, buttonsOf(one)[0])
		}
	}
	v.t.Fatalf("the step %q of %s has no switch: %.600q", row.title, page.path, row.part.body)
	return answer{}
}

// removesStep presses "Remove" on the page of a step, and yes on the page that asks.
func (v *visitor) removesStep(page answer) answer {
	v.t.Helper()
	asks := mainOf(plainly(must(v.t, v.press(page, "Remove", nil), http.StatusOK)))
	yes := buttonsOf(asks)
	if len(yes) != 1 {
		v.t.Fatalf("ACT-R3 the page before a step is removed has the buttons %q, want the one that says yes: %.600s", yes, asks.reads())
	}
	return v.press(asks, yes[0], nil)
}

// chooses is what a page sends once a choice is picked and the rest is typed.
func (v *visitor) chooses(page answer, button, choice string, what typing) (path string, form url.Values) {
	v.t.Helper()
	path, form = v.fills(page, button, what)
	for _, l := range strings.Split(page.body, "<label")[1:] {
		l, _, _ = strings.Cut("<label"+l, "</label")
		els, says := readHTML(l + "</label>")
		for _, el := range els {
			if el.attr("type") == "radio" && strings.HasPrefix(says, choice) {
				form.Set(el.attr("name"), el.attr("value"))
				return path, form
			}
		}
	}
	v.t.Fatalf("%s has no choice %q: %.600s", page.path, choice, page.reads())
	return "", nil
}

// stands is what a field of a page holds, by its label, and whether it is marked as wrong.
func stands(t *testing.T, page answer, label string) (value string, wrong bool) {
	t.Helper()
	page = plainly(page)
	f := page.buttonOf(saveAction)
	if f == nil || f.fields[label] == "" {
		t.Fatalf("%s (%d) has no field %q to save: %.600s", page.path, page.status, label, page.reads())
	}
	for i, el := range page.elements {
		if el.attr("name") != f.fields[label] {
			continue
		}
		switch el.name {
		case "input":
			return el.attr("value"), el.attr("aria-invalid") == "true"
		case "select":
			value, _ = chosenIn(page.elements[i+1:])
			return value, el.attr("aria-invalid") == "true"
		}
	}
	t.Fatalf("%s has no field %q", page.path, label)
	return "", false
}

// reasonAt is what stands under the field that is marked as wrong, "" where none is.
func reasonAt(page answer) string {
	for _, el := range page.elements {
		if el.attr("aria-invalid") != "true" {
			continue
		}
		_, at, found := strings.Cut(page.body, ` id="`+el.attr("aria-describedby")+`"`)
		if _, at, _ = strings.Cut(at, ">"); found && el.attr("aria-describedby") != "" {
			at, _, _ = strings.Cut(at, "</span")
			_, words := readHTML(at)
			return strings.TrimSpace(words)
		}
	}
	return ""
}

// aServer is a server that notes what it is sent.
type aServer struct {
	mu  sync.Mutex
	all []string // each address, and what was sent there
}

func (s *aServer) takes(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.all = append(s.all, r.URL.RequestURI()+" "+string(body))
}

// got is all of it since the last time.
func (s *aServer) got() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	all := s.all
	s.all = nil
	return all
}

// aChat is an install that can reach one server, which takes everything, and the address of it.
func aChat(t *testing.T) (v *visitor, s *store.Store, server *aServer, at string) {
	t.Helper()
	return aChatOf(t, untilTheEnd(t))
}

// noRounds is the work of a program in which nobody looks for runs that wait, so that a test has
// them for itself.
func noRounds() *underway.Work {
	w := new(underway.Work)
	w.Stop()
	return w
}

// aChatOf is aChat with its own work in the background.
func aChatOf(t *testing.T, work *underway.Work) (v *visitor, s *store.Store, server *aServer, at string) {
	t.Helper()
	server = new(aServer)
	net := newMemoryNetwork(t)
	at = net.serve(server.takes)
	sender := webhook.NewSender()
	sender.Client.Transport = net.transport()
	r, s := routerWith(t, serverDeps{webhook: sender, work: work})
	return admin(t, r), s, server, at
}

// ranAs has a message come, and one step of it end like this: "works", "fails", or "waits" where
// it failed and is tried again. The messages of one form come a minute after another.
func ranAs(t *testing.T, s *store.Store, form, message, step, how string, ended time.Time) {
	t.Helper()
	if _, err := s.TakeSubmission(store.Submission{ID: message, FormID: form, RawData: `{"name":"Ada"}`, CreatedAt: ended.Add(-time.Second)}, store.NoLimit()); err != nil {
		t.Fatal(err)
	}
	endsAs(t, s, message, step, how, ended)
}

// endsAs has the run of a step of a message end.
func endsAs(t *testing.T, s *store.Store, message, step, how string, ended time.Time) {
	t.Helper()
	all, err := s.Runs(message)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(all, func(r store.Run) bool { return r.StepID == step })
	if at < 0 {
		t.Fatalf("%s has no run of %s: %+v", message, step, all)
	}
	id := all[at].ID
	if _, _, mine, err := s.ClaimRun(id, ended); err != nil || !mine {
		t.Fatalf("the run of %s can't be begun: %v", message, err)
	}
	switch how {
	case "works":
		err = s.RunDone(id, "Sent", ended)
	case "fails":
		err = s.RunFailed(id, "", "It did not answer", ended, time.Time{})
	case "waits":
		err = s.RunFailed(id, "", "It did not answer", ended, ended.Add(time.Hour))
	default:
		err = fmt.Errorf("a run ends as %q", how)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// showsNoPart fails where a text has an address, or the part of one that is secret.
func showsNoPart(t *testing.T, item, where, text string, secret ...string) {
	t.Helper()
	for _, one := range secret {
		for _, as := range []string{one, url.QueryEscape(one)} {
			if strings.Contains(text, as) {
				t.Errorf("%s %s has %q", item, where, as)
				break
			}
		}
	}
}

// colleagueOf is a second program at the file of a store: another person who saves something just
// then, also between two queries that are watched.
func colleagueOf(t *testing.T, s *store.Store) *store.Store {
	t.Helper()
	other, err := store.Open(value(t, s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	other.DB().SetMaxOpenConns(1) // open before the queries are watched, so theirs are not among them
	if err := other.DB().PingContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	return other
}

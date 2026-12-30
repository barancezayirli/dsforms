package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/leadsto"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// One set of rules for setting up a form (T48 of phase 5; TAG-R13, TAG-R5): everything is typed on
// its page and asked of internal/setup, which an agent's tools ask too. Both say the same sentence
// at the same field, or the page saves what the package gives. So a rule that only a page has is
// found by the first text here that it refuses; one for a text that nobody thought of is found by
// setup_guard_test.go. The service is in hosted_setup_rules_test.go.
//
// The fields of the section Fields have one set of rules since phase 4 (fields.Check, which the
// store asks), and a file is chosen by a person alone.

// setsUp is somebody who sets up forms on the pages of an install or of an organization, and the
// rules that go with it. "f1" is a form of theirs without steps, which each case leaves as it was.
type setsUp struct {
	t     *testing.T
	v     *visitor
	in    func(do func(s *store.Store))
	rules setup.Rules
}

// aSetup is that of an install, where a waitlist "w1" is too.
func aSetup(t *testing.T) *setsUp {
	t.Helper()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aWaitlist(t, s, "w1", "Spring", 0)
	return &setsUp{t, admin(t, r), func(do func(*store.Store)) { do(s) }, setup.Rules{}}
}

// markedAt are the reasons that a page gives, by the name of the field that each stands under.
func markedAt(a answer) map[string]string {
	all := map[string]string{}
	for _, el := range a.elements {
		if el.attr("aria-invalid") == "true" {
			one := a
			one.elements = []element{el}
			all[el.attr("name")] = reasonAt(one)
		}
	}
	return all
}

// agree fails unless a page refused what the rules refuse, with the same sentence at the same field,
// or saved what they take. A field that the page has no more says it in a notice.
func (w *setsUp) agree(where string, a answer, wrong []setup.Mistake) (saved bool) {
	w.t.Helper()
	saved = a.status == http.StatusFound
	if !saved && a.status != http.StatusOK {
		w.t.Errorf("TAG-R13 %s: the page answers %d", where, a.status)
		return false
	}
	marked := markedAt(a)
	if saved != (len(wrong) == 0) {
		w.t.Errorf("TAG-R13 %s: the page saves it: %v (at its fields %q, in notices %q), and the rules say %q", where, saved, marked, notices(a), wrong)
		return saved
	}
	for _, one := range wrong {
		onPage := slices.ContainsFunc(a.elements, func(el element) bool { return el.attr("name") == one.Field && one.Field != "" })
		if onPage && marked[one.Field] != one.Text || !onPage && !strings.Contains(plainly(a).words, one.Text) {
			w.t.Errorf("TAG-R13 %s: the page says %q and %q, and the rules %q at %q", where, marked, notices(a), one.Text, one.Field)
		}
		delete(marked, one.Field)
	}
	if len(marked) > 0 {
		w.t.Errorf("TAG-R13 %s: the page alone marks %q", where, marked)
	}
	return saved
}

// theRulesSay fails unless these are the mistakes, "field: sentence", in the order of the page.
func theRulesSay(t *testing.T, where string, wrong []setup.Mistake, want ...string) {
	t.Helper()
	var got []string
	for _, one := range wrong {
		got = append(got, one.Field+": "+one.Text)
	}
	if !slices.Equal(got, want) {
		t.Errorf("TAG-R13 %s: the rules say %q, want %q", where, got, want)
	}
}

// newForm makes a form of what is typed, and takes it away again.
func (w *setsUp) newForm(where string, typed store.Form) []setup.Mistake {
	w.t.Helper()
	is, wrong := w.rules.Form(typed)
	a := w.v.post(w.v.root+"/admin/forms/new", url.Values{"name": {typed.Name}, "email_to": {typed.EmailTo}, "redirect": {typed.Redirect},
		"webhook_url": {typed.WebhookURL}, "webhook_format": {typed.WebhookFormat}})
	if !w.agree(where, a, wrong) {
		return wrong
	}
	id := madeID(a)
	w.in(func(s *store.Store) {
		f, err := s.GetForm(id)
		if err != nil {
			w.t.Fatalf("TAG-R13 %s: the form %q: %v", where, id, err)
		}
		if got, want := []string{f.Name, f.EmailTo, f.Redirect, f.WebhookURL, f.WebhookFormat}, []string{is.Name, is.EmailTo, is.Redirect, is.WebhookURL, is.WebhookFormat}; !slices.Equal(got, want) {
			w.t.Errorf("TAG-R13 %s: the page stores %q, and the rules give %q", where, got, want)
		}
		if err := s.DeleteForm(id); err != nil {
			w.t.Fatal(err)
		}
	})
	return wrong
}

// basics saves the name and the notify address of f1, which has no address before and after.
func (w *setsUp) basics(where, name, address string) []setup.Mistake {
	w.t.Helper()
	kept := func() (name string, err error) {
		w.in(func(s *store.Store) {
			var f store.Form
			f, err = s.GetForm("f1")
			name = f.Name
		})
		return name, err
	}
	is, wrong, err := w.rules.Basics(store.Form{Name: name, EmailTo: address}, kept, func() (string, error) { return "", nil })
	if err != nil {
		w.t.Errorf("TAG-R13 %s: %v", where, err)
	}
	at := w.v.root + "/admin/forms/f1/edit"
	form := filled(w.t, must(w.t, w.v.get(at), http.StatusOK), at)
	form.Set("name", name)
	form.Set("email_to", address)
	saved := w.agree(where, w.v.post(at, form), wrong)
	w.in(func(s *store.Store) {
		f, err := s.GetForm("f1")
		if err != nil {
			w.t.Fatal(err)
		}
		if saved && (f.Name != is.Name || f.EmailTo != is.EmailTo) {
			w.t.Errorf("TAG-R13 %s: the page stores %q and %q, and the rules give %q and %q", where, f.Name, f.EmailTo, is.Name, is.EmailTo)
		}
		w.noSteps(s)
	})
	return wrong
}

func (w *setsUp) noSteps(s *store.Store) {
	w.t.Helper()
	if _, err := s.DB().Exec("DELETE FROM steps WHERE form_id = 'f1'"); err != nil {
		w.t.Fatal(err)
	}
}

// step saves a new step of f1, and takes it away again.
func (w *setsUp) step(where string, kind store.StepKind, typed string) []setup.Mistake {
	w.t.Helper()
	is, wrong := w.rules.Step(setup.Step{Kind: kind, Target: typed, Among: []string{"w1"}})
	a := w.v.post(w.v.root+"/admin/forms/f1/after/new/"+string(kind), url.Values{"target": {typed}, "show": {"own"}})
	saved := w.agree(where, a, wrong)
	w.in(func(s *store.Store) {
		if got := flow(w.t, s, "f1"); saved && got != string(kind)+" "+is || !saved && got != "" {
			w.t.Errorf("TAG-R13 %s: the page stores %q, and the rules give %q", where, got, is)
		}
		w.noSteps(s)
	})
	return wrong
}

// link has f1 give a link, with a good email.
func (w *setsUp) link(where, link, name string) []setup.Mistake {
	w.t.Helper()
	to, called, wrong := w.rules.Link(link, name)
	w.gives(where, url.Values{"link": {link}, "link_name": {name}, "subject": {"Yours"}, "text": {"Here"}}, wrong, store.Freebie{Link: to, Name: called, Subject: "Yours", Text: "Here"})
	return wrong
}

// letter has it give a good link with this email.
func (w *setsUp) letter(where, subject, text string) []setup.Mistake {
	w.t.Helper()
	line, body, wrong := setup.Letter(subject, text)
	const link = "https://boxworks.example/guide"
	w.gives(where, url.Values{"link": {link}, "link_name": {""}, "subject": {subject}, "text": {text}}, wrong, store.Freebie{Link: link, Subject: line, Text: body})
	return wrong
}

func (w *setsUp) gives(where string, typed url.Values, wrong []setup.Mistake, want store.Freebie) {
	w.t.Helper()
	typed.Set("give", "link")
	saved := w.agree(where, w.v.post(w.v.root+itsFreebie, typed), wrong)
	w.in(func(s *store.Store) {
		f, err := s.Freebie("f1")
		if (err == nil) != saved {
			w.t.Errorf("TAG-R13 %s: the page says that it saved: %v, and there is a freebie: %v", where, saved, err)
		}
		if !saved || err != nil {
			return
		}
		if f.Link != want.Link || f.Name != want.Name || f.Subject != want.Subject || f.Text != want.Text {
			w.t.Errorf("TAG-R13 %s: the page stores %q, %q, %q, %q, and the rules give %q, %q, %q, %q", where, f.Link, f.Name, f.Subject, f.Text, want.Link, want.Name, want.Subject, want.Text)
		}
		if err := s.RemoveFreebie("f1"); err != nil {
			w.t.Fatal(err)
		}
	})
}

// ready saves the words of the ready-made form of f1.
func (w *setsUp) ready(where, title, button, thanks, colours string) []setup.Mistake {
	w.t.Helper()
	is, wrong := setup.Ready(store.Form{ReadyTitle: title, ReadyButton: button, ReadyThanks: thanks, ReadyColours: colours})
	if w.agree(where, w.v.post(w.v.root+"/admin/forms/f1/ready", readyWords(title, button, thanks, colours)), wrong) {
		w.in(func(s *store.Store) {
			f, err := s.GetForm("f1")
			if err != nil {
				w.t.Fatal(err)
			}
			if f.ReadyTitle != is.ReadyTitle || f.ReadyButton != is.ReadyButton || f.ReadyThanks != is.ReadyThanks || is.ReadyColours != "" && f.ReadyColours != is.ReadyColours {
				w.t.Errorf("TAG-R13 %s: the page stores %q, %q, %q, %q, and the rules give %+v", where, f.ReadyTitle, f.ReadyButton, f.ReadyThanks, f.ReadyColours, is)
			}
		})
	}
	return wrong
}

const (
	noRedirect   = "Redirect must be a full http(s) URL or a path starting with /."
	noChat       = "Webhook URL must use http or https."
	noEmailTyped = "Type an email address."
	noPageTyped  = "Type the address of your page."
	notAPage     = "Type a full address that starts with https://, or a path that starts with /."
	typeAddress  = "Type the address."
	notAServer   = "This is not a web address. It starts with https:// and names a server."
	notALink     = "That isn't a full web address. Start it with https:// or http://."
	tooLongThat  = "That is too long."
	atMost200    = "At most 200 characters."
	isInside     = "This address is inside a private network, so it can't be used."
)

// refusals types each thing that a page refuses, and fails unless both say exactly this.
func (w *setsUp) refusals() {
	t := w.t
	t.Helper()
	a200, a2000 := strings.Repeat("ü", 200), "https://boxworks.example/"+strings.Repeat("a", 2000-len("https://boxworks.example/"))
	form := func(what string, f store.Form, want ...string) {
		t.Helper()
		theRulesSay(t, "a new form, "+what, w.newForm("a new form, "+what, f), want...)
	}
	form("no name", store.Form{}, "name: "+noNameOfAForm)
	form("a name of blanks", store.Form{Name: "\t\u00a0\u3000"}, "name: "+noNameOfAForm)
	form("an address that is none", store.Form{Name: "A", EmailTo: "sales"}, "email_to: "+isNoAddress)
	form("two addresses", store.Form{Name: "A", EmailTo: "a@x.example, b@x.example"}, "email_to: "+oneAddress)
	form("a page that is none", store.Form{Name: "A", Redirect: "shop.example/thanks"}, "redirect: "+noRedirect)
	form("a chat that is none", store.Form{Name: "A", WebhookURL: "ftp://hooks.example/x"}, "webhook_url: "+noChat)
	form("a chat without a computer", store.Form{Name: "A", WebhookURL: "https://"}, "webhook_url: "+noChat)
	form("everything", store.Form{EmailTo: "sales", Redirect: "javascript:alert(1)", WebhookURL: "hooks.example"},
		"name: "+noNameOfAForm, "email_to: "+isNoAddress, "redirect: "+noRedirect, "webhook_url: "+noChat)
	form("nothing but a name", store.Form{Name: "A"})

	basics := func(what, name, address string, want ...string) {
		t.Helper()
		theRulesSay(t, "Basics, "+what, w.basics("Basics, "+what, name, address), want...)
	}
	basics("no name", " ", "", "name: "+noNameOfAForm)
	basics("both", "", "a@x.example;b@x.example", "name: "+noNameOfAForm, "email_to: "+oneAddress)
	basics("an address that is none", "Contact", "@x.example", "email_to: "+isNoAddress)
	basics("a good one", "Contact", " Ada <ada@x.example> ")

	step := func(what string, kind store.StepKind, typed string, want ...string) {
		t.Helper()
		where := fmt.Sprintf("%s, %s", kind, what)
		theRulesSay(t, where, w.step(where, kind, typed), want...)
	}
	step("nothing", store.StepEmail, " ", "target: "+noEmailTyped)
	step("none", store.StepEmail, "sales", "target: "+isNoAddress)
	step("two", store.StepEmail, "a@x.example,b@x.example", "target: "+oneAddress)
	step("nothing", store.StepPage, " ", "target: "+noPageTyped)
	step("none", store.StepPage, "shop.example/thanks", "target: "+notAPage)
	step("nothing", store.StepWaitlist, "", "target: Choose a waitlist.")
	step("one that is not there", store.StepWaitlist, "zz", "target: Choose a waitlist.")
	step("one", store.StepWaitlist, "w1")
	for _, kind := range []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook} {
		step("nothing", kind, "\t", "target: "+typeAddress)
		step("no scheme", kind, "hooks.example/x", "target: "+startHTTPS)
		step("another scheme", kind, "ftp://hooks.example/x", "target: "+notAServer)
		step("a path", kind, "/x", "target: "+notAServer)
		step("no server", kind, "https://", "target: "+notAServer)
	}

	link := func(what, to, name string, want ...string) {
		t.Helper()
		theRulesSay(t, "a link, "+what, w.link("a link, "+what, to, name), want...)
	}
	link("none", "", "", "link: "+notALink)
	link("a script", "javascript:alert(1)", "", "link: "+notALink)
	link("with a password", "https://ada:pw@boxworks.example/", "", "link: "+notALink)
	link("as long as may be", a2000, a200)
	link("longer, and its name", a2000+"a", a200+"a", "link: "+tooLongThat, "link_name: That name is too long.")
	for _, sign := range []string{"\n", "\r\n", "\t", "\x00", "\x1b", "\u0085", "\u2028", "\u202e", "\u2066"} {
		link(fmt.Sprintf("with %+q in its name", sign), "https://boxworks.example/", "The box"+sign+"guide", "link_name: A name has no line breaks and no hidden signs.")
	}
	link("with blanks and breaks around its name", "https://boxworks.example/", " \r\nDer Größe nach 👩‍🔧\n")
	letter := func(what, subject, text string, want ...string) {
		t.Helper()
		theRulesSay(t, "an email, "+what, w.letter("an email, "+what, subject, text), want...)
	}
	letter("nothing", "", " \n", "subject: Write a subject.", "text: Write the text of the email.")
	letter("signs that nobody sees", "\u200b", "\u200b \u2060", "subject: Write a subject.", "text: Write the text of the email.")
	letter("as long as may be", a200, strings.Repeat("ü", 10_000))
	letter("longer", a200+"a", strings.Repeat("ü", 10_001), "subject: "+tooLongThat, "text: "+tooLongThat)

	ready := func(what, title, button, thanks, colours string, want ...string) {
		t.Helper()
		theRulesSay(t, "the ready-made form, "+what, w.ready("the ready-made form, "+what, title, button, thanks, colours), want...)
	}
	ready("as long as may be", " "+a200+" ", a200, a200, colourDark)
	ready("longer", a200+"a", a200+"a", a200+"a", colourLight, "title: "+atMost200, "button: "+atMost200, "thanks: "+atMost200)
	ready("one of them", "Ask us", a200+"a", "", colourLight, "button: "+atMost200)
	ready("a colour that there is none of", "Ask us", "", "", `zz"><b>`)
}

// anythingTyped are texts that people and programs type into the field of an address, right and
// wrong, from every list that the tests of the pages have.
func anythingTyped() []string {
	all := map[string]bool{}
	for _, one := range wrongAddresses {
		all[one.typed] = true
	}
	for _, list := range []map[string]string{wrongPages, severalAddresses, noAddress, ofTheirOwn, insideAddresses} {
		for _, one := range list {
			all[one] = true
		}
	}
	for _, one := range wrongForms {
		all[one.value] = true
	}
	for _, one := range slices.Concat(leadsto.Elsewhere, leadsto.Unplain, []string{
		"ada@x.example", " Ada <ADA@X.Example> ", "ada@x.example.", "ada+b@x.example", "mailto:ada@x.example", "ada@xn--gre-6ka8i.example", "ada@größe.example", strings.Repeat("a", 255) + "@x.example",
		"https://shop.example", "https://shop.example/thanks?a=1&b=<2>#c", " http://shop.example:8080/ ", "HTTPS://Shop.Example/A", "https://größe.example/ü", "https://shop.example/%zz", "https://shop.example./x",
		"https://ada:pw@shop.example/", "https://ada@shop.example/", "https://box works.example/", "https://shop.example:99999/", "https://shop.example:/", "https:shop.example", "https:/shop.example", `https:\\shop.example`,
		"https://93.184.215.14/x", "/", "/thanks", "/thanks?a=1#b", "/ü", "//", "#top", "?a", ".", "../admin", "/a/../b", "\u200bhttps://shop.example/", "https://shop.example/\u202egnp", "\uFEFF/thanks", "w1", "0", "null", "🙂",
		"https://shop.example/" + strings.Repeat("a", 3000), "/" + strings.Repeat("a", 3000), strings.Repeat("z", 201), "a\x00b", "https://shop.example/\x00", "https://shop.example/\x7f", "\xff\xfe",
	}) {
		all[one] = true
	}
	return slices.Sorted(maps.Keys(all))
}

// everythingTyped types each of those into each field, and fails where the page and the rules differ.
// The words of a form, which nothing is called by, are the same rules on the service: refusals has them.
func (w *setsUp) everythingTyped() {
	for _, typed := range anythingTyped() {
		in := func(field string) string { return fmt.Sprintf("%s, %.80q", field, typed) }
		w.newForm(in("the address of a new form"), store.Form{Name: "A", EmailTo: typed})
		w.newForm(in("the page of a new form"), store.Form{Name: "A", Redirect: typed})
		w.newForm(in("the chat of a new form"), store.Form{Name: "A", WebhookURL: typed, WebhookFormat: "slack"})
		w.basics(in("Basics"), typed, typed)
		for _, kind := range typedKinds() {
			w.step(in("a step, "+string(kind.kind)), kind.kind, typed)
		}
		w.link(in("the link"), typed, "")
		if w.rules.Hosted {
			continue
		}
		w.newForm(in("the name of a new form"), store.Form{Name: typed})
		w.link(in("the name of the link"), "https://boxworks.example/", typed)
		w.letter(in("the email"), typed, typed)
		w.ready(in("the ready-made form"), typed, typed, typed, typed)
	}
}

// TestEveryRefusalOfThePagesIsOneOfTheRules, on an install.
func TestEveryRefusalOfThePagesIsOneOfTheRules(t *testing.T) { // TAG-R13
	t.Parallel()
	aSetup(t).refusals()
}

// TestAPageRefusesNothingThatTheRulesTake, whatever is typed, nor takes what they refuse.
func TestAPageRefusesNothingThatTheRulesTake(t *testing.T) { // TAG-R13, TAG-R5 (a rule that a page alone has)
	t.Parallel()
	aSetup(t).everythingTyped()
}

// TestAStepThatIsThereIsChangedByTheSameRules, and a waitlist that is gone has a sentence of its own.
func TestAStepThatIsThereIsChangedByTheSameRules(t *testing.T) { // TAG-R13, ACT-AC8
	t.Parallel()
	w := aSetup(t)
	w.in(func(s *store.Store) {
		aForm(t, s, "f2", "Quote request")
		aWaitlist(t, s, "w9", "Autumn", 0)
		ofSteps(t, s, "f2", "email old@x.example", "webhook https://hooks.example/x", "waitlist w9", "page /thanks")
		if err := s.DeleteWaitlist("w9"); err != nil {
			t.Fatal(err)
		}
		steps, err := s.Steps("f2")
		if err != nil {
			t.Fatal(err)
		}
		before := flow(t, s, "f2")
		for i, typed := range []string{"sales", "ftp://hooks.example/x", "", "shop.example"} {
			_, wrong := w.rules.Step(setup.Step{Kind: steps[i].Kind, Target: typed, Stored: steps[i], Among: []string{"w1"}})
			a := w.v.post("/admin/forms/f2/after/"+steps[i].ID, url.Values{"target": {typed}, "show": {"own"}})
			w.agree("a step that is there, "+string(steps[i].Kind), a, wrong)
			theRulesSay(t, "a step that is there, "+string(steps[i].Kind), wrong,
				"target: "+[]string{isNoAddress, notAServer, "This waitlist is gone. Choose another", notAPage}[i])
		}
		if now := flow(t, s, "f2"); now != before {
			t.Errorf("TAG-R13 after what was refused the steps are %q, were %q", now, before)
		}
	})
}

// TestWhatTheListHasNoRoomForIsSaidInOneWay: a form with ten steps, and a second page.
func TestWhatTheListHasNoRoomForIsSaidInOneWay(t *testing.T) { // TAG-R13, ACT-AC4
	t.Parallel()
	w := aSetup(t)
	w.in(func(s *store.Store) {
		ofSteps(t, s, "f1", "page /thanks")
		twice := w.v.post("/admin/forms/f1/after/new/page", url.Values{"target": {"/other"}, "show": {"own"}})
		notice(t, twice, "Already in the list. A form shows one page.")
		notice(t, twice, setup.StepRefused(store.StepPage, store.ErrStepTwice))
		for i := range store.MaxSteps - 1 {
			ofSteps(t, s, "f1", fmt.Sprint("webhook https://hooks.example/", i))
		}
		before := flow(t, s, "f1")
		full := w.v.post("/admin/forms/f1/after/new/slack", url.Values{"target": {"https://hooks.example/x"}})
		notice(t, full, "This form has 10 actions, and can have no more. Remove one to add another.")
		notice(t, full, setup.StepRefused(store.StepSlack, store.ErrStepsFull))
		at := "/admin/forms/f1/edit"
		form := filled(t, must(t, w.v.get(at), http.StatusOK), at)
		form.Set("email_to", "ada@x.example")
		wrong := setup.AddressRefused(store.ErrStepsFull)
		theRulesSay(t, "an address where there is no room", wrong, "email_to: This form has 10 actions. Remove one to add an address.")
		w.agree("an address where there is no room", w.v.post(at, form), wrong)
		if now := flow(t, s, "f1"); now != before {
			t.Errorf("TAG-R13 what there is no room for changed the steps to %q, were %q", now, before)
		}
	})
}

// TestWhatGoesWhereInTwentyIsRefusedInOneWay: the rows of the page, asked of the rules with the
// places that the page offers.
func TestWhatGoesWhereInTwentyIsRefusedInOneWay(t *testing.T) { // TAG-R13, ACT-R9
	t.Parallel()
	c := newCRM(t)
	c.AddField(twentytest.Field{Name: "budget", Label: "Budget <b>", Type: "TEXT"})
	c.accepts("f1", "name", "one", "two")
	c.connects(c.Key)
	page := c.v.adds("f1", kindNamed(store.StepTwenty))
	rows := rowsOn(t, page)
	var places []setup.Place
	for i, value := range rows[0].to.sends {
		one := setup.Place{Name: value, To: value, Label: rows[0].to.of[i]}
		if own, is := strings.CutPrefix(value, "field:"); is {
			one.To, one.Type = own, "TEXT" // each that is asked for here is one
		}
		places = append(places, one)
	}
	const twice = " is chosen twice. Only Name and Note can take two fields."
	for _, tt := range []struct {
		pairs []string
		last  string // sent as the place of the last row in place of its own
		says  string
	}{
		{[]string{"nothing"}, "", "Choose a field for Name or Email."},
		{[]string{"nothing", "one to Note"}, "", "Choose a field for Name or Email."},
		{[]string{"nothing", "name to Name", "one to Email", "two to Email"}, "", "Email" + twice},
		{[]string{"nothing", "name to Name", "one to Company", "two to Company"}, "", "Company" + twice},
		{[]string{"nothing", "name to Name", "one to Budget <b>", "two to Budget <b>"}, "", "Budget <b>" + twice},
		{[]string{"nothing", "name to Name"}, "field:zz", "Choose a place from the list."},
		{[]string{"nothing", "name to Name", "one to Name", "two to Budget <b>"}, "", ""},
	} {
		where := fmt.Sprintf("what goes where, %q %s", tt.pairs, tt.last)
		path, form := c.maps(page, saveOf(page), tt.pairs...)
		if at := rows[len(rows)-1].to.name; tt.last != "" {
			form[at][len(form[at])-1] = tt.last
		}
		sent, seen := []setup.Row{}, map[string]int{}
		next := func(name string) string {
			seen[name]++
			return form[name][seen[name]-1]
		}
		for _, row := range rows {
			sent = append(sent, setup.Row{From: next(row.from.name), Place: next(row.to.name)})
		}
		all, wrong := setup.Map(sent, rows[0].from.sends, places)
		a := plainly(c.v.lands(c.v.post(path, form)))
		is, err := c.s.Steps("f1")
		if err != nil {
			t.Fatal(err)
		}
		if tt.says == "" {
			theRulesSay(t, where, wrong)
			if len(is) != 1 || is[0].Fields != store.MapTo(all) {
				t.Errorf("TAG-R13 %s: the page stores %+v, and the rules give %+v", where, is, all)
			}
			continue
		}
		if len(wrong) != 1 || wrong[0].Text != tt.says {
			t.Errorf("TAG-R13 %s: the rules say %q, want %q", where, wrong, tt.says)
		}
		if len(is) != 0 || !strings.Contains(mainOf(a).words, tt.says) {
			t.Errorf("TAG-R13 %s: the page stores %+v and says %q %q, want %q", where, is, notices(a), reasonAt(a), tt.says)
		}
		// Of a place that was chosen twice both rows are marked, and the rules name it.
		for _, row := range rowsOn(t, a) {
			value := row.to.sends[slices.Index(row.to.of, row.to.chosen)]
			if len(wrong) == 1 && row.to.wrong != (wrong[0].Field != "" && value == wrong[0].Field) {
				t.Errorf("TAG-R13 %s: the row to %q is marked as wrong: %v, and the rules say it of %q", where, row.to.chosen, row.to.wrong, wrong[0].Field)
			}
		}
	}
}

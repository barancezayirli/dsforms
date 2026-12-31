package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// The steps of a form on the hosted service (T34 of phase 4; after-a-submit.md R3, R5, AC3, AC10,
// design E14, E16 and E17 of the organizations). The driver is in form_steps_driver_test.go.

// notHere is what is said of a step that is none of this form's, whichever way it is asked for.
func notHere(a answer) bool {
	return a.status == http.StatusNotFound || strings.Contains(plainly(a).reads(), goneAction)
}

// stepWays are all that can be asked of a step by its address.
func stepWays(root, form, step string) map[string]func(v *visitor) answer {
	at := root + "/admin/forms/" + form + "/after/" + step
	typed := url.Values{"target": {"https://zz-typed.example/x"}, "show": {"own"}}
	sends := func(path string, with url.Values) func(v *visitor) answer {
		return func(v *visitor) answer { return v.post(at+path, merged(typed, with)) }
	}
	return map[string]func(v *visitor) answer{
		"opened":       func(v *visitor) answer { return v.get(at) },
		"saved":        sends("", nil),
		"tested":       sends("", url.Values{"do": {"test"}}),
		"switched off": sends("/on", url.Values{"on": {"false"}}),
		"turned on":    sends("/turn-on", nil),
		"moved down":   sends("/move", url.Values{"do": {"down"}}),
		"moved up":     sends("/move", url.Values{"do": {"up"}}),
		"removed":      sends("/remove", nil),
		"asked again":  sends("/send-link", nil),
	}
}

// TestAMemberSeesNoStep, by its address or by what is sent there; an owner and an admin read the
// whole address.
func TestAMemberSeesNoStep(t *testing.T) { // ACT-R5, ACT-AC10, ORG §5a
	t.Parallel()
	h, box, said := goesOut(t, 100)
	const secret = "http://hook.example/zz-secret/9f3k?key=zz-key"
	var ids []string
	h.in(h.acme, func(s *store.Store) {
		ids = ofSteps(t, s, "f1", "webhook "+secret, "email zz-second@people.example", "page https://shop.example/thanks")
	})
	steps := func() (is string) { h.in(h.acme, func(s *store.Store) { is = flow(t, s, "f1") }); return is }
	before := steps()
	hidden := []string{"hook.example", "9f3k", "zz-secret", "zz-key", "one@people.example", "zz-second", "shop.example"}
	root := rootOf(h.acme)
	h.everyRole(func(role roles.Role, v *visitor) {
		if role != roles.Member {
			page := v.at("/forms/f1/after/" + ids[0])
			if got, _ := stands(t, page, "Address"); got != secret {
				t.Errorf("ACT-R5 an %s sees %q as the address, want all of it", role, got)
			}
			return
		}
		asked := map[string]func(v *visitor) answer{
			"the list": func(v *visitor) answer { return v.get(root + "/admin/forms/f1/after") }, "the kinds": func(v *visitor) answer { return v.get(root + "/admin/forms/f1/after/new") },
			"a new step": func(v *visitor) answer { return v.get(root + "/admin/forms/f1/after/new/webhook") },
			"a new step, saved": func(v *visitor) answer {
				return v.post(root+"/admin/forms/f1/after/new/webhook", url.Values{"target": {"https://zz-typed.example/x"}})
			},
			"a new step, tested": func(v *visitor) answer {
				return v.post(root+"/admin/forms/f1/after/new/webhook", url.Values{"target": {"http://hook.example/x"}, "do": {"test"}})
			},
		}
		maps.Copy(asked, stepWays(root, "f1", ids[0]))
		for what, ask := range asked {
			a := ask(v)
			method := "POST"
			if !a.posted {
				method = "GET"
			}
			if is := isRefusal(v, method, a); is != "" {
				t.Errorf("ACT-R5 a member has a step %s: %s", what, is)
			}
			for _, page := range []answer{a, v.lands(a)} {
				showsNoPart(t, "ACT-AC10", "what a member is answered, "+what, page.body+fmt.Sprint(page.header), hidden...)
			}
			if now := steps(); now != before {
				t.Fatalf("ACT-R5 a member has a step %s: %q, was %q", what, now, before)
			}
		}
	})
	h.settled()
	if n := len(newLetters(box)); n != 0 || said() != "" {
		t.Errorf("ACT-R5 a member's tests send %d emails and %q", n, said())
	}
}

// TestAStepOfAnotherIsNotThere: of another form, and of another organization, by the form of ours.
func TestAStepOfAnotherIsNotThere(t *testing.T) { // ACT-R5
	t.Parallel()
	h, _, said := goesOut(t, 100)
	var other, theirs []string
	h.addsForm(h.acme, store.Form{ID: "f2", Name: "Another"})
	h.addsForm(h.box, store.Form{ID: "f3", Name: "Theirs"})
	h.in(h.acme, func(s *store.Store) {
		other = ofSteps(t, s, "f2", "webhook http://hook.example/zz-other", "email zz-other@people.example")
	})
	h.in(h.box, func(s *store.Store) {
		theirs = ofSteps(t, s, "f3", "webhook http://hook.example/zz-theirs", "email zz-theirs@people.example")
	})
	all := func() string {
		out := ""
		h.in(h.acme, func(s *store.Store) { out = flow(t, s, "f1") + " / " + flow(t, s, "f2") })
		h.in(h.box, func(s *store.Store) { out += " / " + flow(t, s, "f3") })
		return out
	}
	before, ada := all(), h.as(h.ada, h.acme)
	if got, _ := stands(t, must(t, stepWays(ada.root, "f2", other[0])["opened"](ada), http.StatusOK), "Address"); got != "http://hook.example/zz-other" {
		t.Errorf("ACT-R5 by the form it is of the step shows %q", got)
	}
	for what, id := range map[string]string{"another form's": other[0], "another organization's": theirs[0], "one that never was": "6ba917b8-1828-449e-8281-f4d4d387b7f7", "no id": "%2e%2e", "a quote": "'"} {
		for how, ask := range stepWays(ada.root, "f1", id) {
			a := ask(ada)
			page := ada.lands(a)
			if !notHere(a) && !notHere(page) {
				t.Errorf("ACT-R5 %s step is %s: %d, and the page says %.300q; want that it is not there", what, how, page.status, mainOf(page).words)
			}
			showsNoPart(t, "ACT-R5", what+" step, "+how, a.body+page.body, "zz-other", "zz-theirs", "hook.example/")
			if now := all(); now != before {
				t.Fatalf("ACT-R5 %s step is %s: %q, was %q", what, how, now, before)
			}
		}
	}
	for how, ask := range stepWays(ada.root, "f3", theirs[0]) { // nor by the form it is of
		if a := ask(ada); a.status != http.StatusNotFound || all() != before {
			t.Errorf("ACT-R5 a step of a form of another organization is %s: %d", how, a.status)
		}
	}
	h.settled()
	if said() != "" {
		t.Errorf("ACT-R5 this is sent: %q", said())
	}
}

// insideAddresses are refused at the field on hosted, however a number is written, and taken by an
// install. None of them is looked up.
var insideAddresses = map[string]string{
	"a private number": "http://10.0.0.5/zz", "this computer": "https://127.0.0.1/zz", "this computer, by name": "http://localhost:8080/zz", "one number": "http://2130706433/zz",
	"in hex": "http://0x7f.0.0.1/zz", "short": "http://127.1/zz", "of the sixth version": "http://[::1]/zz", "the fourth in the sixth": "http://[::ffff:10.0.0.5]/zz",
	"a name of one word": "http://printer/zz", "of a network inside": "http://crm.internal/zz", "of a network at home": "http://nas.local/zz", "with a dot at its end": "http://localhost./zz",
	"the metadata of a cloud": "http://169.254.169.254/zz",
}

// TestAnAddressInsideIsRefusedAtItsField on the service: saved, tested, and on the page of a new form.
func TestAnAddressInsideIsRefusedAtItsField(t *testing.T) { // ACT-AC3, ACT-AC49, E14
	t.Parallel()
	h, _, said := goesOut(t, 100)
	h.addsForm(h.acme, store.Form{ID: "f2", Name: "Another"})
	ada := h.as(h.ada, h.acme)
	steps := func(form string) (is string) {
		h.in(h.acme, func(s *store.Store) { is = flow(t, s, form) })
		return is
	}
	forms := func() (n string) {
		h.in(h.acme, func(s *store.Store) { n = value(t, s.DB(), "SELECT count(*) FROM forms") })
		return n
	}
	before, made := steps("f1"), forms()
	why := map[string]bool{}
	for _, kind := range toAddresses() {
		open := ada.adds("f2", kind)
		for what, inside := range insideAddresses {
			for _, button := range []string{saveAction, sendATest} {
				a := ada.press(open, button, typing{kind.field: inside})
				saysWhatIsWrong(t, string(kind.kind)+", "+button+", "+what, a, kind.field, inside, "")
				why[reasonAt(a)] = true
			}
		}
	}
	there := ada.opensStep("f1", 2)
	saysWhatIsWrong(t, "a step that is there", ada.press(there, saveAction, typing{"Webhook address": "http://10.0.0.5/zz"}), "Webhook address", "http://10.0.0.5/zz", "")
	if len(why) != 1 { // two sentences would tell what stands where
		t.Errorf("ORG-R17 the addresses inside are refused with %d sentences: %q", len(why), slices.Collect(maps.Keys(why)))
	}
	a := ada.post(ada.root+"/admin/forms/new", url.Values{"name": {"zz-new"}, "webhook_url": {"http://10.0.0.5/zz"}, "webhook_format": {"slack"}})
	if a.status != http.StatusOK || reasonAt(a) == "" {
		t.Errorf("ACT-AC49 a new form with an address inside is answered %d, to %q, with the reason %q", a.status, a.to, reasonAt(a))
	}
	if steps("f1") != before || steps("f2") != "" || forms() != made || said() != "" {
		t.Errorf("ACT-AC3 saved is %q and %q, and sent %q", steps("f1"), steps("f2"), said())
	}

	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Contact")
	for what, inside := range map[string]string{"this computer": "http://127.0.0.1:5678/zz", "a name inside": "http://n8n.internal/zz", "a name of one word": "http://printer/zz"} {
		v.lands(v.press(v.adds("f1", kindNamed(store.StepWebhook)), saveAction, typing{"Address": inside}))
		if got := flow(t, s, "f1"); !strings.HasSuffix(got, "webhook "+inside) {
			t.Errorf("ORG-AC29 an install does not take %s, %q: %q", what, inside, got)
		}
	}
}

// TestATestEmailGoesOnlyWhereSomebodySaidYes, and counts as an email of the plan.
func TestATestEmailGoesOnlyWhereSomebodySaidYes(t *testing.T) { // ACT-R3, ORG-AC36, PAY-R17, E16, E17
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	mail := kindNamed(store.StepEmail)
	tests := func(address string) (n int) {
		for _, m := range w.letters(address) {
			if strings.Contains(m.Open(t).Text, testWords) {
				n++
			}
		}
		return n
	}
	tries := func(address string) answer {
		t.Helper()
		a := plainly(ada.lands(ada.press(ada.adds(form, mail), sendATest, typing{"To": address})))
		if got, _ := stands(t, a, "To"); got != address {
			t.Errorf("ACT-R3 after the test in the field stands %q, want %q", got, address)
		}
		w.settled()
		return a
	}
	w.settled()
	has, err := w.main.EmailsUsed(w.acme) // the emails that asked for a yes
	if err != nil {
		t.Fatal(err)
	}
	if says := notices(tries(w.ada.Username)); tests(w.ada.Username) != 1 || says == "" || strings.Contains(says, notArrived) {
		t.Errorf("ACT-R3 a test to somebody of the organization: %d went, and the page says %q", tests(w.ada.Username), says)
	}
	w.emailsUsed("ACT-R3 after a test email", has+1)
	if a := tries(stranger); tests(stranger) != 0 || notices(a) == "" || strings.Contains(notices(a), cameThrough) {
		t.Errorf("ORG-AC36 a test to somebody who said nothing: %d went, and the page says %q", tests(stranger), notices(a))
	}
	w.emailsUsed("PAY-R17 after a test that did not go", has+1)

	// Saved, the step asks them, as the address in Basics does.
	links := w.links()
	saved := plainly(ada.lands(ada.press(ada.adds(form, mail), saveAction, typing{"To": stranger})))
	if n := w.links() - links; n != 1 {
		t.Errorf("ORG-AC36 a step with the address of a stranger is saved, and %d links go to them: %q", n, notices(saved))
	}
	asSaid(t, "ORG-AC36", "the page of the step", ada.opensStep(form, 1).reads(), getsNone)
	w.message(form, "zz-before")
	if n := w.told("zz-before"); n != 0 {
		t.Errorf("ORG-AC36 %d emails went before the yes", n)
	}
	w.saysYes(w.link(stranger, 1))
	used, err := w.main.EmailsUsed(w.acme)
	if err != nil {
		t.Fatal(err)
	}
	if says := notices(plainly(ada.triesStep(form, 1))); tests(stranger) != 1 || strings.Contains(says, notArrived) {
		t.Errorf("ORG-AC36 a test after the yes: %d went, and the page says %q", tests(stranger), says)
	}
	w.emailsUsed("PAY-R17 after a test to them", used+1)
	w.message(form, "zz-after")
	if n := w.told("zz-after"); n != 1 {
		t.Errorf("ORG-AC36 %d emails went after the yes, want one", n)
	}

	w.allows(plan.Change{Emails: number(used + 2)}) // which are used up by now
	before := len(newLetters(w.mails))
	if says := notices(tries(w.ada.Username)); len(newLetters(w.mails)) != before || says == "" || strings.Contains(says, cameThrough) {
		t.Errorf("PAY-R17 with no email left in the plan a test says %q, and %d went", says, len(newLetters(w.mails))-before)
	}
}

// TestNoAddressOfAStepIsToldToWhoeverMayNot: steps of every kind, some failed. It is not parallel,
// since the log is one for the whole program.
func TestNoAddressOfAStepIsToldToWhoeverMayNot(t *testing.T) { // ACT-AC10, ACT-R5
	said := ownprocess.LogOf(t)
	h, _, _ := goesOut(t, 100, withAgents)
	var ids []string
	const secret = "/zz-secret-path/zz-9f3k?key=zz-key"
	targets := map[store.StepKind]string{store.StepSlack: "https://slack.example" + secret, store.StepDiscord: "https://discord.example" + secret, store.StepWebhook: "https://crm.example" + secret}
	hidden := []string{"zz-secret-path", "zz-9f3k", "zz-key", "slack.example", "discord.example", "crm.example"}
	h.addsForm(h.acme, store.Form{ID: "f9", Name: "Contact", EmailTo: "zz-first@people.example"})
	h.in(h.acme, func(s *store.Store) {
		ids = ofSteps(t, s, "f9", "slack "+targets[store.StepSlack], "discord "+targets[store.StepDiscord], "webhook "+targets[store.StepWebhook], "email zz-second@people.example", "page https://shop.example/thanks")
		for i, how := range []string{"fails", "works", "fails"} {
			ranAs(t, s, "f9", fmt.Sprint("m", i), ids[i], how, h.now().Add(time.Duration(i-10)*time.Minute))
		}
		for i := range 3 { // and what each run says of itself
			runs, err := s.Runs(fmt.Sprint("m", i))
			if err != nil {
				t.Fatal(err)
			}
			for _, one := range runs {
				showsNoPart(t, "ACT-AC10", "the sentence of a run", one.Said, hidden...)
			}
		}
	})
	mia, ada := h.as(h.mia, h.acme), h.as(h.ada, h.acme)
	pages, _ := eachPageOf(t, mia, func(string) bool { return true }, func(path, _ string, a answer) {
		showsNoPart(t, "ACT-AC10", "a member's page "+path, a.body, append(hidden, "zz-first", "zz-second")...)
	})
	if pages < 73 { // as many as there were in phase 6
		t.Errorf("ACT-AC10 a member has %d pages, so this looks at little", pages)
	}
	list := ada.theList("f9")
	if notices(list) == "" {
		t.Error("ACT-AC1 of steps that failed the list says nothing")
	}
	showsNoPart(t, "ACT-AC10", "the notice", notices(list), "zz-secret-path", "zz-key", "zz-9f3k")

	token := h.token(h.mia, h.acme)
	h.everyRole(func(role roles.Role, _ *visitor) {
		if role == roles.Owner {
			return
		}
		told := h.asks(token, "list_forms", nil)
		showsNoPart(t, "ACT-AC10", "the agent of a "+string(role), told, append(hidden, "zz-second")...)
		if !regexp.MustCompile(`webhook_set\\*":\s*true`).MatchString(told) {
			t.Errorf("ACT-AC10 the agent of a %s does not learn that a chat is set: %.600s", role, told)
		}
		if first := strings.Contains(told, "zz-first@people.example"); first != (role == roles.Admin) {
			t.Errorf("ACT-AC10 the agent of a %s is told the first address: %v", role, first)
		}
	})
	showsNoPart(t, "ACT-AC10", "the log", said.String(), append(hidden, "zz-first", "zz-second")...)
}

// TestTheExportedFileSaysSet of a webhook, Slack and Discord, and never where they are.
func TestTheExportedFileSaysSet(t *testing.T) { // ACT-AC10
	t.Parallel()
	h, _ := exports(t, nil)
	h.puts()
	h.hides()
	hidden := []string{"zz-secret-path", "slack.example", "discord.example", "crm.example"}
	for i, one := range []string{"slack https://slack.example/zz-secret-path", "discord https://discord.example/zz-secret-path", "webhook https://crm.example/zz-secret-path"} {
		id := fmt.Sprint("only-", i)
		h.addsForm(h.acme, store.Form{ID: id, Name: "zz-form-" + id})
		h.in(h.acme, func(s *store.Store) { ofSteps(t, s, id, "page /thanks", one) })
	}
	ada := h.as(h.ada, h.acme)
	all := inTheZip(t, ada.loads(ada.makesFile(nil)).body)
	showsNoPart(t, "ACT-AC10", "the exported file", all, hidden...)
	for i := range 3 {
		line := regexp.MustCompile(`(?m)^.*zz-form-only-` + fmt.Sprint(i) + `.*$`).FindString(all)
		if !strings.Contains(line, ",set,") {
			t.Errorf("ACT-AC10 the line of a form with a chat is %q, want that it says set", line)
		}
	}
}

// TestTheLinkOfASecondAddressIsSentAgain from the page of its step: to the address that is saved
// there, and within the limits of the button in Basics.
func TestTheLinkOfASecondAddressIsSentAgain(t *testing.T) { // ACT-R3, ORG-AC36, ORG-R20, E16
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form, basics := w.form(w.acme, "quotes"), w.form(w.acme, "basics")
	var ids []string
	w.in(w.acme, func(s *store.Store) {
		ids = ofSteps(t, s, form, "email "+w.ada.Username, "webhook http://hook.example/zz")
	})
	w.honest(func() answer {
		return ada.press(ada.adds(form, kindNamed(store.StepEmail)), saveAction, typing{"To": stranger})
	}, ada)
	if n := w.to(stranger); n != 1 {
		t.Fatalf("ORG-AC36 a step with the address of a stranger is saved, and %d links go there", n)
	}
	for n, own := range []int{1, 3} { // hers needs none
		if page := ada.opensStep(form, own); (page.buttonOf(sendAgain) != nil) != (n == 1) {
			t.Fatalf("ORG-AC36 the page of the email %d has the button %q: %v", n+1, sendAgain, n == 0)
		}
	}
	after := w.honest(func() answer { return ada.press(ada.opensStep(form, 3), sendAgain, nil) }, ada)
	if n := w.to(stranger); n != 2 || !strings.Contains(notices(after), claims+stranger) {
		t.Errorf("ORG-AC36 the link is sent again: %d went, and the page says %q", n-1, notices(after))
	}
	if got, _ := stands(t, after, "To"); got != stranger { // it is still the page of the step
		t.Errorf("ORG-AC36 the page after shows the address %q", got)
	}

	// Whatever is typed, only the saved address is asked; and none by the step of another kind, or form.
	path, sent := ada.fills(ada.opensStep(form, 3), sendAgain, nil)
	sent.Set("target", "zz-typed@lind.example")
	w.honest(func() answer { return ada.post(path, sent) }, ada)
	if typed, saved := w.to("zz-typed@lind.example"), w.to(stranger); typed != 0 || saved != 3 {
		t.Errorf("ORG-R20 with another address typed %d links go there, and %d to the saved one; want none, and one", typed, saved-2)
	}
	links := w.links()
	for what, at := range map[string]string{"of a webhook": form + "/after/" + ids[1], "by another form": basics + "/after/" + strings.TrimSuffix(path[strings.Index(path, "/after/")+7:], "/send-link")} {
		if a := ada.lands(ada.post(ada.root+"/admin/forms/"+at+"/send-link", nil)); a.status >= 500 || w.links() != links {
			t.Errorf("ACT-R5 the link of a step %s is asked for: %d, and %d go", what, a.status, w.links()-links)
		}
	}

	// The limit is that of the address, whichever page asks.
	says := ""
	for range 30 {
		if says = notices(w.honest(func() answer { return ada.press(ada.opensStep(form, 3), sendAgain, nil) }, ada)); !strings.Contains(says, claims) {
			break
		}
	}
	if !strings.Contains(says, noneNow) && !strings.Contains(says, tooMany) {
		t.Fatalf("ORG-R20 thirty links are asked for, and the page says %q", says)
	}
	w.namesOn(basics, stranger)
	if told := notices(w.asksAgain(ada, basics, sendAgain)); !strings.Contains(told, says) {
		t.Errorf("ORG-R20 once the step may ask no more, Basics says %q, want %q", told, says)
	}

	w.saysYes(w.link(stranger, w.to(stranger)))
	if page := ada.opensStep(form, 3); page.buttonOf(sendAgain) != nil || strings.Contains(page.reads(), getsNone) {
		t.Errorf("ORG-AC36 after the yes the page still asks: %.500s", page.reads())
	}
}

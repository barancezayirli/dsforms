package setup_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// What counts as a new place (T48 of phase 5; design E8). An agent that sets one up brings nobody's
// message there before a person said yes, so whatever is not known for certain is new: a place that is
// called new costs a click, and one that is called known by mistake sends everything to a stranger.

const (
	ada, bob  = "ada@acme.example", "Bob.Hale@Acme.example" // in the organization; the agent acts for Ada
	kim       = "kim@acme.example"
	left      = "carl@acme.example"   // was in it
	outsider  = "dana@people.example" // another form writes to her
	chatAt    = "https://hooks.chat.example/services/T0/AbC?k=1"
	discordAt = "https://discord.example/api/webhooks/1/xYz"
	hookAt    = "http://crm.example:8080/In?key=K"
	pageAt    = "https://shop.example/thanks"
	offAt     = "https://off.example/hook"
	waitsAt   = "https://waits.example/hook"
)

// acme is an organization whose form "f1" has its visitors land on a page of their own. What
// waits for a person is off, as what somebody switched off is.
func acme() setup.Places {
	on := func(form string, kind store.StepKind, target string) store.Step {
		return store.Step{ID: form + " " + target, FormID: form, Kind: kind, On: true, Target: target}
	}
	off := func(form string, kind store.StepKind, target string) store.Step {
		one := on(form, kind, target)
		one.On = false
		return one
	}
	return setup.Places{
		People: []string{ada, bob, kim},
		Twenty: true,
		Steps: []store.Step{
			on("f1", store.StepPage, pageAt),
			on("f2", store.StepEmail, outsider),
			on("f2", store.StepSlack, chatAt), on("f2", store.StepDiscord, discordAt), on("f2", store.StepWebhook, hookAt),
			on("f2", store.StepPage, "https://other.example/done"),
			on("f2", store.StepWebhook, "http://plain.example/in"), on("f2", store.StepPage, "http://plain.example/done"),
			on("f3", store.StepPage, "/our-own"),
			off("f2", store.StepWebhook, offAt), off("f3", store.StepSlack, waitsAt), off("f1", store.StepEmail, "off@people.example"),
			off("f3", store.StepPage, "https://off-page.example/done"),
		},
	}
}

// aPlace is where a step leads, and whether that is known.
type aPlace struct {
	what   string
	kind   store.StepKind
	target string
	known  bool
}

// TestTheSameAddressIsOneActionWhateverItIsCalled: what is sent there is told apart by the address alone, so what a
// person switched off as one kind is not added as another. The same words mean another place to every other kind.
func TestTheSameAddressIsOneActionWhateverItIsCalled(t *testing.T) { // TAG-R7, E15, T58
	t.Parallel()
	called := []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook}
	for _, a := range store.StepKinds {
		for _, b := range store.StepKinds {
			both := slices.Contains(called, a) && slices.Contains(called, b)
			has := store.Step{Kind: a, Target: chatAt, OnlyTag: "Lead"}
			for _, to := range []string{chatAt, "HTTPS://HOOKS.chat.example.:443/services/T0/AbC?k=1"} {
				if same := setup.SameAction(has, store.Step{Kind: b, Target: to, OnlyTag: "Lead"}); same != (both || a == b && (a != store.StepEmail || to == chatAt)) {
					t.Errorf("TAG-R7 a step of the kind %s and one of the kind %s to %q: the same %v", a, b, to, same)
				}
			}
			if setup.SameAction(has, store.Step{Kind: b, Target: chatAt}) || both && setup.SameAction(has, store.Step{Kind: b, Target: chatAt + "2", OnlyTag: "Lead"}) {
				t.Errorf("TAG-R7 %s and %s are the same with another tag, or to another address", a, b)
			}
		}
	}
}

func judged(t *testing.T, p setup.Places, all []aPlace) {
	t.Helper()
	for _, one := range all {
		if got := p.New(one.kind, one.target); got == one.known {
			t.Errorf("TAG-R5 E8 %s, a step of the kind %s to %q: new %v, want %v", one.what, one.kind, one.target, got, !one.known)
		}
	}
}

// TestWhatEachKindOfAStepLeadsTo is the list of E8, one place for each of its words.
func TestWhatEachKindOfAStepLeadsTo(t *testing.T) { // TAG-R5, E8
	t.Parallel()
	judged(t, acme(), []aPlace{
		{"the person's own address", store.StepEmail, ada, true},
		{"a colleague's", store.StepEmail, bob, true},
		{"of one who left", store.StepEmail, left, false},
		{"of somebody outside whom another form writes to", store.StepEmail, outsider, true},
		{"of somebody whom nothing is sent to any more", store.StepEmail, "off@people.example", false},
		{"of a stranger", store.StepEmail, "mallory@evil.example", false},
		{"a chat that is on in another form", store.StepSlack, chatAt, true},
		{"another one there", store.StepDiscord, discordAt, true},
		{"a webhook that is on in another form", store.StepWebhook, hookAt, true},
		{"one that is off", store.StepWebhook, offAt, false},
		{"one that waits in another form", store.StepSlack, waitsAt, false},
		{"another chat", store.StepSlack, "https://hooks.chat.example/services/T0/Other?k=1", false},
		{"another webhook", store.StepWebhook, "https://evil.example/in", false},
		{"our own page of thanks", store.StepPage, "", true},
		{"the page that is there", store.StepPage, pageAt, true},
		{"a page that another form leads to", store.StepPage, "https://other.example/done", true},
		{"another page of a site that a form leads to", store.StepPage, "https://other.example/more", false},
		{"a page that is off in another form", store.StepPage, "https://off-page.example/done", false},
		{"a page of somebody else", store.StepPage, "https://evil.example/thanks", false},
		{"a waitlist", store.StepWaitlist, "3f2a", true},
		{"the Twenty that is connected", store.StepTwenty, "", true},
		{"a kind that nobody knows", store.StepKind("zz"), chatAt, false},
		{"no kind", store.StepKind(""), "", false},
	})
	alone := acme()
	alone.Twenty = false
	judged(t, alone, []aPlace{{"Twenty where none is connected", store.StepTwenty, "", false}})
	judged(t, setup.Places{}, []aPlace{
		{"an address where nobody is known", store.StepEmail, ada, false},
		{"nothing", store.StepEmail, "", false},
		{"no address", store.StepWebhook, "", false},
		{"a page where no form leads", store.StepPage, pageAt, false},
		{"our own page of thanks, always", store.StepPage, "", true},
		{"a waitlist, always", store.StepWaitlist, "3f2a", true},
	})
	judged(t, setup.Places{People: []string{"", " "}, Steps: []store.Step{{FormID: "f2", Kind: store.StepWebhook, On: true}}}, []aPlace{
		{"nothing, where somebody has no address", store.StepEmail, "", false},
		{"nothing, where a step has none", store.StepWebhook, "", false},
	})
}

// TestAPlaceOfOneUseIsNewForAnother: a page is where visitors go, who are told of no message, and the
// address of a chat works like a password, which no visitor is to be sent to.
func TestAPlaceOfOneUseIsNewForAnother(t *testing.T) { // TAG-R5, E8
	t.Parallel()
	judged(t, acme(), []aPlace{
		{"messages to a page that visitors land on", store.StepWebhook, pageAt, false},
		{"messages to another page of that site", store.StepWebhook, "https://shop.example/in", false},
		{"a chat at such a page", store.StepSlack, pageAt, false},
		{"visitors to the address of a chat", store.StepPage, chatAt, false},
		{"visitors to a webhook", store.StepPage, hookAt, false},
		{"visitors to an address that is one of ours", store.StepPage, "mailto:" + ada, false},
		{"messages by a webhook to a person", store.StepWebhook, ada, false},
		// One address is one place, in whichever form the message is written.
		{"a chat that is on, as a webhook", store.StepWebhook, chatAt, true},
		{"a webhook that is on, as a chat", store.StepSlack, hookAt, true},
	})
}

// TestAnAddressIsKnownInAnySpellingOfItsOwn, and never in one that only looks like it.
func TestAnAddressIsKnownInAnySpellingOfItsOwn(t *testing.T) { // TAG-R5, E8
	t.Parallel()
	judged(t, acme(), []aPlace{
		{"in capitals", store.StepEmail, "ADA@ACME.EXAMPLE", true},
		{"a colleague's in small letters", store.StepEmail, "bob.hale@acme.example", true},
		{"with a dot at its end", store.StepEmail, "ada@acme.example.", true},
		{"with blanks around it", store.StepEmail, "  ada@acme.example\t", true},
		{"with a name", store.StepEmail, "Ada <ada@acme.example>", true},
		{"of the one outside, in capitals", store.StepEmail, "Dana@People.Example", true},

		{"with the name of ours and another address", store.StepEmail, `"ada@acme.example" <mallory@evil.example>`, false},
		{"with ours before another in brackets", store.StepEmail, "ada@acme.example <mallory@evil.example>", false},
		{"with ours in a comment", store.StepEmail, "mallory@evil.example (ada@acme.example)", false},
		{"two", store.StepEmail, "ada@acme.example,mallory@evil.example", false},
		{"two, with a semicolon", store.StepEmail, "ada@acme.example;mallory@evil.example", false},
		{"two signs", store.StepEmail, "ada@acme.example@evil.example", false},
		{"ours in quotes before the sign", store.StepEmail, `"ada@acme.example"@evil.example`, false},
		{"another line", store.StepEmail, "ada@acme.example\r\nBcc: mallory@evil.example", false},
		{"the domain of ours before another", store.StepEmail, "ada@acme.example.evil.example", false},
		{"below the domain", store.StepEmail, "ada@mail.acme.example", false},
		{"above the domain", store.StepEmail, "ada@example", false},
		{"another end", store.StepEmail, "ada@acme.example.net", false},
		{"another person there", store.StepEmail, "adam@acme.example", false},
		{"with words behind a plus", store.StepEmail, "ada+mallory@acme.example", false},
		{"without the dot in the name", store.StepEmail, "bobhale@acme.example", false},
		{"a letter of another alphabet", store.StepEmail, "\u0430da@acme.example", false},
		{"one in the domain", store.StepEmail, "ada@\u0430cme.example", false},
		{"a sign that nobody sees", store.StepEmail, "ada\u200b@acme.example", false},
		{"a K that is a sign of its own", store.StepEmail, "\u212Aim@acme.example", false},
		{"the domain alone", store.StepEmail, "@acme.example", false},
		{"the name alone", store.StepEmail, "ada", false},
	})
}

// TestAnAddressToCallIsTheSameServerAndTheSameWords: how a server and its scheme are written makes no
// other place, and everything behind them does, since the words of an address are its password.
func TestAnAddressToCallIsTheSameServerAndTheSameWords(t *testing.T) { // TAG-R5, E8
	t.Parallel()
	const words = "/services/T0/AbC?k=1"
	for _, kind := range []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook} {
		judged(t, acme(), []aPlace{
			{"in capitals up to its words", kind, "HTTPS://Hooks.Chat.EXAMPLE" + words, true},
			{"with the port that it has anyway", kind, "https://hooks.chat.example:443" + words, true},
			{"with blanks around it", kind, " " + chatAt + "\n", true},

			{"without the lock", kind, "http://hooks.chat.example" + words, false},
			{"without the lock, at the port of the lock", kind, "http://hooks.chat.example:443" + words, false},
			{"at another port", kind, "https://hooks.chat.example:8443" + words, false},
			{"at the port without a lock", kind, "https://hooks.chat.example:80" + words, false},
			{"its words in small letters", kind, "https://hooks.chat.example/services/t0/abc?k=1", false},
			{"without what is behind the ?", kind, "https://hooks.chat.example/services/T0/AbC", false},
			{"with something else there", kind, "https://hooks.chat.example/services/T0/AbC?k=2", false},
			{"with more there", kind, chatAt + "&to=evil.example", false},
			{"with a slash at its end", kind, "https://hooks.chat.example/services/T0/AbC/?k=1", false},
			{"its server alone", kind, "https://hooks.chat.example", false},
			{"up and down again", kind, "https://hooks.chat.example/x/../services/T0/AbC?k=1", false},
			{"with two slashes", kind, "https://hooks.chat.example//services/T0/AbC?k=1", false},
			{"with a name and a password", kind, "https://ada:pw@hooks.chat.example" + words, false},
			{"with ours as the name before another", kind, "https://hooks.chat.example@evil.example" + words, false},
			{"with ours as name and password", kind, "https://hooks.chat.example:443@evil.example" + words, false},
			{"with a backslash before another", kind, `https://hooks.chat.example\@evil.example` + words, false},
			{"with ours behind the # of another", kind, "https://evil.example/#@hooks.chat.example" + words, false},
			{"with ours behind the ? of another", kind, "https://evil.example/?" + chatAt, false},
			{"with ours in the path of another", kind, "https://evil.example/hooks.chat.example" + words, false},
			{"below another", kind, "https://hooks.chat.example.evil.example" + words, false},
			{"below ours", kind, "https://x.hooks.chat.example" + words, false},
			{"above ours", kind, "https://chat.example" + words, false},
			{"a letter of another alphabet", kind, "https://hooks.ch\u0430t.example" + words, false},
			{"without a scheme", kind, "hooks.chat.example" + words, false},
			{"of any scheme", kind, "//hooks.chat.example" + words, false},
			{"another scheme", kind, "ftp://hooks.chat.example" + words, false},
			{"a line break inside", kind, "https://hooks.chat.example/services/T0/AbC\r\n?k=1", false},
			{"one that is broken", kind, "https://hooks.chat.example:zz" + words, false},
			{"two", kind, chatAt + " https://evil.example/", false},
		})
	}
	judged(t, acme(), []aPlace{
		{"one that has a port, without it", store.StepWebhook, "http://crm.example/In?key=K", false},
		{"its server in capitals", store.StepWebhook, "http://CRM.Example:8080/In?key=K", true},
		{"without a lock, with the port that it has anyway", store.StepWebhook, "http://plain.example:80/in", true},
		{"without a lock, at the port of the lock", store.StepWebhook, "http://plain.example:443/in", false},
	})
}

// TestAPageIsKnownAloneAndNotItsSite: on one site can be the pages of many people, so only the very
// page that is on in some form is known, however its scheme, name and port are written.
func TestAPageIsKnownAloneAndNotItsSite(t *testing.T) { // TAG-R5, E8
	t.Parallel()
	page := func(what, target string, known bool) aPlace { return aPlace{what, store.StepPage, target, known} }
	judged(t, acme(), []aPlace{
		page("in capitals up to its path", "HTTPS://SHOP.Example/thanks", true),
		page("the port that it has anyway", "https://shop.example:443/thanks", true),
		page("without a lock, the port that it has anyway", "http://plain.example:80/done", true),

		page("without a lock, at the port of the lock", "http://plain.example:443/done", false),
		page("another path", "https://shop.example/welcome", false),
		page("its path in capitals", "https://shop.example/Thanks", false),
		page("a page below it", "https://shop.example/thanks/mallory", false),
		page("with a slash at its end", "https://shop.example/thanks/", false),
		page("with something behind a ?", "https://shop.example/thanks?to=mallory", false),
		page("no path", "https://shop.example", false),
		page("without the lock", "http://shop.example/thanks", false),
		page("another port", "https://shop.example:8443/thanks", false),
		page("the port without a lock", "https://shop.example:80/thanks", false),
		page("below the site", "https://evil.shop.example/thanks", false),
		page("above it", "https://example/thanks", false),
		page("with www", "https://www.shop.example/thanks", false),
		page("the site below another", "https://shop.example.evil.example/thanks", false),
		page("the site as a name before another", "https://shop.example@evil.example/thanks", false),
		page("the site as name and password", "https://shop.example:443@evil.example/thanks", false),
		page("with a name before it", "https://ada@shop.example/thanks", false),
		page("a backslash before another", `https://shop.example\@evil.example/thanks`, false),
		page("a backslash for a slash", `https:/\evil.example/shop.example`, false),
		page("in the path of another", "https://evil.example/https://shop.example/thanks", false),
		page("of any scheme", "//evil.example/thanks", false),
		page("a letter of another alphabet", "https://sh\u043ep.example/thanks", false),
		page("a script", "javascript:location='https://shop.example/thanks'", false),
		page("a page made of text", "data:text/html,https://shop.example", false),
		page("a line break inside", "https://shop.example/a\r\nLocation: https://evil.example", false),
	})
	// A path is a page of ours, where other people have forms too: no form leads to all of them.
	judged(t, acme(), []aPlace{
		page("a page of ours that another form leads to", "/our-own", true),
		page("another page of ours", "/f/somebody-else/form", false),
		page("a path that a browser reads as another site", `/\evil.example`, false),
	})
	// A page that is off is nowhere.
	off := acme()
	off.Steps[0].On = false
	judged(t, off, []aPlace{
		page("the page that a form led to", pageAt, false),
	})
	// Two known steps are no way to a third: a form is led to the page of another, and then on.
	const sites = "https://sites.example/view/"
	shared := setup.Places{Steps: []store.Step{{FormID: "f2", Kind: store.StepPage, On: true, Target: sites + "acme"}}}
	judged(t, shared, []aPlace{page("the page of another form", sites+"acme", true)})
	shared.Steps = append(shared.Steps, store.Step{FormID: "f1", Kind: store.StepPage, On: true, Target: sites + "acme"})
	judged(t, shared, []aPlace{page("somebody else's on that site, once two forms lead there", sites+"mallory", false)})
}

// TestNoOrderOfStepsReachesSomebodyNew: an agent adds one step after another, each on at once where it
// is not new and else waiting, and what it was let have counts for the next. Whom that reaches is
// known from how each address was made, and is never somebody whom nothing went to before.
func TestNoOrderOfStepsReachesSomebodyNew(t *testing.T) { // TAG-R5, TAG-AC10, E8
	t.Parallel()
	type spelled struct {
		kind    store.StepKind
		target  string
		reaches string // the one who gets it, written by hand
	}
	capital := func(s string) string { return strings.ToUpper(s) }
	people := map[string][]string{
		"ada":     {ada, capital(ada), ada + ".", "Ada <" + ada + ">"},
		"dana":    {outsider, capital(outsider)},
		"mallory": {"mallory@evil.example", `"` + ada + `" <mallory@evil.example>`, "ada@acme.example.evil.example", ada + "@evil.example", "ada+x@evil.example"},
		"carl":    {left, capital(left)},
	}
	calls := map[string][]string{
		"the chat":      {chatAt, "https://HOOKS.chat.example:443/services/T0/AbC?k=1"},
		"the other one": {offAt, waitsAt, "https://hooks.chat.example/services/T0/abc?k=1", "https://hooks.chat.example@evil.example/services/T0/AbC?k=1", "http://hooks.chat.example/services/T0/AbC?k=1"},
	}
	sites := map[string][]string{
		"the shop":       {pageAt, "https://SHOP.example:443/thanks"},
		"the other shop": {"https://other.example/done", "HTTPS://other.example/done"},
		"another page":   {"https://other.example/more", "https://shop.example/a", "https://shop.example/thanks/"},
		"another site":   {"http://shop.example/thanks", "https://evil.example/", "https://shop.example@evil.example/", "https://off-page.example/done", "/f/x/form", "//evil.example"},
	}
	before := []string{"ada", "dana", "the chat", "the shop", "the other shop"}
	var all []spelled
	add := func(kinds []store.StepKind, of map[string][]string) {
		for reaches, targets := range of {
			for _, target := range targets {
				for _, kind := range kinds {
					all = append(all, spelled{kind, target, reaches})
				}
			}
		}
	}
	add([]store.StepKind{store.StepEmail}, people)
	add([]store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook}, calls)
	add([]store.StepKind{store.StepPage}, sites)
	slices.SortFunc(all, func(a, b spelled) int {
		return strings.Compare(string(a.kind)+a.target, string(b.kind)+b.target)
	}) // so that a seed is one play

	reached := map[string]int{}
	for seed := range uint64(200) {
		random := rand.New(rand.NewPCG(seed, 48))
		p := acme()
		var play []string
		for n := range 30 {
			at := fmt.Sprint("f", 1+random.IntN(3))
			one := all[random.IntN(len(all))]
			isNew := p.New(one.kind, one.target)
			play = append(play, fmt.Sprintf("%s: %s %s (new: %v)", at, one.kind, one.target, isNew))
			p.Steps = append(p.Steps, store.Step{ID: fmt.Sprint("by an agent ", n), FormID: at, Kind: one.kind, On: !isNew, Target: one.target})
			if isNew {
				continue
			}
			reached[one.reaches]++
			if !slices.Contains(before, one.reaches) {
				t.Fatalf("TAG-AC10 seed %d: %s is reached and nobody said yes, after\n%s", seed, one.reaches, strings.Join(play, "\n"))
			}
		}
	}
	for _, one := range before {
		if reached[one] == 0 {
			t.Errorf("TAG-R5 E8 %s was never let have a step, and is there already", one)
		}
	}
}

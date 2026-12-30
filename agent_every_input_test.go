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

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// Whatever an agent sets does something, or the agent is told that it does not. A list of fields was once stored,
// answered with "Saved." and did nothing, and every test that read the store was content with it. So what each input
// of each tool does is looked for here where a visitor, the owner or a place outside gets it.

// formsAsTheyAre are the states of a form in which an agent may find it.
var formsAsTheyAre = map[string]func(t *testing.T, s *store.Store, form string){
	"a new one": func(*testing.T, *store.Store, string) {},
	"one that takes chosen fields": func(t *testing.T, s *store.Store, form string) {
		choose(t, s, form, usualTrap, needed("name", fields.Text), aField("email", fields.Email), aField("message", fields.Long))
	},
	"one with a list that a person put away": func(t *testing.T, s *store.Store, form string) {
		if err := s.SaveFields(form, fields.Rules{Any: true, List: []fields.Field{needed("name", fields.Text), aField("email", fields.Email)}}, usualTrap); err != nil {
			t.Fatal(err)
		}
	},
	"one with a message": func(t *testing.T, s *store.Store, form string) {
		accepted(t, s, form, form+"-m", 0, map[string]string{"name": "Ada"})
	},
	"one with a message that takes chosen fields": func(t *testing.T, s *store.Store, form string) {
		choose(t, s, form, usualTrap, needed("name", fields.Text), aField("email", fields.Email), aField("message", fields.Long))
		accepted(t, s, form, form+"-m", 0, map[string]string{"name": "Ada"})
	},
	"one that a person set up": personSetUp,
	"one that a person set up, with a message": func(t *testing.T, s *store.Store, form string) {
		personSetUp(t, s, form)
		accepted(t, s, form, form+"-m", 0, map[string]string{"name": "Ada"})
	},
}

// personSetUp is a form of which a person chose everything already.
func personSetUp(t *testing.T, s *store.Store, form string) {
	t.Helper()
	if err := s.SaveReady(form, "Their title", "Their button", "Their thanks", "visitor"); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveStrictness(form, 8); err != nil {
		t.Fatal(err)
	}
	ofSteps(t, s, form, "-webhook https://hooks.example.com/theirs")
	givesLink(t, s, form, "https://webhook.example.com/their-guide", "Their guide")
}

// anInput is a call in which one input is what counts, and what shows that it did something.
type anInput struct {
	of   []string // which inputs, "tool.input" and "tool.input.part"
	args func(b *builds, form string, list []map[string]any) map[string]any
	// sees says what is missing where a visitor, the owner or a place outside gets it, "" where all is there.
	sees func(b *builds, form string, said toolSaid) string
}

// ready is the ready-made form as a visitor gets it.
func (b *builds) ready(form string) answer {
	b.t.Helper()
	return must(b.t, newVisitor(b.t, b.do).get("/f/"+form+"/form"), http.StatusOK)
}

// inInbox sends a form with these fields beside a name, an address and a message of their own, and says whether
// the owner has it in the inbox of the form. who is the address.
func (b *builds) inInbox(form string, more url.Values) (who string, there bool, sent, page answer) {
	b.t.Helper()
	mark := fmt.Sprintf("zz-mark-%d", b.wrote.Load())
	who = mark + "@lind.example"
	typed := url.Values{"name": {mark}, "email": {who}, "message": {"Tea"}}
	for name, values := range more {
		typed[name] = values
	}
	sent, page = b.writes(form, typed.Encode())
	b.settled()
	return who, strings.Contains(b.inbox(form), mark), sent, page
}

// inbox is every message that the owner has in the inbox of a form, with all that was kept, as they download it.
func (b *builds) inbox(form string) string {
	b.t.Helper()
	return b.v.at("/forms/" + form + "/export").body
}

// letterTo is the text and the subject of the one email that went to an address.
func (b *builds) letterTo(who string) string {
	b.t.Helper()
	var all []string
	for _, m := range newLetters(b.box) {
		if slices.Contains(m.To, who) {
			e := m.Open(b.t)
			all = append(all, e.Subject+"\n"+e.Text)
		}
	}
	return strings.Join(all, "\n")
}

func missing(where, words, want string) string {
	if strings.Contains(words, want) {
		return ""
	}
	return fmt.Sprintf("%s has no %q: %.300q", where, want, words)
}

// everyInput is one call at least for each input of the tools that set up a form.
func everyInput() (all []anInput) {
	of := func(names ...string) []string { return names }
	// What a form can have is asked of a new one and of one that is there in the same words.
	both := func(input string, args func(list []map[string]any) map[string]any, sees func(b *builds, form string) string) {
		for _, tool := range []string{"create_form", "change_form"} {
			var names []string
			for _, one := range strings.Fields(input) {
				names = append(names, tool+"."+one)
			}
			all = append(all, anInput{names, func(_ *builds, _ string, list []map[string]any) map[string]any { return args(list) },
				func(b *builds, form string, _ toolSaid) string { return sees(b, form) }})
		}
	}
	just := func(input string, value any) func([]map[string]any) map[string]any {
		return func([]map[string]any) map[string]any { return map[string]any{input: value} }
	}
	with := func(one map[string]any) func([]map[string]any) map[string]any {
		return func(list []map[string]any) map[string]any {
			return map[string]any{"fields": append(slices.Clone(list), one)}
		}
	}

	both("name", just("name", "Orders of tea"), func(b *builds, _ string) string {
		return missing("the list of forms", b.v.at("/forms").reads(), "Orders of tea")
	})
	both("title", just("title", "Ask us"), func(b *builds, form string) string {
		return missing("the ready-made form", b.ready(form).words, "Ask us")
	})
	both("button", just("button", "Send it now"), func(b *builds, form string) string {
		return missing("the ready-made form", b.ready(form).words, "Send it now")
	})
	both("thanks", just("thanks", "We answer soon"), func(b *builds, form string) string { // where the script shows it
		return missing("the ready-made form", b.ready(form).body, "We answer soon")
	})
	both("colours", just("colours", "dark"), func(b *builds, form string) string {
		return missing("the ready-made form", b.ready(form).body, `data-look="dark"`)
	})
	both("spam_threshold", just("spam_threshold", 4), func(b *builds, form string) string {
		who, there, _, _ := b.inInbox(form, url.Values{"message": {"casino"}})
		if there {
			return "a message with a spam word is in the inbox"
		}
		name, _, _ := strings.Cut(who, "@")
		return missing("the quarantine", b.v.at("/quarantine").reads(), name)
	})
	both("fields fields.name", with(field("topic", "long", false)), func(b *builds, form string) string {
		page := b.ready(form)
		if !slices.ContainsFunc(controls(b.t, page, usualTrap), func(one aControl) bool { return one.name == "topic" }) {
			return fmt.Sprintf("the ready-made form asks for %+v", controls(b.t, page, usualTrap))
		}
		b.inInbox(form, url.Values{"topic": {"zz-topic"}})
		return missing("the inbox", b.inbox(form), "zz-topic")
	})
	both("fields.kind", with(field("how_many", "number", false)), func(b *builds, form string) string {
		if _, there, sent, _ := b.inInbox(form, url.Values{"how_many": {"many"}}); there || sent.status != http.StatusUnprocessableEntity {
			return fmt.Sprintf("a number of \"many\" is answered %d", sent.status)
		}
		return ""
	})
	both("fields.required", with(field("company", "text", true)), func(b *builds, form string) string {
		if _, there, sent, _ := b.inInbox(form, nil); there || sent.status != http.StatusUnprocessableEntity {
			return fmt.Sprintf("a message without a company is answered %d", sent.status)
		}
		return ""
	})
	both("only_these_fields", func(list []map[string]any) map[string]any {
		if len(list) == 0 {
			list = []map[string]any{field("name", "text", false), field("email", "email", false), field("message", "long", false)}
		}
		return map[string]any{"only_these_fields": true, "fields": list}
	}, func(b *builds, form string) string {
		b.inInbox(form, url.Values{"more": {"zz-more"}})
		if strings.Contains(b.inbox(form), "zz-more") {
			return "the inbox has a field that is not in the list"
		}
		return ""
	})
	both("only_these_fields", just("only_these_fields", false), func(b *builds, form string) string {
		b.inInbox(form, url.Values{"more": {"zz-more"}})
		return missing("the inbox", b.inbox(form), "zz-more")
	})

	call := func(tool string, names []string, args map[string]any, sees func(b *builds, form string, said toolSaid) string) {
		for i := range names {
			names[i] = tool + "." + names[i]
		}
		all = append(all, anInput{names, func(_ *builds, form string, _ []map[string]any) map[string]any {
			args := maps.Clone(args)
			args["form_id"] = form
			return args
		}, sees})
	}
	call("change_form", of("trap"), map[string]any{"trap": "zz_trap"}, func(b *builds, form string, _ toolSaid) string {
		if _, there, _, _ := b.inInbox(form, url.Values{"zz_trap": {"x"}}); there {
			return "a message that fills in the trap is in the inbox"
		}
		if _, there, _, _ := b.inInbox(form, nil); !there {
			return "a message that leaves the trap alone is not in the inbox"
		}
		return missing("the ready-made form", b.ready(form).body, `name="zz_trap"`)
	})
	all = append(all, anInput{of("change_form.take_back"), func(b *builds, form string, _ []map[string]any) map[string]any {
		id, _ := b.adds(form, "webhook", "https://hooks.example.com/zz-back", "")
		return map[string]any{"take_back": id}
	}, func(b *builds, form string, _ toolSaid) string {
		if strings.Contains(b.v.theList(form).reads(), "ends in back") {
			return "the action is in the list still"
		}
		return ""
	}})

	// after is what a message leads to at a place that is told of it.
	after := func(place string) func(b *builds, form string, said toolSaid) string {
		return func(b *builds, form string, said toolSaid) string {
			if said.at("state") == "waits" {
				b.turnsOn(said)
			}
			before := b.times(place)
			b.inInbox(form, nil)
			if n := b.times(place) - before; n != 1 {
				return fmt.Sprintf("a message went to %s %d times", place, n)
			}
			return ""
		}
	}
	for kind, to := range map[string]string{"email": knownMail, "slack": knownSlack, "webhook": orders, "discord": "https://discord.example.com/zz-secret", "page": knownPage} {
		place := to
		if kind == "email" {
			place = "mail " + to
		}
		call("add_action", of("kind", "to"), map[string]any{"kind": kind, "to": to}, after(place))
	}
	call("add_action", of("kind", "to"), map[string]any{"kind": "waitlist", "to": "w1"}, func(b *builds, form string, _ toolSaid) string {
		who, _, _, _ := b.inInbox(form, nil)
		return missing("the waitlist", b.v.at("/waitlists/w1").body, who)
	})
	call("add_action", of("tag"), map[string]any{"kind": "slack", "to": knownSlack, "tag": "Lead"}, func(b *builds, form string, _ toolSaid) string {
		before := b.times(knownSlack)
		who, _, _, _ := b.inInbox(form, nil)
		if n := b.times(knownSlack) - before; n != 0 {
			return "a message without the tag went to the chat"
		}
		b.does("tag_submissions", map[string]any{"submission_ids": []string{b.messageBy(who)}, "tag": "Lead"})
		if n := b.times(knownSlack) - before; n != 1 {
			return fmt.Sprintf("a message with the tag went to the chat %d times", n)
		}
		return ""
	})
	call("add_action", of("fields", "fields.field", "fields.place"), map[string]any{"kind": "twenty", "fields": []map[string]any{{"field": "message", "place": store.ToName}, {"field": "email", "place": store.ToEmail}}},
		func(b *builds, form string, _ toolSaid) string {
			who, _, _, _ := b.inInbox(form, url.Values{"message": {"Teabox"}})
			for _, one := range b.tw.Live(twentytest.People) {
				if one.Text("emails.primaryEmail") == who {
					return missing("the person in Twenty", one.Text("name.firstName")+one.Text("name.lastName"), "Teabox")
				}
			}
			return "Twenty has nobody with the address " + who
		})

	// given is what a visitor reads and is sent, once a person turned the link on.
	given := func(want string, ofTheEmail bool) func(b *builds, form string, said toolSaid) string {
		return func(b *builds, form string, said toolSaid) string {
			if said.at("state") == "waits" {
				b.turnsOn(said)
			}
			who, _, _, page := b.inInbox(form, nil)
			if ofTheEmail {
				return missing("the email", b.letterTo(who), want)
			}
			return missing("the page of thanks", page.body, want)
		}
	}
	freebie := map[string]any{"link": gift, "link_name": "Price list", "subject": "Your price list", "text": "Here it is, from Boxworks."}
	call("set_freebie", of("link"), freebie, given(gift, false))
	call("set_freebie", of("link_name"), freebie, given("Price list", false))
	call("set_freebie", of("subject"), freebie, given("Your price list", true))
	call("set_freebie", of("text"), freebie, given("Here it is, from Boxworks.", true))
	return all
}

// inputsOf are the inputs that an agent is told of, those that are parts of a list too.
func inputsOf(all []tool) (names []string) {
	for _, one := range all {
		if !slices.Contains(setsForms, one.Name) {
			continue
		}
		for name, about := range one.Input.Properties {
			names = append(names, one.Name+"."+name)
			about, _ := about.(map[string]any)
			parts, _ := about["items"].(map[string]any)
			inside, _ := parts["properties"].(map[string]any)
			for part := range inside {
				names = append(names, one.Name+"."+name+"."+part)
			}
		}
	}
	slices.Sort(names)
	return names
}

// stayedAsItWas is how an agent is told that something of what it sent is not done.
var stayedAsItWas = regexp.MustCompile(`(?i)\bstays as it is\b`)

// TestWhateverAnAgentSetsIsSeen by a visitor, the owner or a place outside, whichever state the form is in, or the
// agent is told that it is not done.
func TestWhateverAnAgentSetsIsSeen(t *testing.T) { // Q2 of the check of phase 5, TAG-AC8, TAG-R5, E11
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		// Those of these tools that name the form are in every call. What a rule that is tried says is what there is to
		// see of it, below.
		tried := map[string]bool{"get_form.form_id": true, "change_form.form_id": true, "add_action.form_id": true, "set_freebie.form_id": true, "try_block_rule.type": true, "try_block_rule.value": true}
		for _, input := range everyInput() {
			for _, name := range input.of {
				tried[name] = true
			}
			made := buildsAtHome
			if b.service != nil {
				made = buildsOnTheService
			}
			t.Run(strings.Join(input.of, " "), func(t *testing.T) {
				t.Parallel()
				input.isSeen(t, made(t))
			})
		}
		for _, name := range inputsOf(b.offered(b.agent)) {
			if !tried[name] {
				t.Errorf("TAG-R5 %s is an input that nobody looks at: add to everyInput what shows that it does something", name)
			}
		}

		b.form("rules")
		b.in(func(s *store.Store) {
			if err := s.SaveStrictness("rules", screen.MinThreshold); err != nil { // so that one word is enough
				t.Fatal(err)
			}
		})
		b.writes("rules", "message=zeppelin&email=eve@evil.example")
		for value, kind := range map[string]string{"zeppelin": screen.TypeKeyword, "evil.example": screen.TypeDomain, "eve@evil.example": screen.TypeEmail} {
			if said := b.does("try_block_rule", map[string]any{"type": kind, "value": value}); said.at("accepted") != "1" {
				t.Errorf("TAG-R4 the %s %s is said to catch %s, want one", kind, value, said.at("accepted"))
			}
		}
	})
}

// isSeen fails unless the input is seen to do something in each state of a form, or refused there, and once at least.
func (input anInput) isSeen(t *testing.T, b *builds) {
	tool, _, _ := strings.Cut(input.of[0], ".")
	n, seen := 0, 0
	for state, comes := range formsAsTheyAre {
		n++
		form, args := "", map[string]any{}
		if tool == "create_form" {
			if state != "a new one" {
				continue
			}
			args = input.args(b, "", nil)
			if args["name"] == nil {
				args["name"] = "Tea"
			}
		} else {
			form = b.form(fmt.Sprintf("f%d", n))
			b.in(func(s *store.Store) { comes(t, s, form) })
			var chosenNow []map[string]any
			if is := b.does("get_form", map[string]any{"form_id": form}); is.at("only_these_fields") == "true" {
				chosenNow = list(is.is, "form_fields")
			}
			args = input.args(b, form, chosenNow)
			args["form_id"] = form
		}
		said := b.asks(tool, args)
		if said.refused != "" {
			continue
		}
		if tool == "create_form" {
			form = said.at("form_id")
		}
		switch wrong := input.sees(b, form, said); {
		case wrong == "":
			seen++
		case !stayedAsItWas.MatchString(said.at("message")):
			t.Errorf("TAG-R5 of %s, %s: the agent is told %.200q, and %s", state, said.what, said.at("message"), wrong)
		}
	}
	if seen == 0 {
		t.Errorf("TAG-R5 %v is never seen to do anything", input.of)
	}
}

// TestWhatCanDoNothingIsNotTakenWithoutAWord: what else an agent can ask for that does nothing. It is refused, as a
// tag for a page is, or the answer says so.
func TestWhatCanDoNothingIsNotTakenWithoutAWord(t *testing.T) { // found beside Q2 of the check of phase 5, TAG-R5, TAG-R13
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		b.form("f1")
		for what, args := range map[string]map[string]any{
			"fields for a webhook": {"kind": "webhook", "to": orders, "fields": []map[string]any{{"field": "name", "place": store.ToName}}},
			"an address of Twenty": {"kind": "twenty", "to": "https://other-twenty.example", "fields": []map[string]any{{"field": "name", "place": store.ToName}}},
		} {
			args["form_id"] = "f1"
			if said := b.asks("add_action", args); said.refused == "" || !regexp.MustCompile(`(?i)\btwenty\b`).MatchString(said.refused) {
				t.Errorf("TAG-R5 %s, which nothing reads, says %.300s; want a refusal that says what is only for Twenty, or not for it", what, said.all)
			}
		}
		if n := len(b.steps("f1")); n != 0 {
			t.Errorf("TAG-R5 of what was refused %d actions are there", n)
		}

		if said := b.asks("change_form", map[string]any{"form_id": "f1"}); said.refused == "" {
			t.Errorf("TAG-R5 a change of nothing says %.300s", said.all)
		}
		b.does("change_form", map[string]any{"form_id": "f1", "colours": "dark"})
		if said := b.asks("change_form", map[string]any{"form_id": "f1", "colours": ""}); said.refused == "" && strings.Contains(b.ready("f1").body, `data-look="dark"`) {
			t.Errorf("TAG-R5 the usual colours, which get_form writes as \"\", say %.300s, and the form is dark", said.all)
		}
		if said := b.asks("change_form", map[string]any{"form_id": "f1", "fields": []map[string]any{}}); said.refused == "" {
			t.Errorf("TAG-R5 a list of no field says %.300s", said.all)
		}

		// Nobody's address is ever in it, so nobody is sent anything or put on a list.
		nobody := regexp.MustCompile(`(?i)\bno field\b.*\baddress\b|\baddress\b.*\bno field\b`)
		b.does("create_form", map[string]any{"name": "Votes", "only_these_fields": true, "fields": []map[string]any{field("vote", "text", true)}})
		votes := b.value("SELECT id FROM forms WHERE name = 'Votes'")
		for form, lacks := range map[string]bool{votes: true, "f1": false} {
			for _, said := range []toolSaid{b.asks("add_action", map[string]any{"form_id": form, "kind": "waitlist", "to": "w1"}),
				b.asks("set_freebie", map[string]any{"form_id": form, "link": gift, "subject": "Yours", "text": "Here it is."})} {
				if nobody.MatchString(said.at("message")+said.refused) != lacks {
					t.Errorf("TAG-R5 %s says %.400s; the form has no field for an address: %v", said.what, said.all, lacks)
				}
			}
		}

		// Only a visitor of the ready-made form reads these.
		for _, one := range b.offered(b.agent) {
			if about, _ := one.Input.Properties["thanks"].(map[string]any); one.Name == "create_form" && !strings.Contains(fmt.Sprint(about["description"]), "ready-made form") {
				t.Errorf("TAG-R5 create_form says of thanks %q, and a form of their own website never shows it", about["description"])
			}
		}
	})
}

package main

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// A field that is sent several times keeps every value, and each is checked (T57 of phase 5; TAG-R14,
// TAG-AC19, design E23 and E24). What is kept of which values is tested in internal/fields/joined_test.go,
// what an open form and a waitlist make of them however they are sent in
// TestAPostMeansTheSameHoweverItIsSent, and files among them in part_files_test.go and
// part_names_judged_test.go. Here is where they arrive, how many there may be, and what a form's own
// settings make of them. That no place takes the first alone is in every_value_guard_test.go.

// eachWay are the ways in which several values can be sent.
var eachWay = append(slices.Clone(allWays), way{"as JSON", asAnObject})

// boxes are the ticked boxes of one name.
func boxes(name string, ticked ...string) (out []entry) {
	for _, one := range ticked {
		out = append(out, text(name, one))
	}
	return out
}

// sentBy has the nth visitor send this, from a computer of their own.
func (w way) sentBy(t *testing.T, r http.Handler, n int, path string, sent ...entry) answer {
	t.Helper()
	kind, body := w.put(sent...)
	return newVisitor(t, r).sendsFrom(fmt.Sprintf("2001:db8:57::%x", n+1), path, chrome, kind, strings.NewReader(body))
}

// isTaken fails unless a post is answered as one that is taken.
func isTaken(t *testing.T, where string, a answer) {
	t.Helper()
	if a.status == http.StatusFound && !strings.Contains(a.to, "error") {
		return
	}
	takenAsAny(t, where, a)
}

const allThree = "Design, Hosting, Support"

func threeBoxes() []entry {
	return append(append([]entry{text("name", "Ada Lind"), text("email", "ada@example.org")}, boxes("tools", "Design", "Hosting", "Support")...), text("message", "hello"))
}

func TestThreeTickedBoxesArriveEverywhere(t *testing.T) { // TAG-AC19, TAG-R14, E23
	t.Parallel()
	for _, w := range eachWay {
		t.Run(w.how, func(t *testing.T) {
			t.Parallel()
			in := newInstall(t)
			where := "TAG-AC19 three boxes, sent " + w.how
			isTaken(t, where, w.sentBy(t, in.r, 0, "/f/f2", threeBoxes()...))
			left, n := lastOf(t, in.s, "/f/f2")
			if want := map[string]string{"name": "Ada Lind", "email": "ada@example.org", "tools": allThree, "message": "hello"}; n != 1 || left.held || !maps.Equal(left.fields, want) {
				t.Fatalf("%s: %d are stored, the last %+v; want one, %q", where, n, left, want)
			}
			id := in.messages()[0]
			mails, passed := in.deliveries(1, 1)
			for what, says := range map[string]string{
				"its page":           mainOf(must(t, in.owner.get("/admin/forms/f2/submissions/"+id), http.StatusOK)).words,
				"the email":          mails[0].Text,
				"the styled email":   mails[0].Page.Text(),
				"the chat service":   passed[0].Data["tools"],
				"the export":         in.export("f2")[0]["tools"],
				"what an agent sees": in.agentSees(id),
			} {
				if !strings.Contains(says, allThree) {
					t.Errorf("%s: %s does not say %q: %.600q", where, what, allThree, says)
				}
			}

			isTaken(t, where, w.sentBy(t, in.r, 1, "/w/w1", threeBoxes()...))
			if left, _ := lastOf(t, in.s, "/w/w1"); left.email != "ada@example.org" || !maps.Equal(left.fields, map[string]string{"name": "Ada Lind", "tools": allThree, "message": "hello"}) {
				t.Errorf("%s, to a waitlist: stored is %+v", where, left)
			}
			if a := must(t, in.owner.get("/admin/waitlists/w1/export"), http.StatusOK); !strings.Contains(a.body, `"`+allThree+`"`) {
				t.Errorf("%s: the export of a waitlist does not say %q: %q", where, allThree, a.body)
			}
		})
	}
}

// TestThreeTickedBoxesAreToldToEachChat, in what goes to their servers.
func TestThreeTickedBoxesAreToldToEachChat(t *testing.T) { // TAG-AC19, E23
	t.Parallel()
	f := newFollowed(t)
	servers := map[store.StepKind]*aServer{store.StepSlack: {}, store.StepDiscord: {}, store.StepWebhook: {}}
	for kind, server := range servers {
		path := "/zz-" + string(kind)
		f.answers(path, server.takes)
		f.has(f.to(kind, path))
	}
	for n, w := range eachWay {
		isTaken(t, "TAG-AC19", w.sentBy(t, f.r, n, "/f/f1", threeBoxes()...))
		f.tries(value(t, f.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1"))
		for kind, server := range servers {
			if got := server.got(); len(got) != 1 || !strings.Contains(got[0], allThree) {
				t.Errorf("TAG-AC19 sent %s, %s is told %.900q; want once, with %q", w.how, kind, got, allThree)
			}
		}
	}
}

func TestThreeTickedBoxesAreSavedInTwenty(t *testing.T) { // TAG-AC19, E23
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) { // Twenty takes only so many requests in a minute
		for n, w := range eachWay {
			c := newCRM(t)
			c.accepts("f1", "name", "email", "message", "tools")
			c.aConnected("tools to Job Title")
			isTaken(t, "TAG-AC19", w.sentBy(t, c.r, n, "/f/f1", threeBoxes()...))
			id := value(t, c.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
			c.isTried(id)
			c.saved("TAG-AC19 sent "+w.how, id)
			if all := c.Live(twentytest.People); len(all) != 1 || all[0].Text("jobTitle") != allThree {
				t.Errorf("TAG-AC19 sent %s: Twenty has %+v, want one person with the job title %q", w.how, all, allThree)
			}
		}
	})
}

func TestAThousandBoxesAreKept(t *testing.T) { // TAG-R14, E23
	t.Parallel()
	r, s, places := public(t, nil)
	all := make([]string, 1000)
	for i := range all {
		all[i] = fmt.Sprintf("box %d", i)
	}
	for n, w := range eachWay {
		for i, p := range places {
			ticked, sent := all, []entry(nil)
			if p.path == "/w/w1" {
				ticked = all[1:] // a post in parts has 1,000 at most, and one is the address
				sent = append(sent, text("email", fmt.Sprintf("p%d@example.org", n)))
			}
			where := fmt.Sprintf("TAG-R14 %d boxes to %s, sent %s", len(ticked), p.what, w.how)
			_, had := lastOf(t, s, p.path)
			isTaken(t, where, w.sentBy(t, r, 2*n+i, p.path, append(sent, boxes("n", ticked...)...)...))
			left, has := lastOf(t, s, p.path)
			if want := strings.Join(ticked, ", "); has != had+1 || left.fields["n"] != want {
				t.Errorf("%s: %d more are stored, the last with %d letters, want one with %d", where, has-had, len(left.fields["n"]), len(want))
			}
		}
	}
}

// TestWhatIsJoinedIsAsLongAsAFieldMayBe, 64 KB, and a longer one is refused as any that is too long: a
// list in JSON can be shorter than what is made of it.
func TestWhatIsJoinedIsAsLongAsAFieldMayBe(t *testing.T) { // TAG-R14, E23, TAG-R10
	t.Parallel()
	r, s, places := public(t, nil)
	numbers := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprint(10_000 + i)
		}
		return out
	}
	list := func(all []string) string { return `{"email":"ada@example.org","a":[` + strings.Join(all, ",") + `]}` }
	const most = 64 << 10
	fits, tooMany, same := numbers(9300), numbers(10_800), slices.Repeat([]string{"7"}, 30_000)
	if a, b := strings.Join(fits, ", "), strings.Join(tooMany, ", "); len(a) > most-300 || len(b) < most+300 || len(list(tooMany)) > most || len(list(same)) > most {
		t.Fatalf("%d and %d letters, sent with %d and %d, don't stand on both sides of the limit", len(a), len(b), len(list(tooMany)), len(list(same)))
	}
	for n, p := range places {
		p.refusedAsJSON(t, r, s, "a list that is too long once it is joined", strings.NewReader(list(tooMany)), http.StatusRequestEntityTooLarge, "")
		for what, tt := range map[string]struct {
			sent []string
			want string
		}{"a long list": {fits, strings.Join(fits, ", ")}, "a long list of the same": {same, "7"}} {
			where := "TAG-R14 " + what + ", to " + p.what
			body := strings.Replace(list(tt.sent), "ada@", fmt.Sprintf("p%d@", len(tt.want)), 1)
			if a := scripts(t, r, 2*n+len(what)%2, p.path, body); a.status != http.StatusOK {
				t.Errorf("%s: %d %.200q, want it taken", where, a.status, a.body)
			}
			if left, _ := lastOf(t, s, p.path); left.fields["a"] != tt.want {
				t.Errorf("%s: %d letters are stored, want %d", where, len(left.fields["a"]), len(tt.want))
			}
		}
	}
}

// TestATrapOfTheOwnersNameIsSprungByAnyValue, however it is sent, and nobody is told.
func TestATrapOfTheOwnersNameIsSprungByAnyValue(t *testing.T) { // TAG-R14, E24
	t.Parallel()
	r, s, _ := public(t, nil)
	aForm(t, s, "f2", "Open")
	choose(t, s, "f1", "website", needed("name", fields.Text), aField("tools", fields.Text))
	if err := s.SaveFields("f2", fields.Rules{Any: true}, "website"); err != nil {
		t.Fatal(err)
	}
	name := text("name", "Ada")
	n := 0
	for _, w := range eachWay {
		for what, tt := range map[string]struct {
			sent []entry
			kept bool
		}{
			"the last":           {append(boxes("website", "", "", "x"), name), false},
			"one in the middle":  {append(append(boxes("website", "", "https://zz.example"), name), boxes("website", "")...), false},
			"the first":          {append(boxes("website", "x", ""), name), false},
			"none of them":       {append(boxes("website", "", ""), name), true},
			"not in another one": {append(boxes("tools", "", "x"), name), true},
		} {
			for _, path := range []string{"/f/f1", "/f/f2"} {
				n++
				where := fmt.Sprintf("TAG-R14 of the hidden field %s is filled in, to %s, sent %s", what, path, w.how)
				_, had := lastOf(t, s, path)
				isTaken(t, where, w.sentBy(t, r, n, path, tt.sent...))
				if left, has := lastOf(t, s, path); (has > had) != tt.kept {
					t.Errorf("%s: %d more are stored, the last %q; want it kept: %v", where, has-had, left.fields, tt.kept)
				}
			}
		}
	}
	for _, w := range inPartsWays {
		n++
		_, had := lastOf(t, s, "/f/f1")
		isTaken(t, "TAG-R14", w.sentBy(t, r, n, "/f/f1", name, text("website", ""), chosen("website", "x.pdf", "x")))
		if _, has := lastOf(t, s, "/f/f1"); has != had {
			t.Errorf("TAG-R14 a file behind an empty text in the hidden field, sent %s: it is stored", w.how)
		}
	}
}

// TestATrapInTheAddressOfThePageCountsWhereTheFormHasNone, as before: a link to a page may well end in
// "?ref=x", and a form with a trap of that name takes its messages.
func TestATrapInTheAddressOfThePageCountsWhereTheFormHasNone(t *testing.T) { // TAG-R13, TAG-R14, E24
	t.Parallel()
	r, s, _ := public(t, nil)
	aForm(t, s, "f2", "Open")
	choose(t, s, "f1", "ref", needed("name", fields.Text))
	if err := s.SaveFields("f2", fields.Rules{Any: true}, "company"); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, w := range eachWay {
		for form, trap := range map[string]string{"/f/f1": "ref", "/f/f2": "company"} {
			for _, tt := range []struct {
				address string
				typed   []string
				kept    bool
			}{
				{"x", []string{""}, true},
				{"x", []string{"", ""}, true},
				{"x", nil, false},
				{"x", []string{"", "x"}, false},
				{"", []string{"x"}, false},
				{"", nil, true},
			} {
				n++
				where := fmt.Sprintf("TAG-R13 %s?%s=%s with %q in the form, sent %s", form, trap, tt.address, tt.typed, w.how)
				_, had := lastOf(t, s, form)
				isTaken(t, where, w.sentBy(t, r, n, form+"?"+trap+"="+tt.address, append(boxes(trap, tt.typed...), text("name", "Ada"))...))
				if left, has := lastOf(t, s, form); (has > had) != tt.kept {
					t.Errorf("%s: %d more are stored, the last %q; want it kept: %v", where, has-had, left.fields, tt.kept)
				}
			}
		}
	}
}

// TestABlockedAddressInAnyBoxOfAChosenFieldHoldsAMessage, as in one of a form that takes any field.
func TestABlockedAddressInAnyBoxOfAChosenFieldHoldsAMessage(t *testing.T) { // TAG-R14, E24
	t.Parallel()
	r, s, _ := public(t, nil)
	choose(t, s, "f1", usualTrap, aField("Contact", fields.Text), aField("message", fields.Long))
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "eve@blocked.example", ""); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, w := range eachWay {
		for _, tt := range []struct {
			contact []string
			held    bool
		}{
			{[]string{"ada@example.org", "eve@blocked.example"}, true},
			{[]string{"eve@blocked.example", "ada@example.org"}, true},
			{[]string{"ada@example.org", "kenji@example.org"}, false},
		} {
			n++
			where := fmt.Sprintf("TAG-R14 the boxes %q, sent %s", tt.contact, w.how)
			// The visitor's spelling is not the owner's.
			isTaken(t, where, w.sentBy(t, r, n, "/f/f1", append(boxes("contact", tt.contact...), text("message", "hello"))...))
			if left, has := lastOf(t, s, "/f/f1"); has != n || left.held != tt.held || left.fields["Contact"] != strings.Join(tt.contact, ", ") {
				t.Errorf("%s: %d are stored, want %d, the last %+v, want it held: %v", where, has, n, left, tt.held)
			}
		}
	}
}

// TestAValueThatIsOneIsNotTooLongToKeep, as before: a sign that is no text is written as another that is
// three times as long, and what fits into a post is taken.
func TestAValueThatIsOneIsNotTooLongToKeep(t *testing.T) { // TAG-R13, TAG-R10
	t.Parallel()
	r, s, places := public(t, nil)
	const letters = 25_000 // 75,000 bytes as they are kept
	latin := strings.Repeat("\xe9", letters)
	for n, p := range places {
		for i, w := range append(slices.Clone(inPartsWays), way{"as JSON", func(sent ...entry) (string, string) {
			return asJSON, `{"email":"` + sent[0].value + `","message":"` + sent[1].value + `"}`
		}}) {
			where := fmt.Sprintf("TAG-R13 %d letters that are no text to %s, sent %s", letters, p.what, w.how)
			isTaken(t, where, w.sentBy(t, r, 10*n+i, p.path, text("email", fmt.Sprintf("p%d@example.org", i)), text("message", latin)))
			if left, has := lastOf(t, s, p.path); has != i+1 || left.fields["message"] != strings.Repeat("\ufffd", letters) {
				t.Errorf("%s: %d are stored, want %d, the last with %d bytes", where, has, i+1, len(left.fields["message"]))
			}
		}
	}
}

// TestOneWrongValueRefusesAChosenField, and the visitor is told of the field once. Of an address only the
// first that is filled in is judged.
func TestOneWrongValueRefusesAChosenField(t *testing.T) { // TAG-R14, E24, ACT-AC25
	t.Parallel()
	r, s, _ := public(t, nil)
	choose(t, s, "f1", usualTrap, aField("Size", fields.Number), aField("Second address", fields.Email), aField("Tools", fields.Text), aField("message", fields.Long))
	right := slices.Concat(boxes("size", "3", "", "4", "3"), boxes("second address", "", "ada@example.org", "eve@example.org", "zz"), boxes("tools", "Design", "Hosting"), boxes("message", "one\ntwo", "three"))
	for n, w := range eachWay {
		where := "TAG-R14 sent " + w.how
		accept := chrome
		if w.how == "as JSON" {
			accept = asJSON
		}
		isTaken(t, where, w.sentBy(t, r, n, "/f/f1", right...))
		want := map[string]string{"Size": "3, 4", "Second address": "ada@example.org", "Tools": "Design, Hosting", "message": "one\ntwo, three"}
		left, has := lastOf(t, s, "/f/f1")
		if has != n+1 || !maps.Equal(left.fields, want) {
			t.Errorf("%s: %d are stored, the last %q; want %q", where, has, left.fields, want)
		}
		for what, tt := range map[string]struct {
			more  []entry
			wrong []aWrong
		}{
			"a number": {boxes("size", "zz-many", "zz-more"), []aWrong{{"Size", "Size", isNoNumber}}},
			"a line":   {boxes("tools", "zz\nzz"), []aWrong{{"Tools", "Tools", isTwoLines}}},
			"each of them": {slices.Concat(boxes("tools", "zz\nzz"), boxes("size", "zz")),
				[]aWrong{{"Size", "Size", isNoNumber}, {"Tools", "Tools", isTwoLines}}},
			"in another spelling": {boxes("SIZE", "5"), []aWrong{{"Size", "Size", isTwice}}},
		} {
			saysTheFields(t, where+", one wrong: "+what, accept, w.sentBy(t, r, 100+n, "/f/f1", append(slices.Clone(right), tt.more...)...), tt.wrong...)
			if _, now := lastOf(t, s, "/f/f1"); now != has {
				t.Fatalf("%s, one wrong: %s: it is stored", where, what)
			}
		}
	}
}

// TestOfAnAddressTheFirstThatIsFilledInCounts, as before: a message that was taken is taken still, the later
// ones are kept nowhere, and nobody writes to them or puts them on a waitlist.
func TestOfAnAddressTheFirstThatIsFilledInCounts(t *testing.T) { // TAG-R13, TAG-R14, E24
	t.Parallel()
	g := newGiving(t)
	aWaitlist(t, g.s, "w1", "Workshop places", 0)
	aWaitlist(t, g.s, "w2", "Itself", 0)
	g.has(toList("w1"))
	withMail := func(name string, kind fields.Kind) fields.Rules {
		return fields.Rules{List: []fields.Field{aField("name", fields.Text), aField(name, kind), aField("message", fields.Long)}}
	}
	n := 0
	for _, tt := range []struct {
		what, name string
		rules      fields.Rules
	}{
		{"any field", "email", fields.Rules{Any: true}},
		{"a chosen one named email", "email", withMail("email", fields.Text)},
		{"a chosen one of the kind Email", "Work mail", withMail("Work mail", fields.Email)},
	} {
		if err := g.s.SaveFields("f1", tt.rules, usualTrap); err != nil {
			t.Fatal(err)
		}
		for _, w := range eachWay {
			sends := map[string][]string{"another after it": {"", "eve@evil.example"}, "what is none after it": {"", "call me", "zz\nzz"}, "an empty one before it": {" ", ""}}
			for more, others := range sends {
				n++
				first := fmt.Sprintf("p%d@example.org", n)
				where := fmt.Sprintf("TAG-R13 %s, %s, sent %s", tt.what, more, w.how)
				typed := append([]string{first}, others...)
				if more == "an empty one before it" {
					typed = append(slices.Clone(others), first, "eve@evil.example")
				}
				isTaken(t, where, w.sentBy(t, g.r, n, "/f/f1", append(boxes("name", "Ada"), boxes(tt.name, typed...)...)...))
				left, has := lastOf(t, g.s, "/f/f1")
				if has != n || left.held || !maps.Equal(left.fields, map[string]string{"name": "Ada", tt.name: first}) {
					t.Fatalf("%s: %d are stored, want %d, the last %+v, want the address %s", where, has, n, left, first)
				}
				id := value(t, g.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
				g.tries(id)
				if tt.name == "email" {
					g.got(where, first, 1)
					if to := hrefs(must(t, g.v.get(g.at(id)), http.StatusOK), "Reply"); !slices.Equal(to, []string{"mailto:" + first}) {
						t.Errorf("%s: \"Reply\" writes to %q", where, to)
					}
				}
				isTaken(t, where, w.sentBy(t, g.r, n, "/w/w2", boxes("email", typed...)...))
				if left, has := lastOf(t, g.s, "/w/w2"); has != n || left.email != first {
					t.Errorf("%s, to a waitlist: %d are on it, want %d, the last %+v", where, has, n, left)
				}
			}
		}
	}
	g.got("TAG-R13 a later address", "eve@evil.example", 0)
	for _, list := range []string{"w1", "w2"} {
		if on := strings.Join(peopleOf(t, g.s, list), " "); strings.Contains(on, "evil") || !strings.Contains(on, "p1@example.org") {
			t.Errorf("TAG-R13 on the waitlist %s are %q", list, on)
		}
	}
}

// TestAFileBehindAnAddressIsNothing: it refuses no message that was taken before, and its name is never the
// address of anybody.
func TestAFileBehindAnAddressIsNothing(t *testing.T) { // TAG-R13, TAG-R14, E24
	t.Parallel()
	r, s, _ := public(t, nil)
	const work = "Work mail"
	choose(t, s, "f1", usualTrap, aField("message", fields.Long), aField(work, fields.Email))
	aForm(t, s, "f2", "Orders")
	choose(t, s, "f2", usualTrap, aField("message", fields.Long), aField("email", fields.Email))
	hello, file := text("message", "hello"), func(name string) entry { return chosen(name, "eve@evil.example", "x") }
	for i, w := range inPartsWays {
		for n, tt := range []struct {
			what string
			sent []entry
			kept string
		}{
			{"behind an address", []entry{hello, text(work, "ada@example.org"), file(work)}, "ada@example.org"},
			{"behind an empty one and an address", []entry{hello, text(work, ""), text(work, "ada@example.org"), file(work)}, "ada@example.org"},
			{"behind an empty one", []entry{hello, text(work, ""), file(work)}, ""},
		} {
			where := fmt.Sprintf("TAG-R13 a file %s, sent %s", tt.what, w.how)
			_, had := lastOf(t, s, "/f/f1")
			isTaken(t, where, w.sentBy(t, r, 10*i+n, "/f/f1", tt.sent...))
			if left, has := lastOf(t, s, "/f/f1"); has != had+1 || left.fields[work] != tt.kept {
				t.Errorf("%s: %d more are stored, the last %q; want one with the address %q", where, has-had, left.fields, tt.kept)
			}
		}
		// The field "email" that may be left empty, and was: the message is as one without it.
		_, had := lastOf(t, s, "/f/f2")
		isTaken(t, "TAG-R13 a file behind an empty email", w.sentBy(t, r, 10*i+4, "/f/f2", hello, text("email", ""), file("email")))
		if left, has := lastOf(t, s, "/f/f2"); has != had+1 || !maps.Equal(left.fields, map[string]string{"message": "hello"}) {
			t.Errorf("TAG-R13 a file behind an empty email, sent %s: %d more are stored, the last %q", w.how, has-had, left.fields)
		}
		email := fmt.Sprintf("p%d@example.org", i)
		isTaken(t, "TAG-R13", w.sentBy(t, r, 10*i+5, "/w/w1", text("email", email), file("email")))
		if left, has := lastOf(t, s, "/w/w1"); has != i+1 || left.email != email {
			t.Errorf("TAG-R13 a file behind the address of a sign-up, sent %s: %d are on the list, the last %+v", w.how, has, left)
		}
	}
}

// TestTheFirstKeyOfAFilledInFormCounts, as before: with it a message that is sent again is one.
func TestTheFirstKeyOfAFilledInFormCounts(t *testing.T) { // TAG-R14, E24, TAG-R10
	t.Parallel()
	r, s, _ := public(t, nil)
	for i, w := range eachWay {
		for n, tt := range []struct {
			keys []string
			more int
		}{{[]string{"first", "second"}, 1}, {[]string{"first", "third"}, 0}, {[]string{"first"}, 0}, {[]string{"second", "first"}, 1}} {
			where := fmt.Sprintf("TAG-R14 with the keys %q, sent %s", tt.keys, w.how)
			_, had := lastOf(t, s, "/f/f1")
			sent := []entry{text("message", "from "+w.how)}
			for _, key := range tt.keys {
				sent = append(sent, text("_sent", key+"-key-of-a-form-that-was-sent-"+strings.ReplaceAll(w.how, " ", "-")))
			}
			isTaken(t, where, w.sentBy(t, r, 10*i+n, "/f/f1", sent...))
			if _, has := lastOf(t, s, "/f/f1"); has != had+tt.more {
				t.Errorf("%s: %d more are stored, want %d", where, has-had, tt.more)
			}
		}
	}
}

// TestTheServiceKeepsEveryValueToo, where the body is read before anybody knows whose form it is.
func TestTheServiceKeepsEveryValueToo(t *testing.T) { // TAG-R14, E23, E24, ORG-AC19
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Launch"})
	for n, w := range eachWay {
		where := "TAG-R14 to the service, sent " + w.how
		isTaken(t, where, w.sentBy(t, h, 10*n, "/f/f1", threeBoxes()...))
		isTaken(t, where, w.sentBy(t, h, 10*n+1, "/f/f1", append(boxes("_honeypot", "", "x"), text("message", "zz-robot"))...))
		isTaken(t, where, w.sentBy(t, h, 10*n+2, "/w/w1", slices.Concat(boxes("email", "", fmt.Sprintf("p%d@example.org", n)), boxes("tools", "Design", "Hosting", "Support"))...))
		h.in(h.acme, func(s *store.Store) {
			if left, has := lastOf(t, s, "/f/f1"); has != n+1 || left.held || left.fields["tools"] != allThree {
				t.Errorf("%s: %d messages are there, the last %+v; want %d, with %q", where, has, left, n+1, allThree)
			}
			if left, has := lastOf(t, s, "/w/w1"); has != n+1 || left.email != fmt.Sprintf("p%d@example.org", n) || !maps.Equal(left.fields, map[string]string{"tools": allThree}) {
				t.Errorf("%s: %d sign-ups are there, the last %+v; want %d, with %q", where, has, left, n+1, allThree)
			}
		})
	}
}

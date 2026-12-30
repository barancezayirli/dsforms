package main

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/ownprocess"
	senders "github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// What a form does with a message once somebody chose its fields, or gave its trap another name
// (T38 of phase 4). What a kind takes is told in internal/fields.

const casino = `<a href="http://zz-away.example/offer">zz-away casino</a>`

// TestAFormThatAcceptsAnyFieldIsAsItWas: one that never chose, and one that chose and went back,
// answer and keep each post alike. What that is, the tests from before say.
func TestAFormThatAcceptsAnyFieldIsAsItWas(t *testing.T) { // ACT-R12, design §2
	t.Parallel()
	never, back := newInstall(t), newInstall(t)
	for _, form := range []string{"f2", "f3"} {
		choose(t, back.s, form, "website", needed("size", fields.Number))
		if err := back.s.SaveFields(form, fields.Rules{Any: true, List: []fields.Field{needed("size", fields.Number)}}, usualTrap); err != nil {
			t.Fatal(err)
		}
	}
	for n, post := range [][]entry{
		{text("name", "Ada"), text("message", "hello"), text("size", "not a number")},
		{text(" Email ", "ada@example.org"), text("How many", "3"), text("interests[]", "a"), text("interests[]", "b")},
		{text("website", "https://ada.example"), text("message", "hello")},
		{text("email", "blocked@example.org"), text("message", "hello")},
		{text("email", "ada"), text("message", "hello")},
		{text("email", ""), text("message", "hello")},
		{text("_honeypot", "x"), text("message", "hello")},
		{text("_honeypot", ""), text("_subject", "x"), text("message", "one\ntwo\n")},
		{text("message", casino)},
		{chosen("cv", "cv.pdf", "%PDF"), text("message", "hello")},
		{},
	} {
		form := []string{"/f/f2", "/f/f3"}[n%2]
		for i, accept := range []string{chrome, asJSON} { // no more than an agent may ask for in one go
			kind, body := []func(...entry) (string, string){asAlways, inParts}[i](post...)
			for range 1 + i { // the third of one computer is held for coming often
				ip := fmt.Sprintf("2001:db8:%x::1", n+1)
				was := newVisitor(t, never.r).sendsFrom(ip, form, accept, kind, strings.NewReader(body))
				is := newVisitor(t, back.r).sendsFrom(ip, form, accept, kind, strings.NewReader(body))
				if differs := sameAnswer(is, was); differs != "" {
					t.Errorf("ACT-R12 post %d to %s, Accept %.20s: with any field chosen again, and never: %s", n, form, accept, differs)
				}
			}
		}
	}
	counts := func(in *anInstall) (accepted, held int) {
		if err := in.s.DB().QueryRow("SELECT count(*) FILTER (WHERE is_held = 0), count(*) FILTER (WHERE is_held = 1) FROM submissions").Scan(&accepted, &held); err != nil {
			t.Fatal(err)
		}
		return accepted, held
	}
	accepted, held := counts(never)
	if a, h := counts(back); accepted < 5 || held < 5 || a != accepted || h != held {
		t.Fatalf("ACT-R12 %d messages are in and %d held; where nobody ever chose %d and %d", a, h, accepted, held)
	}
	if was, is := never.ledTo(accepted, accepted), back.ledTo(accepted, accepted); !slices.Equal(was, is) {
		for i := range min(len(was), len(is)) {
			if was[i] != is[i] {
				t.Fatalf("ACT-R12 with any field chosen again it leads to\n%s\nand never:\n%s", is[i], was[i])
			}
		}
		t.Fatalf("ACT-R12 with any field chosen again it leads to %d things, and never to %d", len(is), len(was))
	}
}

// TestOnlyTheChosenFieldsGoAnywhere: whatever else was sent is in no page, email, notice or
// export, and nothing that judges a message has read it.
func TestOnlyTheChosenFieldsGoAnywhere(t *testing.T) { // ACT-AC24, ACT-R12
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	in := newInstall(t)
	choose(t, in.s, "f2", usualTrap, needed("name", fields.Text), aField("email", fields.Email), aField("message", fields.Long))
	choose(t, in.s, "f3", usualTrap, aField("name", fields.Text), aField("message", fields.Long)) // and no address

	type aPost struct {
		what, to string
		sent     []entry
		keeps    map[string]string
		held     bool
	}
	posts := []aPost{
		{"with a link, a rule's word and a second address beside them", "/f/f2",
			[]entry{text("zz-more", casino), text("name", "Ada"), text("contact_email", "blocked@example.org"), text("email", "ada@example.org"),
				text("message", "hello"), text("zz-word", "zeppelin"), chosen("zz-file", "zz-cv.pdf", "%PDF")},
			map[string]string{"name": "Ada", "email": "ada@example.org", "message": "hello"}, false},
		{"of somebody blocked, in a field that is not chosen", "/f/f3",
			[]entry{text("name", "Bob"), text("email", "blocked@example.org"), text("message", "hello")},
			map[string]string{"name": "Bob", "message": "hello"}, false},
		{"with no address in a field that is not chosen", "/f/f3",
			[]entry{text("name", "Cleo"), text("email", "zz-nowhere"), text("message", "hello")},
			map[string]string{"name": "Cleo", "message": "hello"}, false},
		{"with two addresses in fields that are not chosen", "/f/f3",
			[]entry{text("name", "Dan"), text("email", "zz-one@example.org"), text("Email", "zz-two@example.org"), text("message", "hello")},
			map[string]string{"name": "Dan", "message": "hello"}, false},
		{"with a file for an address in a field that is not chosen", "/f/f3",
			[]entry{text("name", "Eve"), chosen("email", "zz-me@example.org", "x"), text("message", "hello")},
			map[string]string{"name": "Eve", "message": "hello"}, false},
		{"of a friend, in a field that is not chosen", "/f/f3",
			[]entry{text("name", "Finn"), text("email", "friend@example.org"), text("message", `<a href="http://offer.example/">look</a>`)},
			map[string]string{"name": "Finn", "message": `<a href="http://offer.example/">look</a>`}, true},
	}
	for n, post := range posts {
		kind, body := inParts(post.sent...)
		must(t, newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8:7::%x", n+1), post.to, chrome, kind, strings.NewReader(body)), http.StatusFound)
		if got, _ := lastOf(t, in.s, post.to); !maps.Equal(got.fields, post.keeps) || got.held != post.held {
			t.Errorf("ACT-AC24 a message %s is kept as %q, held %v; want %q, held %v", post.what, got.fields, got.held, post.keeps, post.held)
		} else if !post.held && got.score != 0 {
			t.Errorf("ACT-AC24 a message %s has the score %d: something was read that is not chosen", post.what, got.score)
		}
	}

	mails, passed := in.deliveries(len(posts)-1, len(posts)-1)
	for _, m := range mails {
		if everywhere := fmt.Sprint(m.Header, m.Text, m.HTML); strings.Contains(everywhere, "zz-") || strings.Contains(everywhere, "zeppelin") || strings.Contains(everywhere, "blocked@") {
			t.Errorf("ACT-AC24 an email has what is not chosen: %.900q", everywhere)
		}
	}
	// Who wrote the one that is held is not known: the address was in no chosen field.
	ids := in.messages()
	if open := heldPanel(t, must(t, in.owner.get("/admin/quarantine?sel="+ids[len(ids)-1]), 200)); !strings.Contains(open.words, "Finn") || strings.Contains(open.body, "friend@example.org") || strings.Contains(open.words, "Block this sender") {
		t.Errorf("ACT-AC24 the quarantine shows who wrote, from a field that is not chosen: %q", open.words)
	}
	for _, sub := range passed {
		if !slices.ContainsFunc(posts, func(p aPost) bool { return maps.Equal(p.keeps, sub.Data) }) {
			t.Errorf("ACT-AC24 the chat service is sent %q", sub.Data)
		}
	}
	for form, columns := range map[string][]string{"f2": {"email", "message", "name"}, "f3": {"message", "name"}} {
		for _, line := range in.export(form) {
			got := slices.DeleteFunc(slices.Sorted(maps.Keys(line)), func(c string) bool {
				return c == "id" || c == "submitted_at" || c == "ip" || c == "read" || c == "tags"
			})
			if !slices.Equal(got, columns) {
				t.Errorf("ACT-AC24 the export of %s has the columns %q, want %q", form, got, columns)
			}
		}
	}
	for _, id := range in.messages() {
		if sees := in.agentSees(id); strings.Contains(sees, "zz-") || strings.Contains(sees, "zeppelin") {
			t.Errorf("ACT-AC24 an agent is given what is not chosen: %s", sees)
		}
	}
	if hits := value(t, in.s.DB(), "SELECT sum(hits) FROM filter_rules"); hits != "0" {
		t.Errorf("ACT-AC24 the rules were met %s times, by what is not chosen", hits)
	}

	// Nothing left of it is an empty post, as it always was.
	for _, accept := range []string{chrome, asJSON} {
		a := newVisitor(t, in.r).sends("/f/f3", accept, urlencoded, "zz-more=x&email=ada@example.org")
		if accept == chrome {
			ownPage(t, "ACT-AC24 nothing chosen was sent", a, http.StatusBadRequest, "Nothing could be read", notSent("message"))
		} else if a.status != http.StatusBadRequest || a.body != "no form data\n" {
			t.Errorf("ACT-AC24 nothing chosen was sent: a program is told %d %q", a.status, a.body)
		}
	}
	if n := len(in.messages()); n != len(posts) {
		t.Errorf("ACT-AC24 there are %d messages, want %d", n, len(posts))
	}
	if log := said.String(); strings.Contains(log, "zz-") || strings.Contains(log, "zeppelin") {
		t.Errorf("ACT-AC24 the log has what was sent:\n%s", log)
	}
}

// namesOfFields are names of fields that owners have, and that somebody would choose to do harm.
var namesOfFields = []string{"interests[]", "How many", "Größe", "<b>loud</b>", "__proto__", `"quoted"`, "constructor", "{{name}}", "=1+1"}

// TestANameIsKeptAsTheOwnerSpellsItAndDoesNoHarm in the inbox, the export and a refusal.
func TestANameIsKeptAsTheOwnerSpellsItAndDoesNoHarm(t *testing.T) { // ACT-AC24, ACT-R12
	t.Parallel()
	in := newInstall(t)
	list := []fields.Field{needed("Email", fields.Email)}
	for _, name := range namesOfFields {
		list = append(list, needed(name, fields.Text))
	}
	choose(t, in.s, "f2", usualTrap, list...)

	const apart = "Gro\u0308\u00dfe" // the same to look at, of other signs
	sent, keeps := []entry{text(" email ", "ada@example.org"), text(apart, "zz-other")}, map[string]string{"Email": "ada@example.org"}
	for i, name := range namesOfFields {
		sent, keeps[name] = append(sent, text(strings.ToUpper(name)+" ", fmt.Sprint("v", i))), fmt.Sprint("v", i)
	}
	for name, as := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts} {
		kind, body := as(sent...)
		must(t, newVisitor(t, in.r).sends("/f/f2", chrome, kind, body), http.StatusFound)
		if got, _ := lastOf(t, in.s, "/f/f2"); !maps.Equal(got.fields, keeps) {
			t.Errorf("ACT-AC24 sent %s it is kept as %q, want %q", name, got.fields, keeps)
		}
	}
	ids := in.messages()
	pages := []answer{must(t, in.owner.get("/admin/forms/f2"), 200), must(t, in.owner.get("/admin/forms/f2/submissions/"+ids[0]), 200)}

	var wrong []aWrong
	for _, f := range list {
		wrong = append(wrong, aWrong{f.Name, map[string]string{"interests[]": "Interests[]", "__proto__": "Proto", `"quoted"`: `"quoted"`, "constructor": "Constructor"}[f.Name], isMissing})
	}
	for i := range wrong {
		if wrong[i].label == "" {
			wrong[i].label = wrong[i].name
		}
	}
	for _, accept := range []string{chrome, asJSON} {
		a := newVisitor(t, in.r).sends("/f/f2", accept, urlencoded, "x=1")
		saysTheFields(t, "ACT-AC24 names like any other", accept, a, wrong...)
		if accept == chrome {
			pages = append(pages, a)
		}
	}
	for _, a := range pages {
		if strings.Contains(a.body, "<b>loud") {
			t.Errorf("ACT-AC24 %s shows a name as a part of the page", a.path)
		}
	}
}

// TestARefusedMessageNamesEachFieldAndLeavesNothingBehind: with the field that people don't see
// filled in and without, however it is sent, and wherever the form would lead.
func TestARefusedMessageNamesEachFieldAndLeavesNothingBehind(t *testing.T) { // ACT-AC25, ACT-R12, T14-7
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	in := newInstall(t)
	list := []fields.Field{needed("your_name", fields.Text), aField("email", fields.Email), needed("size", fields.Number), needed("Subject", fields.Text), aField("message", fields.Long)}
	choose(t, in.s, "f2", "website", list...)
	choose(t, in.s, "f3", "website", list...) // which has a page of its own
	choose(t, in.s, "f1", "website", needed("cv", fields.Text), aField("photo", fields.Email), aField("size", fields.Number), aField("email", fields.Text))

	good := []entry{text("your_name", "zz-ada"), text("size", "400"), text("Subject", "zz-hi")}
	but := func(changed ...entry) []entry {
		out := slices.Clone(good)
		for _, c := range changed {
			at := slices.IndexFunc(out, func(e entry) bool { return e.name == c.name })
			if at < 0 {
				out = append(out, c)
			} else {
				out[at] = c
			}
		}
		return out
	}
	name, size, subject, email := aWrong{"your_name", "Your name", isMissing}, aWrong{"size", "Size", isNoNumber}, aWrong{"Subject", "Subject", isMissing}, aWrong{"email", "Email", isNoAddress}
	before, logged := everything(t, in.s), map[string]int{}
	reader := another(t, in.s)
	version := func() (v int) {
		if err := reader.QueryRowContext(t.Context(), "PRAGMA data_version").Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	was := version()
	for _, tc := range []struct {
		what  string
		to    []string
		sent  []entry
		wrong []aWrong
	}{
		{"two missing and a third of the wrong kind", []string{"f2", "f3"}, []entry{text("Subject", " \t "), text("size", "zz-large")}, []aWrong{name, size, subject}},
		{"nothing at all", []string{"f2", "f3"}, nil, []aWrong{name, {"size", "Size", isMissing}, subject}},
		{"no address", []string{"f2", "f3"}, but(text("email", "zz-ada")), []aWrong{email}},
		{"two addresses in one", []string{"f2"}, but(text("email", "zz-a@example.org, zz-b@example.org")), []aWrong{email}},
		{"an address and what a rule lets in", []string{"f2"}, []entry{text("email", "friend@example.org"), text("Subject", "zz-hi"), text("your_name", "zz-ada")}, []aWrong{{"size", "Size", isMissing}}},
		{"one that a rule holds", []string{"f2"}, []entry{text("email", "blocked@example.org"), text("Subject", "zz-hi zeppelin"), text("your_name", "zz-ada")}, []aWrong{{"size", "Size", isMissing}}},
		{"two lines where one belongs", []string{"f2"}, but(text("Subject", "zz-hi\nBcc: zz-eve@example.org")), []aWrong{{"Subject", "Subject", isTwoLines}}},
		{"one field in two spellings", []string{"f2", "f3"}, append(but(), text("SIZE", "500")), []aWrong{{"size", "Size", isTwice}}},
		{"files where none belong, and none where one is needed", []string{"f1"},
			[]entry{chosen("cv", "", ""), chosen("photo", "zz-me@example.org", "x"), chosen("size", "400", "x")}, []aWrong{{"cv", "Cv", isMissing}, {"photo", "Photo", isNoAddress}, size}},
		{"no address in an email that is a text", []string{"f1"}, []entry{text("cv", "zz-mine"), text("email", "zz-ada")}, []aWrong{email}},
	} {
		for _, form := range tc.to {
			for _, accept := range []string{chrome, asJSON} {
				for how, as := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts} {
					if how == "as always" && slices.ContainsFunc(tc.sent, func(e entry) bool { return e.file }) {
						continue
					}
					where := fmt.Sprintf("ACT-AC25 %s, to %s %s, Accept %.20s", tc.what, form, how, accept)
					send := func(query string, more ...entry) answer {
						kind, body := as(append(slices.Clone(tc.sent), more...)...)
						return newVisitor(t, in.r).sendsFrom("2001:db8:25::1", "/f/"+form+query, accept, kind, strings.NewReader(body))
					}
					a := send("")
					saysTheFields(t, where, accept, a, tc.wrong...)
					for trap, b := range map[string]answer{"filled in": send("", text("website", "x")), "with a blank": send("", text("website", " ")),
						"in the address": send("?website=x"), "empty": send("", text("website", ""))} {
						if differs := sameAnswer(b, a); differs != "" {
							t.Errorf("%s: with the field that people don't see %s the answer is another: %s", where, trap, differs)
						}
					}
					logged[fmt.Sprintf("%s: %d", form, len(tc.wrong))] += 5 // each of these posts
				}
			}
		}
	}
	if after := everything(t, in.s); after != before || version() != was {
		t.Errorf("ACT-AC25 refused messages left something behind:\n%s\nbefore:\n%s", after, before)
	}
	log := said.String()
	if strings.Contains(log, "zz-") {
		t.Errorf("ACT-AC25 the log says what was sent:\n%.2000s", log)
	}
	if got := refusedOf(t, log, "your_name", "email", "size", "subject", "cv", "photo"); !maps.Equal(got, logged) {
		t.Errorf("ACT-AC25 by form and wrong fields the log has these refused messages: %v, want %v", got, logged)
	}

	// All of them came from one computer, and none counts to how often it writes: with those the
	// two that come now would be held.
	for n := range 2 {
		kind, body := asAlways(good...)
		must(t, newVisitor(t, in.r).sendsFrom("2001:db8:25::1", "/f/f2", chrome, kind, strings.NewReader(body)), http.StatusFound)
		if got, all := lastOf(t, in.s, "/f/f2"); got.held || all != n+1 {
			t.Errorf("ACT-AC25 number %d of one who was refused before is held: %v, and there are %d", n+1, got.held, all)
		}
	}
}

// TestAMessageThatPassesIsAnsweredAlikeWhateverBecomesOfIt: kept, held, or thrown away for the
// field that people don't see.
func TestAMessageThatPassesIsAnsweredAlikeWhateverBecomesOfIt(t *testing.T) { // ACT-AC25, ACT-AC26
	t.Parallel()
	in := newInstall(t)
	for _, form := range []string{"f2", "f3"} {
		choose(t, in.s, form, "website", needed("name", fields.Text), aField("email", fields.Email), aField("message", fields.Long))
	}
	for _, form := range []string{"/f/f2", "/f/f3"} {
		for i, accept := range []string{chrome, asJSON} {
			n := 0
			send := func(body string) answer {
				n++
				return newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8:%d%s::%x", i, form[4:], n), form, accept, urlencoded, strings.NewReader(body))
			}
			_, had := lastOf(t, in.s, form)
			taken := send("name=Ada&message=hello")
			held := send("name=Ada&email=blocked@example.org")
			if got, now := lastOf(t, in.s, form); now != had+2 || !got.held {
				t.Fatalf("ACT-AC25 of two messages %d are kept, the last one held: %v; this tests nothing", now-had, got.held)
			}
			dropped := send("name=Ada&message=hello&website=x")
			if _, now := lastOf(t, in.s, form); now != had+2 {
				t.Errorf("ACT-AC26 %s, Accept %.20s: with the trap filled in it is kept", form, accept)
			}
			if want := http.StatusFound; accept == chrome && taken.status != want || accept == asJSON && taken.body != `{"success":true}`+"\n" {
				t.Errorf("ACT-AC25 %s, Accept %.20s: taken it is answered %d %q", form, accept, taken.status, taken.body)
			}
			for what, a := range map[string]answer{"held": held, "with the trap filled in": dropped} {
				if differs := sameAnswer(a, taken); differs != "" {
					t.Errorf("ACT-AC25 %s, Accept %.20s, %s: %s", form, accept, what, differs)
				}
			}
		}
	}
}

// TestAFileInATextFieldKeepsItsNameAlone, and nothing chosen where nothing is needed is no fault.
func TestAFileInATextFieldKeepsItsNameAlone(t *testing.T) { // ACT-AC25
	t.Parallel()
	in := newInstall(t)
	choose(t, in.s, "f2", usualTrap, needed("cv", fields.Text), aField("more", fields.Long), aField("photo", fields.Text))
	kind, body := inParts(chosen("cv", `C:\zz\cv.pdf`, "%PDF"), chosen("more", "", ""), chosen("photo", "me@example.org", "x"))
	must(t, newVisitor(t, in.r).sends("/f/f2", chrome, kind, body), http.StatusFound)
	got, _ := lastOf(t, in.s, "/f/f2")
	if got.fields["cv"] != "cv.pdf (file not kept)" || got.fields["photo"] != "me@example.org (file not kept)" || got.fields["more"] != "" {
		t.Errorf("ACT-AC25 files are kept as %q", got.fields)
	}
}

// caughtHow are the ways a program fills in a field that people don't see.
func caughtHow(trap string) map[string]func(send func(query string, more ...entry) answer) answer {
	type sending = func(query string, more ...entry) answer
	return map[string]func(sending) answer{
		"filled in":      func(send sending) answer { return send("", text(trap, "x")) },
		"with one blank": func(send sending) answer { return send("", text(trap, " ")) },
		"in the address": func(send sending) answer { return send("?" + url.QueryEscape(trap) + "=x") },
	}
}

// TestARenamedTrapCatchesUnderItsNewNameAlone: also where any field is accepted.
func TestARenamedTrapCatchesUnderItsNewNameAlone(t *testing.T) { // ACT-AC26, ACT-R13, design E28
	t.Parallel()
	in := newInstall(t)
	const trap = "Website <1>"
	choose(t, in.s, "f2", trap, needed("name", fields.Text))
	if err := in.s.SaveFields("f3", fields.Rules{Any: true}, trap); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, form := range []string{"/f/f2", "/f/f3"} {
		for as, in2 := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts} {
			sending := func(query string, more ...entry) answer {
				n++
				kind, body := in2(append([]entry{text("name", "Ada")}, more...)...)
				return newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8:26::%x", n), form+query, chrome, kind, strings.NewReader(body))
			}
			taken := sending("", text(trap, "")) // as a person leaves it
			got, had := lastOf(t, in.s, form)
			if want := map[string]string{"name": "Ada"}; taken.status != http.StatusFound || !maps.Equal(got.fields, want) {
				t.Errorf("ACT-AC26 %s %s, with the trap left empty: %d, kept as %q, want %q", form, as, taken.status, got.fields, want)
			}
			for how, fills := range caughtHow(trap) {
				if differs := sameAnswer(fills(sending), taken); differs != "" {
					t.Errorf("ACT-AC26 %s %s, the trap %s: %s", form, as, how, differs)
				}
				if _, now := lastOf(t, in.s, form); now != had {
					t.Errorf("ACT-AC26 %s %s, the trap %s: it is kept", form, as, how)
					had = now
				}
			}
			for how, fills := range caughtHow(usualTrap) { // an old copy of the code, on a page somewhere
				fills(sending)
				if got, now := lastOf(t, in.s, form); now != had+1 || !maps.Equal(got.fields, map[string]string{"name": "Ada"}) {
					t.Errorf("ACT-AC26 %s %s, the old name %s: %d more are kept, the last one as %q", form, as, how, now-had, got.fields)
				} else {
					had = now
				}
			}
		}
	}

	// A waitlist has the usual one, whatever the forms have.
	signs := func(more string) int {
		must(t, newVisitor(t, in.r).sends("/w/w1", chrome, urlencoded, "email=ada@example.org&"+more), http.StatusFound)
		_, n := lastOf(t, in.s, "/w/w1")
		return n
	}
	if n := signs("_honeypot=x"); n != 0 {
		t.Errorf("ACT-AC26 a waitlist takes a sign-up with _honeypot filled in")
	}
	if n := signs(url.QueryEscape(trap) + "=x"); n != 1 {
		t.Errorf("ACT-AC26 a waitlist catches what is the trap of a form")
	}
}

// TestWhatCameBeforeStaysAsItCame when the fields are changed, and goes out so when somebody says
// that it is no spam.
func TestWhatCameBeforeStaysAsItCame(t *testing.T) { // ACT-R12
	t.Parallel()
	in := newInstall(t)
	const post = "name=Ada&email=blocked@example.org&size=large&more=please"
	must(t, newVisitor(t, in.r).sends("/f/f2", chrome, urlencoded, post), http.StatusFound)
	was, _ := lastOf(t, in.s, "/f/f2")
	if !was.held || len(was.fields) != 4 {
		t.Fatalf("it is kept as %q, held %v, so this tests nothing", was.fields, was.held)
	}
	choose(t, in.s, "f2", "more", aField("size", fields.Number), needed("phone", fields.Text)) // none of which it would pass
	id := in.messages()[0]
	must(t, in.owner.post("/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
	if got, n := lastOf(t, in.s, "/f/f2"); n != 1 || got.held || !maps.Equal(got.fields, was.fields) {
		t.Errorf("ACT-R12 there are %d messages, the last one held %v and as %q; want it in, as it came: %q", n, got.held, got.fields, was.fields)
	}
	mails, passed := in.deliveries(1, 1)
	for _, bit := range []string{"Ada", "large", "please", "blocked@example.org"} {
		if !strings.Contains(mails[0].Text, bit) {
			t.Errorf("ACT-R12 the email does not have %q, which came before the fields were chosen: %q", bit, mails[0].Text)
		}
	}
	if !reflect.DeepEqual(passed[0].Data, was.fields) {
		t.Errorf("ACT-R12 the chat service is sent %q, want it as it came: %q", passed[0].Data, was.fields)
	}
}

// TestAMessageIsJudgedByOneListAlone: somebody saves the fields and the trap before any query of a
// post. By the old ones and by the new ones each of these has one end, and by half of each another.
func TestAMessageIsJudgedByOneListAlone(t *testing.T) { // ACT-R12, design E46
	t.Parallel()
	r, s, _ := public(t, nil)
	choose(t, s, "f1", "extra", aField("name", fields.Text))
	other := another(t, s)
	do := func(statements string) {
		t.Helper()
		if _, err := other.ExecContext(t.Context(), statements); err != nil {
			t.Fatal(err)
		}
	}
	q := watchQueries(t, s)
	for _, post := range []struct {
		body string
		ends []map[string]string // nil: caught
	}{
		{"name=Ada&extra=x", []map[string]string{nil, {"name": "Ada", "extra": "x"}}}, // half: the old list and the new trap keep the name alone
		{"name=Ada&extra=&website=x", []map[string]string{{"name": "Ada"}, nil}},      // half: the old trap and the new list keep two fields
	} {
		seen := map[string]bool{}
		for n := 1; n < 60; n++ {
			do(`BEGIN; DELETE FROM form_fields; INSERT INTO form_fields (form_id, place, name, kind, required) VALUES ('f1', 1, 'name', 'text', 0);
				UPDATE forms SET trap = 'extra', chosen_fields = 1; DELETE FROM submissions; COMMIT`)
			var a answer
			asked := q.During(func(at int) bool {
				if at == n {
					do(`BEGIN; INSERT INTO form_fields (form_id, place, name, kind, required) VALUES ('f1', 2, 'extra', 'text', 0); UPDATE forms SET trap = 'website'; COMMIT`)
				}
				return false
			}, func() { a = newVisitor(t, r).sends("/f/f1", chrome, urlencoded, post.body) })
			got, kept := lastOf(t, s, "/f/f1")
			if a.status != http.StatusFound || kept > 1 || !slices.ContainsFunc(post.ends, func(end map[string]string) bool { return maps.Equal(end, got.fields) && (end == nil) == (kept == 0) }) {
				t.Errorf("ACT-R12 %s, with the fields saved before query %d of %d: %d, and kept as %q; want one of %q", post.body, n, asked, a.status, got.fields, post.ends)
			}
			seen[fmt.Sprint(got.fields)] = true
			if asked < n {
				break
			}
		}
		if len(seen) != 2 {
			t.Errorf("ACT-R12 %s came to %d ends, want 2, or this never met both lists", post.body, len(seen))
		}
	}
}

// TestFieldsThatCanNotBeReadTakeNothing: the visitor is told to come back, and nobody finds a
// message that was let in as if any field were accepted.
func TestFieldsThatCanNotBeReadTakeNothing(t *testing.T) { // ACT-R12, design E46
	t.Parallel()
	r, s, _ := public(t, nil)
	choose(t, s, "f1", usualTrap, aField("name", fields.Text), aField("email", fields.Email))
	do := func(statements string) {
		t.Helper()
		if _, err := s.DB().Exec(statements); err != nil {
			t.Fatal(err)
		}
	}
	takes := func(what string) {
		t.Helper()
		_, had := lastOf(t, s, "/f/f1")
		for _, more := range []string{"", "&_honeypot=x", "&more=x"} {
			for _, accept := range []string{chrome, asJSON} {
				where := fmt.Sprintf("ACT-R12 %s, %q, Accept %.20s", what, more, accept)
				a := newVisitor(t, r).sends("/f/f1", accept, urlencoded, "name=Ada"+more)
				if a.status != http.StatusServiceUnavailable {
					t.Errorf("%s: %d, want 503", where, a.status)
				}
				if accept == chrome {
					notStored(t, where, a, "message")
					ownPage(t, where, a, a.status, "Busy right now")
				} else {
					notStored(t, where, a, "")
				}
			}
		}
		if _, n := lastOf(t, s, "/f/f1"); n != had {
			t.Errorf("ACT-R12 %s: %d messages are kept", what, n-had)
		}
	}
	do("PRAGMA ignore_check_constraints = ON; UPDATE form_fields SET kind = 'zz' WHERE name = 'email'")
	takes("a kind that is none")
	do("DELETE FROM form_fields")
	takes("only the chosen ones, and none is left")
	do("ALTER TABLE form_fields RENAME TO zz_away")
	takes("no such table")
	do("ALTER TABLE zz_away RENAME TO form_fields")
	if err := s.SaveFields("f1", fields.Rules{Any: true}, store.UsualTrap); err != nil {
		t.Fatal(err)
	}
	must(t, newVisitor(t, r).sends("/f/f1", chrome, urlencoded, "name=Ada&more=x"), http.StatusFound) // now
	if got, _ := lastOf(t, s, "/f/f1"); !maps.Equal(got.fields, map[string]string{"name": "Ada", "more": "x"}) {
		t.Errorf("ACT-R12 saved again, any field is kept as %q", got.fields)
	}
}

// TestTheTrapIsRenamedWhileMessagesArrive, on a form that accepts any field, and as it begins or
// ends to accept chosen ones alone: before any query of a post. The trap and the list that judge
// one message are of one moment.
func TestTheTrapIsRenamedWhileMessagesArrive(t *testing.T) { // ACT-R12, ACT-AC26, design E26, E28
	t.Parallel()
	r, s, _ := public(t, nil)
	other := another(t, s)
	do := func(statements string) {
		t.Helper()
		if _, err := other.ExecContext(t.Context(), statements); err != nil {
			t.Fatal(err)
		}
	}
	saved := func(chosen int, trap string) string {
		return fmt.Sprintf(`BEGIN; DELETE FROM form_fields; INSERT INTO form_fields (form_id, place, name, kind, required) VALUES ('f1', 1, 'name', 'text', 0);
			UPDATE forms SET trap = '%s', chosen_fields = %d; COMMIT`, trap, chosen)
	}
	q := watchQueries(t, s)
	type end = map[string]string // nil: caught
	all, name := end{"name": "Ada", "more": "x"}, end{"name": "Ada"}
	with := func(field string) end { return end{"name": "Ada", "more": "x", field: "y"} }
	for what, tc := range map[string]struct {
		before, after string
		sent          map[string][2]end // by the body, how it ends as it was and as it is
	}{
		"any field, before and after": {saved(0, "old"), saved(0, "new"), map[string][2]end{
			"name=Ada&more=x&old=y": {nil, with("old")}, "name=Ada&more=x&new=y": {with("new"), nil}, "name=Ada&more=x&old=&new=": {end{"name": "Ada", "more": "x", "new": ""}, end{"name": "Ada", "more": "x", "old": ""}}}},
		"chosen ones from now on": {saved(0, "old"), saved(1, "new"), map[string][2]end{
			"name=Ada&more=x&old=y": {nil, name}, "name=Ada&more=x&new=y": {with("new"), nil}, "name=Ada&more=x": {all, name}}},
		"any field from now on": {saved(1, "old"), saved(0, "new"), map[string][2]end{
			"name=Ada&more=x&old=y": {nil, with("old")}, "name=Ada&more=x&new=y": {name, nil}, "name=Ada&more=x": {name, all}}},
	} {
		for body, ends := range tc.sent {
			seen := map[string]bool{}
			for n := 1; n < 60; n++ {
				do(tc.before + "; DELETE FROM submissions")
				var a answer
				asked := q.During(func(at int) bool {
					if at == n {
						do(tc.after)
					}
					return false
				}, func() { a = newVisitor(t, r).sends("/f/f1", chrome, urlencoded, body) })
				if asked < n { // it was over before
					do(tc.after)
				}
				got, kept := lastOf(t, s, "/f/f1")
				if a.status != http.StatusFound || kept > 1 || !slices.ContainsFunc(ends[:], func(e end) bool { return maps.Equal(e, got.fields) && (e == nil) == (kept == 0) }) {
					t.Errorf("ACT-R12 %s: %s, saved before query %d of %d: %d, and kept as %q; want one of %q", what, body, n, asked, a.status, got.fields, ends)
				}
				seen[fmt.Sprint(got.fields)] = true
				if asked < n {
					break
				}
			}
			if len(seen) != 2 {
				t.Errorf("ACT-R12 %s: %s came to %v, want both ends", what, body, seen)
			}
		}
	}
}

// TestACopyThatIsRestoredHasItsFields: one that was made before there was a choice accepts any
// field and has the usual trap, whatever the form had just before; a later one has the list and
// the trap that it was made with.
func TestACopyThatIsRestoredHasItsFields(t *testing.T) { // ACT-R12, design §2, E54
	t.Parallel()
	old, _, after := upgraded(t)
	r, s := serve(t, after)
	id := old.ID["careers"]
	older, err := os.ReadFile(filepath.Join(oldFolder, "v1.3.0-backup-page.db"))
	if err != nil {
		t.Fatal(err)
	}
	restores := func(copied []byte) {
		t.Helper()
		if a := as(t, r, s, "admin").restore(copied); a.status != http.StatusFound || !strings.HasPrefix(a.to, "/admin/login") {
			t.Fatalf("the restore answers %d and leads to %q", a.status, a.to)
		}
	}
	list := []fields.Field{needed("name", fields.Text), aField("size", fields.Number)}
	accepts := func(when string, want fields.Rules, trap string) {
		t.Helper()
		got, isTrap, err := s.Accepting(id)
		if err != nil || got.Any != want.Any || !slices.Equal(got.List, want.List) || isTrap != trap {
			t.Errorf("ACT-R12 %s it accepts %+v with the trap %q (%v), want %+v with %q", when, got, isTrap, err, want, trap)
		}
		if n := value(t, s.DB(), "SELECT count(*) FROM form_fields WHERE form_id NOT IN (SELECT id FROM forms) OR form_id <> ?", id); n != "0" {
			t.Errorf("ACT-R12 %s there are %s chosen fields of no form, or of another", when, n)
		}
	}
	n := 0
	sends := func(body string) (row, int) {
		t.Helper()
		n++
		_, had := lastOf(t, s, "/f/"+id)
		must(t, newVisitor(t, r).sendsFrom(fmt.Sprintf("2001:db8:54::%x", n), "/f/"+id, chrome, urlencoded, strings.NewReader(body)), http.StatusFound)
		got, has := lastOf(t, s, "/f/"+id)
		return got, has - had
	}

	choose(t, s, id, "website", list...)
	kind := must(t, as(t, r, s, "admin").get("/admin/backups/export"), http.StatusOK)
	restores(older)
	accepts("after a copy of 1.3.0", fields.Rules{Any: true}, usualTrap)
	if got, more := sends("anything=zz-kept&website=x"); more != 1 || !maps.Equal(got.fields, map[string]string{"anything": "zz-kept", "website": "x"}) {
		t.Errorf("ACT-R12 after a copy of 1.3.0 %d messages more are kept, the last as %q", more, got.fields)
	}
	if _, more := sends("anything=zz-caught&_honeypot=x"); more != 0 {
		t.Error("ACT-R12 after a copy of 1.3.0 the usual trap catches nothing")
	}

	choose(t, s, id, "since", aField("other", fields.Text))
	restores([]byte(kind.body))
	accepts("after a copy with a list", fields.Rules{List: list}, "website")
	if got, more := sends("name=Ada&since=x&other=y"); more != 1 || !maps.Equal(got.fields, map[string]string{"name": "Ada"}) {
		t.Errorf("ACT-R12 after a copy with a list %d messages more are kept, the last as %q", more, got.fields)
	}
	if _, more := sends("name=Ada&website=x"); more != 0 {
		t.Error("ACT-R12 after a copy with a list its trap catches nothing")
	}
}

// TestAnEmailOfBlanksIsAnEmptyOne, whatever blank it is: it is no address, and no wrong one.
func TestAnEmailOfBlanksIsAnEmptyOne(t *testing.T) { // ACT-AC25, GRD-D27
	t.Parallel()
	r, s := testRouter(t)
	for _, form := range []string{"any", "optional", "needed"} {
		aForm(t, s, form, form)
	}
	choose(t, s, "optional", usualTrap, aField("email", fields.Email), aField("size", fields.Text))
	choose(t, s, "needed", usualTrap, needed("email", fields.Email), aField("size", fields.Text))
	blanks := []string{"", " \ufeff\u00a0\n"}
	for c := range rune(0x10000) {
		if senders.IsBlank(c) {
			blanks = append(blanks, string(c))
		}
	}
	for _, blank := range blanks {
		kind, body := asAlways(text("email", blank), text("size", "3"))
		for _, form := range []string{"any", "optional"} {
			where := fmt.Sprintf("ACT-AC25 an email of %+q, to the form %s", blank, form)
			if a := newVisitor(t, r).sends("/f/"+form, asJSON, kind, body); a.status != http.StatusOK {
				t.Errorf("%s: %d %.200q, want it taken as an empty one is", where, a.status, a.body)
			} else if got, _ := lastOf(t, s, "/f/"+form); !maps.Equal(got.fields, map[string]string{"size": "3"}) {
				t.Errorf("%s is kept as %q", where, got.fields)
			}
			if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
				t.Fatal(err)
			}
		}
		saysTheFields(t, fmt.Sprintf("ACT-AC25 an email of %+q where one is needed", blank), asJSON, newVisitor(t, r).sends("/f/needed", asJSON, kind, body), aWrong{"email", "Email", isMissing})
	}
	// What is not blank is no address still.
	kind, body := asAlways(text("email", "\u200b"), text("size", "3"))
	saysTheFields(t, "ACT-AC25 an email of a sign that is no blank", asJSON, newVisitor(t, r).sends("/f/optional", asJSON, kind, body), aWrong{"email", "Email", isNoAddress})
	if a := newVisitor(t, r).sends("/f/any", asJSON, kind, body); a.status != http.StatusBadRequest {
		t.Errorf("GRD-D27 an email of a sign that is no blank, to a form that accepts any field: %d, want 400", a.status)
	}
}

// TestTheLineOfARefusedMessageIsShort: each message that is refused writes one, whoever sends it,
// and a name can have 200 characters.
func TestTheLineOfARefusedMessageIsShort(t *testing.T) { // ACT-AC25
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	long := "topic " + strings.Repeat("ö", 194)
	choose(t, s, "f1", "website", needed(long, fields.Text), needed("size", fields.Number))
	said.Reset()
	saysTheFields(t, "ACT-AC25 a program is told the whole name", asJSON, newVisitor(t, r).sends("/f/f1", asJSON, urlencoded, "size=many"), aWrong{long, "", isMissing}, aWrong{"size", "", isNoNumber})
	if got := refusedOf(t, said.String(), "topic", "öö", "size"); !maps.Equal(got, map[string]int{"f1: 2": 1}) {
		t.Errorf("ACT-AC25 by form and wrong fields the log has these refused messages: %v, want one of f1 for 2: %q", got, said.String())
	}
}

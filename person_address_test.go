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

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

var underTheName = regexp.MustCompile(`<span[^>]*\bclass="person-email\b[^"]*"[^>]*>(.*?)</span>`)

// underTheirName is the address that a part of a page shows under the name of whoever wrote, "" for none.
func underTheirName(a answer) string {
	m := underTheName.FindStringSubmatch(a.body)
	if m == nil {
		return ""
	}
	_, words := readHTML(strings.ReplaceAll(m[1], "<wbr>", ""))
	return words
}

// TestTheInboxAndTheMessageShowThePersonsAddress: under their name, and "Reply" writes to it and to
// nobody else. Who gave no name is named by it.
func TestTheInboxAndTheMessageShowThePersonsAddress(t *testing.T) { // TAG-AC17, TAG-R11, E20
	t.Parallel()
	for _, named := range []bool{true, false} {
		t.Run(fmt.Sprintf("with a name: %v", named), func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			people := everyPerson()
			inForms(t, s, people, named, accepted)
			v := admin(t, r)
			for i, p := range people {
				where := "TAG-AC17 " + p.what
				name, under := "Ada Lind", p.who
				if !named {
					name, under = p.who, ""
				}
				row := theRow(t, must(t, v.get(fmt.Sprintf("/admin/forms/p%d", i)), http.StatusOK), fmt.Sprint("m", i))
				if name != "" && sender(row) != name || underTheirName(row) != under {
					t.Errorf("%s: the inbox names %q, and under it %q; want %q and %q", where, sender(row), underTheirName(row), name, under)
				}
				bothWays(t, v, fmt.Sprintf("/admin/forms/p%d/submissions/m%d", i, i), func(path string, a answer) {
					if name != "" && sender(a) != name || underTheirName(a) != under {
						t.Errorf("%s: %s names %q, and under it %q; want %q and %q", where, path, sender(a), underTheirName(a), name, under)
					}
					var want []string
					if p.who != "" {
						want = []string{"mailto:" + p.who}
					}
					if got := hrefs(a, "Reply"); !slices.Equal(got, want) || strings.Contains(a.words, "no email address") != (p.who == "") {
						t.Errorf("%s: on %s \"Reply\" writes to %q, want %q (it says \"no email address\": %v)", where, path, got, want, strings.Contains(a.words, "no email address"))
					}
				})
			}
		})
	}
}

// TestAKindThatIsChangedCountsForWhatCameBefore: the messages that are there are read by the list as it is
// now, back and forth, and one that has an email of its own has the same person all the time.
func TestAKindThatIsChangedCountsForWhatCameBefore(t *testing.T) { // TAG-AC17, TAG-R13, E20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "address", time.Hour, map[string]string{"name": "Ada", "work EMAIL": "ada@work.example"})
	accepted(t, s, "f1", "words", time.Hour, map[string]string{"name": "Ben", atWork: "call me"})
	accepted(t, s, "f1", "tricky", time.Hour, map[string]string{"name": "Eve", atWork: "eve@work.example\r\nBcc: x@evil.example"})
	accepted(t, s, "f1", "email", time.Hour, map[string]string{"name": "Cleo", atWork: "cleo@work.example", "email": "cleo@own.example"})
	v := admin(t, r)
	replies := func(when string, want map[string]string) {
		t.Helper()
		for id, to := range want {
			a := must(t, v.get("/admin/forms/f1/submissions/"+id), http.StatusOK)
			if got := strings.Join(hrefs(a, "Reply"), " "); got != to {
				t.Errorf("TAG-AC17 %s, \"Reply\" to %q writes to %q, want %q", when, id, got, to)
			}
		}
	}
	nobody := map[string]string{"address": "", "words": "", "tricky": "", "email": "mailto:cleo@own.example"}
	found := maps.Clone(nobody)
	found["address"] = "mailto:ada@work.example"
	replies("before anything is chosen", nobody)
	accepts(t, s, "f1", oneOf(aField(atWork, fields.Email)))
	replies("with the kind Email", found)
	accepts(t, s, "f1", oneOf(aField(atWork, fields.Text)))
	replies("with the kind Text", nobody)
	accepts(t, s, "f1", oneOf(aField(atHome, fields.Email), aField(atWork, fields.Email)))
	replies("with another one before it", nobody)
	accepts(t, s, "f1", oneOf(aField(atWork, fields.Email), aField(atHome, fields.Email)))
	replies("moved up", found)
	accepts(t, s, "f1", fields.Rules{Any: true, List: oneOf(aField(atWork, fields.Email)).List})
	replies("with any field again", nobody)
}

// TestAListNamesWhoWroteByTheirAddress: the overview and a search, where the messages of several forms
// stand together, each by the fields of its own form. A field before it by the alphabet is not who wrote.
func TestAListNamesWhoWroteByTheirAddress(t *testing.T) { // TAG-AC17, E20
	t.Parallel()
	r, s := testRouter(t)
	company := aField("Company", fields.Text)
	for form, rules := range map[string]fields.Rules{
		"kind": oneOf(company, aField(atWork, fields.Email)), "text": oneOf(company, aField(atWork, fields.Text)), "both": oneOf(company, aField(atWork, fields.Email), aField("email", fields.Email)),
	} {
		aForm(t, s, form, "Form "+form)
		accepts(t, s, form, rules)
		accepted(t, s, form, "m-"+form, time.Hour, map[string]string{"Company": "Boxworks", atWork: form + "@work.example", "size": "3"})
	}
	v := admin(t, r)
	for _, path := range []string{"/admin", "/admin/search?q=boxworks"} {
		page := mainOf(must(t, v.lands(v.get(path)), http.StatusOK))
		for form, want := range map[string]string{"kind": "kind@work.example", "text": "Boxworks", "both": "Boxworks"} {
			_, row, _ := strings.Cut(page.body, `data-live="row-m-`+form+`"`)
			row, _, _ = strings.Cut(row, "</a>")
			if got := sender(piece(page, form, "<a "+row)); got != want {
				t.Errorf("TAG-AC17 %s names whoever wrote to %q %q, want %q", path, form, got, want)
			}
		}
	}
	// What a list shows of a message without a text leaves out what names them, as it does an email.
	accepted(t, s, "kind", "named", time.Minute, map[string]string{"name": "Ada Lind", "Company": "Boxworks", atWork: "ada@work.example"})
	row := theRow(t, must(t, v.get("/admin/forms/kind"), http.StatusOK), "named")
	if strings.Count(row.words, "ada@work.example") != 1 || !strings.Contains(row.words, "Company Boxworks") || strings.Contains(row.words, atWork) {
		t.Errorf("TAG-AC17 the inbox shows of a message without a text: %q, want the address once, under the name", row.words)
	}
}

// TestWhatCanNotBeReadIsNoAnswerToWhoWrote: where the fields of the form can't be read, the page of a
// message never says that nobody gave an address, and "Reply" writes to nobody else.
func TestWhatCanNotBeReadIsNoAnswerToWhoWrote(t *testing.T) { // TAG-R11, GRD-AC21, E20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepts(t, s, "f1", oneOf(aField(atWork, fields.Email), aField(atHome, fields.Email)))
	accepted(t, s, "f1", "m1", time.Hour, map[string]string{"name": "Ada", atWork: "ada@work.example", atHome: "ada@home.example"})
	v := admin(t, r)
	path := "/admin/forms/f1/submissions/m1"
	if got := hrefs(must(t, v.get(path), http.StatusOK), "Reply"); !slices.Equal(got, []string{"mailto:ada@work.example"}) {
		t.Errorf("TAG-AC17 with everything read \"Reply\" writes to %q", got)
	}
	watchQueries(t, s).eachRefused(v, func() answer { return v.get(path) }, func(where string, a answer) {
		if a.status != http.StatusOK {
			return
		}
		if got := hrefs(a, "Reply"); len(got) > 0 && !slices.Equal(got, []string{"mailto:ada@work.example"}) {
			t.Errorf("TAG-AC17 %s: \"Reply\" writes to %q", where, got)
		}
		if strings.Contains(a.words, "no email address") {
			t.Errorf("TAG-R11 %s: it says that there is no email address, which nobody read", where)
		}
	})
}

// TestTheQuarantineBlocksAndAllowsThePersonsAddress, and offers neither where there is none, or where a
// message from before has two fields that could be it.
func TestTheQuarantineBlocksAndAllowsThePersonsAddress(t *testing.T) { // TAG-AC17, GRD-D23, E20
	t.Parallel()
	r, s := testRouter(t)
	kind := oneOf(aField(atWork, fields.Email))
	people := append(everyPerson(),
		aPerson{"no address in it, from before", kind, map[string]string{atWork: "call me"}, ""},
		aPerson{"two spellings, from before", kind, map[string]string{atWork: "ada@work.example", "WORK EMAIL": "eve@evil.example"}, ""})
	inForms(t, s, people, false, held)
	v := admin(t, r)
	for i, p := range people {
		want := map[string]string{}
		if p.who != "" {
			want = map[string]string{"block": p.who, "allow": p.who}
		}
		heldBothWays(t, v, fmt.Sprintf("/admin/quarantine?sel=m%d", i), func(where string, a answer) {
			if got := senderRules(a); !maps.Equal(got, want) {
				t.Errorf("TAG-AC17 %s: %s blocks and allows %v, want %v", p.what, where, got, want)
			}
			if p.who != "" && sender(a) != p.who {
				t.Errorf("TAG-AC17 %s: %s names %q, want %q", p.what, where, sender(a), p.who)
			}
		})
	}
}

// TestTheSpamCheckKnowsThePersonByTheirField: whoever is let in by a rule is so by the address in that
// field, and by no other place where a stranger can write it.
func TestTheSpamCheckKnowsThePersonByTheirField(t *testing.T) { // TAG-AC17, E20, E18
	t.Parallel()
	const friend, look = "friend@example.org", `<a href="http://offer.example/">look</a>`
	in := newInstall(t)
	anyField := fields.Rules{Any: true, List: oneOf(aField(atWork, fields.Email)).List}
	for i, tc := range []struct {
		what  string
		rules fields.Rules
		sent  []entry
		held  bool
	}{
		{"in the field of the kind Email", oneOf(aField(atWork, fields.Email)), []entry{text(atWork, friend)}, false},
		{"in it, in another spelling", oneOf(aField(atWork, fields.Email)), []entry{text(" work EMAIL", friend)}, false},
		{"in the second of the kind", oneOf(aField(atWork, fields.Email), aField(atHome, fields.Email)), []entry{text(atWork, "eve@evil.example"), text(atHome, friend)}, true},
		{"in the second, the first empty", oneOf(aField(atWork, fields.Email), aField(atHome, fields.Email)), []entry{text(atWork, ""), text(atHome, friend)}, true},
		{"beside email", oneOf(aField(atWork, fields.Email), aField("email", fields.Email)), []entry{text(atWork, friend), text("email", "eve@evil.example")}, true},
		{"beside an empty email", oneOf(aField(atWork, fields.Email), aField("email", fields.Email)), []entry{text(atWork, friend), text("email", "")}, true},
		{"in an email that the form does not have", oneOf(aField(atWork, fields.Email)), []entry{text(atWork, "eve@evil.example"), text("email", friend)}, true},
		{"in a field of the kind Text", oneOf(aField(atWork, fields.Text)), []entry{text(atWork, friend)}, true},
		{"in the name", oneOf(aField(atWork, fields.Email)), []entry{text("name", friend), text(atWork, "eve@evil.example")}, true},
		{"where any field is accepted", anyField, []entry{text(atWork, friend)}, true},
		{"in the email, where any field is accepted", anyField, []entry{text("email", friend)}, false},
	} {
		accepts(t, in.s, "f2", tc.rules)
		for how, as := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts, "as JSON": asAnObject} {
			kind, body := as(append(slices.Clone(tc.sent), text("message", look))...)
			n := i*3 + len(how)%3
			must(t, newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8:50:%x::%x", n, len(how)), "/f/f2", chrome, kind, strings.NewReader(body)), acceptedAs(kind))
			if got, _ := lastOf(t, in.s, "/f/f2"); got.held != tc.held {
				t.Errorf("TAG-AC17 a friend's address %s, sent %s: held %v, want %v", tc.what, how, got.held, tc.held)
			}
		}
	}
}

// acceptedAs is the status of a message that was taken, however it is sent.
func acceptedAs(kind string) int {
	if strings.HasPrefix(kind, "application/json") {
		return http.StatusOK
	}
	return http.StatusFound
}

// TestTheEmailOfAMessageHasThePersonsAddressAfterTheName, before the fields that come by the alphabet.
func TestTheEmailOfAMessageHasThePersonsAddressAfterTheName(t *testing.T) { // TAG-AC17, E20
	t.Parallel()
	f := newFollowed(t, emailTo("me@people.example"))
	n := 0
	for what, tc := range map[string]struct {
		rules fields.Rules
		order []string
	}{
		"of the kind Email": {oneOf(aField("Company", fields.Text), aField(atWork, fields.Email)), []string{"Ada Lind", "ada@work.example", "Boxworks"}},
		"of the kind Text":  {oneOf(aField("Company", fields.Text), aField(atWork, fields.Text)), []string{"Ada Lind", "Boxworks", "ada@work.example"}},
	} {
		accepts(t, f.s, "f1", tc.rules)
		f.writes(url.Values{"name": {"Ada Lind"}, "Company": {"Boxworks"}, atWork: {"ada@work.example"}}) // no text, so that the name is a field
		n++
		all := f.box.Wait(t, n)
		e := all[len(all)-1].Open(t)
		at := -1
		for _, word := range tc.order {
			next := strings.Index(e.Text, word)
			if next <= at {
				t.Errorf("TAG-AC17 %s: %q is not where it belongs, want %q in this order in\n%s", what, word, tc.order, e.Text)
			}
			at = next
		}
	}
}

// TestTheDownloadKeepsAColumnForThePersonsAddress, as it does for an email, where strangers have sent more
// names than there are columns.
func TestTheDownloadKeepsAColumnForThePersonsAddress(t *testing.T) { // TAG-AC17, E20
	t.Parallel()
	in := newInstall(t)
	made := map[string]string{}
	for n := range 210 {
		made[fmt.Sprintf("a%03d", n)] = "x"
	}
	for _, id := range []string{"one", "two"} {
		accepted(t, in.s, "f2", id, 2*time.Hour, made)
	}
	accepted(t, in.s, "f2", "ada", time.Hour, map[string]string{atWork: "ada@work.example"})
	accepts(t, in.s, "f2", oneOf(aField(atWork, fields.Email)))
	rows := in.export("f2")
	if !slices.ContainsFunc(rows, func(row map[string]string) bool { return row[atWork] == "ada@work.example" }) {
		t.Errorf("TAG-AC17 the download has no column %q with the address: of %d messages the last has %q", atWork, len(rows), rows[len(rows)-1]["Other fields"])
	}
}

// ---- what is done for them ----

// TestWhoGaveTheirAddressInAFieldOfTheirOwnGetsTheFreebie by email, and whoever gave none that counts
// gets no email, wherever else an address stands.
func TestWhoGaveTheirAddressInAFieldOfTheirOwnGetsTheFreebie(t *testing.T) { // TAG-AC17, TAG-R11, E20
	t.Parallel()
	g := newGiving(t)
	mails := 0
	for i, p := range everyPerson() {
		accepts(t, g.s, "f1", p.rules)
		own := fmt.Sprintf(".p%d.example", i) // a person of their own each time
		fill := p.typed()
		for name := range fill {
			fill.Set(name, strings.Replace(fill.Get(name), ".example", own, 1))
		}
		message := g.sends(fill)
		if p.who == "" {
			if got := len(g.box.Got()); got != mails {
				t.Errorf("TAG-R11 %s: somebody got an email, whom the owner chose no field for: %q", p.what, g.box.Got()[got-1].To)
				mails = got
			}
			continue
		}
		mails++
		who := strings.Replace(p.who, ".example", own, 1)
		all := g.box.Got()
		if len(all) != mails || len(all[len(all)-1].To) != 1 || all[len(all)-1].To[0] != who {
			t.Errorf("TAG-AC17 %s: %d emails went out, want %d, the last to %s", p.what, len(all), mails, who)
			mails = len(all)
			continue
		}
		givesTheFile(t, g.r, "TAG-AC17 "+p.what, all[len(all)-1].Open(t), "Price list 2027.pdf", priceList)
		_, lines := g.whoGot()
		if line := lineFor(t, "TAG-AC17", lines, who); !strings.Contains(line.person, "Ada Lind") {
			t.Errorf("TAG-AC17 %s: \"Who got it\" says %q", p.what, line.person)
		}
		if says := g.says(message); says == "" {
			t.Errorf("TAG-AC17 %s: the message says nothing of the email", p.what)
		}
	}
}

// TestNothingIsSentForWhatCameBeforeTheKind: a message that was let in before gets nothing later, also
// after the next start. One that is let in now goes by the list of now, and what is no address gets none.
func TestNothingIsSentForWhatCameBeforeTheKind(t *testing.T) { // TAG-R13, TAG-AC17, E20
	t.Parallel()
	g := newGiving(t)
	accepts(t, g.s, "f1", oneOf(aField(atWork, fields.Text)))
	g.sends(url.Values{"name": {"Ada"}, atWork: {"early@work.example"}})
	odd := map[string]string{
		"words": "call me", "two": "a@evil.example, b@evil.example", "header": "ada@work.example\r\nBcc: x@evil.example", "markup": "<b>x</b>@evil.example",
	}
	for id, value := range odd {
		held(t, g.s, "f1", id, time.Hour, map[string]string{"name": id, atWork: value})
	}
	held(t, g.s, "f1", "late", time.Hour, map[string]string{"name": "Ben", atWork: "late@work.example"})
	accepts(t, g.s, "f1", oneOf(aField(atWork, fields.Email)))
	g.startsAgain()
	if got := g.box.Got(); len(got) != 0 {
		t.Errorf("TAG-R13 the kind alone sent %d emails, the first to %q", len(got), got[0].To)
	}
	for id := range odd {
		must(t, g.v.post("/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
	}
	g.settled()
	if got := g.box.Got(); len(got) != 0 {
		t.Errorf("TAG-AC17 what is no address of one person got %d emails, the first to %q", len(got), got[0].To)
	}
	must(t, g.v.post("/admin/quarantine/late/restore", nil), http.StatusSeeOther)
	g.settled()
	g.got("TAG-AC17 let in after the kind was chosen,", "late@work.example", 1)
}

// TestAListThatIsNotInUseHoldsUpNoMessage: a form that accepts any field asks nothing of the list from
// before, also when that can't be read.
func TestAListThatIsNotInUseHoldsUpNoMessage(t *testing.T) { // TAG-R13, E20
	t.Parallel()
	g := newGiving(t)
	accepts(t, g.s, "f1", fields.Rules{Any: true, List: oneOf(aField(atWork, fields.Email)).List})
	g.sql("DROP TABLE form_fields")
	g.asks("Ada", "ada@own.example")
	g.got("TAG-R13", "ada@own.example", 1)
	must(t, g.v.get("/admin/forms/f1"), http.StatusOK)
}

// TestAStepPutsWhoeverGaveTheirAddressInAFieldOfTheirOwnOnTheWaitlist, with its confirmation, and nobody
// else.
func TestAStepPutsWhoeverGaveTheirAddressInAFieldOfTheirOwnOnTheWaitlist(t *testing.T) { // TAG-AC17, TAG-R11, E20
	t.Parallel()
	for _, p := range everyPerson() {
		t.Run(p.what, func(t *testing.T) {
			t.Parallel()
			f := newListed(t, 2)
			accepts(t, f.s, "f1", p.rules)
			id := f.sends(p.typed())
			if p.who == "" {
				f.theLine("TAG-R11", id, 1, 1, "left_out", noAddressThen)
				f.hasOn("TAG-R11", "w1", 2)
				f.wrote("TAG-R11")
				return
			}
			f.theLine("TAG-AC17", id, 1, 1, "done", numberOn(3))
			f.hasOn("TAG-AC17", "w1", 2, "3 "+p.who+" Ada Lind")
			f.wrote("TAG-AC17", p.who+": Hi Ada Lind, you are number 3.")
		})
	}
}

// TestANewStepToTwentyTakesThePersonsAddressForEmail, and only that field. One that is there keeps what
// somebody chose.
func TestANewStepToTwentyTakesThePersonsAddressForEmail(t *testing.T) { // TAG-AC17, TAG-R13, E20
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) { // Twenty takes only so many requests in a minute
		c := newCRM(t)
		c.connects(c.Key)
		for i, p := range everyPerson() {
			form := fmt.Sprint("p", i)
			aForm(t, c.s, form, "Form "+form)
			accepted(t, c.s, form, "m"+form, time.Hour, p.wrote(true)) // where any field is accepted, its names are those of the messages
			accepts(t, c.s, form, p.rules)
			want := ""
			for name, value := range p.gave {
				if value == p.who && value != "" {
					want = name + " to Email"
				}
			}
			if want == "" {
				// The form's own email has its place, though this person left it empty; so has the first of two.
				want = map[string]string{"email beside it, left empty": "email to Email", "two of the kind, the first left empty": atWork + " to Email", "any field, with a list from before": "email to Email"}[p.what]
			}
			got := []string{}
			for _, one := range strings.Split(goes(t, c.v.adds(form, kindNamed(store.StepTwenty))), ", ") {
				if strings.HasSuffix(one, " to Email") {
					got = append(got, one)
				}
			}
			if strings.Join(got, ", ") != want {
				t.Errorf("TAG-AC17 %s: a new step has %q for the address, want %q", p.what, got, want)
			}
		}

		accepts(t, c.s, "f1", oneOf(aField(atWork, fields.Email)))
		c.savesPeople("f1")
		c.saved("TAG-AC17", c.tried("f1", "name=Ada Lind", atWork+"=ada@work.example"))
		c.hasPeople("TAG-AC17", "Ada Lind <ada@work.example>")

		aForm(t, c.s, "kept", "Before")
		accepts(t, c.s, "kept", oneOf(aField(atWork, fields.Text)))
		c.savesPeople("kept")
		accepts(t, c.s, "kept", oneOf(aField(atWork, fields.Email)))
		if got := goes(t, c.opensPeople("kept")); got != "name to Name, message to Note" {
			t.Errorf("TAG-R13 a step from before the kind now has %q: nobody chose that", got)
		}
	})
}

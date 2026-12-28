package main

import (
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The notify address of a form (T30 of phase 3): none, or one that an email can go to. The service
// reads it as whoever signs up types theirs. An install takes any that a mail server could, for
// it has its own. What stops a form from being saved, and that what was typed
// stays, is tested for every field in forms_test.go (wrongForms) and settings_test.go.

const oneAddress = "Type one email address." // where several were typed; isNoAddress is said of a text that is none

// severalAddresses and noAddress are texts that a browser's own field would stop, sent by whatever sends them.
var severalAddresses = map[string]string{
	"two":                      "a@x.example,b@x.example",
	"two with a blank":         "a@x.example, b@x.example",
	"two with a blank alone":   "a@x.example b@x.example",
	"two with a semicolon":     "a@x.example; b@x.example",
	"two in brackets":          "<a@x.example>, <b@x.example>",
	"another in a second line": "a@x.example\r\nBcc: b@x.example",
}

var noAddress = map[string]string{
	"no domain":                   "ada",
	"nobody before the sign":      "@x.example",
	"a sign that nobody sees":     "a\u200bda@x.example",
	"longer than a mailbox's may": strings.Repeat("a", 65) + "@x.example",
}

// ofTheirOwn are addresses that the mail server of an install may know, and that nobody signs up with.
var ofTheirOwn = map[string]string{
	"a host of one word":     "ada@mailhost",
	"this computer":          "root@localhost",
	"in quotes":              `"john doe"@x.example`,
	"a server by its number": "ada@[192.0.2.1]",
}

// addressWrong is what the page says of a text that names no one address.
func addressWrong(typed string) map[string]string {
	says := isNoAddress
	for _, two := range severalAddresses {
		if typed == two {
			says = oneAddress
		}
	}
	return map[string]string{"email_to": says}
}

// onAForm is a place where a notify address is typed: an install, or an organization.
type onAForm struct {
	v       *visitor
	in      func(do func(s *store.Store))
	refuses map[string]string // by what is wrong with it
	takes   map[string]string // what is typed, and what is kept
}

// aBrowserTakes is what a field of the type "email" lets through, from the HTML standard
// ("valid email address"). With anything else in it a browser sends no form.
var aBrowserTakes = regexp.MustCompile("^[a-zA-Z0-9.!#$%&'*+/=?^_`{|}~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$")

// addressField checks the field of the address: a browser checks it and offers a keyboard for it.
// Where a kept value would not get through that, it is a text field with the same keyboard.
func addressField(t *testing.T, at string, page answer, asText bool) {
	t.Helper()
	for _, el := range page.elements {
		if el.name != "input" || el.attr("name") != "email_to" {
			continue
		}
		kind, keys := el.attr("type"), el.attr("inputmode")
		if asText && (kind != "" && kind != "text" || keys != "email") {
			t.Errorf("%s: the field is of the type %q with the keyboard %q, want text with that of an email, for a browser lets nobody save the form otherwise", at, kind, keys)
		}
		if !asText && kind != "email" {
			t.Errorf("%s: the field is of the type %q, want email", at, kind)
		}
		return
	}
	t.Errorf("%s: the page has no field for the address: %.200q", at, page.words)
}

func notifyPlaces(t *testing.T) map[string]onAForm {
	t.Helper()
	r, s := testRouter(t)
	h := theService(t, withContact)
	// Without blanks around it and without a name, the domain in small letters.
	both := map[string]string{
		"":                         "",
		" \t ":                     "",
		"  ada@x.example \u00a0":   "ada@x.example",
		"Ada+news@X.Example":       "Ada+news@x.example",
		"Two <a@x.example>":        "a@x.example",
		"ada@x.example.":           "ada@x.example",
		"иван@почта.example":       "иван@почта.example",
		"o'neil@sub.shop.example ": "o'neil@sub.shop.example",
	}
	install := maps.Clone(both)
	install["Ops <Root@LocalHost>"] = "Root@localhost"
	for _, typed := range ofTheirOwn {
		install[typed] = typed
	}
	refused := maps.Clone(noAddress)
	maps.Copy(refused, severalAddresses)
	service := maps.Clone(refused)
	maps.Copy(service, ofTheirOwn)
	return map[string]onAForm{
		"an install":  {admin(t, r), func(do func(*store.Store)) { do(s) }, refused, install},
		"the service": {h.as(h.ada, h.acme), func(do func(*store.Store)) { h.in(h.acme, do) }, service, both},
	}
}

// has keeps a form that writes to this text, as an older version did whatever it was.
func (o onAForm) has(t *testing.T, id, to string) {
	t.Helper()
	o.in(func(s *store.Store) {
		if err := s.CreateForm(store.Form{ID: id, Name: "Old " + id}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec(support.EmailTo("id = '"+id+"'", to)); err != nil {
			t.Fatal(err)
		}
	})
}

// is the name of a form and whom its emails go to, as they are kept.
func (o onAForm) is(t *testing.T, id string) (name, to string) {
	t.Helper()
	o.in(func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT name, (SELECT coalesce(group_concat(target, ' and '), '') FROM steps WHERE form_id = forms.id AND kind = 'email') FROM forms WHERE id = ?", id).Scan(&name, &to); err != nil {
			t.Fatal(err)
		}
	})
	return name, to
}

func (o onAForm) saves(id, name, to string) answer {
	return o.v.post(o.v.root+"/admin/forms/"+id+"/edit", url.Values{"name": {name}, "email_to": {to}})
}

// TestAFormWritesToOneAddressOrToNobody: a new one and a changed one alike, on an install and on
// the service.
func TestAFormWritesToOneAddressOrToNobody(t *testing.T) { // PAY-AC39, ORG-AC36, GRD-AC26
	t.Parallel()
	for where, o := range notifyPlaces(t) {
		o.has(t, "changed", "old@x.example")
		made := func() (n int) {
			o.in(func(s *store.Store) {
				if err := s.DB().QueryRow("SELECT count(*) FROM forms").Scan(&n); err != nil {
					t.Fatal(err)
				}
			})
			return n
		}
		before := made()
		for what, typed := range o.refuses {
			for page, a := range map[string]answer{
				"/admin/forms/new":          o.v.post(o.v.root+"/admin/forms/new", url.Values{"name": {"zz-new"}, "email_to": {typed}}),
				"/admin/forms/changed/edit": o.saves("changed", "zz-changed", typed),
			} {
				at := "PAY-AC39 " + where + ", " + page + ", " + what
				if a.status != http.StatusOK || a.to != "" {
					t.Errorf("%s: it is answered %d, to %q; want the page again", at, a.status, a.to)
					continue
				}
				saysWhy(t, at, a, addressWrong(typed))
				addressField(t, at, a, false) // no value from before
			}
			if name, to := o.is(t, "changed"); name != "Old changed" || to != "old@x.example" {
				t.Errorf("PAY-AC39 %s, %s: the form is %q and writes to %q, want it as it was", where, what, name, to)
				o.saves("changed", "Old changed", "old@x.example")
			}
		}
		if n := made(); n != before {
			t.Errorf("PAY-AC39 %s: %d forms were made, want none", where, n-before)
		}
		addressField(t, "PAY-AC39 "+where+", a new form", must(t, o.v.get(o.v.root+"/admin/forms/new"), http.StatusOK), false)
		for typed, want := range o.takes {
			must(t, o.saves("changed", "Changed", typed), http.StatusFound)
			if _, to := o.is(t, "changed"); to != want {
				t.Errorf("PAY-AC39 %s: a changed form with %q writes to %q, want %q", where, typed, to, want)
			}
			addressField(t, "PAY-AC39 "+where+", with "+want, must(t, o.v.get(o.v.root+"/admin/forms/changed/edit"), http.StatusOK), want != "" && !aBrowserTakes.MatchString(want))
			a := must(t, o.v.post(o.v.root+"/admin/forms/new", url.Values{"name": {"New"}, "email_to": {typed}}), http.StatusFound)
			if _, to := o.is(t, madeID(a)); to != want {
				t.Errorf("PAY-AC39 %s: a new form with %q writes to %q, want %q", where, typed, to, want)
			}
		}
	}
}

// TestAnOldNotifyAddressStopsNoForm: a value from before, which would not be taken today, stays
// when the rest of the form is saved, and a browser lets the form go. It can be taken off or
// changed to one address, and to no other text that is none.
func TestAnOldNotifyAddressStopsNoForm(t *testing.T) { // PAY-AC39, GRD-AC26, upgrade
	t.Parallel()
	for where, o := range notifyPlaces(t) {
		n := 0
		for what, old := range o.refuses {
			if strings.ContainsAny(old, "\r\n") {
				continue // no field of one line gives that back
			}
			n++
			id := "old-" + string(rune('a'+n))
			at := "PAY-AC39 " + where + ", " + what
			o.has(t, id, old)
			path := o.v.root + "/admin/forms/" + id + "/edit"
			page := must(t, o.v.get(path), http.StatusOK)
			sent := filled(t, page, path)
			if sent.Get("email_to") != old {
				t.Errorf("%s: the page shows %q, want %q", at, sent.Get("email_to"), old)
			}
			addressField(t, at, page, true)
			addressField(t, at+", with no name", must(t, o.saves(id, "", old), http.StatusOK), true)
			sent.Set("name", "Renamed")
			if a := o.v.post(path, sent); a.status != http.StatusFound {
				t.Errorf("%s: unchanged, it is answered %d with %.200q, want it saved", at, a.status, a.words)
			}
			if name, to := o.is(t, id); name != "Renamed" || to != old {
				t.Errorf("%s: the form is %q and writes to %q, want the new name and %q", at, name, to, old)
			}
			saysWhy(t, at+", changed to another", must(t, o.saves(id, "Renamed", old+",c@x.example"), http.StatusOK), map[string]string{"email_to": oneAddress})
			for _, to := range []string{"one@x.example", ""} {
				must(t, o.saves(id, "Renamed", to), http.StatusFound)
				if _, is := o.is(t, id); is != to {
					t.Errorf("%s: changed to %q it writes to %q", at, to, is)
				}
			}
			// What isn't there any more is no old value.
			saysWhy(t, at+", once it was changed", must(t, o.saves(id, "Renamed", old), http.StatusOK), addressWrong(old))
		}
		// A field gives a value back without the blanks around it.
		o.has(t, "blanks", " a@x.example, b@x.example ")
		must(t, o.saves("blanks", "Renamed", "a@x.example, b@x.example"), http.StatusFound)
		if name, to := o.is(t, "blanks"); name != "Renamed" || strings.TrimSpace(to) != "a@x.example, b@x.example" {
			t.Errorf("PAY-AC39 %s: one with blanks around it is %q and writes to %q", where, name, to)
		}
	}
}

// TestNobodyIsBlamedForAnOldAddressThatCanNotBeRead: whether it was changed is not known then, so
// the page says that nothing was saved, and not that the address is wrong.
func TestNobodyIsBlamedForAnOldAddressThatCanNotBeRead(t *testing.T) { // PAY-AC39, GRD-D22
	t.Parallel()
	const old = "a@x.example, b@x.example"
	r, s := testRouter(t)
	o := onAForm{v: admin(t, r), in: func(do func(*store.Store)) { do(s) }}
	o.has(t, "f1", old)
	watchQueries(t, s).eachRefused(o.v, func() answer { return o.saves("f1", "Renamed", old) }, func(where string, a answer) {
		for _, blame := range []string{oneAddress, isNoAddress} {
			if strings.Contains(a.words, blame) {
				t.Errorf("PAY-AC39 %s: the page says %q", where, blame)
			}
		}
		if a.status == http.StatusFound {
			return
		}
		if a.status < 500 {
			t.Errorf("PAY-AC39 %s: %d %.200q, want that it was not saved", where, a.status, a.words)
		}
	})
	if name, to := o.is(t, "f1"); name != "Renamed" || to != old {
		t.Errorf("PAY-AC39 the form is %q and writes to %q", name, to)
	}
}

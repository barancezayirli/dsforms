package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// The notify address of a form (T30 of phase 3): none, or one that an email can go to, read as
// whoever signs up types theirs. What stops a form from being saved, and that what was typed
// stays, is tested for every field in forms_test.go (wrongForms) and settings_test.go.

const oneAddress = "Type one email address."

// notOneAddress are texts that a browser's own field would stop, sent by whatever sends them.
var notOneAddress = map[string]string{
	"two":                         "a@x.example,b@x.example",
	"two with a blank":            "a@x.example, b@x.example",
	"two with a semicolon":        "a@x.example; b@x.example",
	"two in brackets":             "<a@x.example>, <b@x.example>",
	"no domain":                   "ada",
	"a domain of one word":        "ada@mailhost",
	"nobody before the sign":      "@x.example",
	"a second line":               "a@x.example\r\nBcc: b@x.example",
	"a sign that nobody sees":     "a\u200bda@x.example",
	"in quotes":                   `"john doe"@x.example`,
	"longer than a mailbox's may": strings.Repeat("a", 65) + "@x.example",
}

// onAForm is a place where a notify address is typed: an install, or an organization.
type onAForm struct {
	v  *visitor
	in func(do func(s *store.Store))
}

func notifyPlaces(t *testing.T) map[string]onAForm {
	t.Helper()
	r, s := testRouter(t)
	h := theService(t, withContact)
	return map[string]onAForm{
		"an install":  {admin(t, r), func(do func(*store.Store)) { do(s) }},
		"the service": {h.as(h.ada, h.acme), func(do func(*store.Store)) { h.in(h.acme, do) }},
	}
}

// has keeps a form that writes to this text, as an older version did whatever it was.
func (o onAForm) has(t *testing.T, id, to string) {
	t.Helper()
	o.in(func(s *store.Store) {
		if err := s.CreateForm(store.Form{ID: id, Name: "Old " + id}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.DB().Exec("UPDATE forms SET email_to = ? WHERE id = ?", to, id); err != nil {
			t.Fatal(err)
		}
	})
}

// is the name of a form and whom it writes to, as they are kept.
func (o onAForm) is(t *testing.T, id string) (name, to string) {
	t.Helper()
	o.in(func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT name, email_to FROM forms WHERE id = ?", id).Scan(&name, &to); err != nil {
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
		for what, typed := range notOneAddress {
			for page, a := range map[string]answer{
				"/admin/forms/new":          o.v.post(o.v.root+"/admin/forms/new", url.Values{"name": {"zz-new"}, "email_to": {typed}}),
				"/admin/forms/changed/edit": o.saves("changed", "zz-changed", typed),
			} {
				at := "PAY-AC39 " + where + ", " + page + ", " + what
				if a.status != http.StatusOK || a.to != "" {
					t.Errorf("%s: it is answered %d, to %q; want the page again", at, a.status, a.to)
					continue
				}
				saysWhy(t, at, a, map[string]string{"email_to": oneAddress})
			}
			if name, to := o.is(t, "changed"); name != "Old changed" || to != "old@x.example" {
				t.Errorf("PAY-AC39 %s, %s: the form is %q and writes to %q, want it as it was", where, what, name, to)
				o.saves("changed", "Old changed", "old@x.example")
			}
		}
		if n := made(); n != before {
			t.Errorf("PAY-AC39 %s: %d forms were made, want none", where, n-before)
		}
		// Read as at the sign-up: without blanks around it and without a name, the domain in small letters.
		for typed, want := range map[string]string{
			"":                         "",
			" \t ":                     "",
			"  ada@x.example \u00a0":   "ada@x.example",
			"Ada+news@X.Example":       "Ada+news@x.example",
			"Two <a@x.example>":        "a@x.example",
			"ada@x.example.":           "ada@x.example",
			"иван@почта.example":       "иван@почта.example",
			"o'neil@sub.shop.example ": "o'neil@sub.shop.example",
		} {
			must(t, o.saves("changed", "Changed", typed), http.StatusFound)
			if _, to := o.is(t, "changed"); to != want {
				t.Errorf("PAY-AC39 %s: a changed form with %q writes to %q, want %q", where, typed, to, want)
			}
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
		for what, old := range notOneAddress {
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
			for _, el := range page.elements {
				if el.name == "input" && el.attr("name") == "email_to" && el.attr("type") == "email" {
					t.Errorf("%s: the field is of a type that a browser checks, so it lets nobody save the form", at)
				}
			}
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
			saysWhy(t, at+", once it was changed", must(t, o.saves(id, "Renamed", old), http.StatusOK), map[string]string{"email_to": oneAddress})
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
	o := onAForm{admin(t, r), func(do func(*store.Store)) { do(s) }}
	o.has(t, "f1", old)
	watchQueries(t, s).eachRefused(o.v, func() answer { return o.saves("f1", "Renamed", old) }, func(where string, a answer) {
		if strings.Contains(a.words, oneAddress) {
			t.Errorf("PAY-AC39 %s: the page says %q", where, oneAddress)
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

package twenty_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// TestALookThatNeverReachesItsEndMakesNothing: more people who look alike than we go through
// is not "there is none". Whoever took it for that would make a second contact, or give up on
// somebody who was deleted.
func TestALookThatNeverReachesItsEndMakesNothing(t *testing.T) { // ACT-R8
	each(t, map[string]struct {
		kind, filter string
		only         twentytest.Version // the one that asks this, "" for both
	}{
		"people":              {people, "emails.primaryEmail[ilike]", ""},
		"people, the deleted": {people, "deletedAt[is]", twentytest.Old},
	}, func(t *testing.T, d *driver, row struct {
		kind, filter string
		only         twentytest.Version
	}) {
		if row.only != "" && row.only != d.Version() {
			return
		}
		was := 0
		if row.filter == "deletedAt[is]" {
			d.Delete(people, d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}}))
			was = 1
		}
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			filter := r.Query.Get("filter")
			if r.Path != "/rest/"+row.kind || r.Writes() || !strings.Contains(filter, row.filter) || strings.Contains(filter, "id[eq]") {
				return nil
			}
			return twentytest.Page(200, text, `{"data":{"`+row.kind+`":[]},"pageInfo":{"endCursor":"more","hasNextPage":true}}`)
		}
		_, err := d.save(grace("m1"))
		d.ends("a look without an end", err, "failed")
		d.count("a look without an end", row.kind, 0)
		d.count("a look without an end", notes, 0)
		if gone := len(d.Gone(people)); gone != was {
			t.Errorf("ACT-R8 %d are deleted, want %d", gone, was)
		}
		if asked := len(d.Requests()); asked > 60 {
			t.Errorf("ACT-R8 it asked %d times", asked)
		}
	})
}

// TestACompanyThatCantBeSettledCostsOnlyTheCompany: more names look like the typed one than are
// worth going through. The person and the note are there, the run says so, at each try, and it
// takes few of the 60 requests that there are in a minute. What was typed stands in the note,
// behind the name of its field.
func TestACompanyThatCantBeSettledCostsOnlyTheCompany(t *testing.T) { // ACT-AC17, ACT-R8, design E22, E63
	type row struct {
		there        bool   // the person is
		label, phone string // of the company's field, and what is typed as a phone
		inNote       []string
	}
	const good = "+31 6 1234 5678"
	each(t, map[string]row{
		"somebody new":                 {false, "Your firm", good, []string{"Your firm", "Acme"}},
		"somebody who is there":        {true, "Your firm", good, []string{"Your firm", "Acme"}},
		"a field without a name":       {false, "", good, []string{"Company", "Acme"}},
		"a zero character in the name": {false, "Your\x00 firm", good, []string{"Your firm", "Acme"}},
		"beside a refused phone":       {false, "Your firm", "call me", []string{"Your firm", "Acme", "Phone", "call me"}},
		"beside a phone nobody has":    {true, "", "+31 6 9999 9999", []string{"Company", "Acme", "Phone", "+31 6 9999 9999"}},
	}, func(t *testing.T, d *driver, row row) {
		d.Refuse("+31699999999")
		if row.there {
			d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}})
		}
		d.Before = func(r twentytest.Request) http.HandlerFunc {
			if r.Path != "/rest/companies" || r.Writes() {
				return nil
			}
			return twentytest.Page(200, text, `{"data":{"companies":[]},"pageInfo":{"endCursor":"more","hasNextPage":true}}`)
		}
		p := grace("m1")
		p.CompanyLabel = row.label
		p.More = append(p.More, more(phones, "Phone", row.phone))
		var refused []string
		if row.phone != good {
			refused = []string{"Phone"}
		}
		// Twenty does not say which value it refuses: each of the three empty fields then has a
		// look and a change of its own.
		most := 20
		if row.there && refused != nil {
			most += 3 * 2
		}
		first := ""
		for range 2 {
			d.Forget()
			if saved := d.saves(p); !saved.NoCompany || !slices.Equal(saved.Refused, refused) {
				t.Errorf("ACT-AC17 the run says %+v, want that the company could not be settled, and that %q are refused", saved, refused)
			}
			if asked := len(d.Requests()); asked > most {
				t.Errorf("ACT-AC17 it asked %d times, want %d at most", asked, most)
			}
			d.count("a company that can't be settled", companies, 0)
			d.texts("a company that can't be settled", d.the(people), map[string]string{"name.firstName": "Grace", "jobTitle": "Admiral", "emails.primaryEmail": "grace@example.com", "companyId": ""})
			d.keeps("Hello from m1", row.inNote...)
			d.count("a company that can't be settled", links, 1)
			said := d.NoteText(d.the(notes))
			if n := strings.Count(said, "Acme"); n != 1 || strings.Contains(said, "\x00") {
				t.Errorf("ACT-R8 the note has the company %d times: %q", n, said)
			}
			if first == "" {
				first = said
			}
			if said != first {
				t.Errorf("ACT-AC18 a second try makes the note %q of %q", said, first)
			}
		}

		// Once it can be settled it is linked, and is no word in the note.
		d.calm()
		p.Message, p.Note = "m2", "Hello from m2"
		if saved := d.saves(p); saved.NoCompany {
			t.Error("ACT-AC17 the run says that a company that was settled was not")
		}
		d.texts("a company that is settled", d.the(people), map[string]string{"companyId": d.the(companies).ID()})
		for _, n := range d.Live(notes) {
			if said := d.NoteText(n); strings.Contains(said, "m2") && strings.Contains(said, "Acme") {
				t.Errorf("ACT-R8 the company is linked, and stands in the note too: %q", said)
			}
		}
	})
}

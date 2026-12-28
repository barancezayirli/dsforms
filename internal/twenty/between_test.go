package twenty_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// howFound is a field of one's own.
var howFound = twenty.Field{Name: "howFound", Label: "How found", Type: "TEXT"}

// TestWhatAColleagueWritesBetweenAnyTwoRequestsStays: before each request of a save in turn, into
// each field that we fill, also while the values are tried one by one after a refusal. Twenty has
// no way to say "only if it is empty", so one moment is left: between the look at the person
// and the write that follows at once. A write that follows anything else has no such excuse.
func TestWhatAColleagueWritesBetweenAnyTwoRequestsStays(t *testing.T) { // ACT-AC17, ACT-R8, design D11, E22
	type row struct {
		ready   func(*driver)
		to      func(navy string) record // what the colleague writes
		is      map[string]string        // as it stands then; "companyId" is the company Navy
		refused bool                     // one of our values is
	}
	writes := map[string]row{
		"a first name":       {to: func(string) record { return record{"name": record{"firstName": "Amazing", "lastName": ""}} }, is: map[string]string{"name.firstName": "Amazing", "name.lastName": ""}},
		"a last name":        {to: func(string) record { return record{"name": record{"firstName": "", "lastName": "Murray"}} }, is: map[string]string{"name.firstName": "", "name.lastName": "Murray"}},
		"a role":             {to: func(string) record { return record{"jobTitle": "Countess"} }, is: map[string]string{"jobTitle": "Countess"}},
		"a phone":            {to: func(string) record { return record{"phones": record{"primaryPhoneNumber": "+31 20 123 4567"}} }, is: map[string]string{"phones.primaryPhoneNumber": "201234567"}},
		"a phone of our own": {to: func(string) record { return record{"whatsapp": record{"primaryPhoneNumber": "+31 20 123 4567"}} }, is: map[string]string{"whatsapp.primaryPhoneNumber": "201234567"}},
		"a text of our own":  {to: func(string) record { return record{"howFound": "at a fair"} }, is: map[string]string{"howFound": "at a fair"}},
		"a company":          {to: func(navy string) record { return record{"companyId": navy} }, is: map[string]string{"companyId": "Navy"}},
	}
	who := map[string]func(*driver){
		"new":   func(*driver) {},
		"there": func(d *driver) { d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}}) },
		"deleted": func(d *driver) {
			d.Delete(people, d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}}))
		},
	}
	all := map[string]row{}
	for what, w := range writes {
		for is, ready := range who {
			w.ready, w.refused = ready, false
			all[what+", somebody "+is] = w
			w.refused = true
			all[what+", somebody "+is+", and a value is refused"] = w
		}
	}
	each(t, all, func(t *testing.T, d *driver, row row) {
		wrote, reached := 0, true
		for n := 1; reached; n++ {
			if n > 60 {
				t.Fatal("ACT-AC17 a save has no end")
			}
			d := drive(t, d.Version())
			d.AddField(twentytest.Field{Name: "whatsapp", Label: "WhatsApp", Type: "PHONES"})
			d.AddField(twentytest.Field{Name: "howFound", Label: "How found", Type: "TEXT"})
			d.Refuse("+31699999999")
			navy := d.Add(companies, record{"name": "Navy"})
			row.ready(d)
			p := grace("m1")
			want := map[string]string{"name.firstName": "Grace", "name.lastName": "Hopper", "jobTitle": "Admiral", "phones.primaryPhoneNumber": "612345678",
				"whatsapp.primaryPhoneNumber": "612345678", "howFound": "a friend", "companyId": "Acme"}
			phone := "+31 6 1234 5678"
			if row.refused {
				phone, want["phones.primaryPhoneNumber"] = "+31 6 9999 9999", ""
			}
			p.More = append(p.More, more(phones, "Phone", phone), more(whatsapp, "App", "+31 6 1234 5678"), more(howFound, "Found us", "a friend"))

			d.Forget()
			var before twentytest.Request
			did := ""
			reached = false
			d.Before = func(r twentytest.Request) http.HandlerFunc {
				justRead := before.Method == http.MethodGet && strings.HasPrefix(before.Path, "/rest/people")
				before = r
				if r.N != n {
					return nil
				}
				reached = true
				if living := d.Live(people); len(living) == 1 && !(r.Method == http.MethodPatch && justRead) {
					d.Change(people, living[0].ID(), row.to(navy))
					did = r.Method + " " + r.Path
				}
				return nil
			}
			d.saves(p)
			if did != "" {
				wrote++
				for field, text := range row.is {
					want[field] = text
				}
			}
			names := map[string]string{"": ""}
			acmes := 0
			for _, c := range d.Live(companies) {
				names[c.ID()] = c.Text("name")
				if c.Text("name") == "Acme" {
					acmes++
				}
			}
			is := d.the(people)
			is["companyId"] = names[is.Text("companyId")]
			d.texts("a colleague wrote before "+did, is, want)
			if acmes > 1 || acmes == 0 && want["companyId"] == "Acme" {
				t.Errorf("ACT-AC17 there are %d companies Acme", acmes)
			}
			d.count("a colleague wrote before "+did, notes, 1)
			d.count("a colleague wrote before "+did, links, 1)
			if t.Failed() {
				return
			}
		}
		if wrote < 4 {
			t.Errorf("ACT-AC17 a colleague wrote at %d moments, want more", wrote)
		}
	})
}

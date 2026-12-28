package twenty_test

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// The company that a visitor typed: one of exactly that name, or a new one, and only for who
// has none.

// theOthers are companies that a careless look for one of names would find instead.
var theOthers = []string{"Acme", "Acme Incorporated", "X", "Y", "Acmes Inc", "Acme; Inc", "Acmex", "Say Xhi", "back/slash", "a_b"}

// names are what visitors type as their company.
var names = []string{
	"%", "_", "%%%", "Acme, Inc", "Acme)", "(Acme", "Acme (EU)", `Say "hi"`, `",' both, (`, "O'Hara", `back\slash`, `slash\`, "a:b", "[x]", `] [ , ) "`,
	`x",name[eq]:"Acme`, "ab%", "Ünited", "日本", "+1 & co", "=1+1", "<b>Bold</b>", "\u202eemcA", "Acme\nInc",
}

// TestACompanyIsOneOfExactlyThatName, or a new one of that name.
func TestACompanyIsOneOfExactlyThatName(t *testing.T) { // ACT-AC17, design E22
	all := map[string]string{}
	for _, name := range names {
		all[fmt.Sprintf("%q", name)] = name
	}
	each(t, all, func(t *testing.T, d *driver, name string) {
		for _, other := range theOthers {
			d.Add(companies, record{"name": other})
		}
		p := grace("m1")
		p.Company = name
		d.saves(p)
		all := d.Live(companies)
		if len(all) != len(theOthers)+1 || all[len(theOthers)].Text("name") != name {
			t.Fatalf("ACT-AC17 there are the companies %v, want a new one with the name %q", all, name)
		}
		made := all[len(theOthers)].ID()
		d.texts("a new company", d.the(people), map[string]string{"companyId": made})

		// Somebody else types it too.
		p = grace("m2")
		p.Email.Text, p.Company = "ada@example.com", name
		d.saves(p)
		d.count("the same name again", companies, len(theOthers)+1)
		d.texts("the same name again", d.Live(people)[1], map[string]string{"companyId": made})
	})
}

// TestCapitalsAndBlanksAroundAreTheSameCompany, there and here, and nothing else is.
func TestCapitalsAndBlanksAroundAreTheSameCompany(t *testing.T) { // ACT-AC17, design E22
	each(t, map[string]struct {
		there, typed string
		same         bool
	}{
		"other capitals":       {"ACME, inc", "Acme, Inc", true},
		"capitals of a sign":   {"MÜNCHEN AG", "münchen ag", true},
		"blanks there":         {"  Acme, Inc \t", "Acme, Inc", true},
		"blanks here":          {"Acme, Inc", " \tAcme, Inc \n", true},
		"blanks and capitals":  {" acme) ", "ACME)", true},
		"another sign":         {"Acme. Inc", "Acme, Inc", false},
		"more blanks inside":   {"Acme  Inc", "Acme Inc", false},
		"a word behind it":     {"Acme Inc", "Acme", false},
		"a word before it":     {"The Acme", "Acme", false},
		"a sign without a dot": {"Munchen", "München", false},
	}, func(t *testing.T, d *driver, row struct {
		there, typed string
		same         bool
	}) {
		there := d.Add(companies, record{"name": row.there})
		p := grace("m1")
		p.Company = row.typed
		d.saves(p)
		want := 2
		if row.same {
			want = 1
		}
		d.count(fmt.Sprintf("%q beside %q", row.typed, row.there), companies, want)
		if linked := d.the(people).Text("companyId"); (linked == there) != row.same || linked == "" {
			t.Errorf("ACT-AC17 %q beside %q: the person has the company %q; the one that was there is %s", row.typed, row.there, linked, there)
		}
	})
}

// TestOfSeveralCompaniesOfANameTheOldestIsLinked, and none that was deleted.
func TestOfSeveralCompaniesOfANameTheOldestIsLinked(t *testing.T) { // ACT-AC17, design E22
	both(t, func(t *testing.T, d *driver) {
		gone := d.Add(companies, record{"name": "Acme"})
		oldest := d.Add(companies, record{"name": "ACME"})
		d.Add(companies, record{"name": "Acme"})
		d.Add(companies, record{"name": "acme"})
		d.Delete(companies, gone)
		d.saves(grace("m1"))
		d.count("several of a name", companies, 3)
		d.texts("several of a name", d.the(people), map[string]string{"companyId": oldest})
	})
}

// TestACompanyIsFoundAmongManyThatLookLikeIt: more than one page of Twenty's has.
func TestACompanyIsFoundAmongManyThatLookLikeIt(t *testing.T) { // ACT-AC17, design E22
	both(t, func(t *testing.T, d *driver) {
		for i := range 250 {
			d.Add(companies, record{"name": string(rune('一' + i))})
		}
		there := d.Add(companies, record{"name": "%"})
		p := grace("m1")
		p.Company = "%"
		d.saves(p)
		d.count("a percent sign", companies, 251)
		d.texts("a percent sign", d.the(people), map[string]string{"companyId": there})
	})
}

// TestWhoHasACompanyKeepsIt: the other one is neither looked for nor made.
func TestWhoHasACompanyKeepsIt(t *testing.T) { // ACT-AC17, design E22
	both(t, func(t *testing.T, d *driver) {
		theirs := d.Add(companies, record{"name": "Navy"})
		d.Add(companies, record{"name": "Acme"})
		d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}, "companyId": theirs})
		d.Forget()
		for _, name := range []string{"Acme", "Another Inc"} {
			p := grace("m-" + name)
			p.Company = name
			d.saves(p)
		}
		d.texts("who has a company", d.the(people), map[string]string{"companyId": theirs})
		d.count("who has a company", companies, 2)
		for _, r := range d.Requests() {
			if r.Path == "/rest/companies" {
				t.Errorf("ACT-AC17 a company is looked for or made: %s %s %s", r.Method, r.Query.Encode(), r.Body)
			}
		}
	})
}

// TestWhoseCompanyWasDeletedHasNone, though Twenty still gives its id, and gets the one that
// they typed.
func TestWhoseCompanyWasDeletedHasNone(t *testing.T) { // ACT-AC17, design E22
	both(t, func(t *testing.T, d *driver) {
		theirs := d.Add(companies, record{"name": "Navy"})
		d.Add(people, record{"emails": record{"primaryEmail": "grace@example.com"}, "companyId": theirs})
		d.Delete(companies, theirs)
		d.saves(grace("m1"))
		d.texts("a deleted company", d.the(people), map[string]string{"companyId": d.the(companies).ID()})
		d.texts("a deleted company", d.the(companies), map[string]string{"name": "Acme"})
	})
}

// TestWithoutACompanyInTheFormNoneIsLookedFor.
func TestWithoutACompanyInTheFormNoneIsLookedFor(t *testing.T) { // ACT-AC17, design D11
	both(t, func(t *testing.T, d *driver) {
		d.Add(companies, record{"name": " "})
		for _, typed := range []string{"", " \t\n "} {
			p := grace("m" + typed)
			p.Company = typed
			d.saves(p)
		}
		d.texts("no company", d.the(people), map[string]string{"companyId": ""})
		for _, r := range d.Requests() {
			if strings.HasPrefix(r.Path, "/rest/companies") {
				t.Errorf("ACT-AC17 a company is asked for: %s %s %s", r.Method, r.Query.Encode(), r.Body)
			}
		}
	})
}

// TestAColleagueWhoMakesTheCompanyGoneMeanwhile: the same on both versions, though one says
// 400 and the other 500, and the next try is done.
func TestAColleagueWhoMakesTheCompanyGoneMeanwhile(t *testing.T) { // ACT-AC18
	t.Parallel()
	for _, kind := range []string{companies, people, notes} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			ends := map[string]map[string]bool{}
			for name, version := range twentytest.Versions {
				ends[name] = map[string]bool{}
				d := drive(t, version)
				for _, r := range d.steppedBy(grace("m1")) {
					d := drive(t, version)
					// Right before the request that points to it, it is destroyed.
					d.at(r.N, func() http.HandlerFunc {
						if all := d.Live(kind); len(all) == 1 {
							d.Destroy(kind, all[0].ID())
						}
						return nil
					})
					_, err := d.save(grace("m1"))
					ends[name][fmt.Sprintf("%s %s: %s", r.Method, strings.Split(r.Path, "/")[2], outcome(err))] = true
					if got := outcome(err); got != "saved" && got != "failed" && got != "away" {
						t.Errorf("ACT-AC18 %s, gone before request %d: it ends as %q (%v)", name, r.N, got, err)
					}
					d.calm()
					d.saves(grace("m1"))
					d.count("after the next try", people, 1)
					d.count("after the next try", notes, 1)
				}
			}
			if !maps.Equal(ends["today's"], ends["1.17"]) {
				t.Errorf("ACT-AC18 with one of the %s gone, today's ends as %v, and 1.17 as %v", kind, ends["today's"], ends["1.17"])
			}
		})
	}
}

// steppedBy are the requests of one save, on a Twenty of its own.
func (d *driver) steppedBy(p twenty.Person) []twentytest.Request {
	d.t.Helper()
	other := drive(d.t, d.Version())
	other.saves(p)
	return other.Requests()
}

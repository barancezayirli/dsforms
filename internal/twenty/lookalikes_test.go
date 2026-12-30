package twenty_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// Twenty is asked for an address with a pattern, which finds others too: "gra_ce@" finds
// "graxce@". Those are other people.

// alike are n addresses that the pattern of "g_a_e@example.com" finds, from the first-th on.
func alike(first, n int) (all []string) {
	for i := first; i < first+n; i++ {
		all = append(all, "g"+string(rune('a'+i/26))+"a"+string(rune('a'+i%26))+"e@example.com")
	}
	return all
}

// TestSomebodyWhoseAddressLooksAlikeIsNeverTakenForWhoWrote, not put back and not changed:
// among the living, among the deleted, and with who wrote behind more than two pages of them.
func TestSomebodyWhoseAddressLooksAlikeIsNeverTakenForWhoWrote(t *testing.T) { // ACT-AC17, ACT-R8, design E20
	type row struct {
		typed           string
		living, deleted []string // who looks alike
		who             string   // whether who wrote is there: "", "living" or "deleted"
	}
	const g = "g_a_e@example.com"
	each(t, map[string]row{
		"one living":                           {"gra_ce@example.com", []string{"graxce@example.com"}, nil, ""},
		"one deleted":                          {"gra_ce@example.com", nil, []string{"graxce@example.com"}, ""},
		"one of each":                          {"gra_ce@example.com", []string{"graxce@example.com"}, []string{"grayce@example.com"}, ""},
		"a percent sign, one of each":          {"gra%ce@example.com", []string{"gra_ce@example.com"}, []string{"grayce@example.com"}, ""},
		"an apostrophe, one of each":           {"o'hara@example.com", []string{"oxhara@example.com"}, []string{"o_hara@example.com"}, ""},
		"beside the one who wrote":             {"gra_ce@example.com", []string{"graxce@example.com"}, []string{"grayce@example.com"}, "living"},
		"beside the one who wrote, deleted":    {"gra_ce@example.com", []string{"graxce@example.com"}, []string{"grayce@example.com"}, "deleted"},
		"pages of living":                      {g, alike(0, 450), nil, ""},
		"pages of living before who wrote":     {g, alike(0, 450), nil, "living"},
		"pages of deleted":                     {g, nil, alike(0, 450), ""},
		"pages of deleted before who wrote":    {g, nil, alike(0, 450), "deleted"},
		"pages of both before who was deleted": {g, alike(0, 220), alike(300, 220), "deleted"},
	}, func(t *testing.T, d *driver, row row) {
		theirs := d.Add(companies, record{"name": "Navy"})
		others := map[string]bool{}
		add := func(address string) string {
			id := d.Add(people, record{"emails": record{"primaryEmail": address}, "jobTitle": "Captain", "companyId": theirs})
			others[id] = true
			return id
		}
		for _, address := range row.living {
			add(address)
		}
		for _, address := range row.deleted {
			d.Delete(people, add(address))
		}
		was := ""
		if row.who != "" {
			was = d.Add(people, record{"name": record{"firstName": "Amazing"}, "emails": record{"primaryEmail": row.typed}})
		}
		if row.who == "deleted" {
			d.Delete(people, was)
		}
		// them are the others, whole, as they stand among the living and the deleted.
		them := func() (living, deleted []record) {
			for _, r := range d.Live(people) {
				if others[r.ID()] {
					living = append(living, r)
				}
			}
			for _, r := range d.Gone(people) {
				if others[r.ID()] {
					deleted = append(deleted, r)
				}
			}
			return living, deleted
		}
		living, deleted := them()
		if len(living) != len(row.living) || len(deleted) != len(row.deleted) {
			t.Fatalf("ACT-AC17 %d living and %d deleted look alike, so this tests nothing", len(living), len(deleted))
		}

		p, again := grace("m1"), grace("m2")
		p.Email.Text, again.Email.Text = row.typed, row.typed
		d.saves(p)
		d.saves(p)
		d.saves(again)

		if l, g := them(); !reflect.DeepEqual(l, living) || !reflect.DeepEqual(g, deleted) {
			t.Errorf("ACT-AC17 who only looks alike is changed: %d of %d are living, and %d of %d deleted, or one has other values", len(l), len(living), len(g), len(deleted))
		}
		var wrote []record
		for _, r := range d.Live(people) {
			if !others[r.ID()] {
				wrote = append(wrote, r)
			}
		}
		if len(wrote) != 1 {
			t.Fatalf("ACT-R8 who wrote is %d contacts, want one: %v", len(wrote), wrote)
		}
		want := map[string]string{"emails.primaryEmail": row.typed, "name.firstName": "Grace", "name.lastName": "Hopper", "jobTitle": "Admiral"}
		if row.who == "living" || row.who == "deleted" && d.Version() == twentytest.Old {
			want["id"], want["name.firstName"], want["name.lastName"] = was, "Amazing", ""
		}
		d.texts("who wrote", wrote[0], want)
		d.noted("who wrote", wrote[0].ID(), "Hello from m1", "Hello from m2")
	})
}

// TestWhoLooksAlikeIsNotPutBackForWhomAColleagueDeleted: the contact of a first try that was cut
// off is deleted, so the run is done, whoever else was deleted before.
func TestWhoLooksAlikeIsNotPutBackForWhomAColleagueDeleted(t *testing.T) { // ACT-R8, ACT-AC18, design E18
	both(t, func(t *testing.T, d *driver) {
		d.Delete(people, d.Add(people, record{"emails": record{"primaryEmail": "graxce@example.com"}}))
		p := grace("m1")
		p.Email.Text = "gra_ce@example.com"
		d.After = func(twentytest.Request) http.HandlerFunc {
			if len(d.Live(people)) == 1 {
				return twentytest.Lost
			}
			return nil
		}
		if _, err := d.save(p); err == nil {
			t.Fatal("ACT-R8 nothing was cut off")
		}
		d.Delete(people, d.the(people).ID())
		d.calm()
		before := d.Gone(people)
		d.saves(p)
		d.count("whom a colleague deleted", people, 0)
		d.count("whom a colleague deleted", notes, 0)
		if after := d.Gone(people); !reflect.DeepEqual(after, before) || strings.Contains(d.sent(), "upsert") {
			t.Errorf("ACT-R8 the deleted are %v, want them as they were, %v; it sent\n%s", after, before, d.sent())
		}
	})
}

// TestAnInstallsAddressWithABracketIsFoundAgain: an install takes an address in quotes, which can
// have any sign in it, and 1.17 refuses to look for a bracket as it is. Today's Twenty takes no
// such address, so it stands in the note. An install's Twenty is one on this computer, since an
// open guard has no network of the test's own.
func TestAnInstallsAddressWithABracketIsFoundAgain(t *testing.T) { // ACT-AC17, ACT-R8, design E63
	each(t, map[string]string{"one that closes": `"gra)ce"@example.com`, "one that opens": `"gra(ce"@example.com`}, func(t *testing.T, d *driver, typed string) {
		home := httptest.NewServer(d.Handler())
		defer home.Close()
		c := twenty.New(reach.Guard{Open: true}, home.URL, d.Key, d.now)
		for _, message := range []string{"m1", "m2"} {
			p := grace(message)
			p.Email.Text = typed
			saved, err := c.Save(d.ctx, p)
			if err != nil {
				t.Fatalf("ACT-R8 the message %s is not saved: %v", message, err)
			}
			if in := slices.Equal(saved.Refused, []string{"Your email"}); in != (d.Version() == twentytest.Today) {
				t.Errorf("ACT-R8 the run says that %q stand in the note", saved.Refused)
			}
		}
		if d.Version() == twentytest.Old {
			d.texts("an address in quotes", d.the(people), map[string]string{"emails.primaryEmail": typed})
			d.noted("an address in quotes", d.the(people).ID(), "Hello from m1", "Hello from m2")
		}
	})
}

// TestManyWhoLookAlikeCostNoMoreCalls: "_" and "%" are signs of an address that anybody may type. In a filter
// of Twenty's they stand for others, but not behind a "\".
func TestManyWhoLookAlikeCostNoMoreCalls(t *testing.T) { // ACT-AC17, ACT-AC20, design E17, E20
	each(t, map[string]string{"an underscore": "g_a_e@example.com", "a percent sign": "g%a%e@example.com"}, func(t *testing.T, d *driver, typed string) {
		for _, address := range alike(0, 450) {
			d.Add(people, record{"emails": record{"primaryEmail": address}})
		}
		asks := func(message, address string) int {
			d.Forget()
			d.saves(twenty.Person{Message: message, Title: "Contact", Name: "Grace Hopper", Email: twenty.Typed{Label: "email", Text: address}, Note: "Hello."})
			return len(d.Requests())
		}
		alone := asks("m1", "nobody@example.com")
		if beside := asks("m2", typed); beside != alone {
			t.Errorf("ACT-AC20 for %s, beside 450 like it, Twenty is asked %d times, and %d times for an address that none is like", typed, beside, alone)
		}
	})
}

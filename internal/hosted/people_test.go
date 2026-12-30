package hosted

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/google/uuid"
)

// How many invites go out (ORG-D17: our mail server writes to addresses that somebody else
// typed), and the addresses of those who are out of an organization.

const (
	atOnceToOne = 3
	oneMoreIn   = 4 * time.Hour
	aDay        = 20
)

// invited asks for an invite, and fails unless it is let through or refused in words.
func (p *pages) invited(what, organization, by, email string, want bool) {
	p.t.Helper()
	_, said := p.a.takeInvite(organization, by, email)
	if want != (said == "") {
		p.t.Errorf("ORG-AC11 %s: it answers %q, want it let through: %v", what, said, want)
	}
	if said != "" && (!strings.HasSuffix(said, ".") || strings.Contains(said, email) || strings.Contains(strings.ToLower(said), "account")) {
		p.t.Errorf("ORG-AC11 %s: %q is no sentence for the page, or tells of the address", what, said)
	}
}

func TestInvitesToOneAddressAreSlowed(t *testing.T) { // ORG-AC11, ORG-D17
	t.Parallel()
	p := open(t)
	const to = "Ivy@people.example"
	for i := range atOnceToOne { // from another organization each time, and by another person
		p.invited(fmt.Sprint("invite ", i+1), fmt.Sprint("org", i), fmt.Sprint("person", i), to, true)
	}
	for _, spelled := range []string{to, "IVY@PEOPLE.EXAMPLE", " ivy@people.example. ", "Ivy <ivy@people.example>"} {
		p.invited("one more to "+spelled, "org9", "person9", spelled, false)
	}
	p.invited("one to another address", "org9", "person9", "jon@people.example", true)
	p.later(oneMoreIn - time.Minute)
	p.invited("before the four hours are over", "org9", "person9", to, false)
	p.later(2 * time.Minute)
	p.invited("after four hours", "org9", "person9", to, true)
	p.invited("and one more", "org9", "person9", to, false)

	// It is a count of its own: what somebody asks for themselves is not slowed by it.
	p.says("POST", "/forgot", map[string][]string{"email": {to}}, 200, "Check your email")
}

// TestTheInvitesOfOneAddressAreNoneOfAnother that is written alike: what one uses up is not
// taken from the other, and capitals make no new one.
func TestTheInvitesOfOneAddressAreNoneOfAnother(t *testing.T) { // ORG-AC11, ORG-D17, ORG-R20
	t.Parallel()
	const to = "mike@think.example"
	for what, twin := range map[string]string{"the sign for kelvin": "mi\u212Ae@think.example", "a Turkish I": "m\u0130ke@think.example",
		"a Turkish I in the domain": "mike@th\u0130nk.example"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := open(t)
			for i := range atOnceToOne {
				p.invited("one to "+twin, fmt.Sprint("org", i), fmt.Sprint("person", i), twin, true)
			}
			p.invited("one more to "+twin, "org9", "person9", twin, false)
			for i := range atOnceToOne {
				p.invited("one to "+to, fmt.Sprint("org", i), fmt.Sprint("person", i), to, true)
			}
			p.invited("one more in capitals", "org9", "person9", "MIKE@THINK.example", false)
			p.invited("one more with the sign for kelvin in the domain", "org9", "person9", "mike@thin\u212A.example", false)
		})
	}
}

func TestInvitesOfADayAreCounted(t *testing.T) { // ORG-AC11, ORG-D17
	t.Parallel()
	for what, who := range map[string]func(i int) (organization, by string){
		"by one organization, of many people": func(i int) (string, string) { return "org", fmt.Sprint("person", i) },
		"by one person, in many":              func(i int) (string, string) { return fmt.Sprint("org", i), "person" },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			p := open(t)
			at := func(i int) string { return fmt.Sprintf("a%d@people.example", i) }
			for i := range aDay {
				organization, by := who(i)
				p.invited(fmt.Sprint("invite ", i+1), organization, by, at(i), true)
			}
			organization, by := who(0)
			for i := range 200 { // hundreds of them
				if _, said := p.a.takeInvite(organization, by, at(100+i)); said == "" {
					t.Fatalf("ORG-AC11 %s: number %d of a day is sent", what, aDay+1+i)
				}
			}
			// Nobody can use up what may go to an address by asks that are refused.
			for range 5 {
				p.invited("to one address, when none is left", organization, by, "ivy@people.example", false)
			}
			for i := range atOnceToOne {
				p.invited("the same address from elsewhere", fmt.Sprint("another", i), fmt.Sprint("somebody", i), "ivy@people.example", true)
			}
			p.later(24 * time.Hour)
			p.invited("a day later", organization, by, "late@people.example", true)
		})
	}
}

// TestTheCountOfInvitesIsKeptForADay: the hourly rounds drop what is over, and nothing before.
func TestTheCountOfInvitesIsKeptForADay(t *testing.T) { // ORG-AC11
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		p := open(t)
		for i := range aDay {
			p.invited("one of a day", "org", "person", fmt.Sprintf("a%d@people.example", i), true)
		}
		for range atOnceToOne {
			p.invited("to one", "other", "somebody", "ivy@people.example", true)
		}
		pass := func(d time.Duration) {
			p.later(d)
			support.Passes(d)
		}
		pass(oneMoreIn - time.Minute)
		p.invited("to one, before four hours are over", "third", "third", "ivy@people.example", false)
		sent := 0
		for i := range 2 * aDay {
			if _, said := p.a.takeInvite("org", "person", fmt.Sprintf("b%d@people.example", i)); said == "" {
				sent++
			}
		}
		if sent > aDay/4 {
			t.Errorf("ORG-AC11 four hours after the last of a day %d more are sent", sent)
		}
	})
}

// ofMia is what organizationOfMia made once, as files, since a password takes long to hash.
var ofMia struct {
	once     sync.Once
	files    map[string][]byte
	id       string
	ada, mia access.User
}

// organizationOfMia is one that Ada made, with its own database, whose forms write to them.
func organizationOfMia(t *testing.T) (main *service.Main, id string, ada, mia access.User, s *store.Store) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ofMia.once.Do(func() {
		dir := t.TempDir()
		main, err := service.Open(dir)
		must(err)
		name := "The first one"
		_, err = main.SetPlan("first", service.PlanChange{Name: &name, First: true, Change: small(9, 9, 9)})
		must(err)
		for email, to := range map[string]*access.User{"ada@people.example": &ofMia.ada, "Mia@people.example": &ofMia.mia} {
			*to, err = main.CreateAccount(email, theirPassword, "2027-01")
			must(err)
		}
		o, err := main.CreateOrganization("Acme", ofMia.ada.ID)
		must(err)
		must(joins(main, o.ID, ofMia.ada, ofMia.mia))
		s, err := store.OpenWork(filepath.Join(dir, "own.db"))
		must(err)
		for id, to := range map[string]string{"hers": "Mia <mia@people.example>", "too": "mia@people.example", "adas": "ada@people.example", "none": ""} {
			must(s.CreateForm(store.Form{ID: id, Name: id, EmailTo: to}))
		}
		// All are made in one second, or their order on a page would be that in which they were made here.
		_, err = s.DB().Exec("UPDATE forms SET created_at = (SELECT min(created_at) FROM forms)")
		must(err)
		must(s.Close()) // which leaves all of it in the files themselves
		must(main.Close())
		all, err := os.ReadDir(dir)
		must(err)
		files := map[string][]byte{}
		for _, one := range all {
			files[one.Name()], err = os.ReadFile(filepath.Join(dir, one.Name()))
			must(err)
		}
		ofMia.id, ofMia.files = o.ID, files
	})
	dir := t.TempDir()
	for name, bytes := range ofMia.files {
		must(os.WriteFile(filepath.Join(dir, name), bytes, 0o600))
	}
	main, err := service.Open(dir)
	must(err)
	t.Cleanup(func() { main.Close() })
	s, err = store.OpenWork(filepath.Join(dir, "own.db"))
	must(err)
	t.Cleanup(func() { s.Close() })
	return main, ofMia.id, ofMia.ada, ofMia.mia, s
}

// theirPassword is that of every account which a test does not sign up itself.
const theirPassword = "a long passphrase"

// anAccount is a new one with that password, which is hashed already.
func anAccount(main *service.Main, email string) (access.User, error) {
	id := uuid.NewString()
	tx, err := main.DB().Begin()
	if err != nil {
		return access.User{}, err
	}
	defer tx.Rollback() //nolint:errcheck // no-op once Commit succeeds
	for _, one := range []string{
		"INSERT INTO terms_accepted (user_id, version, accepted_at) SELECT ?1, version, accepted_at FROM terms_accepted WHERE user_id = ?3",
		"INSERT INTO users (id, username, password, is_default_password) SELECT ?1, ?2, password, 0 FROM users WHERE id = ?3",
	} {
		if _, err := tx.Exec(one, id, email, ofMia.ada.ID); err != nil {
			return access.User{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return access.User{}, err
	}
	return main.GetUserByID(id)
}

func joins(main *service.Main, id string, by, who access.User) error {
	raw, _, err := main.CreateInvite(service.Invite{Organization: id, Email: who.Username, Role: service.Member, By: by.ID, Until: time.Now().Add(time.Hour)})
	if err == nil {
		_, err = main.Join(raw, who.ID)
	}
	return err
}

// writesTo is the forms and whom each writes to, as "adas=ada@people.example none=".
func writesTo(t *testing.T, s *store.Store) string {
	t.Helper()
	forms, err := s.Forms(access.AllForms())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range forms {
		out = append(out, f.ID+"="+f.EmailTo)
	}
	slices.Sort(out)
	return strings.Join(out, " ")
}

// TestTheFormsStopWritingToWhoeverIsOut, also when the program ended between the removal and
// the forms: the next round finds it. Whoever is back by then keeps their messages.
func TestTheFormsStopWritingToWhoeverIsOut(t *testing.T) { // ORG-AC14
	t.Parallel()
	const (
		all     = "adas=ada@people.example hers=Mia <mia@people.example> none= too=mia@people.example"
		stopped = "adas=ada@people.example hers= none= too="
	)
	main, id, ada, mia, s := organizationOfMia(t)
	settles := func(what, want string) {
		t.Helper()
		if err := SettleLeavers(main, id, s); err != nil {
			t.Errorf("ORG-AC14 %s: %v", what, err)
		}
		if got := writesTo(t, s); got != want {
			t.Errorf("ORG-AC14 %s the forms write to\n%s, want\n%s", what, got, want)
		}
		if left, err := main.Leavers(id); err != nil || len(left) != 0 {
			t.Errorf("ORG-AC14 %s there is still to do: %q, %v", what, left, err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	settles("with everybody there", all)
	must(main.RemoveMember(id, mia.ID, ada.ID))
	must(joins(main, id, ada, mia))
	settles("when she is back before the round", all)

	must(main.RemoveMember(id, mia.ID, ada.ID))
	_, err := s.DB().Exec("CREATE TRIGGER refuses BEFORE UPDATE ON forms BEGIN SELECT RAISE(ABORT, 'no room on the disk'); END")
	must(err)
	if err := SettleLeavers(main, id, s); err == nil || !strings.Contains(err.Error(), "no room") {
		t.Errorf("ORG-AC14 what the forms refuse is answered with %v", err)
	}
	if left, err := main.Leavers(id); err != nil || len(left) != 1 {
		t.Errorf("ORG-AC14 after a failure there is to do: %q, %v; want hers", left, err)
	}
	_, err = s.DB().Exec("DROP TRIGGER refuses")
	must(err)
	settles("at the next round", stopped)

	// An address that somebody puts there again on purpose stays: she is out, and it was done.
	must(s.SaveBasics("none", "none", "mia@people.example"))
	settles("a round later", "adas=ada@people.example hers= none=mia@people.example too=")

	if err := main.Close(); err != nil {
		t.Fatal(err)
	}
	if err := SettleLeavers(main, id, s); err == nil {
		t.Error("ORG-AC14 with no main database it says that all is done")
	}
}

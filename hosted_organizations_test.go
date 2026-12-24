package main

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Making an organization, its name, its page and the menu that changes between them (T9 of
// phase 2). What a name may be is tested in internal/service, name by name.

const (
	nameIt   = "Name your organization"
	freeOne  = "You have a free organization already."
	askUs    = "Ask us for more"
	noAddres = "A name can't be a web address. Leave the dot out."
)

// fieldNamed is a field of a page by its name, or nil.
func (a answer) fieldNamed(name string) *element {
	for i, el := range a.elements {
		if el.name == "input" && el.attr("name") == name {
			return &a.elements[i]
		}
	}
	return nil
}

// boxed fails unless a page has a limit box in place of a form: why, and where to ask for more.
func boxed(t *testing.T, item string, a answer, form, why string) {
	t.Helper()
	a.saysAll(t, item, why)
	if a.formTo(form) != nil {
		t.Errorf("%s %s has a form that can only be refused", item, a.path)
	}
	if to := a.link(t, askUs); !strings.HasPrefix(to, "mailto:"+contact) {
		t.Errorf("%s %q leads to %q, want an email to %s", item, askUs, to, contact)
	}
	a.saysNone(t, item, "Upgrade", "See plans")
}

func TestWhoeverIsInNoneNamesTheirFirst(t *testing.T) { // ORG-AC8, ORG-R5
	t.Parallel()
	h := theService(t, withContact)
	jon := h.browser()
	page := jon.lands(jon.signsIn(h.jon.Username, theirPassphrase))
	inNone(t, "ORG-R5", page)
	page.saysAll(t, "ORG-AC8", nameIt, "Your company, your client or just your name. You can change it later.")
	for what, path := range map[string]string{"an old link": "/admin/forms/zz-acme-f?q=1", "Home": "/admin", "the page of further ones": "/admin/organizations/new"} {
		a := jon.lands(jon.get(path))
		a.saysAll(t, "ORG-AC8 "+what, nameIt)
		if places, _ := menu(a); len(places) > 0 {
			t.Errorf("ORG-AC8 %s shows a menu to whoever has nothing to open: %q", what, places)
		}
	}

	none := jon.lands(jon.press(page, "Create organization", typing{"Name": "  "}))
	none.saysAll(t, "ORG-AC8", nameIt, "Type a name to go on.")
	made := jon.lands(jon.press(none, "Create organization", typing{"Name": " Jon & Sons "}))
	must(t, made, http.StatusOK)
	made.saysAll(t, "ORG-AC8", "Jon & Sons")
	all, err := h.main.MembershipsOf(h.jon.ID)
	if err != nil || len(all) != 1 || all[0].Role != service.Owner {
		t.Fatalf("ORG-AC8 he is in %+v, %v; want one of his own", all, err)
	}
	jon.root = rootOf(all[0].Organization)
	if !isIn(jon.root, made.path) {
		t.Errorf("ORG-AC8 he is led to %s, want a page of the new one", made.path)
	}
	areNow(t, "ORG-AC8 what he is in", h.organizationsOf(h.jon), []string{"Jon & Sons"})
	// It works: there is a database behind it.
	if id := madeID(makes(jon, "form", "The first form")); id == "" {
		t.Error("ORG-AC8 the new organization takes no form")
	}
	if a := jon.get("/admin/forms"); a.to != jon.root+"/admin/forms" {
		t.Errorf("ORG-R5 the next old link leads to %q", a.to)
	}
}

// badNames are typed into a page, with what stands at the field then.
var badNames = map[string]struct{ typed, says string }{
	"nothing":         {"", "Type a name to go on."},
	"blanks":          {" \u3000 ", "Type a name to go on."},
	"200 letters":     {strings.Repeat("a", 200), "A name has at most 60 letters."},
	"a web address":   {"Log in at evil.example/x", noAddres},
	"a line break":    {"Box\nworks", "A name has no line breaks and no hidden signs."},
	"a turning sign":  {"Box\u202eworks", "A name has no line breaks and no hidden signs."},
	"a whole address": {"https://evil.example", noAddres},
}

func TestANameIsRefusedAtItsField(t *testing.T) { // ORG-AC8, ORG-D17
	t.Parallel()
	h := theService(t, withContact)
	jon, ada := h.as(h.jon, h.acme), h.as(h.ada, h.acme)
	for what, bad := range badNames {
		for page, send := range map[string]func() answer{
			"making one": func() answer {
				return jon.lands(jon.post("/admin/organizations/new", url.Values{"name": {bad.typed}}))
			},
			"another name": func() answer { return ada.sendsTo("/organization", url.Values{"name": {bad.typed}}) },
		} {
			a := send()
			a.saysAll(t, "ORG-AC8 "+page+", "+what, bad.says)
			field := a.fieldNamed("name")
			if field == nil {
				t.Errorf("ORG-AC8 %s, %s: the field is gone", page, what)
				continue
			}
			if typed := field.attr("value"); typed != bad.typed && what != "a line break" { // which no field of one line holds
				t.Errorf("ORG-AC8 %s, %s: the field has %q, want what was typed", page, what, typed)
			}
			if field.attr("aria-invalid") != "true" {
				t.Errorf("ORG-AC8 %s, %s: the field does not say that it is wrong", page, what)
			}
		}
	}
	areNow(t, "ORG-AC8 what was made with a bad name", h.organizationsOf(h.jon), []string{})
	areNow(t, "ORG-AC8 what she has", h.organizationsOf(h.ada), []string{"Acme zz-acme"})
}

// TestANameIsShownAsItWasTyped, on every page and in the menu, and never as code of the page.
func TestANameIsShownAsItWasTyped(t *testing.T) { // ORG-AC8, ORG-AC12
	t.Parallel()
	h := theService(t, withContact)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	for _, name := range []string{`<b>Box</b> & "Sons"`, "\u05e2\u05e5 \u05d5\u05d1\u05e8\u05d6\u05dc 3", "\u0634\u0631\u0643\u0629 Box", strings.Repeat("Wort", 15)} {
		saved := ada.sendsTo("/organization", url.Values{"name": {name}})
		if field := saved.fieldNamed("name"); field == nil || field.attr("value") != name {
			t.Errorf("ORG-AC8 saved as %q, the field has %v", name, field)
		}
		for who, v := range map[string]*visitor{"an owner": ada, "a member": mia} {
			for _, path := range []string{"/organization", "", "/forms"} {
				a := v.at(path)
				if !strings.Contains(a.words, name) || strings.Contains(a.body, "<b>Box</b>") {
					t.Errorf("ORG-AC8 to %s %s does not show %q", who, a.path, name)
				}
			}
		}
		if a := ada.at("/members"); !strings.Contains(mainOf(a).words, apart(name)) {
			t.Errorf("ORG-AC12 %q does not stand apart from the sentence in %q", name, mainOf(a).words)
		}
		if field := mia.at("/organization").fieldNamed("name"); field != nil {
			t.Errorf("ORG-AC12 a member finds the field of the name")
		}
	}
}

func TestAnotherNameIsForOwnersAndAdmins(t *testing.T) { // ORG-AC8, ORG-AC12
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Admin)
	name := func() string {
		o, err := h.main.Organization(h.acme)
		if err != nil {
			t.Fatal(err)
		}
		return o.Name
	}
	mia := h.as(h.mia, h.acme)
	a := mia.lands(mia.press(mia.at("/organization"), "Save changes", typing{"Name": "Boxworks zz-box"}))
	must(t, a, http.StatusOK)
	areNow(t, "ORG-AC8 the name by an admin, which another has too", name(), "Boxworks zz-box")
	h.becomes(h.mia, h.acme, roles.Member)
	mia.sendsTo("/organization", url.Values{"name": {"Hers"}}).saysAll(t, "ORG-AC12", "Nothing was changed.")
	areNow(t, "ORG-AC12 the name by a member", name(), "Boxworks zz-box")
	if o, err := h.main.Organization(h.box); err != nil || o.Name != "Boxworks zz-box" {
		t.Errorf("ORG-AC9 the other one is %q, %v", o.Name, err)
	}
}

// TestPressedTwiceItIsMadeOnce: by whoever has none, one after the other and at once.
func TestPressedTwiceItIsMadeOnce(t *testing.T) { // ORG-AC35, ORG-AC8
	t.Parallel()
	h := theService(t, withContact)
	jon := h.as(h.jon, h.acme)
	name := url.Values{"name": {"Twice"}}
	got := make(chan answer, 2)
	for range 2 { // two tabs of one browser
		tab := h.as(h.jon, h.acme)
		go func() { got <- tab.post("/admin/organizations/new", name) }()
	}
	for range 2 {
		if a := support.Within(t, answersSoon, got, "the answer to a new organization"); a.status >= 500 {
			t.Errorf("ORG-AC35 it is answered %d", a.status)
		}
	}
	h.later(11 * time.Second) // until then it is the button pressed twice (hosted_pressed_twice_test.go)
	jon.lands(jon.post("/admin/organizations/new", name)).saysAll(t, "ORG-AC35 once more", freeOne)
	areNow(t, "ORG-AC35 what he is in", h.organizationsOf(h.jon), []string{"Twice"})
	must(t, jon.lands(jon.get("/admin/forms")), http.StatusOK).saysAll(t, "ORG-AC8", "Twice")
}

// TestASecondFreeOneIsRefusedWithAReason, before somebody typed a name for nothing.
func TestASecondFreeOneIsRefusedWithAReason(t *testing.T) { // ORG-AC35, ORG-D11
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	boxed(t, "ORG-AC35", ada.at("/organizations/new"), "/admin/organizations/new", freeOne)
	sent := ada.sendsTo("/organizations/new", url.Values{"name": {"A second one"}})
	boxed(t, "ORG-AC35 sent all the same", sent, "/admin/organizations/new", freeOne)
	areNow(t, "ORG-AC35 what she is in", h.organizationsOf(h.ada), []string{"Acme zz-acme"})

	// Whoever is in some that others made has none that is free, and makes one.
	mia := h.as(h.mia, h.acme)
	page := mia.at("/organizations/new")
	page.saysAll(t, "ORG-AC35", "New organization", "Its forms and people are kept apart from your other ones.")
	page.saysNone(t, "ORG-AC35", "plan")
	made := mia.lands(mia.press(page, "Create organization", typing{"Name": "Mia's own"}))
	must(t, made, http.StatusOK).saysAll(t, "ORG-AC35", "Mia's own")
	areNow(t, "ORG-AC35 what she is in", h.organizationsOf(h.mia), []string{"Acme zz-acme", "Boxworks zz-box", "Mia's own"})
	boxed(t, "ORG-AC35 and a second", mia.at("/organizations/new"), "/admin/organizations/new", freeOne)

	// Handed to somebody else, it still counts for whoever made it.
	h.becomes(h.mia, h.acme, roles.Owner)
	ada.leaves()
	alone := ada.lands(ada.get("/admin"))
	boxed(t, "ORG-AC35 after hers was handed on", alone, "/admin/organizations/new", freeOne)
	if alone.buttonOf("Sign out") == nil {
		t.Error("ORG-AC35 whoever may make none and is in none can't sign out")
	}

	// With another plan for the first one there is room again, from the next request on.
	if _, err := h.main.SetPlan("other", service.PlanChange{Name: ptrTo("Another"), Change: plan.Change{Forms: number(9), Users: number(9), Messages: number(9),
		HeldDays: number(9), Notices: ptrTo(true), WaitlistMail: ptrTo(true), Agents: ptrTo(true)}}); err != nil {
		t.Fatal(err)
	}
	if err := h.main.PutOnPlan(h.acme, "other"); err != nil {
		t.Fatal(err)
	}
	ada.lands(ada.press(ada.lands(ada.get("/admin")), "Create organization", typing{"Name": "Ada's next"}))
	areNow(t, "ORG-AC35 what she is in now", h.organizationsOf(h.ada), []string{"Ada's next"})
}

func ptrTo[T any](v T) *T { return &v }

// TestWithoutAnAddressToWriteToNothingIsAskedFor: a service that says none shows no link that
// leads nowhere.
func TestWithoutAnAddressToWriteToNothingIsAskedFor(t *testing.T) { // ORG-AC35
	t.Parallel()
	h := theService(t, nil)
	a := h.as(h.ada, h.acme).at("/organizations/new")
	a.saysAll(t, "ORG-AC35", freeOne)
	a.saysNone(t, "ORG-AC35", askUs)
	if strings.Contains(a.body, "mailto:") {
		t.Error("ORG-AC35 it has a link to write to nobody")
	}
}

// TestAnOrganizationWithoutItsDatabaseIsMended: the program can end right after the
// organization stands in the main database. Its owner opens it, and it is there.
func TestAnOrganizationWithoutItsDatabaseIsMended(t *testing.T) { // ORG-AC13, E13
	t.Parallel()
	h := theService(t, nil)
	half, err := h.main.CreateOrganization("Half made", h.jon.ID)
	if err != nil {
		t.Fatal(err)
	}
	jon := h.as(h.jon, half.ID)
	must(t, jon.lands(jon.get("/admin")), http.StatusOK).saysAll(t, "ORG-AC13", "Half made")
	if id := madeID(makes(jon, "form", "The first form")); id == "" {
		t.Error("ORG-AC13 mended, it takes no form")
	}

	// A database that was there and is gone is never made anew: an empty one would hide that
	// everything is lost.
	for who, one := range map[string]struct {
		v  *visitor
		id string
	}{"one of the folder": {h.as(h.ada, h.acme), h.acme}, "the one that was mended": {jon, half.ID}} {
		must(t, one.v.get(one.v.root+"/admin/forms"), http.StatusOK)
		h.settled()
		h.closesAll()
		for _, end := range []string{"", "-wal", "-shm"} {
			if err := os.Remove(h.file(one.id) + end); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
		for range 2 {
			if a := one.v.get(one.v.root + "/admin/forms"); a.status != http.StatusServiceUnavailable {
				t.Errorf("ORG-AC13 the database of %s is gone, and a page answers %d", who, a.status)
			}
		}
		if _, err := os.Stat(h.file(one.id)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("ORG-AC13 the database of %s was gone, and there is another in its place: %v", who, err)
		}
	}
}

// TestADatabaseThatCanNotBeMadeIsNoOrganizationTwice: the disk is full, and then it is not.
func TestADatabaseThatCanNotBeMadeIsNoOrganizationTwice(t *testing.T) { // ORG-AC13
	t.Parallel()
	h := theService(t, withContact)
	jon := h.as(h.jon, h.acme)
	folder := h.dir + "/orgs"
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if f, err := os.Create(folder + "/zz-probe"); err == nil { // whoever may do everything writes there all the same
		_ = f.Close()
		_ = os.Remove(folder + "/zz-probe")
		again := refuses(t, h.main.DB(), "INSERT ON organizations")
		if a := jon.post("/admin/organizations/new", url.Values{"name": {"Mine"}}); a.status < 500 {
			t.Errorf("ORG-AC13 nothing can be written, and it is answered %d", a.status)
		}
		again()
	} else if a := jon.lands(jon.post("/admin/organizations/new", url.Values{"name": {"Mine"}})); a.status < 500 {
		t.Errorf("ORG-AC13 its database can't be made, and it is answered %d: %.200q", a.status, a.words)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	a := jon.lands(jon.get("/admin"))
	if a.buttonOf("Create organization") != nil {
		a = jon.lands(jon.press(a, "Create organization", typing{"Name": "Mine"}))
	}
	must(t, a, http.StatusOK).saysAll(t, "ORG-AC13", "Mine")
	areNow(t, "ORG-AC13 what he is in", h.organizationsOf(h.jon), []string{"Mine"})
}

// ---- the page of an organization ----

func TestTheOrganizationsPageForEachRole(t *testing.T) { // ORG-AC8, ORG-AC12, org.settings
	t.Parallel()
	h := theService(t, withContact)
	mia := h.as(h.mia, h.acme)
	for role, one := range map[roles.Role]struct {
		says, not []string
		changes   bool
	}{
		roles.Owner:  {[]string{"You are an owner.", "Leave Acme zz-acme", "You lose access to its messages at once."}, []string{"You are the only owner"}, true},
		roles.Admin:  {[]string{"You are an admin.", "Leave Acme zz-acme"}, []string{"only owner"}, true},
		roles.Member: {[]string{"You are a member.", "Owner", h.ada.Username, "Your role", "Member: read and mark messages", "An owner or an admin can change the settings.", "Leave Acme zz-acme"}, nil, false},
	} {
		h.becomes(h.mia, h.acme, role)
		a := mia.at("/organization")
		item := "ORG-AC12 as " + string(role)
		plainly(a).saysAll(t, item, append(one.says, "Acme zz-acme")...)
		plainly(a).saysNone(t, item, append(one.not, "Delete organization", "Export everything", "Agent skills", "domain", "Branding", "answer")...)
		if changes := a.buttonOf("Save changes") != nil; changes != one.changes {
			t.Errorf("%s the name can be changed: %v", item, changes)
		}
		places, _ := menu(a)
		if in := slices.Contains(places, "Members "+mia.root+"/admin/members"); in != one.changes {
			t.Errorf("%s Members stand in the menu: %v, in %q", item, in, places)
		}
		if !slices.Contains(places, "Organization "+mia.root+"/admin/organization") {
			t.Errorf("%s the menu does not lead to the organization: %q", item, places)
		}
	}
	// The only owner is told what to do before they can leave.
	h.becomes(h.mia, h.acme, roles.Member)
	ada := h.as(h.ada, h.acme)
	a := ada.at("/organization")
	plainly(a).saysAll(t, "ORG-AC13", "You are the owner.", "You are the only owner. To leave, make someone else an owner first.")
	if a.formTo("/admin/organization/leave") != nil {
		t.Error("ORG-AC13 the only owner finds a button to leave")
	}
	if to := a.link(t, "Open members"); to != ada.root+"/admin/members" {
		t.Errorf("ORG-AC13 %q leads to %q", "Open members", to)
	}
}

// plainly is a page without the signs that set a name apart, which are asked for elsewhere.
func plainly(a answer) answer {
	a.words = strings.NewReplacer("\u2068", "", "\u2069", "").Replace(a.words)
	return a
}

// ---- the menu to change between them ----

// switcher is the menu of the organizations on a page: what stands in the <details> with the
// link to a new one.
func switcher(t *testing.T, a answer) answer {
	t.Helper()
	for _, one := range strings.Split(a.body, "<details")[1:] {
		one, _, ended := strings.Cut(one, "</details>")
		if ended && strings.Contains(one, "/admin/organizations/new") {
			return plainly(piece(a, "the menu of organizations", "<details"+one+"</details>"))
		}
	}
	t.Fatalf("ORG-AC10 %s has no menu of organizations: %.600s", a.path, a.reads())
	return answer{}
}

// notHeard is what a page shows beside its words, such as the initial of a name: nobody hears it.
var notHeard = regexp.MustCompile(`(?s)<span[^>]* aria-hidden="true"[^>]*>.*?</span>`)

// places are the links of a piece of a page: where each leads, by the words it is read as.
func (a answer) places() map[string]string {
	all := map[string]string{}
	for _, one := range strings.Split(a.body, "<a ")[1:] {
		one, _, _ = strings.Cut("<a "+one, "</a>")
		els, _ := readHTML(one)
		_, says := readHTML(notHeard.ReplaceAllString(one, ""))
		all[strings.TrimSpace(says)] = els[0].attr("href")
	}
	return all
}

func TestTheMenuHasEveryOrganizationOfAPerson(t *testing.T) { // ORG-AC10, ORG-AC8, org.switch
	t.Parallel()
	h := theService(t, withContact)
	long := "Konstantinopoulou-Fitzgerald Architects <and> Partners"
	if err := h.main.RenameOrganization(h.box, long); err != nil {
		t.Fatal(err)
	}
	mia := h.as(h.mia, h.acme)
	for _, path := range []string{"", "/forms", "/organization", "/account"} {
		at := switcher(t, mia.at(path))
		if head, _, ok := strings.Cut(at.body, "</summary>"); !ok || !strings.Contains(piece(at, "its button", head).words, "Acme zz-acme") {
			t.Errorf("ORG-AC10 the menu of %s has not the name of the open one on its button: %q", path, at.words)
		}
		places := at.places()
		found := 0
		for words, to := range places {
			switch {
			case strings.Contains(words, "Acme zz-acme") && to == rootOf(h.acme)+"/admin", strings.Contains(words, long) && to == rootOf(h.box)+"/admin",
				words == "New organization" && to == mia.root+"/admin/organizations/new":
				found++
			default:
				t.Errorf("ORG-AC10 the menu of %s leads to %q as %q", path, to, words)
			}
		}
		if found != 3 {
			t.Errorf("ORG-AC10 the menu of %s has %v, want both and a new one", path, places)
		}
		var open []string
		for _, el := range at.elements {
			if el.has("aria-current") {
				open = append(open, el.attr("href"))
			}
		}
		if !slices.Equal(open, []string{rootOf(h.acme) + "/admin"}) {
			t.Errorf("ORG-AC10 on %s the menu marks %q as the open one", path, open)
		}
		if !strings.Contains(at.body, `title="Konstantinopoulou-Fitzgerald Architects &lt;and&gt; Partners"`) {
			t.Errorf("ORG-AC8 a name that is cut can't be read whole on %s", path)
		}
	}
	// It leads there, and an old link follows.
	must(t, mia.get(switcher(t, mia.at("")).places()[long]), http.StatusOK).saysAll(t, "ORG-AC10", long)
	h.usedLast(h.mia, h.box)
	if a := mia.get("/admin/forms?q=1"); a.to != rootOf(h.box)+"/admin/forms?q=1" {
		t.Errorf("ORG-AC10 after that an old link leads to %q", a.to)
	}
	// Whoever is in one alone finds that, and nothing of any other.
	ada := switcher(t, h.as(h.ada, h.acme).at(""))
	if len(ada.places()) != 2 || strings.Contains(ada.words, long) {
		t.Errorf("ORG-AC9 whoever is in one finds %v", ada.places())
	}
}

// TestTwoTabsAreInTwoOrganizations: what one of them sends goes where its own page says.
func TestTwoTabsAreInTwoOrganizations(t *testing.T) { // ORG-AC10
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Admin)
	h.becomes(h.mia, h.box, roles.Admin)
	mia := h.as(h.mia, h.acme) // one browser: its tabs share the cookies
	acme := mia.at("/organization")
	mia.root = rootOf(h.box)
	box := mia.at("/organization")
	mia.lands(mia.press(acme, "Save changes", typing{"Name": "Acme, first tab"}))
	mia.lands(mia.press(box, "Save changes", typing{"Name": "Box, second tab"}))
	areNow(t, "ORG-AC10 their names", h.organizationsOf(h.mia), []string{"Acme, first tab", "Box, second tab"})
}

// TestAnInviteStandsInTheMenuOfItsAddressAlone, and leads there to the page of the link.
func TestAnInviteStandsInTheMenuOfItsAddressAlone(t *testing.T) { // ORG-AC10, ORG-AC11, ORG-AC9
	t.Parallel()
	h, box := withMail(t)
	ben := h.as(h.ben, h.box)
	h.invited(box, ben, h.ada.Username, "member")
	ada := h.as(h.ada, h.acme)
	to := ""
	for words, at := range switcher(t, ada.at("")).places() {
		if strings.Contains(words, "Boxworks zz-box") && strings.Contains(strings.ToLower(words), "invite") {
			to = at
		}
	}
	if to == "" {
		t.Fatalf("ORG-AC10 her menu has no invite: %v", switcher(t, ada.at("")).places())
	}
	invite := h.inviteOf(h.box, h.ada.Username)
	if !strings.Contains(to, invite.ID) {
		t.Fatalf("ORG-AC11 the menu leads to %q, want the invite by its id %s", to, invite.ID)
	}
	page := must(t, ada.opens(to), http.StatusOK)
	plainly(page).saysAll(t, "ORG-AC11", "Join Boxworks zz-box?", h.ben.Username+" invites you", "as a member", "You are signed in as "+h.ada.Username+".")

	// The id is worth nothing to anybody else, whoever they are.
	for who, v := range map[string]*visitor{"another": h.as(h.jon, h.acme), "whoever sent it": ben, "somebody in both": h.as(h.mia, h.box)} {
		ask := func(id string) answer { return asIfAt(v.opens(strings.Replace(to, invite.ID, id, 1)), id) }
		got := ask(invite.ID)
		if is := sameAnswer(got, ask("11111111-2222-4333-8444-555555555555")); is != "" || got.status != http.StatusNotFound {
			t.Errorf("ORG-AC9 %s asks for it, gets %d, and otherwise than for one that never was: %s", who, got.status, is)
		}
	}
	if v := h.browser(); strings.Contains(v.opens(to).words, "Boxworks") {
		t.Error("ORG-AC9 signed out, the id names the organization")
	}
	for who, one := range map[string]access.User{"another": h.mia, "whoever sent it": h.ben} {
		id := map[string]string{h.mia.ID: h.acme, h.ben.ID: h.box}[one.ID]
		if at := switcher(t, h.as(one, id).at("")); strings.Contains(strings.ToLower(at.words), "invite") {
			t.Errorf("ORG-AC11 %s has it in the menu: %q", who, at.words)
		}
	}

	joined := ada.lands(ada.press(page, "Join", nil))
	must(t, joined, http.StatusOK).saysAll(t, "ORG-AC11", "Boxworks zz-box")
	areNow(t, "ORG-AC11 the people", h.peopleOf(h.box), "ada=member ben=owner mia=member")
	if a := ada.opens(to); a.status != http.StatusNotFound {
		t.Errorf("ORG-AC11 used, the way to it answers %d", a.status)
	}
}

// ---- the way in ----

// TestWhoeverIsOutOfTheOneUsedLastIsLedToAnother, and out of the last one to a name for a new one.
func TestWhoeverIsOutOfTheOneUsedLastIsLedToAnother(t *testing.T) { // ORG-AC10, ORG-AC14, ORG-R5
	t.Parallel()
	h := theService(t, withContact)
	mia := h.as(h.mia, h.box)
	must(t, mia.get(mia.root+"/admin/forms"), http.StatusOK)
	h.usedLast(h.mia, h.box)
	h.as(h.ben, h.box).removes(h.mia)
	if a := mia.get("/admin/forms/zz-x?read=0&page=2"); a.to != rootOf(h.acme)+"/admin/forms/zz-x?read=0&page=2" {
		t.Errorf("ORG-AC10 out of the one used last she is led to %q", a.to)
	}
	h.as(h.ada, h.acme).removes(h.mia)
	mia.lands(mia.get("/admin/forms/zz-x")).saysAll(t, "ORG-R5 out of all of them", nameIt)
}

// TestAnAppsQuestionComesBackAfterTheSignIn: it picks no organization, so the service's one
// sign-in page keeps it. What answers the question comes with the agents (T11).
func TestAnAppsQuestionComesBackAfterTheSignIn(t *testing.T) { // ORG-AC10
	t.Parallel()
	h := theService(t, nil)
	const question = "/oauth/authorize?client_id=zz&state=a%26b"
	v := h.browser()
	page := must(t, v.get("/admin/login?next="+url.QueryEscape(question)), http.StatusOK)
	if a := v.press(page, "Log in", typing{"Email": h.mia.Username, "Password": theirPassphrase}); a.to != question {
		t.Errorf("ORG-AC10 signed in, the browser is sent to %q, want back to the question", a.to)
	}
}

// ---- an install ----

// TestAnInstallHasNoOrganizations: not in its menu, at none of the new addresses, and not in
// its data file.
func TestAnInstallHasNoOrganizations(t *testing.T) { // ORG-AC29
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	nothing := must(t, v.get("/nothing"), http.StatusNotFound)
	for _, path := range []string{"/invite", "/invite/abc", "/admin/organization", "/admin/organization/leave", "/admin/organizations/new",
		"/admin/members", "/admin/members/invite", "/admin/members/abc/role", "/admin/members/abc/remove", "/admin/members/invites/abc/again", "/admin/members/invites/abc/back"} {
		if is := sameAnswer(v.get(path), nothing); is != "" {
			t.Errorf("ORG-AC29 %s is answered otherwise than what never was: %s", path, is)
		}
		if a := v.post(path, url.Values{"name": {"x"}, "email": {"x@people.example"}, "role": {"member"}}); a.status != http.StatusNotFound {
			t.Errorf("ORG-AC29 %s takes a post with %d", path, a.status)
		}
	}
	eachPage(t, v, func(path, _ string, a answer) {
		for _, word := range []string{"New organization", "Members", "Invite", "/organizations/", "ph-buildings"} {
			if strings.Contains(a.body, word) && !strings.Contains(path, "/static/") {
				t.Errorf("ORG-AC29 %s has %q", path, word)
			}
		}
	})
	if got := value(t, s.DB(), "SELECT count(*) FROM sqlite_master WHERE name IN ('organizations', 'members', 'invites', 'leavers')"); got != "0" {
		t.Errorf("ORG-AC29 its data file has %s tables of the service", got)
	}
}

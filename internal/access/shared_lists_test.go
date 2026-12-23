package access

import (
	"errors"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// TestWhatAnOrganizationListsIsItsOwn: everybody's hand-made tokens and connected apps there,
// each with whose, none of another organization, and a grant that is ended takes its access.
func TestWhatAnOrganizationListsIsItsOwn(t *testing.T) { // ORG-AC15, ORG-R7
	t.Parallel()
	a := theApps(t)
	one, two := Of(a.Accounts, "one"), Of(a.Accounts, "two")
	made(t, a.Accounts, "ada", "one", 1)
	made(t, a.Accounts, "ben", "one", 1)
	made(t, a.Accounts, "eve", "two", 1)
	connected(t, a.Accounts, "ben", "one", 1)
	connected(t, a.Accounts, "eve", "two", 1)
	a.registers("203.0.113.9", "app", 10)
	issue(t, one, a.client("app"), "ada")

	whose := func(s *Accounts) (tokens, apps map[string]int) {
		all, err := EveryToken(s)
		if err != nil {
			t.Fatal(err)
		}
		grants, err := EveryGrant(s)
		if err != nil {
			t.Fatal(err)
		}
		tokens, apps = map[string]int{}, map[string]int{}
		for _, x := range all {
			tokens[x.UserID]++
		}
		for _, x := range grants {
			apps[x.UserID]++
		}
		return tokens, apps
	}
	tokens, apps := whose(one)
	if len(tokens) != 2 || tokens["ada"] != 1 || tokens["ben"] != 1 || len(apps) != 2 || apps["ada"] != 1 || apps["ben"] != 1 {
		t.Errorf("ORG-AC15 the first organization lists the tokens %v and the apps %v", tokens, apps)
	}
	if tokens, apps := whose(two); len(tokens) != 1 || tokens["eve"] != 1 || len(apps) != 1 || apps["eve"] != 1 {
		t.Errorf("ORG-AC15 the second organization lists the tokens %v and the apps %v", tokens, apps)
	}
	if err := EndGrant(a.DB(), "grant-benone-app-1"); err != nil {
		t.Fatal(err)
	}
	if _, apps := whose(one); apps["ben"] != 0 || apps["ada"] != 1 {
		t.Errorf("ORG-AC15 after his app was ended there are the apps %v", apps)
	}
}

// TestRoomForAnAppIsAskedBeforeThePage: of so many, one that is connected already takes its own
// place, and a question that can't be answered is no room.
func TestRoomForAnAppIsAskedBeforeThePage(t *testing.T) { // ORG-AC15, E15, E16
	t.Parallel()
	a := theApps(t)
	one := Of(a.Accounts, "one")
	connected(t, a.Accounts, "ada", "one", MostApps-1)
	if err := RoomForApp(one, "ada", "another"); err != nil {
		t.Errorf("E16 with one fewer than the most: %v", err)
	}
	connected(t, a.Accounts, "ada", "two", 1)
	issueTo := func(name string) {
		a.registers("203.0.113.9", name, 10)
		issue(t, one, a.client(name), "ada")
	}
	issueTo("last")
	if err := RoomForApp(one, "ada", "another"); !errors.Is(err, ErrManyApps) {
		t.Errorf("E16 with the most: %v, want ErrManyApps", err)
	}
	for what, err := range map[string]error{"an app she has": RoomForApp(one, "ada", a.ids["last"]), "somebody else": RoomForApp(one, "ben", "another"),
		"another organization": RoomForApp(Of(a.Accounts, "two"), "ada", "another")} {
		if err != nil {
			t.Errorf("E16 %s: %v", what, err)
		}
	}
	q := dbfail.Watch(t, a.DB())
	var err error
	if n := q.Each(t, func() { err = RoomForApp(one, "ben", "another") }, func(refused string) {
		if err == nil || errors.Is(err, ErrManyApps) {
			t.Errorf("E15 %s: %v", refused, err)
		}
	}); n == 0 {
		t.Fatal("no query was refused")
	}
}

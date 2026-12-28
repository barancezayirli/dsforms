package handler

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// What the pages of an organization say of what was not done, and of what would be lost.

// TestARefusalNamesWhatWasAskedFor: each deed with people by its own words, and a person of a
// waitlist is no message.
func TestARefusalNamesWhatWasAskedFor(t *testing.T) { // ORG-AC12
	t.Parallel()
	for _, tc := range []struct {
		path string
		asks roles.Action
		want string
	}{
		{"/members/invite", roles.People, "Nobody was invited. You are a member of Acme now, and only owners and admins invite people."},
		{"/members/invites/i1/again", roles.People, "Nobody was invited. You are a member of Acme now, and only owners and admins invite people."},
		{"/members/invites/i1/back", roles.People, "Nothing was changed. You are a member of Acme now, and only owners and admins take back invites."},
		{"/members/omar/role", roles.People, "Nothing was changed. You are a member of Acme now, and only owners and admins change roles."},
		{"/members/omar/remove", roles.People, "Nobody was removed. You are a member of Acme now, and only owners and admins remove people."},
		{"/waitlists/w1/entries/delete", roles.Delete, "Nobody was removed. You are a member of Acme now, and only owners and admins remove people from a waitlist."},
		{"/submissions/m1/delete", roles.Delete, "Nothing was deleted. You are a member of Acme now, and only owners and admins delete messages."},
		{"/rules", roles.Rules, "Nothing was changed. You are a member of Acme now, and only owners and admins change filter rules."},
	} {
		b := &Base{Root: "/o/a"}
		r := httptest.NewRequest(http.MethodPost, "/o/a/admin"+tc.path, nil)
		said := b.refusalOf(r.WithContext(roles.With(r.Context(), roles.As(roles.Member))), tc.asks)
		if got := unmarked(said.said("Acme")); got != tc.want {
			t.Errorf("ORG-AC12 for %s it says %q, want %q", tc.path, got, tc.want)
		}
		// Where the organization can't be named, what was not done is said alone.
		if got, want := said.said(""), tc.want[:strings.Index(tc.want, ".")+1]; got != want {
			t.Errorf("ORG-AC12 for %s without a name it says %q, want %q", tc.path, got, want)
		}
	}
}

// TestTheQuestionBeforeAFormIsDeletedCountsWhatGoes: what waits goes too, and is named as
// what waits. Neither a count nor an address is made up.
func TestTheQuestionBeforeAFormIsDeletedCountsWhatGoes(t *testing.T) { // ORG-AC21, ORG-AC31
	t.Parallel()
	const stops = "The address stops working. This cannot be undone."
	gone := Addresses{ids: map[string]bool{"other": true}}
	for _, tc := range []struct {
		count     figure
		waiting   int
		addresses Addresses
		want      string
	}{
		{0, 0, Addresses{}, stops},
		{0, 1, Addresses{}, "Its 1 submission that waits goes with it. " + stops},
		{0, 2, Addresses{}, "Its 2 submissions that wait go with it. " + stops},
		{1, 1, Addresses{}, "Its 1 submission, and 1 that waits, go with it. " + stops},
		{3, 7, Addresses{}, "Its 3 submissions, and 7 that wait, go with it. " + stops},
		{3, 0, Addresses{}, "Its 3 submissions go with it, and the address stops working. This cannot be undone."},
		{1, 0, Addresses{}, "Its 1 submission goes with it, and the address stops working. This cannot be undone."},
		{unknownFigure, 4, Addresses{}, "Its submissions go with it, and the address stops working. This cannot be undone."},
		// Its address is somebody else's now, and goes on.
		{0, 0, gone, "This cannot be undone."},
		{3, 0, gone, "Its 3 submissions go with it, and this cannot be undone."},
		{3, 7, gone, "Its 3 submissions, and 7 that wait, go with it. This cannot be undone."},
	} {
		d := formEditData{Form: store.Form{ID: "f"}, Count: tc.count, Waiting: tc.waiting, Addresses: tc.addresses}
		if got := d.DeleteQuestion(); got != tc.want {
			t.Errorf("ORG-AC21 of %d and %d that wait it asks %q, want %q", tc.count, tc.waiting, got, tc.want)
		}
	}
}

// TestAnAddressThatIsNotTheFormsOwnIsNotShown: a snippet with it would send visitors to
// somebody else, and one that can't be asked about might.
func TestAnAddressThatIsNotTheFormsOwnIsNotShown(t *testing.T) { // ORG-AC31, ORG-AC29
	t.Parallel()
	b := &Base{}
	if a := b.addresses(); !a.Has("f") || a.Unknown {
		t.Errorf("ORG-AC29 on an install a form has no address: %+v", a)
	}
	b.Answering = func() (map[string]bool, error) { return map[string]bool{"mine": true}, nil }
	a := b.addresses()
	if !a.Has("mine") || a.Has("f") || a.Missing("form") != "This form has no address any more. A new form gets a new one." {
		t.Errorf("ORG-AC31 it has %+v and says %q", a, a.Missing("form"))
	}
	b.Answering = func() (map[string]bool, error) { return map[string]bool{"mine": true}, errors.New("zz") }
	if a = b.addresses(); a.Has("mine") || a.Missing("waitlist") != "The address of this waitlist can't be shown right now." {
		t.Errorf("ORG-AC31 where it can't be asked it has %+v and says %q", a, a.Missing("waitlist"))
	}
}

// fullForms is a plan whose places for forms are all taken.
type fullForms struct{ NoLimits }

func (fullForms) Make(bool, string, func() error) error {
	return &plan.FullError{Room: plan.Room{Limit: plan.Forms, Used: 2, Of: 2}}
}

func TestAFormThatThePlanHasNoRoomForKeepsWhatWasTyped(t *testing.T) { // ORG-AC18
	t.Parallel()
	y := &asksYes{answer: LinkSent}
	o := anOrganization(t, y)
	o.h.Limits = fullForms{}
	w := o.as(roles.Owner, "/admin/forms/new", url.Values{"name": {"zz-orders"}, "email_to": {elsewhere}})
	page := strings.ReplaceAll(w.Body.String(), "<wbr>", "")
	for _, want := range []string{"You use 2 of 2 forms", `value="zz-orders"`, elsewhere} {
		if !strings.Contains(page, want) {
			t.Errorf("ORG-AC18 the page after it (%d) has no %q", w.Code, want)
		}
	}
	forms, err := o.s.ListForms(access.AllForms())
	if err != nil || len(forms) != 0 || len(y.asked) != 0 {
		t.Errorf("ORG-AC18 there are %d forms, %v, and links were asked for %q", len(forms), err, y.asked)
	}
}

// TestAnAppIsNotAllowedWhereSomethingStandsInTheWay, and trouble is not taken for room.
func TestAnAppIsNotAllowedWhereSomethingStandsInTheWay(t *testing.T) { // ORG-AC15, ORG-AC25
	t.Parallel()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = r.WithContext(auth.WithUser(r.Context(), access.User{ID: "ada"}))
	broken := errors.New("zz")
	for what, tc := range map[string]struct {
		full error
		says string
		err  error
	}{
		"there is room":         {},
		"she has as many as go": {full: access.ErrManyApps, says: "connected apps here. Disconnect one first."},
		"it can't be read":      {full: broken, err: broken},
	} {
		h := &OAuthHandler{Full: func(userID, clientID string) error {
			if userID != "ada" || clientID != "desk" {
				t.Errorf("ORG-AC15 it asks of %s and %s", userID, clientID)
			}
			return tc.full
		}}
		box, err := h.standsInTheWay(r, "desk")
		text, _ := box["Text"].(string)
		if !errors.Is(err, tc.err) || (box != nil) != (tc.says != "") || !strings.Contains(text, tc.says) {
			t.Errorf("ORG-AC15 where %s: %v, %v", what, box, err)
		}
	}
}

// TestWhatWaitsIsOfItsOwnFormOrWaitlist: the two have ids of their own, and an install has none.
func TestWhatWaitsIsOfItsOwnFormOrWaitlist(t *testing.T) { // ORG-AC21, ORG-AC29
	t.Parallel()
	day := time.Date(2027, 3, 11, 0, 0, 0, 0, time.UTC)
	days := []store.WaitingDay{{FormID: "a", Count: 2, Came: day}, {FormID: "a", Count: 3, Came: day.AddDate(0, 0, -1)},
		{FormID: "b", Count: 5, Came: day}, {WaitlistID: "a", Count: 7, Came: day}}
	if form, list := waitingOf(days, "a", ""), waitingOf(days, "", "a"); form != 5 || list != 7 {
		t.Errorf("ORG-AC21 for the form wait %d and for the waitlist %d, want 5 and 7", form, list)
	}
	if its := waitingFor(days, "a", ""); len(its) != 2 || its[0] != days[0] || its[1] != days[1] {
		t.Errorf("ORG-AC21 the days of the form are %+v", its)
	}
	ask := func(access.FormScope) ([]store.WaitingDay, error) { return days, nil }
	hosted, _ := (&Base{Hosted: true}).whatWaits(ask, access.AllForms())
	if install, err := (&Base{}).whatWaits(ask, access.AllForms()); len(install) != 0 || err != nil || len(hosted) != len(days) {
		t.Errorf("ORG-AC29 on an install %d days wait, %v, and on the service %d", len(install), err, len(hosted))
	}
}

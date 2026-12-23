package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/service"
)

var everyLink = []service.LinkFor{service.VerifyEmail, service.ResetPassword, service.ChangeEmail}

func (w *world) link(userID string, what service.LinkFor, life time.Duration) string {
	w.t.Helper()
	raw, err := w.CreateLink(service.Link{UserID: userID, For: what, Email: "sent@x.example", Until: w.now.Add(life)})
	w.must(err)
	return raw
}

// use does what a link is for, and gives whose it was and the email of the account then.
func use(m *service.Main, raw string, what service.LinkFor) (id, email string, err error) {
	var u access.User
	switch what {
	case service.VerifyEmail:
		u, err = m.Verify(raw)
	case service.ResetPassword:
		u, err = m.SetPasswordByLink(raw, "a passphrase that is new")
	case service.ChangeEmail:
		u, _, err = m.SetEmailByLink(raw)
	}
	return u.ID, u.Username, err
}

func TestALinkWorksOnce(t *testing.T) { // ORG-AC29, ORG-AC34
	t.Parallel()
	for _, what := range everyLink {
		t.Run(string(what), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada := w.account("ada")
			raw := w.link(ada.ID, what, time.Hour)
			want := service.Link{UserID: ada.ID, For: what, Email: "sent@x.example", Until: noon.Add(time.Hour)}
			check := func(how string, got service.Link, err error) {
				t.Helper()
				if err != nil || !got.Until.Equal(want.Until) || got.UserID != want.UserID || got.For != want.For || got.Email != want.Email {
					t.Errorf("%s gives %+v, %v; want %+v", how, got, err, want)
				}
			}
			// A program that looks at emails opens the page, and as something else.
			for range 2 {
				got, err := w.LookAtLink(raw, what)
				check("ORG-AC34 looking", got, err)
			}
			for _, other := range everyLink {
				if other != what {
					_, _, err := use(w.Main, raw, other)
					is(t, "ORG-AC29 used to "+string(other), err, service.ErrNotFound)
				}
			}
			email := map[service.LinkFor]string{service.VerifyEmail: ada.Username, service.ResetPassword: ada.Username, service.ChangeEmail: "sent@x.example"}[what]
			id, now, err := use(w.Main, raw, what)
			if err != nil || id != ada.ID || now != email {
				t.Errorf("ORG-AC29 the first use is for %q with %q, %v; want %q with %q", id, now, err, ada.ID, email)
			}
			_, _, err = use(w.Main, raw, what)
			is(t, "ORG-AC29 a second use", err, service.ErrNotFound)
			_, err = w.LookAtLink(raw, what)
			is(t, "ORG-AC29 a look after its use", err, service.ErrNotFound)
		})
	}
}

func TestALinkEndsInTimeAndWithANewerOne(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	works := func(raw string, what service.LinkFor) bool {
		t.Helper()
		_, err := w.LookAtLink(raw, what)
		if err != nil {
			is(t, "ORG-AC29 a link that doesn't work", err, service.ErrNotFound)
		}
		return err == nil
	}
	old, his := w.link(ada.ID, service.VerifyEmail, time.Hour), w.link(omar.ID, service.VerifyEmail, time.Hour)
	reset := w.link(ada.ID, service.ResetPassword, 2*time.Hour)
	newer := w.link(ada.ID, service.VerifyEmail, time.Hour)
	same(t, "ORG-AC29 the older one, the newer one, one for something else, another person's",
		[]bool{works(old, service.VerifyEmail), works(newer, service.VerifyEmail), works(reset, service.ResetPassword), works(his, service.VerifyEmail)},
		[]bool{false, true, true, true})

	w.now = noon.Add(time.Hour - time.Second)
	same(t, "ORG-AC29 a second before its end", works(newer, service.VerifyEmail), true)
	w.now = noon.Add(time.Hour)
	same(t, "ORG-AC29 at its end", works(newer, service.VerifyEmail), false)
	_, err := w.Verify(newer)
	is(t, "ORG-AC29 used at its end", err, service.ErrNotFound)
	same(t, "ORG-AC29 one that has another hour", works(reset, service.ResetPassword), true)

	if _, err := w.CreateLink(service.Link{UserID: ada.ID, For: service.VerifyEmail, Email: "a@x.example"}); err == nil {
		t.Error("ORG-AC29 a link is made that has no end")
	}
	if _, err := w.CreateLink(service.Link{UserID: "nobody", For: service.VerifyEmail, Email: "a@x.example", Until: w.now.Add(time.Hour)}); err == nil {
		t.Error("ORG-AC29 a link is made for nobody")
	}
	for _, raw := range []string{"", "%", newer + " ", strings.ToUpper(reset)} {
		if works(raw, service.ResetPassword) {
			t.Errorf("ORG-AC29 the link %q works", raw)
		}
	}
	w.must(w.DeleteUser(omar.ID))
	same(t, "ORG-AC29 one of an account that is gone", works(his, service.VerifyEmail), false)
}

func TestAnInviteLetsInWhoItWasSentToAndOnce(t *testing.T) { // ORG-AC13, ORG-AC14
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id, other := w.organization("Boxworks", ada), w.organization("Other", omar)
	raw := w.invites(id, ada, "MIA@X.example", service.Admin)

	got, err := w.LookAtInvite(raw)
	if err != nil || got.Organization != id || got.Role != service.Admin || got.By != ada.ID || !strings.EqualFold(got.Email, mia.Username) ||
		!got.SentAt.Equal(noon) || !got.Until.Equal(noon.Add(7*24*time.Hour)) {
		t.Errorf("ORG-R7 the invite is %+v, %v", got, err)
	}
	_, err = w.Join(raw, omar.ID)
	is(t, "ORG-R7 somebody else joins by it", err, service.ErrForSomebodyElse)
	_, err = w.Join(raw, "nobody")
	if err == nil {
		t.Error("ORG-R7 nobody joins by it")
	}
	same(t, "ORG-R7 after they tried it waits", w.waiting(id), []string{got.Email})
	same(t, "ORG-R7 and the people are", w.people(id), "ada=owner")

	w.now = noon.Add(time.Hour)
	joined, err := w.Join(raw, mia.ID)
	if err != nil || joined.Organization != id || joined.UserID != mia.ID || joined.Role != service.Admin || !joined.Since.Equal(w.now) {
		t.Errorf("ORG-R7 mia joins as %+v, %v", joined, err)
	}
	same(t, "ORG-R7 the people are now", w.people(id), "ada=owner mia=admin")
	same(t, "ORG-R7 no invite waits", w.waiting(id), []string{})
	w.must(w.SetRole(id, mia.ID, service.Member))
	_, err = w.Join(raw, mia.ID)
	is(t, "ORG-R7 the same invite again", err, service.ErrNotFound)
	same(t, "ORG-R7 it gives no role back", role(w, id, mia.ID), service.Member)
	same(t, "ORG-R6 the people of the other one", w.people(other), "omar=owner")

	_, _, err = w.CreateInvite(service.Invite{Organization: id, Email: "Mia@x.example", Role: service.Admin, By: ada.ID, Until: w.now.Add(time.Hour)})
	is(t, "ORG-R7 an invite for a member", err, service.ErrAlreadyMember)
}

func TestAnInviteThatNoLongerWorks(t *testing.T) { // ORG-AC14
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia := w.account("ada"), w.account("omar"), w.account("mia")
	id, other := w.organization("Boxworks", ada), w.organization("Other", omar)
	dead := func(what, raw string) {
		t.Helper()
		_, err := w.LookAtInvite(raw)
		is(t, "ORG-R7 a look at "+what, err, service.ErrNotFound)
		_, err = w.Join(raw, mia.ID)
		is(t, "ORG-R7 joining by "+what, err, service.ErrNotFound)
		same(t, "ORG-R7 the people, after "+what, w.people(id), "ada=owner")
	}
	dead("none", "")
	dead("a made up one", "made-up")

	old := w.invites(id, ada, "mia@x.example", service.Admin)
	elsewhere := w.invites(other, omar, "mia@x.example", service.Member)
	newer := w.invites(id, ada, "MIA@x.example", service.Member)
	dead("one with a newer one", old)
	same(t, "ORG-R7 after a second one to the same address there waits", len(w.waiting(id)), 1)

	all, err := w.Invites(id)
	w.must(err)
	taken, err := w.TakeBackInvite(other, all[0].ID, omar.ID)
	is(t, "ORG-R6 another organization takes it back", err, nil)
	same(t, "ORG-R6 another organization takes it back", taken, false)
	if _, err := w.LookAtInvite(newer); err != nil {
		t.Errorf("ORG-R6 another organization ended it: %v", err)
	}
	taken, err = w.TakeBackInvite(id, all[0].ID, ada.ID)
	is(t, "ORG-R7 taking it back", err, nil)
	same(t, "ORG-R7 taking it back", taken, true)
	dead("one taken back", newer)

	late := w.invites(id, ada, "mia@x.example", service.Member)
	w.now = noon.Add(7*24*time.Hour - time.Second)
	if _, err := w.LookAtInvite(late); err != nil {
		t.Errorf("ORG-R7 a second before its end: %v", err)
	}
	w.now = noon.Add(7 * 24 * time.Hour)
	dead("one whose time is over", late)
	same(t, "ORG-R7 one whose time is over waits no more", w.waiting(id), []string{})
	_, err = w.LookAtInvite(elsewhere)
	is(t, "ORG-R7 the other organization's, at the same moment", err, service.ErrNotFound)

	if _, _, err := w.CreateInvite(service.Invite{Organization: id, Email: "a@x.example", Role: service.Member, By: ada.ID}); err == nil {
		t.Error("ORG-R7 an invite is made that has no end")
	}
}

func TestOnlyWhoMayInvitesSomebody(t *testing.T) { // ORG-AC14, ORG §5a
	t.Parallel()
	w := newWorld(t)
	ada, omar, mia, eve := w.account("ada"), w.account("omar"), w.account("mia"), w.account("eve")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, omar, service.Admin)
	w.joins(id, ada, mia, service.Member)
	w.organization("Eve's", eve)
	may := map[string][]service.Role{
		ada.ID: {service.Owner, service.Admin, service.Member}, omar.ID: {service.Admin, service.Member}, mia.ID: nil, eve.ID: nil, "nobody": nil,
	}
	for by, roles := range may {
		for _, role := range []service.Role{service.Owner, service.Admin, service.Member} {
			var want error = service.ErrMayNotInvite
			for _, one := range roles {
				if one == role {
					want = nil
				}
			}
			email := by + "." + string(role) + "@x.example" // one of its own: whose another is counts too
			_, _, err := w.CreateInvite(service.Invite{Organization: id, Email: email, Role: role, By: by, Until: w.now.Add(time.Hour)})
			is(t, "ORG §5a "+by+" invites somebody as "+string(role), err, want)
		}
	}
}

// TestAnAdminNeitherReplacesNorTakesBackAnOwnersInvite. Whoever sent it and is an owner now
// makes it one of an owner's, whatever it lets somebody be.
func TestAnAdminNeitherReplacesNorTakesBackAnOwnersInvite(t *testing.T) { // ORG-AC14, M2
	t.Parallel()
	for _, role := range []service.Role{service.Owner, service.Admin, service.Member} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, lea, omar, kim, jon, mia := w.account("ada"), w.account("lea"), w.account("omar"), w.account("kim"), w.account("jon"), w.account("mia")
			id := w.organization("Boxworks", ada)
			w.joins(id, ada, lea, service.Owner)
			w.joins(id, ada, omar, service.Admin)
			w.joins(id, ada, kim, service.Admin)
			w.joins(id, ada, jon, service.Member)
			w.organization("Mia's", mia)
			invites := func(by access.User, email string, as service.Role) (string, service.Invite, error) {
				return w.CreateInvite(service.Invite{Organization: id, Email: email, Role: as, By: by.ID, Until: w.now.Add(time.Hour)})
			}
			takes := func(what string, i service.Invite, by string, want error) {
				t.Helper()
				taken, err := w.TakeBackInvite(id, i.ID, by)
				is(t, "M2 "+what, err, want)
				same(t, "M2 "+what, taken, want == nil)
			}

			raw, hers, err := invites(ada, "eve@x.example", role)
			w.must(err)
			_, _, err = invites(omar, "Eve@x.example", service.Member)
			is(t, "M2 an admin replaces it", err, service.ErrOwnersInvite)
			takes("an admin takes it back", hers, omar.ID, service.ErrOwnersInvite)
			for what, by := range map[string]string{"a member": jon.ID, "an owner of another one": mia.ID, "nobody": "nobody", "no name": ""} {
				takes(what+" takes it back", hers, by, service.ErrMayNotInvite)
			}
			if still, err := w.LookAtInvite(raw); err != nil || still != hers {
				t.Errorf("M2 after that it is %+v, %v; want %+v", still, err, hers)
			}

			_, leas, err := invites(lea, "eve@x.example", service.Member)
			is(t, "M2 another owner replaces it", err, nil)
			taken, err := w.TakeBackInvite(id, hers.ID, ada.ID)
			is(t, "M2 the one that was replaced is taken back", err, nil)
			same(t, "M2 the one that was replaced is taken back", taken, false)
			takes("another owner takes it back", leas, ada.ID, nil)

			_, _, err = invites(omar, "eve@x.example", service.Member)
			w.must(err)
			_, kims, err := invites(kim, "eve@x.example", service.Admin)
			is(t, "M2 an admin replaces another admin's", err, nil)
			takes("an admin takes back another admin's", kims, omar.ID, nil)
			_, his, err := invites(omar, "eve@x.example", service.Member)
			w.must(err)
			takes("an owner takes back an admin's", his, ada.ID, nil)

			// When its time is over it is none any more.
			_, _, err = invites(ada, "eve@x.example", role)
			w.must(err)
			w.now = w.now.Add(time.Hour)
			_, _, err = invites(omar, "eve@x.example", service.Member)
			is(t, "M2 an admin invites whom an owner invited, after the end of that", err, nil)

			// The one who sent it is no owner any more.
			_, _, err = invites(lea, "eve@x.example", service.Member)
			w.must(err)
			w.must(w.SetRole(id, lea.ID, service.Admin))
			_, _, err = invites(omar, "eve@x.example", service.Member)
			is(t, "M2 an admin replaces one of somebody who is an admin by now", err, nil)
		})
	}
}

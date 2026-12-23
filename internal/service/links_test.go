package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

var everyLink = []service.LinkFor{service.VerifyEmail, service.ResetPassword, service.ChangeEmail}

func (w *world) link(userID string, what service.LinkFor, life time.Duration) string {
	w.t.Helper()
	raw, err := w.CreateLink(service.Link{UserID: userID, For: what, Email: "sent@x.example", Until: w.now.Add(life)})
	w.must(err)
	return raw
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
					_, err := w.UseLink(raw, other)
					is(t, "ORG-AC29 used to "+string(other), err, service.ErrNotFound)
				}
			}
			got, err := w.UseLink(raw, what)
			check("ORG-AC29 the first use", got, err)
			_, err = w.UseLink(raw, what)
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
	_, err := w.UseLink(newer, service.VerifyEmail)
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
	taken, err := w.TakeBackInvite(other, all[0].ID)
	is(t, "ORG-R6 another organization takes it back", err, nil)
	same(t, "ORG-R6 another organization takes it back", taken, false)
	if _, err := w.LookAtInvite(newer); err != nil {
		t.Errorf("ORG-R6 another organization ended it: %v", err)
	}
	taken, err = w.TakeBackInvite(id, all[0].ID)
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
			_, _, err := w.CreateInvite(service.Invite{Organization: id, Email: "new@x.example", Role: role, By: by, Until: w.now.Add(time.Hour)})
			is(t, "ORG §5a "+by+" invites somebody as "+string(role), err, want)
		}
	}
}

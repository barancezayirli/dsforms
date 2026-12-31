package service_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/service"
)

// Whoever is out of an organization gets no new message of its forms at any address that was
// theirs while they were in it (ORG-R9): a form can have one from before a change of email.

// moves gives an account another email as its owner does, through a link.
func (w *world) moves(who access.User, name string) error {
	w.t.Helper()
	raw, err := w.CreateLink(service.Link{UserID: who.ID, For: service.ChangeEmail, Email: name + "@x.example", Until: w.now.Add(time.Hour)})
	w.must(err)
	_, _, err = w.SetEmailByLink(raw)
	return err
}

// out fails unless these, by name, are the addresses an organization still has to stop at.
func (w *world) out(what, organization, names string) {
	w.t.Helper()
	got, err := w.Leavers(organization)
	w.must(err)
	for i := range got {
		got[i] = strings.ToLower(strings.TrimSuffix(got[i], "@x.example"))
	}
	slices.Sort(got)
	same(w.t, "ORG-AC14 whose addresses are left, "+what, strings.Join(got, " "), names)
}

func TestWhoeverIsOutLeavesWithEveryAddressTheyHad(t *testing.T) { // ORG-AC14, S1
	t.Parallel()
	type story struct {
		*world
		ada, mia, jon access.User
		id, other     string // mia and jon are in the first, mia and its owner in the other
	}
	leaves := func(s *story, id string, who access.User) { s.must(s.RemoveMember(id, who.ID, who.ID)) }
	moves := func(s *story, who access.User, names ...string) {
		for _, name := range names {
			s.must(s.moves(who, name))
		}
	}
	for what, tc := range map[string]struct {
		do          func(s *story)
		here, there string
	}{
		"no change":          {func(s *story) { leaves(s, s.id, s.mia) }, "mia", ""},
		"changed once":       {func(s *story) { moves(s, s.mia, "mia2"); leaves(s, s.id, s.mia) }, "mia mia2", ""},
		"changed twice":      {func(s *story) { moves(s, s.mia, "mia2", "mia3"); leaves(s, s.id, s.mia) }, "mia mia2 mia3", ""},
		"changed and back":   {func(s *story) { moves(s, s.mia, "mia2", "mia"); leaves(s, s.id, s.mia) }, "mia mia2", ""},
		"in capitals":        {func(s *story) { moves(s, s.mia, "MIA", "Mia2", "mIA2"); leaves(s, s.id, s.mia) }, "mia mia2", ""},
		"still a member":     {func(s *story) { moves(s, s.mia, "mia2", "mia3") }, "", ""},
		"another's change":   {func(s *story) { moves(s, s.jon, "jon2"); leaves(s, s.id, s.mia) }, "mia", ""},
		"out of both":        {func(s *story) { moves(s, s.mia, "mia2"); leaves(s, s.id, s.mia); leaves(s, s.other, s.mia) }, "mia mia2", "mia mia2"},
		"changed when out":   {func(s *story) { leaves(s, s.id, s.mia); moves(s, s.mia, "mia2"); leaves(s, s.other, s.mia) }, "mia", "mia mia2"},
		"removed by another": {func(s *story) { moves(s, s.mia, "mia2"); s.must(s.RemoveMember(s.id, s.mia.ID, s.ada.ID)) }, "mia mia2", ""},
		"the account goes":   {func(s *story) { moves(s, s.mia, "mia2"); s.must(s.DeleteUser(s.mia.ID)) }, "mia mia2", "mia mia2"},
		"written beside the program": {func(s *story) {
			s.emailBecomes(s.mia, "mia2@x.example")
			_, err := s.DB().Exec("DELETE FROM members WHERE user_id = ? AND organization_id = ?", s.mia.ID, s.id)
			s.must(err)
		}, "mia mia2", ""},
		"an address from before they joined": {func(s *story) {
			nia := s.account("nia")
			moves(s, nia, "nia2")
			s.joins(s.id, s.ada, access.User{ID: nia.ID, Username: "nia2@x.example"}, service.Member)
			moves(s, nia, "nia3")
			leaves(s, s.id, nia)
		}, "nia2 nia3", ""},

		// Back, they are no leaver at all. What the forms had and have still is known when
		// they go again.
		"back": {func(s *story) {
			moves(s, s.mia, "mia2")
			leaves(s, s.id, s.mia)
			s.joins(s.id, s.ada, access.User{ID: s.mia.ID, Username: "mia2@x.example"}, service.Member)
		}, "", ""},
		"back and out again": {func(s *story) {
			moves(s, s.mia, "mia2")
			leaves(s, s.id, s.mia)
			s.joins(s.id, s.ada, access.User{ID: s.mia.ID, Username: "mia2@x.example"}, service.Member)
			leaves(s, s.id, s.mia)
		}, "mia mia2", ""},
		"back with another address": {func(s *story) {
			leaves(s, s.id, s.mia)
			moves(s, s.mia, "mia2")
			s.joins(s.id, s.ada, access.User{ID: s.mia.ID, Username: "mia2@x.example"}, service.Member)
		}, "", ""},

		// Somebody else has the address by now.
		"a member has it":       {func(s *story) { moves(s, s.mia, "mia2"); moves(s, s.jon, "mia"); leaves(s, s.id, s.mia) }, "mia2", ""},
		"a member has it since": {func(s *story) { leaves(s, s.id, s.mia); moves(s, s.mia, "mia2"); moves(s, s.jon, "MIA") }, "", ""},
		"a member had it, and goes too": {func(s *story) {
			moves(s, s.mia, "mia2")
			moves(s, s.jon, "mia")
			leaves(s, s.id, s.mia)
			leaves(s, s.id, s.jon)
		}, "jon mia mia2", ""},
		"somebody has it who is in no such": {func(s *story) { moves(s, s.mia, "mia2"); s.account("mia"); leaves(s, s.id, s.mia) }, "mia mia2", ""},
		"a member of the other has it by now": {func(s *story) {
			moves(s, s.mia, "mia2")
			nia := s.account("mia")
			s.joins(s.other, s.anOwnerOf(s.other), nia, service.Member)
			leaves(s, s.id, s.mia)
			leaves(s, s.other, s.mia)
		}, "mia mia2", "mia2"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			omar := w.account("omar")
			s := &story{world: w, ada: w.account("ada"), mia: w.account("mia"), jon: w.account("jon")}
			s.id, s.other = w.organization("Boxworks", s.ada), w.organization("Other", omar)
			w.joins(s.id, s.ada, s.mia, service.Member)
			w.joins(s.id, s.ada, s.jon, service.Member)
			w.joins(s.other, omar, s.mia, service.Member)
			tc.do(s)
			w.out("here", s.id, tc.here)
			w.out("in the other organization", s.other, tc.there)
		})
	}
}

// anOwnerOf is an owner's account, to invite with.
func (w *world) anOwnerOf(id string) access.User { return access.User{ID: w.anOwner(id, "")} }

// TestAnAddressIsDoneOnce: what was taken off once is no more to do, one address at a time.
func TestAnAddressIsDoneOnce(t *testing.T) { // ORG-AC14, S1
	t.Parallel()
	w := newWorld(t)
	ada, mia := w.account("ada"), w.account("mia")
	id := w.organization("Boxworks", ada)
	w.joins(id, ada, mia, service.Member)
	w.must(w.moves(mia, "mia2"))
	w.must(w.RemoveMember(id, mia.ID, ada.ID))
	w.must(w.LeaverDone(id, "MIA@x.example"))
	w.out("after the old one is done", id, "mia2")
	w.must(w.LeaverDone(id, "mia2@x.example"))
	w.out("after both are done", id, "")
	if _, err := w.DB().Exec("DELETE FROM organizations WHERE id = ?", id); err != nil {
		t.Errorf("ORG-R9 an organization with addresses noted can't be deleted: %v", err)
	}
}

// TestAChangeThatIsRefusedNotesNothing, whether another has the address or the write breaks off.
func TestAChangeThatIsRefusedNotesNothing(t *testing.T) { // ORG-AC14, S1
	t.Parallel()
	for what, hinders := range map[string]func(w *world){
		"somebody has the address": func(w *world) { w.account("jon") },
		"the write breaks off": func(w *world) {
			w.have("CREATE TRIGGER zz_full AFTER UPDATE OF username ON users BEGIN SELECT RAISE(ABORT, 'the disk is full'); END")
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, mia := w.account("ada"), w.account("mia")
			id := w.organization("Boxworks", ada)
			w.joins(id, ada, mia, service.Member)
			raw, err := w.CreateLink(service.Link{UserID: mia.ID, For: service.ChangeEmail, Email: "jon@x.example", Until: w.now.Add(time.Hour)})
			w.must(err)
			hinders(w)
			kept := dbfail.Keep(t, w.DB())
			if _, _, err := w.SetEmailByLink(raw); err == nil {
				t.Fatal("ORG-AC14 the email is changed all the same")
			}
			if changed := kept.Changed(); changed != "" {
				t.Errorf("ORG-AC14 the change failed, and left\n%s", changed)
			}
			w.must(w.RemoveMember(id, mia.ID, ada.ID))
			w.out("after a change that was none", id, "mia")
		})
	}
}

// TestChangedAndRemovedAtTheSameMoment: whichever is first, the address from before is known,
// and the new one where it was theirs in the organization.
func TestChangedAndRemovedAtTheSameMoment(t *testing.T) { // ORG-AC14, S1
	t.Parallel()
	for range 5 {
		w := newWorld(t)
		ada, mia := w.account("ada"), w.account("mia")
		id := w.organization("Boxworks", ada)
		w.joins(id, ada, mia, service.Member)
		w.must(w.moves(mia, "mia2"))
		raw, err := w.CreateLink(service.Link{UserID: mia.ID, For: service.ChangeEmail, Email: "mia3@x.example", Until: w.now.Add(time.Hour)})
		w.must(err)
		got := w.atOnce(
			func(m *service.Main) error { _, _, err := m.SetEmailByLink(raw); return err },
			func(m *service.Main) error { return m.RemoveMember(id, mia.ID, ada.ID) })
		is(t, "ORG-AC14 the change", got[0], nil)
		is(t, "ORG-AC14 the removal", got[1], nil)
		all, err := w.Leavers(id)
		w.must(err)
		if len(all) == 3 {
			w.out("the change was first", id, "mia mia2 mia3")
		} else {
			w.out("the removal was first", id, "mia mia2")
		}
	}
}

// TestAFormerAddressStaysUntilTheAccountOrTheOrganizationIsDeleted, as the page about privacy says it: also of somebody who left
// long ago. Whoever is in no organization has none kept.
func TestAFormerAddressStaysUntilTheAccountOrTheOrganizationIsDeleted(t *testing.T) { // LCH-R3
	t.Parallel()
	for what, ends := range map[string]func(w *world, mia, ada access.User, id string){
		"the account is deleted": func(w *world, mia, _ access.User, _ string) { w.must(w.DeleteAccount(w.checked("mia2@x.example"))) },
		"the organization is deleted": func(w *world, _, ada access.User, id string) {
			w.must(w.DeleteOrganization(id, "Boxworks", ada.ID))
			w.must(w.OrganizationGone(id))
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			ada, mia, nia := w.account("ada"), w.account("mia"), w.account("nia")
			id := w.organization("Boxworks", ada)
			w.joins(id, ada, mia, service.Member)
			has := func(when, address string, want ...string) {
				t.Helper()
				var got []string
				for _, column := range dbfail.Holding(t, w.DB(), address+"@x.example") {
					if column != "links.email" { // of the link that changed it, which goes with its hours
						got = append(got, column)
					}
				}
				if !slices.Equal(got, want) {
					t.Errorf("LCH-R3 %s, %s stands in %q, want %q", when, address, got, want)
				}
			}
			w.must(w.moves(nia, "nia2"))
			has("changed by somebody in no organization", "nia")
			w.must(w.moves(mia, "mia2"))
			has("changed by a member", "mia", "former_emails.email")
			w.must(w.RemoveMember(id, mia.ID, mia.ID))
			for _, address := range []string{"mia", "mia2"} {
				w.must(w.LeaverDone(id, address+"@x.example")) // it was taken off the forms
			}
			w.now = w.now.AddDate(3, 0, 0)
			has("three years after she left", "mia", "former_emails.email")
			ends(w, mia, ada, id)
			has("once "+what, "mia")
		})
	}
}

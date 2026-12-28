package hosted

import (
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// What only an owner does, as an admin meets it on the pages of an organization.

// TestAnAdminReadsWhoCanExportEverything, whom to ask included. An owner has the tab, and a member
// is told nothing of it.
func TestAnAdminReadsWhoCanExportEverything(t *testing.T) { // PAY-AC33
	t.Parallel()
	o := newTeam(t)
	kim := o.joined("kim@people.example", service.Member)
	const alone, tab = "Only the owner can export everything or delete the organization. The owner is ada@people.example.", "/admin/organization/data"
	settings := func() string { return o.sees(o.at("/organization")) }
	if page := settings(); !strings.Contains(page, tab) || strings.Contains(seen(page), "can export everything") {
		t.Errorf("PAY-AC33 the owner reads %q", seen(page))
	}
	o.must(o.main.SetRole(o.id, o.mia.ID, service.Admin, o.ada.ID))
	o.as(o.mia)
	if page := settings(); strings.Contains(page, tab) || !strings.Contains(seen(page), alone) {
		t.Errorf("PAY-AC33 an admin reads %q, want %q and no tab", seen(page), alone)
	}
	o.as(kim)
	if page := settings(); strings.Contains(page, tab) || strings.Contains(seen(page), "export") {
		t.Errorf("PAY-AC33 a member reads %q", seen(page))
	}
}

// TestAnAdminLeavesAnOwnersInviteAlone: they neither invite an owner nor send again or take back
// what an owner sent, and read whom to ask. Their own they can.
func TestAnAdminLeavesAnOwnersInviteAlone(t *testing.T) { // ORG-AC11, ORG-AC12
	t.Parallel()
	o := newTeam(t)
	o.must(o.main.SetRole(o.id, o.mia.ID, service.Admin, o.ada.ID))
	o.invited("ivy@people.example", service.Member)
	o.as(o.mia)
	const ask = "Only an owner can do this. Ask ada@people.example."
	invites := func() (all string) {
		o.must(o.main.DB().QueryRow("SELECT group_concat(id || email || sent_at) FROM invites").Scan(&all))
		return all
	}
	before, letters := invites(), len(o.letters.links)
	o.then(o.at("/members/invite"), url.Values{"email": {"kim@people.example"}, "role": {"owner"}}, 200, ask)
	for _, does := range []string{"again", "back"} {
		o.then(o.at("/members/invites/"+o.waiting("ivy@people.example")+"/"+does), nothing, 303)
		o.then(o.at("/members"), nil, 200, ask)
	}
	if after := invites(); after != before || len(o.letters.links) != letters {
		t.Errorf("ORG-AC11 an admin was refused, and the invites are\n%s, before\n%s", after, before)
	}
	o.invited("kim@people.example", service.Member)
	o.then(o.at("/members/invites/"+o.waiting("kim@people.example")+"/back"), nothing, 303)
	o.then(o.at("/members"), nil, 200, "The invite to kim@people.example was taken back.")
}

// TestAnAddressGetsNoMoreInvitesThanItMay, by either button, and the page says why.
func TestAnAddressGetsNoMoreInvitesThanItMay(t *testing.T) { // ORG-AC11, ORG-D17
	t.Parallel()
	o := newTeam(t)
	const enough = "Too many invites were sent. Try again later."
	form := url.Values{"email": {"ivy@people.example"}, "role": {"member"}}
	for n := range atOnceToOne {
		o.then(o.at("/members/invite"), form, 303)
		o.then(o.at("/members"), nil, 200, "Invite sent to ivy@people.example.")
		if got := len(o.letters.links); got != n+1 {
			t.Errorf("ORG-AC11 after %d invites %d emails went out", n+1, got)
		}
	}
	o.then(o.at("/members/invite"), form, 200, enough)
	o.then(o.at("/members/invites/"+o.waiting("ivy@people.example")+"/again"), nothing, 303)
	o.then(o.at("/members"), nil, 200, enough)
	if got := len(o.letters.links); got != atOnceToOne {
		t.Errorf("ORG-AC11 %d emails went to one address, want %d", got, atOnceToOne)
	}
}

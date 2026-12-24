package main

// Without a script, Remove and Leave are asked on a page first (T16 of phase 2). The way of a
// person who says yes is in e2e/service-ways.spec.ts; here, who is asked at all.

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

func TestWhatIsNotAskedYetIsAskedOfWhoMayDoItAndDoesNothing(t *testing.T) { // ORG-AC33
	t.Parallel()
	h := theService(t, withContact)
	if err := h.main.SetRole(h.acme, h.mia.ID, service.Admin, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	owner, admin := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	unasked := func(v *visitor, path string) answer {
		return plainly(v.lands(v.post(v.root+"/admin"+path, url.Values{"ask": {"first"}})))
	}
	stillIn := func(item string, want int) {
		t.Helper()
		members, err := h.main.Members(h.acme)
		if err != nil || len(members) != want {
			t.Errorf("%s: %d members, %v; want %d", item, len(members), err, want)
		}
	}

	asked := unasked(owner, "/members/"+h.mia.ID+"/remove")
	asked.saysAll(t, "the owner is asked", "Remove "+h.mia.Username+"?", "They lose access to", "Cancel")
	if asked.status != http.StatusOK || asked.formTo("/members/"+h.mia.ID+"/remove") == nil || strings.Contains(asked.body, `name="ask"`) {
		t.Errorf("the page that asks (%d) does not send the yes to where it was asked from, or asks again", asked.status)
	}
	admin.get(admin.root + "/admin/members") // what is said of it goes before the next
	unasked(admin, "/members/"+h.ada.ID+"/remove").saysNone(t, "an admin who would remove an owner is not asked", "Remove "+h.ada.Username+"?")
	unasked(owner, "/organization/leave").saysAll(t, "the only owner is not asked", "You are the only owner.")
	stillIn("after all that was asked", 2)

	unasked(admin, "/organization/leave").saysAll(t, "an admin is asked before leaving", "You lose access at once")
	stillIn("after the question of leaving", 2)
}

package main

import (
	"net/http"
	"testing"

	roles "github.com/barancezayirli/formward/internal/service"
)

// TestTheOnlyOwnerOfSeveralOrganizationsStays: each of them is named, and the words are those of more than one.
func TestTheOnlyOwnerOfSeveralOrganizationsStays(t *testing.T) { // LCH-R12, PAY-R22, design E11
	t.Parallel()
	h := theService(t, withOwner)
	g, ben := h.asker(), h.as(h.ben, h.box)
	h.joinsAs(h.ada, h.box, h.ben, roles.Owner)
	h.becomes(h.mia, h.acme, roles.Owner)
	q := g.asksFor(anAccount, h.ada.ID, theyAsked) // while each has another one
	h.becomes(h.mia, h.acme, roles.Member)
	h.becomes(h.ben, h.box, roles.Member)
	page := must(t, ben.opensIt(q), http.StatusOK)
	page.saysAll(t, "LCH-R12 E11", " need an owner first", acmeName, boxName,
		h.ada.Username+" is their only owner. Somebody else has to become an owner of each, or the organizations are deleted first.")
	asksNoMore(t, "of the only owner of two", page)
}

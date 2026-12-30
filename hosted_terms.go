package main

// Which pages of the app can be used before new terms are accepted: those to leave with what is
// one's own (design E5).

import (
	"net/http"
	"strings"
)

// asksTerms answers with the page that asks userID to accept the new terms, where that is due and
// the request is for a page that waits for it, and says whether it answered. root is that of the
// organization of the request, "" at an address of none.
func (h *hosting) asksTerms(w http.ResponseWriter, r *http.Request, root, userID string) bool {
	return !openBeforeTerms(r, root, h.accounts.Sells) && h.accounts.AsksTerms(w, r, userID)
}

// openBeforeTerms says whether a request is one of those to leave: to delete the account, to take
// an organization along, delete it, leave it (from its page, which is read) or make somebody else
// an owner, and, where plans are sold, to end one first. Whom each is for is the route's to say.
func openBeforeTerms(r *http.Request, root string, sells bool) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, root+"/admin/")
	if !ok {
		return false
	}
	reads, sends := r.Method == http.MethodGet || r.Method == http.MethodHead, r.Method == http.MethodPost
	switch rest {
	case "account/delete", "organization/data", "organization/delete":
		return reads || sends
	case "organization", "organization/data/file", "members":
		return reads
	case "organization/leave":
		return sends
	case "plan", "plan/payment":
		return sells && reads
	case "plan/cancel":
		return sells && sends
	}
	id, member := strings.CutPrefix(rest, "members/")
	id, role := strings.CutSuffix(id, "/role")
	return sends && member && role && !strings.Contains(id, "/")
}

package hosted

// The invites a browser has opened. A link's secret leaves the address for a cookie, and a
// form of an invite's page names its invite by id, so that it does what its page showed,
// whatever was opened meanwhile.

import (
	"net/http"
	"slices"
)

// invitesKept is how many of them a browser keeps, so that as many tabs work beside each
// other.
const invitesKept = 5

// openedMeanwhile is said where the invite of a page is no longer one of those.
const openedMeanwhile = "Another invite was opened in this browser meanwhile. This page shows that one."

// keptInvite is one of them. Its id is "" until its page is shown.
type keptInvite struct{ secret, id string }

// keptIn is what a browser keeps, the invite of the link it opened last first.
func (a *Accounts) keptIn(r *http.Request) (kept []keptInvite) {
	fields, ok := a.sealed(r, inviteCookie)
	if !ok || len(fields)%2 != 0 {
		return nil
	}
	for pair := range slices.Chunk(fields, 2) {
		kept = append(kept, keptInvite{pair[0], pair[1]})
	}
	return kept
}

func (a *Accounts) keepInvites(w http.ResponseWriter, kept []keptInvite) {
	if len(kept) == 0 {
		http.SetCookie(w, &http.Cookie{Name: inviteCookie, Path: "/", MaxAge: -1})
		return
	}
	fields := make([]string, 0, 2*len(kept))
	for _, one := range kept {
		fields = append(fields, one.secret, one.id)
	}
	a.cookie(w, inviteCookie, inviteLife, fields...)
}

// openedByLink puts the secret of a link before the others.
func (a *Accounts) openedByLink(w http.ResponseWriter, r *http.Request, secret string) {
	first, others := keptInvite{secret: secret}, []keptInvite{}
	for _, one := range a.keptIn(r) {
		if one.secret == secret {
			first = one
		} else {
			others = append(others, one)
		}
	}
	kept := append([]keptInvite{first}, others...)
	a.keepInvites(w, kept[:min(len(kept), invitesKept)])
}

// shownInvite notes which invite a kept secret is of, as its page is shown.
func (a *Accounts) shownInvite(w http.ResponseWriter, r *http.Request, secret, id string) {
	kept := a.keptIn(r)
	for i := range kept {
		if kept[i].secret == secret {
			kept[i].id = id
			a.keepInvites(w, kept)
			return
		}
	}
}

// forgetInvite drops an invite that was answered.
func (a *Accounts) forgetInvite(w http.ResponseWriter, r *http.Request, id string) {
	a.keepInvites(w, slices.DeleteFunc(a.keptIn(r), func(one keptInvite) bool { return one.id == id }))
}

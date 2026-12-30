package hosted

// The new terms, asked for once before anything else of the app (planning/design/batch-10,
// terms.changed). Which addresses stay open before is the front door's.

import (
	"log"
	"net/http"
	"strings"

	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

const termsPage = "/account/terms"

// AsksTerms answers with the page that asks userID to accept the new terms, where that is due,
// and says whether it answered. What can't be read lets nobody further. What was sent with the
// request is not done, then or later: from there the page leads home.
func (a *Accounts) AsksTerms(w http.ResponseWriter, r *http.Request, userID string) bool {
	due, err := a.termsDue(userID)
	if err != nil {
		log.Printf("front door: terms: %v", err)
		a.broke(w, err)
		return true
	}
	if !due {
		return false
	}
	to := r.URL.RequestURI()
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		to = a.root + "/admin"
	}
	a.askTerms(w, userID, to, "")
	return true
}

// termsDue says whether somebody is to be asked now: they have not accepted the terms of now,
// they were told of them by email, and the day from which they hold for them has come.
func (a *Accounts) termsDue(userID string) (bool, error) {
	// Before the day of the text nobody is asked, and nothing needs to be read.
	if a.Now().Before(a.Text.From) {
		return false, nil
	}
	accepted, told, err := a.Store.ToldOfTerms(userID, a.Text.Version)
	if err != nil || accepted || told.IsZero() {
		return false, err
	}
	return !a.Now().Before(holdsFrom(a.Text.From, told)), nil
}

// askTerms answers with the page, which leads to to once the terms are accepted.
func (a *Accounts) askTerms(w http.ResponseWriter, userID, to, wrong string) {
	of, err := a.Store.MembershipsOf(userID)
	if err != nil {
		a.broke(w, err)
		return
	}
	d := handler.TermsData{Send: termsPage, AssetVer: a.AssetVer, Day: date.Day(a.Text.From), Changed: a.Text.Changed, Version: a.Text.Version,
		To: to, Wrong: wrong, Delete: a.root + "/admin/account/delete",
		Words: []handler.Piece{{Text: "I accept the new "}, {Text: "terms", Href: "/terms"}}}
	// Everything can be taken along by an owner alone: of the organization they are at, or else
	// of one that they own.
	for _, one := range of {
		root, ok := urlsafe.Root(one.Organization)
		if ok && one.Role == service.Owner && (d.Export == "" || strings.HasPrefix(to, root+"/")) {
			d.Export = root + "/admin/organization/data"
		}
	}
	a.page(w, "terms.html", http.StatusForbidden, d)
}

// acceptTerms keeps that whoever is signed in accepts the version that their page showed.
func (a *Accounts) acceptTerms(w http.ResponseWriter, r *http.Request) {
	who, err := a.visiting(r)
	if err != nil {
		a.broke(w, err)
		return
	}
	if who.ID == "" {
		http.Redirect(w, r, a.root+"/admin/login", http.StatusSeeOther)
		return
	}
	to := r.PostFormValue("next")
	if !urlsafe.RelativePath(to) {
		to = a.root + "/admin"
	}
	// A page of another version showed another text: nothing of it is accepted.
	if r.PostFormValue("version") != a.Text.Version {
		due, err := a.termsDue(who.ID)
		switch {
		case err != nil:
			a.broke(w, err)
		case due:
			a.askTerms(w, who.ID, to, "")
		default:
			http.Redirect(w, r, to, http.StatusSeeOther)
		}
		return
	}
	if r.PostFormValue("terms") == "" {
		a.askTerms(w, who.ID, to, acceptTheTerms)
		return
	}
	if err := a.Store.AcceptTerms(who.ID, a.Text.Version); err != nil {
		a.broke(w, err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

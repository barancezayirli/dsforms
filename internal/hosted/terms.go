package hosted

// The new terms, asked for once before anything else of the app (planning/design/batch-10,
// terms.changed). Which addresses stay open before is the front door's.

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/date"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/legal"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

const termsPage = "/account/terms"

// terms are the terms of now, the zero page where the program has none.
func (a *Accounts) terms() legal.Page {
	if len(a.Texts) == 0 {
		return legal.Page{}
	}
	return a.Texts[0]
}

// AsksTerms answers with the page that asks userID to accept the new terms, where that is due,
// and says whether it answered. What can't be read lets nobody further. What was sent with the
// request is not done, then or later: from there the page leads home.
func (a *Accounts) AsksTerms(w http.ResponseWriter, r *http.Request, userID string) bool {
	from, due, err := a.termsDue(userID)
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
	a.askTerms(w, userID, from, to, "")
	return true
}

// termsDue says whether somebody is to be asked now: they have not accepted the terms of now,
// they were told of them by email, and the day from which they hold for them has come. from is
// that day.
func (a *Accounts) termsDue(userID string) (from time.Time, due bool, err error) {
	terms := a.terms()
	// Before the day of the text nobody is asked, and nothing needs to be read.
	if a.Now().Before(terms.From) {
		return from, false, nil
	}
	// Whoever accepted a version stays so, and every request asks: it is read once.
	if had, ok := a.agreed.Load(userID); ok && had == terms.Version {
		return from, false, nil
	}
	accepted, told, err := a.Store.ToldOfTerms(userID, terms.Version)
	if err != nil {
		return from, false, err
	}
	if accepted {
		a.agreed.Store(userID, terms.Version)
	}
	if accepted || told.IsZero() {
		return from, false, nil
	}
	from = holdsFrom(terms.From, told)
	return from, !a.Now().Before(from), nil
}

// askTerms answers with the page, which names from as the day the terms hold and leads to to once
// they are accepted.
func (a *Accounts) askTerms(w http.ResponseWriter, userID string, from time.Time, to, wrong string) {
	of, err := a.Store.MembershipsOf(userID)
	if err != nil {
		a.broke(w, err)
		return
	}
	had, err := a.accepted(userID)
	if err != nil {
		a.broke(w, err)
		return
	}
	terms := a.terms()
	d := handler.TermsData{Send: termsPage, AssetVer: a.AssetVer, Day: date.Day(from), Changed: terms.Changed, Version: terms.Version,
		To: to, Wrong: wrong, Delete: a.root + "/admin/account/delete", Out: a.root + "/admin/logout",
		Words: []handler.Piece{{Text: "I accept the new "}, {Text: "terms", Href: "/terms"}},
		Also:  alsoNew(legal.WithTerms(a.Texts, had))}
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

// accepted is the newest version of the terms that somebody accepted, "" for none.
func (a *Accounts) accepted(userID string) (string, error) {
	had, err := a.Store.AcceptedTerms(userID)
	if errors.Is(err, service.ErrNotFound) {
		return "", nil
	}
	return had.Version, err
}

// alsoNew says which pages that are part of the terms are new with them, nothing where none is.
// pages are those of legal.WithTerms.
func alsoNew(pages []legal.Page) (words []handler.Piece) {
	if len(pages) < 2 {
		return nil
	}
	words = []handler.Piece{{Text: "Part of the terms, and new as well: "}}
	for i, page := range pages[1:] {
		if i > 0 {
			words = append(words, handler.Piece{Text: ", "})
		}
		words = append(words, handler.Piece{Text: page.Title, Href: page.Path})
	}
	return append(words, handler.Piece{Text: "."})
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
	if r.PostFormValue("version") != a.terms().Version {
		a.askTermsAgain(w, r, who.ID, to, "")
		return
	}
	if r.PostFormValue("terms") == "" {
		a.askTermsAgain(w, r, who.ID, to, acceptTheTerms)
		return
	}
	if err := a.Store.AcceptTerms(who.ID, a.terms().Version); err != nil {
		a.broke(w, err)
		return
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

// askTermsAgain answers what was sent and accepts nothing: with the page, saying wrong, where the terms are
// still due, and with the way to to where they are not.
func (a *Accounts) askTermsAgain(w http.ResponseWriter, r *http.Request, userID, to, wrong string) {
	switch from, due, err := a.termsDue(userID); {
	case err != nil:
		a.broke(w, err)
	case due:
		a.askTerms(w, userID, from, to, wrong)
	default:
		http.Redirect(w, r, to, http.StatusSeeOther)
	}
}

package hosted

// The link by which an address outside of an organization ends the emails about its messages
// (ACT-R22, design E41): the page behind it and what its button sends. It is in the foot of each
// of those emails (planned.SendNotification), and whoever has its key can say no, so the key is
// in no log line.

import (
	"errors"
	"net/http"

	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/go-chi/chi/v5"
)

// noticeEndPath is what the key follows, on the site.
const noticeEndPath = "/notify/end/"

const endThem = "End these emails"

func (a *Accounts) endPage(w http.ResponseWriter, r *http.Request) {
	end, err := a.Store.LookAtNoticeEnd(chi.URLParam(r, "key"))
	var organization service.Organization
	if err == nil {
		organization, err = a.Store.Organization(end.Organization)
	}
	if a.endAnswered(w, err) {
		return
	}
	name := handler.Isolate(organization.Name)
	page := handler.StateData{Root: a.root, Tab: endThem, Icon: "envelope-simple"}
	switch {
	case end.Own:
		page.Tab, page.Icon, page.Title = newMessagesTab, "users", "You belong to "+name
		page.Words = []handler.Piece{{Text: "You get these emails as one of its members. The address is changed in the form."}}
	case end.Ended:
		page.Icon, page.Title = "check-circle", "You get no more emails"
		page.Words = []handler.Piece{{Text: end.Email, Strong: true}, {Text: " gets no more emails about the new messages of the forms of " + name + "."}}
	default:
		page.Title = "End these emails?"
		page.Words = []handler.Piece{{Text: "This ends the emails about new messages of all forms of " + name + "."}}
		page.Do, page.Secret, page.Button = "end", chi.URLParam(r, "key"), endThem
	}
	a.state(w, http.StatusOK, page)
}

// sayNo is what the button of that page sends. The page then says how it stands.
func (a *Accounts) sayNo(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	if _, err := a.Store.SayNo(key); a.endAnswered(w, err) {
		return
	}
	http.Redirect(w, r, a.root+noticeEndPath+key, http.StatusSeeOther)
}

// endAnswered answers a link of nobody, whatever is wrong with it, and what can't be read or
// stored, and says whether it did.
func (a *Accounts) endAnswered(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, service.ErrNotFound):
		a.state(w, http.StatusNotFound, handler.StateData{Root: a.root, Tab: "This link does not work", Icon: "question",
			Title: "This link does not work", Words: []handler.Piece{{Text: "Open it again from the newest email."}}})
	default:
		a.broke(w, err)
	}
	return true
}

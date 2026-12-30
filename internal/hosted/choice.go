package hosted

// The plan that somebody chose on the website, kept in the browser while they make their way
// to an organization: by signing up and the link in the email, by signing in, by naming one.
// Then they are led to the page before its payment. Nothing is begun or paid by it.
//
// It is kept where an app's question is (question.go): a browser is on its way to one place,
// and the last one counts. A question is one field, a choice two.

import (
	"net/http"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
)

const (
	// planAsked names the plan in the address of "Choose this", and in what is kept of it.
	planAsked = "plan"
	// startOver is the way back to sign up again, which keeps what was chosen.
	startOver = "start"
)

// payable is the plan of this id where it can be chosen and paid now. What an address says is
// a stranger's: only the id as it is kept goes on from here.
func (a *Accounts) payable(asked string) (id string, ok bool, err error) {
	if !a.Sells {
		return "", false, nil
	}
	plans, _, err := a.Store.OnSale()
	if err != nil {
		return "", false, err
	}
	i := slices.IndexFunc(plans, func(p service.Plan) bool { return p.ID == asked && p.Sum.Amount > 0 })
	if i < 0 {
		return "", false, nil
	}
	return plans[i].ID, true, nil
}

// chooses takes the plan that the address of the page to sign up names. The last choice
// counts, and the page asked for without one, as "Start free" asks for it, forgets what was
// chosen. Whoever is signed in is led on at once, and handled says so.
func (a *Accounts) chooses(w http.ResponseWriter, r *http.Request) (handled bool) {
	query := r.URL.Query()
	if !query.Has(planAsked) {
		if !query.Has("again") && !query.Has(startOver) {
			a.forgetChoice(w, r)
		}
		return false
	}
	a.forgetChoice(w, r)
	id, ok, err := a.payable(query.Get(planAsked))
	var who string
	if err == nil && ok {
		user, visitErr := a.visiting(r)
		who, err = user.ID, visitErr
	}
	switch {
	case err != nil:
		a.broke(w, err)
		return true
	case !ok:
		return false
	case who != "":
		http.Redirect(w, r, a.root+"/admin/plan/choose/"+id, http.StatusSeeOther)
		return true
	}
	a.keepChoice(w, id)
	return false
}

func (a *Accounts) keepChoice(w http.ResponseWriter, id string) {
	a.cookie(w, questionCookie, questionFor, planAsked, id)
}

// keepChoiceFor keeps the choice again for whoever was led to the payment and is in no
// organization yet: the address says which plan it was.
func (a *Accounts) keepChoiceFor(w http.ResponseWriter, r *http.Request) error {
	asked, ok := strings.CutPrefix(r.URL.Path, a.root+"/admin/plan/choose/")
	if !ok {
		return nil
	}
	id, ok, err := a.payable(asked)
	if ok {
		a.keepChoice(w, id)
	}
	return err
}

func (a *Accounts) chosen(r *http.Request) (string, bool) {
	kept, ok := a.fromCookie(r, questionCookie, 2)
	if !ok || kept[0] != planAsked {
		return "", false
	}
	return kept[1], true
}

// SignUpAt is where "Create an account" of the sign-in page leads: whoever has chosen a plan
// keeps the choice on the way.
func (a *Accounts) SignUpAt(r *http.Request) string {
	if _, chose := a.chosen(r); chose {
		return "/signup?" + startOver
	}
	return "/signup"
}

// ForgetChoice drops the plan that was chosen, and no question of an app: somebody signed in
// to go to another page.
func (a *Accounts) ForgetChoice(w http.ResponseWriter, r *http.Request) { a.forgetChoice(w, r) }

func (a *Accounts) forgetChoice(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.chosen(r); ok { // and no question of an app
		a.ForgetQuestion(w, r)
	}
}

// joinedOnward is Onward for whoever has just joined. A role that can't pay is led to no
// payment, which is a page for owners, and the choice is dropped.
func (a *Accounts) joinedOnward(w http.ResponseWriter, r *http.Request, role roles.Role, root string) string {
	return a.onward(w, r, root, root+"/admin", roles.As(role).Can(roles.ChangePlan))
}

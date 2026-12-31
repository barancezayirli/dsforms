package handler

import (
	"log"
	"net/http"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/plan"
)

// Whether visitors see the name of the service on what an install or an organization shows
// them, "Made with Formward": the one rule, what signs their emails by it, and the page with
// its switch (T44 of phase 4).

// NameKept is the data that keeps what was chosen about that name.
type NameKept interface {
	NameChosen() (on, chosen bool, err error)
	ChooseName(on bool) error
}

// shows is how the name stands: as its owner chose, or else as the kind of service begins,
// which is shown on hosted and not on an install. It is shown where may says that the plan has
// no switch for it, and what was chosen stays for when it has.
func shows(kept NameKept, hosted, may bool) (bool, error) {
	on, chosen, err := kept.NameChosen()
	if err != nil {
		return false, err
	}
	if !chosen {
		on = hosted
	}
	return on || !may, nil
}

// MadeWith says whether visitors see the name, asked at each page and each email.
type MadeWith struct {
	Kept NameKept
	// InForce is what the plan of the organization allows, nil on an install.
	InForce func() (plan.InForce, error)
	// Of is the name of the organization, nil on an install.
	Of func() (string, error)
}

// Shown is the answer for a visitor, whose page or email comes all the same where the switch or
// the plan can't be read: without the name then.
func (m MadeWith) Shown() bool {
	may := true
	if m.InForce != nil {
		in, err := m.InForce()
		if err != nil {
			log.Printf("the name before visitors: %v", err)
			return false
		}
		may = in.Has(plan.OwnName)
	}
	on, err := shows(m.Kept, m.InForce != nil, may)
	if err != nil {
		log.Printf("the name before visitors: %v", err)
	}
	return on
}

// Sign has an email to a visitor say of us what it shall: the name at its end where it is
// shown, and where it is not, on hosted, the organization as its sender.
func (m MadeWith) Sign(l *letter.Letter) {
	l.MadeWith = m.Shown()
	if l.MadeWith || m.Of == nil {
		return
	}
	name, err := m.Of()
	if err != nil {
		log.Printf("the name of the sender: %v", err)
		name = l.Brand
	}
	l.Sender = name
}

// Signed sends the emails of m to visitors as sign has them. Where m signs already, sign takes
// the place of what it signed with. nil stays nil.
func Signed(m ConfirmationMailer, sign func(*letter.Letter)) ConfirmationMailer {
	if isNil(m) {
		return nil
	}
	switch one := m.(type) {
	case signed:
		m = one.to
	case signedPlan:
		m = one.to
	}
	s := signed{m, sign}
	if plan, is := m.(planSays); is {
		return signedPlan{s, plan}
	}
	return s
}

type signed struct {
	to   ConfirmationMailer
	sign func(*letter.Letter)
}

// planSays is what a mailer of a plan says beside what it sends, which a freebie goes by.
type planSays interface {
	FreebieGate
	BrandNamer
}

// signedPlan is a signed mailer of a plan.
type signedPlan struct {
	signed
	planSays
}

func (s signed) SendLetter(to, subject string, l letter.Letter) error {
	s.sign(&l)
	return s.to.SendLetter(to, subject, l)
}

// SettingsHead is what stands over the settings of an organization of the hosted service.
type SettingsHead struct {
	Name string // of the organization
	You  string // "You are an admin."
	Data bool   // whoever looks has the tab "Data" too
}

// BrandingHandler is the page of the switch, /admin/settings/branding.
type BrandingHandler struct {
	Base
	Store NameKept
	// Head is that of an organization's settings, nil on an install.
	Head func(*http.Request) (SettingsHead, error)
}

type brandingData struct {
	PageData
	SettingsHead
	Organization bool           // the settings are an organization's, with its other tabs
	On           bool           // visitors see the name
	Locked       bool           // the plan has no switch for it
	Box          map[string]any // of the plan, where it has none
	Pressed      bool           // the switch was pressed just now, and has the keyboard again
}

// backToSwitch answers a press on a switch with its page again, at, marked so that the keyboard is on the switch there.
func backToSwitch(w http.ResponseWriter, r *http.Request, at string) {
	http.Redirect(w, r, at+"?pressed", http.StatusSeeOther)
}

// pressed says whether the page is asked for by such an answer. Whoever only opens it begins at its top.
func pressed(r *http.Request) bool { return r.Method == http.MethodGet && r.URL.Query().Has("pressed") }

// may says whether the plan lets whoever sent r switch the name off, and where it does not,
// has the box that says so.
func (h *BrandingHandler) may(r *http.Request) (may bool, box map[string]any, err error) {
	box, may, err = h.NotInPlan(r, plan.OwnName)
	// Whom to ask can't be read, and the box stands without it.
	if err != nil && box != nil {
		log.Printf("branding: %v", err)
		err = nil
	}
	return may, box, err
}

// Page shows how the switch stands.
func (h *BrandingHandler) Page(w http.ResponseWriter, r *http.Request) {
	h.page(w, r, http.StatusOK)
}

func (h *BrandingHandler) page(w http.ResponseWriter, r *http.Request, status int) {
	may, box, err := h.may(r)
	if err != nil {
		h.Broke(w, err)
		return
	}
	on, err := shows(h.Store, h.Head != nil, may)
	if err != nil {
		h.Broke(w, err)
		return
	}
	d := brandingData{On: on, Locked: !may, Box: box, Pressed: pressed(r)}
	if h.Head == nil {
		d.PageData = h.Shell(w, r, "Settings", "settings")
		d.Name = "Settings"
	} else {
		if d.SettingsHead, err = h.Head(r); err != nil {
			h.Broke(w, err)
			return
		}
		d.Organization = true
		d.PageData = h.Shell(w, r, "Organization", "organization")
	}
	h.send(w, "branding.html", "base", status, d)
}

// Save moves the switch to what the press says it shall be, and never turns it round.
func (h *BrandingHandler) Save(w http.ResponseWriter, r *http.Request) {
	show := r.PostFormValue("show")
	if show != "on" && show != "off" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	may, _, err := h.may(r)
	if err != nil {
		h.Broke(w, err)
		return
	}
	if !may {
		h.page(w, r, http.StatusForbidden)
		return
	}
	if err := h.Store.ChooseName(show == "on"); err != nil {
		h.Broke(w, err)
		return
	}
	backToSwitch(w, r, h.Root+"/admin/settings/branding")
}

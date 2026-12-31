package handler

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// FormSection is one part of a form's settings: a page of its own, with one save.
type FormSection struct {
	Name string // as the tab says
	Path string // behind /admin/forms/{id}
}

// The paths of the sections, the first of which is where an old link to the settings leads.
const (
	basicsSection  = "/edit"
	connectSection = "/connect"
	fieldsSection  = "/fields"
	spamSection    = "/spam"
	afterSection   = "/after"
)

// FormSections are all of them, in the order of the tabs.
func FormSections() []FormSection {
	return []FormSection{
		{"Basics", basicsSection},
		{"Connect", connectSection},
		{"Fields", fieldsSection},
		{"Spam", spamSection},
		{"After a submit", afterSection},
		{"Freebie", freebieSection},
		{"Ready-made form", readySection},
	}
}

// sectionTab is a tab of the settings, and whether it is the one that is open.
type sectionTab struct {
	FormSection
	Open bool
}

// formEditData holds the data passed to form_edit.html.
type formEditData struct {
	PageData
	mistakes
	// Section is the path of the section that is open, "" for the first.
	Section string
	// Form is what the fields show.
	Form store.Form
	// Saved is the form as it is stored, when the fields show something else:
	// after a mistake, or a save that failed.
	Saved *store.Form
	// Shown is the address that the page of Basics was made with, which its save says again.
	Shown string
	// AddressType is that of the field of the notify address.
	AddressType string
	BaseURL     string
	Formats     []option
	Strictness  []option
	// HeldFor is how long a held message is kept, "" where that can't be read.
	HeldFor string
	unsaved
	// Count is how many submissions the form has, held ones too, and Waiting how many
	// more wait for room in the plan.
	Count     figure
	Waiting   int
	Addresses Addresses
	// MailBox says that the plan has no emails of messages, nil where it has them.
	MailBox map[string]any
	// AsksYes says that the address gets none yet, nil where nothing is to be said.
	AsksYes map[string]any

	// Steps is the list of what happens after a submit, and SetPage where a page of one's own is
	// set, on the page of the code.
	Steps   *stepsData
	SetPage string

	// Fields is the page of the fields, nil where they can't be read.
	Fields *fieldsData

	// Received is how many messages the form has taken and Last when the newest came, on
	// the page of the code. Code is the chosen fields of the code to copy, none where any
	// field is kept; CodeUnread says that they can't be read.
	Received   int
	Last       *time.Time
	Code       []codeField
	AnyField   bool
	CodeUnread bool

	// Freebie is the section of what the form gives.
	Freebie *freebieData

	// Ready is the section of the ready-made form.
	Ready *readyData
}

// codeField is one chosen field in the code to copy.
type codeField struct {
	Name, Label, Type string
	Required, Long    bool
}

// codeFields are the chosen fields as the code to copy has them.
func codeFields(list []fields.Field) []codeField {
	types := map[fields.Kind]string{fields.Email: "email"}
	out := make([]codeField, len(list))
	for i, f := range list {
		out[i] = codeField{Name: f.Name, Label: fields.Label(f.Name), Type: "text", Required: f.Required, Long: f.Kind == fields.Long}
		if t, ok := types[f.Kind]; ok {
			out[i].Type = t
		}
	}
	return out
}

// Sections are the tabs.
func (d formEditData) Sections() []sectionTab {
	var out []sectionTab
	for _, one := range FormSections() {
		out = append(out, sectionTab{one, one.Path == d.Section || d.Section == "" && one.Path == basicsSection})
	}
	return out
}

// Changed says that the page holds what was typed and not saved, so that a person is asked
// before they leave it.
func (d formEditData) Changed() bool {
	return d.Saved != nil || len(d.mistakes) > 0 || d.Fields != nil && d.Fields.Pressed
}

// Kept is the form as stored. The heading, the address and the code to copy
// come from it, never from what was typed and not saved.
func (d formEditData) Kept() store.Form {
	if d.Saved != nil {
		return *d.Saved
	}
	return d.Form
}

// Address is where the form posts to.
func (d formEditData) Address() string { return d.BaseURL + "/f/" + d.Kept().ID }

// DeleteTitle heads the question before the form is deleted.
func (d formEditData) DeleteTitle() string { return deleteTitle(d.Kept().Name, "form") }

// DeleteQuestion says what goes with the form.
func (d formEditData) DeleteQuestion() string {
	// An address that is not this form's goes on, for somebody else.
	last, stops := "The address stops working. This cannot be undone.", " and the address stops working. This cannot be undone."
	if !d.Addresses.Has(d.Kept().ID) {
		last, stops = "This cannot be undone.", " and this cannot be undone."
	}
	if d.Waiting > 0 && d.Count != unknownFigure {
		return d.goesWithWaiting("submission", "submissions") + ". " + last
	}
	return whatGoes(d.Count, last, "Its submissions go with it,"+stops,
		"Its 1 submission goes with it,"+stops, "Its %s submissions go with it,"+stops)
}

// Goes is what the card that deletes the form says goes with it.
func (d formEditData) Goes() string {
	// An address that is not this form's goes on, for somebody else.
	alone, end := "The address stops working.", ", and the address stops working."
	if !d.Addresses.Has(d.Kept().ID) {
		alone, end = "It has no messages.", "."
	}
	if d.Waiting > 0 && d.Count != unknownFigure {
		return d.goesWithWaiting("message", "messages") + end
	}
	return whatGoes(d.Count, alone, "Its messages go with it"+end,
		"Its 1 message goes with it"+end, "Its %s messages go with it"+end)
}

// goesWithWaiting names what is read and what waits, which both go with the form.
func (d formEditData) goesWithWaiting(one, many string) string {
	waits := " that wait"
	if d.Waiting == 1 {
		waits = " that waits"
	}
	if d.Count == 0 {
		goes := " go with it"
		if d.Waiting == 1 {
			goes = " goes with it"
		}
		return "Its " + Counted(d.Waiting, one, many) + waits + goes
	}
	return "Its " + Counted(int(d.Count), one, many) + ", and " + sender.Count(d.Waiting) + waits + ", go with it"
}

// EditFormPage renders the first section of a form's settings.
func (h *AdminHandler) EditFormPage(w http.ResponseWriter, r *http.Request) {
	h.sectionPage(w, r, basicsSection)
}

// ConnectPage renders the address and the code to copy.
func (h *AdminHandler) ConnectPage(w http.ResponseWriter, r *http.Request) {
	h.sectionPage(w, r, connectSection)
}

// SpamPage renders how strict a form is.
func (h *AdminHandler) SpamPage(w http.ResponseWriter, r *http.Request) {
	h.sectionPage(w, r, spamSection)
}

// AfterPage renders what follows a submit.
func (h *AdminHandler) AfterPage(w http.ResponseWriter, r *http.Request) {
	h.sectionPage(w, r, afterSection)
}

func (h *AdminHandler) sectionPage(w http.ResponseWriter, r *http.Request, section string) {
	if f, ok := h.readForm(w, r, chi.URLParam(r, "id")); ok {
		h.Render(w, "form_edit.html", h.settings(w, r, section, f, nil))
	}
}

// settings is what a section of a form's settings shows: typed in the fields, under the
// heading and beside the code of saved. A nil saved means they are the same. The page of
// the fields gets those from its caller.
func (h *AdminHandler) settings(w http.ResponseWriter, r *http.Request, section string, typed store.Form, saved *store.Form) formEditData {
	data := formEditData{Section: section, Form: typed, Saved: saved, BaseURL: h.BaseURL, Count: unknownFigure}
	title := data.Kept().Name
	if title == "" {
		title = "Form settings"
	}
	data.PageData = h.Shell(w, r, title, "forms")
	data.Addresses = h.addresses()
	data.Degraded = data.Degraded || data.Addresses.Unknown
	switch section {
	case basicsSection:
		h.basics(r, &data)
	case connectSection:
		h.connect(&data)
	case spamSection:
		data.Strictness = strictness(typed.SpamThreshold)
		days, known := h.Limits.HeldDays(h.RetentionDays)
		if known {
			data.HeldFor = Counted(days, "day", "days")
		}
		data.Degraded = data.Degraded || !known
		if h.Hosted {
			// Nobody there can change it, so it is named by the number in force.
			data.Strictness[0].Label = "Default · " + itoa(screen.ClampThreshold(h.DefaultThreshold))
		}
	case afterSection:
		h.stepList(&data)
	case readySection:
		data.Ready = h.readySettings(typed, data.Kept())
	}
	return data
}

// basics adds what the first section says of the address and of what goes with the form.
func (h *AdminHandler) basics(r *http.Request, data *formEditData) {
	data.AddressType = addressType(data.Kept().EmailTo, !h.Hosted)
	data.Shown = data.Kept().EmailTo
	box, degraded := h.noEmailOr(r, noNoticeEmails, noticesAdded)
	data.MailBox, data.Degraded = box, data.Degraded || degraded
	id := data.Form.ID
	if box == nil {
		data.AsksYes, degraded = h.yesBox(id, data.Kept().EmailTo)
		data.unsay(data.AsksYes)
		data.Degraded = data.Degraded || degraded
	}
	degraded = h.countGoing(access.OnlyForms([]string{id}), "form settings: count "+id, "form settings: waiting for "+id, data)
	data.Degraded = data.Degraded || degraded
}

// countGoing puts into each form what goes with it when it is deleted, in two questions for however many
// forms there are. It says whether a number could not be read, which then stays unknown. counting and
// waiting are what the log says of the question that failed.
func (h *AdminHandler) countGoing(scope access.FormScope, counting, waiting string, all ...*formEditData) (degraded bool) {
	stats, err := h.Store.PerFormStats(scope)
	degraded = logged(counting, err)
	byForm := make(map[string]store.FormStats, len(stats))
	for _, one := range stats {
		byForm[one.FormID] = one
	}
	days, waitErr := h.Store.Waiting(scope)
	if logged(waiting, waitErr) {
		degraded = true
	}
	for _, d := range all {
		// No number stands there without those that wait.
		if st, ok := byForm[d.Form.ID]; ok && waitErr == nil {
			d.Count = figure(st.Received + st.Held)
		}
		d.Waiting = waitingOf(days, d.Form.ID, "")
	}
	return degraded
}

// connect adds what the page of the code says: the fields that the code has, and whether
// messages arrive.
func (h *AdminHandler) connect(data *formEditData) {
	id := data.Form.ID
	rules, err := h.Store.FieldRules(id)
	switch {
	case err != nil:
		log.Printf("form settings: fields of %s: %v", id, err)
		data.Degraded, data.CodeUnread = true, true
	case rules.Any:
		data.AnyField = true
	default:
		data.Code = codeFields(rules.List)
	}
	stats, err := h.Store.PerFormStats(access.OnlyForms([]string{id}))
	switch {
	case err != nil:
		log.Printf("form settings: count %s: %v", id, err)
		data.Degraded = true
	case len(stats) == 1:
		data.Received = stats[0].Received
	}
	h.wayToAPage(data)
	if last, ok := h.lastMessage(data, id); ok {
		data.Last = &last.CreatedAt
	}
}

// wayToAPage leads, while visitors land on our page, to where one of their own is set: the step
// that there is, or a new one.
func (h *AdminHandler) wayToAPage(data *formEditData) {
	if data.Form.Redirect != "" {
		return
	}
	at := h.Root + "/admin/forms/" + data.Form.ID + afterSection
	all, err := h.Store.Steps(data.Form.ID)
	if err != nil {
		log.Printf("form settings: steps of %s: %v", data.Form.ID, err)
		data.Degraded = true
		return
	}
	data.SetPage = at + "/new/" + string(store.StepPage)
	if i := slices.IndexFunc(all, func(o store.Step) bool { return o.Kind == store.StepPage }); i >= 0 {
		data.SetPage = at + "/" + all[i].ID
	}
}

// VisitorsLand is what the page of the code says while they land on our page.
func (d formEditData) VisitorsLand() string { return visitorsLand }

// lastMessage is the newest message that a form took, if there is one that can be read.
func (h *AdminHandler) lastMessage(data *formEditData, id string) (store.Submission, bool) {
	list, err := h.Store.ListSubmissionsPaged(id, 1, 0)
	if err != nil {
		log.Printf("form settings: last message of %s: %v", id, err)
		data.Degraded = true
	}
	if len(list) == 0 {
		return store.Submission{}, false
	}
	return list[0], true
}

// refuse answers a save of a section that was refused or failed: the section with what
// was typed laid over what is stored, and what more says.
func (h *AdminHandler) refuse(w http.ResponseWriter, r *http.Request, section, id string, typed func(*store.Form), wrong mistakes, failed string, more func(*formEditData)) {
	refused(&h.Base, w, r, "form_edit.html", failed,
		func() (store.Form, error) { return h.Store.GetForm(id) }, store.Form{ID: id},
		func(saved store.Form, not unsaved) any {
			shown := saved
			typed(&shown)
			data := h.settings(w, r, section, shown, &saved)
			data.mistakes, data.unsaved = wrong, not
			data.Degraded = data.Degraded || not.Unread
			if more != nil {
				more(&data)
			}
			return data
		})
}

// thresholdOf is the threshold that was picked. 0 means "inherit the instance default",
// which is also what an unparseable or out-of-range value falls back to — never a literal
// threshold of zero, which would hold every submission the form ever received.
func thresholdOf(typed string) int {
	if v, err := strconv.Atoi(typed); err == nil && v >= screen.MinThreshold && v <= screen.MaxThreshold {
		return v
	}
	return 0
}

// told ends a save of a section: it says so and leads back to the section, or says why not.
func (h *AdminHandler) told(w http.ResponseWriter, r *http.Request, section, id, address string, err error, refuse func(failed string)) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
	case err != nil:
		// Nothing was stored, and what was typed stays on the page.
		log.Printf("edit form: update %s: %v", logline.ID(id), err)
		refuse(notSaved)
	default:
		h.tellSaved(w, r, "Saved.", address)
		http.Redirect(w, r, h.Root+"/admin/forms/"+id+section, http.StatusFound)
	}
}

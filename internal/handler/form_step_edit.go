package handler

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/urlsafe"
	"github.com/go-chi/chi/v5"
)

// The pages of one step: a new one and one that is there, and what a row of the list presses.

// stepKindCard is a kind as the page that offers them shows it.
type stepKindCard struct {
	KindPage
	Icon, Href string
	Why        string // why it is not offered
}

// stepNewData is form_step_new.html.
type stepNewData struct {
	PageData
	Form  store.Form
	Kinds []stepKindCard
	Full  string // why none can be added
}

// stepFormData is form_step.html.
type stepFormData struct {
	PageData
	mistakes
	unsaved
	Form   store.Form
	Kind   KindPage
	StepID string // "" for a new one
	// Target is what stands in the field, and Show whether a page of one's own is picked.
	Target, Type       string
	Own                bool
	Label, Placeholder string
	Hint               template.HTML
	Notice             map[string]any // how a test went, or why nothing was added
	AsksYes            map[string]any
	// Lists are the waitlists to choose from, of a step of that kind, Options what the field
	// offers, and Gone that the step's own one is none of them.
	Lists   []store.WaitlistSummary
	Options []map[string]any
	Gone    bool
	Differs bool // what is typed is not what is stored
	NotYet  string
}

// StepPath is what of the address of the page's form stands after "after/".
func (d stepFormData) StepPath() string {
	if d.StepID == "" {
		return "new/" + string(d.Kind.Kind)
	}
	return d.StepID
}

// OurPage is where visitors land without one of their own.
func (d stepFormData) OurPage() string { return ourPage }

// RemoveText is what is asked, as on the page that asks.
func (d stepFormData) RemoveText() string {
	return removeQuestion(store.Step{Kind: d.Kind.Kind}).Text
}

// ListAddress is the list.
func (d stepFormData) ListAddress() string {
	return d.Root + "/admin/forms/" + d.Form.ID + afterSection
}

// ourPage is the page that thanks a visitor.
const ourPage = "/success"

// stepsForm reads the form and its steps, and answers where it can't. The log names the step
// that the address is about, where it is about one.
func (h *AdminHandler) stepsForm(w http.ResponseWriter, r *http.Request) (store.Form, []store.Step, bool) {
	id := chi.URLParam(r, "id")
	what := "form " + logline.ID(id)
	if step := chi.URLParam(r, "step"); step != "" {
		what = "step " + logline.ID(step) + " of " + what
	}
	form, err := h.Store.GetForm(id)
	form, ok := found(&h.Base, w, r, what, h.shown(r, form), err)
	if !ok {
		return store.Form{}, nil, false
	}
	all, err := h.Store.Steps(form.ID)
	if err != nil {
		h.Broke(w, fmt.Errorf("steps, for %s: %w", what, err))
		return store.Form{}, nil, false
	}
	return form, all, true
}

// theStep is the step that the address names, among those of the form. One that is none of them
// is gone, or somebody else's: that is all that is said.
func (h *AdminHandler) theStep(w http.ResponseWriter, r *http.Request) (store.Form, store.Step, bool) {
	form, all, ok := h.stepsForm(w, r)
	if !ok {
		return store.Form{}, store.Step{}, false
	}
	at := slices.IndexFunc(all, func(o store.Step) bool { return o.ID == chi.URLParam(r, "step") })
	if at < 0 {
		h.gone(w, r, form.ID)
		return store.Form{}, store.Step{}, false
	}
	return form, all[at], true
}

// gone says that a step is no longer there, on the list.
func (h *AdminHandler) gone(w http.ResponseWriter, r *http.Request, form string) {
	h.tell(w, refusedNotice, stepGone)
	h.toList(w, r, form)
}

func (h *AdminHandler) toList(w http.ResponseWriter, r *http.Request, form string) {
	http.Redirect(w, r, h.Root+"/admin/forms/"+form+afterSection, http.StatusFound)
}

// hasPage says whether a list has its page.
func hasPage(all []store.Step) bool {
	return slices.ContainsFunc(all, func(o store.Step) bool { return o.Kind == store.StepPage })
}

// NewStepKinds offers the kinds of which the form can have another.
func (h *AdminHandler) NewStepKinds(w http.ResponseWriter, r *http.Request) {
	form, all, ok := h.stepsForm(w, r)
	if !ok {
		return
	}
	data := stepNewData{PageData: h.Shell(w, r, "Add an action", "forms"), Form: form}
	data.Bar = form.Name
	full := len(all) >= store.MaxSteps
	if full {
		data.Full = stepsFull
	}
	for _, kind := range stepPages {
		card := stepKindCard{KindPage: kind, Icon: stepLooks[kind.Kind].icon,
			Href: h.Root + "/admin/forms/" + form.ID + afterSection + "/new/" + string(kind.Kind)}
		if kind.Kind == store.StepPage && hasPage(all) {
			card.Href, card.Why = "", inList
		}
		if full {
			card.Href = ""
		}
		data.Kinds = append(data.Kinds, card)
	}
	h.Render(w, "form_step_new.html", data)
}

// kindOf is the kind that the address names, and answers where there is none.
func (h *AdminHandler) kindOf(w http.ResponseWriter, r *http.Request) (KindPage, bool) {
	kind, ok := StepPage(store.StepKind(chi.URLParam(r, "kind")))
	if !ok {
		h.NotFound(w, r)
	}
	return kind, ok
}

// stepData is the page of a step with what stands in its field.
func (h *AdminHandler) stepData(w http.ResponseWriter, r *http.Request, form store.Form, kind KindPage, id, target string, own bool) stepFormData {
	look := stepLooks[kind.Kind]
	data := stepFormData{PageData: h.Shell(w, r, kind.Title, "forms"), Form: form, Kind: kind, StepID: id,
		Target: target, Own: own, Label: look.label, Placeholder: look.placeholder, Hint: look.hint, Type: "text"}
	data.Bar = form.Name
	return data
}

// chooses adds the waitlists to choose from to the page of a step of that kind, and answers
// where they can't be read. stored is the target that the step has, "" for a new one.
func (h *AdminHandler) chooses(w http.ResponseWriter, data *stepFormData, stored string) bool {
	if data.Kind.Kind != store.StepWaitlist {
		return true
	}
	lists, err := h.Store.ListWaitlists()
	if err != nil {
		h.Broke(w, fmt.Errorf("waitlists, for a step: %w", err))
		return false
	}
	data.Lists, data.Type = lists, "select"
	data.Gone = stored != "" && !slices.ContainsFunc(lists, func(l store.WaitlistSummary) bool { return l.ID == stored })
	picked := strings.TrimSpace(data.Target)
	if !slices.ContainsFunc(lists, func(l store.WaitlistSummary) bool { return l.ID == picked }) {
		data.Options = []map[string]any{{"Value": "", "Label": "Choose a waitlist", "Picked": true}}
	}
	for _, l := range lists {
		data.Options = append(data.Options, map[string]any{"Value": l.ID, "Label": l.Name, "Picked": l.ID == picked})
	}
	return true
}

// chosen is the waitlist that was chosen, or what is wrong with what was sent.
func (d stepFormData) chosen(typed string) (target, wrong string) {
	id := strings.TrimSpace(typed)
	if slices.ContainsFunc(d.Lists, func(l store.WaitlistSummary) bool { return l.ID == id }) {
		return id, ""
	}
	if d.Gone && id == "" {
		return "", waitlistIsGone
	}
	return "", chooseWaitlist
}

// NewStep is the empty page of a kind.
func (h *AdminHandler) NewStep(w http.ResponseWriter, r *http.Request) {
	kind, ok := h.kindOf(w, r)
	if !ok {
		return
	}
	form, all, ok := h.stepsForm(w, r)
	if !ok {
		return
	}
	// Where none can be added the page that offers them says why.
	if len(all) >= store.MaxSteps || kind.Kind == store.StepPage && hasPage(all) {
		http.Redirect(w, r, h.Root+"/admin/forms/"+form.ID+afterSection+"/new", http.StatusFound)
		return
	}
	data := h.stepData(w, r, form, kind, "", "", true)
	if kind.Kind == store.StepEmail {
		data.Type = addressType("", !h.Hosted)
	}
	if !h.chooses(w, &data, "") {
		return
	}
	h.Render(w, "form_step.html", data)
}

// StepPageOf shows a step that is there.
func (h *AdminHandler) StepPageOf(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	kind, ok := StepPage(step.Kind)
	if !ok {
		h.NotFound(w, r)
		return
	}
	data := h.stepData(w, r, form, kind, step.ID, step.Target, step.Target != "")
	h.shows(&data, step.Target)
	if !h.chooses(w, &data, step.Target) {
		return
	}
	h.Render(w, "form_step.html", data)
}

// shows adds what goes with the address that is stored: the type of its field, and whether it has
// said yes, with the button that asks it again.
func (h *AdminHandler) shows(data *stepFormData, stored string) {
	if data.Kind.Kind != store.StepEmail {
		return
	}
	data.Type = addressType(stored, !h.Hosted)
	box, degraded := h.yesBox(data.Form.ID, stored)
	data.AsksYes, data.Degraded = box, data.Degraded || degraded
	data.unsay(box)
}

// CreateStep saves what is typed on the page of a new step, or tries it.
func (h *AdminHandler) CreateStep(w http.ResponseWriter, r *http.Request) {
	kind, ok := h.kindOf(w, r)
	if !ok {
		return
	}
	form, _, ok := h.stepsForm(w, r)
	if !ok {
		return
	}
	h.stepSent(w, r, form, kind, store.Step{FormID: form.ID, Kind: kind.Kind})
}

// SaveStepPage saves what is typed on the page of a step, or tries it.
func (h *AdminHandler) SaveStepPage(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	kind, ok := StepPage(step.Kind)
	if !ok {
		h.NotFound(w, r)
		return
	}
	h.stepSent(w, r, form, kind, step)
}

// stepSent answers the form of a step. stored has no id for a new one.
func (h *AdminHandler) stepSent(w http.ResponseWriter, r *http.Request, form store.Form, kind KindPage, stored store.Step) {
	typed := r.PostFormValue("target")
	own := r.PostFormValue("show") != "ours"
	testing := r.PostFormValue("do") == "test" // never saves, also of a kind that offers none
	data := h.stepData(w, r, form, kind, stored.ID, typed, own)
	h.shows(&data, stored.Target)
	if !h.chooses(w, &data, stored.Target) {
		return
	}
	var target, wrong string
	if kind.Kind == store.StepWaitlist {
		target, wrong = data.chosen(typed)
	} else {
		target, wrong = h.checkStep(kind.Kind, typed, own, testing && kind.Tested, stored)
	}
	// What is on the page and not stored is asked about before it is lost.
	data.Differs = typed != "" && target != stored.Target || kind.Kind == store.StepPage && !own && stored.Target != ""
	if wrong != "" {
		data.mistakes = mistakes{{"target", wrong}}
		h.Render(w, "form_step.html", data)
		return
	}
	if testing {
		if kind.Tested {
			data.Notice = h.tryStep(r.Context(), form, kind.Kind, target)
		}
		if data.Differs {
			data.NotYet = unsavedYet
		}
		h.Render(w, "form_step.html", data)
		return
	}
	var err error
	if stored.ID == "" {
		_, err = h.Store.AddStep(store.Step{FormID: form.ID, Kind: kind.Kind, On: true, Target: target})
	} else {
		err = h.Store.RetargetStep(stored.ID, target)
	}
	switch {
	case errors.Is(err, store.ErrStepsFull):
		data.Notice = map[string]any{"Kind": "warning", "Text": stepsFull}
	case errors.Is(err, store.ErrStepTwice):
		data.Notice = map[string]any{"Kind": "warning", "Text": pageTwice}
	case errors.Is(err, store.ErrNotFound) && stored.ID != "":
		h.gone(w, r, form.ID)
		return
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		log.Printf("steps: save step %s of form %s: %v", logline.ID(stored.ID), logline.ID(form.ID), err)
		data.NotSaved = notSaved
		h.send(w, "form_step.html", "base", http.StatusInternalServerError, data)
		return
	default:
		address := ""
		if kind.Kind == store.StepEmail {
			address = target
		}
		h.tellSaved(w, r, "Saved.", address)
		h.toList(w, r, form.ID)
		return
	}
	h.Render(w, "form_step.html", data)
}

// checkStep gives the target of a step as it is stored, or what is wrong with what was typed. An
// address of a chat or a webhook is judged as every call to it is.
func (h *AdminHandler) checkStep(kind store.StepKind, typed string, own, testing bool, stored store.Step) (target, wrong string) {
	trimmed := strings.TrimSpace(typed)
	switch kind {
	case store.StepEmail:
		if sender.Blank(typed) {
			return "", noEmailTyped
		}
		var old func() (string, error)
		if stored.ID != "" {
			old = func() (string, error) { return stored.Target, nil }
		}
		f, bad, _ := checkBasics(store.Form{Name: "-", EmailTo: typed}, !h.Hosted, old)
		for _, m := range bad {
			return "", m.Text
		}
		return f.EmailTo, ""
	case store.StepPage:
		switch {
		case !own:
			return "", ""
		case trimmed == "":
			return "", noPageTyped
		case !urlsafe.ConfiguredRedirect(trimmed):
			return "", notAPage
		}
		return trimmed, ""
	}
	switch {
	case trimmed == "":
		return "", noAddressTyped
	case !strings.Contains(trimmed, "://") && !strings.HasPrefix(trimmed, "/"):
		return "", noHTTPS
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return "", notWebAddress
	}
	// A test calls the address, which judges where a name leads and says no more than that it
	// could not be reached. So only what is inside by itself is refused at the field of a test.
	if h.Judge != nil && errors.Is(h.Judge(trimmed, !testing), reach.ErrRefused) {
		return "", insideAddress
	}
	return trimmed, ""
}

// tryStep sends a made-up message to what is typed, and says how it went.
func (h *AdminHandler) tryStep(ctx context.Context, form store.Form, kind store.StepKind, target string) map[string]any {
	said := func(ok bool, words string) map[string]any {
		if ok {
			return map[string]any{"Kind": "info", "Icon": "check-circle", "Text": words, "Focus": true}
		}
		return map[string]any{"Kind": "warning", "Icon": "warning", "Text": words, "Focus": true}
	}
	if h.MayTest != nil {
		if refusal := h.MayTest(); refusal != "" {
			return said(false, refusal)
		}
	}
	sub := testMessage(form.ID)
	if kind == store.StepEmail {
		return said(h.tryMail(ctx, form, sub, target))
	}
	form.WebhookURL, form.WebhookFormat = target, string(kind)
	if kind == store.StepWebhook {
		form.WebhookFormat = "generic"
	}
	start := time.Now()
	sentOn, err := h.tryWebhook(form, sub)
	switch {
	case err != nil:
		return said(false, testNotThere+h.testFailed(err))
	case sentOn:
		return said(true, testSentOn)
	}
	return said(true, fmt.Sprintf(testArrived, time.Since(start).Seconds()))
}

// testMessage is the made-up one.
func testMessage(formID string) store.Submission {
	return store.Submission{
		ID:        "test",
		FormID:    formID,
		CreatedAt: time.Now().UTC(),
		Data: map[string]string{
			"name":    "Test User",
			"email":   "test@example.com",
			"message": "This is a test from Formward",
		},
		IP: "127.0.0.1",
	}
}

// testMailTime is what a test email has, so that a mail server that says nothing holds nobody up.
const testMailTime = 30 * time.Second

// tryMail sends the test email, and says whether it went and how.
func (h *AdminHandler) tryMail(ctx context.Context, form store.Form, sub store.Submission, to string) (ok bool, says string) {
	if h.Mailer == nil {
		return false, mailNoServer
	}
	form.EmailTo = to
	ctx, done := context.WithTimeout(ctx, testMailTime)
	defer done()
	err := within(ctx, h.Mailer).SendNotification(form, sub)
	if err != nil {
		log.Printf("steps: a test email for form %s: %s", logline.ID(form.ID), h.Work.Cleaned(err))
	}
	var left LeftOut
	var held *HeldBackFor
	switch {
	case err == nil:
		return true, fmt.Sprintf(mailTested, to)
	case errors.As(err, &left) && left.Reason == store.WhyNotAgreed:
		return false, mailNotAgreed
	case errors.As(err, &left) && left.Reason == store.WhyUsedUp:
		return false, mailUsedUp
	case errors.Is(err, ErrLeftOut):
		return false, mailNoPlan
	case errors.As(err, &held) || errors.Is(err, ErrHeldBack):
		return false, mailHeld
	case Unsure(err):
		return false, mailUnsure
	}
	if h.Hosted {
		return false, testNotThere + mailRefused
	}
	return false, testNotThere + mailRefused + " It said: " + err.Error()
}

// trier is a sender that also says when a delivery is uncertain.
type trier interface {
	Try(form store.Form, sub store.Submission) (sentOn bool, err error)
}

func (h *AdminHandler) tryWebhook(form store.Form, sub store.Submission) (sentOn bool, err error) {
	if h.Webhook == nil {
		return false, errors.New("webhook sender not configured")
	}
	if t, ok := h.Webhook.(trier); ok {
		return t.Try(form, sub)
	}
	return false, h.Webhook.Send(form, sub)
}

// testFailed is what is said of a test that did not arrive. The hosted service names the number of an
// answer, and for all else says one sentence: whoever chose the address would learn from the
// reason what stands there.
func (h *AdminHandler) testFailed(err error) string {
	var answer interface{ Answered() int }
	code := 0
	if errors.As(err, &answer) {
		code = answer.Answered()
	}
	moved := code == http.StatusMovedPermanently || code == http.StatusFound || code == http.StatusSeeOther
	switch {
	case moved && h.Hosted:
		return fmt.Sprintf(hostedMoved, code) + checkAgain
	case moved:
		return movedSays
	case code != 0:
		return statusWords(code) + checkAgain
	case h.Hosted:
		return unreachable + checkAgain
	}
	reason := strings.TrimPrefix(err.Error(), "send webhook: ")
	first, rest := reason[:1], reason[1:]
	return strings.ToUpper(first) + rest + "." + checkAgain
}

// SendStepLink is the button of the notice on the page of a step: the address that is saved there is
// sent the link again. Of another kind of step nobody is asked anything.
func (h *AdminHandler) SendStepLink(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	if step.Kind == store.StepEmail {
		h.sendLinkTo(w, r, step.Target)
	}
	http.Redirect(w, r, h.Root+"/admin/forms/"+form.ID+afterSection+"/"+step.ID, http.StatusFound)
}

// SwitchStep switches a step on or off, to what the page it was pressed on asked for.
func (h *AdminHandler) SwitchStep(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	turn := h.Store.SwitchOffStep
	if r.PostFormValue("on") == "true" {
		turn = h.Store.SwitchOnStep
	}
	h.changed(w, r, form.ID, step.ID, "", turn(step.ID))
}

// MoveStep moves a step one place up or down in the list as it is now, or to a place "to" where a
// drag laid it down.
func (h *AdminHandler) MoveStep(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	var err error
	if to, bad := strconv.Atoi(r.PostFormValue("to")); bad == nil {
		err = h.Store.MoveStep(step.ID, to)
	} else {
		by := 1
		if r.PostFormValue("do") == "up" {
			by = -1
		}
		err = h.Store.ShiftStep(step.ID, by)
	}
	h.changed(w, r, form.ID, step.ID, "", err)
}

// RemoveStep takes a step out, once it is asked about.
func (h *AdminHandler) RemoveStep(w http.ResponseWriter, r *http.Request) {
	form, step, ok := h.theStep(w, r)
	if !ok {
		return
	}
	if Unasked(r) {
		at := "forms/" + form.ID + afterSection + "/" + step.ID
		data := AskData{PageData: h.Shell(w, r, removeTitle, "forms"), Question: removeQuestion(step), Below: at + "/remove", Back: at}
		h.Render(w, "ask.html", data)
		return
	}
	h.changed(w, r, form.ID, step.ID, actionRemoved, h.Store.RemoveStep(step.ID))
}

// removeQuestion is what is asked before a step goes.
func removeQuestion(step store.Step) Question {
	text := removeAsks
	if step.Kind == store.StepPage {
		text = removePage
	}
	return Question{Title: removeTitle, Text: text, Yes: "Remove"}
}

// changed ends a press on a step: it says what there is to say and leads back to the list.
func (h *AdminHandler) changed(w http.ResponseWriter, r *http.Request, form, step, done string, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.gone(w, r, form)
		return
	case err != nil:
		log.Printf("steps: change step %s of form %s: %v", logline.ID(step), logline.ID(form), err)
		h.tell(w, "error", notSaved)
	case done != "":
		h.tell(w, "success", done)
	}
	h.toList(w, r, form)
}

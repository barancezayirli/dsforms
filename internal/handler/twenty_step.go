package handler

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
)

// The page of the step "Save the person in Twenty": what goes where (twenty_page.go connects).

const (
	// ownPlace is before the name of a field of one's own in a choice, which tells it from the
	// places that every Twenty has.
	ownPlace = "field:"
	// messagesRead is how many of the latest messages name fields.
	messagesRead = 50
	// A page repeats its choices in every row, and others than the owner choose how many there
	// are and how long they are: the messages of visitors, and whoever is at the address.
	// mostPlaces is how many fields of one's own are offered at most, and the two sizes are
	// what the names of visitors' messages and those of Twenty may take of a row, in bytes.
	mostPlaces             = 100
	namesOfARow, ownOfARow = 6000, 12000
)

// usualFields are offered where a form has not chosen which fields it accepts.
var usualFields = []string{"name", "email", "company", "message"}

// mapRow is one field of the form and where it goes.
type mapRow struct {
	N        int
	From, To []Option
	Wrong    bool
}

// twentyStepData is form_step_twenty.html.
type twentyStepData struct {
	PageData
	unsaved
	Form   store.Form
	StepID string // "" for a new one
	// Fresh is the page that follows connecting.
	Fresh bool
	// Says is how the connection stands, and Change where it is changed.
	Says, Change string
	Closed       bool // Twenty is not in the plan
	Box          map[string]any
	Notice       map[string]any
	Rows         []mapRow
	Twice        string // which place two fields have that takes one
	Gone         []string
	NotYet       string
	Differs      bool
}

// ListAddress is the list.
func (d twentyStepData) ListAddress() string {
	return d.Root + "/admin/forms/" + d.Form.ID + afterSection
}

// StepPath is what of the address of the page's form stands after "after/".
func (d twentyStepData) StepPath() string {
	if d.StepID == "" {
		return "new/" + string(store.StepTwenty)
	}
	return d.StepID
}

// RemoveText is what is asked, as on the page that asks.
func (d twentyStepData) RemoveText() string { return removeAsks }

// twentyRows is what a row of the list says of a step to Twenty in place of its fields, or "".
func (h *AdminHandler) twentyRows(data *formEditData, all []store.Step) string {
	if !hasKind(all, store.StepTwenty) {
		return ""
	}
	if !h.featuredTwenty() {
		return "Not in your plan"
	}
	conn, there, err := h.Store.Connection(store.StepTwenty)
	switch {
	case err != nil:
		log.Printf("form settings: twenty: %v", err)
		data.Degraded = true
	case !there:
		return twenty.NotConnected
	case !conn.LostAt.IsZero():
		return twenty.KeyLost
	}
	return ""
}

// asked is what a page of a step knows of the connection and of the fields of Twenty.
type asked struct {
	conn   store.Connection
	there  bool
	client *twenty.Client
	// own are the fields of a person that take what a visitor types; known says that Twenty
	// gave them.
	own   []twenty.Field
	known bool
	away  bool
}

// takesText says whether a field of Twenty takes what a visitor typed.
func takesText(f twenty.Field) bool { return f.Type == "TEXT" || f.Type == "PHONES" }

// askTwenty reads the connection, and asks Twenty for its fields where the connection holds.
func (h *AdminHandler) askTwenty(ctx context.Context, closed bool) (a asked, err error) {
	a.conn, a.there, err = h.Store.Connection(store.StepTwenty)
	if err != nil || !a.there {
		return a, err
	}
	a.client = h.Turns.Client(a.conn.Address, a.conn.Key, h.Limits.Now)
	if closed || !a.conn.LostAt.IsZero() {
		return a, nil
	}
	ctx, done := context.WithTimeout(ctx, askTime)
	defer done()
	all, err := a.client.Fields(ctx)
	switch {
	case errors.Is(err, twenty.ErrLost):
		h.loseTwenty(&a)
	case err != nil:
		log.Printf("twenty: fields: %v", err)
		a.away = true
	default:
		a.known = true
		a.own = slices.DeleteFunc(all, func(f twenty.Field) bool { return !takesText(f) })
	}
	return a, nil
}

// loseTwenty notes that Twenty does not take the key.
func (h *AdminHandler) loseTwenty(a *asked) {
	now := h.Limits.Now()
	if _, err := h.Store.LoseConnection(store.StepTwenty, a.conn.Key, twenty.KeyLost, now); err != nil {
		log.Printf("twenty: %v", err)
	}
	a.conn.LostAt = now
}

// formFields are the fields of a form that can be chosen: those that it has chosen, or else the
// usual ones and those of its latest messages that were let in. chosen says which of the two.
func (h *AdminHandler) formFields(form string) (all []string, chosen bool, err error) {
	rules, err := h.Store.FieldRules(form)
	if err != nil {
		return nil, false, err
	}
	if !rules.Any {
		for _, f := range rules.List {
			all = append(all, f.Name)
		}
		return all, true, nil
	}
	latest, err := h.Store.ListSubmissionsPaged(form, messagesRead, 0)
	if err != nil {
		return nil, false, err
	}
	all = slices.Clone(usualFields)
	size := len(strings.Join(all, ""))
	for _, one := range latest {
		names := make([]string, 0, len(one.Data))
		for name := range one.Data {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if name != "" && !slices.Contains(all, name) && len(all) < fields.Most &&
				utf8.RuneCountInString(name) <= fields.MostOfAName && size+len(name) <= namesOfARow {
				all, size = append(all, name), size+len(name)
			}
		}
	}
	return all, false, nil
}

// placeOfField is where a field goes on a new page: by its name, or "" for nowhere.
func placeOfField(name string) string {
	one := map[string]string{name: "x"}
	if _, ok := sender.EmailField(one); ok {
		return store.ToEmail
	}
	if _, ok := sender.NameField(one); ok {
		return store.ToName
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "company":
		return store.ToCompany
	case "message":
		return store.ToNote
	}
	return ""
}

// valueOf is the choice that stands for where a row goes.
func valueOf(row store.Mapped) string {
	if row.Type != "" {
		return ownPlace + row.To
	}
	return row.To
}

// places are the choices of where a field can go: those of every Twenty, not to save it, its own
// fields, and those of the step that it has no more.
func places(a asked, stored []store.Mapped) []Option {
	all := []Option{{Value: store.ToName, Label: "Name"}, {Value: store.ToEmail, Label: "Email"},
		{Value: store.ToCompany, Label: "Company"}, {Value: store.ToNote, Label: "Note"}, {Value: "", Label: doNotSaveWords}}
	add := func(value, label string) {
		if !slices.ContainsFunc(all, func(o Option) bool { return o.Value == value }) {
			all = append(all, Option{Value: value, Label: label})
		}
	}
	// The mapped ones are offered wherever Twenty lists them.
	n, size := 0, 0
	for _, f := range a.own {
		mapped := slices.ContainsFunc(stored, func(m store.Mapped) bool { return m.Type != "" && m.To == f.Name })
		if !mapped {
			if n == mostPlaces || size+len(f.Name)+len(f.Label) > ownOfARow {
				continue
			}
			n, size = n+1, size+len(f.Name)+len(f.Label)
		}
		add(ownPlace+f.Name, f.Label)
	}
	for _, row := range stored {
		if row.Type != "" {
			add(ownPlace+row.To, row.Label)
		}
	}
	return all
}

// picked is one row as it stands: a field of the form and the value of a place.
type picked struct{ from, to string }

// rowsOf are the rows of a new step, or those of one that is there: each field of the form, with
// the places that it goes to, and after them the mapped ones that the form has no more. froms are
// the fields that can be chosen.
func rowsOf(offered []string, stored []store.Mapped, newStep bool) (rows []picked, froms []string) {
	froms = slices.Clone(offered)
	for _, row := range stored {
		if !slices.Contains(froms, row.From) {
			froms = append(froms, row.From)
		}
	}
	// No more rows than a form can have fields: of those that are offered and not mapped, the
	// last give way.
	for i := len(offered) - 1; i >= 0 && len(froms) > fields.Most; i-- {
		if !slices.ContainsFunc(stored, func(m store.Mapped) bool { return m.From == froms[i] }) {
			froms = slices.Delete(froms, i, i+1)
		}
	}
	for _, from := range froms {
		if newStep {
			rows = append(rows, picked{from, placeOfField(from)})
			continue
		}
		before := len(rows)
		for _, row := range stored {
			if row.From == from {
				rows = append(rows, picked{from, valueOf(row)})
			}
		}
		if len(rows) == before {
			rows = append(rows, picked{from, ""})
		}
	}
	return rows, froms
}

// shows fills in the choices of the rows, and marks those of the places in wrong.
func (d *twentyStepData) shows(rows []picked, froms []string, to []Option, wrong string) {
	for i, row := range rows {
		one := mapRow{N: i + 1, Wrong: wrong != "" && row.to == wrong}
		for _, from := range froms {
			one.From = append(one.From, Option{Value: from, Label: from, Picked: from == row.from})
		}
		for _, o := range to {
			o.Picked = o.Value == row.to
			one.To = append(one.To, o)
		}
		d.Rows = append(d.Rows, one)
	}
}

// goneOf says what of the stored rows is not there any more, in the form or in Twenty.
func goneOf(stored []store.Mapped, offered []string, chosen bool, a asked) (all []string) {
	for _, row := range stored {
		if chosen && !slices.Contains(offered, row.From) {
			all = append(all, fmt.Sprintf(fieldGoneForm, row.From))
		}
		if row.Type != "" && a.known && !slices.ContainsFunc(a.own, func(f twenty.Field) bool { return f.Name == row.To }) {
			all = append(all, fmt.Sprintf(fieldGoneThere, row.Label))
		}
	}
	return slices.Compact(all)
}

// newTwentyStep is the page of a new step: what connects Twenty where it is not connected, and
// what goes where else.
func (h *AdminHandler) newTwentyStep(w http.ResponseWriter, r *http.Request, form store.Form) {
	_, there, err := h.Store.Connection(store.StepTwenty)
	if err != nil {
		h.Broke(w, fmt.Errorf("twenty: %w", err))
		return
	}
	if !there {
		data, _, _, ok := h.twentyView(w, r, form.ID)
		if !ok {
			return
		}
		data.Connect, data.Address = !data.Closed, cloudOfTwenty
		h.Render(w, "twenty.html", data)
		return
	}
	h.twentyStepShown(w, r, form, store.Step{FormID: form.ID, Kind: store.StepTwenty}, r.URL.Query().Get("connected") != "")
}

// twentyStepPage shows a step that is there.
func (h *AdminHandler) twentyStepPage(w http.ResponseWriter, r *http.Request, form store.Form, step store.Step) {
	h.twentyStepShown(w, r, form, step, false)
}

// stepView is what a page of the step has whether it is opened or sent.
func (h *AdminHandler) stepView(w http.ResponseWriter, r *http.Request, form store.Form, step store.Step, fresh bool) (data twentyStepData, a asked, offered []string, chosen, ok bool) {
	data = twentyStepData{Form: form, StepID: step.ID, Fresh: fresh && step.ID == ""}
	data.PageData = h.Shell(w, r, stepLooks[store.StepTwenty].row, "forms")
	data.Bar = form.Name
	data.Change = h.twentyAt() + "?form=" + form.ID
	data.Box, data.Closed = h.twentyBox(r)
	a, err := h.askTwenty(r.Context(), data.Closed)
	if err == nil {
		offered, chosen, err = h.formFields(form.ID)
	}
	if err != nil {
		h.Broke(w, fmt.Errorf("twenty step of form %s: %w", logline.ID(form.ID), err))
		return data, a, nil, false, false
	}
	switch {
	case !a.there:
		data.Says = twenty.NotConnected
	case !a.conn.LostAt.IsZero():
		data.Says = twenty.KeyLost
	default:
		data.Says = "Connected"
	}
	if a.away {
		data.Notice = map[string]any{"Kind": "warning", "Icon": "warning", "Text": twentyAway}
	}
	return data, a, offered, chosen, true
}

// twentyStepShown is the page as it is opened.
func (h *AdminHandler) twentyStepShown(w http.ResponseWriter, r *http.Request, form store.Form, step store.Step, fresh bool) {
	data, a, offered, chosen, ok := h.stepView(w, r, form, step, fresh)
	if !ok {
		return
	}
	stored := step.Fields.Rows()
	rows, froms := rowsOf(offered, stored, step.ID == "")
	data.Gone = goneOf(stored, offered, chosen, a)
	data.shows(rows, froms, places(a, stored), "")
	h.Render(w, "form_step_twenty.html", data)
}

// sentRows reads the rows as they were sent.
func sentRows(r *http.Request) (rows []picked) {
	from, to := r.PostForm["from"], r.PostForm["to"]
	for i, one := range from {
		row := picked{from: one}
		if i < len(to) {
			row.to = to[i]
		}
		rows = append(rows, row)
	}
	return rows
}

// mapped is what the rows that were sent say goes where, or what is wrong with them. twice is the
// place that was chosen for two fields, and takes one.
func mapped(rows []picked, froms []string, to []Option, a asked, stored []store.Mapped) (all []store.Mapped, says, twice string) {
	count := map[string]int{}
	for _, row := range rows {
		at := slices.IndexFunc(to, func(o Option) bool { return o.Value == row.to })
		if at < 0 || !slices.Contains(froms, row.from) {
			return nil, notOffered, ""
		}
		if row.to == "" {
			continue
		}
		one := store.Mapped{From: row.from, To: row.to}
		if name, own := strings.CutPrefix(row.to, ownPlace); own {
			one.To, one.Label = name, to[at].Label
			if i := slices.IndexFunc(a.own, func(f twenty.Field) bool { return f.Name == name }); i >= 0 {
				one.Type = a.own[i].Type
			} else if i := slices.IndexFunc(stored, func(m store.Mapped) bool { return m.To == name && m.Type != "" }); i >= 0 {
				one.Type = stored[i].Type
			}
		}
		all = append(all, one)
		count[row.to]++
	}
	for _, o := range to {
		if count[o.Value] > 1 && o.Value != store.ToName && o.Value != store.ToNote {
			return nil, fmt.Sprintf(chosenTwice, o.Label), o.Value
		}
	}
	if count[store.ToName]+count[store.ToEmail] == 0 {
		return nil, noNameOrEmail, ""
	}
	return all, "", ""
}

// twentyStepSent answers the form of the step. stored has no id for a new one.
func (h *AdminHandler) twentyStepSent(w http.ResponseWriter, r *http.Request, form store.Form, stored store.Step) {
	testing := r.PostFormValue("do") == "test" // never saves
	if stored.ID == "" {
		if _, there, err := h.Store.Connection(store.StepTwenty); err == nil && !there {
			h.newTwentyStep(w, r, form)
			return
		}
	}
	data, a, offered, chosen, ok := h.stepView(w, r, form, stored, r.PostFormValue("fresh") != "")
	if !ok {
		return
	}
	before := stored.Fields.Rows()
	shown, froms := rowsOf(offered, before, stored.ID == "")
	to := places(a, before)
	// A page has no more rows than it was shown with: more are refused before any is drawn.
	rows, tooMany := sentRows(r), false
	if len(rows) > len(shown) {
		rows, tooMany = shown, true
	}
	all, says, twice := mapped(rows, froms, to, a, before)
	if tooMany {
		all, says, twice = nil, fieldsChanged, ""
	}
	data.Gone = goneOf(before, offered, chosen, a)
	data.shows(rows, froms, to, twice)
	data.Differs = says != "" || store.MapTo(all) != stored.Fields
	show := func() { h.Render(w, "form_step_twenty.html", data) }
	warn := func(text string) { data.Notice = map[string]any{"Kind": "warning", "Icon": "warning", "Text": text} }
	if says != "" {
		if twice != "" {
			data.Twice = says
		} else {
			warn(says)
		}
		show()
		return
	}
	if testing {
		data.Notice = h.testTwenty(r.Context(), &a, all)
		if a.there && !a.conn.LostAt.IsZero() {
			data.Says = twenty.KeyLost
		}
		if data.Differs {
			data.NotYet = unsavedYet
		}
		show()
		return
	}
	if data.Closed {
		show()
		return
	}
	var err error
	if stored.ID == "" {
		_, err = h.Store.AddStep(store.Step{FormID: form.ID, Kind: store.StepTwenty, On: true, Fields: store.MapTo(all)})
	} else {
		err = h.Store.RemapStep(stored.ID, store.MapTo(all))
	}
	switch {
	case errors.Is(err, store.ErrStepsFull):
		warn(stepsFull)
	case errors.Is(err, store.ErrStepTwice):
		warn(twentyTwice)
	case errors.Is(err, store.ErrNotFound) && stored.ID != "":
		h.gone(w, r, form.ID)
		return
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case err != nil:
		log.Printf("steps: save step %s of form %s: %v", logline.ID(stored.ID), logline.ID(form.ID), err)
		data.NotSaved = notSaved
		h.send(w, "form_step_twenty.html", "base", http.StatusInternalServerError, data)
		return
	default:
		h.tellSaved(w, r, "Saved.", "")
		h.toList(w, r, form.ID)
		return
	}
	show()
}

// testTwenty asks whether the key holds and the chosen fields are there, and writes nothing.
func (h *AdminHandler) testTwenty(ctx context.Context, a *asked, rows []store.Mapped) map[string]any {
	said := func(icon, kind, words string) map[string]any {
		return map[string]any{"Kind": kind, "Icon": icon, "Text": words, "Focus": true}
	}
	failed := func(words string) map[string]any { return said("warning", "warning", testNotThere+words) }
	if h.MayTest != nil {
		if refusal := h.MayTest(); refusal != "" {
			return said("warning", "warning", refusal)
		}
	}
	if !a.there {
		return failed(twenty.NotConnected + ".")
	}
	ctx, done := context.WithTimeout(ctx, askTime)
	defer done()
	rights, err := a.client.Check(ctx)
	var fields []twenty.Field
	if err == nil {
		fields, err = a.client.Fields(ctx)
	}
	var slow twenty.SlowDown
	switch {
	case errors.Is(err, twenty.ErrLost):
		h.loseTwenty(a)
		return failed(twenty.KeyLost + ". Connect again.")
	case errors.As(err, &slow):
		return failed(slowedDown)
	case err != nil:
		log.Printf("twenty: test: %v", err)
		return failed(twentyAway)
	case len(rights.Unread) > 0:
		return failed(fmt.Sprintf(mayNotSee, sqlfile.List(rights.Unread)))
	}
	for _, row := range rows {
		if row.Type != "" && !slices.ContainsFunc(fields, func(f twenty.Field) bool { return f.Name == row.To && takesText(f) }) {
			return failed(fmt.Sprintf(fieldGoneThere, row.Label))
		}
	}
	if !a.conn.LostAt.IsZero() {
		if err := h.Store.ConnectionHolds(store.StepTwenty, a.conn.Key); err != nil {
			log.Printf("twenty: %v", err)
		}
		a.conn.LostAt = time.Time{}
	}
	return said("check-circle", "info", twentyTestWorked)
}

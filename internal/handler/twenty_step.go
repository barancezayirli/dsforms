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
	"github.com/barancezayirli/formward/internal/setup"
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
	// are and how long they are: the messages of visitors, and whoever is at the address. All
	// sizes are in bytes as they are written on a page (choiceBytes).
	//
	// mostPlaces is how many fields of one's own are offered at most; the next two are what
	// the names of visitors' messages and those of Twenty may take of a row; mostChoices is
	// what the choices of all rows of a page take together, and mostRows has room for each
	// field of a form in both of the places that take several.
	mostPlaces             = 100
	namesOfARow, ownOfARow = 6000, 12000
	mostChoices            = 1_400_000
	mostRows               = 2 * fields.Most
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
	Twice        string   // which place two fields have that takes one
	Left         []string // what is said where choices are left out
	formHasMore  bool
	Gone         []string
	NotYet       string
	Differs      bool
	Run          runFor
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
	away  string // what the page says where Twenty did not give them, when it was to
}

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
		a.away = twentyFailed("fields", err)
	default:
		a.known = true
		a.own = slices.DeleteFunc(all, func(f twenty.Field) bool { return !twenty.TakesText(f) })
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
// usual ones and those of its latest messages that were let in. rules say which of the two.
func (h *AdminHandler) formFields(form string) (all []string, rules fields.Rules, more bool, err error) {
	rules, err = h.Store.FieldRules(form)
	if err != nil {
		return nil, fields.Rules{}, false, err
	}
	if !rules.Any {
		for _, f := range rules.List {
			all = append(all, f.Name)
		}
		return all, rules, false, nil
	}
	latest, err := h.Store.ListSubmissionsPaged(form, messagesRead, 0)
	if err != nil {
		return nil, fields.Rules{}, false, err
	}
	all = slices.Clone(usualFields)
	size := 0
	for _, name := range all {
		size += choiceBytes(name, name)
	}
	for _, one := range latest {
		names := make([]string, 0, len(one.Data))
		for name := range one.Data {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			if name == "" || slices.Contains(all, name) {
				continue
			}
			if len(all) < fields.Most && short(name) && size+choiceBytes(name, name) <= namesOfARow {
				all, size = append(all, name), size+choiceBytes(name, name)
			} else {
				more = true
			}
		}
	}
	return all, rules, more, nil
}

// short says whether a text is no longer than the name of a field can be.
func short(text string) bool { return utf8.RuneCountInString(text) <= fields.MostOfAName }

// choiceBytes is how many bytes a choice takes on a page: its value and its label, each as a page
// writes it, and what stands around them.
func choiceBytes(value, label string) int {
	n := len(value) + len(label) + 60
	for _, text := range []string{value, label} {
		for i := range len(text) {
			if strings.IndexByte("\x00\"&'+<>", text[i]) >= 0 {
				n += 4
			}
		}
	}
	return n
}

// placeOfField is where a field goes on a new page: by its name, or "" for nowhere. rules are
// the form's, for which of its fields has the address.
func placeOfField(rules fields.Rules, name string) string {
	if rules.Theirs(name) {
		return store.ToEmail
	}
	one := map[string]string{name: "x"}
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
	var all []Option
	for _, to := range []string{store.ToName, store.ToEmail, store.ToCompany, store.ToNote} {
		all = append(all, Option{Value: to, Label: store.Mapped{To: to}.Called()})
	}
	all = append(all, Option{Value: "", Label: doNotSaveWords})
	add := func(value, label string) {
		if !slices.ContainsFunc(all, func(o Option) bool { return o.Value == value }) {
			all = append(all, Option{Value: value, Label: label})
		}
	}
	// The mapped ones are offered wherever Twenty lists them.
	n, size := 0, 0
	for _, f := range a.own {
		mapped := slices.ContainsFunc(stored, func(m store.Mapped) bool { return m.Type != "" && m.To == f.Name })
		label := f.Label
		if !mapped {
			took := choiceBytes(ownPlace+f.Name, label)
			if n == mostPlaces || !short(f.Name) || !short(label) || size+took > ownOfARow {
				continue
			}
			n, size = n+1, size+took
		} else if !short(label) {
			r := []rune(label)
			label = string(r[:sender.WholeSigns(r, fields.MostOfAName)])
		}
		add(ownPlace+f.Name, label)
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
func rowsOf(rules fields.Rules, offered []string, stored []store.Mapped, newStep bool) (rows []picked, froms []string) {
	froms = slices.Clone(offered)
	for _, row := range stored {
		if !slices.Contains(froms, row.From) {
			froms = append(froms, row.From)
		}
	}
	for _, from := range froms {
		if newStep {
			rows = append(rows, picked{from, placeOfField(rules, from)})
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
	// What is stored can have more: the form's own fields stand first, and stay.
	return rows[:min(len(rows), mostRows)], froms
}

// shows fills in the choices of the rows, marks those of the places in wrong, and says where
// some are left out.
func (d *twentyStepData) shows(rows []picked, froms []string, to []Option, a asked, wrong string) {
	names := make([]Option, len(froms))
	for i, from := range froms {
		names[i] = Option{Value: from, Label: from}
	}
	// Each of the two choices of a row has its half of the row's part of a page.
	part := mostChoices / max(len(rows), 1) / 2
	for i, row := range rows {
		one := mapRow{N: i + 1, Wrong: wrong != "" && row.to == wrong}
		one.From = fitting(names, part, func(o Option) bool { return o.Value == row.from }, row.from)
		one.To = fitting(to, part, func(o Option) bool {
			return o.Value == row.to || !strings.HasPrefix(o.Value, ownPlace)
		}, row.to)
		d.Rows = append(d.Rows, one)
	}
	if len(d.Rows) == 0 {
		return
	}
	first := d.Rows[0]
	offered := func(value string) bool {
		return slices.ContainsFunc(first.To, func(o Option) bool { return o.Value == value })
	}
	if slices.ContainsFunc(a.own, func(f twenty.Field) bool { return !offered(ownPlace + f.Name) }) {
		own := 0
		for _, o := range first.To {
			if strings.HasPrefix(o.Value, ownPlace) {
				own++
			}
		}
		d.Left = append(d.Left, fmt.Sprintf(moreOfTwenty, own))
	}
	if d.formHasMore || len(first.From) < len(froms) {
		d.Left = append(d.Left, fmt.Sprintf(moreOfTheForm, len(first.From)))
	}
}

// fitting are the choices of one row: those that have to be there, and of the others the first
// that find room in so many bytes. picked is the value that is chosen.
func fitting(all []Option, room int, must func(Option) bool, picked string) (some []Option) {
	for _, o := range all {
		if must(o) {
			room -= choiceBytes(o.Value, o.Label)
		}
	}
	full := false
	for _, o := range all {
		if !must(o) {
			took := choiceBytes(o.Value, o.Label)
			if full = full || took > room; full {
				continue
			}
			room -= took
		}
		o.Picked = o.Value == picked
		some = append(some, o)
	}
	return some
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
func (h *AdminHandler) stepView(w http.ResponseWriter, r *http.Request, form store.Form, step store.Step, fresh bool) (data twentyStepData, a asked, offered []string, rules fields.Rules, ok bool) {
	data = twentyStepData{Form: form, StepID: step.ID, Fresh: fresh && step.ID == ""}
	data.PageData = h.Shell(w, r, stepLooks[store.StepTwenty].row, "forms")
	data.Bar = form.Name
	data.Change = h.twentyAt() + "?form=" + form.ID
	data.Box, data.Closed = h.twentyBox(r)
	a, err := h.askTwenty(r.Context(), data.Closed)
	if err == nil {
		offered, rules, data.formHasMore, err = h.formFields(form.ID)
	}
	if err != nil {
		h.Broke(w, fmt.Errorf("twenty step of form %s: %w", logline.ID(form.ID), err))
		return data, a, nil, fields.Rules{}, false
	}
	switch {
	case !a.there:
		data.Says = twenty.NotConnected
	case !a.conn.LostAt.IsZero():
		data.Says = twenty.KeyLost
	default:
		data.Says = "Connected"
	}
	if a.away != "" {
		data.Notice = map[string]any{"Kind": "warning", "Icon": "warning", "Text": a.away}
	}
	return data, a, offered, rules, true
}

// twentyStepShown is the page as it is opened.
func (h *AdminHandler) twentyStepShown(w http.ResponseWriter, r *http.Request, form store.Form, step store.Step, fresh bool) {
	data, a, offered, rules, ok := h.stepView(w, r, form, step, fresh)
	if !ok {
		return
	}
	stored := step.Fields.Rows()
	rows, froms := rowsOf(rules, offered, stored, step.ID == "")
	data.Gone = goneOf(stored, offered, !rules.Any, a)
	data.shows(rows, froms, places(a, stored), a, "")
	data.Run = h.runsFor(&data.PageData, form.ID, step.OnlyTag)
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
	sent := make([]setup.Row, len(rows))
	for i, row := range rows {
		sent[i] = setup.Row{From: row.from, Place: row.to}
	}
	offered := make([]setup.Place, len(to))
	for i, o := range to {
		offered[i] = setup.Place{Name: o.Value, To: o.Value, Label: o.Label}
		name, own := strings.CutPrefix(o.Value, ownPlace)
		if !own {
			continue
		}
		offered[i].To = name
		if j := slices.IndexFunc(a.own, func(f twenty.Field) bool { return f.Name == name }); j >= 0 {
			offered[i].Type = a.own[j].Type
		} else if j := slices.IndexFunc(stored, func(m store.Mapped) bool { return m.To == name && m.Type != "" }); j >= 0 {
			offered[i].Type = stored[j].Type
		}
	}
	all, wrong := setup.Map(sent, froms, offered)
	if len(wrong) > 0 {
		return nil, wrong[0].Text, wrong[0].Field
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
	data, a, offered, rules, ok := h.stepView(w, r, form, stored, r.PostFormValue("fresh") != "")
	if !ok {
		return
	}
	before := stored.Fields.Rows()
	shown, froms := rowsOf(rules, offered, before, stored.ID == "")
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
	data.Gone = goneOf(before, offered, !rules.Any, a)
	data.shows(rows, froms, to, a, twice)
	data.Run = h.runsFor(&data.PageData, form.ID, stored.OnlyTag)
	tag, noTag, otherTag := data.Run.sent(r, stored)
	data.Differs = says != "" || store.MapTo(all) != stored.Fields || otherTag
	show := func() { h.Render(w, "form_step_twenty.html", data) }
	warn := func(text string) { data.Notice = map[string]any{"Kind": "warning", "Icon": "warning", "Text": text} }
	if !testing {
		data.Run.refused(noTag, says == "")
	}
	if says != "" {
		if twice != "" {
			data.Twice = says
		} else {
			warn(says)
		}
		show()
		return
	}
	if data.Run.Error != "" {
		show()
		return
	}
	// Where Twenty is not in the plan nothing is asked of it, and nothing saved: the page says so.
	if data.Closed {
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
	var err error
	if stored.ID == "" {
		_, err = h.Store.AddStep(store.Step{FormID: form.ID, Kind: store.StepTwenty, On: true, Fields: store.MapTo(all), OnlyTag: tag})
	} else {
		err = h.Store.ChangeStep(store.Step{ID: stored.ID, Fields: store.MapTo(all), OnlyTag: tag})
	}
	switch {
	case setup.StepRefused(store.StepTwenty, err) != "":
		warn(setup.StepRefused(store.StepTwenty, err))
	case errors.Is(err, store.ErrNotFound) && stored.ID != "":
		h.gone(w, r, form.ID)
		return
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return
	case errors.Is(err, store.ErrStepWaits):
		http.Redirect(w, r, h.waitsAt(stored), http.StatusFound)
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
	switch {
	case errors.Is(err, twenty.ErrLost):
		h.loseTwenty(a)
		return failed(twenty.KeyLost + ". Connect again.")
	case err != nil:
		return failed(twentyFailed("test", err))
	case len(rights.Unread) > 0:
		return failed(fmt.Sprintf(mayNotSee, sqlfile.List(rights.Unread)))
	}
	for _, row := range rows {
		if row.Type != "" && !slices.ContainsFunc(fields, func(f twenty.Field) bool { return f.Name == row.To && twenty.TakesText(f) }) {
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

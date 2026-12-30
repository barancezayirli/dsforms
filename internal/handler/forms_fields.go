package handler

import (
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// The page where the fields of a form are chosen and its trap is named.

// fieldsData is what stands on that page.
type fieldsData struct {
	Any  bool
	Rows []fieldRow
	Trap string
	// Lacked are the words about required fields that the last message did not have.
	Lacked []Piece
	// Pressed says that a button changed the rows, which are not saved, and AddFocus that
	// the focus goes to the button that adds one.
	Pressed  bool
	AddFocus bool
}

// Unnamed says that no field of the list is named as the address of whoever wrote, so that one
// of the kind Email is not taken for it.
func (d fieldsData) Unnamed() bool {
	return !slices.ContainsFunc(d.Rows, func(row fieldRow) bool { return sender.NamedAddress(row.Name) })
}

// Noted says that the row holds an address that is not the one of whoever wrote: no field is
// named as theirs, and another one of the kind stands before it.
func (d fieldsData) Noted(row fieldRow) bool {
	first := slices.IndexFunc(d.Rows, fieldRow.Address)
	return d.Unnamed() && row.Address() && d.Rows[first].Key != row.Key
}

// AddressName is that name, for the script.
func (fieldsData) AddressName() string { return sender.AddressName }

// Most is how many characters a name can have.
func (fieldsData) Most() int { return fields.MostOfAName }

// fieldRow is one field on that page.
type fieldRow struct {
	Key, Name string
	Kind      fields.Kind
	Required  bool
	// Focus is what of the row has the focus after a button: "name", "up", "down" or "".
	Focus string
	// N is where the row stands, from 1.
	N int
}

// Address says that the field holds an address.
func (r fieldRow) Address() bool { return r.Kind == fields.Email }

// Of names the row to who hears the page: what its buttons are of.
func (r fieldRow) Of() string {
	if r.Name == "" {
		return "field " + strconv.Itoa(r.N)
	}
	return r.Name
}

// Kinds are the choices of its kind.
func (r fieldRow) Kinds() []option {
	labels := map[fields.Kind]string{fields.Text: "Text", fields.Email: "Email", fields.Number: "Number", fields.Long: "Long text"}
	var out []option
	for _, k := range fields.Kinds {
		out = append(out, option{Value: string(k), Label: labels[k], Picked: k == r.Kind})
	}
	return out
}

// numbered says of each row where it stands.
func numbered(rows []fieldRow) []fieldRow {
	for i := range rows {
		rows[i].N = i + 1
	}
	return rows
}

// FieldsPage renders which fields a form accepts.
func (h *AdminHandler) FieldsPage(w http.ResponseWriter, r *http.Request) {
	f, ok := h.readForm(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	rules, err := h.Store.FieldRules(f.ID)
	if errors.Is(err, store.ErrNotFound) {
		h.NotFound(w, r)
		return
	}
	data := h.settings(w, r, fieldsSection, f, nil)
	if err != nil {
		// Nothing is offered to be saved over what can't be read.
		log.Printf("form settings: fields of %s: %v", logline.ID(f.ID), err)
		data.Degraded = true
		h.Render(w, "form_edit.html", data)
		return
	}
	data.Fields = &fieldsData{Any: rules.Any, Trap: f.Trap}
	for i, one := range rules.List {
		data.Fields.Rows = append(data.Fields.Rows, fieldRow{Key: strconv.Itoa(i + 1), Name: one.Name, Kind: one.Kind, Required: one.Required})
	}
	numbered(data.Fields.Rows)
	if !rules.Any {
		if last, ok := h.lastMessage(&data, f.ID); ok {
			data.Fields.Lacked = lackedWords(rules.Lacking(last.Data))
		}
	}
	h.Render(w, "form_edit.html", data)
}

// lackedWords says which required fields the last message did not have: the form on the
// website may not have them, and then every message is refused.
func lackedWords(names []string) []Piece {
	if len(names) == 0 {
		return nil
	}
	out := []Piece{{Text: "The last message had no field named "}}
	for i, name := range names {
		switch {
		case i > 0 && i == len(names)-1:
			out = append(out, Piece{Text: " or "})
		case i > 0:
			out = append(out, Piece{Text: ", "})
		}
		out = append(out, Piece{Text: name, Strong: true})
	}
	return append(out, Piece{Text: ". A message without a required field is refused."})
}

// typedRows are the rows as they were sent, in their order, each key once.
func typedRows(r *http.Request) []fieldRow {
	var rows []fieldRow
	seen := map[string]bool{}
	for _, key := range r.PostForm["row"] {
		if seen[key] {
			continue
		}
		seen[key] = true
		rows = append(rows, fieldRow{Key: key, Name: r.PostForm.Get("name-" + key),
			Kind: fields.Kind(r.PostForm.Get("kind-" + key)), Required: r.PostForm.Get("required-"+key) != ""})
	}
	return rows
}

// SaveFields saves which fields a form accepts and the name of its trap, or, after a
// button of the rows, shows the page again with them changed.
func (h *AdminHandler) SaveFields(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	// ReadableForm has read what was sent, and refused what it could not.
	typed := fieldsData{Any: r.PostFormValue("accept") == "any", Trap: r.PostFormValue("trap")}
	typed.Rows = typedRows(r)
	show := func(wrong mistakes, failed string) {
		h.refuse(w, r, fieldsSection, id, func(*store.Form) {}, wrong, failed, func(data *formEditData) {
			numbered(typed.Rows)
			data.Fields = &typed
		})
	}
	if do := r.PostForm.Get("do"); do != "" {
		rows, pressed, at := pressSorted(typed.Rows, do, func(row fieldRow) string { return row.Key },
			func(key string) fieldRow { return fieldRow{Key: key, Kind: fields.Text} })
		typed.Rows, typed.Pressed, typed.AddFocus = rows, true, pressed == "remove"
		focus := map[string]string{"add": "name", "up": "up", "down": "down"}[pressed]
		if i := slices.IndexFunc(rows, func(row fieldRow) bool { return row.Key == at }); i >= 0 {
			rows[i].Focus = focus
		}
		show(nil, "")
		return
	}
	rules := fields.Rules{Any: typed.Any}
	for _, row := range typed.Rows {
		rules.List = append(rules.List, fields.Field{Name: row.Name, Kind: row.Kind, Required: row.Required})
	}
	err := h.Store.SaveFields(id, rules, typed.Trap)
	var refusal fields.Mistakes
	if errors.As(err, &refusal) {
		show(fieldMistakes(refusal, typed.Rows), "")
		return
	}
	h.told(w, r, fieldsSection, id, "", err, func(failed string) { show(nil, failed) })
}

// fieldMistakes are those of a refused save, each under the name of its input, in the
// order of the page.
func fieldMistakes(refusal fields.Mistakes, rows []fieldRow) mistakes {
	var out mistakes
	for i, why := range refusal.Rows {
		if why != "" {
			out = append(out, mistake{"name-" + rows[i].Key, string(why)})
		}
	}
	if refusal.List != "" {
		out = append(out, mistake{"rows", string(refusal.List)})
	}
	if refusal.Trap != "" {
		out = append(out, mistake{"trap", string(refusal.Trap)})
	}
	return out
}

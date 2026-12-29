package store

import (
	"encoding/json"
	"slices"
)

// What goes where, of a step that hands the person who wrote to another program: it is kept in
// the step, in the order of its page.

// The places of a person that every Twenty has. Mapped.Type is "" for them, which tells them
// from a field of one's own with the same name.
const (
	ToName    = "name"
	ToEmail   = "email"
	ToCompany = "company"
	ToNote    = "note"
)

// Mapped is one field of a form and where it goes. One that is not saved has no row.
type Mapped struct {
	From  string `json:"from"`            // the field of the form
	To    string `json:"to"`              // ToName and so on, or a field as Twenty calls it in a request
	Type  string `json:"type,omitempty"`  // "" for those, and Twenty's type otherwise: "TEXT", "PHONES"
	Label string `json:"label,omitempty"` // what Twenty's own pages call it, for when it is gone
}

// Called is where a row goes, as the pages and the files of the owner call it.
func (m Mapped) Called() string {
	switch {
	case m.Type != "":
		return m.Label
	case m.To == ToName:
		return "Name"
	case m.To == ToEmail:
		return "Email"
	case m.To == ToCompany:
		return "Company"
	case m.To == ToNote:
		return "Note"
	}
	return m.To
}

// Mapping is the rows of a step, as its column steps.fields keeps them; "" is none. It is a
// text, so that a Step stays a value that can be compared.
type Mapping string

// rows is how a Mapping is written.
type rows struct {
	Rows []Mapped `json:"rows"`
}

// MapTo is the Mapping of these rows.
func MapTo(all []Mapped) Mapping {
	if len(all) == 0 {
		return ""
	}
	text, err := json.Marshal(rows{all})
	if err != nil { // texts alone, which can always be written
		return ""
	}
	return Mapping(text)
}

// Rows are the rows in the order of the page, and one field to one place is there once. What can't be read maps nothing: the list of a
// form is shown all the same, and choosing again mends it.
func (m Mapping) Rows() []Mapped {
	var held rows
	if err := json.Unmarshal([]byte(m), &held); err != nil {
		return nil
	}
	type place struct {
		from, to string
		own      bool
	}
	seen := map[place]bool{}
	return slices.DeleteFunc(held.Rows, func(row Mapped) bool {
		at := place{row.From, row.To, row.Type != ""}
		twice := seen[at]
		seen[at] = true
		return twice
	})
}

// none is the column of a step that maps nothing, which is its default.
const none = "{}"

func (m Mapping) column() string {
	if m == "" {
		return none
	}
	return string(m)
}

func readMapping(column string) Mapping {
	if column == none {
		return ""
	}
	return Mapping(column)
}

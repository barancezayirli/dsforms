package setup

import (
	"fmt"
	"slices"

	"github.com/barancezayirli/formward/internal/store"
)

// What a step to Twenty saves.

// Row is one field of a form and the place that was chosen for it.
type Row struct{ From, Place string }

// Place is where a field can go in Twenty. The one with the Name "" is not to save it.
type Place struct {
	Name  string // as a choice names it
	To    string // as store.Mapped.To
	Type  string // as store.Mapped.Type: "" for a place that every Twenty has
	Label string // as the pages call it
}

// Map is what a step to Twenty saves of these rows, or what is wrong with them. from are the fields
// that can be chosen. Two fields for a place that takes one are a mistake at the Name of that place;
// any other is of all rows together, at "".
func Map(rows []Row, from []string, places []Place) (all []store.Mapped, wrong []Mistake) {
	count := map[string]int{}
	seen := map[Row]bool{}
	for _, row := range rows {
		at := slices.IndexFunc(places, func(p Place) bool { return p.Name == row.Place })
		if at < 0 || !slices.Contains(from, row.From) {
			return nil, []Mistake{{"", notOffered}}
		}
		// One field to one place is there once.
		if row.Place == "" || seen[row] {
			continue
		}
		seen[row] = true
		one := store.Mapped{From: row.From, To: places[at].To}
		if places[at].Type != "" {
			one.Type, one.Label = places[at].Type, places[at].Label
		}
		all = append(all, one)
		count[row.Place]++
	}
	for _, p := range places {
		if count[p.Name] > 1 && p.Name != store.ToName && p.Name != store.ToNote {
			return nil, []Mistake{{p.Name, fmt.Sprintf(chosenTwice, p.Label)}}
		}
	}
	if count[store.ToName]+count[store.ToEmail] == 0 {
		return nil, []Mistake{{"", noNameOrEmail}}
	}
	return all, nil
}

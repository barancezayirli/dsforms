package takeout

import (
	"slices"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/sheet"
	"github.com/barancezayirli/formward/internal/store"
)

// What each form does after a submit, and what came of it. This file does not know
// internal/service: a reason here is that of a run, never that of an exception.

// steps writes what each form does after a submit. Where a step sends is told only as "set": an
// address of a chat or of a webhook lets whoever has it write there.
func (f *file) steps(lists []store.Waitlist) error {
	forms, err := f.from.Forms()
	if err != nil {
		return err
	}
	return f.sheet("steps.csv", []string{"form_id", "form", "place", "kind", "on", "address", "waitlist", "fields"}, func(row func([]string) error) error {
		for _, form := range forms {
			all, err := f.from.Steps(form.ID)
			if err != nil {
				return err
			}
			for _, step := range all {
				address, list := "", ""
				switch {
				case step.Kind == store.StepWaitlist:
					list = listName(lists, step.Target)
				case step.Target != "":
					address = "set"
				}
				var chosen []string
				for _, one := range step.Fields.Rows() {
					chosen = append(chosen, one.From+" to "+one.Called())
				}
				if err := row([]string{form.ID, form.Name, strconv.Itoa(step.Place), string(step.Kind), strconv.FormatBool(step.On),
					address, list, strings.Join(chosen, "; ")}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// happened writes what came of each step of each message whose text the file has, form by form
// as the messages stand in their files. One that waits has no time yet.
func (f *file) happened() error {
	forms, err := f.from.Forms()
	if err != nil {
		return err
	}
	return f.sheet("happened.csv", []string{"form_id", "form", "message_id", "place", "kind", "state", "why", "said", "tries", "at"}, func(row func([]string) error) error {
		for _, form := range forms {
			of := func(s store.Submission) error {
				all, err := f.from.Runs(s.ID)
				if err != nil {
					return err
				}
				for _, r := range all {
					at := ""
					if !r.At.IsZero() {
						at = sheet.Stamp(r.At)
					}
					if err := row([]string{form.ID, form.Name, s.ID, strconv.Itoa(r.Place), string(r.Kind), string(r.State), string(r.Why),
						r.Said, strconv.Itoa(r.Tries), at}); err != nil {
						return err
					}
				}
				return nil
			}
			if err := f.from.Messages(form.ID, of); err != nil {
				return err
			}
			if err := f.from.Held(form.ID, of); err != nil {
				return err
			}
		}
		return nil
	})
}

// listName is the name of the waitlist with an id, "" for one that is gone.
func listName(lists []store.Waitlist, id string) string {
	if i := slices.IndexFunc(lists, func(l store.Waitlist) bool { return l.ID == id }); i >= 0 {
		return lists[i].Name
	}
	return ""
}

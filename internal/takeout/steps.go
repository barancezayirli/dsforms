package takeout

import (
	"slices"
	"strconv"
	"strings"
	"time"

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
	return f.sheet("steps.csv", []string{"form_id", "form", "place", "kind", "on", "address", "waitlist", "fields", "tag", "waits", "added_by", "added_at"}, func(row func([]string) error) error {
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
					address, list, strings.Join(chosen, "; "), step.OnlyTag, strconv.FormatBool(step.Waits), step.AddedBy, stampOf(step.AddedAt)}); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// eachMessage does do with each message whose text the file has, form by form as the messages
// stand in their files, held ones after the others.
func (f *file) eachMessage(do func(form store.Form, s store.Submission) error) error {
	forms, err := f.from.Forms()
	if err != nil {
		return err
	}
	for _, form := range forms {
		of := func(s store.Submission) error { return do(form, s) }
		if err := f.from.Messages(form.ID, of); err != nil {
			return err
		}
		if err := f.from.Held(form.ID, of); err != nil {
			return err
		}
	}
	return nil
}

// happened writes what came of each step of each message. One that waits has no time yet.
func (f *file) happened() error {
	return f.sheet("happened.csv", []string{"form_id", "form", "message_id", "place", "kind", "state", "why", "said", "tries", "at"}, func(row func([]string) error) error {
		return f.eachMessage(func(form store.Form, s store.Submission) error {
			all, err := f.from.Runs(s.ID)
			if err != nil {
				return err
			}
			for _, r := range all {
				if err := row([]string{form.ID, form.Name, s.ID, strconv.Itoa(r.Place), string(r.Kind), string(r.State), string(r.Why),
					r.Said, strconv.Itoa(r.Tries), stampOf(r.At)}); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// tags writes the tags of each message, in the order they were put there.
func (f *file) tags() error {
	return f.sheet("tags.csv", []string{"form_id", "form", "message_id", "tag", "by_agent", "at"}, func(row func([]string) error) error {
		return f.eachMessage(func(form store.Form, s store.Submission) error {
			all, err := f.from.Tags(s.ID)
			if err != nil {
				return err
			}
			for _, t := range all {
				if err := row([]string{form.ID, form.Name, s.ID, t.Name, strconv.FormatBool(t.ByAgent), stampOf(t.At)}); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// stampOf is a time as the file writes it, "" for none.
func stampOf(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return sheet.Stamp(t)
}

// listName is the name of the waitlist with an id, "" for one that is gone.
func listName(lists []store.Waitlist, id string) string {
	if i := slices.IndexFunc(lists, func(l store.Waitlist) bool { return l.ID == id }); i >= 0 {
		return lists[i].Name
	}
	return ""
}

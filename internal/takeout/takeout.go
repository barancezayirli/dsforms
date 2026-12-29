// Package takeout makes one file of everything an organization has, for its owners
// (planning/designs/phase-3-payments.md, §3).
package takeout

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sheet"
	"github.com/barancezayirli/formward/internal/store"
)

// Write writes everything of an organization into w, as a zip of files that a spreadsheet
// opens: all as it was at the moment of the call, whatever is written meanwhile. main has its
// name and its people, and own is its database. After an error, that of ctx or of w too, what
// is in w is no file.
func Write(ctx context.Context, w io.Writer, main *service.Main, id string, own *store.Store) (err error) {
	// What is read after ctx ended says whatever it finds then: the error is that it ended.
	defer func() {
		if ended := ctx.Err(); ended != nil && !errors.Is(err, ended) {
			err = errors.Join(ended, err)
		}
	}()
	organization, err := main.Organization(id)
	if err != nil {
		return fmt.Errorf("take out: %w", err)
	}
	members, err := main.Members(id)
	if err != nil {
		return fmt.Errorf("take out: %w", err)
	}
	whole, err := store.ReadWhole(ctx, own)
	if err != nil {
		return fmt.Errorf("take out: %w", err)
	}
	defer func() { err = errors.Join(err, whole.Close()) }()

	clock := main.Now
	if clock == nil {
		clock = time.Now
	}
	f := &file{ctx: ctx, zip: zip.NewWriter(w), from: whole, made: clock().UTC().Truncate(time.Second)}
	if err := f.all(organization.Name, members); err != nil {
		return fmt.Errorf("take out: %w", err)
	}
	// The list of what is in the zip is written now.
	if err := f.zip.Close(); err != nil {
		return fmt.Errorf("take out: %w", err)
	}
	return ctx.Err()
}

// file is one that is being written.
type file struct {
	ctx  context.Context
	zip  *zip.Writer
	from *store.Whole
	made time.Time
}

// mark says at the start of a file that it is UTF-8, without which a spreadsheet shows other
// letters.
const mark = "\ufeff"

// errStop ends a reading whose rows nobody takes any more.
var errStop = errors.New("no more rows are written")

func (f *file) part(name string) (io.Writer, error) {
	return f.zip.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: f.made})
}

// sheet writes one table. read gives each of its rows to row, as it reads them.
func (f *file) sheet(name string, header []string, read func(row func([]string) error) error) error {
	w, err := f.part(name)
	if err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if _, err := io.WriteString(w, mark); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	// The writer of a table takes its rows and can't say why there are no more: that is kept
	// here, or a table that was cut short would pass as whole.
	var failed error
	rows := iter.Seq[[]string](func(yield func([]string) bool) {
		failed = read(func(row []string) error {
			if err := f.ctx.Err(); err != nil {
				return err
			}
			if !yield(row) {
				return errStop
			}
			return nil
		})
	})
	if err := sheet.Write(w, header, 0, rows); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	if failed != nil {
		return fmt.Errorf("%s: %w", name, failed)
	}
	return nil
}

// rowsOf are rows that are there already.
func rowsOf[T any](all []T, line func(T) []string) func(func([]string) error) error {
	return func(row func([]string) error) error {
		for _, one := range all {
			if err := row(line(one)); err != nil {
				return err
			}
		}
		return nil
	}
}

// records writes a table of what has fields of its own beside our columns. all reads them for
// the names of the columns, in no order, and each reads them again for the rows, so that they
// are never held.
func records[T any](f *file, name string, fixed []string, all, each func(do func(T) error) error,
	data func(T) map[string]string, line func(T) ([]string, error)) error {
	columns := sheet.Columns{Sparing: true}
	if err := all(func(one T) error {
		columns.Add(data(one))
		return f.ctx.Err()
	}); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return f.sheet(name, columns.Header(fixed), func(row func([]string) error) error {
		return each(func(one T) error {
			fixed, err := line(one)
			if err != nil {
				return err
			}
			return row(columns.Row(fixed, data(one)))
		})
	})
}

func (f *file) all(organization string, members []service.Membership) error {
	if err := f.about(organization); err != nil {
		return err
	}
	if err := f.forms(); err != nil {
		return err
	}
	if err := f.freebies(); err != nil {
		return err
	}
	lists, err := f.from.Waitlists()
	if err != nil {
		return err
	}
	if err := f.steps(lists); err != nil {
		return err
	}
	if err := f.happened(); err != nil {
		return err
	}
	if err := f.waitlists(lists); err != nil {
		return err
	}
	if err := f.sent(lists); err != nil {
		return err
	}
	rules, err := f.from.Rules()
	if err != nil {
		return err
	}
	if err := f.connections(); err != nil {
		return err
	}
	if err := f.sheet("rules.csv", []string{"kind", "type", "value", "note", "hits", "created_at"}, rowsOf(rules, func(r screen.Rule) []string {
		return []string{string(r.Kind), string(r.Type), r.Value, r.Note, strconv.Itoa(r.Hits), sheet.Stamp(r.CreatedAt)}
	})); err != nil {
		return err
	}
	return f.sheet("members.csv", []string{"email", "role", "since"}, rowsOf(members, func(m service.Membership) []string {
		return []string{m.Email, string(m.Role), sheet.Stamp(m.Since)}
	}))
}

// connections says what steps are connected with: that there is an address and a key, never
// which.
func (f *file) connections() error {
	all, err := f.from.Connections()
	if err != nil {
		return err
	}
	set := func(there bool) string {
		if there {
			return "set"
		}
		return ""
	}
	return f.sheet("connections.csv", []string{"kind", "address", "key", "connected_at"}, rowsOf(all, func(c store.Connected) []string {
		return []string{string(c.Kind), set(c.Address), set(c.Key), sheet.Stamp(c.Since)}
	}))
}

func (f *file) about(organization string) error {
	left, err := f.from.LeftOut()
	if err != nil {
		return err
	}
	w, err := f.part("about.txt")
	if err != nil {
		return fmt.Errorf("about.txt: %w", err)
	}
	_, err = fmt.Fprintf(w, `Organization: %s
Made: %s

Waiting messages: %d
Waiting sign-ups: %d
Held messages over the plan: %d
Of these the file has the number alone.

Webhook addresses are not in this file, only whether a form has one.
Nor is the address or the key of Twenty, only that it is connected.
Passwords, access tokens and connected apps are not in this file.
`, organization, sheet.Stamp(f.made), left.Messages, left.SignUps, left.Held)
	if err != nil {
		return fmt.Errorf("about.txt: %w", err)
	}
	return nil
}

func (f *file) forms() error {
	forms, err := f.from.Forms()
	if err != nil {
		return err
	}
	files := make([]string, len(forms))
	for i, form := range forms {
		files[i] = fileName(i+1, form.Name, "form")
	}
	rules := make([]fields.Rules, len(forms))
	var chosen [][]string
	for i, form := range forms {
		if rules[i], err = f.from.FieldRules(form.ID); err != nil {
			return err
		}
		for place, one := range rules[i].List {
			chosen = append(chosen, []string{form.ID, form.Name, strconv.Itoa(place + 1), one.Name, string(one.Kind), strconv.FormatBool(one.Required)})
		}
	}
	i := 0
	if err := f.sheet("forms.csv", []string{"id", "name", "created_at", "messages_file", "held_file", "notifies", "redirect", "webhook", "webhook_format", "spam_threshold", "accepts", "trap", "ready_title", "ready_button", "ready_thanks", "ready_colours"},
		rowsOf(forms, func(form store.Form) []string {
			// Whoever has the address of a chat writes there: the file says only that there is one.
			webhook := ""
			if form.WebhookURL != "" {
				webhook = "set"
			}
			name := files[i]
			accepts := "chosen fields"
			if rules[i].Any {
				accepts = "any field"
			}
			i++
			return []string{form.ID, form.Name, sheet.Stamp(form.CreatedAt), "messages/" + name, "held/" + name, form.EmailTo, form.Redirect,
				webhook, form.WebhookFormat, strconv.Itoa(form.SpamThreshold), accepts, form.Trap,
				form.ReadyTitle, form.ReadyButton, form.ReadyThanks, form.ReadyColours}
		})); err != nil {
		return err
	}
	// The list of a form that accepts any field is what was chosen for it before.
	if err := f.sheet("fields.csv", []string{"form_id", "form", "place", "name", "kind", "required"},
		rowsOf(chosen, func(row []string) []string { return row })); err != nil {
		return err
	}
	data := func(s store.Submission) map[string]string { return s.Data }
	for i, form := range forms {
		if err := records(f, "messages/"+files[i], []string{"form", "id", "submitted_at", "ip", "read", "score"},
			func(do func(store.Submission) error) error { return f.from.MessagesAsTheyCome(form.ID, do) },
			func(do func(store.Submission) error) error { return f.from.Messages(form.ID, do) }, data,
			func(s store.Submission) ([]string, error) {
				return []string{form.Name, s.ID, sheet.Stamp(s.CreatedAt), s.IP, strconv.FormatBool(s.Read), strconv.Itoa(s.SpamScore)}, nil
			}); err != nil {
			return err
		}
		if err := records(f, "held/"+files[i], []string{"form", "id", "submitted_at", "ip", "held_since", "score", "threshold", "reasons"},
			func(do func(store.Submission) error) error { return f.from.HeldAsTheyCome(form.ID, do) },
			func(do func(store.Submission) error) error { return f.from.Held(form.ID, do) }, data,
			func(s store.Submission) ([]string, error) {
				why, err := f.from.Reasons(s.ID)
				if err != nil {
					return nil, err
				}
				return []string{form.Name, s.ID, sheet.Stamp(s.CreatedAt), s.IP, sheet.Stamp(s.QuarantinedSince()), strconv.Itoa(s.SpamScore),
					strconv.Itoa(s.HeldThreshold), reasons(why)}, nil
			}); err != nil {
			return err
		}
	}
	return nil
}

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

// freebies writes what each form gives and who got it, and then each file as it was given. The
// keys, which open the page, are not told.
func (f *file) freebies() error {
	forms, err := f.from.Forms()
	if err != nil {
		return err
	}
	of, err := f.from.Freebies()
	if err != nil {
		return err
	}
	names := map[string]string{} // of the forms
	type given struct {
		form string
		store.Freebie
		file string // where it stands, "" for a link
	}
	var all []given
	files := 0
	for _, form := range forms {
		names[form.ID] = form.Name
		one, there := of[form.ID]
		if !there {
			continue
		}
		at := ""
		if one.Link == "" {
			files++
			at = "freebies/" + strconv.Itoa(files) + " " + kept(freebie.Name(one.Name))
		}
		all = append(all, given{form.Name, one, at})
	}
	if err := f.sheet("freebies.csv", []string{"form_id", "form", "name", "link", "file", "size", "subject", "body", "since"},
		rowsOf(all, func(g given) []string {
			return []string{g.FormID, g.form, g.Name, g.Link, g.file, strconv.FormatInt(g.Size, 10), g.Subject, g.Text, sheet.Stamp(g.Since)}
		})); err != nil {
		return err
	}
	if err := f.gifts(names); err != nil {
		return err
	}
	for _, g := range all {
		if g.file == "" {
			continue
		}
		w, err := f.part(g.file)
		if err == nil {
			err = f.from.FreebieFile(g.Freebie, stopping{f.ctx, w})
		}
		if err != nil {
			return fmt.Errorf("%s: %w", g.file, err)
		}
	}
	return nil
}

// gifts writes who got a freebie. formName is the name of each form, by its id.
func (f *file) gifts(formName map[string]string) error {
	return f.sheet("gifts.csv", []string{"form_id", "form", "message_id", "name", "email"}, func(row func([]string) error) error {
		return f.from.Gifts(func(g store.Gift) error {
			return row([]string{g.FormID, formName[g.FormID], g.SubmissionID, g.Name, g.Email})
		})
	})
}

// stopping writes until ctx ends.
type stopping struct {
	ctx  context.Context
	into io.Writer
}

func (s stopping) Write(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	return s.into.Write(p)
}

// reasons is why a message is held, in the words of the page.
func reasons(all []store.SpamSignal) string {
	said := make([]string, len(all))
	for i, one := range all {
		said[i] = screen.RuleLabel(one.Check)
		if one.Field != "" {
			said[i] += " in " + one.Field
		}
		if one.Match != "" {
			said[i] += ": " + one.Match
		}
		said[i] += " (+" + strconv.Itoa(one.Weight) + ")"
	}
	return strings.Join(said, "; ")
}

func (f *file) waitlists(lists []store.Waitlist) error {
	files := make([]string, len(lists))
	for i, list := range lists {
		files[i] = "people/" + fileName(i+1, list.Name, "waitlist")
	}
	i := 0
	if err := f.sheet("waitlists.csv", []string{"id", "name", "created_at", "people_file", "redirect", "confirm_subject", "confirm_body"},
		rowsOf(lists, func(l store.Waitlist) []string {
			name := files[i]
			i++
			return []string{l.ID, l.Name, sheet.Stamp(l.CreatedAt), name, l.Redirect, l.ConfirmSubject, l.ConfirmBody}
		})); err != nil {
		return err
	}
	for i, list := range lists {
		if err := records(f, files[i], []string{"waitlist", "position", "email", "joined_at", "left_at", "ip"},
			func(do func(store.WaitlistEntry) error) error { return f.from.SignUpsAsTheyCome(list.ID, do) },
			func(do func(store.WaitlistEntry) error) error { return f.from.SignUps(list.ID, do) },
			func(e store.WaitlistEntry) map[string]string { return e.Data },
			func(e store.WaitlistEntry) ([]string, error) {
				left := "" // for who is on the list
				if !e.LeftAt.IsZero() {
					left = sheet.Stamp(e.LeftAt)
				}
				return []string{list.Name, strconv.Itoa(e.Position), e.Email, sheet.Stamp(e.CreatedAt), left, e.IP}, nil
			}); err != nil {
			return err
		}
	}
	return nil
}

func (f *file) sent(lists []store.Waitlist) error {
	name := func(id string) string { return listName(lists, id) }
	if err := f.sheet("sent.csv", []string{"id", "waitlist", "subject", "body", "status", "created_at"}, func(row func([]string) error) error {
		return f.from.Sent(func(b store.Broadcast) error {
			return row([]string{b.ID, name(b.WaitlistID), b.Subject, b.Body, b.Status, sheet.Stamp(b.CreatedAt)})
		})
	}); err != nil {
		return err
	}
	return f.sheet("sent-to.csv", []string{"sent_id", "waitlist", "email", "status", "error", "attempts", "updated_at"}, func(row func([]string) error) error {
		return f.from.Recipients(func(s store.SentTo) error {
			return row([]string{s.BroadcastID, name(s.WaitlistID), s.Email, s.Status, s.Error, strconv.Itoa(s.Attempts), sheet.Stamp(s.UpdatedAt)})
		})
	})
}

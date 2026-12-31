package takeout_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/takeout"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The driver of the tests of the file with everything of an organization (T28 of phase 3): a
// folder of the service with two organizations in it, and a reader of the file as a program for
// zips and a spreadsheet read it. What is expected comes from planning/specs/payments.md (R20,
// AC34) and the epic's T28; what the files are called and which columns they have is said in
// planning/progress/phase-3/T28-tests.md.

// noon is what the clock says all the time.
var noon = time.Date(2031, time.March, 10, 12, 0, 0, 0, time.UTC)

// The columns that each file has whatever is in it. A file of messages or of people has one for
// each field after them.
var columns = map[string][]string{
	"forms.csv":       {"id", "name", "created_at", "messages_file", "held_file", "notifies", "redirect", "webhook", "webhook_format", "spam_threshold", "accepts", "trap", "ready_title", "ready_button", "ready_thanks", "ready_colours"},
	"fields.csv":      {"form_id", "form", "place", "name", "kind", "required"},
	"steps.csv":       {"form_id", "form", "place", "kind", "on", "address", "waitlist", "fields", "tag", "waits", "added_by", "added_at"},
	"tags.csv":        {"form_id", "form", "message_id", "tag", "by_agent", "at"},
	"happened.csv":    {"form_id", "form", "message_id", "place", "kind", "state", "why", "said", "tries", "at"},
	"freebies.csv":    {"form_id", "form", "name", "link", "file", "size", "subject", "body", "since", "link_waits", "link_name", "link_by", "link_at"},
	"gifts.csv":       {"form_id", "form", "message_id", "name", "email"},
	"waitlists.csv":   {"id", "name", "created_at", "people_file", "redirect", "confirm_subject", "confirm_body"},
	"connections.csv": {"kind", "address", "key", "connected_at"},
	"rules.csv":       {"kind", "type", "value", "note", "hits", "created_at"},
	"members.csv":     {"email", "role", "since"},
	"sent.csv":        {"id", "waitlist", "subject", "body", "status", "created_at"},
	"sent-to.csv":     {"sent_id", "waitlist", "email", "status", "error", "attempts", "updated_at"},
	"messages/":       {"form", "id", "submitted_at", "ip", "read", "score"},
	"held/":           {"form", "id", "submitted_at", "ip", "held_since", "score", "threshold", "reasons"},
	"people/":         {"waitlist", "position", "email", "joined_at", "left_at", "ip"},
}

// always are the files that every organization gets.
var always = []string{"about.txt", "connections.csv", "fields.csv", "forms.csv", "freebies.csv", "gifts.csv", "happened.csv", "members.csv", "rules.csv", "sent-to.csv", "sent.csv", "steps.csv", "tags.csv", "waitlists.csv"}

// office is a service with two organizations.
type office struct {
	*service.Main
	t             testing.TB
	dir           string
	acme, box     string
	ada, ben, mia access.User // Ada owns Acme, Ben Boxworks, and Mia is in both
	own, others   *store.Store
}

func newOffice(t testing.TB) *office {
	t.Helper()
	o := &office{t: t, dir: t.TempDir()}
	var err error
	o.Main, err = service.Open(o.dir)
	o.must(err)
	t.Cleanup(func() { o.must(o.Close()) })
	o.Now = func() time.Time { return noon }
	name, plenty, days := "The first one", 1000, 14
	_, err = o.SetPlan("first", service.PlanChange{Name: &name, First: true,
		Change: support.SwitchedOn(plan.Change{Forms: &plenty, Users: &plenty, Messages: &plenty, HeldDays: &days, Emails: &plenty})})
	o.must(err)
	person := func(name string) access.User {
		u, err := o.CreateAccount(name+"@people.example", "a long passphrase", "2031-01")
		o.must(err)
		return u
	}
	o.ada, o.ben, o.mia = person("ada"), person("zz-ben"), person("mia")
	o.must(os.Mkdir(filepath.Join(o.dir, "orgs"), 0o700))
	organization := func(name string, owner access.User) (string, *store.Store) {
		one, err := o.CreateOrganization(name, owner.ID)
		o.must(err)
		raw, _, err := o.CreateInvite(service.Invite{Organization: one.ID, Email: o.mia.Username, Role: service.Member, By: owner.ID, Until: noon.Add(time.Hour)})
		o.must(err)
		_, err = o.Join(raw, o.mia.ID)
		o.must(err)
		return one.ID, o.opens(one.ID, store.OpenWork)
	}
	o.acme, o.own = organization("Acme", o.ada)
	o.box, o.others = organization("zz-Boxworks", o.ben)
	return o
}

// opens opens the database of an organization once more, as whoever writes beside does.
func (o *office) opens(id string, how func(string) (*store.Store, error)) *store.Store {
	o.t.Helper()
	s, err := how(filepath.Join(o.dir, "orgs", id+".db"))
	o.must(err)
	o.t.Cleanup(func() { o.must(s.Close()) })
	return s
}

func (o *office) must(err error) {
	o.t.Helper()
	if err != nil {
		o.t.Fatal(err)
	}
}

// ---- what an organization has ----

func (o *office) form(s *store.Store, id, name string) {
	o.t.Helper()
	o.must(s.CreateForm(store.Form{ID: id, Name: name}))
	// The file lists the newest form first, and those of one second by their id: all are of one, whatever the clock says.
	_, err := s.DB().Exec("UPDATE forms SET created_at = ? WHERE id = ?", noon.AddDate(0, 0, -1).Format(time.DateTime), id)
	o.must(err)
}

func (o *office) message(form, id string, ago time.Duration, fields map[string]string) store.Submission {
	o.t.Helper()
	raw, err := json.Marshal(fields)
	o.must(err)
	return store.Submission{ID: id, FormID: form, RawData: string(raw), IP: "203.0.113.5", CreatedAt: noon.Add(-ago)}
}

func (o *office) accepts(s *store.Store, form, id string, ago time.Duration, fields map[string]string) {
	o.t.Helper()
	out, err := s.TakeSubmission(o.message(form, id, ago, fields), store.NoLimit())
	o.must(err)
	if out != store.InInbox {
		o.t.Fatalf("the message %s is %q", id, out)
	}
}

// because is why a message is held.
var because = []store.SpamSignal{{Check: screen.CheckExtraLinks, Field: "website", Match: "http://links.example", Weight: 4}}

func (o *office) holds(s *store.Store, form, id string, ago time.Duration, fields map[string]string, a store.Allowance) store.Outcome {
	o.t.Helper()
	out, err := s.TakeHeldSubmission(o.message(form, id, ago, fields), 9, 5, because, a)
	o.must(err)
	return out
}

func (o *office) joins(s *store.Store, list, id, email string, ago time.Duration, fields map[string]string) {
	o.t.Helper()
	raw, err := json.Marshal(fields)
	o.must(err)
	_, err = s.TakeEntry(store.WaitlistEntry{ID: id, WaitlistID: list, Email: email, RawData: string(raw), IP: "203.0.113.6", CreatedAt: noon.Add(-ago)}, store.NoLimit())
	o.must(err)
}

// ---- the file ----

// file is what somebody has who opened the zip.
type file struct {
	t     testing.TB
	names []string
	all   map[string]string
}

// takes makes the file of Acme.
func (o *office) takes() *file {
	o.t.Helper()
	var got bytes.Buffer
	if err := takeout.Write(context.Background(), &got, o.Main, o.acme, o.own); err != nil {
		o.t.Fatalf("PAY-AC34 the file can't be made: %v", err)
	}
	return opened(o.t, got.Bytes())
}

func opened(t testing.TB, content []byte) *file {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatalf("PAY-AC34 what was made is no zip: %v", err)
	}
	f := &file{t: t, all: map[string]string{}}
	for _, one := range z.File {
		if one.NonUTF8 {
			t.Errorf("PAY-AC34 the name %q is not said to be UTF-8, so another computer reads it as something else", one.Name)
		}
		r, err := one.Open()
		if err != nil {
			t.Fatal(err)
		}
		words, err := io.ReadAll(r) // it fails where the content is not what its sum says
		if err != nil {
			t.Fatalf("PAY-AC34 %q in the file: %v", one.Name, err)
		}
		if _, twice := f.all[one.Name]; twice {
			t.Errorf("PAY-AC34 %q is in the file twice", one.Name)
		}
		f.names = append(f.names, one.Name)
		f.all[one.Name] = string(words)
	}
	slices.Sort(f.names)
	return f
}

// hasNone fails when one of these is anywhere in the file, in the name of a part of it too.
func (f *file) hasNone(item string, any ...string) {
	f.t.Helper()
	for _, one := range any {
		if one == "" {
			f.t.Fatal("this looks for nothing")
		}
		for _, name := range f.names {
			if strings.Contains(strings.ToLower(name+"\n"+f.all[name]), strings.ToLower(one)) {
				f.t.Errorf("%s %q stands in %s", item, one, name)
			}
		}
	}
}

// sheet is one part of the file as a spreadsheet shows it.
type sheet struct {
	t      testing.TB
	name   string
	fixed  int // how many columns it has whatever is in it
	header []string
	rows   [][]string
}

const mark = "\ufeff" // that this is UTF-8, without which a spreadsheet shows other letters

func (f *file) sheet(name string) sheet {
	f.t.Helper()
	words, there := f.all[name]
	if !there {
		f.t.Fatalf("PAY-AC34 there is no %q in the file, but %q", name, f.names)
	}
	words, marked := strings.CutPrefix(words, mark)
	if !marked {
		f.t.Errorf("PAY-AC34 %s does not say that it is UTF-8", name)
	}
	all, err := csv.NewReader(strings.NewReader(words)).ReadAll() // which refuses rows of other lengths
	if err != nil || len(all) == 0 {
		f.t.Fatalf("PAY-AC34 %s is no table: %d rows, %v", name, len(all), err)
	}
	kind := name
	if folder, _, in := strings.Cut(name, "/"); in {
		kind = folder + "/"
	}
	want := columns[kind]
	if len(want) == 0 {
		f.t.Fatalf("nobody said which columns %s has", name)
	}
	if len(all[0]) < len(want) || !slices.Equal(all[0][:len(want)], want) {
		f.t.Fatalf("PAY-AC34 %s has the columns %.300q, want %q first", name, all[0], want)
	}
	return sheet{f.t, name, len(want), all[0], all[1:]}
}

// cell is what stands in a row in one of the columns that a sheet always has.
func (s sheet) cell(row []string, column string) string {
	s.t.Helper()
	i := slices.Index(s.header[:s.fixed], column)
	if i < 0 {
		s.t.Fatalf("%s has no column %q", s.name, column)
	}
	return row[i]
}

// field is what stands in a row for a field of the form.
func (s sheet) field(row []string, name string) string {
	s.t.Helper()
	i := slices.Index(s.header[s.fixed:], name)
	if i < 0 {
		s.t.Errorf("PAY-AC34 %s has no column for the field %q", s.name, name)
		return ""
	}
	return row[s.fixed+i]
}

// row is the one with this in a column.
func (s sheet) row(column, is string) []string {
	s.t.Helper()
	var found [][]string
	for _, row := range s.rows {
		if s.cell(row, column) == is {
			found = append(found, row)
		}
	}
	if len(found) != 1 {
		s.t.Fatalf("PAY-AC34 %s has %d rows whose %s is %q, want one: %.600q", s.name, len(found), column, is, s.rows)
	}
	return found[0]
}

// all are what stands in one column, from the first row on.
func (s sheet) all(column string) (cells []string) {
	s.t.Helper()
	for _, row := range s.rows {
		cells = append(cells, s.cell(row, column))
	}
	return cells
}

// of is the sheet that belongs to a form or a waitlist, as the list of them names it.
func (f *file) of(list, id, column string) sheet {
	f.t.Helper()
	s := f.sheet(list)
	return f.sheet(s.cell(s.row("id", id), column))
}

func (f *file) messages(form string) sheet {
	f.t.Helper()
	return f.of("forms.csv", form, "messages_file")
}
func (f *file) held(form string) sheet { f.t.Helper(); return f.of("forms.csv", form, "held_file") }
func (f *file) people(list string) sheet {
	f.t.Helper()
	return f.of("waitlists.csv", list, "people_file")
}

// says fails unless what is said about the file has each of these lines.
func (f *file) says(item string, lines ...string) {
	f.t.Helper()
	got := strings.Split(strings.ReplaceAll(f.all["about.txt"], "\r\n", "\n"), "\n")
	for _, line := range lines {
		if !slices.Contains(got, line) {
			f.t.Errorf("%s about.txt has no line %q: %q", item, line, got)
		}
	}
}

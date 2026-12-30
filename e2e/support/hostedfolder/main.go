// Command hostedfolder fills an empty folder with what the hosted service keeps, for the
// browser tests: people, organizations with their members, forms and messages. It reads
// what to make as JSON and writes what it made as JSON. support/hosted.ts calls it, before
// the program starts on the folder. It is in no program.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// asked is the folder that a test wants. support/hosted.ts says what each part is.
type asked struct {
	Passphrase    string
	Limits        limits
	Organizations []struct {
		Name    string
		Members []struct{ Email, Role string }
		Forms   []struct {
			ID, Name              string
			Messages, Held, Tells []string
			Waits                 []waits
			CameIn                int
		}
		Waitlists []struct {
			ID, Name string
			People   []string
			Waits    []waits
		}
	}
	Alone   []string // people who are in none
	Terms   string   // the version of the terms that everybody has accepted
	Earlier []string // but for these, who accepted one from long before
}

// accepted is the version of the terms that somebody has accepted.
func (a asked) accepted(email string) string {
	if slices.Contains(a.Earlier, email) {
		return "2020-01-01"
	}
	return a.Terms
}

// waits are some that came so many days ago when the month was full.
type waits struct{ DaysAgo, Many int }

// each does something for every one of them, the oldest first: its number, when it came, and
// the allowance of a month without any room.
func each(all []waits, do func(n int, at time.Time, full store.Allowance) error) error {
	n := 0
	for _, w := range all {
		at := time.Now().UTC().AddDate(0, 0, -w.DaysAgo)
		for range w.Many {
			n++
			if err := do(n, at, store.Allow(at, 0, 0, 14)); err != nil {
				return err
			}
		}
	}
	return nil
}

// limits are those of the one plan there is.
type limits struct {
	Forms, Users, Messages, HeldDays, Emails int
	Agents, Twenty, Freebie, OwnName         bool
}

// made is what a test needs to know of it.
type made struct {
	Organizations map[string]string `json:"organizations"` // id by name
	Sessions      map[string]string `json:"sessions"`      // of a browser that is signed in, by email
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "hostedfolder:", err)
		os.Exit(1)
	}
}

func run(args []string) (err error) {
	if len(args) != 1 {
		return errors.New("usage: hostedfolder <folder>, with what to make as JSON on the standard input")
	}
	var want asked
	in := json.NewDecoder(os.Stdin)
	in.DisallowUnknownFields()
	if err := in.Decode(&want); err != nil {
		return fmt.Errorf("what to make: %w", err)
	}
	main, err := service.Open(args[0])
	if err != nil {
		return err
	}
	all := orgs.New(orgs.Options{Dir: args[0], Limits: orgs.Usual, Work: new(underway.Work)})
	defer func() { err = errors.Join(err, all.Close(), main.Close()) }()
	f := folder{want.accepted, main, all, want.Passphrase, made{map[string]string{}, map[string]string{}}, map[string]access.User{}}
	if err := f.fill(want); err != nil {
		return err
	}
	// What waits stays for a test to find. The service lets in what there is room for as it
	// starts: in the round, where none was done lately, and at whoever had a plan set.
	if err := main.RoundDone(time.Now()); err != nil {
		return err
	}
	noted, err := main.ToLookAt()
	if err != nil {
		return err
	}
	for _, look := range noted {
		if err := main.LookedAt(look); err != nil {
			return err
		}
	}
	return json.NewEncoder(os.Stdout).Encode(f.made)
}

type folder struct {
	accepted   func(email string) string
	main       *service.Main
	orgs       *orgs.Orgs
	passphrase string
	made       made
	people     map[string]access.User
}

// The plans: a new organization is on the first, of which one person has one, and is moved
// to the other, which allows the same.
const first, other = "first", "other"

func (f *folder) fill(want asked) error {
	for _, id := range []string{first, other} {
		l, name := want.Limits, strings.ToUpper(id[:1])+id[1:]
		if _, err := f.main.SetPlan(id, service.PlanChange{Name: &name, First: id == first, Change: plan.Change{Forms: &l.Forms, Users: &l.Users,
			Messages: &l.Messages, HeldDays: &l.HeldDays, Emails: &l.Emails, Agents: &l.Agents,
			Twenty: &l.Twenty, Freebie: &l.Freebie, OwnName: &l.OwnName}}); err != nil {
			return err
		}
	}
	for _, email := range want.Alone {
		if _, err := f.person(email); err != nil {
			return err
		}
	}
	for _, o := range want.Organizations {
		if len(o.Members) == 0 || o.Members[0].Role != string(service.Owner) {
			return fmt.Errorf("%s: the first member has to be an owner", o.Name)
		}
		owner, err := f.person(o.Members[0].Email)
		if err != nil {
			return err
		}
		one, err := f.main.CreateOrganization(o.Name, owner.ID)
		if err != nil {
			return err
		}
		if err := errors.Join(f.main.PutOnPlan(one.ID, other), f.orgs.Make(one.ID)); err != nil {
			return err
		}
		f.made.Organizations[o.Name] = one.ID
		for _, m := range o.Members[1:] {
			if err := f.joins(one.ID, owner, m.Email, service.Role(m.Role)); err != nil {
				return err
			}
		}
		// The address goes first, as in the program: a form without one is found by nobody.
		for _, form := range o.Forms {
			if err := f.main.AddAddress(one.ID, service.AForm, form.ID); err != nil {
				return err
			}
		}
		for _, list := range o.Waitlists {
			if err := f.main.AddAddress(one.ID, service.AWaitlist, list.ID); err != nil {
				return err
			}
		}
		if err := f.orgs.Use(context.Background(), one.ID, func(at *orgs.Org) error {
			for _, form := range o.Forms {
				if err := fillForm(at.Store, store.Form{ID: form.ID, Name: form.Name, EmailTo: strings.Join(form.Tells, ", ")}, form.Messages, form.Held); err != nil {
					return err
				}
				if err := each(form.Waits, func(n int, came time.Time, full store.Allowance) error {
					_, err := at.Store.TakeSubmission(store.Submission{ID: fmt.Sprint(form.ID, "-waits-", n), FormID: form.ID, CreatedAt: came,
						RawData: `{"name":"Wanda Waits","message":"One that waits"}`}, full)
					return err
				}); err != nil {
					return err
				}
				if form.CameIn > 0 { // as when there is more room, which lets the oldest in
					if _, err := at.Store.ReleaseWaiting(store.Allow(time.Now(), form.CameIn, 0, 14)); err != nil {
						return err
					}
				}
			}
			for _, list := range o.Waitlists {
				if err := at.Store.CreateWaitlist(store.Waitlist{ID: list.ID, Name: list.Name}); err != nil {
					return err
				}
				for n, email := range list.People {
					if _, err := at.Store.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint(list.ID, "-", n+1), WaitlistID: list.ID, Email: email, RawData: "{}"}, store.NoLimit()); err != nil {
						return err
					}
				}
				if err := each(list.Waits, func(n int, came time.Time, full store.Allowance) error {
					_, err := at.Store.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint(list.ID, "-waits-", n), WaitlistID: list.ID,
						Email: fmt.Sprintf("wanda%d@waits.example", n), RawData: "{}", CreatedAt: came}, full)
					return err
				}); err != nil {
					return err
				}
			}
			return full(at.Store, want.Limits.Messages)
		}); err != nil {
			return err
		}
	}
	return nil
}

// full has the messages of each month used up in which something began to wait, and of this one,
// as they were when it did. So what waits still waits when the service does its nightly round
// while a test runs.
func full(s *store.Store, messages int) error {
	days, err := s.Waiting(access.AllForms())
	if err != nil || len(days) == 0 {
		return err
	}
	months := []string{plan.Month(time.Now())}
	for _, day := range days {
		months = append(months, plan.Month(day.Came))
	}
	for _, month := range months {
		if _, err := s.DB().Exec(`INSERT INTO tally (month, accepted, held) VALUES (?, ?, 0)
			ON CONFLICT (month) DO UPDATE SET accepted = max(accepted, excluded.accepted)`, month, messages); err != nil {
			return fmt.Errorf("a full %s: %w", month, err)
		}
	}
	return nil
}

// person is the account with this email, made when there is none yet.
func (f *folder) person(email string) (access.User, error) {
	if u, ok := f.people[email]; ok {
		return u, nil
	}
	u, err := f.main.CreateAccount(email, f.passphrase, f.accepted(email))
	if err != nil {
		return u, err
	}
	f.people[email] = u
	f.made.Sessions[email], err = f.main.CreateSession(u, 365*24*time.Hour) // a test may set the clock
	return u, err
}

func (f *folder) joins(organization string, owner access.User, email string, role service.Role) error {
	who, err := f.person(email)
	if err != nil {
		return err
	}
	link, _, err := f.main.CreateInvite(service.Invite{Organization: organization, Email: email, Role: role, By: owner.ID, Until: time.Now().Add(time.Hour)})
	if err != nil {
		return err
	}
	_, err = f.main.Join(link, who.ID)
	return err
}

// fillForm makes a form with its messages, the first of which is the newest.
func fillForm(s *store.Store, f store.Form, messages, held []string) error {
	id := f.ID
	if err := s.CreateForm(f); err != nil {
		return err
	}
	message := func(id, form, text string, ago int) (store.Submission, error) {
		data, err := json.Marshal(map[string]string{"name": "Jane Doe", "message": text})
		return store.Submission{ID: id, FormID: form, RawData: string(data), IP: "203.0.113.5",
			CreatedAt: time.Now().UTC().Add(-time.Duration(ago) * time.Minute), HeldThreshold: screen.DefaultThreshold}, err
	}
	for n, text := range messages {
		sub, err := message(fmt.Sprint(id, "-", n+1), id, text, n+1)
		if err == nil {
			_, err = s.TakeSubmission(sub, store.NoLimit())
		}
		if err != nil {
			return err
		}
	}
	for n, text := range held {
		sub, err := message(fmt.Sprint(id, "-held-", n+1), id, text, n+1)
		if err == nil {
			_, err = s.TakeHeldSubmission(sub, 8, screen.DefaultThreshold, []store.SpamSignal{{Check: screen.CheckMarkup, Field: "message", Match: "[url=", Weight: 8}}, store.NoLimit())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/setup"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
)

// The step "Add to a waitlist": the person of a message goes on the list that the step names,
// and gets its confirmation. Both are one run, tried again until both are done.

// WaitlistStepStore is what the step needs of the data.
type WaitlistStepStore interface {
	GetWaitlist(id string) (store.Waitlist, error)
	TakeEntry(e store.WaitlistEntry, a store.Allowance) (store.Joined, error)
	EntryOf(waitlistID, email string) (store.WaitlistEntry, error)
	LeaveKey(waitlistID, email string) (string, error)
}

// WaitlistDoer does the steps of this kind.
type WaitlistDoer struct {
	Store WaitlistStepStore
	Mail  ConfirmationMailer // nil where there is no mail server
	Site  string             // where the link to leave leads
	// Foot is the foot of an email to a waitlist (letter.Foot); nil adds none.
	Foot func(*letter.Letter) error
}

// What a step says of a person, beside the words of why it was not done.
const (
	alreadyOnList  = "Already on the list"
	noConfirmed    = ", without a confirmation"
	waitlistIsGone = setup.WaitlistGone
)

// Do implements steps.Doer.
func (d WaitlistDoer) Do(ctx context.Context, run store.Run, m runs.Message) runs.Outcome {
	list, err := d.Store.GetWaitlist(run.Target)
	if err != nil {
		return d.failedAt(run.Target, err)
	}
	email := ""
	if m.AddressField != "" {
		if typed, ok := listAddress(strings.TrimSpace(m.Data[m.AddressField])); ok {
			email = typed
		}
	}
	if email == "" {
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyNoAddress, Said: "No email address"}
	}
	data := map[string]string{}
	if name := sender.NameTyped(m.Data); name != "" {
		data["name"] = name
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return runs.Outcome{Is: runs.Failed, Said: "It was not taken", Err: err}
	}
	id := store.EntryByRun(run.ID, list.ID)
	joined, err := d.Store.TakeEntry(store.WaitlistEntry{ID: id, WaitlistID: list.ID, Email: email,
		RawData: string(raw), IP: m.IP, By: store.AStep}, store.Allowance{})
	switch {
	case err != nil:
		return d.failedAt(list.ID, err)
	case joined.Left:
		return leftTheList()
	case joined.TakenOff:
		return runs.Outcome{Is: runs.LeftOut, Why: store.WhyTakenOff, Said: "Removed from the list"}
	}
	entry, err := d.Store.EntryOf(list.ID, email)
	if errors.Is(err, store.ErrNotFound) {
		return d.unlisted(list.ID)
	}
	if err != nil {
		return d.failedAt(list.ID, err)
	}
	// One that an earlier try of this run made still gets its confirmation.
	if joined.Already && entry.ID != id {
		return runs.Outcome{Is: runs.Done, Said: alreadyOnList, Nothing: true}
	}
	said := fmt.Sprintf("Number %d on the list", joined.Position)
	switch {
	case list.ConfirmSubject == "":
		return runs.Outcome{Is: runs.Done, Said: said, Nothing: true}
	case d.Mail == nil:
		return runs.Outcome{Is: runs.Done, Said: said + noConfirmed, Nothing: true}
	}
	key, err := d.Store.LeaveKey(list.ID, entry.Email)
	if errors.Is(err, store.ErrNotFound) {
		return d.unlisted(list.ID)
	}
	if err != nil {
		return d.failedAt(list.ID, err) // no confirmation goes without its link
	}
	return d.handOver(ctx, list, entry, joined.Position, key, said, m)
}

// handOver has the confirmation sent, and gives what came of the step.
func (d WaitlistDoer) handOver(ctx context.Context, list store.Waitlist, entry store.WaitlistEntry, position int, key, said string, m runs.Message) runs.Outcome {
	err := Confirm(footed(lettersWithin(ctx, d.Mail), d.Foot), list, entry.Email, sender.NameTyped(entry.Data), position,
		letter.LeaveAt(d.Site, list.ID, key))
	var until *HeldBackFor
	switch {
	case errors.Is(err, ErrLeftOut):
		return runs.Outcome{Is: runs.Done, Said: said + noConfirmed, Nothing: true}
	case errors.Is(err, ErrHeldBack):
		out := runs.Outcome{Is: runs.NotYet, Said: "Whether it may be sent can't be said"}
		if errors.As(err, &until) {
			out.After = func() { until.Owed(Waiting{ID: m.ID, Came: m.CreatedAt}) }
		}
		return out
	}
	out := runs.Result(err)
	out.To = entry.Email
	if out.Is == runs.Done {
		out.Said = said
	}
	return out
}

func leftTheList() runs.Outcome {
	return runs.Outcome{Is: runs.LeftOut, Why: store.WhyLeft, Said: "Left the list"}
}

// unlisted is of a person who was on a list just now and is not: the list went, or they did.
func (d WaitlistDoer) unlisted(list string) runs.Outcome {
	if _, err := d.Store.GetWaitlist(list); err != nil {
		return d.failedAt(list, err)
	}
	return leftTheList()
}

// failedAt is of a try that the data stopped. A list that is gone does not come back, so no
// further try is made.
func (d WaitlistDoer) failedAt(list string, err error) runs.Outcome {
	if !errors.Is(err, store.ErrNotFound) {
		if _, gone := d.Store.GetWaitlist(list); !errors.Is(gone, store.ErrNotFound) {
			return runs.Outcome{Is: runs.Failed, Said: "It was not taken", Err: err}
		}
	}
	return runs.Outcome{Is: runs.Refused, Said: waitlistIsGone}
}

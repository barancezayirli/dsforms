package ownermcp

// The tools that stop an organization and start it again, and give it other limits (LCH-R11).

import (
	"context"
	"errors"
	"time"

	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type suspendIn struct {
	ID     string `json:"id" jsonschema:"the id of the organization"`
	Reason string `json:"reason" jsonschema:"why, in plain words: its owners are sent it by email, so no link, address or domain"`
}

type deedOut struct {
	ID        string `json:"id"`
	Changed   bool   `json:"changed" jsonschema:"false where it was so already"`
	Suspended bool   `json:"suspended"`
}

type setLimits struct {
	Forms    *int  `json:"forms,omitempty"`
	Users    *int  `json:"users,omitempty"`
	Messages *int  `json:"messages,omitempty" jsonschema:"messages of one month"`
	HeldDays *int  `json:"held_days,omitempty" jsonschema:"days a held message is kept"`
	Emails   *int  `json:"emails,omitempty" jsonschema:"emails of one month"`
	Agents   *bool `json:"agents,omitempty"`
	Twenty   *bool `json:"twenty,omitempty"`
	Freebie  *bool `json:"freebie,omitempty"`
	OwnName  *bool `json:"own_name,omitempty"`
}

type setLimitsIn struct {
	ID      string    `json:"id" jsonschema:"the id of the organization"`
	Limits  setLimits `json:"limits" jsonschema:"the limits to set; what is left out is as the plan has it, also where it was another before"`
	LastDay string    `json:"last_day" jsonschema:"the last day they hold, as YYYY-MM-DD in UTC, tomorrow at the earliest"`
	Note    string    `json:"why" jsonschema:"a note for whoever runs the service"`
	Drop    bool      `json:"drop_others,omitempty" jsonschema:"true to take away the other limits that it has now and that aren't given again: only where the person you work for has said that these go"`
}

type setLimitsOut struct {
	ID      string `json:"id"`
	Limits  limits `json:"limits"`
	LastDay string `json:"last_day"`
}

// wouldLose says which limits a call would take away, and how to keep them or not. Of those that can't be read
// nothing is said.
func wouldLose(lost *service.OtherLimitsError) error {
	if lost.Unreadable != nil {
		return refusal("It has other limits that can't be read, so nobody can say what would be lost. Set drop_others to take them away, " +
			"only where the person you work for has said that these go.")
	}
	return refusal("It already has other limits: " + sqlfile.List(lost.Lost.Named()) + " until " + lost.LastDay.UTC().Format(time.DateOnly) +
		". Name them again to keep them, or set drop_others." +
		" All of them then end on the last_day that you give: if that is another day, tell the person first.")
}

func (s *Server) stopTools(srv *mcp.Server) {
	change := mcpserver.Mutating()
	add(srv, "suspend_organization", "Suspend an organization: it takes in nothing, sends nothing and is charged "+
		"nothing until it is restored. Nothing of it is deleted. Its owners are sent the reason by email."+inShort, change,
		func(ctx context.Context, in suspendIn) (deedOut, error) {
			use := callOf(ctx)
			changed, err := s.main.Suspend(in.ID, in.Reason, use.by)
			use.logged = wrote(err)
			return deedOut{ID: in.ID, Changed: changed, Suspended: true}, err
		})
	add(srv, "restore_organization", "Open a suspended organization again, as it was. Its owners are told by email that it is open again."+inShort, change,
		func(ctx context.Context, in oneIn) (deedOut, error) {
			use := callOf(ctx)
			changed, err := s.main.Restore(in.ID, use.by)
			use.logged = wrote(err)
			return deedOut{ID: in.ID, Changed: changed}, err
		})
	add(srv, "set_limits", "Set other limits for an organization than usual, until a last day. It replaces the other limits "+
		"that were set before, so give those again that are to stay: where one would be lost it is refused, and says which. To end them early, set them again with a new last day. Give only the limits that are meant to "+
		"differ from the plan: get_organization has those of its own apart, in other_limits."+inShort, change,
		func(ctx context.Context, in setLimitsIn) (setLimitsOut, error) {
			use := callOf(ctx)
			to := in.Limits
			asked := plan.Change(to)
			last, err := time.Parse(time.DateOnly, in.LastDay)
			switch {
			case err != nil || !last.After(s.now().UTC()):
				return setLimitsOut{}, refusal("last_day has to be a day as YYYY-MM-DD, tomorrow or later (UTC)")
			case sender.Blank(in.Note):
				return setLimitsOut{}, refusal("why is needed")
			case asked == (plan.Change{}):
				return setLimitsOut{}, refusal("no limit is named")
			}
			e, err := plan.NewException(asked, last)
			if err != nil {
				return setLimitsOut{}, refusal(err.Error())
			}
			if err := s.main.SetLimits(service.Exception{Organization: in.ID, Exception: e, Why: in.Note}, in.Drop, use.by, words["set_limits"]); err != nil {
				var lost *service.OtherLimitsError
				if errors.As(err, &lost) {
					err = wouldLose(lost)
				}
				return setLimitsOut{}, err
			}
			use.logged = true
			// The line says it is done, so the answer says so too, also where what it may now can't be read.
			is, err := s.main.Look(in.ID)
			if err != nil {
				return setLimitsOut{}, refusal("the limits are set; what holds now could not be read, so ask get_organization")
			}
			return setLimitsOut{ID: in.ID, Limits: limitsOf(is.Limits), LastDay: in.LastDay}, nil
		})
}

package ownermcp

// The tools that look (LCH-R10).

import (
	"context"
	"time"

	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// add is one tool: what it answers, or the words it says no with.
func add[In, Out any](srv *mcp.Server, name, description string, annotations *mcp.ToolAnnotations, does func(context.Context, In) (Out, error)) {
	mcp.AddTool(srv, &mcp.Tool{Name: name, Description: description, Annotations: annotations},
		func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
			out, err := does(ctx, in)
			if err != nil {
				var none Out
				return nil, none, told(err)
			}
			return nil, out, nil
		})
}

// day is a day as the tools say it, "" for none.
func day(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.DateOnly)
}

type findIn struct {
	Find  string `json:"find,omitempty" jsonschema:"a part of what to search for, in any capitals; left out for all"`
	After string `json:"after,omitempty" jsonschema:"the next of the page before; left out for the first page"`
}

type findOrganizationsIn struct {
	findIn
	Form       string `json:"form,omitempty" jsonschema:"the id of a form, or its whole address; goes alone"`
	OverALimit bool   `json:"over_a_limit,omitempty" jsonschema:"true for only those that use more than a limit of theirs"`
}

type overLimit struct {
	Limit string `json:"limit"`
	Used  int    `json:"used"`
	Of    int    `json:"of"`
}

func overOf(rooms []plan.Room) []overLimit {
	over := []overLimit{}
	for _, r := range rooms {
		over = append(over, overLimit{Limit: string(r.Limit), Used: r.Used, Of: r.Of})
	}
	return over
}

type found struct {
	ID             string      `json:"id"`
	Name           Quoted      `json:"name"`
	Made           string      `json:"made"`
	Plan           string      `json:"plan"`
	PlanIs         string      `json:"plan_is"`
	PaysExtras     bool        `json:"pays_extras"`
	PaymentMissing bool        `json:"payment_missing"`
	People         int         `json:"people"`
	Suspended      bool        `json:"suspended"`
	Over           []overLimit `json:"over"`
}

func foundOf(o service.FoundOrganization) found {
	return found{ID: o.ID, Name: Quote(o.Name), Made: day(o.Made), Plan: o.Plan, PlanIs: o.PlanIs, PaysExtras: o.PaysExtras,
		PaymentMissing: o.PaymentMissing, People: o.People, Suspended: o.Suspended, Over: overOf(o.Over)}
}

type findOrganizationsOut struct {
	Organizations []found `json:"organizations"`
	Total         int     `json:"total"`
	Next          string  `json:"next"`
}

type account struct {
	ID            string   `json:"id"`
	Email         Quoted   `json:"email"`
	Since         string   `json:"since"`
	Confirmed     bool     `json:"confirmed"`
	Organizations []string `json:"organizations"`
}

type findAccountsOut struct {
	Accounts []account `json:"accounts"`
	Total    int       `json:"total"`
	Next     string    `json:"next"`
}

type numbers struct {
	SignUps            int `json:"sign_ups"`
	OrganizationsInUse int `json:"organizations_in_use"`
	Messages           int `json:"messages"`
	Held               int `json:"held"`
	FailedSteps        int `json:"failed_steps"`
	FailedPayments     int `json:"failed_payments"`
}

func numbersOf(n service.Numbers) numbers { return numbers(n) }

type statusOut struct {
	Day       string  `json:"day"`
	Month     string  `json:"month"`
	Today     numbers `json:"today"`
	LastDays  numbers `json:"last_7_days"`
	ThisMonth numbers `json:"this_month"`
}

type heldMuch struct {
	ID       string `json:"id"`
	Messages int    `json:"messages"`
	Held     int    `json:"held"`
}

type refusedBy struct {
	ID        string `json:"id"`
	Addresses int    `json:"addresses"`
}

type madeMany struct {
	ID            string `json:"id"`
	FormsInAnHour int    `json:"forms_in_an_hour"`
}

type misuseOut struct {
	Days             int         `json:"days"`
	MostHeld         []heldMuch  `json:"most_held"`
	RefusedAddresses []refusedBy `json:"refused_addresses"`
	ManyForms        []madeMany  `json:"many_forms"`
}

type limits struct {
	Forms    int  `json:"forms"`
	Users    int  `json:"users"`
	Messages int  `json:"messages"`
	HeldDays int  `json:"held_days"`
	Emails   int  `json:"emails"`
	Agents   bool `json:"agents"`
	Twenty   bool `json:"twenty"`
	Freebie  bool `json:"freebie"`
	OwnName  bool `json:"own_name"`
}

func limitsOf(p plan.Plan) limits {
	return limits{Forms: p.Forms, Users: p.Users, Messages: p.Messages, HeldDays: p.HeldDays, Emails: p.Emails,
		Agents: p.Agents, Twenty: p.Twenty, Freebie: p.Freebie, OwnName: p.OwnName}
}

type owner struct {
	ID    string `json:"id"`
	Email Quoted `json:"email"`
}

type month struct {
	Messages int `json:"messages"`
	Held     int `json:"held"`
	Emails   int `json:"emails"`
}

// otherLimits are those that an organization has in place of its plan's, and no other.
type otherLimits struct {
	setLimits
	LastDay string `json:"last_day"`
}

type organizationOut struct {
	ID                  string       `json:"id"`
	Name                Quoted       `json:"name"`
	Made                string       `json:"made"`
	Plan                string       `json:"plan"`
	PlanIs              string       `json:"plan_is"`
	PaysExtras          bool         `json:"pays_extras"`
	People              int          `json:"people"`
	Suspended           bool         `json:"suspended"`
	Owners              []owner      `json:"owners"`
	Forms               int          `json:"forms"`
	Waitlists           int          `json:"waitlists"`
	ThisMonth           month        `json:"this_month"`
	Limits              limits       `json:"limits"`
	OtherLimits         *otherLimits `json:"other_limits"`
	Over                []overLimit  `json:"over"`
	SuspendedSince      string       `json:"suspended_since"`
	SuspendedWhy        string       `json:"suspended_why"`
	PaymentMissingSince string       `json:"payment_missing_since"`
}

type oneIn struct {
	ID string `json:"id" jsonschema:"the id of the organization, as find_organizations gives it"`
}

func (s *Server) lookTools(srv *mcp.Server) {
	read := mcpserver.ReadOnly()
	add(srv, "find_organizations", "Find organizations by a part of their name or of a member's email, ordered by name, "+
		"50 to a page. With \"form\" it is the one that a form is of, and with \"over_a_limit\" only those that use more "+
		"than a limit allows, each limit in \"over\" (held messages count toward none). \"plan_is\" says how the plan is "+
		"had: free (a plan without a price), paid, or given to them for nothing. \"unreadable\" is one whose plan or limits "+
		"can't be read, so nobody can say what it may: it is in every list, also of those over a limit.", read, func(_ context.Context, in findOrganizationsIn) (findOrganizationsOut, error) {
		out := findOrganizationsOut{Organizations: []found{}}
		if !sender.Blank(in.Form) {
			if in.Find != "" || in.After != "" || in.OverALimit {
				return out, refusal("a form goes alone: leave find, after and over_a_limit out")
			}
			o, err := s.byForm(in.Form)
			if err != nil {
				return out, err
			}
			out.Organizations, out.Total = append(out.Organizations, foundOf(o)), 1
			return out, nil
		}
		find := s.main.FindOrganizations
		if in.OverALimit {
			find = s.main.FindOver
		}
		page, total, next, err := find(in.Find, in.After)
		out.Total, out.Next = total, next
		for _, o := range page {
			out.Organizations = append(out.Organizations, foundOf(o))
		}
		return out, err
	})
	add(srv, "find_accounts", "Find accounts by a part of their email, ordered by email, 50 to a page, with the "+
		"organizations each is in. Also accounts that wait to be confirmed.", read, func(_ context.Context, in findIn) (findAccountsOut, error) {
		page, total, next, err := s.main.FindAccounts(in.Find, in.After)
		out := findAccountsOut{Accounts: []account{}, Total: total, Next: next}
		for _, a := range page {
			out.Accounts = append(out.Accounts, account{ID: a.ID, Email: QuoteAddress(a.Email), Since: day(a.Since),
				Confirmed: a.Confirmed, Organizations: append([]string{}, a.Organizations...)})
		}
		return out, err
	})
	add(srv, "service_status", "How the service is doing today, in the last 7 days (today and the six before) and this month, by UTC days: sign-ups, organizations "+
		"that a message came to, messages (with the held ones), held messages, steps that failed for good and payments "+
		"that failed, each on its day, also when paid since.", read, func(context.Context, struct{}) (statusOut, error) {
		d, err := s.main.HowItIs()
		return statusOut{Day: d.Day, Month: d.Month, Today: numbersOf(d.Today), LastDays: numbersOf(d.LastDays), ThisMonth: numbersOf(d.ThisMonth)}, err
	})
	add(srv, "look_for_misuse", "Who may misuse the service, by numbers of the last 30 days: the share of held "+
		"messages (only organizations with at least 10 messages of which half or more were held), how many addresses a mail server refused emails for, and the most "+
		"forms made within one hour (5 or more).", read, func(context.Context, struct{}) (misuseOut, error) {
		is, err := s.main.MayMisuse()
		out := misuseOut{Days: service.MisuseDays, MostHeld: []heldMuch{}, RefusedAddresses: []refusedBy{}, ManyForms: []madeMany{}}
		for _, o := range is.MostHeld {
			out.MostHeld = append(out.MostHeld, heldMuch(o))
		}
		for _, o := range is.Refused {
			out.RefusedAddresses = append(out.RefusedAddresses, refusedBy(o))
		}
		for _, o := range is.ManyForms {
			out.ManyForms = append(out.ManyForms, madeMany{ID: o.ID, FormsInAnHour: o.Forms})
		}
		return out, err
	})
	add(srv, "get_organization", "One organization: who owns it, its plan and limits, what it uses this month, and "+
		"whether it is suspended or misses a payment. \"other_limits\" are those set for it apart, the rest comes from its "+
		"plan; it is null where none are.", read, func(_ context.Context, in oneIn) (organizationOut, error) {
		is, err := s.main.Look(in.ID)
		if err != nil {
			return organizationOut{}, err
		}
		f := foundOf(is.FoundOrganization)
		out := organizationOut{ID: f.ID, Name: f.Name, Made: f.Made, Plan: f.Plan, PlanIs: f.PlanIs, PaysExtras: f.PaysExtras,
			People: f.People, Suspended: f.Suspended, Over: f.Over,
			Owners: []owner{}, Forms: is.Forms, Waitlists: is.Waitlists,
			ThisMonth: month{Messages: is.Messages, Held: is.Held, Emails: is.Emails}, Limits: limitsOf(is.Limits),
			SuspendedSince: day(is.SuspendedSince), SuspendedWhy: is.SuspendedWhy,
			PaymentMissingSince: day(is.PaymentMissingSince)}
		if !is.LimitsLastDay.IsZero() {
			out.OtherLimits = &otherLimits{setLimits: setLimits(is.Other), LastDay: day(is.LimitsLastDay)}
		}
		for _, o := range is.Owners {
			out.Owners = append(out.Owners, owner{ID: o.ID, Email: QuoteAddress(o.Email)})
		}
		return out, nil
	})
}

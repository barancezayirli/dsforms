// Package roles says what each person may do in an organization of the hosted service:
// the table of planning/specs/organizations.md, §5a, written once. The pages and the
// tools of an agent ask it; it asks nothing itself.
package roles

import (
	"context"
	"slices"
)

// Role is what somebody is in one organization.
type Role string

const (
	Owner  Role = "owner"
	Admin  Role = "admin"
	Member Role = "member"
)

// All is every role, the owner first.
var All = []Role{Owner, Admin, Member}

// Action is one thing that somebody may do or not.
type Action string

const (
	// Read is reading messages, held ones and waitlists, and the numbers about them.
	Read Action = "read"
	// Mark is read, unread, spam and "Not spam".
	Mark Action = "mark"
	// Delete is deleting messages, held ones and sign-ups.
	Delete Action = "delete"
	// Export is taking messages or a waitlist out as a file.
	Export Action = "export"
	// Forms is making, changing and deleting forms, and their settings, which hold the
	// addresses of chats and notifications.
	Forms Action = "forms"
	// Waitlists is making, changing and deleting waitlists.
	Waitlists Action = "waitlists"
	// Rules is the filter rules, reading them too.
	Rules Action = "rules"
	// Send is sending to a waitlist, and what was sent.
	Send Action = "send"
	// People is inviting and removing people and changing their role, but for owners.
	People Action = "people"
	// Owners is the same for an owner, and making somebody one.
	Owners Action = "owners"
	// Name is the name of the organization.
	Name Action = "name"
	// SeePlan is looking at the plan and what is in use of it.
	SeePlan Action = "see-plan"
	// ChangePlan is changing it.
	ChangePlan Action = "change-plan"
	// OwnTokens is making and ending one's own access tokens and connected apps.
	OwnTokens Action = "own-tokens"
	// MembersTokens is ending those of a member.
	MembersTokens Action = "members-tokens"
	// AnyTokens is ending anyone's.
	AnyTokens Action = "any-tokens"
	// TakeAll is taking everything of the organization out as one file.
	TakeAll Action = "take-all"
	// DeleteOrganization is deleting the organization, with everything in it.
	DeleteOrganization Action = "delete-organization"
)

// Actions is every action, in the order of the table.
var Actions = []Action{Read, Mark, Delete, Export, Forms, Waitlists, Rules, Send, People, Owners, Name, SeePlan, ChangePlan,
	OwnTokens, MembersTokens, AnyTokens, TakeAll, DeleteOrganization}

// may is the table: who of the roles may do each action. An action that is not in it is
// nobody's.
var may = map[Action][]Role{
	Read:          {Owner, Admin, Member},
	Mark:          {Owner, Admin, Member},
	Delete:        {Owner, Admin},
	Export:        {Owner, Admin},
	Forms:         {Owner, Admin},
	Waitlists:     {Owner, Admin},
	Rules:         {Owner, Admin},
	Send:          {Owner, Admin},
	People:        {Owner, Admin},
	Owners:        {Owner},
	Name:          {Owner, Admin},
	SeePlan:       {Owner, Admin},
	ChangePlan:    {Owner},
	OwnTokens:     {Owner, Admin, Member},
	MembersTokens: {Owner, Admin},
	AnyTokens:     {Owner},
	TakeAll:       {Owner},

	DeleteOrganization: {Owner},
}

// Who is what somebody may do now. The zero value may do nothing.
type Who struct {
	role       Role
	everything bool
}

// As is somebody with a role. Whoever has one that is not there may do nothing.
func As(role Role) Who { return Who{role: role} }

// Everything is whoever signs in to a self-hosted install. It is given where the program
// is made, and never follows from a role that is missing.
func Everything() Who { return Who{everything: true} }

// Can says whether they may do this.
func (w Who) Can(a Action) bool { return w.everything || slices.Contains(may[a], w.role) }

// MayEnd says whether they may end a token or a connected app, and so see it: their own,
// where own says so, or that of somebody whose role is theirs.
func (w Who) MayEnd(own bool, theirs Role) bool {
	return w.Can(AnyTokens) || own && w.Can(OwnTokens) || theirs == Member && w.Can(MembersTokens)
}

type key struct{}

// With gives a request on with whoever asks.
func With(ctx context.Context, w Who) context.Context { return context.WithValue(ctx, key{}, w) }

// From is whoever asks, and somebody who may do nothing where nobody said who it is.
func From(ctx context.Context) Who {
	w, _ := ctx.Value(key{}).(Who)
	return w
}

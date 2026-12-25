package roles_test

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/roles"
)

// may is the table of planning/specs/organizations.md, §5a, line by line. What the roles
// package says is compared with it, so nothing here is taken from there.
var may = []struct {
	line                 string
	actions              []roles.Action
	owner, admin, member bool
}{
	{`Read messages, held ones and waitlists; mark; "Not spam"`, []roles.Action{roles.Read, roles.Mark}, true, true, true},
	{"Delete, export; forms, waitlists, rules, sending to a waitlist",
		[]roles.Action{roles.Delete, roles.Export, roles.Forms, roles.Waitlists, roles.Rules, roles.Send}, true, true, false},
	{"Invite and remove people, change roles", []roles.Action{roles.People}, true, true, false},
	{"Invite and remove people, change roles: an owner's", []roles.Action{roles.Owners}, true, false, false},
	{"Name of the organization", []roles.Action{roles.Name}, true, true, false},
	{"The plan: see it", []roles.Action{roles.SeePlan}, true, true, false},
	{"The plan: change it", []roles.Action{roles.ChangePlan}, true, false, false},
	{"Access tokens and connected apps: own ones", []roles.Action{roles.OwnTokens}, true, true, true},
	{"Access tokens and connected apps: end a member's", []roles.Action{roles.MembersTokens}, true, true, false},
	{"Access tokens and connected apps: end anyone's", []roles.Action{roles.AnyTokens}, true, false, false},
	{"Everything of the organization as one file (PAY-R20, PAY-AC35)", []roles.Action{roles.TakeAll}, true, false, false},
	{"Delete the organization (PAY-R21, PAY-AC36)", []roles.Action{roles.DeleteOrganization}, true, false, false},
}

func TestEachRoleMayDoWhatTheTableSays(t *testing.T) { // ORG-AC12
	t.Parallel()
	for _, row := range may {
		for role, want := range map[roles.Role]bool{roles.Owner: row.owner, roles.Admin: row.admin, roles.Member: row.member} {
			for _, action := range row.actions {
				if got := roles.As(role).Can(action); got != want {
					t.Errorf("ORG-AC12 %s: %s, may %s: %v, want %v", row.line, action, role, got, want)
				}
			}
		}
	}
}

// TestEveryActionStandsInTheTable: one that is added has to get its line in the spec, and
// one that nobody lists is asked of nobody.
func TestEveryActionStandsInTheTable(t *testing.T) { // ORG-AC12
	t.Parallel()
	var inTable []string
	for _, row := range may {
		for _, action := range row.actions {
			inTable = append(inTable, string(action))
		}
	}
	var listed []string
	for _, action := range roles.Actions {
		listed = append(listed, string(action))
	}
	written := slices.Sorted(maps.Values(astcheck.Constants(t, ".", "Action")))
	slices.Sort(inTable)
	slices.Sort(listed)
	if !slices.Equal(listed, inTable) || !slices.Equal(listed, written) {
		t.Errorf("ORG-AC12 Actions has %q, the constants are %q, and the table of the spec has %q", listed, written, inTable)
	}
}

func TestWhoeverHasNoRoleMayDoNothing(t *testing.T) { // ORG-AC12, E15
	t.Parallel()
	nobody := map[string]roles.Who{
		"the zero value": {}, "nobody said who": roles.From(context.Background()),
		"nobody, passed on": roles.From(roles.With(context.Background(), roles.Who{})),
	}
	for _, role := range []roles.Role{"", " ", "Owner", "OWNER", "owner ", "owner\x00", "admins", "root", "everything", "*"} {
		nobody["the role "+string(role)] = roles.As(role)
	}
	for who, one := range nobody {
		for _, action := range roles.Actions {
			if one.Can(action) {
				t.Errorf("ORG-AC12 %q may %s", who, action)
			}
		}
	}
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		for _, action := range []roles.Action{"", "Read", "read ", "nothing", "*"} {
			if roles.As(role).Can(action) {
				t.Errorf("ORG-AC12 %s may do %q, which is no action", role, action)
			}
		}
	}
}

func TestOnAnInstallEverybodyMayDoEverything(t *testing.T) { // ORG-AC29
	t.Parallel()
	for _, action := range roles.Actions {
		if !roles.Everything().Can(action) {
			t.Errorf("ORG-AC29 on an install nobody may %s", action)
		}
	}
}

// TestARequestCarriesWhoAsks, and the one who was said last is asked.
func TestARequestCarriesWhoAsks(t *testing.T) { // ORG-AC12
	t.Parallel()
	first := roles.With(context.Background(), roles.As(roles.Owner))
	then := roles.With(first, roles.As(roles.Member))
	for _, tc := range []struct {
		what    string
		ctx     context.Context
		deletes bool
	}{{"an owner", first, true}, {"a member, said after an owner", then, false}} {
		if who := roles.From(tc.ctx); who.Can(roles.Delete) != tc.deletes || !who.Can(roles.Read) {
			t.Errorf("ORG-AC12 a request of %s: may delete %v, may read %v", tc.what, who.Can(roles.Delete), who.Can(roles.Read))
		}
	}
}

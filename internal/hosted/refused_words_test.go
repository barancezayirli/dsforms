package hosted

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// What somebody reads who may not do a thing any more, and who is told of a thing that they may
// not have done themselves.

// TestWhoeverIsAMemberByNowReadsWhoMay: with a page open from before, whatever is done with
// people is answered as role.no.action is drawn: what was not done, what they are now, and who
// does it.
func TestWhoeverIsAMemberByNowReadsWhoMay(t *testing.T) { // ORG-AC12, role.no.action
	t.Parallel()
	o := newTeam(t)
	omar := o.joined("omar@people.example", service.Member)
	o.as(o.joined("adam@people.example", service.Admin)) // an owner's invites are an owner's alone
	o.invited("ivy@people.example", service.Member)
	invite := o.waiting("ivy@people.example")
	people := func() string {
		all, err := o.main.Members(o.id)
		o.must(err)
		var out []string
		for _, one := range all {
			out = append(out, one.Email+"="+string(one.Role))
		}
		slices.Sort(out)
		return strings.Join(out, " ")
	}
	before, sent := people(), len(o.letters.links)
	o.as(o.mia) // a member; the front door, which asks first, is not before these pages
	for what, tc := range map[string]struct {
		path string
		form url.Values
		says string
	}{
		"inviting":           {"/members/invite", url.Values{"email": {"kim@people.example"}, "role": {"member"}}, "Nobody was invited. You are a member of Acme now, and only owners and admins invite people."},
		"inviting once more": {"/members/invites/" + invite + "/again", nothing, "Nobody was invited. You are a member of Acme now, and only owners and admins invite people."},
		"taking one back":    {"/members/invites/" + invite + "/back", nothing, "Nothing was changed. You are a member of Acme now, and only owners and admins take back invites."},
		"changing a role":    {"/members/" + omar.ID + "/role", url.Values{"role": {"admin"}}, "Nothing was changed. You are a member of Acme now, and only owners and admins change roles."},
		"removing somebody":  {"/members/" + omar.ID + "/remove", nothing, "Nobody was removed. You are a member of Acme now, and only owners and admins remove people."},
	} {
		code, body := o.ask("POST", o.at(tc.path), tc.form)
		if code == 303 {
			code, body = o.ask("GET", o.at("/organization"), nil)
		}
		if code != 200 || !strings.Contains(plainly(body), tc.says) {
			t.Errorf("ORG-AC12 %s is answered %d without %q: %s", what, code, tc.says, mainOf.FindString(plainly(body)))
		}
	}
	if left := o.waiting("ivy@people.example"); left != invite {
		t.Errorf("ORG-AC12 the invite is %q now, and was %q", left, invite)
	}
	if now := people(); now != before || len(o.letters.links) != sent {
		t.Errorf("ORG-AC12 the people were\n%s\nand are\n%s, and %d emails went out", before, now, len(o.letters.links)-sent)
	}
}

// TestTheOldAddressIsToldWhereToWrite: whoever did not change it can't answer an email that
// nobody reads.
func TestTheOldAddressIsToldWhereToWrite(t *testing.T) { // ORG-AC6, ORG-AC32, email.new.moved
	t.Parallel()
	const contact = "help@forms.example"
	a := &Accounts{}
	a.Contact = contact
	e := a.addressChanged("now@people.example", "before@people.example")
	if want := "It was not you? Then write to " + contact + " at once."; plainly(e.After) != want {
		t.Errorf("ORG-AC32 the email ends with %q, want %q", plainly(e.After), want)
	}
}

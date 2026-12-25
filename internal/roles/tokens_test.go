package roles

import "testing"

// TestWhoseTokensSomebodyMayEnd: an owner everybody's, an admin their own and those of
// members, a member their own. theirs is "" for whoever has left.
func TestWhoseTokensSomebodyMayEnd(t *testing.T) { // ORG-AC15, ORG-R7
	t.Parallel()
	for _, c := range []struct {
		asker  Role
		own    bool
		theirs Role
		may    bool
	}{
		{Owner, false, Owner, true}, {Owner, false, Admin, true}, {Owner, false, Member, true}, {Owner, false, "", true}, {Owner, true, Owner, true},
		{Admin, true, Admin, true}, {Admin, false, Member, true}, {Admin, false, Admin, false}, {Admin, false, Owner, false}, {Admin, false, "", false},
		{Member, true, Member, true}, {Member, false, Member, false}, {Member, false, Owner, false}, {Member, false, "", false},
		{"", true, "", false}, {"", false, Member, false},
	} {
		if got := As(c.asker).MayEnd(c.own, c.theirs); got != c.may {
			t.Errorf("ORG-AC15 %q, their own %v, the other a %q: may end %v, want %v", c.asker, c.own, c.theirs, got, c.may)
		}
	}
}

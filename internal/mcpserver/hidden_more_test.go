package mcpserver

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// oneReadable is a plan with places for all, and for the text of one held message a month.
type oneReadable struct{}

func (oneReadable) Allowance() store.Allowance { return store.Allow(time.Time{}, 9, 1, 14) }

// TestAnAgentIsToldOnceMoreOfEachHiddenMessage: what to do about it follows why the text is kept
// back, on each that is, for the role of whoever made the token. The plan is asked once for a
// call, however many messages it lists, and not at all where none is hidden.
func TestAnAgentIsToldOnceMoreOfEachHiddenMessage(t *testing.T) { // PAY-AC40, PAY-R23, ORG-AC21
	t.Parallel()
	says := func(changes bool) string { return fmt.Sprintf("Changes the plan: %v.", changes) }
	nothing := func(bool) string { return "" }
	for what, tt := range map[string]struct {
		role   roles.Role
		more   func(bool) string
		hidden int
		after  string
		asked  []bool
	}{
		"an owner":                     {roles.Owner, says, 3, " Changes the plan: true.", []bool{true}},
		"an admin":                     {roles.Admin, says, 3, " Changes the plan: false.", []bool{false}},
		"a member":                     {roles.Member, says, 1, " Changes the plan: false.", []bool{false}},
		"an owner, with nothing to do": {roles.Owner, nothing, 2, "", []bool{true}},
		"an owner without Stripe":      {roles.Owner, nil, 2, "", nil},
		"none is hidden":               {roles.Owner, says, 0, "", nil},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			var asked []bool
			opts := Options{SaysHidden: true, Limits: oneReadable{}}
			if tt.more != nil {
				opts.HiddenMore = func(changes bool) string { asked = append(asked, changes); return tt.more(changes) }
			}
			h := serve(t, opts, map[string]any{TokenNameKey: "test-token", FormsKey: FormAccess{All: true}, RoleKey: roles.As(tt.role)}, "read")
			if err := h.store.CreateForm(store.Form{ID: "contact", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
				t.Fatal(err)
			}
			for n := range tt.hidden + 1 { // the first is readable
				got, err := h.store.TakeHeldSubmission(store.Submission{ID: fmt.Sprint("m", n), FormID: "contact", RawData: `{"message":"words"}`,
					CreatedAt: time.Now().Add(-time.Minute)}, 9, 6, nil, oneReadable{}.Allowance())
				if err != nil || (got == store.HeldHidden) != (n > 0) {
					t.Fatalf("message %d is %q, %v", n, got, err)
				}
			}
			type listed struct {
				Submissions []struct {
					ID         string `json:"id"`
					TextHidden string `json:"text_hidden"`
				} `json:"submissions"`
			}
			out := decode[listed](t, call(t, h.connect(t), "list_quarantine", nil))
			if len(out.Submissions) != tt.hidden+1 {
				t.Fatalf("ORG-AC21 it lists %d messages, want %d", len(out.Submissions), tt.hidden+1)
			}
			for _, one := range out.Submissions {
				want := plan.HiddenWhy + tt.after
				if one.ID == "m0" {
					want = ""
				}
				if one.TextHidden != want {
					t.Errorf("PAY-AC40 of %s it says %q, want %q", one.ID, one.TextHidden, want)
				}
			}
			if !slices.Equal(asked, tt.asked) {
				t.Errorf("PAY-AC40 the plan is asked %v, want %v", asked, tt.asked)
			}
		})
	}
}

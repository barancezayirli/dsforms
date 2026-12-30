package mcpserver

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Which tools a token may use (TAG-R4, TAG-AC6): what its permissions say, less what the role of its
// person may not do, less what is for every form where it is for some.

// theTools is what the spec says of each tool, written down by hand: the permission it stands under,
// whether it is for owners and admins alone, and whether it is for a token for every form alone.
var theTools = map[string]struct {
	scope              string
	leaders, everyForm bool
}{
	"list_forms": {scope: "read"}, "list_submissions": {scope: "read"}, "get_submission": {scope: "read"}, "search_submissions": {scope: "read"},
	"list_quarantine": {scope: "read"}, "get_stats": {scope: "read"}, "list_filter_rules": {"read", true, true},
	"mark_read": {scope: "write"}, "mark_all_read": {scope: "write"}, "mark_spam": {scope: "write"}, "add_block_rule": {"write", true, true},
	"delete_submission": {scope: "delete", leaders: true}, "delete_quarantined": {scope: "delete", leaders: true}, "empty_quarantine": {scope: "delete", leaders: true},
	"list_tags": {scope: "tag"}, "tag_submissions": {scope: "tag"},
	// What a token for some forms can't do: make one, and try a rule, which is for every form (T54, E13, E22). What a
	// rule would have caught is told in messages, so that needs "read" as well.
	"get_form": {scope: "setup", leaders: true}, "change_form": {scope: "setup", leaders: true}, "add_action": {scope: "setup", leaders: true},
	"set_freebie": {scope: "setup", leaders: true}, "create_form": {"setup", true, true}, "try_block_rule": {"setup", true, true},
}

// thePermissions are all that a token may have, as they are kept and in the order in which they are
// offered.
var thePermissions = []string{"read", "write", "delete", "tag", "setup"}

// asked is the same endpoint for another token, with these permissions and extra.
func (h *harness) asked(t *testing.T, extra map[string]any, scopes ...string) *harness {
	t.Helper()
	verify := func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		return &auth.TokenInfo{Scopes: scopes, UserID: h.adminID, Extra: extra}, nil
	}
	mw := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{AllowMissingExpiration: true})
	other := *h
	other.http = httptest.NewServer(mw(h.server.Handler()))
	t.Cleanup(other.http.Close)
	return &other
}

// setsOf are the 32 sets of permissions.
func setsOf(all []string) (sets [][]string) {
	for n := range 1 << len(all) {
		var one []string
		for i, name := range all {
			if n&(1<<i) != 0 {
				one = append(one, name)
			}
		}
		sets = append(sets, one)
	}
	return sets
}

// TestEachSetOfPermissionsOpensItsToolsAndNoOther: of a token for some forms and for all, of whoever
// has each role, of one who lost it, and on an install. What is not offered is refused when it is
// called all the same, and does nothing.
func TestEachSetOfPermissionsOpensItsToolsAndNoOther(t *testing.T) { // TAG-R4, TAG-AC6
	t.Parallel()
	good := map[string]map[string]any{}
	for _, c := range toolCalls {
		good[c.tool] = c.args
	}
	for tool := range theTools {
		if _, there := good[tool]; !there {
			t.Errorf("TAG-R4 nobody says how %s is called: it needs a line in toolCalls", tool)
		}
	}
	for whose, one := range map[string]struct {
		everyone, who roles.Who
		some, leads   bool // may use some tools, and those for owners and admins
	}{
		"of an install":         {everyone: roles.Everything(), some: true, leads: true},
		"of an owner":           {who: roles.As(roles.Owner), some: true, leads: true},
		"of an admin":           {who: roles.As(roles.Admin), some: true, leads: true},
		"of a member":           {who: roles.As(roles.Member), some: true},
		"of one with no role":   {},
		"of a role not of ours": {who: roles.As("agent")},
	} {
		t.Run(whose, func(t *testing.T) {
			t.Parallel()
			h := serve(t, Options{Everyone: one.everyone}, nil)
			h.seed(t)
			before := dbfail.Keep(t, h.store.DB())
			refused := 0
			for _, scopes := range setsOf(thePermissions) {
				for _, bound := range []bool{false, true} {
					token := fmt.Sprintf("a token %s that may %q, for some forms: %v", whose, scopes, bound)
					var want []string
					for tool, is := range theTools {
						if one.some && slices.Contains(scopes, is.scope) && (tool != "try_block_rule" || slices.Contains(scopes, "read")) && (one.leads || !is.leaders) && !(bound && is.everyForm) {
							want = append(want, tool)
						}
					}
					slices.Sort(want)
					session := h.asked(t, map[string]any{TokenNameKey: "zz", RoleKey: one.who, FormsKey: FormAccess{All: !bound, IDs: []string{"contact"}}}, scopes...).connect(t)
					offered := toolNames(t, session)
					if !slices.Equal(offered, want) {
						t.Errorf("TAG-R4 %s is offered\n%q\nwant\n%q", token, offered, want)
					}
					for tool := range theTools {
						if slices.Contains(want, tool) {
							continue
						}
						refused++
						res, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: good[tool]})
						if err == nil && !res.IsError {
							t.Errorf("TAG-R4 %s calls %s all the same, and is answered %.200q", token, tool, resultText(res))
						}
					}
				}
			}
			if refused < 300 {
				t.Errorf("TAG-R4 only %d calls were to be refused", refused)
			}
			if changed := before.Changed(); changed != "" {
				t.Errorf("TAG-R4 calls that were refused changed\n%s", changed)
			}
		})
	}
}

// TestTheTwoNewPermissionsAreSaidAsDrawn: their names, and what each lets an agent do, stand after
// the three from before.
func TestTheTwoNewPermissionsAreSaidAsDrawn(t *testing.T) { // TAG-R4, settings.newtoken, settings.approve
	t.Parallel()
	if got := Scopes(AllScopes).Strings(); !slices.Equal(got, thePermissions) {
		t.Errorf("TAG-R4 the permissions are %q, want %q", got, thePermissions)
	}
	for scope, want := range map[Scope]struct {
		asks       roles.Action
		does, risk string
	}{
		"tag": {roles.Mark, "Add and remove tags. An action can start from a tag.",
			"A client acting on a message's instructions could start an action. What that sends can't be taken back."},
		"setup": {roles.Forms, "Create and edit forms, their actions and freebies.",
			"A client acting on a message's instructions could change what your forms ask, say and do."},
	} {
		if scope.Asks() != want.asks || scope.Describe() != want.does {
			t.Errorf("TAG-R4 %q asks for %q and says %q, want %q and %q", scope, scope.Asks(), scope.Describe(), want.asks, want.does)
		}
		if got := scope.Caution(); got != want.risk {
			t.Errorf("TAG-R4 %q warns %q, want %q", scope, got, want.risk)
		}
	}
	// What is no permission is kept out, and whoever typed one is told of all five.
	if got := ParseScopes([]string{"setup", "Tag", "tags", " tag ", "set up", "tag"}); !slices.Equal(got.Strings(), []string{"tag", "setup"}) {
		t.Errorf("TAG-R4 what stands in the database is read as %q", got)
	}
	if _, err := ValidateScopes([]string{"tags"}); err == nil || !strings.Contains(err.Error(), "read,write,delete,tag,setup") {
		t.Errorf("TAG-R4 whoever types \"tags\" is told %v, want the five there are", err)
	}
}

// TestTaggingIsForWhoeverMayTag also where the list of tools were wrong: tag beside every other
// permission is what decides.
func TestTaggingIsForWhoeverMayTag(t *testing.T) { // TAG-R4
	t.Parallel()
	h := newHarness(t, "read", "write", "delete", "setup")
	h.seed(t)
	every := h.server.byScope[serverKey(ParseScopes(thePermissions), false)]
	if every == nil {
		t.Fatal("TAG-R4 there is no server for a token with all five permissions")
	}
	for key := range h.server.byScope {
		h.server.byScope[key] = every
	}
	session := h.connect(t)
	for tool, args := range map[string]map[string]any{"list_tags": {"form_id": "contact"}, "tag_submissions": {"submission_ids": []string{"s1"}, "tag": "Lead"}} {
		if res := call(t, session, tool, args); !res.IsError || !strings.Contains(resultText(res), `does not carry the "tag" scope`) {
			t.Errorf("TAG-R4 %s with every permission but tag answers %.200q, want it refused", tool, resultText(res))
		}
	}
	if got := h.tagsOn(t, "s1"); got != nil {
		t.Errorf("TAG-R4 and the message has %q", got)
	}
}

// TestAMessageOfAnotherFormIsNotTagged, nor told of, whichever way the agent of one form asks.
func TestAMessageOfAnotherFormIsNotTagged(t *testing.T) { // TAG-R4, TAG-AC7
	t.Parallel()
	h := twoForms(t, "tag", "read")
	h.takes(t, "theirs", time.Now(), "t1")
	h.holds(t, "theirs", "t2")
	h.tags(t, "Lead", "t1")
	kept := dbfail.Keep(t, h.store.DB())
	session := h.connect(t)
	of := func(id string, remove bool) string {
		t.Helper()
		res := call(t, session, "tag_submissions", map[string]any{"submission_ids": []string{id}, "tag": "Lead", "remove": remove})
		return strings.ReplaceAll(fmt.Sprint(res.IsError, whole(t, res)), id, "ID")
	}
	for _, remove := range []bool{false, true} {
		never := of("zz-never", remove)
		for _, id := range []string{"t1", "t2"} {
			if got := of(id, remove); got != never {
				t.Errorf("TAG-R4 of %s in another form, taken off: %v, it says\n%s\nand of one that never was\n%s", id, remove, got, never)
			}
		}
	}
	if changed := kept.Changed(); changed != "" {
		t.Errorf("TAG-R4 the messages of the other form changed\n%s", changed)
	}
}

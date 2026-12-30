package mcpserver

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
)

// Who has the address of a webhook can post to that chat. An agent is told that a form
// has one, and never where it goes.

// part is in every part of the address below, and in nothing else.
const part = "qqx"

const chatAddress = "https://qqxuser:qqxpass@qqxhost.example:8443/services/qqxpath/qqxtoken?thread=qqxquery#qqxend"

// theChats are forms by what is told of each: its webhook_format, "" for no webhook.
var theChats = map[string]store.Form{
	"slack":   {ID: "contact", Name: "Contact", WebhookURL: chatAddress, WebhookFormat: "slack"},
	"discord": {ID: "orders", Name: "Orders", WebhookURL: chatAddress, WebhookFormat: "discord"},
	"generic": {ID: "press", Name: "Press", WebhookURL: chatAddress, WebhookFormat: "generic"},
	"":        {ID: "jobs", Name: "Jobs", WebhookFormat: "slack"}, // chosen, with no address to send to
}

func (h *harness) seedChats(t *testing.T) {
	t.Helper()
	h.seed(t) // makes "contact"
	for _, f := range theChats {
		save := h.store.CreateForm
		if f.ID == "contact" {
			save = func(f store.Form) error { return savedform.After(h.store, f) }
		}
		if err := save(f); err != nil {
			t.Fatal(err)
		}
	}
	// As it is stored when nobody chose a format: it goes out as the generic one.
	if err := h.store.CreateForm(store.Form{ID: "old", Name: "Old", WebhookURL: chatAddress}); err != nil {
		t.Fatal(err)
	}
}

// tellsNoAddress fails the test if a part of the address is in an answer or a log. What get_form
// says of it, as the list of a form does (T54), is the name of the server and the last four
// signs, and nothing else of it.
func tellsNoAddress(t *testing.T, where, said string) {
	t.Helper()
	if strings.HasPrefix(where, "get_form") {
		said = strings.ReplaceAll(said, "qqxhost.example, ends in xend", "")
	}
	if at := strings.Index(strings.ToLower(said), part); at >= 0 {
		t.Errorf("L1 %s tells the address of a webhook: …%.120q", where, said[max(0, at-40):])
	}
}

func whole(t *testing.T, answer any) string {
	t.Helper()
	raw, err := json.Marshal(answer)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestListFormsSaysWhetherAWebhookIsSetAndNeverItsAddress(t *testing.T) { // L1
	t.Parallel()
	want := map[string]string{"old": "generic"}
	for format, f := range theChats {
		want[f.ID] = format
	}
	for _, scopes := range [][]string{{"read"}, {"read", "write"}, {"read", "delete"}, {"read", "write", "delete"}} {
		for _, limited := range []bool{false, true} {
			t.Run(fmt.Sprint(scopes, " for some forms alone: ", limited), func(t *testing.T) {
				t.Parallel()
				h, seen := newHarness(t, scopes...), want
				if limited {
					h = newHarnessScoped(t, []string{"contact", "jobs"}, scopes...)
					seen = map[string]string{"contact": "slack", "jobs": ""}
				}
				h.seedChats(t)
				res := call(t, h.connect(t), "list_forms", nil)
				tellsNoAddress(t, "list_forms", whole(t, res))
				got := map[string]string{}
				for _, f := range decode[struct {
					Forms []map[string]any `json:"forms"`
				}](t, res).Forms {
					set, said := f["webhook_set"].(bool)
					format, _ := f["webhook_format"].(string)
					if _, told := f["webhook_format"]; !said || told != set || set != (format != "") {
						t.Errorf("L1 of %v it says webhook_set %v and webhook_format %v, want true with a format, or false with none", f["id"], f["webhook_set"], f["webhook_format"])
					}
					got[fmt.Sprint(f["id"])] = format
				}
				if !maps.Equal(got, seen) {
					t.Errorf("L1 the formats are %v, want %v", got, seen)
				}
			})
		}
	}
}

// Every other answer: of each tool, when all is well, when a query is refused, and what
// is logged meanwhile.
func TestNoAnswerToAnAgentHasTheAddressOfAWebhook(t *testing.T) { // L1
	logged := ownprocess.LogOf(t)
	for _, c := range toolCalls {
		h := newHarnessWithIPs(t, thePermissions...)
		h.seedChats(t)
		kept := dbfail.Keep(t, h.store.DB())
		session := h.connect(t)
		q := dbfail.Watch(t, h.store.DB())
		var said string
		q.Each(t, func() {
			q.Unwatched(kept.Back)
			said = whole(t, call(t, session, c.tool, c.args))
		}, func(refused string) { tellsNoAddress(t, c.tool+", "+refused+",", said) })
		tellsNoAddress(t, c.tool, said)
		for _, wrong := range []map[string]any{{"form_id": "gone", "submission_id": "gone"}, {"status": "odd"}} {
			args := maps.Clone(c.args)
			for name := range wrong {
				if _, asked := args[name]; asked {
					args[name] = wrong[name]
				}
			}
			tellsNoAddress(t, c.tool+", asked wrongly,", whole(t, call(t, session, c.tool, args)))
		}
	}
	tellsNoAddress(t, "the log", logged.String())
}

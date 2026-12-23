package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
)

// TestAMessageMarkedByAnAgentSaysWhoseItIs: the name of a token or an app is for whoever may
// see it on the page of the tokens; everybody else learns whose agent it was.
func TestAMessageMarkedByAnAgentSaysWhoseItIs(t *testing.T) { // ORG-AC12, ORG-AC15
	t.Parallel()
	h := theService(t, withApps)
	h.joins(h.ben, h.acme, h.ada)
	h.becomes(h.ben, h.acme, roles.Admin)
	h.joins(h.jon, h.acme, h.ada)
	viewers := map[string]*visitor{"ada, the owner": h.as(h.ada, h.acme), "ben, an admin": h.as(h.ben, h.acme), "mia, a member": h.as(h.mia, h.acme), "jon, a member": h.as(h.jon, h.acme)}
	agents := map[string]string{"ada, the owner": h.token(h.ada, h.acme), "ben, an admin": h.token(h.ben, h.acme), "mia, a member": h.token(h.mia, h.acme), "jon, a member": h.token(h.jon, h.acme)}
	const mark = "qz-morning"
	marks := map[string]struct{ by, whose string }{
		"zz-acme-1": {h.tokenNamed(h.mia, h.acme, mark+" (ada@people.example)"), h.mia.Username},
		"zz-acme-2": {h.tokenNamed(h.ada, h.acme, mark+") ("), h.ada.Username},
	}
	long := h.app(mark + strings.Repeat(" long", 40))
	marks["zz-acme-3"] = struct{ by, whose string }{long.in(h.mia, h.acme).Access, h.mia.Username}
	for id, m := range marks {
		if said := h.asks(m.by, "mark_spam", map[string]any{"submission_id": id}); !strings.HasPrefix(said, "200") || strings.Contains(said, `"refused"`) {
			t.Fatalf("marking %s is answered %.300s", id, said)
		}
	}
	may := map[string]map[string]bool{h.mia.Username: {"ada, the owner": true, "ben, an admin": true, "mia, a member": true}, h.ada.Username: {"ada, the owner": true}}
	look := func(when, id, whose, who string, sees bool) {
		t.Helper()
		v := viewers[who]
		said := "marked by an agent of " + whose
		// Of the list, which has the other marks too, what it says of this one.
		_, listed, _ := strings.Cut(h.asks(agents[who], "list_quarantine", nil), `"id":"`+id+`"`)
		listed, _, _ = strings.Cut(listed, `"id":"`)
		for where, words := range map[string]string{
			"the quarantine": must(t, v.get(v.root+"/admin/quarantine?sel="+id), http.StatusOK).reads(),
			"its panel":      must(t, opened(v, v.root+"/admin/quarantine?sel="+id), http.StatusOK).reads(),
			"an agent":       h.asks(agents[who], "get_submission", map[string]any{"submission_id": id}),
			"its list":       listed,
		} {
			if !strings.Contains(words, whose) {
				t.Errorf("ORG-AC12 %s%s does not tell %s whose agent marked %s: %.700s", when, where, who, id, words)
			}
			if got := strings.Contains(words, mark); got != sees {
				t.Errorf("ORG-AC12 %s%s shows %s the name of the token that marked %s: %v, want %v", when, where, who, id, got, sees)
			}
			if got := strings.Contains(words, said); got == sees {
				t.Errorf("ORG-AC12 %s%s says to %s of %s %q: %v; %.700s", when, where, who, id, said, got, words)
			}
		}
	}
	for id, m := range marks {
		for who := range viewers {
			look("", id, m.whose, who, may[m.whose][who])
		}
	}
	// By the roles of now.
	h.becomes(h.jon, h.acme, roles.Admin)
	look("made an admin, ", "zz-acme-1", h.mia.Username, "jon, a member", true)
	look("made an admin, ", "zz-acme-2", h.ada.Username, "jon, a member", false)
	h.becomes(h.jon, h.acme, roles.Member)
	if err := h.main.RemoveMember(h.acme, h.mia.ID); err != nil {
		t.Fatal(err)
	}
	look("after she was removed, ", "zz-acme-1", h.mia.Username, "jon, a member", false)
}

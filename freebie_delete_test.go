package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// With a message goes what its visitor got: the link in their email, and the page they may have kept (design
// E11). The question before a message is deleted says so where that link still works. What the ticked ones ask,
// which only a browser puts together, is in e2e/after.spec.ts.

// theirLink is true for one and for many, and where nobody ever got the key that was made for them.
const theirLink = " Any download link they got stops working, too."

// itsQuestion is what stands on a page before the form is sent that leads to an address.
func itsQuestion(t *testing.T, a answer, action string) string {
	t.Helper()
	_, text := questionBefore(a, action)
	if text == "" {
		t.Fatalf("E11 %s asks nothing before it sends to %s", a.path, action)
	}
	return text
}

// anyLinkWorks says whether any key that a message's visitor has still gives the freebie, as the page of thanks has
// it: that of the page after sending, and those of the emails.
func (g *giving) anyLinkWorks(message string) (works bool) {
	g.t.Helper()
	for _, key := range g.keysOf(message) {
		page := must(g.t, newVisitor(g.t, g.r).get("/f/f1/thanks/"+key), http.StatusOK)
		works = works || strings.Contains(page.words, hereItIs)
	}
	return works
}

func (g *giving) keysOf(message string) []string {
	g.t.Helper()
	all := value(g.t, g.s.DB(), "SELECT coalesce(group_concat(key, ' '), '') FROM (SELECT key FROM gifts WHERE submission_id = ? UNION ALL SELECT key FROM gift_keys WHERE submission_id = ?)", message, message)
	return strings.Fields(all)
}

// TestTheQuestionBeforeADeleteSaysThatALinkStopsWorking: where it does, and nowhere else. The page of thanks
// is what says whether it works.
func TestTheQuestionBeforeADeleteSaysThatALinkStopsWorking(t *testing.T) { // ACT-AC33, ACT-AC34, design E11
	t.Parallel()
	const over = "datetime('now', '-1 hours')"
	for name, tc := range map[string]struct {
		address string
		then    func(g *giving, id string)
		works   bool
	}{
		"its file is given":             {"elif@example.com", func(*giving, string) {}, true},
		"it has no address, but a page": {"", func(*giving, string) {}, true},
		"the page's key alone is over":  {"elif@example.com", func(g *giving, _ string) { g.sql("UPDATE gifts SET until = " + over) }, true},
		"the email's key alone is over": {"elif@example.com", func(g *giving, _ string) { g.sql("UPDATE gift_keys SET until = " + over) }, true},
		"both keys are over": {"elif@example.com", func(g *giving, _ string) {
			g.sql("UPDATE gifts SET until = "+over, "UPDATE gift_keys SET until = "+over)
		}, false},
		"its page is over, of no email":  {"", func(g *giving, _ string) { g.sql("UPDATE gifts SET until = " + over) }, false},
		"the freebie has another file":   {"elif@example.com", func(g *giving, _ string) { g.gives(store.Freebie{Name: "Newer.pdf"}, priceList) }, true},
		"the freebie is a link by now":   {"elif@example.com", func(g *giving, _ string) { g.gives(store.Freebie{Link: "https://elsewhere.example/guide"}, nil) }, true},
		"the freebie was removed":        {"elif@example.com", func(g *giving, _ string) { g.removes() }, false},
		"removed, and another one given": {"elif@example.com", func(g *giving, _ string) { g.removes(); g.gives(store.Freebie{Name: "Other.pdf"}, priceList) }, false},
		"it is a program, given to none": {"elif@example.com", func(g *giving, _ string) { g.sql("UPDATE freebies SET name = 'list.exe'") }, false},
		"it came before there was one": {"elif@example.com", func(g *giving, id string) {
			g.sql("PRAGMA foreign_keys = ON", "DELETE FROM gifts WHERE submission_id = '"+id+"'")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			g := newGiving(t)
			id := g.asks("Elif", tc.address)
			tc.then(g, id)
			keys := g.keysOf(id)
			more := ""
			if tc.works {
				more = theirLink
			}
			for _, held := range []bool{false, true} {
				if held {
					g.isSpam(id) // what was given before stays given
				}
				where := "E11 " + name
				if is := g.anyLinkWorks(id); is != tc.works {
					t.Fatalf("%s (held: %v): the link works: %v, want %v", where, held, is, tc.works)
				}
				if held {
					page := must(t, g.v.get("/admin/quarantine?sel="+id), http.StatusOK)
					if got, want := itsQuestion(t, page, "/admin/quarantine/delete"), "Delete this submission permanently?"+more; got != want {
						t.Errorf("%s: the held one asks %q, want %q", where, got, want)
					}
					if got, want := itsQuestion(t, page, "/admin/quarantine/empty"), "Delete 1 held submission? This cannot be undone."+more; got != want {
						t.Errorf("%s: emptying the quarantine asks %q, want %q", where, got, want)
					}
					continue
				}
				for _, path := range []string{"/admin/forms/f1", g.at(id)} {
					page := must(t, g.v.get(path), http.StatusOK)
					if got, want := itsQuestion(t, page, "/admin/submissions/"+id+"/delete"), "Delete this submission? This cannot be undone."+more; got != want {
						t.Errorf("%s: %s asks %q, want %q", where, path, got, want)
					}
				}
			}
			// And so it is: a link that goes says no more than one that never was.
			g.v.post("/admin/quarantine/delete", map[string][]string{"ids": {id}})
			if left := value(t, g.s.DB(), "SELECT count(*) FROM submissions"); left != "0" || len(g.keysOf(id)) != 0 {
				t.Fatalf("E11 %s: %s messages are left, and the keys %q", name, left, g.keysOf(id))
			}
			never := newVisitor(t, g.r).get("/f/f1/thanks/" + strings.Repeat("A", 22))
			isPlain(t, "E11 a key that never was", never, false)
			for _, key := range keys {
				gone := newVisitor(t, g.r).get("/f/f1/thanks/" + key)
				if is := sameAnswer(withoutKey(never, strings.Repeat("A", 22)), withoutKey(gone, key)); is != "" {
					t.Errorf("E11 %s: a key of a deleted message can be told from one that never was: %s", name, is)
				}
			}
		})
	}
}

// removes has the form give nothing any more.
func (g *giving) removes() {
	g.t.Helper()
	if err := g.s.RemoveFreebie("f1"); err != nil {
		g.t.Fatal(err)
	}
}

// TestEmptyingTheQuarantineSaysThatLinksStop, as long as that of one of the held ones works.
func TestEmptyingTheQuarantineSaysThatLinksStop(t *testing.T) { // ACT-AC34, design E11, P4-end N5
	t.Parallel()
	g := newGiving(t)
	var all []string
	for _, who := range []string{"ada", "grace", "mary"} {
		all = append(all, g.asks(who, who+"@example.com"))
	}
	for _, id := range all {
		g.isSpam(id)
	}
	for _, tc := range []struct{ over, more string }{{"", theirLink}, {all[0], theirLink}, {all[1], theirLink}, {all[2], ""}} {
		g.sql("UPDATE gifts SET until = datetime('now', '-1 hours') WHERE submission_id = '"+tc.over+"'",
			"UPDATE gift_keys SET until = datetime('now', '-1 hours') WHERE submission_id = '"+tc.over+"'")
		page := must(t, g.v.get("/admin/quarantine"), http.StatusOK)
		if got, want := itsQuestion(t, page, "/admin/quarantine/empty"), "Delete all 3 held submissions? This cannot be undone."+tc.more; got != want {
			t.Errorf("E11 with the links of %q over, emptying asks %q, want %q", tc.over, got, want)
		}
	}
}

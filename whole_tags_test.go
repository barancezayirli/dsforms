package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// The whole of phase 5 in one go (T56; TAG-AC18), on an install and on the service: each part is tested alone,
// here they work together, without an agent that thinks. The agent's calls are those that the skills name.
// The same with programs that are stopped is in whole_stop_test.go, and after an update in whole_before_test.go.

// scriptsTo has a page of another site send JSON, as the nth visitor: the browser asks first, and the page
// reads the answer.
func (b *builds) scriptsTo(form string, n int, fields ...entry) answer {
	b.t.Helper()
	isYes(b.t, "TAG-AC18 a browser that asks before it sends JSON", newVisitor(b.t, b.do).asksFirst("/f/"+form, "https://shop.example", http.MethodPost))
	_, body := asAnObject(fields...)
	a := scripts(b.t, b.do, n, "/f/"+form, body)
	if a.header.Get("Content-Type") != asJSON || a.status != http.StatusOK || !slices.Equal(a.header.Values("Access-Control-Allow-Origin"), []string{"*"}) {
		b.t.Errorf("TAG-AC18 whoever sends JSON is answered %d %q %.300q, for %q; want JSON that the page can read", a.status, a.header.Get("Content-Type"), a.body, a.header.Values("Access-Control-Allow-Origin"))
	}
	return a
}

// messageBy is the one message of whoever has this address.
func (b *builds) messageBy(address string) (id string) {
	b.t.Helper()
	return b.value("SELECT coalesce(group_concat(id), '') FROM submissions WHERE json_extract(data, '$.email') = ?", address)
}

// whatCame is what became of whoever has this address, in one line: how often each place heard of them.
func (b *builds) whatCame(address string) string {
	b.t.Helper()
	b.settled()
	told, chat, hook, gifts := 0, 0, 0, 0
	for _, m := range newLetters(b.box) {
		switch e := m.Open(b.t); {
		case slices.Contains(m.To, knownMail) && strings.Contains(e.Text, address):
			told++
		case slices.Contains(m.To, address):
			gifts++
		}
	}
	b.mu.Lock()
	for where, bodies := range b.said {
		for _, body := range bodies {
			switch {
			case !strings.Contains(body, address):
			case where == knownSlack:
				chat++
			case where == orders:
				hook++
			default:
				b.t.Errorf("TAG-R6 %s heard of %s", where, address)
			}
		}
	}
	b.mu.Unlock()
	people, notes := 0, 0
	for _, one := range b.tw.Live(twentytest.People) {
		if one.Text("emails.primaryEmail") != address {
			continue
		}
		people++
		for _, link := range b.tw.Live(twentytest.NoteTargets) {
			if link.Text("targetPersonId") == one.ID() {
				notes++
			}
		}
	}
	return fmt.Sprintf("email %d, webhook %d, freebie %d, chat %d, Twenty %d with %d notes", told, hook, gifts, chat, people, notes)
}

func TestAFormWithTagsGoesTheWholeWay(t *testing.T) { // TAG-AC18, TAG-R12, TAG-AC3, TAG-AC5, TAG-AC7, TAG-AC8, TAG-AC16
	t.Parallel()
	atBoth(t, func(t *testing.T, b *builds) {
		const (
			byJSON, byForm, wasHeld = "elif@visitors.example", "kenji@visitors.example", "mara@shut.example"
			nothing                 = "email 0, webhook 0, freebie 0, chat 0, Twenty 0 with 0 notes"
			everybody               = "email 1, webhook 1, freebie 1, chat 0, Twenty 0 with 0 notes"
			aLead                   = "email 1, webhook 1, freebie 1, chat 1, Twenty 1 with 1 notes"
		)
		is := func(when, address, want string) {
			t.Helper()
			if got := b.whatCame(address); got != want {
				t.Errorf("TAG-AC18 %s, of %s went out\n%s\nwant\n%s", when, address, got, want)
			}
		}

		// The agent builds it. What is new waits, and a person turns it on.
		form := b.does("create_form", aQuote("Quote request")).at("form_id")
		b.adds(form, "email", knownMail, "")
		_, hook := b.adds(form, "webhook", orders, "")
		_, chat := b.adds(form, "slack", knownSlack, "Sales lead")
		b.isOn("TAG-AC18 the chat of another form", chat)
		b.isOn("TAG-AC18 the connected Twenty", b.does("add_action", map[string]any{"form_id": form, "kind": "twenty", "tag": "Sales lead",
			"fields": []map[string]any{{"field": "name", "place": store.ToName}, {"field": "email", "place": store.ToEmail}, {"field": "message", "place": store.ToNote}}}))
		link := b.does("set_freebie", map[string]any{"form_id": form, "link": gift, "link_name": "Price list", "subject": "Your price list", "text": "Here it is."})
		if said := notices(b.turnsOn(hook)); !strings.Contains(said, itIsOn) {
			t.Fatalf("TAG-AC18 the webhook is not turned on: %q", said)
		}
		b.turnsOn(link)
		if rule := b.with(t.Context(), b.tokenThatMay([]string{"write"}, "Spam"), "add_block_rule", map[string]any{"type": "domain", "value": "shut.example"}); rule.refused != "" {
			t.Fatalf("TAG-AC18 a rule is refused: %.300s", rule.refused)
		}

		// One by JSON from another site, one as a form, and one that is held, which is told the same.
		first := b.scriptsTo(form, 1, entry{name: "name", value: "Elif"}, entry{name: "email", value: byJSON}, entry{name: "message", value: "300 tea boxes"})
		held := b.scriptsTo(form, 2, entry{name: "name", value: "Mara"}, entry{name: "email", value: wasHeld}, entry{name: "message", value: "400 tea boxes"})
		var says, saysHeld struct{ Thanks string }
		if err := errors.Join(json.Unmarshal([]byte(first.body), &says), json.Unmarshal([]byte(held.body), &saysHeld)); err != nil || !strings.HasPrefix(says.Thanks, site+"/f/"+form) || !strings.HasPrefix(saysHeld.Thanks, site+"/f/"+form) {
			t.Errorf("TAG-AC18 an accepted one is answered %.300q and a held one %.300q, %v; want both thanked alike", first.body, held.body, err)
		} else if page := must(t, newVisitor(t, b.do).get(strings.TrimPrefix(says.Thanks, site)), http.StatusOK); !strings.Contains(page.body, gift) {
			t.Errorf("TAG-AC18 the page that a script is told of reads %q, want the freebie", page.words)
		}
		sent, page := b.writes(form, url.Values{"name": {"Kenji"}, "email": {byForm}, "message": {"Where can I park?"}}.Encode())
		if sent.status != http.StatusFound || !strings.Contains(page.body, gift) {
			t.Errorf("TAG-AC18 whoever fills in the form is answered %d and reads %q, want the freebie", sent.status, page.words)
		}
		is("before any tag", byJSON, everybody)
		is("before any tag", byForm, everybody)
		is("held", wasHeld, nothing)

		// The agent finds those without a tag, and tags. A held one takes none.
		lead, parking, spam := b.messageBy(byJSON), b.messageBy(byForm), b.messageBy(wasHeld)
		untagged := func() (all []string) {
			t.Helper()
			for _, one := range list(b.does("list_submissions", map[string]any{"form_id": form, "status": "all", "untagged": true}).is, "submissions") {
				all = append(all, fmt.Sprint(one["id"]))
			}
			slices.Sort(all)
			return all
		}
		if got, want := untagged(), slices.Sorted(slices.Values([]string{lead, parking})); !slices.Equal(got, want) {
			t.Errorf("TAG-AC7 without a tag there are %q, want %q", got, want)
		}
		tagged := b.does("tag_submissions", map[string]any{"submission_ids": []string{lead, spam}, "tag": "Sales lead"})
		if of := list(tagged.is, "results"); len(of) != 2 || of[0]["ok"] != true || of[1]["ok"] != false || of[1]["message"] == "" {
			t.Errorf("TAG-AC7 of a message and a held one it says %.600s", tagged.all)
		}
		must(t, b.v.tags(b.v.root+"/admin/forms/"+form+"/submissions/"+parking, "Support"), http.StatusSeeOther)
		is("with the tag", byJSON, aLead)
		is("with another tag", byForm, everybody)
		is("held, after somebody tried to tag it", wasHeld, nothing)

		// "Not spam", and then the tag, in other letters.
		must(t, b.v.post(b.v.root+"/admin/quarantine/"+spam+"/restore", nil), http.StatusSeeOther)
		is("let in", wasHeld, everybody)
		if got := untagged(); !slices.Equal(got, []string{spam}) {
			t.Errorf("TAG-AC7 once it is let in, without a tag there are %q, want %q", got, spam)
		}
		b.does("tag_submissions", map[string]any{"submission_ids": []string{spam}, "tag": " SALES  lead"})
		is("let in and tagged", wasHeld, aLead)

		// A tag that is taken off undoes nothing, and given again it does nothing twice.
		at := b.v.root + "/admin/forms/" + form + "/submissions/" + lead
		must(t, b.v.untags(at, "Sales lead"), http.StatusSeeOther)
		is("without the tag again", byJSON, aLead)
		if got := untagged(); !slices.Equal(got, []string{lead}) {
			t.Errorf("TAG-AC5 its tag taken off, without one there are %q, want %q", got, lead)
		}
		must(t, b.v.tags(at, "sales lead"), http.StatusSeeOther)
		for who, want := range map[string]string{byJSON: aLead, wasHeld: aLead, byForm: everybody} {
			is("in the end", who, want)
		}
		if left := b.value("SELECT coalesce(group_concat(kind || ' ' || state), '') FROM runs WHERE state <> 'done'"); left != "" {
			t.Errorf("TAG-AC18 in the end these steps are not done: %s", left)
		}
		if tags := b.does("list_tags", map[string]any{"form_id": form}); !strings.Contains(tags.all, `{"count":2,"name":"Sales lead"}`) || !strings.Contains(tags.all, `{"count":1,"name":"Support"}`) {
			t.Errorf("TAG-R2 the tags are %.400s, want Sales lead on 2 and Support on 1", tags.all)
		}
		copied := must(t, b.v.get(b.v.root+"/admin/forms/"+form+"/export"), http.StatusOK).body
		if strings.Count(copied, "Sales lead") != 2 || strings.Count(copied, "Support") != 1 {
			t.Errorf("TAG-AC3 the export is\n%s\nwant the tags in it", copied)
		}
	})
}

package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// A step that an agent added waits until a person turns it on (T52 of phase 5; TAG-R6, TAG-AC9,
// design E9; drawn in planning/design/batch-9, form.actions.waiting, form.action.waiting and
// form.action.turnedon). On the hosted service it is in hosted_steps_waiting_test.go, a link that
// waits in freebie_waiting_test.go, and what only a browser shows in e2e/steps.spec.ts.
//
//	/admin/forms/{form}/after/{step}/turn-on   all of it, with the two buttons, for whoever may turn it on, and
//	                                           not the whole address for a member; what "Turn it on"
//	                                           sends, with what was shown
//	/admin/forms/{form}/after/{step}           leads there while it waits

const (
	formBuilder  = "Form builder, an agent of admin"
	agentAdded   = "An agent added an action that sends messages to a new place. Nothing goes there until you turn it on."
	doYouKnow    = "Do you know this address? Whoever owns it gets every new message."
	everyField   = "What is sent Every new message, with all its fields"
	lookAtIt     = "Look at it"
	turnItOn     = "Turn it on"
	waitsForYou  = "waits for you"
	itIsOn       = "It is on."
	ordersHook   = "https://hooks.example.net/orders"
	ordersTurned = "It is on. New messages go to hooks.example.net from now on."
)

// saysChanged is that a page tells what was shown before is not what is there now, in whichever words.
var saysChanged = regexp.MustCompile(`(?i)\bchanged\b`)

// agentAdds gives a form a step that an agent set up and nobody turned on, as "webhook https://…".
func agentAdds(t *testing.T, s *store.Store, form, tag, one string) (id string) {
	t.Helper()
	kind, target, _ := strings.Cut(one, " ")
	made, err := s.AddStep(store.Step{FormID: form, Kind: store.StepKind(kind), Target: target, OnlyTag: tag,
		Waits: true, AddedBy: formBuilder, AddedAt: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return made.ID
}

// looksAt opens the page of the nth step of a form by its "Look at it".
func (v *visitor) looksAt(form string, n int) answer {
	v.t.Helper()
	row := v.stepAt(v.theList(form), n)
	to := hrefs(row.part, lookAtIt)
	if len(to) != 1 {
		v.t.Fatalf("TAG-AC9 the row %q leads to %q at %q, want one page", row.part.reads(), to, lookAtIt)
	}
	return plainly(must(v.t, v.get(to[0]), http.StatusOK))
}

// stillWaits fails unless a step waits as it was.
func stillWaits(t *testing.T, where string, s *store.Store, was store.Step) {
	t.Helper()
	now := theStepOf(t, s, was.FormID, was.ID)
	if !now.Waits || now.On || now.Target != was.Target || now.OnlyTag != was.OnlyTag || now.AddedBy != was.AddedBy {
		t.Errorf("TAG-R6 %s: the step is %+v, want it waiting as it was, %+v", where, now, was)
	}
}

// TestTheListSaysThatAnActionWaits, once above, and in its row with the whole address, since that is
// what somebody has to know.
func TestTheListSaysThatAnActionWaits(t *testing.T) { // TAG-AC9, TAG-R6, form.actions.waiting
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "email sales@example.com", "webhook https://crm.example/in/zzsecret-5m1x")
	v.theList("f1").saysNone(t, "TAG-AC9 with none that waits", agentAdded, waitsForYou, lookAtIt)
	id := agentAdds(t, s, "f1", "", "webhook "+ordersHook)
	agentAdds(t, s, "f1", "sales lead", "slack https://hooks.slack.example/services/T0/zz9f3k")

	page := v.theList("f1")
	if n := strings.Count(page.reads(), agentAdded); n != 1 {
		t.Errorf("form.actions.waiting the list says %d times %q, want once: %.700q", n, agentAdded, page.reads())
	}
	all := listOf(page)
	if len(all) != 4 {
		t.Fatalf("TAG-AC9 the list has %d steps, want 4", len(all))
	}
	for i, one := range all {
		if waits := i >= 2; waits != slices.Contains(one.tags, waitsForYou) || waits == one.on || one.off || waits != (len(hrefs(one.part, lookAtIt)) == 1) || slices.Contains(one.tags, "off") {
			t.Errorf("TAG-AC9 step %d is on: %v, off: %v, with the tags %q and the buttons %q; want it waiting: %v", i+1, one.on, one.off, one.tags, buttonsOf(one.part), waits)
		}
	}
	hook, slack := all[2], all[3]
	at := "/admin/forms/f1/after/" + id + "/turn-on"
	if hook.title != "Send to a webhook" || !strings.Contains(hook.part.reads(), ordersHook) || !slices.Equal(hrefs(hook.part, lookAtIt), []string{at}) {
		t.Errorf("form.actions.waiting the row is %q of %q, and leads to %q, want %q", hook.title, hook.part.reads(), hrefs(hook.part, lookAtIt), at)
	}
	// Its title leads there too, and so does the address that every other step has.
	for _, to := range []string{hook.at, "/admin/forms/f1/after/" + id} {
		if a := v.lands(v.get(to)); a.path != at || a.buttonOf(turnItOn) == nil {
			t.Errorf("TAG-AC9 %s leads to %s (%d), want %s with its button", to, a.path, a.status, at)
		}
	}
	if !strings.Contains(slack.part.reads(), "https://hooks.slack.example/services/T0/zz9f3k") || !slices.Contains(slack.tags, "sales lead") {
		t.Errorf("TAG-AC9 the row of one for a tag is %q with the tags %q", slack.part.reads(), slack.tags)
	}
	if strings.Contains(all[1].part.body, "zzsecret") {
		t.Errorf("ACT-AC1 beside one that waits, a step that is on shows its address: %q", all[1].part.reads())
	}
}

// TestAPersonSeesAllOfWhatTheyTurnOn: where it goes, what is sent, which agent, and when.
func TestAPersonSeesAllOfWhatTheyTurnOn(t *testing.T) { // TAG-AC9, TAG-R6, E9, form.action.waiting
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	hasPlaces(t, s)
	for i, tc := range []struct {
		step, tag  string
		says, none []string
	}{
		{"webhook " + ordersHook, "", []string{doYouKnow, "Goes to " + ordersHook, everyField}, nil},
		{"slack https://hooks.slack.example/services/T0/zz9f3k", "", []string{"Goes to https://hooks.slack.example/services/T0/zz9f3k"}, nil},
		{"discord https://discord.example/api/webhooks/1/zz7w2q", "", []string{"Goes to https://discord.example/api/webhooks/1/zz7w2q"}, nil},
		{"email sales@example.com", "", []string{"Goes to sales@example.com"}, nil},
		// A tag changes what is sent, so nobody is told of every message.
		{"webhook " + ordersHook + "/2", "sales lead", []string{"Goes to " + ordersHook + "/2", "sales lead"}, []string{"Every new message", "every new message"}},
		{"waitlist " + kindNamed(store.StepWaitlist).good, "", []string{"Workshop places", "What is sent The person who wrote is added to it."}, []string{kindNamed(store.StepWaitlist).good}},
		{"waitlist " + kindNamed(store.StepWaitlist).good, "sales lead", []string{"What is sent The person who wrote, once their message gets the tag sales lead."}, []string{"who wrote is added"}},
		// Nobody is sent a message there: a visitor lands on it.
		{"page https://shop.example/thanks", "", []string{"https://shop.example/thanks"}, []string{"Every new message", "every new message"}},
	} {
		id := agentAdds(t, s, "f1", tc.tag, tc.step)
		kind, _, _ := strings.Cut(tc.step, " ")
		page := v.looksAt("f1", i+1)
		where := "TAG-AC9 " + tc.step
		page.saysAll(t, where, append([]string{kindNamed(store.StepKind(kind)).pick, "Added by " + formBuilder,
			"When " + atHour(theStepOf(t, s, "f1", id).AddedAt)}, tc.says...)...)
		page.saysNone(t, where, append(tc.none, runItFor)...)
		if got := buttonsOf(mainOf(page)); !slices.Equal(got, []string{turnItOn, "Remove"}) {
			t.Errorf("%s: the buttons are %q, want %q and %q: nothing is sent there before, not even a test", where, got, turnItOn, "Remove")
		}
		if page.link(t, "All actions") != "/admin/forms/f1/after" {
			t.Errorf("%s: %q leads to %q", where, "All actions", page.link(t, "All actions"))
		}
	}
}

// foreign are addresses that look like others, with what has to be read of them: what is called. The host in the
// letters of a computer is from Python's idna codec, and the bytes of a letter are those of UTF-8.
var foreign = []struct{ step, reads, host string }{
	{"webhook https://%D0%B0pple.com/x", "https://xn--pple-43d.com/x", "xn--pple-43d.com"}, // its а is Cyrillic, as each here
	{"webhook https://%d0%b0pple.com:8443/x", "https://xn--pple-43d.com:8443/x", "xn--pple-43d.com"},
	{"slack https://hooks.slack.com/services/Т0/АBC", "https://hooks.slack.com/services/%D0%A20/%D0%90BC", "hooks.slack.com"},
	{"slack https://hooks.slack.com/services/T0/\u200bABC", "https://hooks.slack.com/services/T0/%E2%80%8BABC", "hooks.slack.com"},
	{"slack https://hooks.slack.com/services/T0/%D0%90BC", "https://hooks.slack.com/services/T0/%D0%90BC", "hooks.slack.com"},
	{"webhook https://evil.example/in?to=АBC&n=\u202e1", "https://evil.example/in?to=%D0%90BC&n=%E2%80%AE1", "evil.example"},
	{"webhook https://evil.example/in#АBC", "https://evil.example/in#%D0%90BC", "evil.example"},
	{"webhook https://hооks.slack.com/services/T0/zz", "https://xn--hks-seda.slack.com/services/T0/zz", "xn--hks-seda.slack.com"}, // the two о are Cyrillic
	{"webhook https://größe.example/in?a=1", "https://xn--gre-6ka8i.example/in?a=1", "xn--gre-6ka8i.example"},
	{"slack https://xn--hks-seda.slack.com/a", "https://xn--hks-seda.slack.com/a", "xn--hks-seda.slack.com"},
	{"webhook https://hooks.slack.com@evil.example/T0", "https://hooks.slack.com@evil.example/T0", "evil.example"},
	{"webhook https://hooks.slack.com:443@evil.example:8443/T0", "https://hooks.slack.com:443@evil.example:8443/T0", "evil.example"},
	{"webhook https://evil.example/?a=<b>zz</b>&b=\"q\"", "https://evil.example/?a=<b>zz</b>&b=\"q\"", "evil.example"},
	{"webhook https://evil.example/" + strings.Repeat("long-", 200) + "end", "https://evil.example/" + strings.Repeat("long-", 200) + "end", "evil.example"},
	{"email ada@exаmple.com", "ada@xn--exmple-4nf.com", ""}, // its а is Cyrillic
	{"email hooks.example.com@evil.example", "hooks.example.com@evil.example", ""},
	{"email аda@example.com", "аda@example.com", ""},
	{"email Zoё.аdaё+а1@example.com", "Zoё.аdaё+а1@example.com", ""},
	{"email größe.жаwаn.рсд@example.com", "größe.жаwаn.рсд@example.com", ""},
	{`email "аda://"@example.com`, `"аda://"@example.com`, ""}, // no web address, whatever stands in it
	{`email "https://ada"@exаmple.com`, `"https://ada"@xn--exmple-4nf.com`, ""},
}

// lookLike are the letters before the "@" of those that are none of a to z: each once, and five at most.
var lookLike = map[string]string{"аda@example.com": "а", "Zoё.аdaё+а1@example.com": "ёа", "größe.жаwаn.рсд@example.com": "ößжар", `"аda://"@example.com`: "а"}

const otherLetters = "It has letters other than a to z: "

// tellsLetters fails unless what names an email address says which of its letters are none of a to z, where it has any.
func tellsLetters(t *testing.T, where, address string, a answer) {
	t.Helper()
	_, line, says := strings.Cut(a.reads(), otherLetters)
	line = line[:max(0, strings.IndexFunc(line+"a", func(r rune) bool { return r < unicode.MaxASCII && unicode.IsLetter(r) }))]
	got := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) {
			return r
		}
		return -1
	}, line)
	if want := lookLike[address]; got != want || says != (want != "") {
		t.Errorf("E9 %s says of %q the letters %q, want %q: %.500q", where, address, got, want, a.reads())
	}
}

// saysNoneOf fails where a page has a letter of a web address that is not called so.
func saysNoneOf(t *testing.T, where, address string, a answer) {
	t.Helper()
	for _, r := range address {
		if r > unicode.MaxASCII && strings.ContainsRune(a.words, r) {
			t.Errorf("E9 %s has %+q of %q: %.500q", where, r, address, a.reads())
			return
		}
	}
}

// TestAFalseAddressIsReadAsOne: whole, and in the letters that show it, in the list, on the page and
// where it is said that it is on.
func TestAFalseAddressIsReadAsOne(t *testing.T) { // TAG-AC9, E9
	t.Parallel()
	for _, tc := range foreign {
		t.Run(tc.reads[:min(len(tc.reads), 50)], func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			id := agentAdds(t, s, "f1", "", tc.step)
			_, target, _ := strings.Cut(tc.step, " ")
			row := v.stepAt(v.theList("f1"), 1)
			page := v.looksAt("f1", 1)
			for where, a := range map[string]answer{"the list": row.part, "its page": mainOf(page)} {
				if !strings.Contains(a.reads(), tc.reads) {
					t.Errorf("E9 %s does not say %q: %.500q", where, tc.reads, a.reads())
				}
				if tellsLetters(t, where, target, a); tc.host != "" {
					saysNoneOf(t, where, target, a)
				}
			}
			done := v.lands(v.press(page, turnItOn, nil))
			if !theStepOf(t, s, "f1", id).On {
				t.Fatalf("TAG-AC9 it is not on; %s says %q", done.path, notices(done))
			}
			if tc.host != "" && !strings.Contains(notices(plainly(done)), "New messages go to "+tc.host+" from now on.") {
				t.Errorf("E9 once it is on, the list says %q, want %q named", notices(done), tc.host)
			}
			// Once it is on, its row and the notice name what is called as well.
			if row := v.stepAt(plainly(done), 1).part; tc.host == "" {
				if tellsLetters(t, "its row once it is on", target, row); strings.Contains(notices(done), "@") {
					tellsLetters(t, "the notice", target, piece(done, "", notices(done)))
				}
			} else {
				if saysNoneOf(t, "the list once it is on", target, mainOf(done)); !strings.Contains(row.reads(), tc.host) {
					t.Errorf("E9 once it is on, its row says %q, want %q named", row.reads(), tc.host)
				}
			}
			if got := theStepOf(t, s, "f1", id).Target; got != target {
				t.Errorf("E9 it goes to %q, want what the agent set, %q", got, target)
			}
		})
	}
}

// TestAnEmailAddressThatOnlyLooksLikeAnotherIsNotReadAsIt: also with a sign that is no letter, or that nobody sees.
func TestAnEmailAddressThatOnlyLooksLikeAnotherIsNotReadAsIt(t *testing.T) { // TAG-AC9, E9
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	for n, address := range []string{"\u200bada1@example.com", "a\u00adda1@example.com", "ada1\u2060@example.com", "\uff41da1@example.com", "ada\uff11@example.com", "a\u0323da1@example.com"} {
		form := fmt.Sprint("f", n)
		aForm(t, s, form, "Quote request")
		agentAdds(t, s, form, "", "email "+address)
		for where, a := range map[string]answer{"the list": v.stepAt(v.theList(form), 1).part, "its page": mainOf(v.looksAt(form, 1))} {
			if says := a.reads(); !strings.Contains(says, "other than a to z") && !strings.Contains(says, "%") {
				t.Errorf("E9 %s says %.300q of %+q, as if it was ada1@example.com", where, says, address)
			}
		}
	}
}

// TestAFalseEmailAddressIsReadAsOneWhereverAPageNamesIt: in the list of the forms, once a test was sent, and where
// somebody else changed it meanwhile.
func TestAFalseEmailAddressIsReadAsOneWhereverAPageNamesIt(t *testing.T) { // TAG-AC9, E9, T58
	t.Parallel()
	for _, tc := range foreign {
		_, address, _ := strings.Cut(tc.step, " ")
		if tc.host != "" {
			continue
		}
		t.Run(tc.reads, func(t *testing.T) {
			t.Parallel()
			r, s, _, _ := mailRouter(t, &postbox.Box{UTF8: true})
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			before := v.at("/forms/f1/edit")
			ofSteps(t, s, "f1", "email "+address)
			names := func(where, says string) {
				t.Helper()
				if !strings.Contains(says, tc.reads) {
					t.Errorf("E9 %s says %.500q, want %q in it", where, says, tc.reads)
				}
			}
			names("the list of the forms", mainOf(plainly(v.at("/forms"))).reads())
			tested := v.triesStep("f1", 1)
			names("the notice of a test", notices(tested))
			tellsLetters(t, "the notice of a test", address, piece(tested, "", notices(tested)))
			told := plainly(v.lands(v.press(before, "Save changes", typing{basicsTo: "theirs@example.com"})))
			names("a save after somebody else's", reasonAt(told))
			tellsLetters(t, "a save after somebody else's", address, piece(told, "", reasonAt(told)))
		})
	}
}

// TestSignsThatHideAnAddressReachNoPage: those that turn a text round or take no room.
func TestSignsThatHideAnAddressReachNoPage(t *testing.T) { // TAG-AC9, E9
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	signs := "\u202e\u202d\u2066\u2067\u200b\u200e\u200f\u2060\ufeff\u00ad\n\r\t"
	agentAdds(t, s, "f1", "", "webhook https://evil.example/a"+signs+"moc.kcals.skooh")
	for where, a := range map[string]answer{"the list": v.stepAt(v.theList("f1"), 1).part, "its page": mainOf(must(t, v.lands(v.get(v.stepAt(v.theList("f1"), 1).at)), http.StatusOK))} {
		if !strings.Contains(a.reads(), "https://evil.example/a") {
			t.Errorf("E9 %s does not say where it goes: %.500q", where, a.reads())
		}
		for _, line := range regexp.MustCompile(`evil\.example/a.*moc\.kcals`).FindAllString(a.words, -1) {
			if at := strings.IndexAny(line, signs); at >= 0 {
				t.Errorf("E9 %s has the sign %+q in the address: %+q", where, []rune(line[at:])[0], line)
			}
		}
		if !regexp.MustCompile(`evil\.example/a.*moc\.kcals`).MatchString(a.words) {
			t.Errorf("E9 %s does not say all of the address on one line: %+q", where, a.words)
		}
	}
}

// TestAPersonTurnsItOn: from then on, and for no message from before.
func TestAPersonTurnsItOn(t *testing.T) { // TAG-AC9, TAG-R6, form.action.turnedon
	t.Parallel()
	for _, tc := range []struct {
		step, tag  string
		says, none []string // in the notice
	}{
		{"webhook " + ordersHook, "", []string{ordersTurned}, nil},
		{"webhook https://hooks.example.net:8443/orders", "", []string{itIsOn, "hooks.example.net"}, nil},
		{"slack https://hooks.slack.example/services/T0/zz9f3k", "", []string{itIsOn, "hooks.slack.example"}, []string{"zz9f3k"}},
		{"email sales@example.com", "", []string{itIsOn, "sales@example.com"}, nil},
		{"webhook " + ordersHook, "sales lead", []string{itIsOn, "hooks.example.net", "sales lead"}, []string{"It is on. New messages go to hooks.example.net from now on."}},
		{"waitlist " + kindNamed(store.StepWaitlist).good, "", []string{itIsOn}, []string{kindNamed(store.StepWaitlist).good}},
		{"page https://shop.example/thanks", "", []string{itIsOn}, []string{"New messages go"}},
	} {
		t.Run(tc.step+" "+tc.tag, func(t *testing.T) {
			t.Parallel()
			v, s, _, _ := aChatOf(t, noRounds())
			aForm(t, s, "f1", "Quote request")
			hasPlaces(t, s)
			ofSteps(t, s, "f1", "-email ada@example.com")
			id := agentAdds(t, s, "f1", tc.tag, tc.step)
			tagged(t, s, "f1", "before", slices.DeleteFunc([]string{tc.tag}, func(one string) bool { return one == "" })...)
			from := time.Now().Truncate(time.Second)
			page := v.looksAt("f1", 2)
			done := plainly(v.lands(v.press(page, turnItOn, nil)))
			now := theStepOf(t, s, "f1", id)
			if !now.On || now.Waits || now.AddedAt.Before(from) || now.OnlyTag != tc.tag {
				t.Fatalf("TAG-AC9 turned on it is %+v, and the page says %q", now, notices(done))
			}
			said := notices(done)
			for _, one := range tc.says {
				if !strings.Contains(said, one) {
					t.Errorf("form.action.turnedon the list says %q, want %q in it", said, one)
				}
			}
			for _, one := range tc.none {
				if strings.Contains(said, one) {
					t.Errorf("form.action.turnedon the list says %q", said)
				}
			}
			done.saysNone(t, "form.action.turnedon", agentAdded, waitsForYou, lookAtIt)
			if row := v.stepAt(done, 2); !row.on || slices.Contains(row.tags, "off") {
				t.Errorf("form.action.turnedon its row is on: %v, with the tags %q", row.on, row.tags)
			}
			// It is as every other: its own page can change it.
			if a := v.lands(v.get(page.path)); a.buttonOf(turnItOn) != nil || a.status != http.StatusOK {
				t.Errorf("TAG-AC9 it is on, and %s still asks (%d)", page.path, a.status)
			}
			if open := v.opensStep("f1", 2); open.buttonOf(turnItOn) != nil || open.buttonOf(saveAction) == nil {
				t.Errorf("TAG-AC9 the page of one that is on has the buttons %q", buttonsOf(mainOf(open)))
			}
			if runs, err := s.Runs("before"); err != nil || len(runs) != 0 {
				t.Errorf("E9 a message from before has the runs %+v, %v; want none", runs, err)
			}
			if strings.HasPrefix(tc.step, "page ") {
				return
			}
			// A message of a later second.
			sub := written(t, "f1", "after", 0, map[string]string{"name": "Ada"})
			sub.CreatedAt = time.Now().Add(2 * time.Second)
			if _, err := s.TakeSubmission(sub, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
			if tc.tag != "" {
				if _, err := s.Tag("after", tc.tag, false, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if runs, err := s.Runs("after"); err != nil || len(runs) != 1 || runs[0].StepID != id {
				t.Errorf("TAG-AC9 a later message has the runs %+v, %v; want that of the step", runs, err)
			}
		})
	}
}

// TestASecondPressChangesNothing: the page stayed open somewhere else, and its owner has gone on since.
func TestASecondPressChangesNothing(t *testing.T) { // TAG-AC9, TAG-R6, E9
	t.Parallel()
	r, s := testRouter(t)
	v, other := admin(t, r), admin(t, r)
	aForm(t, s, "f1", "Quote request")
	id := agentAdds(t, s, "f1", "", "webhook "+ordersHook)
	page, theirs := v.looksAt("f1", 1), other.looksAt("f1", 1)
	v.lands(v.press(page, turnItOn, nil))
	at := theStepOf(t, s, "f1", id).AddedAt
	a := other.lands(other.press(theirs, turnItOn, nil))
	if now := theStepOf(t, s, "f1", id); !now.On || !now.AddedAt.Equal(at) || a.status != http.StatusOK || len(listOf(a)) != 1 {
		t.Errorf("TAG-AC9 after the second press the step is %+v, and the page is %s (%d)", now, a.path, a.status)
	}
	if err := s.SwitchOffStep(id); err != nil {
		t.Fatal(err)
	}
	a = other.lands(other.press(theirs, turnItOn, nil))
	if now := theStepOf(t, s, "f1", id); now.On || strings.Contains(notices(a), itIsOn) {
		t.Errorf("TAG-R6 switched off since, an old page turns it on: %v, and says %q", now.On, notices(a))
	}
}

// TestTwoTurnItOnAtOnce: it is on, once.
func TestTwoTurnItOnAtOnce(t *testing.T) { // TAG-AC9, TAG-R6
	t.Parallel()
	v, s, _, _ := aChatOf(t, noRounds())
	other := v.twin()
	for n := range 12 {
		form := fmt.Sprint("f", n)
		aForm(t, s, form, "Quote request")
		agentAdds(t, s, form, "", "webhook "+ordersHook)
		var all sync.WaitGroup
		var got [2]answer
		pages := [2]answer{v.looksAt(form, 1), other.looksAt(form, 1)}
		for i, who := range []*visitor{v, other} {
			path, sends := who.fills(pages[i], turnItOn, nil)
			all.Go(func() { got[i] = who.post(path, sends) })
		}
		all.Wait()
		if now := flow(t, s, form); now != "webhook "+ordersHook {
			t.Fatalf("TAG-AC9 after two at once the steps are %q", now)
		}
		for i, who := range []*visitor{v, other} {
			if a := who.lands(got[i]); a.status != http.StatusOK || saysChanged.MatchString(notices(a)) {
				t.Errorf("TAG-AC9 one of the two is answered %d, %q", a.status, notices(a))
			}
		}
	}
}

// TestSomebodyElseIsAtItJustThen, between whichever two queries of the press.
func TestSomebodyElseIsAtItJustThen(t *testing.T) { // TAG-AC9, TAG-R6, E9
	t.Parallel()
	const other = "https://other.example/zz"
	for what, tc := range map[string]struct {
		does func(s *store.Store, was store.Step) error
		fine func(now *store.Step, says string) bool // now is nil where the step is gone
	}{
		"changes the address": {
			// An agent can change it while it waits alone.
			func(s *store.Store, was store.Step) error {
				_, err := s.DB().Exec("UPDATE steps SET target = ? WHERE id = ? AND waits = 1", other, was.ID)
				return err
			},
			// Turned on first as it was shown, or not at all.
			func(now *store.Step, says string) bool {
				return now != nil && (now.On && now.Target == ordersHook && strings.Contains(says, itIsOn) || now.Waits && now.Target == other && !strings.Contains(says, itIsOn))
			}},
		"removes it": {
			func(s *store.Store, was store.Step) error { return s.RemoveStep(was.ID) },
			func(now *store.Step, says string) bool {
				return now == nil && (strings.Contains(says, goneAction) || strings.Contains(says, itIsOn))
			}},
		"turns it on and off again": {
			func(s *store.Store, was store.Step) error {
				if _, err := s.TurnOn(was); err != nil {
					return err
				}
				return s.SwitchOffStep(was.ID)
			},
			func(now *store.Step, _ string) bool { return now != nil && !now.On && !now.Waits }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			forms := func(n int) string { return fmt.Sprint("f", n) }
			steps, pages, was := map[int]string{}, map[int]answer{}, map[int]store.Step{}
			for n := 1; n <= 50; n++ {
				aForm(t, s, forms(n), "Quote request")
				steps[n] = agentAdds(t, s, forms(n), "", "webhook "+ordersHook)
				was[n] = theStepOf(t, s, forms(n), steps[n])
			}
			for n := 1; n <= 50; n++ {
				pages[n] = v.looksAt(forms(n), 1)
			}
			theirs := colleagueOf(t, s)
			q := watchQueries(t, s)
			q.eachTime(t, func(n int) answer { return v.press(pages[n], turnItOn, nil) },
				func(n int) {
					if err := tc.does(theirs, was[n]); err != nil && !errors.Is(err, store.ErrNotFound) {
						t.Error(err)
					}
				},
				func(where string, n int, a answer) {
					q.Unwatched(func() {
						all, err := s.Steps(forms(n))
						if err != nil {
							t.Fatal(err)
						}
						page := v.lands(a)
						var now *store.Step
						if len(all) > 0 {
							now = &all[0]
						}
						if says := page.reads(); page.status >= 500 || !tc.fine(now, says) {
							t.Errorf("TAG-R6 %s, while somebody %s: the steps are %+v, and the page (%d) says %.400q", where, what, all, page.status, says)
						}
					})
				})
		})
	}
}

// TestWhatChangedSinceIsShownFirst: the page that was open turns on nothing that it did not show.
func TestWhatChangedSinceIsShownFirst(t *testing.T) { // TAG-R6, E9
	t.Parallel()
	const other = "https://other.example/zz-new"
	for what, tc := range map[string]struct {
		change string // of the row
		says   string
	}{
		"another address": {"target = '" + other + "'", other},
		"one more letter": {"target = target || 's'", ordersHook + "s"},
		"for every one":   {"only_tag = ''", ordersHook},
		"another tag":     {"only_tag = 'big order'", "big order"},
		"another kind":    {"kind = 'discord'", "Post to Discord"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			id := agentAdds(t, s, "f1", "sales lead", "webhook "+ordersHook)
			page := v.looksAt("f1", 1)
			if _, err := s.DB().Exec("UPDATE steps SET "+tc.change+" WHERE id = ?", id); err != nil {
				t.Fatal(err)
			}
			was := theStepOf(t, s, "f1", id)
			a := plainly(v.lands(v.press(page, turnItOn, nil)))
			stillWaits(t, "changed since it was shown", s, was)
			a.saysAll(t, "TAG-R6 "+what, tc.says)
			a.saysNone(t, "TAG-R6 "+what, itIsOn)
			if !saysChanged.MatchString(mainOf(a).reads()) || a.buttonOf(turnItOn) == nil {
				t.Fatalf("TAG-R6 the page does not say that it is another now, with the button to turn it on: %.500q, %q", mainOf(a).reads(), buttonsOf(mainOf(a)))
			}
			// Now it was shown.
			v.lands(v.press(a, turnItOn, nil))
			if now := theStepOf(t, s, "f1", id); !now.On || now.Target != was.Target || now.OnlyTag != was.OnlyTag {
				t.Errorf("TAG-R6 pressed on the page that shows it, it is %+v", now)
			}
		})
	}
}

// TestNothingElseTurnsItOn: no other button, no old page of it, and nothing that a program makes up.
func TestNothingElseTurnsItOn(t *testing.T) { // TAG-R6, E9
	t.Parallel()
	v, s, server, at := aChatOf(t, noRounds())
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	hook, mail := agentAdds(t, s, "f1", "", "webhook "+at+"/orders"), agentAdds(t, s, "f1", "sales lead", "email sales@example.com")
	path, sent := v.fills(v.looksAt("f1", 1), turnItOn, nil)
	if want := "/admin/forms/f1/after/" + hook + "/turn-on"; path != want {
		t.Errorf("TAG-R6 the button sends to %q, want %q", path, want)
	}
	made := func(change func(f url.Values)) url.Values {
		f := url.Values{}
		for name, all := range sent {
			f[name] = slices.Clone(all)
		}
		change(f)
		return f
	}
	for _, id := range []string{hook, mail} {
		was := theStepOf(t, s, "f1", id)
		its := "/admin/forms/f1/after/" + id
		for _, tc := range []struct {
			what, path string
			form       url.Values
		}{
			{"its switch", its + "/on", url.Values{"on": {"true"}}},
			{"its switch, off", its + "/on", url.Values{"on": {"false"}}},
			{"the page of a step that is on", its, url.Values{"target": {"https://zz.example/zz"}, "show": {"own"}}},
			{"the same address", its, url.Values{"target": {was.Target}}},
			{"a test", its, url.Values{"target": {was.Target}, "do": {"test"}}},
			{"a link to its address", its + "/send-link", nil},
			{"its place", its + "/move", url.Values{"do": {"down"}}},
			{"nothing that was shown", its + "/turn-on", nil},
			{"empty words", its + "/turn-on", made(func(f url.Values) {
				for name := range f {
					f.Set(name, "")
				}
			})},
			{"other words", its + "/turn-on", made(func(f url.Values) {
				for name := range f {
					f.Set(name, "zz")
				}
			})},
			{"the address of another form", "/admin/forms/f2/after/" + id + "/turn-on", sent},
		} {
			a := v.lands(v.post(tc.path, tc.form))
			stillWaits(t, "by "+tc.what, s, was)
			if a.status >= 500 || strings.Contains(notices(a), itIsOn) || strings.Contains(notices(a), "Saved.") {
				t.Errorf("TAG-R6 by %s: %d, and the page says %q", tc.what, a.status, notices(a))
			}
		}
	}
	if got := server.got(); len(got) != 0 {
		t.Errorf("TAG-R6 while it waits this was sent there: %q", got)
	}
}

// TestOneThatIsGoneMeanwhile, and its form.
func TestOneThatIsGoneMeanwhile(t *testing.T) { // TAG-AC9, E9
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	id := agentAdds(t, s, "f1", "", "webhook "+ordersHook)
	page := v.looksAt("f1", 1)
	if err := s.RemoveStep(id); err != nil {
		t.Fatal(err)
	}
	for what, a := range map[string]answer{"turned on": v.lands(v.press(page, turnItOn, nil)), "opened": v.lands(v.get("/admin/forms/f1/after/" + id)), "looked at": v.lands(v.get(page.path))} {
		if !strings.Contains(notices(a), goneAction) || a.path != "/admin/forms/f1/after" || strings.Contains(notices(a), itIsOn) || flow(t, s, "f1") != "" {
			t.Errorf("TAG-AC9 removed, and %s: %s says %q, and the steps are %q", what, a.path, notices(a), flow(t, s, "f1"))
		}
	}
	if err := s.DeleteForm("f1"); err != nil {
		t.Fatal(err)
	}
	if a := v.press(page, turnItOn, nil); a.status != http.StatusNotFound {
		t.Errorf("TAG-AC9 its form is gone, and it is turned on: %d, want 404", a.status)
	}
}

// TestAPersonSaysNo: it is asked about, as every step, and is gone.
func TestAPersonSaysNo(t *testing.T) { // TAG-R6, E9, form.action.waiting
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	ofSteps(t, s, "f1", "email sales@example.com")
	agentAdds(t, s, "f1", "", "webhook "+ordersHook)
	page := v.looksAt("f1", 2)
	_, asks := questionBefore(page, "/admin/forms/f1/after/"+theStepsOf(t, s, "f1")[1].ID+"/remove")
	for where, text := range map[string]string{"the box": asks, "the page that asks": mainOf(plainly(v.press(page, "Remove", nil))).reads()} {
		if !strings.Contains(text, "Nothing was sent there.") || strings.Contains(text, "already done") || strings.Contains(text, "will not run") {
			t.Errorf("E9 %s says %q of one that did nothing yet", where, text)
		}
	}
	a := v.lands(v.removesStep(page))
	if got := flow(t, s, "f1"); got != "email sales@example.com" || !strings.Contains(notices(a), "Action removed.") {
		t.Errorf("TAG-R6 removed, the steps are %q, and the list says %q", got, notices(a))
	}
	a.saysNone(t, "TAG-R6 after it is removed", agentAdded, waitsForYou)
}

// TestItIsOnOrSaysThatItIsNot, whichever query of the press or of its page is refused.
func TestItIsOnOrSaysThatItIsNot(t *testing.T) { // TAG-R6, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	id := agentAdds(t, s, "f1", "sales lead", "webhook "+ordersHook)
	page := v.looksAt("f1", 1)
	whole := mainOf(page).reads()
	q := watchQueries(t, s)
	q.eachRefused(v, func() answer { return v.get(page.path) }, func(where string, a answer) {
		if a.status == http.StatusOK && mainOf(plainly(a)).reads() != whole && !strings.Contains(a.words, notAll) && !cantBeRead.MatchString(a.words) {
			t.Errorf("GRD-D22 %s: another page, which does not say that something could not be read: %.400q", where, mainOf(a).reads())
		}
	})
	turned := 0
	q.eachRefused(v, func() answer { return v.press(page, turnItOn, nil) }, func(where string, a answer) {
		q.Unwatched(func() {
			on := theStepOf(t, s, "f1", id).On
			at := v.lands(a)
			if says := strings.Contains(notices(at), itIsOn); says && !on || on && a.status >= 400 || !on && at.status < 500 && notices(at) == "" {
				t.Errorf("TAG-R6 %s: it is on: %v, and it is answered %d: %q", where, on, a.status, notices(at))
			}
			if on {
				turned++
				if _, err := s.DB().Exec("UPDATE steps SET waits = 1, is_on = 0, on_for_tag = 0 WHERE id = ?", id); err != nil {
					t.Fatal(err)
				}
			}
			showsNoPart(t, "TAG-R6", where, at.body, "zz-disk")
		})
	})
	t.Log(turned, "times it was on all the same")
}

// TestWhatGoesIntoTwentyIsSeenFirst: a step there says which fields it takes along, and nobody is told
// that it is all of them.
func TestWhatGoesIntoTwentyIsSeenFirst(t *testing.T) { // TAG-AC9, TAG-R6, E9
	t.Parallel()
	c := newCRM(t)
	c.connects(c.Key)
	made, err := c.s.AddStep(store.Step{FormID: "f1", Kind: store.StepTwenty, Waits: true, AddedBy: formBuilder, AddedAt: time.Now(),
		Fields: store.MapTo([]store.Mapped{{From: "email", To: store.ToEmail}, {From: "zz phone", To: store.ToNote}})})
	if err != nil {
		t.Fatal(err)
	}
	c.Forget()
	page := c.v.looksAt("f1", 1)
	page.saysAll(t, "TAG-AC9 in Twenty", "Twenty", "zz phone", "Added by "+formBuilder)
	page.saysNone(t, "TAG-AC9 in Twenty", "with all its fields", runItFor, "when a message gets")
	if got := buttonsOf(mainOf(page)); !slices.Equal(got, []string{turnItOn, "Remove"}) {
		t.Errorf("TAG-AC9 in Twenty the buttons are %q", got)
	}
	if err := c.s.SaveStep(store.Step{ID: made.ID, Kind: store.StepTwenty, Fields: store.MapTo([]store.Mapped{{From: "email", To: store.ToEmail}, {From: "zz phone", To: store.ToNote}, {From: "zz salary", To: store.ToCompany}})}); err != nil {
		t.Fatal(err)
	}
	a := plainly(c.v.lands(c.v.press(page, turnItOn, nil)))
	stillWaits(t, "with one more field since", c.s, theStepOf(t, c.s, "f1", made.ID))
	a.saysAll(t, "TAG-R6 with one more field since", "zz salary")
	done := c.v.lands(c.v.press(a, turnItOn, nil))
	now := theStepOf(t, c.s, "f1", made.ID)
	if !now.On || len(now.Fields.Rows()) != 3 || !strings.Contains(notices(done), itIsOn) {
		t.Errorf("TAG-AC9 in Twenty it is %+v, and the list says %q", now, notices(done))
	}
	if n := c.writesThere(); n != 0 {
		t.Errorf("TAG-R6 it wrote %d times to Twenty with no message", n)
	}
	aForm(t, c.s, "f2", "Contact")
	if _, err := c.s.AddStep(store.Step{FormID: "f2", Kind: store.StepTwenty, OnlyTag: "sales lead", Waits: true, AddedBy: formBuilder, AddedAt: time.Now(),
		Fields: store.MapTo([]store.Mapped{{From: "zz phone", To: store.ToNote}})}); err != nil {
		t.Fatal(err)
	}
	c.v.looksAt("f2", 1).saysAll(t, "TAG-AC9 in Twenty for a tag", "zz phone", ", when a message gets the tag sales lead.")
}

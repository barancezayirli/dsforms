package main

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
)

// What it takes to let an agent run the hosted service, beside being signed in as its owner: the password, so that a
// session somebody else got hold of isn't enough, and an email that says so (T66 of phase 6, decided 2026-12-30). And
// what is kept of an app that waits for its answer. The driver is in hosted_owner_test.go.

// letIn is what the email about an agent that was let in is called.
const letIn = "An agent was let in"

// whoLooks is the table with who has the question of an agent open, so that its app isn't pushed out meanwhile: every look
// at the page is noted there, also one that ends in nothing.
const whoLooks = "owner_looks"

// agentsPage is where the owner disconnects one, wherever their organizations are.
const agentsPage = site + "/admin/account"

// TestLettingAnAgentInAsksForThePassword, as deleting the account does: a wrong one, none, or the right one after too many
// wrong ones lets nobody in, and leaves what was ticked. To say no asks for none.
func TestLettingAnAgentInAsksForThePassword(t *testing.T) { // LCH-R9, LCH-AC9, service.approve
	t.Parallel()
	h, box := withMail(t)
	a, ben := h.appAt(forTheOwner, "Claude"), h.as(h.ben, h.box)
	page := ben.askedBy(a)
	if got := page.buttonOf("Allow").fields[herPassword]; got != approvesWith {
		t.Fatalf("LCH-AC9 the field %q is sent as %q, want %q: %.600s", herPassword, got, approvesWith, page.reads())
	}
	was := dbfail.Keep(t, h.main.DB())
	answers := func(page answer, password string) answer {
		return ben.answers(page, "Allow", func(f url.Values) { f["scopes"] = []string{mayStop}; f.Set(approvesWith, password) })
	}
	refused := func(what string, got answer) {
		t.Helper()
		if codeOf(t, got) != "" || got.to != "" || was.ChangedBut(whoLooks) != "" {
			t.Errorf("LCH-R9 with %s he is sent to %q (%d), with %s", what, got.to, got.status, was.ChangedBut(whoLooks))
		}
		got.saysAll(t, "LCH-R9 with "+what, "Let Claude run the service?")
		isAsWritten(t, "LCH-AC9 what is ticked with "+what, rightsTicked(got), map[string]bool{mayLook: false, mayStop: true, mayAskToDelete: false})
	}
	last := page
	for what, typed := range map[string]string{"none": "", "a blank": " ", "a wrong one": theirs, "a blank too many": theirPassphrase + " ", "other capitals": strings.ToUpper(theirPassphrase), "one far too long": strings.Repeat("x", 5000)} {
		h.later(time.Hour) // or it is too many
		last = answers(ben.askedBy(a), typed)
		refused(what, last)
		last.saysAll(t, "LCH-R9 with "+what, handler.NotCurrentPassword)
		if strings.TrimSpace(typed) != "" && strings.Contains(last.body, `value="`+typed) {
			t.Errorf("LCH-R9 the page has the password %.20q in it", typed)
		}
	}
	without := ben.answers(ben.askedBy(a), "Allow", func(f url.Values) { f["scopes"] = []string{mayStop}; f.Del(approvesWith) })
	refused("a page of before, that didn't ask", without)

	no := ben.answers(ben.askedBy(a), "Don't allow", nil)
	if to, err := url.Parse(no.to); err != nil || to.Query().Get("error") != "access_denied" {
		t.Errorf("LCH-AC9 he says no without a password, and is sent to %q (%d)", no.to, no.status)
	}
	h.settled()
	if n := len(lettersTo(box, h.ben.Username)); n != 0 {
		t.Errorf("LCH-R9 nobody was let in, and he got %d emails", n)
	}

	// The question that was refused is answered again as it stands, and nothing of it is lost on the way.
	h.later(time.Hour)
	if p := a.fetches(codeOf(t, answers(last, theirPassphrase))); p.status != http.StatusOK || p.Scope != mayStop {
		t.Errorf("LCH-R9 with the password after a wrong one the agent is given %d %.300q", p.status, p.said)
	}
}

// TestThePasswordForAnAgentCanNotBeTriedOut: the tries are counted with those of signing in, on either side: as many from
// one place, and as many for one email from many (as TestANewPasswordEndsTheCountsOfBefore has them). Nothing typed is no try.
func TestThePasswordForAnAgentCanNotBeTriedOut(t *testing.T) { // LCH-R9, ORG-AC7
	t.Parallel()
	const one = "198.51.100.7"
	for where, w := range map[string]struct {
		most int
		many bool
	}{"from one place": {5, false}, "from many places": {20, true}} {
		for how, atPage := range map[string]bool{"on the page": true, "at signing in": false} {
			t.Run(how+", "+where, func(t *testing.T) {
				t.Parallel()
				h := theService(t, withOwner)
				a := h.appAt(forTheOwner, "Claude")
				// comes is a browser at the next place, and ben is one there in which he is signed in.
				comes := func() *visitor {
					if w.many {
						return h.browser()
					}
					return newVisitor(t, from{one, h})
				}
				ben := func() *visitor {
					v := h.as(h.ben, h.box)
					v.r = comes().r
					return v
				}
				allows := func(v *visitor, password string) answer {
					return v.answers(v.askedBy(a), "Allow", func(f url.Values) { f["scopes"] = []string{mayLook}; f.Set(approvesWith, password) })
				}
				// He signed in here, with the password, before anybody tried any.
				own := h.browser()
				own.root = rootOf(h.box)
				if own.signsIn(h.ben.Username, theirPassphrase); !reachesApp(own) {
					t.Fatal("the password there is does not sign in")
				}

				for range w.most + 1 {
					if got := allows(ben(), ""); got.status != http.StatusOK || !strings.Contains(got.reads(), handler.NotCurrentPassword) {
						t.Fatalf("LCH-R9 with nothing typed he is answered %d: %.300s", got.status, got.reads())
					}
				}
				after, last := slowed(t, "the password "+how, func(n int) answer {
					if !atPage {
						return comes().signsIn(h.ben.Username, theirs)
					}
					return allows(ben(), []string{theirs, " "}[n%2]) // a blank is a password too
				})
				if after != w.most {
					t.Errorf("LCH-R9 %d wrong ones are looked at, want %d", after, w.most)
				}
				if atPage {
					last.saysAll(t, "LCH-R9 after many", handler.TooManyTries, "Let Claude run the service?")
				}
				got := allows(ben(), theirPassphrase)
				if got.status != http.StatusTooManyRequests || codeOf(t, got) != "" {
					t.Errorf("LCH-R9 the right one after too many is answered %d, want 429 as each", got.status)
				}
				got.saysAll(t, "LCH-R9 the right one after too many", handler.TooManyTries)
				if got := comes().signsIn(h.ben.Username, theirPassphrase); got.status != http.StatusTooManyRequests {
					t.Errorf("LCH-R9 after too many, signing in is answered %d, want 429", got.status)
				}
				if h.getsIn(h.ben.Username, theirPassphrase) == w.many {
					t.Errorf("LCH-R9 from a place where nobody tried any the right one signs in: %v", !w.many)
				}
				// Nobody else shuts him out of the browser in which he signed in.
				if got := allows(own, theirPassphrase); codeOf(t, got) == "" {
					t.Errorf("LCH-R9 in the browser in which he signed in he is answered %d: %.300s", got.status, got.reads())
				}
			})
		}
	}
}

// TestTheOwnerIsToldOfAnAgentThatWasLetIn, once, with what it may do and where to end it. What the app calls itself is
// text there, and stands in no subject.
func TestTheOwnerIsToldOfAnAgentThatWasLetIn(t *testing.T) { // LCH-R9, email.service.agent
	t.Parallel()
	h, box := withMail(t)
	ben := h.as(h.ben, h.box)
	h.appAt(forTheOwner, "Claude <b>https://evil.example/now</b>").letsRun(ben, mayLook, mayStop)
	told := mailTo(t, box, h.ben.Username, 1)
	if told.Subject != letIn {
		t.Errorf("LCH-R9 the email is called %q, want %q", told.Subject, letIn)
	}
	told.Says(t, letIn, "Claude", "Look things up", "Stop and start", "It was not you?")
	told.NeverSays(t, "Ask to delete")
	told.LoadsNothing(t, agentsPage)
	if !slices.Contains(told.Page.Links(), agentsPage) {
		t.Errorf("LCH-R9 the email leads to %q, want to the page where an agent is disconnected", told.Page.Links())
	}
	h.settled()
	for _, m := range box.Got() {
		if m.Open(t).Subject == letIn && !slices.Equal(m.To, []string{h.ben.Username}) {
			t.Errorf("LCH-R9 the email about the agent goes to %q too", m.To)
		}
	}
	if n := len(lettersTo(box, h.ben.Username)); n != 1 {
		t.Errorf("LCH-R9 of one agent he is told %d times", n)
	}
	must(t, ben.lands(ben.get(strings.TrimPrefix(agentsPage, site))), http.StatusOK)

	h.appAt(forTheOwner, "Another").letsRun(ben, mayAskToDelete)
	next := mailTo(t, box, h.ben.Username, 2)
	next.Says(t, "Another", "Ask to delete")
	next.NeverSays(t, "Look things up", "Stop and start", "Claude")
}

// TestAnAgentIsLetInWhereTheEmailCanNotGo, and the log says that the owner wasn't told.
func TestAnAgentIsLetInWhereTheEmailCanNotGo(t *testing.T) { // LCH-R9
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	h, box := withMail(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if slices.Contains(m.To, whoRunsIt) {
			return "550 5.7.1 zz-refused " + whoRunsIt
		}
		return ""
	}})
	a := h.appAt(forTheOwner, "Zz-Claude")
	said := ownprocess.LogOf(t)
	code := a.letsRun(h.as(h.ben, h.box), mayLook)
	h.settled()
	log := said.String()
	if p := a.fetches(code); p.status != http.StatusOK {
		t.Errorf("LCH-R9 the email about it is refused, and the agent is given %d %.300q", p.status, p.said)
	}
	if n := len(lettersTo(box, h.ben.Username)); n != 0 {
		t.Fatalf("the box took %d emails, so this tests nothing", n)
	}
	told := slices.DeleteFunc(strings.Split(log, "\n"), func(line string) bool {
		return !strings.Contains(line, "zz-refused") && !strings.Contains(line, "email") || !strings.Contains(line, h.ben.ID) && !strings.Contains(line, a.id)
	})
	if len(told) != 1 {
		t.Errorf("LCH-R9 the owner couldn't be told, and %d lines of the log say so, want one with the id of the account or the agent:\n%s", len(told), log)
	}
	for _, word := range []string{h.ben.Username, "Zz-Claude", theirPassphrase} {
		if strings.Contains(log, word) {
			t.Errorf("LCH-R9 the log has %q in it:\n%s", word, log)
		}
	}
}

// TestTheLogNamesWhatAnAgentMayDo, in the three words of ours, whatever the app asked for.
func TestTheLogNamesWhatAnAgentMayDo(t *testing.T) { // LCH-R9, LCH-R13
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	h := theService(t, withOwner)
	ben := h.as(h.ben, h.box)
	all := []string{mayLook, mayStop, mayAskToDelete}
	for _, given := range [][]string{{mayLook}, {mayLook, mayStop}, {mayAskToDelete}, all} {
		a := h.appAt(forTheOwner, "Zz-Claude")
		log := ownprocess.Logged(func() { a.letsRun(ben, given...); h.settled() })
		lines := slices.DeleteFunc(strings.Split(log, "\n"), func(line string) bool { return !strings.Contains(line, "approved") })
		if len(lines) != 1 || !strings.Contains(lines[0], h.ben.ID) || !strings.Contains(lines[0], a.id) {
			t.Fatalf("LCH-R9 an agent was let in, and the log says\n%s", log)
		}
		if strings.Contains(log, "Zz-Claude") || strings.Contains(log, h.ben.Username) {
			t.Errorf("LCH-R13 the log has what the agent calls itself, or the owner's address:\n%s", log)
		}
		_, after, _ := strings.Cut(lines[0], a.id)
		for _, right := range all {
			if strings.Contains(after, right) != slices.Contains(given, right) {
				t.Errorf("LCH-R9 an agent was given %q, and the log says %q", given, lines[0])
			}
		}
	}
}

// TestAnAgentWhoseQuestionIsOpenIsNotPushedOut by others that register behind its address, until it is answered. One that
// nobody looks at makes room, and so does one that somebody else than the owner asked about.
func TestAnAgentWhoseQuestionIsOpenIsNotPushedOut(t *testing.T) { // LCH-R9, ORG-AC15, E16
	t.Parallel()
	h := theService(t, withOwner)
	ben, ada := h.as(h.ben, h.box), h.as(h.ada, h.acme)
	registers := keepApps(h.main.Agents)
	crowd := func(a *app) {
		t.Helper()
		h.later(2 * time.Second)         // the oldest goes first
		for range appsFromOnePlace + 1 { // past the limit of a minute, which is another test's
			_, err := registers(a.v.r.(from).ip, "One of many", []string{callback}, []string{"authorization_code", "refresh_token"})
			h.must(err)
		}
	}
	isGone := func(what string, a *app) {
		t.Helper()
		if is := sameAnswer(h.neverWas(ben, "GET", forTheOwner), ben.get(a.question)); is != "" {
			t.Fatalf("LCH-R9 %s, and %d others came from its place: %s", what, appsFromOnePlace+1, is)
		}
	}
	unseen := h.appAt(forTheOwner, "Unseen")
	crowd(unseen)
	isGone("nobody looks at an agent", unseen)
	others := h.appAt(forTheOwner, "Others")
	must(t, ada.get(others.question), http.StatusNotFound)
	crowd(others)
	isGone("somebody else asked about an agent", others)

	open := h.appAt(forTheOwner, "Open")
	page := ben.askedBy(open)
	crowd(open)
	got := ben.answers(page, "Allow", func(f url.Values) { f["scopes"] = []string{mayLook}; f.Set(approvesWith, theirPassphrase) })
	if code := codeOf(t, got); code == "" {
		t.Errorf("LCH-R9 the owner has the question of an agent open, %d others come from its place, and his answer is worth %d: %.300s", appsFromOnePlace+1, got.status, got.reads())
	} else if p := open.fetches(code); p.status != http.StatusOK {
		t.Errorf("LCH-R9 an agent that others would have pushed out is given %d %.300q", p.status, p.said)
	}

	refused := h.appAt(forTheOwner, "Refused")
	ben.answers(ben.askedBy(refused), "Don't allow", nil)
	crowd(refused)
	isGone("the owner doesn't allow an agent", refused)
}

// TestWhatIsNoOnesAnyMoreIsRemoved: an app that nobody let in goes, and an access that ran out stays as long as its key,
// so that the agent is told to renew it instead of being a stranger.
func TestWhatIsNoOnesAnyMoreIsRemoved(t *testing.T) { // LCH-R9
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withOwner)
		g, waits := h.run(), h.appAt(forTheOwner, "Waits")
		there := func(id string) string {
			return value(t, h.main.DB(), "SELECT count(*) FROM owner_clients WHERE id = '"+id+"'")
		}
		if there(waits.id) != "1" {
			t.Fatal("the app that waits is not there, so this tests nothing")
		}
		h.later(3 * time.Hour)
		time.Sleep(cleanOwnersEvery + time.Minute)
		if there(waits.id) != "0" || there(g.app.id) != "1" {
			t.Errorf("LCH-R9 three hours later there are %s of the app that nobody let in, and %s of the one that was", there(waits.id), there(g.app.id))
		}
		if a := h.speaks(forTheOwner, g.Access, initialize); a.status != http.StatusUnauthorized || !strings.Contains(a.header.Get("WWW-Authenticate"), "resource_metadata") {
			t.Errorf("LCH-R9 with an access that ran out two hours ago it is answered %d, want to renew it", a.status)
		}
		if p := g.app.renews(g.Refresh); p.status != http.StatusOK {
			t.Errorf("LCH-R9 three hours later it renews its access: %d %q", p.status, p.said)
		}
	})
}

// TestWhoeverGuessesTheOwnersTokensIsStopped, as at the customers' address, and nobody else is.
func TestWhoeverGuessesTheOwnersTokensIsStopped(t *testing.T) { // LCH-R9, ORG-AC7
	t.Parallel()
	onAHeldClock(t, func(t *testing.T) {
		h := theService(t, withOwner)
		g := h.run()
		asks := func(v *visitor, token string) answer {
			req := mcpRequest(initialize, token)
			req.URL.Path, req.RequestURI = forTheOwner+"/mcp", forTheOwner+"/mcp"
			return v.send(req)
		}
		guesses, busy := h.browser(), h.browser()
		for n := range mcpMaxTokenFailures {
			if a := asks(guesses, "fwd_zz-guess"); a.status != http.StatusNotFound {
				t.Fatalf("LCH-R9 guess %d is answered %d", n+1, a.status)
			}
		}
		if a := asks(guesses, g.Access); a.status != http.StatusTooManyRequests {
			t.Errorf("LCH-R9 after %d guesses the right one is answered %d, want 429 as each", mcpMaxTokenFailures, a.status)
		}
		for n := range mcpRateBurst {
			if a := asks(busy, g.Access); a.status != http.StatusOK {
				t.Fatalf("LCH-R9 meanwhile request %d of the agent is answered %d", n+1, a.status)
			}
		}
		if a := asks(busy, g.Access); a.status != http.StatusTooManyRequests {
			t.Errorf("LCH-R9 after %d requests at once one more is answered %d, want 429", mcpRateBurst, a.status)
		}
		time.Sleep(mcpTokenLockout + time.Second)
		for who, v := range map[string]*visitor{"whoever guessed": guesses, "the agent": busy} {
			if a := asks(v, g.Access); a.status != http.StatusOK {
				t.Errorf("LCH-R9 %s comes again later, with a good token, and is answered %d", who, a.status)
			}
		}
	})
}

// TestWhatStandsInTheOtherListIsWorthNothing: rows that no page or command would leave there, put in by hand, so that each
// lock holds without the ones before it. An app of both sides, a token of somebody else, an agent of somebody else.
func TestWhatStandsInTheOtherListIsWorthNothing(t *testing.T) { // LCH-R9, LCH-AC9
	t.Parallel()
	h := theService(t, withApps)
	ben := h.as(h.ben, h.box)
	theirs := h.app("Assistant")
	h.exec("INSERT INTO owner_clients SELECT * FROM oauth_clients WHERE id = ?", theirs.id)
	was := dbfail.Keep(t, h.main.DB())
	form := ben.askedBy(theirs).buttonOf("Allow")
	form.values["scopes"] = []string{mayLook}
	form.values.Set(approvesWith, theirPassphrase)
	if got := ben.post(forTheOwner+approving, form.values); codeOf(t, got) != "" || got.status < 400 {
		t.Errorf("LCH-R9 the customers' page is answered at the owner's address, for an app that both know: %d, to %q, with %s", got.status, got.to, was.Changed())
	}

	g := h.run()
	h.exec("UPDATE owner_tokens SET user_id = ?", h.ada.ID)
	h.isNobody("a token of somebody else for the owner's agent", g.Access)
	h.exec("UPDATE owner_grants SET user_id = ?", h.ada.ID)
	h.isNobody("a token of an agent of somebody else", g.Access)
	for _, who := range []access.User{h.ada, h.ben} {
		if page := accountOf(t, h.as(who, h.box)); runners(page) != 0 {
			t.Errorf("LCH-R9 %s is shown an agent that isn't the owner's: %.600s", who.Username, page.reads())
		}
	}
}

// TestWhileItCanNotBeToldWhoRunsItNobodyIsLetIn, and nobody hears that there is no such address: an agent that did would
// think that it is let in no more.
func TestWhileItCanNotBeToldWhoRunsItNobodyIsLetIn(t *testing.T) { // LCH-R9
	t.Parallel()
	h := theService(t, withOwner)
	g, main := h.run(), dbfail.Watch(t, h.main.DB())
	for what, ask := range map[string]func() answer{
		"the agent":                  func() answer { return h.speaks(forTheOwner, g.Access, initialize) },
		"a stranger":                 func() answer { return h.speaks(forTheOwner, "fwd_zz-guess", initialize) },
		"where to sign in":           func() answer { return h.browser().get(ownersServer) },
		"an app that wants to begin": func() answer { return registersAt(h.browser(), forTheOwner, "Another") },
	} {
		var got answer
		if asked := main.During(func(int) bool { return true }, func() { got = ask() }); asked == 0 {
			t.Fatalf("LCH-R9 %s: the main database is not asked, so this tests nothing", what)
		}
		if got.status < 500 || strings.Contains(strings.ToLower(got.body), "sql") || strings.Contains(got.body, h.ben.Username) {
			t.Errorf("LCH-R9 %s, while nothing can be read, is answered %d %.200q", what, got.status, got.body)
		}
	}
	g.works("when all is well again,")
}

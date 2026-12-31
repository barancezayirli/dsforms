package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// OpenPanel is away, slow, or not set (T69 of phase 6; LCH-R6, E16), at the whole service and at the program as it is built. How
// long one event is waited for, and how many may wait, is in internal/usage.

// TestNobodyWaitsForOpenPanel: while it holds one request and answers none, every page and every step is answered.
func TestNobodyWaitsForOpenPanel(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	form := c.makesForm(v, "Quotes")
	c.came()
	// Whoever would wait for it is answered only once a request there is over. That happens by itself after two seconds,
	// so on a computer that is busy it may be so by chance, and not each of ten times.
	waits := func(what string, does func(n int)) {
		t.Helper()
		for n := range 10 {
			letGo := c.panel.Holds(t)
			c.someone().get("/pricing") // so that one is held
			support.Comes(t, "a request that is held", func() (any, bool) { over := c.panel.Over(); return over, len(c.panel.All()) > over })
			over := c.panel.Over()
			does(n)
			waited := c.panel.Over() != over
			letGo()
			c.came()
			if !waited {
				return
			}
		}
		t.Errorf("E16 %s is answered only once OpenPanel has answered", what)
	}
	waits("a page of the website", func(int) { must(t, c.someone().get("/"), http.StatusOK) })
	waits("a sign-up", func(n int) {
		who := fmt.Sprintf("zz-%d@people.example", n)
		c.someone().signsUp(who, hers).saysAll(t, "ORG-AC1", checkMail)
	})
	waits("a form that is made", func(n int) { c.makesForm(v, fmt.Sprint("Form ", n)) })
	waits("a message", func(n int) { c.isWritten(form, 10+n) })
}

// TestAServiceGoesOnWithoutOpenPanel, whatever it says, and tells what comes once it is back.
func TestAServiceGoesOnWithoutOpenPanel(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	c := thatCounts(t)
	c.panel.Answers(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "zz", http.StatusInternalServerError) })
	v := c.comesIn(c.someone(), olive)
	form := c.makesForm(v, "Quotes")
	c.areTold("E16", "while it is broken", signedUp, firstForm)
	c.panel.Answers(nil)
	c.isWritten(form, 1)
	c.settled() // it is counted behind the answer
	c.startsAgain(c.asBefore)
	c.behind.Round(t.Context())
	c.areTold("LCH-R6", "once it is back", signedUp, firstForm, firstOne)
}

// TestAStepIsNotToldTwiceByAStopInTheMiddleOfIt: the service ends while OpenPanel has it and says nothing.
func TestAStepIsNotToldTwiceByAStopInTheMiddleOfIt(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	c := thatCounts(t)
	v := c.comesIn(c.someone(), olive)
	c.came()
	letGo := c.panel.Holds(t)
	form := c.makesForm(v, "Quotes")
	support.Comes(t, "the first form", func() (any, bool) {
		all := c.panel.All()
		return all, slices.ContainsFunc(all, func(one usagetest.Came) bool { return one.Name == firstForm })
	})
	c.isWritten(form, 1) // which waits behind it
	c.startsAgain(c.asBefore)
	letGo()
	c.behind.Round(t.Context())
	c.isWritten(form, 2)
	times := map[string]int{}
	for _, one := range c.steps() {
		times[one.Name]++
	}
	if times[firstForm] != 1 || times[firstOne] > 1 || times[signedUp] != 1 {
		t.Errorf("LCH-R6 after a stop in the middle OpenPanel was told %v, want none of them twice", times)
	}
}

// ---- where nothing is counted ----

// TestWithoutItsSettingsNothingIsCounted: the same use, and nobody is asked.
func TestWithoutItsSettingsNothingIsCounted(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	c := thatCounts(t, func(d *hostedDeps) {
		d.cfg.Hosted.OpenPanelURL, d.cfg.Hosted.OpenPanelID, d.cfg.Hosted.OpenPanelSecret = "", "", ""
	})
	v := c.comesIn(c.someone(), olive)
	c.isWritten(c.makesForm(v, "Quotes"), 1)
	c.buys(v, "small")
	c.settled()
	if n := c.panel.Connections(); n != 0 {
		t.Errorf("E16 without its settings OpenPanel was asked %d times", n)
	}
}

// tellsBy are the settings by which the built program finds a made-up OpenPanel.
func tellsBy(p *usagetest.Panel) []string {
	return []string{"OPENPANEL_URL=" + p.URL, "OPENPANEL_CLIENT_ID=" + usagetest.ID, "OPENPANEL_CLIENT_SECRET=" + usagetest.Secret}
}

// TestTheBuiltProgramTellsOpenPanel, and says nothing of whom in its log. Told to end while OpenPanel says nothing, it ends.
func TestTheBuiltProgramTellsOpenPanel(t *testing.T) { // LCH-R6, LCH-R7, E14, E16
	t.Parallel()
	panel := usagetest.New(t)
	p := newProgram(t, forAnyFolder(t))
	p.last = append(p.hosting(), tellsBy(panel)...)
	at := p.start(t)
	opens := func(path string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, at+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("User-Agent", aPhone)
		req.Header.Set("Referer", "https://news.example/zz-story")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			t.Fatalf("%s is answered %d", path, res.StatusCode)
		}
	}
	opens("/pricing?zz-query")
	support.Comes(t, "the visit", func() (any, bool) { all := panel.All(); return all, len(all) == 1 })
	if one := panel.All()[0]; one.Page != at+"/pricing" || one.Wrong(at) != "" {
		t.Errorf("E14 of the program there comes %s: %s", one, one.Wrong(at))
	}
	panel.Holds(t)
	for range 20 {
		opens("/")
	}
	support.Comes(t, "one that is held", func() (any, bool) { all := panel.All(); return all, len(all) == 2 })
	if err := p.signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if code, err := p.ended(support.Hangs); err != nil || code != 0 {
		t.Errorf("E16 told to end while OpenPanel says nothing, it ends with %d, %v", code, err)
	}
	if n := len(panel.All()); n > 10 {
		t.Errorf("E16 on its way out it still tried %d of 20", n-1)
	}
	said := p.logged()
	for _, word := range []string{usagetest.Secret, "zz-story", "zz-query", "Pixel"} {
		if strings.Contains(said, word) {
			t.Errorf("LCH-R7 the log says %q", word)
		}
	}
}

// TestAnInstallTellsNobody, also with the three settings: there is no queue, no number and no connection.
func TestAnInstallTellsNobody(t *testing.T) { // LCH-R16, LCH-AC15, LCH-R6, E16
	t.Parallel()
	panel := usagetest.New(t)
	old, before, _ := upgraded(t)
	db := openOld(t, before)
	signsIn(t, db)
	inOneFile(t, db)
	p := newProgram(t, forAnyFolder(t))
	as := asOwned(t, postbox.Open(t))
	p.env, p.last = as.env, append(as.last, tellsBy(panel)...)
	if err := os.WriteFile(p.data(oldData), []byte(contentOf(t, before)), 0o600); err != nil {
		t.Fatal(err)
	}
	v := signedInAt(t, p.startOld(t, old))
	must(t, v.get("/admin/forms"), http.StatusOK)
	form := madeID(makes(v, "form", "Quotes"))
	if form == "" {
		t.Fatal("no form was made")
	}
	thanked(t, "a visitor", newVisitor(t, v.r).sends("/f/"+form, chrome, urlencoded, "message=zz-tea"))
	if err := p.signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ended(support.Hangs); err != nil {
		t.Fatal(err)
	}
	if n := panel.Connections(); n != 0 {
		t.Errorf("LCH-R16 an install asked OpenPanel %d times", n)
	}
	if said := p.logged(); strings.Contains(strings.ToLower(said), "openpanel") || strings.Contains(said, "usage:") {
		t.Errorf("LCH-R16 an install speaks of OpenPanel:\n%s", said)
	}
}

// ---- the guide ----

// TestTheGuideSaysHowToReadAndKeepWhatIsCounted: read another way, the way from a visit to a plan breaks off (tried, see
// planning/research/phase-6-openpanel.md). It names nobody's server.
func TestTheGuideSaysHowToReadAndKeepWhatIsCounted(t *testing.T) { // LCH-R6, LCH-R7, E14 to E16
	t.Parallel()
	var guide string
	for _, part := range strings.Split(contentOf(t, "docs/hosted.md"), "\n## ") {
		if title, _, _ := strings.Cut(part, "\n"); strings.Contains(title, "OpenPanel") {
			guide += part
		}
	}
	if guide == "" {
		t.Fatal("LCH-R6 docs/hosted.md has no part with OpenPanel in its title")
	}
	pieces := strings.Split(guide, "\n\n")
	for what, words := range map[string][]string{
		"which three settings there are":                                                           {"`OPENPANEL_URL`", "`OPENPANEL_CLIENT_ID`", "`OPENPANEL_CLIENT_SECRET`"},
		"that without them nothing is sent":                                                        {`(?i)\b(?:without|leave|empty|not set|unset|none)\b`, `(?i)\bnothing\b`, `(?i)\b(?:sent|send|sends|counted)\b`},
		"that only one address of it is open to the outside":                                       {"`(?:POST )?/api/track`", `(?i)\b(?:only|alone|nothing else)\b`},
		"how the funnel is read: by profile, with 720 hours and no breakdown":                      {`(?i)\bfunnel\b`, `(?i)\bprofile`, `\b720\b`, `(?i)\b(?:no|without)\b[^.]*\bbreakdown`},
		"that how long visits are kept is set again after each update and after a restore":         {`KEEP_VISITS_DAYS|(?i:\bkept\b|\bkeeps?\b)`, `(?i)\bupdate`, `(?i)\brestor`, `(?i)\bagain\b`},
		"that a visit carries the address without its last part, of which OpenPanel makes a place": {`(?i)\bvisits?\b`, `(?i)\baddress\b`, `(?i)\blast part\b`, `(?i)\b(?:region|city|place)\b`, `OpenPanel`},
		"how to stop counting an account that says no later":                                       {`(?i)\bstop\b`, `(?i)\bcount`, `(?i)\baccount\b`, `(?i)\b(?:later|afterwards|after)\b`},
		"how the visits of one account are removed, with the number that is kept with it":          {`(?i)\baccount\b`, `(?i)\bvisits\b`, `(?i)\b(?:remove|delete)`, `(?i)\bnumber\b`},
		"that after it is turned off the old visits stay in OpenPanel and the numbers with the accounts, and to remove both": {`(?i)\b(?:turn|turns|turned|switch|switched|take|taken)\b[^.]*\b(?:off|away|out)\b`, `OpenPanel`, `(?i)\bvisits\b`,
			`(?i)\bnumbers\b`, `(?i)\baccounts\b`, `(?i)\b(?:stay|still|keeps?|kept|remain)\b`, `(?i)\b(?:remove|delete|empty|drop)\b`},
		"that this has to be done before the account is deleted, since its number goes too": {`(?i)\bbefore\b`, `(?i)\baccount\b`, `(?i)\bnumber\b`, `(?i)\bdelet`},
	} {
		if !slices.ContainsFunc(pieces, func(piece string) bool {
			piece = strings.Join(strings.Fields(piece), " ")
			return !slices.ContainsFunc(words, func(one string) bool { return !regexp.MustCompile(one).MatchString(piece) })
		}) {
			t.Errorf("LCH-R6 the part on OpenPanel in docs/hosted.md has no paragraph that says %s", what)
		}
	}
	// Whoever said no stays left out if it is ever turned on again: that stands in the same row as the number.
	if regexp.MustCompile(`(?i)\b(?:DELETE\s+FROM|DROP\s+TABLE|TRUNCATE)\s+(?:TABLE\s+)?counted_accounts\b`).MatchString(guide) {
		t.Error("LCH-R7 the guide deletes the rows of counted_accounts, and with them who asked not to be counted")
	}
	for _, link := range regexp.MustCompile(`https?://[^\s)\x60"'<>]+`).FindAllString(guide, -1) {
		if at, err := url.Parse(link); err != nil || !strings.HasSuffix(at.Hostname(), ".example") && at.Hostname() != "openpanel.dev" && at.Hostname() != "github.com" && at.Hostname() != "localhost" {
			t.Errorf("the guide is public, and has the address %s", link)
		}
	}
}

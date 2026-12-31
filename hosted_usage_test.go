package main

import (
	"fmt"
	"html"
	"html/template"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/internal/website"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What people do, to OpenPanel (T69 of phase 6; LCH-R6, LCH-R7, LCH-AC7): the whole service beside a made-up OpenPanel that keeps
// every byte. What is expected comes from the spec (planning/specs/ready-to-launch.md), E14 to E17 of the design and what was
// tried with the real one (planning/research/phase-6-openpanel.md). How an event is cut and sent is in internal/usage; the
// steps are in hosted_usage_steps_test.go, whose number each has in hosted_usage_numbers_test.go.
//
// That something is not sent is shown by a fence: a visit that is made after it and is there. Events go out in the order in
// which they came (internal/usage), so whatever was to be sent before it has been.

// aPhone is a browser of today, and aPhoneCut what may be known of it.
const (
	aPhone    = "Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.7258.143 Mobile Safari/537.36"
	aPhoneCut = "Mozilla/5 (Linux; Android 15; Pixel 9) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Mobile Safari/537"
)

// counting is a service that sells plans, sends email and tells a made-up OpenPanel.
type counting struct {
	*counter
	panel  *usagetest.Panel
	people int // how many came, each with a network of their own
	fences int
}

// tells are the settings of OpenPanel.
func tells(p *usagetest.Panel) func(*hostedDeps) {
	return func(d *hostedDeps) {
		d.cfg.Hosted.OpenPanelURL, d.cfg.Hosted.OpenPanelID, d.cfg.Hosted.OpenPanelSecret = p.URL, usagetest.ID, usagetest.Secret
	}
}

func thatCounts(t *testing.T, more ...func(*hostedDeps)) *counting {
	t.Helper()
	p, letters := usagetest.New(t), postbox.Open(t)
	c := &counting{panel: p}
	c.counter = aCounter(t, aMarchDay, append([]func(*hostedDeps){withAgents, func(d *hostedDeps) { d.sendsTo(letters) }, tells(p)}, more...)...)
	c.letters = letters
	return c
}

// asBefore are the settings of its next start.
func (c *counting) asBefore(d *hostedDeps) {
	c.counter.asBefore(d)
	withAgents(d)
	tells(c.panel)(d)
}

// headed is a browser that says this in the head of each request.
type headed struct {
	heads map[string]string
	to    http.Handler
}

func (s headed) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	for name, value := range s.heads {
		r.Header.Set(name, value)
	}
	s.to.ServeHTTP(w, r)
}

// someoneAt is a new browser of this kind, at this address, which says more, by name and value in turn.
func (c *counting) someoneAt(ip, browser string, more ...string) *visitor {
	c.t.Helper()
	heads := map[string]string{"X-Forwarded-For": ip, "User-Agent": browser}
	for i := 0; i+1 < len(more); i += 2 {
		heads[more[i]] = more[i+1]
	}
	return newVisitor(c.t, headed{heads, c})
}

// someone is a new browser, in a network where nobody else is.
func (c *counting) someone(more ...string) *visitor {
	c.t.Helper()
	c.people++
	return c.someoneAt(fmt.Sprintf("10.%d.%d.7", c.people/250, c.people%250), aPhone, more...)
}

// came is what was sent until now, but for the fences: once everything that was begun is over.
func (c *counting) came() (all []usagetest.Came) {
	c.t.Helper()
	c.settled()
	c.fences++
	from := fmt.Sprintf("fence-%d.example", c.fences)
	must(c.t, c.someoneAt(fmt.Sprintf("192.0.2.%d", c.fences%250), aPhone, "Referer", "https://"+from+"/").get(selfHosting), http.StatusOK)
	support.Comes(c.t, "the visit that was made last", func() (any, bool) {
		all = c.panel.All()
		return all, slices.ContainsFunc(all, func(one usagetest.Came) bool { return strings.Contains(one.From, from) })
	})
	return slices.DeleteFunc(all, func(one usagetest.Came) bool { return strings.Contains(one.From, "://fence-") })
}

// steps are those of them that are no visits.
func (c *counting) steps() []usagetest.Came {
	c.t.Helper()
	return slices.DeleteFunc(c.came(), usagetest.Came.IsVisit)
}

// visits are the others.
func (c *counting) visits() []usagetest.Came {
	c.t.Helper()
	return slices.DeleteFunc(c.came(), func(one usagetest.Came) bool { return !one.IsVisit() })
}

// namesOfSteps are the names of steps, a plan's with its plan.
func namesOfSteps(steps []usagetest.Came) []string {
	all := make([]string, 0, len(steps))
	for _, one := range steps {
		if name := one.Name; strings.HasPrefix(name, "plan_") {
			all = append(all, name+" "+one.Plan)
		} else {
			all = append(all, name)
		}
	}
	return all
}

// areTold fails unless the steps until now are these, in this order, and gives them.
func (c *counting) areTold(item, when string, want ...string) []usagetest.Came {
	c.t.Helper()
	all := c.steps()
	if got := namesOfSteps(all); !slices.Equal(got, want) {
		c.t.Errorf("%s %s OpenPanel was told %q, want %q", item, when, got, want)
	}
	return all
}

// sent is every byte that was sent, but for what the service is known by there.
func (c *counting) sent() string {
	return strings.NewReplacer(usagetest.ID, "", usagetest.Secret, "").Replace(c.panel.Bytes())
}

// mayAllBeSent fails for whatever was sent and may not be.
func (c *counting) mayAllBeSent() {
	c.t.Helper()
	for _, one := range c.panel.All() {
		if wrong := one.Wrong(site); wrong != "" {
			c.t.Errorf("LCH-AC7 %s: %s\n%.600s", one, wrong, one.Body)
		}
	}
}

// ---- which visits ----

// TestEachPageOfTheWebsiteIsOneVisit: the page, the host it was come from, and a visitor whom nobody can find again.
func TestEachPageOfTheWebsiteIsOneVisit(t *testing.T) { // LCH-R6, LCH-R7, LCH-AC7, E14
	t.Parallel()
	c := thatCounts(t)
	v := c.someoneAt("203.0.113.77", aPhone, "Referer", "https://news.example/a-story?by=ada")
	for _, page := range website.Pages {
		a := must(t, v.get(page.Path), http.StatusOK)
		if len(a.cookies) != 0 {
			t.Errorf("LCH-R6 to count a visit to %s the browser is given %v", page.Path, a.cookies)
		}
	}
	all := c.came()
	var pages, want []string
	for _, one := range all {
		pages = append(pages, strings.TrimPrefix(one.Page, site))
		if !one.IsVisit() || one.Number != all[0].Number {
			t.Errorf("E14 of one visitor there is %s, and before it was %s", one, all[0])
		}
		if strings.TrimSuffix(one.From, "/") != "https://news.example" {
			t.Errorf("E14 they came from %q, want the host alone", one.From)
		}
		if one.Address() != "203.0.113.0" || one.Browser() != aPhoneCut {
			t.Errorf("E14 the visitor is at %q with %q, want %q and %q", one.Address(), one.Browser(), "203.0.113.0", aPhoneCut)
		}
	}
	for _, page := range website.Pages {
		want = append(want, page.Path)
	}
	if !slices.Equal(pages, want) {
		t.Errorf("E14 the pages %q were opened, and OpenPanel has %q", want, pages)
	}
	c.mayAllBeSent()
	if raw := c.panel.Bytes(); strings.Contains(raw, "203.0.113.77") || strings.Contains(raw, "a-story") || strings.Contains(raw, "7258") {
		t.Error("LCH-AC7 what is cut off is in what was sent")
	}
}

// TestNothingOnAPageSaysThatItIsCounted: no script, no picture and no other site. A page is the same as that of a service that
// counts nobody, but for the words of the two that say what is counted and who decides about it
// (TestThePrivacyPageSpeaksOfVisitsOnlyWhereTheyAreCounted).
func TestNothingOnAPageSaysThatItIsCounted(t *testing.T) { // LCH-R6, LCH-R7, E14
	t.Parallel()
	c := thatCounts(t)
	other := aCounter(t, aMarchDay)
	for _, page := range website.Pages {
		counted, not := must(t, c.someone().get(page.Path), http.StatusOK), must(t, other.browser().get(page.Path), http.StatusOK)
		same := counted.body == not.body
		if page.Path == "/privacy" || page.Path == "/data" {
			loads := regexp.MustCompile(`<(?:script|img|link|iframe)\b[^>]*>`)
			same = slices.Equal(loads.FindAllString(counted.body, -1), loads.FindAllString(not.body, -1))
		}
		if !same || !maps.EqualFunc(counted.header, not.header, slices.Equal) {
			t.Errorf("LCH-R7 %s is another one where visits are counted: %v and %v", page.Path, counted.header, not.header)
		}
	}
	if n := len(c.visits()); n != len(website.Pages) {
		t.Errorf("E14 %d visits were counted, want %d: this tests nothing", n, len(website.Pages))
	}
}

// TestNothingButAPageOfTheWebsiteIsCounted: nothing of a form's visitor, nothing of the app, and no link with a secret.
func TestNothingButAPageOfTheWebsiteIsCounted(t *testing.T) { // LCH-R7, LCH-AC7, E14
	t.Parallel()
	c := thatCounts(t)
	reader := []string{"Referer", "https://zz-shop.example/zz-page?zz-q=1"}
	secret := strings.Repeat("zz-secret-", 5)[:43]
	for _, path := range []string{
		// What the visitors of a form see.
		"/f/zz-acme-f", "/f/zz-acme-f/form", "/f/zz-acme-f/thanks", "/f/zz-acme-f/thanks?zz-q=1", "/f/zz-acme-f/freebie", "/f/zz-nowhere/form", "/w/zz-acme-w", "/w/zz-acme-w/leave?e=zz@people.example&t=zz", "/success", "/embed.js",
		// What somebody comes to by an email, or on the way in.
		"/signup", "/signup?plan=zz", "/forgot", "/reset/" + secret, "/reset?token=" + secret, "/verify", "/verify/" + secret, "/invite", "/invite/" + secret, "/invite?token=" + secret, "/address/" + secret, "/notify/" + secret, "/admin/login?next=/zz",
		// The app, and what is no page.
		"/admin", "/admin/forms", rootOf(c.acme) + "/admin/forms", "/account/deleted", "/healthz", "/mcp", "/robots.txt", "/sitemap.xml", "/static/app.css", "/static/favicon.svg", "/zz-nowhere", "/pricing/zz", "/Pricing", "/privacy/zz",
	} {
		if a := c.someone(reader...).get(path); a.status >= 500 {
			t.Errorf("%s is answered %d", path, a.status)
		}
	}
	thanked(t, "a visitor", c.someone(reader...).sends("/f/zz-acme-f", chrome, urlencoded, "email=zz@visitors.example&message=zz-words"))
	thanked(t, "a sign-up", c.someone(reader...).sends("/w/zz-acme-w", chrome, urlencoded, "email=zz@visitors.example"))
	// Who is signed in and asks for "/" is in the app.
	in := newVisitor(t, headed{map[string]string{"X-Forwarded-For": "10.9.9.9", "User-Agent": aPhone}, c})
	in.jar = c.as(c.ada, c.acme).jar
	if a := in.get("/"); a.status != http.StatusFound {
		t.Fatalf("Ada gets %d at /, so this tests nothing", a.status)
	}
	in.get(rootOf(c.acme) + "/admin/forms")
	// And who only asks about a page, or sends something to it, has not opened it.
	for _, page := range website.Pages {
		who := c.someone()
		must(t, who.send(httptest.NewRequest(http.MethodHead, site+page.Path, nil)), http.StatusOK)
		must(t, who.post(page.Path, url.Values{"zz": {"zz"}}), http.StatusMethodNotAllowed)
	}
	if all := c.came(); len(all) != 0 {
		t.Errorf("E14 what is no page of the website was counted: %v", all)
	}
	if raw := c.sent(); strings.Contains(raw, "zz-") {
		t.Errorf("LCH-AC7 OpenPanel was sent something of them:\n%.2000s", raw)
	}
}

// TestAPageThatBreaksIsNoVisit: nobody has read it.
func TestAPageThatBreaksIsNoVisit(t *testing.T) { // LCH-R6, E14
	t.Parallel()
	c := thatCounts(t, func(d *hostedDeps) {
		d.templates = maps.Clone(d.templates)
		d.templates["web_legal.html"] = template.Must(template.New("web_legal.html").Parse("{{index .ZzNone 9}}"))
	})
	must(t, c.someone().get("/terms"), http.StatusInternalServerError)
	must(t, c.someone().get("/pricing"), http.StatusOK)
	if all := c.visits(); len(all) != 1 || all[0].Page != site+"/pricing" {
		t.Errorf("E14 one page broke and one was read, and the visits are %v", all)
	}
}

// TestNoVisitSaysWhatStoodInAnAddress: of the page, and of where its link was.
func TestNoVisitSaysWhatStoodInAnAddress(t *testing.T) { // LCH-R7, LCH-AC7, E14
	t.Parallel()
	c := thatCounts(t)
	for _, one := range []struct{ path, from string }{
		{"/pricing?email=ada@zz-in.example&token=zz-in", ""}, {"/?utm_source=zz-in&q=zz-in", ""}, {"/privacy?zz-in", "https://zz-ok.example/reset?token=zz-in"},
		{"/terms", site + "/reset?token=zz-in"}, {"/terms", site + "/o/zz-in/admin/forms/zz-in?q=zz-in"}, {"/data", site + "/invite/zz-in"},
		{"/terms", "https://ada:zz-in@mail.example/zz-in"}, {"/terms", "zz-in"}, {"/terms", "javascript:zz-in"}, {"/terms", "https://zz-ok.example#zz-in"}, {"/terms", "android-app://zz-in"},
	} {
		must(t, c.someone("Referer", one.from).get(one.path), http.StatusOK)
	}
	must(t, c.someoneAt("zz-in, 203.0.113.7", aPhone).get("/pricing"), http.StatusOK)
	must(t, c.someoneAt("203.0.113.7", aPhone+strings.Repeat(" zz-long", 9000)).get("/pricing"), http.StatusOK)
	if n := len(c.visits()); n != 13 {
		t.Errorf("E14 there are %d visits, want all 13: whatever stands there, the page was opened", n)
	}
	c.mayAllBeSent()
	if raw := c.panel.Bytes(); strings.Contains(raw, "zz-in") || strings.Count(raw, "zz-long") > 200 || !strings.Contains(raw, "zz-ok.example") {
		t.Errorf("LCH-AC7 what stood in an address was sent, or the host was not: %.3000s", raw)
	}
}

// ---- who says no ----

// TestWhoeverSaysNoIsNotCounted: by the browser, by our button, or as a crawler. All of them read the page like anybody.
func TestWhoeverSaysNoIsNotCounted(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	c := thatCounts(t)
	paused := c.someone()
	c.pressesDontCount(paused)
	reads := func(v *visitor) {
		t.Helper()
		for _, page := range website.Pages {
			must(t, v.get(page.Path), http.StatusOK)
		}
	}
	for what, v := range map[string]*visitor{
		"asks not to be tracked": c.someone("DNT", "1"), "says so to every website": c.someone("Sec-GPC", "1"), "pressed the button": paused,
		"is a crawler":    c.someone("User-Agent", "Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)"),
		"is a program":    c.someone("User-Agent", "curl/8.7.1"),
		"says no browser": c.someone("User-Agent", ""),
	} {
		reads(v)
		if all := c.visits(); len(all) != 0 {
			t.Fatalf("E17 whoever %s is counted: %v", what, all)
		}
	}
	// And whoever says that it is fine, or has a phone that is only called like one, is.
	reads(c.someone("DNT", "0"))
	reads(c.someone("User-Agent", "Mozilla/5.0 (Linux; Android 9; CUBOT_X18_Plus) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.7204.179 Mobile Safari/537.36"))
	if n := len(c.visits()); n != 2*len(website.Pages) {
		t.Errorf("E17 of two who may be counted there are %d visits, want %d", n, 2*len(website.Pages))
	}
}

const (
	dontCount   = "Don't count my visits"
	dontCountAt = "/privacy/dont-count"
)

// pressesDontCount goes to the button by the link on the privacy page and presses it. It gives what is answered at once.
func (c *counting) pressesDontCount(v *visitor) answer {
	c.t.Helper()
	at := must(c.t, v.get("/privacy"), http.StatusOK).link(c.t, dontCount)
	a := v.press(must(c.t, v.get(at), http.StatusOK), dontCount, nil)
	c.panelForgets()
	return a
}

// panelForgets has the visits until now count as fences: the tests after it are about what comes.
func (c *counting) panelForgets() { c.t.Helper(); c.came(); c.panel.Forget() }

// saysNotCounted says that a page tells whoever reads it that their visits aren't counted.
func saysNotCounted(a answer) bool {
	words := strings.ToLower(strings.ReplaceAll(a.reads(), "’", "'"))
	return strings.Contains(words, "aren't counted") || strings.Contains(words, "not counted")
}

func TestTheButtonOnThePrivacyPageKeepsAVisitorFromBeingCounted(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	c := thatCounts(t)
	v := c.someone()
	at := must(t, v.get("/privacy"), http.StatusOK).link(t, dontCount)
	if at != dontCountAt {
		t.Errorf("E17 the link leads to %q, want %q", at, dontCountAt)
	}
	// Opening it does nothing: a browser and a mail program open a link before anybody presses it.
	page := must(t, v.get(at), http.StatusOK)
	if len(page.cookies) != 0 || saysNotCounted(mainOf(page)) {
		t.Errorf("E17 before anybody pressed, the page sets %v and says %q", page.cookies, mainOf(page).reads())
	}
	must(t, v.get("/pricing"), http.StatusOK)
	if got := c.visits(); len(got) != 2 || got[0].Page != site+"/privacy" || got[1].Page != site+"/pricing" {
		t.Errorf("E17 until they press they are counted on the pages of the website, and there is %v", got)
	}

	pressed := v.press(page, dontCount, nil)
	if len(pressed.cookies) != 1 {
		t.Fatalf("E17 the press sets %v, want one cookie", pressed.cookies)
	}
	kept := pressed.cookies[0]
	if kept.Name != "formward_pause" || !kept.HttpOnly || !kept.Secure || kept.Path != "/" || kept.Domain != "" || kept.SameSite != http.SameSiteLaxMode && kept.SameSite != http.SameSiteStrictMode {
		t.Errorf("E17 the cookie is %s, want formward_pause for the whole website, for no script and with https alone", kept)
	}
	if day := 24 * 60 * 60; kept.MaxAge != 400*day { // as long as a browser keeps one
		t.Errorf("E17 it is kept for %d days, want 400", kept.MaxAge/day)
	}
	if done := must(t, v.lands(pressed), http.StatusOK); !saysNotCounted(mainOf(done)) {
		t.Errorf("E17 after the press nobody is told that it worked: %q", mainOf(done).reads())
	}
	if again := must(t, v.get(dontCountAt), http.StatusOK); !saysNotCounted(mainOf(again)) || len(again.cookies) != 0 {
		t.Errorf("E17 opened again it says %q and sets %v", mainOf(again).reads(), again.cookies)
	}
	for _, page := range website.Pages {
		must(t, v.get(page.Path), http.StatusOK)
	}
	c.passes(30 * 24 * 60 * 60 * 1e9)
	must(t, v.get("/pricing"), http.StatusOK)
	if got := c.visits(); len(got) != 2 {
		t.Errorf("E17 they said no, and are counted: %v", got[2:])
	}

	// It says the same of everybody, or it would tell two people apart better than any number.
	other := c.someone()
	if a := other.press(must(t, other.get(dontCountAt), http.StatusOK), dontCount, nil); len(a.cookies) != 1 || a.cookies[0].Value != kept.Value || len(kept.Value) > 8 {
		t.Errorf("E17 the cookie of one is %q, and of another %v", kept.Value, a.cookies)
	}
	// And another site presses it for nobody.
	victim := c.someone("Sec-Fetch-Site", "cross-site", "Origin", "https://other.example")
	if a := victim.post(dontCountAt, nil); a.status != http.StatusForbidden || len(a.cookies) != 0 {
		t.Errorf("E17 pressed from another site it is answered %d and sets %v", a.status, a.cookies)
	}
}

// TestThePrivacyPageSaysThatAPlaceIsKept: OpenPanel looks up the shortened address, and for about half of them it has the city too
// (tried, planning/research/phase-6-openpanel.md, section 2).
func TestThePrivacyPageSaysThatAPlaceIsKept(t *testing.T) { // LCH-R3, LCH-R7, E14
	t.Parallel()
	words := mainOf(must(t, theService(t, tells(usagetest.New(t))).browser().get("/privacy"), http.StatusOK)).reads()
	if want := "which website you came from, your country and often the region or city"; !strings.Contains(words, want) {
		t.Errorf("LCH-R3 the page about privacy doesn't say %q", want)
	}
}

// TestThePageSaysAtOnceThatTheVisitsAreNotCounted: whoever listens to a page hears its title and its heading first. What it says of
// the cookie is said before and after.
func TestThePageSaysAtOnceThatTheVisitsAreNotCounted(t *testing.T) { // LCH-R7, LCH-R15, E17
	t.Parallel()
	const (
		notCounted = "Your visits aren't counted"
		before     = "Your browser then keeps one cookie that says so, for a little over a year. It is the same for everybody, so it says nothing about you."
		after      = "This browser keeps one cookie that says so. If you clear it or use another browser, come back here and press the button."
	)
	v := theService(t, tells(usagetest.New(t))).browser()
	says := func(when string, a answer, called, cookie, no string) {
		t.Helper()
		page := html.UnescapeString(must(t, a, http.StatusOK).body)
		for _, want := range []string{"<title>" + called + " — Formward</title>", "<h1>" + called + "</h1>"} {
			if strings.Count(page, want) != 1 {
				t.Errorf("E17 %s the page hasn't %s once", when, want)
			}
		}
		words := mainOf(a).reads()
		if !strings.Contains(words, cookie) || strings.Contains(words, no) {
			t.Errorf("E17 %s it says %q\nwant %q\nand not %q", when, words, cookie, no)
		}
		if n := strings.Count(words, notCounted); called == notCounted && n != 1 {
			t.Errorf("E17 %s it says %d times that nothing is counted, want once: %q", when, n, words)
		}
	}
	page := v.get(dontCountAt)
	says("before the press", page, dontCount, before, after)
	says("after the press", v.lands(v.press(page, dontCount, nil)), notCounted, after, before)
	says("opened again", v.get(dontCountAt), notCounted, after, before)
}

// TestThePageToSayNoIsThereWithoutOpenPanel too, for whoever kept its address, and an install has none (E2).
func TestThePageToSayNoIsThereWithoutOpenPanel(t *testing.T) { // LCH-R7, LCH-R16, E2, E17
	t.Parallel()
	h := theService(t, nil)
	v := h.browser()
	if a := v.press(must(t, v.get(dontCountAt), http.StatusOK), dontCount, nil); len(a.cookies) != 1 || a.cookies[0].Name != "formward_pause" {
		t.Errorf("E17 without OpenPanel the press sets %v", a.cookies)
	}
	r, _ := testRouter(t)
	install := newVisitor(t, r)
	for what, a := range map[string]answer{"opened": install.get(dontCountAt), "pressed": install.post(dontCountAt, nil)} {
		if a.status != http.StatusNotFound || len(a.cookies) != 0 || strings.Contains(a.body, "visits") {
			t.Errorf("LCH-R16 on an install %s %s is answered %d with %v", dontCountAt, what, a.status, a.cookies)
		}
	}
}

// TestThePrivacyPageSpeaksOfVisitsOnlyWhereTheyAreCounted: without OpenPanel no visit is. What an install tells once a week stands there
// always, since it is also a promise to whoever runs one.
func TestThePrivacyPageSpeaksOfVisitsOnlyWhereTheyAreCounted(t *testing.T) { // LCH-R3, LCH-R7
	t.Parallel()
	const own = "tells us once a week, only if its owner turned that on,"
	of := []string{"How we count visits", "OpenPanel", "which website you came from", "Visits: 401 days."}
	counts, not := theService(t, tells(usagetest.New(t))).legalPage("/privacy"), theService(t, nil).legalPage("/privacy")
	mainOf(counts).saysAll(t, "LCH-R3 where visits are counted", append(of, own)...)
	mainOf(not).saysNone(t, "LCH-R3 where none are counted", append(of, "count visits", "Visits:")...)
	mainOf(not).saysAll(t, "LCH-R3 where none are counted", own, "A Formward on your own server")
	const cookie, theirs = `one says "don't count my visits"`, "for visits to our website"
	mainOf(counts).saysAll(t, "LCH-R3 where visits are counted", cookie)
	mainOf(not).saysNone(t, "LCH-R3 where none are counted", cookie)
	mainOf(theService(t, tells(usagetest.New(t))).legalPage("/data")).saysAll(t, "LCH-R3 where visits are counted", theirs)
	mainOf(theService(t, nil).legalPage("/data")).saysNone(t, "LCH-R3 where none are counted", theirs)
	if !counts.leadsTo(dontCountAt) || not.leadsTo(dontCountAt) {
		t.Errorf("LCH-R7 the page leads to the button that says no: %v where visits are counted and %v where none are", counts.leadsTo(dontCountAt), not.leadsTo(dontCountAt))
	}
}

// TestThePageToSayNoSaysWhereNothingIsCounted: somebody can still say it, for later, and is not told that they are counted now.
func TestThePageToSayNoSaysWhereNothingIsCounted(t *testing.T) { // LCH-R3, LCH-R7
	t.Parallel()
	const counts = "We count the pages of this website that are opened."
	v := theService(t, nil).browser()
	page := must(t, v.get(dontCountAt), http.StatusOK)
	mainOf(page).saysNone(t, "LCH-R3 where nothing is counted", counts)
	mainOf(page).saysAll(t, "LCH-R3 where nothing is counted", "We don't count the pages of this website that are opened. Press the button, and yours are left out if we ever do.")
	v.lands(v.press(page, dontCount, nil)).saysAll(t, "E17 where nothing is counted", "Your visits aren't counted")
	mainOf(must(t, theService(t, tells(usagetest.New(t))).browser().get(dontCountAt), http.StatusOK)).saysAll(t, "LCH-R3 where they are counted", counts)
}

package main

import (
	_ "embed"
	"fmt"
	"go/ast"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
)

// The legal pages of the hosted service (T63 of phase 6), through the front door. What is expected comes from the spec
// (LCH-R3, LCH-R4, LCH-AC3), E4 of the design and the drawings web.legal of batch-6. How a text is read, that no value of
// a setting is markup and what holds each sentence is in internal/legal; what each setting may be in internal/config. What
// holds for every page of the website (its frame, its links, what it loads) is asked of these four in
// hosted_website_test.go. All names and places are made up.

// legalOnes are the four, as they are drawn, each with some words of its own.
var legalOnes = []struct{ path, file, title, says string }{
	{"/terms", "terms", "Terms", "These are the terms for using Formward at " + site},
	{"/privacy", "privacy", "Privacy", "This page says what we know about you"},
	{"/acceptable-use", "use", "Acceptable use", "These rules keep Formward safe"},
	{"/data", "data", "Who is responsible for the data", "In the words of the law you are the controller."},
}

// In the program and not read from its folder: some tests start this program again in another one.
//
//go:embed internal/legal/texts/terms.txt
var theTermsFile string

// termsNow is the version that stands in the file of the terms. Every account of the tests has accepted it, or they would
// be told of it and asked for it.
var termsNow = regexp.MustCompile(`(?m)^version: (\S+)$`).FindStringSubmatch(theTermsFile)[1]

// legalPage is one of the four as anybody gets it.
func (h *hosted) legalPage(path string) answer {
	h.t.Helper()
	return must(h.t, h.browser().get(path), http.StatusOK)
}

func TestTheFourLegalPagesAreAsDrawn(t *testing.T) { // LCH-AC3, LCH-R3, web.legal.terms, .privacy, .use, .data
	t.Parallel()
	h := theService(t, nil)
	for _, one := range legalOnes {
		a := h.legalPage(one.path)
		if title := metaOf(a)["title"]; title != one.title+" — Formward" {
			t.Errorf("LCH-AC3 %s has the title %q", one.path, title)
		}
		inThisOrder(t, "LCH-AC3", mainOf(a), one.title, "From January 15, 2027", one.says)
		// Whoever finds it in a search reads its first sentence there.
		_, body, _ := strings.Cut(contentOf(t, "internal/legal/texts/"+one.file+".txt"), "\n\n")
		first, _, _ := strings.Cut(strings.ReplaceAll(body, "{{.Site}}", site), ". ")
		if about := metaOf(a)["description"]; about != first+"." {
			t.Errorf("LCH-AC3 of %s a search shows %q, want %q", one.path, about, first+".")
		}
		if all := headingsOf(mainOf(a)); len(all) < 5 || all[0] != "1 "+one.title || slices.ContainsFunc(all[1:], func(h string) bool { return !strings.HasPrefix(h, "2 ") }) {
			t.Errorf("LCH-AC3 the headings of %s are %q, want its title and the parts of its text", one.path, all)
		}
		nav := regexp.MustCompile(`(?s)<nav\b[^>]*aria-label="Legal pages"[^>]*>.*?</nav>`).FindAllString(a.body, -1)
		if len(nav) != 1 {
			t.Errorf("LCH-AC3 %s has %d lists of the legal pages, want one", one.path, len(nav))
			continue
		}
		var got, want, here []string
		for _, link := range linksIn(nav[0]) {
			got = append(got, link.words+" "+link.attr("href"))
			if link.attr("aria-current") == "page" {
				here = append(here, link.attr("href"))
			}
		}
		for _, other := range legalOnes {
			want = append(want, other.title+" "+other.path)
		}
		if !slices.Equal(got, want) || !slices.Equal(here, []string{one.path}) {
			t.Errorf("LCH-AC3 the list of %s has %q and says that one is at %q\nand is drawn with %q", one.path, got, here, want)
		}
	}
	// They are the same for whoever is signed in, and need nothing of an organization.
	mia := h.as(h.mia, h.box)
	for _, one := range legalOnes {
		if n := h.opens(func() { must(t, mia.get(one.path), http.StatusOK) }); n != 0 {
			t.Errorf("LCH-AC3 %s opened %d databases of organizations", one.path, n)
		}
	}
}

// TestThePagesNameWhoHelps: the page about privacy all of them, and the one about the messages those that come near any.
func TestThePagesNameWhoHelps(t *testing.T) { // LCH-R3
	t.Parallel()
	h := theService(t, func(d *hostedDeps) {
		d.cfg.Hosted.Helpers = append(d.cfg.Hosted.Helpers, config.Helper{Name: "Sample <b>Backups</b>", Place: "Fourthland", For: "a second place for our copies", Messages: true})
	})
	servers, mail := "Sample Servers (Farland): the computer it all runs on", "Example Mail (Otherland): sending our emails"
	payments, copies := "Made-up Payments (Thirdland): taking payments", "Sample <b>Backups</b> (Fourthland): a second place for our copies"
	inThisOrder(t, "LCH-R3", h.legalPage("/privacy"), "get only what they need for it:", servers, mail, payments, copies, "Stripe and its company Link")
	inThisOrder(t, "LCH-R3", h.legalPage("/data"), "may come near your messages:", servers, mail, copies, "Each has promised in writing")
	h.legalPage("/data").saysNone(t, "LCH-R3", "Made-up Payments")
}

// TestWhoRunsTheServiceIsChangedByAStart: a person founds a company, which moves. What the environment says meanwhile is
// nothing for the service that runs, and after the start nothing is left of the old one, on any page.
func TestWhoRunsTheServiceIsChangedByAStart(t *testing.T) { // LCH-R4, LCH-AC4, E4
	was := map[string]string{"SERVICE_NAME": "Ada Example", "SERVICE_KIND": "Ada Example, a person", "SERVICE_ADDRESS": "1 Sample Street, 00000 Exampletown, Nowhereland",
		"SERVICE_LAW": "Nowhereland", "SERVICE_CURRENCY": "100 XTS", "CONTACT_EMAIL": contact, "HELPER_SERVER": "Sample Servers", "KEEP_BACKUPS_DAYS": "31 days", "KEEP_LOGS_DAYS": "15 days", "KEEP_VISITS_DAYS": "401 days"}
	is := map[string]string{"SERVICE_NAME": "Sample & Söhne", "SERVICE_KIND": "Sample & Söhne, a company", "SERVICE_ADDRESS": "Box 7, 99999 Sampleville, Farthestland",
		"SERVICE_LAW": "Farthestland", "SERVICE_CURRENCY": "100 XXX", "CONTACT_EMAIL": "office@forms.example", "HELPER_SERVER": "Other Servers", "KEEP_BACKUPS_DAYS": "61 days", "KEEP_LOGS_DAYS": "17 days", "KEEP_VISITS_DAYS": "39 days"}
	set := func(all map[string]string) (out []string) {
		for name, value := range all {
			switch name {
			case "SERVICE_KIND":
				_, value, _ = strings.Cut(value, ", a ") // as the texts say it
			case "SERVICE_CURRENCY":
				value = strings.TrimPrefix(value, "100 ")
			case "HELPER_SERVER":
				value += " | Farland | the computer it all runs on | messages"
			default:
				value = strings.TrimSuffix(value, " days")
			}
			out = append(out, name+"="+value)
		}
		return out
	}
	p, panel := newProgram(t, forAnyFolder(t)), usagetest.New(t) // or nothing is said of visits
	p.last = append(append(p.hosting(), tellsBy(panel)...), set(was)...)
	site := p.start(t)
	now := newBrowser(t, site)
	pages := func(v *session) (all string) {
		for _, one := range legalOnes {
			status, body := v.looksAt(t, one.path)
			if status != http.StatusOK {
				t.Fatalf("LCH-R4 %s answers %d", one.path, status)
			}
			all += html.UnescapeString(anyTag.ReplaceAllString(body, "")) + "\n"
		}
		return all
	}
	has := func(when, text string, there, gone map[string]string) {
		t.Helper()
		for name, value := range there {
			if !strings.Contains(text, value) {
				t.Errorf("LCH-R4 %s no page has the %s %q", when, name, value)
			}
		}
		for name, value := range gone {
			if strings.Contains(text, value) {
				t.Errorf("LCH-R4 %s a page has the %s %q", when, name, value)
			}
		}
	}
	has("at first", pages(now), was, is)
	for _, one := range set(is) {
		name, value, _ := strings.Cut(one, "=")
		t.Setenv(name, value)
	}
	has("before the start", pages(now), was, is)
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	p.last = append(append(p.hosting(), tellsBy(panel)...), set(is)...)
	has("after the start", pages(newBrowser(t, p.start(t))), is, was)
}

// leadsTo says whether a page has a link to an address, with words on it.
func (a answer) leadsTo(path string) bool {
	return slices.ContainsFunc(linksIn(a.body), func(link linkOn) bool { return link.attr("href") == path && link.words != "" })
}

// TestEachPlaceThatSaysTheTermsLeadsToThem: signing up, an invite, the account in the app and the email that confirms an address.
func TestEachPlaceThatSaysTheTermsLeadsToThem(t *testing.T) { // LCH-AC3
	t.Parallel()
	h, box := withMail(t)
	const new = "new@people.example"
	v := h.browser()
	wrong := v.lands(v.press(v.get("/signup"), "Create account", typing{"Email": "nobody", "Password": "short"}))
	invite := h.browser().opens(h.invited(box, h.as(h.ada, h.acme), new, "member"))
	for where, a := range map[string]answer{"signing up": h.browser().get("/signup"), "signing up with mistakes": wrong, "an invite": invite} {
		if got := must(t, a, http.StatusOK).link(t, "terms"); got != "/terms" {
			t.Errorf("LCH-AC3 the link \"terms\" of %s leads to %q", where, got)
		}
		if !a.leadsTo("/privacy") {
			t.Errorf("LCH-AC3 %s has no link to the page about privacy", where)
		}
	}
	for who, v := range map[string]*visitor{"an owner": h.as(h.ada, h.acme), "a member": h.as(h.mia, h.box)} {
		account := mainOf(must(t, v.at("/account"), http.StatusOK))
		for _, one := range legalOnes {
			if !account.leadsTo(one.path) {
				t.Errorf("LCH-AC3 the account of %s has no link to %s", who, one.path)
			}
		}
	}
	const other = "other@people.example"
	v.signsUp(other, hers)
	links := mailTo(t, box, other, 1).Page.Links()
	if !slices.Contains(links, site+"/terms") {
		t.Errorf("LCH-AC3 the email that confirms an address leads to %q, want the terms among them", links)
	}
	// Each of them opens, for whoever clicks on it.
	for _, one := range legalOnes {
		h.legalPage(one.path)
	}
}

// TestAnInstallHasNothingOfTheLegalPages: whoever runs one has terms of their own, or none.
func TestAnInstallHasNothingOfTheLegalPages(t *testing.T) { // LCH-R3, LCH-R4
	t.Parallel()
	r, _ := testRouter(t)
	in, out := admin(t, r), newVisitor(t, r)
	for _, one := range legalOnes {
		for who, v := range map[string]*visitor{"nobody": out, "who is signed in": in} {
			if a := v.get(one.path); a.status != http.StatusNotFound {
				t.Errorf("LCH-R3 %s answers %d to %s on an install", one.path, a.status, who)
			}
		}
	}
	for who, a := range map[string]answer{"/admin/login": out.get("/admin/login"), "/admin/account": in.get("/admin/account"), "/admin/forms": in.get("/admin/forms")} {
		must(t, a, http.StatusOK)
		for _, link := range linksIn(a.body) {
			if slices.ContainsFunc(legalOnes, func(one struct{ path, file, title, says string }) bool { return link.attr("href") == one.path }) {
				t.Errorf("LCH-R3 %s of an install leads to %s", who, link.attr("href"))
			}
		}
	}
}

// TestAnAccountKeepsTheVersionOfTheTextItAccepted: whoever is new accepts the one there is, and the row of whoever was there
// before stays as it was, and lets them in.
func TestAnAccountKeepsTheVersionOfTheTextItAccepted(t *testing.T) { // LCH-R3, ORG-AC2
	t.Parallel()
	h, box := withMail(t)
	accepted := func(id string) string {
		return value(t, h.main.DB(), "SELECT version || ' at ' || accepted_at FROM terms_accepted WHERE user_id = ?", id)
	}
	if _, err := h.main.DB().Exec("UPDATE terms_accepted SET version = '2026-01, by hand' WHERE user_id = ?", h.ada.ID); err != nil {
		t.Fatal(err)
	}
	was := accepted(h.ada.ID)
	h.startsAgain(func(d *hostedDeps) { withApps(d); d.sendsTo(box) })
	if !h.getsIn(h.ada.Username, theirPassphrase) {
		t.Error("LCH-R3 whoever accepted an older version is not let in")
	}
	if now := accepted(h.ada.ID); now != was || !strings.HasPrefix(was, "2026-01, by hand") {
		t.Errorf("LCH-R3 whoever accepted %q has accepted %q after a start", was, now)
	}
	const new, invited = "new@people.example", "ivy@people.example"
	h.browser().signsUp(new, hers)
	v := h.browser()
	v.lands(v.press(v.opens(h.invited(box, h.as(h.ada, h.acme), invited, "member")), "Create account and join", typing{"Password": hers, terms: "on"}))
	for _, who := range []string{new, invited} {
		if now := accepted(h.account(who)); !strings.HasPrefix(now, termsNow+" at ") {
			t.Errorf("LCH-R3 %s accepted %q, want the version of the text", who, now)
		}
	}
}

// ---- its numbers ----

// lastsFor is how long a cookie lasts that an answer sets.
func (a answer) lastsFor(t *testing.T, name string) time.Duration {
	t.Helper()
	for _, c := range a.cookies {
		if c.Name == name && c.MaxAge > 0 {
			return time.Duration(c.MaxAge) * time.Second
		}
	}
	t.Fatalf("%s (%d) sets no cookie %s, but %v", a.path, a.status, name, a.cookies)
	return 0
}

// TestTheNumbersOfTheTextsAreWhatTheProgramDoes: each is measured at the running program and then looked for on its page.
func TestTheNumbersOfTheTextsAreWhatTheProgramDoes(t *testing.T) { // LCH-R3
	t.Parallel()
	box := postbox.Open(t)
	h := theService(t, func(d *hostedDeps) {
		withApps(d)
		d.sendsTo(box)
		tells(usagetest.New(t))(d)
	})
	const day = 24 * time.Hour
	in := h.browser().signsIn(h.ada.Username, theirPassphrase)
	v := h.browser()
	signUp := v.press(v.get("/signup"), "Create account", typing{"Email": "new@people.example", "Password": hers, terms: "on"})
	invite := h.browser().get(strings.TrimPrefix(h.invited(box, h.as(h.ada, h.acme), "ivy@people.example", "member"), site))
	asked := h.browser().get(h.app("Helper").question) // of somebody who is not signed in
	used := v.press(must(t, v.get(linkIn(t, mailTo(t, box, "new@people.example", 1))), http.StatusOK), "Confirm", nil)
	since := time.Date(2027, 3, 4, 5, 6, 7, 0, time.UTC)
	one := func(says string, is, unit time.Duration) string {
		if is <= 0 || is%unit != 0 {
			t.Fatalf("%q can't be said of %s", says, is)
		}
		return fmt.Sprintf(says, is/unit)
	}
	privacy, theTerms := h.legalPage("/privacy"), h.legalPage("/terms")
	for _, says := range []string{
		one("one keeps you signed in, for %d days", in.lastsFor(t, auth.CookieName), day),
		one("a browser that signed in before, for %d days,", in.lastsFor(t, "formward_pass"), day),
		one("with your link, for %d hours,", signUp.lastsFor(t, "formward_signup"), time.Hour),
		one("that you opened an invite, for %d days,", invite.lastsFor(t, "formward_invite"), day),
		one("where you were when an app asked to be let in, or which plan you chose on our website, for %d hours", asked.lastsFor(t, "formward_question"), time.Hour),
		one("one remembers, for %d minutes, that you used a link from an email", used.lastsFor(t, "formward_done"), time.Minute),
		"Our copies for emergencies: about 31 days, as long as a newer copy is made every day.", "Lines in our logs: 15 days.", "Visits: 401 days.",
	} {
		privacy.saysAll(t, "LCH-R3", says)
	}
	theTerms.saysAll(t, "LCH-R3", one("we email the owners and try again after %d days.", pay.TriesAgain(since).Sub(since), day),
		one("If it isn't paid after %d days,", pay.EndsUnpaid(since).Sub(since), day), "or 100 XTS if that is more")
}

// isANumber are the fields of legal.Values that are numbers.
var isANumber = regexp.MustCompile(`(?:Days|Hours|Minutes)$`)

// writesANumber says that a number of the legal texts is written down where they are filled in, in place of the name of
// what keeps to it.
var writesANumber = astcheck.Detector{
	Name: "a number of the legal texts that nothing keeps to",
	Match: func(f *ast.File) (found bool) {
		ast.Inspect(f, func(n ast.Node) bool {
			values, is := n.(*ast.CompositeLit)
			if !is {
				return true
			}
			if of, is := values.Type.(*ast.SelectorExpr); !is || of.Sel.Name != "Values" || !isNamed(of.X, "legal") {
				return true
			}
			for _, el := range values.Elts {
				pair, is := el.(*ast.KeyValueExpr)
				if !is {
					found = true // without its name nobody sees which it is
					continue
				}
				key, _ := pair.Key.(*ast.Ident)
				if key == nil || !isANumber.MatchString(key.Name) {
					continue
				}
				named := false
				ast.Inspect(pair.Value, func(n ast.Node) bool {
					if sel, is := n.(*ast.SelectorExpr); is && !isNamed(sel.X, "time") {
						named = true
					}
					return true
				})
				found = found || !named
			}
			return true
		})
		return found
	},
	Positive: map[string]string{
		"a plain number":           "package a\nvar v = legal.Values{Name: c.Name, InviteDays: 7}",
		"a sum of the clock's":     "package a\nvar v = legal.Values{SessionDays: int(720 * time.Hour / (24 * time.Hour))}",
		"a name of its own beside": "package a\nconst seven = 7\nvar v = legal.Values{ExportDays: seven}",
		"without the names":        "package a\nvar v = legal.Values{\"a\", 7}",
	},
	Negative: map[string]string{
		"a constant of who keeps to it": "package a\nvar v = legal.Values{InviteDays: ofservice.InviteDays, SessionDays: int(auth.SessionLife / (24 * time.Hour)), LogDays: c.KeepLogs}",
		"a value of something else":     "package a\nvar v = other.Values{InviteDays: 7}",
	},
}

// isNamed says that an expression is this name.
func isNamed(e ast.Expr, name string) bool {
	id, is := e.(*ast.Ident)
	return is && id.Name == name
}

func TestNoNumberOfTheTextsIsWrittenDownTwice(t *testing.T) { // LCH-R3: changed there, changed here
	t.Parallel()
	writesANumber.Verify(t)
	fills := 0
	for _, dir := range astcheck.Folders(t, ".") {
		if dir == "internal/legal" {
			continue
		}
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			if !strings.Contains(contentOf(t, path), "legal.Values{") {
				continue
			}
			fills++
			if writesANumber.Match(f) {
				t.Errorf("LCH-R3 %s fills in a number of the legal texts itself: give it the constant of what keeps to it", path)
			}
		}
	}
	if fills != 1 {
		t.Errorf("LCH-R3 the legal texts are filled in at %d places, want one", fills)
	}
}

// ---- its cookies ----

// saidOfCookies is what the page about privacy says of each cookie that the program sets.
var saidOfCookies = map[string]string{
	"formward_session":  "one keeps you signed in",
	"formward_flash":    "one shows a short note on the next page",
	"formward_signup":   "one remembers that you wait for the email with your link",
	"formward_invite":   "one that you opened an invite",
	"formward_question": "one where you were when an app asked to be let in, or which plan you chose on our website, for",
	"formward_pass":     "one remembers a browser that signed in before",
	"formward_done":     "minutes, that you used a link from an email",
	"formward_pause":    `one says "don't count my visits"`,
}

func TestThePrivacyPageNamesEveryCookie(t *testing.T) { // LCH-R3
	t.Parallel()
	privacy := theService(t, tells(usagetest.New(t))).legalPage("/privacy") // one of them is of counting visits
	found := map[string]bool{}
	names := regexp.MustCompile(`"(formward_[a-z]+)"`)
	if err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (strings.HasPrefix(d.Name(), ".") || slices.Contains([]string{"node_modules", "e2e", "planning", "testdata"}, d.Name())) {
				return fs.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			for _, m := range names.FindAllStringSubmatch(contentOf(t, path), -1) {
				found[m[1]] = true
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	delete(found, "formward_copy") // a table in a copy (internal/store/label.go)
	for name := range found {
		says := saidOfCookies[name]
		if says == "" {
			t.Errorf("LCH-R3 nobody says what the page about privacy has of the cookie %s", name)
			continue
		}
		privacy.saysAll(t, "LCH-R3 the cookie "+name, says)
	}
	for name := range saidOfCookies {
		if !found[name] {
			t.Errorf("LCH-R3 no part of the program has the cookie %s any more", name)
		}
	}
}

// TestWhatALegalPageIsAskedWithIsNotRepeated: it takes nothing from its address.
func TestWhatALegalPageIsAskedWithIsNotRepeated(t *testing.T) { // LCH-R3
	t.Parallel()
	h := theService(t, nil)
	for _, one := range legalOnes {
		for _, more := range []string{"?q=" + url.QueryEscape(`"><script>zz-in(1)</script>`), "?version=zz-in"} {
			if a := h.legalPage(one.path + more); strings.Contains(a.body, "zz-in") {
				t.Errorf("LCH-R3 %s repeats what stands in its address", one.path)
			}
		}
		for _, not := range []string{one.path + "/zz", one.path + ".txt", one.path + ".held"} {
			if a := h.browser().get(not); a.status != http.StatusNotFound {
				t.Errorf("LCH-R3 %s answers %d", not, a.status)
			}
		}
	}
}

// ---- encrypted ----

// staysEncrypted tells a browser to come with https alone for a year. The domains below this one are none of the
// service's to decide about, and so is a list that comes with a browser.
const staysEncrypted = "max-age=31536000"

// TestTheServiceIsReachedEncrypted: each answer says so, whatever it is, since the first one may be any. On the service's
// own computer without https, and on an install, none does: a browser would then find neither any more.
func TestTheServiceIsReachedEncrypted(t *testing.T) { // LCH-R3
	t.Parallel()
	of := func(where string, header http.Header, want ...string) {
		t.Helper()
		if got := header.Values("Strict-Transport-Security"); !slices.Equal(got, want) {
			t.Errorf("LCH-R3 %s tells the browser %q about https, want %q", where, got, want)
		}
	}
	answers := func(h *hosted) map[string]answer {
		v, ada := h.browser(), h.as(h.ada, h.acme)
		if _, err := h.main.DB().Exec("CREATE TRIGGER zz_breaks BEFORE INSERT ON api_tokens BEGIN SELECT RAISE(ABORT, 'zz-refused'); END"); err != nil {
			t.Fatal(err)
		}
		return map[string]answer{
			"the website": v.get("/"), "signing in": v.get("/admin/login"), "signing up": v.get("/signup"), "a page for nobody": v.get(rootOf(h.acme) + "/admin/forms"),
			"a page of the app": must(t, ada.at("/forms"), http.StatusOK), "nothing": v.get("/zz-nowhere"), "a file": v.get("/static/favicon.svg"), "the health": must(t, v.get("/healthz"), http.StatusOK),
			"a form that is not there": v.post("/f/zz-nowhere", url.Values{"message": {"Hello"}}), "a wrong password": v.post("/admin/login", url.Values{"username": {"zz"}, "password": {"zz"}}),
			"a wrong way to ask": v.post("/healthz", nil), "an agent without a token": v.post("/mcp", nil),
			"a bug": must(t, ada.post(ada.root+"/admin/tokens", url.Values{"name": {"Helper"}, "scopes": {"read"}, "reach": {"all"}}), http.StatusInternalServerError),
		}
	}
	for what, a := range answers(theService(t, withAgents)) {
		of(what, a.header, staysEncrypted)
	}
	for _, own := range []string{"http://localhost:8080", "http://127.0.0.1:8080", "http://[::1]:8080"} {
		for what, a := range answers(theService(t, func(d *hostedDeps) { withAgents(d); d.cfg.BaseURL = own })) {
			of(what+" at "+own, a.header)
		}
	}

	// The program itself, with the setting as somebody types it.
	built := forAnyFolder(t)
	asks := func(p *program) http.Header {
		t.Helper()
		resp, err := http.Get(p.start(t) + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.Header
	}
	p := newProgram(t, built)
	p.last = append(p.hosting(), "BASE_URL=HTTPS://forms.example")
	of("the service at HTTPS://forms.example", asks(p), staysEncrypted)
	p = newProgram(t, built)
	p.last = p.hosting() // at 127.0.0.1
	of("the service on its own computer", asks(p))
	p = newProgram(t, built)
	p.last = []string{"BASE_URL=https://forms.example"}
	of("an install", asks(p))
	p = newProgram(t, built)
	p.last = append(p.hosting(), "BASE_URL=http://forms.example")
	if why := reason(t, p.refuses(t)); !strings.Contains(why, "BASE_URL") {
		t.Errorf("LCH-R3 at http://forms.example it does not start, and says %q, want the setting", why)
	}
}

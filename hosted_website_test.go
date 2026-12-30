package main

import (
	"bytes"
	"encoding/xml"
	"html"
	picture "image"
	_ "image/jpeg"
	_ "image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/website"
)

// The website of the hosted service (T61 of phase 6): the home page, "Hosted, or on your own server", and the frame that
// the prices and the legal pages get too. What is expected comes from the spec (planning/specs/ready-to-launch.md), E1 to
// E3 of the design, the README, and the drawings web.home and web.selfhost of batch-6, whose words are in
// planning/design/sketch/gen/b6.py; four sentences of the home page are newer (oldWords). How it looks is in e2e/website.spec.ts and e2e/every-service-page.spec.ts.
//
// What holds for every page of a website is asked of website.Pages, so that a page that is added is held to it by itself.

// selfHosting is the address of "Hosted, or on your own server".
const selfHosting = "/self-hosting"

// notThereYet are the addresses that the website links to and nobody serves yet, each with the task that does. It only
// gets shorter: a page that is there and still stands here fails.
var notThereYet = map[string]string{"/privacy/dont-count": "T69"}

// ourSource is where the source code is.
const ourSource = "https://github.com/barancezayirli/formward"

// ofTheSeller are the pages of Stripe and its company Link that the legal texts lead to.
var ofTheSeller = []string{"https://link.com/terms", "https://stripe.com/privacy"}

// isTheWebsite fails unless an answer is the home page of the website.
func isTheWebsite(t *testing.T, item, who string, a answer) {
	t.Helper()
	if a.status != http.StatusOK || a.to != "" || !strings.Contains(a.reads(), "Your website's forms, taken care of") {
		t.Errorf("%s %s gets %d to %q at %s, want the website: %.200q", item, who, a.status, a.to, a.path, a.reads())
	}
}

func TestWhoeverIsNotSignedInSeesTheWebsite(t *testing.T) { // LCH-R1, E1
	t.Parallel()
	h := theService(t, nil)
	over, madeUp, blank := h.as(h.ada, h.acme), h.browser(), h.browser()
	// It is over by the clock of the database, which no test holds.
	if done, err := h.main.DB().Exec("UPDATE sessions SET expires_at = datetime('now', '-1 hour') WHERE user_id = ?", h.ada.ID); err != nil {
		t.Fatal(err)
	} else if n, _ := done.RowsAffected(); n != 1 {
		t.Fatalf("%d sessions of hers were ended, want one", n)
	}
	out := h.as(h.mia, h.box)
	must(t, out.post(out.root+"/admin/logout", nil), http.StatusFound)
	madeUp.hold("formward_session", strings.Repeat("a", 64))
	blank.hold("formward_session", " ")
	if over.cookie("formward_session") == "" {
		t.Fatal("the browser has no session that ended, so this tests nothing")
	}
	signedIn := map[string]*visitor{"a member": h.as(h.mia, h.box), "who is in no organization": h.as(h.jon, "")}

	for _, path := range []string{"/", "/?", "/?utm_source=a&next=/admin/forms", "/?q=%22%3E%3Cscript%3Ealert(1)%3C/script%3E"} {
		for who, v := range map[string]*visitor{"nobody": h.browser(), "whose session ended": over, "who signed out": out, "with a session that never was": madeUp, "with an empty session": blank} {
			var a answer
			if n := h.opens(func() { a = v.get(path) }); n != 0 {
				t.Errorf("LCH-R1 %s at %s: %d databases of organizations were opened for the website", who, path, n)
			}
			isTheWebsite(t, "LCH-R1", who, a)
			if len(a.cookies) != 0 {
				t.Errorf("LCH-R1 %s at %s is given the cookies %v by looking", who, path, a.cookies)
			}
			if strings.Contains(a.body, "alert(1)") || strings.Contains(a.body, "utm_source") {
				t.Errorf("LCH-R1 the website repeats what stood in the address %s", path)
			}
			// The same address is the app once they are signed in, so no browser and no proxy may keep this one for it.
			if !says(a.header, "Cache-Control", "no-cache") && !says(a.header, "Cache-Control", "no-store") {
				t.Errorf("E1 the website at %s may be kept and shown again to who is signed in by then: Cache-Control %q", path, a.header.Values("Cache-Control"))
			}
		}
		for who, v := range signedIn {
			if a := v.get(path); a.status != http.StatusFound || a.to != "/admin" {
				t.Errorf("E1 %s gets %d to %q at %s, want the app at /admin, as today", who, a.status, a.to, path)
			}
		}
	}
	// Every other page of it is for everybody.
	for who, v := range map[string]*visitor{"nobody": h.browser(), "a member": signedIn["a member"]} {
		if a := v.get(selfHosting); a.status != http.StatusOK || !strings.Contains(a.reads(), "Hosted, or on your own server") {
			t.Errorf("LCH-R1 %s gets %d to %q at %s: %.200q", who, a.status, a.to, selfHosting, a.reads())
		}
	}
}

// TestWhoeverSignsInAndOutGoesBetweenTheAppAndTheWebsite: in one browser, at one address.
func TestWhoeverSignsInAndOutGoesBetweenTheAppAndTheWebsite(t *testing.T) { // LCH-R1, E1
	t.Parallel()
	h := theService(t, nil)
	v := h.browser()
	isTheWebsite(t, "E1", "nobody yet", v.get("/"))
	v.signsIn(h.ada.Username, theirPassphrase)
	if a := v.lands(v.get("/")); !strings.HasPrefix(a.path, rootOf(h.acme)+"/admin") {
		t.Errorf("E1 signed in, / leads to %s (%d), want the app", a.path, a.status)
	}
	must(t, v.post(rootOf(h.acme)+"/admin/logout", nil), http.StatusFound)
	isTheWebsite(t, "E1", "signed out again", v.get("/"))
	// What stands at the address of an organization is no website, for whoever asks.
	if a := h.browser().get(rootOf(h.acme) + "/"); a.status == http.StatusOK || strings.Contains(a.body, "taken care of") {
		t.Errorf("E1 at the address of an organization is the website: %d", a.status)
	}
}

// TestAskingAboutAPageOfTheWebsiteIsAnsweredAsOpeningIt: a program that shows what is behind a link asks with HEAD first.
func TestAskingAboutAPageOfTheWebsiteIsAnsweredAsOpeningIt(t *testing.T) { // LCH-R1
	t.Parallel()
	h := theService(t, nil)
	for _, path := range append(pathsOfTheWebsite(), "/robots.txt", "/sitemap.xml") {
		opened, asked := h.browser().get(path), h.browser().send(httptest.NewRequest("HEAD", site+path, nil))
		if opened.status != http.StatusOK || asked.status != http.StatusOK || asked.header.Get("Content-Type") != opened.header.Get("Content-Type") {
			t.Errorf("LCH-R1 %s is answered %d (%s), and asked about %d (%s), want 200 and the same kind", path, opened.status, opened.header.Get("Content-Type"), asked.status, asked.header.Get("Content-Type"))
		}
	}
}

// pathsOfTheWebsite are the addresses of all its pages.
func pathsOfTheWebsite() (all []string) {
	for _, page := range website.Pages {
		all = append(all, page.Path)
	}
	return all
}

// ---- what it says ----

// headingsOf are the headings of a page, each with its level.
func headingsOf(a answer) (all []string) {
	for _, m := range regexp.MustCompile(`(?s)<h([1-6])\b[^>]*>(.*?)</h[1-6]>`).FindAllStringSubmatch(a.body, -1) {
		_, words := readHTML(m[2])
		all = append(all, m[1]+" "+words)
	}
	return all
}

// inThisOrder fails unless a page says all of these, one after another.
func inThisOrder(t *testing.T, item string, a answer, all ...string) {
	t.Helper()
	left := a.reads()
	for _, one := range all {
		at := strings.Index(left, one)
		if at < 0 {
			t.Errorf("%s %s does not say %q where it is drawn: %.200q", item, a.path, one, left)
			continue
		}
		left = left[at+len(one):]
	}
}

// codeOn is the text of the pieces of code on a page, as whoever copies one gets it.
func codeOn(a answer) (all []string) {
	for _, m := range regexp.MustCompile(`(?s)<pre\b[^>]*>(.*?)</pre>`).FindAllStringSubmatch(a.body, -1) {
		all = append(all, strings.Trim(html.UnescapeString(anyTag.ReplaceAllString(m[1], "")), "\n"))
	}
	return all
}

// oldWords are what the drawings said and the program does not do: it lets go of a message at the end of its time, a waitlist
// sends an email to each person only where one is written, and a new place that an agent sets waits for a person.
var oldWords = []string{"keeps every message", "Each held message shows", "a position, a confirmation email", "its steps and its freebie."}

func TestTheHomePageSaysWhatIsDrawn(t *testing.T) { // LCH-AC1, web.home.page
	t.Parallel()
	a := must(t, theService(t, nil).browser().get("/"), http.StatusOK)
	if got, want := headingsOf(a), []string{
		"1 Your website's forms, taken care of", "2 You change one line", "2 Then it goes where you work", "2 Spam is held where you can check it",
		"2 And your agent can do the routine", "3 Clear the spam", "3 Sort what came in", "3 Set up a form",
		"2 Also in there", "3 Waitlists", "3 Freebies", "3 Your data stays yours", "2 Put your first form to work",
	}; !slices.Equal(got, want) {
		t.Errorf("LCH-AC1 the headings are %q\nand drawn %q", got, want)
	}
	inThisOrder(t, "LCH-AC1", mainOf(a),
		"Point any HTML form at Formward. It keeps your messages, holds the spam, and passes the real ones on to the tools you use.",
		"Start free", "Host it yourself",
		"Keep your own HTML and your own design. No script, no plugin. No HTML yet? Paste a ready-made form instead.",
		"Save the person in Twenty, post to Slack, call your own webhook, send your price list. You choose the steps, and each message shows what ran. If one fails, you try it again.",
		"You see why each message was held.", "A real customer in there is one press away from your inbox. The rest is deleted by itself.",
		"Connect your own agent. You choose what it may do and which forms it sees, and you can take it back at any time.",
		"It goes through what is held, suggests rules and says why. You agree, or not.",
		"It tags each message, and the tag can start an action, like a post to your sales channel.",
		"Say what you need. You get the form, its steps and its freebie, and you approve each new place.",
		"Each person gets a position, your confirmation email if you write one, and your news when you launch.",
		"A price list or a guide for whoever fills in the form, on the page and by email.",
		"Export it at any time, or run all of it on your own server.",
		"Put your first form to work", "Start free", "Host it yourself")
	if says := metaOf(a)["description"]; !strings.Contains(says, "It keeps your messages, holds the spam,") {
		t.Errorf("LCH-R1 a search shows the home page with %q, which is not what the page says", says)
	}
	for _, old := range oldWords {
		if strings.Contains(a.body, old) || strings.Contains(a.reads(), old) {
			t.Errorf("LCH-R1 the home page still says %q", old)
		}
	}
	want := "<form method=\"POST\"\n  action=\"https://forms.example.com/f/quote\">\n  <input name=\"email\" type=\"email\">\n  <textarea name=\"message\"></textarea>\n  <button>Send</button>\n</form>"
	if got := codeOn(a); !slices.Equal(got, []string{want}) {
		t.Errorf("LCH-AC1 the code is %q\nand drawn %q", got, want)
	}
}

func TestTheOtherPageSetsHostedBesideYourOwnServer(t *testing.T) { // LCH-AC1, web.selfhost.page
	t.Parallel()
	a := must(t, theService(t, nil).browser().get(selfHosting), http.StatusOK)
	if got, want := headingsOf(a), []string{"1 Hosted, or on your own server", "2 Install it with one command", "2 Put your first form to work"}; !slices.Equal(got, want) {
		t.Errorf("LCH-AC1 the headings are %q\nand drawn %q", got, want)
	}
	inThisOrder(t, "LCH-AC1", mainOf(a), "It is the same product, and the same open source code.",
		"One small image and one data file. No database to set up. Open it on port 8080 and sign in with admin and admin. It asks you to change the password.",
		"Put your first form to work", "Start free", "Host it yourself")
	var rows [][]string
	for _, row := range regexp.MustCompile(`(?s)<tr\b.*?</tr>`).FindAllString(a.body, -1) {
		var cells []string
		for _, cell := range regexp.MustCompile(`(?s)<t[hd]\b[^>]*>(.*?)</t[hd]>`).FindAllStringSubmatch(row, -1) {
			_, words := readHTML(cell[1])
			cells = append(cells, words)
		}
		rows = append(rows, cells)
	}
	want := [][]string{
		{"", "Hosted", "Your own server"},
		{"Features", "Decided by your plan", "All of them"},
		{"Limits", "Decided by your plan", "None"},
		{"Who looks after it", "We do: updates, backups, email", "You do"},
		{"Where the messages are", "On our servers", "On yours, in one file"},
		{"People", "Organizations, with owner, admin and member", "Users who can all do everything"},
		{"Email", "Set up for you", "Your own mail server"},
		{"Cost", "Free to start", "Your server"},
	}
	if !slices.EqualFunc(rows, want, slices.Equal[[]string]) {
		t.Errorf("LCH-AC1 the table is %q\nand drawn %q", rows, want)
	}
}

// TestEveryPageOfTheWebsiteHasTheFrame: the header and the footer of the drawings, once each, with where one is.
func TestEveryPageOfTheWebsiteHasTheFrame(t *testing.T) { // LCH-AC1, LCH-R1
	t.Parallel()
	h := theService(t, nil)
	home := h.browser().get("/")
	for _, page := range website.Pages {
		a := h.browser().get(page.Path)
		for _, once := range []string{"<header", "<main", "<footer", "<h1", "<title"} {
			if n := strings.Count(a.body, once); n != 1 {
				t.Errorf("LCH-AC1 %s has %d of %s>, want one", page.Path, n, once)
			}
		}
		var top, here []string
		for _, link := range linksIn(firstOf(a, "header").body) {
			to := link.attr("href")
			// How it works is the home page, or a place on it.
			if at, place, on := strings.Cut(to, "#"); on && at == "/" && strings.Contains(home.body, `id="`+place+`"`) {
				to = "/"
			}
			top = append(top, link.words+" "+to)
			if link.attr("aria-current") == "page" {
				here = append(here, link.words)
			}
		}
		// In any order, and one may be there twice: a phone is drawn with the button beside the name, a computer with it at the
		// end. What is shown, and in which order, is looked at in e2e/website.spec.ts.
		slices.Sort(top)
		top = slices.Compact(top)
		if want := []string{"Formward /", "Host it yourself " + selfHosting, "How it works /", "Prices /pricing", "Sign in /admin/login", "Start free /signup"}; !slices.Equal(top, want) {
			t.Errorf("LCH-AC1 the header of %s has %q\nand is drawn with %q", page.Path, top, want)
		}
		if want := map[string][]string{selfHosting: {"Host it yourself"}, "/pricing": {"Prices"}}[page.Path]; !slices.Equal(here, want) {
			t.Errorf("LCH-AC1 on %s the header says that one is at %q, want %q", page.Path, here, want)
		}
		foot := firstOf(a, "footer")
		foot.saysAll(t, "LCH-AC1", "Formward is open source, AGPL-3.0.")
		var bottom []string
		for _, link := range linksIn(foot.body) {
			bottom = append(bottom, link.words+" "+link.attr("href"))
		}
		if want := []string{"Terms /terms", "Privacy /privacy", "Acceptable use /acceptable-use", "Who is responsible /data", "Source code " + ourSource}; !slices.Equal(bottom, want) {
			t.Errorf("LCH-AC1 the footer of %s has %q\nand is drawn with %q", page.Path, bottom, want)
		}
	}
}

// TestEveryLinkOfTheWebsiteLeadsSomewhere, but to the pages of notThereYet, each of which has to be missing still.
func TestEveryLinkOfTheWebsiteLeadsSomewhere(t *testing.T) { // LCH-R1
	t.Parallel()
	h := theService(t, nil)
	asked, linked := map[string]answer{}, map[string]bool{}
	open := func(path string) answer {
		if _, was := asked[path]; !was {
			asked[path] = h.browser().get(path)
		}
		return asked[path]
	}
	for _, page := range website.Pages {
		a := open(page.Path)
		links := linksIn(a.body)
		if len(links) < 8 {
			t.Errorf("LCH-R1 %s has %d links, so this looks at the wrong page", page.Path, len(links))
		}
		for _, link := range links {
			to, err := url.Parse(link.attr("href"))
			switch {
			case err != nil || link.attr("href") == "" || link.attr("href") == "#" || link.words == "":
				t.Errorf("LCH-R1 on %s the link %q leads to %q", page.Path, link.words, link.attr("href"))
				continue
			case to.IsAbs() || to.Host != "":
				if to.String() != ourSource && !slices.Contains(ofTheSeller, to.String()) {
					t.Errorf("LCH-R1 on %s the link %q leads to %q, which is neither ours nor the source code nor the seller's", page.Path, link.words, to)
				}
				continue
			}
			path := (&url.URL{Path: page.Path}).ResolveReference(to).Path
			linked[path] = true
			if notThereYet[path] != "" {
				continue
			}
			there := open(path)
			if there.status != http.StatusOK {
				t.Errorf("LCH-R1 on %s the link %q leads to %s, which answers %d to %q", page.Path, link.words, path, there.status, there.to)
			}
			if to.Fragment != "" && !strings.Contains(there.body, `id="`+to.Fragment+`"`) {
				t.Errorf("LCH-R1 on %s the link %q leads to a place %q that is not on %s", page.Path, link.words, to.Fragment, path)
			}
		}
	}
	for path, task := range notThereYet {
		if a := h.browser().get(path); a.status != http.StatusNotFound {
			t.Errorf("%s answers %d by now: take it off notThereYet (%s)", path, a.status, task)
		}
		if !linked[path] {
			t.Errorf("LCH-R1 no page of the website links to %s", path)
		}
	}
}

// TestTheWebsiteNamesNoPrice: what a plan costs and allows is a setting, which the page of the prices shows and nobody writes down: hosted_prices_test.go.
func TestTheWebsiteNamesNoPrice(t *testing.T) { // LCH-R1, LCH-R2
	t.Parallel()
	h := theService(t, nil)
	for _, path := range []string{"/", selfHosting} {
		a := must(t, h.browser().get(path), http.StatusOK)
		if found := regexp.MustCompile(`[$€£]\s?\d|\d\s?(?:[$€£]|USD|EUR)`).FindString(a.reads()); found != "" {
			t.Errorf("LCH-R2 %s has the price %q written in it", path, found)
		}
		a.saysNone(t, "LCH-R2", "The first one") // the name of the plan there is
	}
}

func TestTheWebsiteShowsTheREADMEsCommand(t *testing.T) { // LCH-R1
	t.Parallel()
	// One command over several lines: each but the last ends with a backslash.
	oneLine := func(where, text string) string {
		if joined := strings.ReplaceAll(text, "\\\n", " "); strings.Contains(joined, "\n") {
			t.Errorf("LCH-R1 the command %s is more than one when it is pasted: %q", where, text)
		} else {
			text = joined
		}
		return strings.Join(strings.Fields(text), " ")
	}
	readme := regexp.MustCompile("(?s)```bash\n(docker run [^`]*?)\n```").FindStringSubmatch(contentOf(t, "README.md"))
	if readme == nil {
		t.Fatal("the README has no command that begins with docker run")
	}
	want := oneLine("of the README", readme[1])
	if !strings.Contains(want, "SECRET_KEY=") || !strings.Contains(want, "formward:latest") {
		t.Fatalf("that is not how to install it: %q", want)
	}
	code := codeOn(must(t, theService(t, nil).browser().get(selfHosting), http.StatusOK))
	if len(code) != 1 {
		t.Fatalf("LCH-R1 the page has %d pieces of code, want the command alone: %q", len(code), code)
	}
	if got := oneLine("of the page", code[0]); got != want {
		t.Errorf("LCH-R1 the page says %q\nand the README %q", got, want)
	}
}

// ---- what it loads ----

// loadedBy are the files that a page loads by itself, or can: each source of a picture is one, for its width and its look.
func loadedBy(a answer) (all []string) {
	for _, el := range a.elements {
		switch el.name {
		case "link":
			if rel := el.attr("rel"); rel != "canonical" {
				all = append(all, el.attr("href"))
			}
		case "script", "img", "source", "iframe", "embed", "video", "audio", "track", "input":
			if src := el.attr("src"); src != "" {
				all = append(all, src)
			}
			all = append(all, sourcesIn(el.attr("srcset"))...)
		}
	}
	slices.Sort(all)
	return slices.Compact(all)
}

// sourcesIn are the addresses of a srcset, without how wide or how dense each is.
func sourcesIn(srcset string) (all []string) {
	for _, one := range strings.Split(srcset, ",") {
		if words := strings.Fields(one); len(words) > 0 {
			all = append(all, words[0])
		}
	}
	return all
}

func TestTheWebsiteLoadsNothingFromElsewhereAndNeedsNoScript(t *testing.T) { // LCH-R1
	t.Parallel()
	h := theService(t, nil)
	ofAll := h.browser().get("/signup")
	for _, page := range website.Pages {
		a := h.browser().get(page.Path)
		if a.status != http.StatusOK || !strings.HasPrefix(a.header.Get("Content-Type"), "text/html") {
			t.Errorf("LCH-R1 %s answers %d as %q", page.Path, a.status, a.header.Get("Content-Type"))
			continue
		}
		for _, name := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy"} {
			if got, want := a.header.Values(name), ofAll.header.Values(name); len(got) != 1 || !slices.Equal(got, want) {
				t.Errorf("LCH-R1 %s has the %s %q, want the one that every page has, %q", page.Path, name, got, want)
			}
		}
		framed(t, page.Path, a, false)
		if len(a.cookies) != 0 {
			t.Errorf("LCH-R1 looking at %s sets the cookies %v", page.Path, a.cookies)
		}
		for _, el := range a.elements {
			if slices.Contains([]string{"script", "iframe", "object", "embed", "base", "form"}, el.name) {
				t.Errorf("LCH-R1 %s has a <%s>", page.Path, el.name)
			}
			for _, at := range el.attrs {
				if strings.HasPrefix(at.name, "on") || strings.HasPrefix(strings.ToLower(strings.TrimSpace(at.value)), "javascript:") || at.name == "http-equiv" || at.name == "ping" {
					t.Errorf("LCH-R1 %s has %s=%q on a <%s>", page.Path, at.name, at.value, el.name)
				}
			}
		}
		files := loadedBy(a)
		if len(files) < 4 {
			t.Errorf("LCH-R1 %s loads only %q, so this looks at the wrong page", page.Path, files)
		}
		for _, file := range files {
			path, version, _ := strings.Cut(file, "?v=")
			if !strings.HasPrefix(file, "/static/") {
				t.Errorf("LCH-R1 %s loads %q, which is not one of our files", page.Path, file)
				continue
			}
			// A browser keeps a file for a year (staticHandler), so a changed one needs another address.
			if version != assetVersion() && !strings.HasPrefix(path, "/static/fonts/") {
				t.Errorf("LCH-R1 %s loads %q without the version of the files, so a changed one is never seen", page.Path, file)
			}
			if got := h.browser().get(file); got.status != http.StatusOK {
				t.Errorf("LCH-R1 %s loads %s, which answers %d", page.Path, file, got.status)
			}
		}
		sheets, _ := loaded(a.body, loadsSheet)
		if want := append(stylesheets(t), ofTheService, ofTheWebsite); !slices.Equal(sheets, want) { // the plans are drawn as in the app
			t.Errorf("LCH-AC1 %s loads the stylesheets %q, want %q", page.Path, sheets, want)
		}
	}
}

// pictureOn is a picture of a page: what is shown, and what is shown in its place in the dark or on a phone.
type pictureOn struct {
	element
	sources []element
}

func picturesOn(a answer) (all []pictureOn) {
	var sources []element
	for _, el := range a.elements {
		switch el.name {
		case "picture":
			sources = nil
		case "source":
			sources = append(sources, el)
		case "img":
			all = append(all, pictureOn{el, sources})
			sources = nil
		}
	}
	return all
}

// files are all that can be loaded for a picture.
func (p pictureOn) files() (all []string) {
	for _, el := range append([]element{p.element}, p.sources...) {
		if src := el.attr("src"); src != "" {
			all = append(all, src)
		}
		all = append(all, sourcesIn(el.attr("srcset"))...)
	}
	return all
}

// TestTheHomePageShowsTheAppInLightAndDark: three pictures of it, each with one for the dark, and the first two with one for a
// phone. That they are of the running program is looked at by hand; what they are of is in the words for whoever can't see.
func TestTheHomePageShowsTheAppInLightAndDark(t *testing.T) { // LCH-AC1
	t.Parallel()
	h := theService(t, nil)
	pictures := picturesOn(must(t, h.browser().get("/"), http.StatusOK))
	drawn := []string{"A message open in Formward, with its tags and what happened after it arrived", "The steps that run after a submit", "A held message, with the reasons it was held"}
	if len(pictures) != len(drawn) {
		t.Fatalf("LCH-AC1 the home page has %d pictures, want %d", len(pictures), len(drawn))
	}
	for i, p := range pictures {
		if p.attr("alt") != drawn[i] {
			t.Errorf("LCH-AC1 the picture %d is said to be %q, and drawn as %q", i+1, p.attr("alt"), drawn[i])
		}
		if p.attr("width") == "" || p.attr("height") == "" {
			t.Errorf("LCH-AC1 the page moves when %q comes: it says no width and height", drawn[i])
		}
		light := h.browser().get(p.attr("src"))
		dark, phone := 0, 0
		for _, source := range p.sources {
			media := source.attr("media")
			inTheDark := regexp.MustCompile(`prefers-color-scheme:\s*dark`).MatchString(media)
			if inTheDark {
				dark++
			}
			if strings.Contains(media, "width") {
				phone++
			}
			for _, file := range sourcesIn(source.attr("srcset")) {
				if got := h.browser().get(file); inTheDark && got.body == light.body {
					t.Errorf("LCH-AC1 %q is the same picture in the dark as in the light", drawn[i])
				}
			}
		}
		if dark == 0 {
			t.Errorf("LCH-AC1 %q has no picture for the dark", drawn[i])
		}
		if i < 2 && phone < 2 {
			t.Errorf("LCH-AC1 %q has %d sources for a phone, want one for the light and one for the dark: the one of a computer is too small to read there", drawn[i], phone)
		}
		for _, file := range p.files() {
			if got := h.browser().get(file); got.status != http.StatusOK || !strings.HasPrefix(got.header.Get("Content-Type"), "image/") || !strings.HasPrefix(http.DetectContentType([]byte(got.body)), "image/") {
				t.Errorf("LCH-AC1 %s answers %d as %q and is no picture", file, got.status, got.header.Get("Content-Type"))
			}
		}
	}
}

// TestTheFirstViewOfTheWebsiteIsSmall: the page, its sheets, its letters and the pictures that do not wait until somebody
// scrolls to them, each at its largest, whatever the screen.
func TestTheFirstViewOfTheWebsiteIsSmall(t *testing.T) { // LCH-R1
	t.Parallel()
	const most = 500_000 // bytes
	h := theService(t, nil)
	for _, page := range website.Pages {
		a := h.browser().get(page.Path)
		must(t, a, http.StatusOK)
		size := func(file string) int { return len(must(t, h.browser().get(file), http.StatusOK).body) }
		pictures := picturesOn(a)
		ofPictures := map[string]bool{}
		all := len(a.body)
		for i, p := range pictures {
			largest := 0
			for _, file := range p.files() {
				ofPictures[file] = true
				largest = max(largest, size(file))
			}
			waits := strings.EqualFold(p.attr("loading"), "lazy")
			if i == 0 && waits {
				t.Errorf("LCH-R1 the first picture of %s waits for its turn, and it is in the first view", page.Path)
			}
			if !waits {
				all += largest
			}
		}
		for _, file := range loadedBy(a) {
			if !ofPictures[file] {
				all += size(file)
			}
		}
		if all > most {
			t.Errorf("LCH-R1 the first view of %s is %d bytes, want %d at most", page.Path, all, most)
		}
		if page.Path == "/" && len(pictures) == 0 {
			t.Error("LCH-R1 the home page has no picture, so this weighs the wrong page")
		}
	}
}

// ---- who finds it ----

// metaOf are what a page says of itself to other programs, by the name of each.
func metaOf(a answer) map[string]string {
	all := map[string]string{}
	for _, el := range a.elements {
		switch {
		case el.name == "meta" && el.attr("content") != "":
			all[el.attr("name")+el.attr("property")] = el.attr("content")
		case el.name == "link" && el.attr("rel") == "canonical":
			all["canonical"] = el.attr("href")
		case el.name == "title":
			all["title"] = strings.TrimSpace(el.text)
		}
	}
	return all
}

func TestASharedLinkToTheWebsiteShowsWhatItIs(t *testing.T) { // LCH-R1
	t.Parallel()
	h := theService(t, nil)
	seen := map[string]string{}
	for _, page := range website.Pages {
		// Whoever asks may name any host, and a proxy would keep what it was told.
		req := asBrowser("GET", page.Path)
		req.Host = "evil.example"
		req.Header.Set("X-Forwarded-Host", "evil.example")
		a := h.browser().send(req)
		if strings.Contains(a.body, "evil.example") {
			t.Errorf("LCH-R1 %s repeats the host that a request names", page.Path)
		}
		says := metaOf(a)
		if !strings.HasSuffix(says["title"], " — Formward") {
			t.Errorf("LCH-R1 %s has the title %q", page.Path, says["title"])
		}
		if n := len([]rune(says["description"])); n < 40 || n > 160 {
			t.Errorf("LCH-R1 the description of %s has %d letters, want 40 to 160, which is what is shown of one: %q", page.Path, n, says["description"])
		}
		for _, what := range []string{"title", "description"} {
			if other := seen[what+says[what]]; other != "" {
				t.Errorf("LCH-R1 %s and %s have the same %s", page.Path, other, what)
			}
			seen[what+says[what]] = page.Path
		}
		if says["og:title"] == "" || says["og:description"] != says["description"] || says["og:type"] != "website" {
			t.Errorf("LCH-R1 a link to %s is shown with the title %q, the description %q and the type %q", page.Path, says["og:title"], says["og:description"], says["og:type"])
		}
		if whole := site + page.Path; says["canonical"] != whole || says["og:url"] != whole {
			t.Errorf("LCH-R1 %s says that its address is %q and %q, want %q", page.Path, says["canonical"], says["og:url"], whole)
		}
		file, ours := strings.CutPrefix(says["og:image"], site)
		if !ours || !strings.HasPrefix(file, "/static/") {
			t.Errorf("LCH-R1 the picture of a link to %s is %q, want the whole address of a file of ours", page.Path, says["og:image"])
			continue
		}
		// PNG or JPEG, since not every program that shows a link reads another kind.
		is, kind, err := picture.DecodeConfig(strings.NewReader(h.browser().get(file).body))
		if err != nil || is.Width < 1200 || is.Height < 600 {
			t.Errorf("LCH-R1 the picture of a link to %s is a %s of %d by %d (%v), want 1200 by 600 or more", page.Path, kind, is.Width, is.Height, err)
		}
	}
	// The app and the forms say nothing of the kind.
	for _, path := range []string{"/signup", "/forgot", "/admin/login", "/success", "/nothing", "/f/zz-acme-f/form", "/f/zz-acme-f/thanks"} {
		for name := range metaOf(h.browser().get(path)) {
			if strings.HasPrefix(name, "og:") || name == "canonical" || name == "description" {
				t.Errorf("LCH-R1 %s, which is not of the website, has %q for a shared link", path, name)
			}
		}
	}
}

// mayLookAt says whether robots.txt lets a robot that it does not name look at a path, as RFC 9309 has it read. The lines of
// "User-agent" that stand together name one group, and every group for "*" counts. Of its rules that fit from the start of the
// path, with the query, the longest decides, and "Allow" where two are as long. In a rule "*" is any number of letters, and
// "$" at its end is the end of the path.
func mayLookAt(robots, path string) bool {
	forAll, naming, may, longest := false, false, true, -1
	for line := range strings.Lines(robots) {
		line, _, _ = strings.Cut(line, "#")
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name, value = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)
		switch name {
		case "user-agent":
			forAll = value == "*" || naming && forAll
			naming = true
		case "allow", "disallow":
			naming = false
			if !forAll || value == "" {
				continue
			}
			pattern := strings.ReplaceAll(regexp.QuoteMeta(value), `\*`, `.*`)
			if rest, ends := strings.CutSuffix(pattern, `\$`); ends {
				pattern = rest + `$`
			}
			if !regexp.MustCompile(`^` + pattern).MatchString(path) {
				continue
			}
			if len(value) > longest || len(value) == longest && name == "allow" {
				may, longest = name == "allow", len(value)
			}
		}
	}
	return may
}

// TestRobotsTxtIsReadAsRobotsReadIt holds the reader above to the examples of RFC 9309 (2.2.1 to 2.2.3 and 5) and to those that
// Google gives for the rules of the same length and of "*" and "$" (its "robots.txt specification").
func TestRobotsTxtIsReadAsRobotsReadIt(t *testing.T) { // LCH-R1
	t.Parallel()
	const all = "User-agent: *\n"
	for _, tc := range []struct {
		robots     string
		may, mayNo []string
	}{
		{"User-agent: x\nDisallow: /all\n\n" + all + "Disallow: / # all\nAllow: /$\nAllow: /open\nDisallow: /open/*/not\n",
			[]string{"/", "/open", "/open/x", "/opens"}, []string{"/?a", "/x", "/all", "/open/x/not", "/open/x/y/not/z"}},
		// 5.1 and 2.2.1: a group with several names, and one without a rule.
		{"User-Agent: *\nDisallow: *.gif$\nDisallow: /example/\nAllow: /publications/\n\nUser-Agent: foobot\nDisallow:/\nAllow:/example/page.html\n",
			[]string{"/", "/publications/x", "/a.gif?b", "/example"}, []string{"/a.gif", "/example/page.html", "/b/c.gif"}},
		{"User-agent: *\nUser-agent: x\nDisallow: /a\nUser-agent: y\nDisallow: /b\nuser-AGENT: *\ndisallow: /c", []string{"/", "/b"}, []string{"/a", "/c"}},
		{all + "Disallow:\n", []string{"/", "/a"}, nil},
		{"Disallow: /\nUser-agent: x\nDisallow: /", []string{"/", "/a"}, nil},
		// 5.2: the longest, wherever it stands.
		{all + "Allow: /example/page/\nDisallow: /example/page/disallowed.gif", []string{"/example/page/", "/example/page/a.gif"}, []string{"/example/page/disallowed.gif"}},
		{all + "Disallow: /example/page/disallowed.gif\nAllow: /example/page/", []string{"/example/page/a.gif"}, []string{"/example/page/disallowed.gif"}},
		// 2.2.3: the signs.
		{all + "Disallow: /\nAllow: /this/path/exactly$", []string{"/this/path/exactly"}, []string{"/this/path/exactly/", "/this/path/exactly?a", "/this/path"}},
		{all + "Disallow: /\nAllow: /this/*/exactly", []string{"/this/path/exactly", "/this/a/b/exactly/c", "/this//exactly"}, []string{"/this/exactly", "/x/this/a/exactly"}},
		// Google's: the length, "Allow" where two are as long, and "$".
		{all + "allow: /p\ndisallow: /", []string{"/page"}, []string{"/a"}},
		{all + "disallow: /folder\nallow: /folder", []string{"/folder/page"}, nil},
		{all + "allow: /page\ndisallow: /*.htm", nil, []string{"/page.htm"}},
		{all + "allow: /page\ndisallow: /*.ph", []string{"/page.php5"}, []string{"/a.php"}},
		{all + "allow: /$\ndisallow: /", []string{"/"}, []string{"/page.htm"}},
		{all + "disallow: /*.php$", []string{"/filename.php?parameters", "/filename.php/", "/filename.php5", "/windows.PHP"}, []string{"/filename.php", "/folder/filename.php"}},
		// A sign that means something in an expression means nothing here.
		{all + "Disallow: /\nAllow: /a?\nAllow: /b.c$\nAllow: /d$e", []string{"/a?x=1", "/b.c", "/d$e"}, []string{"/a", "/", "/bxc", "/d"}},
	} {
		for _, path := range tc.may {
			if !mayLookAt(tc.robots, path) {
				t.Errorf("a robot may not look at %s, want that it may, with\n%s", path, tc.robots)
			}
		}
		for _, path := range tc.mayNo {
			if mayLookAt(tc.robots, path) {
				t.Errorf("a robot may look at %s, want that it may not, with\n%s", path, tc.robots)
			}
		}
	}
}

// shared are the ways in which a link to an address is written that somebody shares: as it is, and with what an
// advertisement, a newsletter or a social network adds to it.
func sharedAs(path string) []string {
	return []string{path, path + "?utm_source=x", path + "?fbclid=y&utm_medium=a%2Fb", path + "?"}
}

// TestRobotsFindTheWebsiteAlone: every address that the front door has, asked of its own table, is the website's or closed.
// Open beside it are the ready-made form and its script, and what they load: they are a part of the pages of customers, which
// are judged without them otherwise, and a robot has to come to the form to read that it is not to be listed
// (TestAReadyMadeFormOfTheServiceIsNotListed).
func TestRobotsFindTheWebsiteAlone(t *testing.T) { // LCH-R1
	t.Parallel()
	h := theService(t, withApps)
	a := must(t, h.browser().get("/robots.txt"), http.StatusOK)
	if kind := a.header.Get("Content-Type"); !strings.HasPrefix(kind, "text/plain") {
		t.Errorf("LCH-R1 robots.txt is %q, want text/plain", kind)
	}
	if !regexp.MustCompile(`(?m)^Sitemap: ` + regexp.QuoteMeta(site) + `/sitemap\.xml$`).MatchString(a.body) {
		t.Errorf("LCH-R1 robots.txt does not say where the sitemap is: %q", a.body)
	}
	// A robot that is named goes by its own rules alone, which are read by nothing here.
	if named := regexp.MustCompile(`(?im)^\s*user-agent\s*:.*$`).FindAllString(a.body, -1); len(named) != 1 {
		t.Errorf("LCH-R1 robots.txt has the groups %q, want one for every robot", named)
	}
	may := func(path, why string) {
		if !mayLookAt(a.body, path) {
			t.Errorf("LCH-R1 no robot may look at %s, %s", path, why)
		}
	}
	const script, form = "/embed.js", "/f/{formID}/form"
	open := append(pathsOfTheWebsite(), "/robots.txt", "/sitemap.xml", "/static/*", script, form)
	may("/sitemap.xml", "which robots.txt names")
	for _, path := range pathsOfTheWebsite() {
		for _, one := range sharedAs(path) {
			may(one, "which is a page of the website")
		}
		page := h.browser().get(path)
		// Without its sheets and pictures a page is judged as one that is broken.
		for _, file := range append(loadedBy(page), strings.TrimPrefix(metaOf(page)["og:image"], site)) {
			may(file, "which "+path+" is made with")
		}
	}
	must(t, h.browser().get(script), http.StatusOK)
	may(script, "which the pages of customers load")
	for _, path := range []string{"/f/zz-acme-f/form", "/f/A1b2_-c3/form"} {
		may(path, "which the pages of customers load")
	}
	files := loadedBy(must(t, h.browser().get("/f/zz-acme-f/form"), http.StatusOK))
	if len(files) < 3 {
		t.Errorf("the ready-made form loads only %q, so this looks at the wrong page", files)
	}
	for _, file := range files {
		may(file, "which the ready-made form is made with")
	}

	closed := []string{"/o/" + h.acme + "/admin/forms", "/f/zz-acme-f", "/f/zz-acme-f/thanks", "/w/zz-acme-w", "/w/zz-acme-w/form", "/admin", "/admin/forms/zz-acme-f/form"}
	if err := chi.Walk(h.Handler.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if method == http.MethodGet && !slices.Contains(open, route) {
			closed = append(closed, inBraces.ReplaceAllString(strings.TrimSuffix(route, "*"), "zz"))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(closed) < 60 {
		t.Errorf("the front door has %d other addresses, so this reads the wrong table", len(closed))
	}
	for _, path := range closed {
		for _, one := range append(sharedAs(path), sharedAs(strings.TrimSuffix(path, "/")+"/")...) {
			if mayLookAt(a.body, one) {
				t.Errorf("LCH-R1 a robot may look at %s, which is not of the website", one)
			}
		}
	}
	// What is closed is named by no more than where it begins: robots.txt is read by everybody.
	if strings.Contains(a.body, "zz-") || strings.Contains(a.body, h.acme) {
		t.Errorf("LCH-R1 robots.txt names what belongs to an organization: %q", a.body)
	}
}

// ---- the ready-made form, which is not to be found by itself ----

// notToBeListed is the header that keeps an answer out of what a search shows.
const notToBeListed = "X-Robots-Tag"

// TestAReadyMadeFormOfTheServiceIsNotListed: whether it is shown, closed, can't be shown, or is asked for too often. A robot
// comes to it from the pages of customers (robots.txt), so that the answer has to say it, and also where it is only asked about.
func TestAReadyMadeFormOfTheServiceIsNotListed(t *testing.T) { // LCH-R1
	t.Parallel()
	notListed := func(where string, a answer, status int) {
		t.Helper()
		if a.status != status {
			t.Errorf("%s: %d, want %d, so this looks at another state", where, a.status, status)
		}
		if got := a.header.Values(notToBeListed); !slices.Equal(got, []string{"noindex"}) {
			t.Errorf("LCH-R1 %s: %s is %q, want noindex", where, notToBeListed, got)
		}
	}
	h := theService(t, nil)
	h.addsForm(h.box, store.Form{ID: "zz-shown", Name: "Shown"})
	h.addsForm(h.box, store.Form{ID: "zz-gone", Name: "Gone"})
	h.in(h.box, func(s *store.Store) {
		if err := s.DeleteForm("zz-gone"); err != nil {
			t.Fatal(err)
		}
	})
	for id, status := range map[string]int{
		"zz-shown": http.StatusOK, "zz-gone": http.StatusNotFound, "zz-acme-w": http.StatusNotFound, // the last is a waitlist
		"never": http.StatusNotFound, "%22%3E%3Cb%3E": http.StatusNotFound, strings.Repeat("a", 3000): http.StatusNotFound,
	} {
		for _, method := range []string{"GET", "HEAD"} {
			for _, query := range []string{"", "?utm_source=x"} {
				notListed(method+" "+id[:min(len(id), 20)]+query, h.browser().send(asBrowser(method, "/f/"+id+"/form"+query)), status)
			}
		}
	}
	var a answer
	broken := 0
	dbfail.Watch(t, h.main.DB()).Each(t, func() { a = h.browser().get("/f/zz-shown/form") }, func(refused string) {
		if a.status != http.StatusOK {
			broken++
			// At the front door 503, where whose the form is can't be read, and past it 500.
			if a.status != http.StatusServiceUnavailable && a.status != http.StatusInternalServerError {
				t.Errorf("a query is refused: %s: %d, want that it can't be shown", refused, a.status)
			}
			notListed("a query is refused: "+refused, a, a.status)
		}
	})
	if broken == 0 {
		t.Error("whichever query is refused, the form is shown, so this tests nothing")
	}
	v := h.browser()
	for looks := 0; a.status != http.StatusTooManyRequests; looks++ {
		if looks == 5000 {
			t.Fatal("looking 5000 times comes to no limit")
		}
		a = v.get("/f/zz-shown/form")
	}
	notListed("asked for too often", a, http.StatusTooManyRequests)
}

// TestAnInstallsReadyMadeFormIsAnsweredAsBefore: whether a form is to be listed is for whoever runs the install to say, and
// their proxy may say it already. The headers are those of version 4 of it, before the service had a website.
func TestAnInstallsReadyMadeFormIsAnsweredAsBefore(t *testing.T) { // LCH-R16
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	asBefore := func(where string, a answer, status int) {
		t.Helper()
		if a.status != status {
			t.Errorf("%s: %d, want %d, so this looks at another state", where, a.status, status)
		}
		want := []string{"Cache-Control", "Content-Security-Policy", "Content-Type", "Referrer-Policy", "X-Content-Type-Options"}
		if got := slices.Sorted(maps.Keys(a.header)); !slices.Equal(got, want) {
			t.Errorf("LCH-R16 %s has the headers %q, want those it always had, %q", where, got, want)
		}
		if strings.Contains(strings.ToLower(a.body), "noindex") {
			t.Errorf("LCH-R16 %s asks not to be listed", where)
		}
	}
	for _, method := range []string{"GET", "HEAD"} {
		asBefore(method+" the form", newVisitor(t, r).send(asBrowser(method, "/f/f1/form")), http.StatusOK)
		asBefore(method+" one that never was", newVisitor(t, r).send(asBrowser(method, "/f/never/form")), http.StatusNotFound)
	}
	v := newVisitor(t, r)
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/f/f1/form") }, func(where string, a answer) {
		if a.status != http.StatusOK {
			asBefore(where, a, http.StatusInternalServerError)
		}
	})
	var a answer
	for looks := 0; a.status != http.StatusTooManyRequests; looks++ {
		if looks == 5000 {
			t.Fatal("looking 5000 times comes to no limit")
		}
		a = v.get("/f/f1/form")
	}
	asBefore("asked for too often", a, http.StatusTooManyRequests)
}

func TestTheSitemapHasThePagesOfTheWebsiteAlone(t *testing.T) { // LCH-R1
	t.Parallel()
	a := must(t, theService(t, nil).browser().get("/sitemap.xml"), http.StatusOK)
	if kind := a.header.Get("Content-Type"); !strings.HasPrefix(kind, "application/xml") && !strings.HasPrefix(kind, "text/xml") {
		t.Errorf("LCH-R1 the sitemap is %q, want XML", kind)
	}
	var is struct {
		XMLName xml.Name `xml:"http://www.sitemaps.org/schemas/sitemap/0.9 urlset"`
		URLs    []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.NewDecoder(bytes.NewReader([]byte(a.body))).Decode(&is); err != nil {
		t.Fatalf("LCH-R1 the sitemap can't be read: %v: %.300q", err, a.body)
	}
	var got, want []string
	for _, one := range is.URLs {
		got = append(got, one.Loc)
	}
	for _, path := range pathsOfTheWebsite() {
		want = append(want, site+path)
	}
	if !slices.Equal(got, want) {
		t.Errorf("LCH-R1 the sitemap has %q, want %q", got, want)
	}
}

// ---- an install ----

// TestAnInstallHasNoWebsite: whichever way its addresses are written, they are answered as what never was, and "/" leads to
// the app as it always did.
func TestAnInstallHasNoWebsite(t *testing.T) { // LCH-R16, E2
	t.Parallel()
	install, _ := testRouter(t)
	for who, v := range map[string]*visitor{"nobody": newVisitor(t, install), "the owner": admin(t, install)} {
		for _, path := range []string{"/", "/?utm_source=a"} {
			if a := v.get(path); a.status != http.StatusFound || a.to != "/admin" || len(a.cookies) != 0 {
				t.Errorf("E2 %s gets %d to %q at %s of an install, want 302 to /admin as today", who, a.status, a.to, path)
			}
		}
		addresses := []string{"/robots.txt", "/sitemap.xml"}
		for path := range notThereYet {
			addresses = append(addresses, path)
		}
		for _, path := range pathsOfTheWebsite() {
			if path != "/" {
				addresses = append(addresses, path)
			}
		}
		if len(addresses) < 8 {
			t.Fatalf("only %q are looked at", addresses)
		}
		for _, method := range []string{"GET", "HEAD", "POST"} {
			never := v.send(asBrowser(method, "/nothing"))
			if never.status != http.StatusNotFound {
				t.Fatalf("what never was answers %d", never.status)
			}
			for _, path := range addresses {
				for _, written := range []string{path, path + "/", "/" + path, strings.ToUpper(path), strings.ToUpper(path) + "/", strings.ToUpper(path[:2]) + path[2:], path + "?a=1", path + "/index.html"} {
					if is := sameAnswer(v.send(asBrowser(method, written)), never); is != "" {
						t.Errorf("LCH-R16 %s: %s %s is answered otherwise than what never was: %s", who, method, written, is)
					}
				}
			}
		}
	}
}

// TestAnInstallHasNoFileOfTheWebsite: neither its sheet nor its pictures, though they are in the program.
func TestAnInstallHasNoFileOfTheWebsite(t *testing.T) { // LCH-R16, E2
	t.Parallel()
	h := theService(t, nil)
	install, _ := testRouter(t)
	v := newVisitor(t, install)
	ofAnInstall := loadedBy(must(t, v.get("/admin/login"), http.StatusOK))
	var files []string
	for _, page := range website.Pages {
		a := h.browser().get(page.Path)
		files = append(files, loadedBy(a)...)
		files = append(files, strings.TrimPrefix(metaOf(a)["og:image"], site))
	}
	files = slices.DeleteFunc(files, func(file string) bool { return file == "" || slices.Contains(ofAnInstall, file) })
	if len(files) < 6 { // the sheet, and a light and a dark one of each picture
		t.Errorf("LCH-R16 only %q are files of the website alone, so this looks past them", files)
	}
	for _, file := range files {
		if is := sameAnswer(v.get(file), v.get("/static/nothing.css")); is != "" {
			t.Errorf("LCH-R16 an install answers %s otherwise than a file that is not there: %s", file, is)
		}
		if folder := file[:strings.LastIndex(file, "/")+1]; folder != "/static/" {
			if is := sameAnswer(v.get(folder), v.get("/static/nothing/")); is != "" {
				t.Errorf("LCH-R16 an install answers the folder %s otherwise than one that is not there: %s", folder, is)
			}
		}
	}
}

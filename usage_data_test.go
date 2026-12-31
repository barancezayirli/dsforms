package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/weekly"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The page on which the owner of an install turns its usage data on and off (T70 of phase 6; LCH-R8, LCH-R16, LCH-AC8, E18). What
// is sent, and when, is tested in internal/weekly, what is kept in internal/store, and what the hosted service takes in
// hosted_weekly_test.go. What is expected comes from the pictures settings.analytics.on and .off, and from E18. The pictures
// have no word for "nothing was sent yet" and "the last one didn't arrive": those two are the test author's.

const (
	theUsageData  = "/admin/settings/usage"
	nothingYet    = "Nothing has been sent yet. The first one goes out within a day."
	didNotGo      = "The last one couldn’t be sent. It is tried again within a day."
	drawnReport   = "{\n  \"version\": \"4.0.0\",\n  \"forms\": 4,\n  \"messages\": 214,\n  \"features\": [\"waitlists\", \"agents\"]\n}"
	drawnLastSent = "last sent, December 15"
)

// whatIsSent are the words of the page however the switch stands.
var whatIsSent = []string{"Settings", "Usage data", "Send usage data", "Off unless you turn it on. It helps us see what people use.",
	"What is sent, once a week", "The version of Formward", "How many forms and messages there are", "Which features are on",
	"Never sent", "What is in a message", "Names, email and IP addresses", "The address of your server"}

// telling is an install whose owner looks at that page.
type telling struct {
	*visitor
	s *store.Store
}

func newTelling(t *testing.T) *telling {
	t.Helper()
	r, s := testRouter(t)
	return &telling{admin(t, r), s}
}

// tellingAt is one with the data at path.
func tellingAt(t *testing.T, path string) *telling {
	t.Helper()
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path}})
	return &telling{as(t, r, s, "admin"), s}
}

func (v *telling) page() answer {
	v.t.Helper()
	return must(v.t, v.get(theUsageData), http.StatusOK)
}

func (v *telling) theSwitch() aSwitch {
	v.t.Helper()
	return oneSwitch(v.t, "settings.analytics", v.page(), regexp.MustCompile(`^Send usage data$`))
}

// turns has the switch stand so, as a person does it.
func (v *telling) turns(on bool) {
	v.t.Helper()
	if s := v.theSwitch(); s.on != on {
		if a := v.lands(v.pressesSwitch(s)); a.status != http.StatusOK || a.path != theUsageData {
			v.t.Fatalf("E18 the switch leads to %s, which answers %d", a.path, a.status)
		}
	}
	v.stands("after a press", on)
}

// stands fails unless the page and the data say so.
func (v *telling) stands(when string, on bool) weekly.State {
	v.t.Helper()
	is, err := v.s.UsageData()
	if err != nil {
		v.t.Fatal(err)
	}
	if shown := v.theSwitch().on; is.On != on || shown != on {
		v.t.Errorf("E18 %s it is on: %v, and the page says %v, want %v", when, is.On, shown, on)
	}
	return is
}

// sent has one go on its way, and arrive or not, as internal/weekly does it.
func (v *telling) sent(at time.Time, body string) {
	v.t.Helper()
	mine, err := v.s.TakeWeekly(at)
	if err == nil && body != "" {
		err = v.s.KeepWeekly(body, at)
	} else if err == nil {
		err = v.s.FailWeekly()
	}
	if err != nil || !mine {
		v.t.Fatalf("one on %v: its turn %v, %v", at, mine, err)
	}
}

var (
	inABox = regexp.MustCompile(`(?s)<pre[^>]*>(.*?)</pre>`)
	aTag   = regexp.MustCompile(`<[^>]*>`)
)

// shownReport is what stands in the box of the page, to the byte, "" for no box.
func shownReport(t *testing.T, page answer) string {
	t.Helper()
	found := inABox.FindAllStringSubmatch(mainOf(page).body, -1)
	if len(found) > 1 {
		t.Fatalf("settings.analytics the page has %d boxes", len(found))
	}
	if len(found) == 0 {
		return ""
	}
	return html.UnescapeString(aTag.ReplaceAllString(found[0][1], ""))
}

// ---- how it looks ----

// TestThePageOfTheUsageDataSaysHowItStands: off, on with nothing sent yet, on with the last report as it went out, and on where
// the last one didn't arrive, before which one may have. It never says that something was sent that wasn't.
func TestThePageOfTheUsageDataSaysHowItStands(t *testing.T) { // LCH-R8, LCH-AC8, settings.analytics.on, .off
	t.Parallel()
	at := time.Date(2026, time.December, 15, 23, 59, 59, 0, time.UTC)
	for what, tt := range map[string]struct {
		does   func(v *telling)
		on     bool
		says   []string
		report string
	}{
		"off": {func(*telling) {}, false, nil, ""},
		"on":  {func(v *telling) { v.turns(true) }, true, []string{nothingYet}, ""},
		"on, and one was sent": {func(v *telling) {
			v.turns(true)
			v.sent(at, drawnReport)
		}, true, []string{drawnLastSent}, drawnReport},
		"on, and the first didn't arrive": {func(v *telling) {
			v.turns(true)
			v.sent(at, "")
		}, true, []string{didNotGo}, ""},
		"on, and the second didn't arrive": {func(v *telling) {
			v.turns(true)
			v.sent(at, drawnReport)
			v.sent(at.AddDate(0, 0, 8), "")
		}, true, []string{drawnLastSent, didNotGo}, drawnReport},
		"on, with one that the program was ended at": {func(v *telling) {
			v.turns(true)
			if mine, err := v.s.TakeWeekly(at); err != nil || !mine {
				v.t.Fatal(mine, err)
			}
		}, true, []string{nothingYet}, ""},
		// The picture of off has nothing of the last one.
		"off, and one was sent": {func(v *telling) {
			v.turns(true)
			v.sent(at, drawnReport)
			v.turns(false)
		}, false, nil, ""},
		"off, and one didn't arrive": {func(v *telling) {
			v.turns(true)
			v.sent(at, "")
			v.turns(false)
		}, false, nil, ""},
		"off and on again": {func(v *telling) {
			v.turns(true)
			v.sent(at, drawnReport)
			v.turns(false)
			v.turns(true)
		}, true, []string{nothingYet}, ""},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			v := newTelling(t)
			tt.does(v)
			v.stands(what, tt.on)
			page := v.page()
			main := plainly(mainOf(page))
			main.saysAll(t, "settings.analytics", whatIsSent...)
			main.saysAll(t, "settings.analytics "+what, tt.says...)
			for _, one := range []string{nothingYet, didNotGo, drawnLastSent} {
				if !slices.Contains(tt.says, one) {
					main.saysNone(t, "settings.analytics "+what, one)
				}
			}
			if tt.report == "" {
				main.saysNone(t, "LCH-AC8 "+what, "last sent", "\"version\"")
			}
			if got := shownReport(t, page); got != tt.report {
				t.Errorf("LCH-AC8 %s: the page shows\n%s\nwant what went out\n%s", what, got, tt.report)
			}
			if tabs := tabsOf(t, page); !slices.Equal(tabs, []string{"Branding", "Usage data"}) {
				t.Errorf("settings.analytics the tabs are %q", tabs)
			}
			if tabs := tabsOf(t, must(t, v.get(theBranding), http.StatusOK)); !slices.Equal(tabs, []string{"Branding", "Usage data"}) {
				t.Errorf("settings.analytics the tabs of the branding are %q", tabs)
			}
			if links := hrefs(must(t, v.get(theBranding), http.StatusOK), "Usage data"); !slices.Equal(links, []string{theUsageData}) {
				t.Errorf("settings.analytics the tab leads to %q", links)
			}
		})
	}
}

// ---- who may, and what a press does ----

// TestUsageDataIsOffOnEveryInstallThatNobodyTurnedItOnFor: a new one, one that was updated, and one that a copy was put back to,
// whatever that copy says. Turned on it stays on over a restart.
func TestUsageDataIsOffOnEveryInstallThatNobodyTurnedItOnFor(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	for from, version := range map[string]string{"a new one": "", "one of v1.1.0": "v1.1.0", "one of v1.3.0": "v1.3.0"} {
		t.Run(from, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "own.db")
			if version != "" {
				readOld(t, version).copyTo(t, version+".db", path)
			}
			tellingAt(t, path).stands("started for the first time", false)
			v := tellingAt(t, path)
			v.stands("started again", false)
			v.turns(true)
			tellingAt(t, path).stands("turned on and started again", true)
			v.turns(false)
			tellingAt(t, path).stands("turned off and started again", false)
		})
	}
	t.Run("a copy that is put back", func(t *testing.T) {
		t.Parallel()
		from := newTelling(t)
		aForm(t, from.s, "f1", "Of the copy")
		from.turns(true)
		from.sent(time.Now().Add(-time.Hour), drawnReport)
		copied := must(t, from.get("/admin/backups/export"), http.StatusOK)

		to := newTelling(t)
		to.turns(true)
		kind, body := uploadOf(t, []byte(copied.body))
		if a := to.saves(putBackAt, kind, body); a.status != http.StatusFound || !strings.Contains(a.to, "/admin/login") {
			t.Fatalf("E18 the copy is not put back: %d to %q", a.status, a.to)
		}
		if _, err := to.s.GetForm("f1"); err != nil {
			t.Fatalf("the copy was not put back, so this tests nothing: %v", err)
		}
		back := &telling{as(t, to.r, to.s, "admin"), to.s}
		if is := back.stands("after a copy was put back that had it on", false); is != (weekly.State{}) {
			t.Errorf("E18 of the copy there stands %+v", is)
		}
	})
}

// TestAPressSaysHowTheUsageDataShallStand: an older page or a second tab turns nothing round, and turning on what is on
// takes nothing away of what was sent.
func TestAPressSaysHowTheUsageDataShallStand(t *testing.T) { // LCH-R8, LCH-AC8
	t.Parallel()
	v := newTelling(t)
	toOn := v.theSwitch()
	v.turns(true)
	v.sent(time.Now().Add(-time.Hour), drawnReport)
	toOff := v.theSwitch()
	v.pressesSwitch(toOn) // the other tab
	if is := v.stands("after a second press on on", true); is.Sent != drawnReport {
		t.Errorf("LCH-AC8 a second press on on took away what was sent: %+v", is)
	}
	v.pressesSwitch(toOff)
	v.pressesSwitch(toOff)
	v.stands("after two presses on off", false)
	for _, on := range []bool{true, false} {
		var both sync.WaitGroup
		for range 4 {
			one := as(t, v.r, v.s, "admin")
			both.Go(func() {
				if a := one.post(theUsageData, map[bool]aSwitch{true: toOn, false: toOff}[on].form.values); a.status != http.StatusSeeOther {
					t.Errorf("LCH-R8 one of four at once is answered %d", a.status)
				}
			})
		}
		both.Wait()
		v.stands("after four presses at once", on)
	}
}

// TestNothingElseTurnsUsageDataOn: no press that says neither, no link, no other site, and nobody who isn't an owner of the
// install or isn't signed in, who don't see how it stands either.
func TestNothingElseTurnsUsageDataOn(t *testing.T) { // LCH-R8, LCH-R16, E18
	t.Parallel()
	v := newTelling(t)
	press := v.theSwitch().form.values
	if len(press) == 0 {
		t.Fatal("a press sends nothing, so this tests nothing")
	}
	with := func(value string) url.Values {
		out := url.Values{}
		for name := range press {
			out.Set(name, value)
		}
		return out
	}
	for what, form := range map[string]url.Values{"nothing": {}, "an empty value": with(""), "zz": with("zz"), "ON": with("ON"), "a long one": with(strings.Repeat("on", 5000)), "code": with(`<script>alert(1)</script>`)} {
		if a := v.post(theUsageData, form); a.status < 400 || a.status > 499 {
			t.Errorf("LCH-R8 a press that says %s is answered %d, to %q, want a refusal", what, a.status, a.to)
		}
		v.stands("after a press that says "+what, false)
	}
	v.get(theUsageData + "?" + press.Encode())
	v.stands("after a link that says on", false)

	member, _ := testRouterWith(t, func(d *serverDeps) { d.store, d.everyone = v.s, roles.As(roles.Member) })
	manager, _ := testRouterWith(t, func(d *serverDeps) { d.store, d.everyone = v.s, roles.As(roles.Admin) })
	for who, one := range map[string]*visitor{"a member": as(t, member, v.s, "admin"), "an admin who is no owner": as(t, manager, v.s, "admin")} {
		if a := one.get(theUsageData); a.status != http.StatusForbidden || strings.Contains(a.words, "Send usage data") {
			t.Errorf("LCH-R8 %s is shown the page, %d: %.200s", who, a.status, a.words)
		}
		one.post(theUsageData, press) // which leads back to where they were
		v.stands("after a press of "+who, false)
	}
	// A page of another site is as whoever is not signed in: the cookie of an install doesn't come from there (SameSite=Lax).
	stranger := newVisitor(t, v.r)
	for _, a := range []answer{stranger.get(theUsageData), stranger.post(theUsageData, press)} {
		if !strings.HasPrefix(a.to, "/admin/login") {
			t.Errorf("LCH-R8 somebody who is not signed in is answered %d, to %q", a.status, a.to)
		}
	}
	v.stands("after all of them", false)
	if a := v.lands(v.post(theUsageData, press)); a.status != http.StatusOK {
		t.Errorf("the press itself is answered %d, so this tests nothing", a.status)
	}
	v.stands("after the press itself", true)
}

// TestAPressThatCanNotBeKeptSaysSo.
func TestAPressThatCanNotBeKeptSaysSo(t *testing.T) { // LCH-R8
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	commits := dbfail.CommitsOf(t, path) // of what is opened from now on
	v := tellingAt(t, path)
	press := v.theSwitch()
	for _, on := range []bool{false, true} {
		commits.Refuse(func() bool { return true })
		if a := v.pressesSwitch(press); a.status != http.StatusInternalServerError {
			t.Errorf("LCH-R8 a press that can't be kept is answered %d, to %q", a.status, a.to)
		}
		commits.Refuse(func() bool { return false })
		v.stands("after a press that couldn't be kept", on)
		v.turns(true)
		press = v.theSwitch()
	}
}

// ---- nothing but that page turns it on ----

// aUseOf finds a use of what has this name, of a package or of a value.
func aUseOf(name string) astcheck.Detector {
	return astcheck.Detector{
		Name: "a use of " + name,
		Match: anyNode(func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				return n.Sel.Name == name
			case *ast.CallExpr:
				id, ok := n.Fun.(*ast.Ident)
				return ok && id.Name == name
			}
			return false
		}),
		Positive: map[string]string{"a call": inside("s." + name + "(true)"), "as a value": "package p\nvar a = s." + name, "of its own package": inside(name + "(s)")},
		Negative: map[string]string{"another": inside("s." + name + "Not(true)"), "in words": "package p\n// " + name, "what it is": "package p\nfunc " + name + "() {}"},
	}
}

// TestOnlyThePageTurnsUsageDataOn: no command, no setting and no tool of an agent. And only the start of an install has it sent:
// the hosted service sends none.
func TestOnlyThePageTurnsUsageDataOn(t *testing.T) { // LCH-R8, LCH-R16, E18
	t.Parallel()
	if in := whereFound(t, aUseOf("SendUsageData")); len(in) != 1 || !strings.HasPrefix(in[0], "internal/handler/") {
		t.Errorf("LCH-R16 it is turned on and off in %q, want the handler of its page alone", in)
	}
	if in := whereFound(t, aUseOf("sendsUsageData")); !slices.Equal(in, []string{"main.go"}) {
		t.Errorf("LCH-R16 the sending is begun in %q, want main.go alone, which begins an install", in)
	}
	senders := aUseOf("New")
	senders.Name = "a weekly.New"
	senders.Match = anyNode(func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "New" {
			return false
		}
		of, ok := sel.X.(*ast.Ident)
		return ok && of.Name == "weekly"
	})
	senders.Positive = map[string]string{"a call": inside("weekly.New(o)")}
	senders.Negative = map[string]string{"another": inside("store.New(path)")}
	if in := whereFound(t, senders); !slices.Equal(in, []string{"install_usage.go"}) {
		t.Errorf("LCH-R16 a sender is made in %q, want install_usage.go alone", in)
	}
	names := astcheck.Detector{
		Name: "the name of the setting",
		Match: anyNode(func(n ast.Node) bool {
			said, ok := writtenOut(n)
			return ok && strings.Contains(strings.ToLower(said), "usage_data") && !strings.Contains(said, ".html")
		}),
		Positive: map[string]string{"a name": "package p\nconst a = \"usage_data\"", "of the environment": inside("os.Getenv(\"USAGE_DATA\")")},
		Negative: map[string]string{"a template": "package p\nvar a = \"usage_data.html\"", "a word": "package p\nvar a = \"usage data\""},
	}
	if in := whereFound(t, names); !slices.Equal(in, []string{"internal/store/usage_data.go"}) {
		t.Errorf("LCH-R16 the setting is named in %q, want internal/store/usage_data.go alone", in)
	}
}

// ---- the program ----

// TestTheSettingsOfAnInstallAreInItsReport: what they turn on, and nothing of what they say.
func TestTheSettingsOfAnInstallAreInItsReport(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	mail := config.Config{SMTPHost: "zz-mail.example", SMTPFrom: "zz@people.example"}
	digest, agents := mail, config.Config{MCPEnabled: true}
	digest.DigestTo = "zz@people.example"
	all := digest
	all.MCPEnabled = true
	for what, tt := range map[string]struct {
		cfg  config.Config
		want []weekly.Feature
	}{
		"none":                   {config.Config{}, nil},
		"a mail server":          {mail, []weekly.Feature{weekly.Email}},
		"one without a sender":   {config.Config{SMTPHost: "zz-mail.example"}, nil},
		"a digest":               {digest, []weekly.Feature{weekly.Email, weekly.Digest}},
		"a digest and no server": {config.Config{DigestTo: "zz@people.example"}, nil},
		"agents":                 {agents, []weekly.Feature{weekly.Agents}},
		"all":                    {all, []weekly.Feature{weekly.Email, weekly.Digest, weekly.Agents}},
	} {
		got := usageFeatures(tt.cfg)
		slices.Sort(got)
		slices.Sort(tt.want)
		if !slices.Equal(got, tt.want) {
			t.Errorf("LCH-R8 with %s in the settings there are %q, want %q", what, got, tt.want)
		}
	}
}

// TestTheProgramSendsWhatItsPageShows, the whole of it, with the hosted service of a test: nothing until its owner turned it on, then
// one report, which isn't sent again at the next start, and none after it was turned off. That a start sent none is
// shown by the next one that is there: they come in their order.
func TestTheProgramSendsWhatItsPageShows(t *testing.T) { // LCH-AC8, LCH-R8, LCH-R16, E18
	t.Parallel()
	var mu sync.Mutex
	var came []string
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body bytes.Buffer
		_, _ = body.ReadFrom(r.Body)
		mu.Lock()
		defer mu.Unlock()
		came = append(came, body.String())
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(service.Close)
	got := func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(came) }

	tells := &build{name: "an-install-that-tells", callsHere: true, set: map[string]string{"usageDataAt": service.URL + weekly.Path}}
	p := installed(t, tells)
	p.sql(t, "INSERT INTO sessions (token_hash, user_id, expires_at) SELECT '"+fmt.Sprintf("%x", sha256.Sum256([]byte("open")))+"', id, datetime('now', '+200 days') FROM users WHERE username = 'ada'")
	runs := func(does func(owner *visitor)) { // it is asked to end, as at an update
		t.Helper()
		site := p.start(t)
		does(signedInAt(t, strings.TrimPrefix(site, "http://")))
		p.stops(t, site, syscall.SIGTERM)
		p.ends(t)
	}
	press := func(v *visitor, on bool) {
		t.Helper()
		page := must(t, v.get(theUsageData), http.StatusOK)
		s := oneSwitch(t, "LCH-AC8", page, regexp.MustCompile(`^Send usage data$`))
		if s.on == on {
			t.Fatalf("LCH-AC8 it is on already: %v", on)
		}
		if a := v.pressesSwitch(s); a.status != http.StatusSeeOther {
			t.Fatalf("LCH-AC8 the press is answered %d", a.status)
		}
	}
	runs(func(v *visitor) { press(v, true) })
	runs(func(v *visitor) {
		var page answer
		support.Comes(t, "the first report on the page", func() (any, bool) {
			page = v.get(theUsageData)
			return page.words, shownReport(t, page) != ""
		})
		all := got()
		const want = "{\n  \"version\": \"dev\",\n  \"forms\": 1,\n  \"messages\": 1,\n  \"features\": []\n}"
		if len(all) != 1 || all[0] != want || shownReport(t, page) != all[0] {
			t.Errorf("LCH-AC8 there came %q, and the page shows %q, want %q", all, shownReport(t, page), want)
		}
	})
	runs(func(v *visitor) { press(v, false) }) // the start before it sent none
	runs(func(v *visitor) { press(v, true) })  // nor the one with it off
	runs(func(v *visitor) {
		support.Comes(t, "the report after it was turned on again", func() (any, bool) { return got(), len(got()) >= 2 })
		if all := got(); len(all) != 2 {
			t.Errorf("LCH-R16 in five starts there came %d, want one for each time that it was turned on: %q", len(all), all)
		}
	})
}

// TestNoSettingTurnsUsageDataOn: there is none, and the guide says what is sent.
func TestNoSettingTurnsUsageDataOn(t *testing.T) { // LCH-R16, LCH-R8
	t.Parallel()
	doc := contentOf(t, "docs/configuration.md")
	if !strings.Contains(doc, "Usage data") {
		t.Error("LCH-R8 docs/configuration.md says nothing of the usage data")
	}
	for _, file := range []string{"docs/configuration.md", ".env.example", "internal/config/config.go"} {
		if found := regexp.MustCompile(`\b[A-Z]*(USAGE|TELEMETRY|ANALYTICS)[A-Z_]*\s*=`).FindString(contentOf(t, file)); found != "" {
			t.Errorf("LCH-R16 %s has a setting for it: %q", file, found)
		}
	}
}

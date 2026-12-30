package main

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// A line of the log names what was found: an id that comes with a request stands in it once there is
// something of that id, or where it has the form of our ids. The routes and the tools come from the running
// program, how each is called from hosted_apart_test.go, and the names that a request is read for from the
// source.

// nobodys is what is asked for here: nothing has it, an address stands in it, and what follows a line break in
// it begins no line of the log.
const (
	inNoID   = "zz@asked.example"
	noLine   = "zz-begins-no-line"
	nobodys  = inNoID + "\r\n" + noLine + "\n" + noLine
	inJSON   = inNoID + `\r\n` + noLine + `\n` + noLine
	fromPath = "%40" // an "@" may stand as this in an address, and as it is
)

var (
	ofOurForm = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	itsTime   = regexp.MustCompile(`^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d `)
	readsName = regexp.MustCompile(`(?:Get|Has|FormValue)\("([a-z_]+)"\)|(?:orm|sent|Query\(\))\["([a-z_]+)"\]`)
)

// logged is a program of which everything is asked while its log is read.
type logged struct {
	*twins
	routes  []string
	root    string // what stands before /admin
	agent   string // the token of one, "" where none is asked
	said    *ownprocess.Said
	watched []*dbfail.Queries // its databases
	before  []*dbfail.Kept
	under   func()          // waits for what is under way
	met     map[string]bool // each line is told of once
	asked   int
	nth, of int // it has this share of all that is asked, counted from 0, of so many. Of 0 are all
}

// realOnes makes one of everything, each with an id as the program makes them, and gives those by their kinds.
func realOnes(t *testing.T, s *store.Store) map[string]string {
	t.Helper()
	own := map[string]string{"word": "zz-acme"}
	for n, kind := range []string{"form", "form2", "message", "message2", "held", "held2", "held3", "waitlist", "letter", "entry", "run", "gift"} {
		own[kind] = fmt.Sprintf("0a0a0a0a-0a0a-4a0a-8a0a-0000000000%02d", n)
	}
	aForm(t, s, own["form"], "Real")
	aForm(t, s, own["form2"], "Real too")
	own["step"] = ofSteps(t, s, own["form2"], "webhook "+chatAddress, "page /thanks")[0]
	for _, kind := range []string{"message", "message2"} {
		accepted(t, s, own["form"], own[kind], time.Hour, map[string]string{"message": "A question"})
	}
	for _, kind := range []string{"held", "held2", "held3"} {
		held(t, s, own["form"], own[kind], time.Hour, map[string]string{"message": "An offer"})
	}
	hasFailed(t, s, own["message"], own["run"])
	alreadyGives(t, s, own["form2"])
	lostItsEmail(t, s, own["form2"], own["gift"])
	aWaitlist(t, s, own["waitlist"], "Real", 1)
	_, err := s.DB().Exec("UPDATE waitlist_entries SET id = ? WHERE waitlist_id = ?", own["entry"], own["waitlist"])
	if err == nil {
		_, err = s.BroadcastToWaitlist(store.Broadcast{ID: own["letter"], WaitlistID: own["waitlist"], Subject: "We open", Body: "Today."}, nil)
	}
	if err == nil {
		own["leave"], err = s.LeaveKey(own["waitlist"], value(t, s.DB(), "SELECT email FROM waitlist_entries WHERE id = ?", own["entry"]))
	}
	if err != nil {
		t.Fatal(err)
	}
	rule, err := s.AddFilterRule("block", "keyword", "zz-real", "")
	if err != nil {
		t.Fatal(err)
	}
	own["rule"] = rule.ID
	return own
}

// theLogged are the kinds of program there are.
var theLogged = map[string]func(t *testing.T) *logged{
	"the service": func(t *testing.T) *logged {
		w := twoApart(t, false, func(w *twins) {
			w.in(w.acme, func(s *store.Store) {
				maps.Copy(w.ids["own"], realOnes(t, s))
				areTyped(t, s.DB())
				w.ids["own"]["trap"] = value(t, s.DB(), "SELECT trap FROM forms WHERE id = ?", w.ids["own"]["form"])
			})
			areTyped(t, w.main.DB(), "users.username") // which is an email there, and stands in no line
			for kind, of := range map[string]service.AddressOf{"form": service.AForm, "form2": service.AForm, "waitlist": service.AWaitlist} {
				if err := w.main.AddAddress(w.acme, of, w.ids["own"][kind]); err != nil {
					t.Fatal(err)
				}
			}
		})
		one := &logged{twins: w, root: rootOf(w.acme), agent: w.token, under: w.settled, before: []*dbfail.Kept{w.ofOwn, w.ofMain}, routes: w.everyRoute()}
		w.in(w.acme, func(s *store.Store) { one.watched = append(one.watched, dbfail.Watch(t, s.DB())) })
		one.watched = append(one.watched, dbfail.Watch(t, w.main.DB()))
		return one
	},
	"a service that sells": func(t *testing.T) *logged {
		c := aCounter(t, aMarchDay)
		session, err := c.main.CreateSession(c.ada, 24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		one := &logged{twins: &twins{hosted: c.hosted, session: session, ids: map[string]map[string]string{"own": {"any": "zz-none"}}},
			root: rootOf(c.acme), under: c.settled, routes: slices.Sorted(maps.Keys(c.addressesOfPaying()))}
		watch := func(s *store.Store) {
			one.before, one.watched = append(one.before, dbfail.Keep(t, s.DB())), append(one.watched, dbfail.Watch(t, s.DB()))
		}
		c.in(c.acme, watch)
		one.before, one.watched = append(one.before, dbfail.Keep(t, c.main.DB())), append(one.watched, dbfail.Watch(t, c.main.DB()))
		return one
	},
	"an install": func(t *testing.T) *logged { return loggedInstall(t, "") },
}

// loggedInstall is one where whoever is signed in has such a name, or with "" one as they are typed.
func loggedInstall(t *testing.T, name string) *logged {
	t.Helper()
	v, r, s, token := installOf(t, roles.Everything())
	own := realOnes(t, s)
	for kind, query := range map[string]string{"person": "SELECT id FROM users WHERE username = 'admin'", "token": "SELECT min(id) FROM api_tokens",
		"theirtoken": "SELECT max(id) FROM api_tokens", "app": "SELECT min(id) FROM oauth_grants"} {
		own[kind] = value(t, s.DB(), query)
	}
	own["organization"], own["any"] = "zz-none", "zz-none"
	who := value(t, s.DB(), "SELECT id FROM users WHERE username = 'jonas'")
	areTyped(t, s.DB())
	own["trap"] = value(t, s.DB(), "SELECT trap FROM forms WHERE id = ?", own["form"])
	if name != "" {
		if _, err := s.DB().Exec("UPDATE users SET username = ? WHERE id = ?", name, who); err != nil {
			t.Fatal(err)
		}
	}
	w := &twins{hosted: &hosted{door: &door{Handler: r}, t: t}, session: v.cookie(auth.CookieName), app: &app{question: askForAccess(t, v)}, ids: map[string]map[string]string{"own": own}}
	w.consent = v.get(w.app.question).buttonOf("Allow").values
	w.consent.Set("scopes", "read")
	w.consent.Set("action", "approve")
	kept, q := dbfail.Keep(t, s.DB()), dbfail.Watch(t, s.DB())
	q.OfTheRequestAlone() // what one leaves to the background may still go on as the next is counted
	return &logged{twins: w, agent: token, under: func() {}, routes: slices.Sorted(maps.Keys(asksOf(t, r, ""))),
		before: []*dbfail.Kept{kept}, watched: []*dbfail.Queries{q}}
}

// inFour is how many shares there are of what a kind of program is asked, for a walk that takes minutes on GitHub: one after
// another it asks thousands of times, which has one processor busy however many there are.
var inFour = map[string]int{"the service": 4}

// eachLogged does something with each kind of program, by itself: the log is one for all that run together. Those that
// shares names are walked by so many side by side, each with a share of what is asked.
func eachLogged(t *testing.T, shares map[string]int, do func(t *testing.T, w *logged)) {
	for name, program := range theLogged {
		of := max(shares[name], 1)
		for nth := range of {
			called := name
			if of > 1 {
				called = fmt.Sprintf("%s, share %d of %d", name, nth+1, of)
			}
			t.Run(called, func(t *testing.T) {
				t.Parallel()
				if !ownprocess.Is(t) { // it reads the log
					return
				}
				said := ownprocess.LogOf(t)
				dbfail.OneCache()
				w := program(t)
				w.nth, w.of = nth, of
				w.reads(said)
				// Its databases keep their connections but for the one that is swept: to open one for each query takes
				// most of the time.
				asks := func() { do(t, w) }
				for _, one := range w.watched {
					inner := asks
					asks = func() { one.Unwatched(inner) }
				}
				asks()
			})
		}
	}
}

// isAnothers says whether it is for another share to ask that. It goes by the words alone, so that each is in one of them
// whatever comes before it.
func (w *logged) isAnothers(what string) bool {
	of := fnv.New32a()
	_, _ = of.Write([]byte(what))
	return w.of > 1 && int(of.Sum32())%w.of != w.nth
}

// reads has a program read the log, and gives it what nobody has for each kind that it has.
func (w *logged) reads(said *ownprocess.Said) {
	w.said, w.met = said, map[string]bool{}
	own := w.ids["own"]
	own["any"] = cmp.Or(own["any"], "zz-none")
	if w.app != nil {
		question, err := url.Parse(w.app.question)
		if err != nil {
			w.t.Fatal(err)
		}
		own["client"] = question.Query().Get("client_id")
	}
	w.ids["nobody's"], w.ids["nobody's, in JSON"] = map[string]string{}, map[string]string{}
	for kind := range own {
		w.ids["nobody's"][kind], w.ids["nobody's, in JSON"][kind] = nobodys, inJSON
	}
}

// callsWith are the ways to call a route, and one with an id in each part of its address that is one.
func (w *logged) callsWith(name string) []call {
	_, path, _ := strings.Cut(name, " ")
	calls := slices.Clone(callsOfRoute(name))
	if len(calls) == 0 || strings.Contains(path, "{") && len(kindsIn(calls[0].path)) == 0 {
		calls = append(calls, call{path: inAPath.ReplaceAllString(path, "<any>")})
	}
	if path == "/oauth/token" {
		for _, how := range []string{"authorization_code", "refresh_token"} {
			calls = append(calls, call{fields: fieldsWith("grant_type", how, "client_id", "<client>", "code", "zz", "code_verifier", "zz", "refresh_token", "zz", "redirect_uri", callback)})
		}
	}
	return slices.DeleteFunc(calls, func(c call) bool { // of an organization that an install has not
		return w.ids["own"]["client"] == "" && slices.Contains(c.kinds(), "client")
	})
}

// once asks for something, and puts the data back. looks is told what the log says of it.
func (w *logged) once(what string, ask func(), looks func(what string, lines []string)) {
	if !w.isAnothers(what) {
		w.now(what, ask, looks)
	}
}

// now is once, whoever's it is.
func (w *logged) now(what string, ask func(), looks func(what string, lines []string)) {
	w.said.Reset()
	ask()
	w.under()
	w.asked++
	var lines []string
	for line := range strings.FieldsFuncSeq(w.said.String(), func(r rune) bool { return r == '\n' || r == '\r' }) {
		lines = append(lines, itsTime.ReplaceAllString(line, ""))
	}
	looks(what, lines)
	for _, one := range w.before {
		one.Back()
	}
}

// inTrouble is once, and again with each query of each database refused.
func (w *logged) inTrouble(what string, ask func(), looks func(what string, lines []string)) {
	w.t.Helper()
	if w.isAnothers(what) {
		return
	}
	for n, q := range w.watched {
		q.Watched(func() {
			refused := map[string]bool{}
			for met := true; met; {
				// What it leaves to the background is in it, whenever that comes, or a query of it is refused by chance.
				w.now(what, func() { met = q.WithoutAnother(refused, func() { ask(); w.under() }) }, func(what string, lines []string) {
					if met {
						what += fmt.Sprintf(", with query %d of database %d refused", len(refused), n+1)
					}
					looks(what, lines)
				})
				if len(refused) > 80 {
					w.t.Fatalf("%s asks without end", what)
				}
			}
		})
	}
}

// namesNone fails where a line names what was asked for here, or begins with what stands in that.
func (w *logged) namesNone(what string, lines []string) {
	w.t.Helper()
	for _, line := range lines {
		is := ""
		switch {
		case strings.HasPrefix(line, noLine):
			is = "a line of the log begins with a part of what is asked for"
		case strings.Contains(strings.ReplaceAll(line, fromPath, "@"), inNoID):
			is = "a line of the log names what was not found"
		}
		if is != "" && !w.met[is+line] {
			w.met[is+line] = true
			w.t.Errorf("ORG-AC34 %s, %s: %.300q", what, is, line)
		}
	}
}

// aloneIn has nobody's id in the nth place of a call where one stands, and one's own in the others.
func aloneIn(at int, whose string) func(int, string) (string, string) {
	return func(n int, _ string) (string, string) {
		if n == at {
			return whose, "as it is"
		}
		return "own", "as it is"
	}
}

// TestALineOfTheLogNamesWhatWasFound: every route is asked with an id that nothing has, in each place where
// one stands, for each of ours in what is sent, and under every name that a request is read for, and every
// tool of an agent in each place.
func TestALineOfTheLogNamesWhatWasFound(t *testing.T) { // ORG-AC34, decided at the end of phase 3
	t.Parallel()
	names := namesRead(t)
	eachLogged(t, inFour, func(t *testing.T, w *logged) {
		w.eachCall(func(name, method string, c call) { w.walksLogged(name, method, c, names) })
		if w.root != "" {
			below := "/o/" + strings.ReplaceAll(url.QueryEscape(nobodys), "%40", "@")
			for _, method := range []string{http.MethodGet, http.MethodPost} {
				w.inTrouble(method+" below an organization that is none", func() { w.sends(method, request{at: "/admin/forms"}, below, "") }, w.namesNone)
			}
		}
		least := 60
		if w.agent != "" {
			least = 1000
			tools := toolsOf(t, w, w.agent)
			if len(tools) < 14 {
				t.Errorf("an agent is told of %q, so this tests little", namesOf(tools))
			}
			for _, one := range tools {
				for _, c := range callsOfTools[one.Name] {
					for i, kind := range c.kinds() {
						r := w.fill(c, one.Name, aloneIn(i, "nobody's, in JSON"))
						w.inTrouble(fmt.Sprintf("the tool %s with nobody's <%s>", one.Name, kind), func() { w.usesATool(w.agent, one.Name, r.args) }, w.namesNone)
					}
				}
			}
			w.inTrouble("a tool that is none", func() { w.usesATool(w.agent, nobodys, "{}") }, w.namesNone)
		}
		if w.asked < least/w.of {
			t.Errorf("only %d requests were made", w.asked)
		}
	})
}

// namesRead are the names that a request is read for, from the source.
func namesRead(t *testing.T) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for _, in := range []string{"*.go", "internal/handler/*.go", "internal/hosted/*.go", "internal/oauth/*.go"} {
		files, err := filepath.Glob(in)
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range readsName.FindAllStringSubmatch(string(text), -1) {
				if !strings.HasSuffix(file, "_test.go") {
					names[m[1]+m[2]] = true
				}
			}
		}
	}
	for _, one := range []string{"ids", "form_ids", "client_id", "newest_id", "organization", "focus", "sel"} {
		if !names[one] {
			t.Errorf("no request is seen to be read for %q, so this looks at too little", one)
		}
	}
	return names
}

// eachCall gives every route of the program and each way to call it.
func (w *logged) eachCall(do func(name, method string, c call)) {
	for _, name := range w.routes {
		method, _, _ := strings.Cut(name, " ")
		if method == "*" {
			method = http.MethodPost
		}
		if method != http.MethodGet && method != http.MethodPost {
			continue
		}
		for _, c := range w.callsWith(name) {
			do(name, method, c)
		}
	}
}

// walksLogged calls a route with nobody's id wherever one can stand.
func (w *logged) walksLogged(name, method string, c call, names map[string]bool) {
	w.t.Helper()
	send := func(r request) func() { return func() { w.sends(method, r, w.root, "") } }
	for i, kind := range c.kinds() {
		r, looks := w.fill(c, name, aloneIn(i, "nobody's")), w.namesNone
		if kind == "word" { // no id: what somebody searches for stands in a line of an install, in quotes
			looks = func(what string, lines []string) {
				w.namesNone(what, slices.DeleteFunc(lines, func(line string) bool { return w.root == "" && !strings.HasPrefix(line, noLine) }))
			}
		}
		what := fmt.Sprintf("%s with nobody's <%s>", name, kind)
		w.once(what, send(r), looks)
		r.at = strings.ReplaceAll(r.at, fromPath, "@")
		w.inTrouble(what+", as a browser writes it", send(r), looks)
	}

	own := w.fill(c, name, everywhere("own"))
	path, query, _ := strings.Cut(own.at, "?")
	had, err := url.ParseQuery(query)
	if err != nil {
		w.t.Fatal(err)
	}
	// In the place of each that is sent, such as that of an app in its question.
	n := 0
	in := func(all url.Values) url.Values {
		all = maps.Clone(all)
		for one, values := range all {
			if slices.ContainsFunc(values, ofOurForm.MatchString) {
				all[one] = []string{nobodys}
				n++
			}
		}
		return all
	}
	if r := (request{at: path + "?" + in(had).Encode(), fields: in(own.fields)}); n > 0 {
		w.inTrouble(name+" with nobody's for each that is sent", send(r), w.namesNone)
	}
	// Under every name that it has not.
	more, fields := maps.Clone(had), maps.Clone(own.fields)
	for one := range names {
		if !had.Has(one) && !own.fields.Has(one) {
			more[one], fields[one] = []string{nobodys}, []string{nobodys}
		}
	}
	w.inTrouble(name+" with nobody's under every other name", send(request{at: path + "?" + more.Encode(), fields: fields}), w.namesNone)

	// And a form that nobody can read, to an address with one.
	if len(kindsIn(c.path)) == 0 || method != http.MethodPost {
		return
	}
	at := w.root + strings.ReplaceAll(w.fill(c, name, everywhere("nobody's")).at, fromPath, "@")
	w.inTrouble(name+" with a form that can't be read", func() {
		req := httptest.NewRequest(method, site+at, strings.NewReader("name=%zz"))
		req.Header.Set("Content-Type", urlencoded)
		v := newVisitor(w.t, w)
		v.hold(auth.CookieName, w.session)
		_ = v.send(req)
	}, w.namesNone)
}

// namedInLines are routes and the kinds of ids that a line of the log names as one of their queries is refused.
var namedInLines = map[string][]string{
	"GET /admin/forms/{id}":                                             {"form"},
	"GET /admin/forms/{formID}/submissions/{subID}":                     {"form", "message"},
	"GET /admin/quarantine":                                             {"held2"},
	"GET /admin/waitlists/{id}":                                         {"waitlist"},
	"GET /admin/waitlists/{id}/broadcasts/{bid}":                        {"letter"},
	"POST /admin/forms/{id}/edit":                                       {"form"},
	"POST /admin/forms/{id}/fields":                                     {"form"},
	"POST /admin/forms/{id}/spam":                                       {"form"},
	"POST /admin/forms/{id}/after/new/{kind}":                           {"form"},
	"POST /admin/forms/{id}/after/{step}":                               {"step"},
	"POST /admin/forms/{id}/after/{step}/on":                            {"step"},
	"POST /admin/forms/{id}/after/{step}/move":                          {"step"},
	"POST /admin/forms/{id}/after/{step}/remove":                        {"step"},
	"GET /admin/forms/{id}/after/{step}/turn-on":                        {"step"},
	"POST /admin/forms/{id}/after/{step}/turn-on":                       {"step"},
	"POST /admin/forms/{id}/freebie/turn-on":                            {"form2"},
	"POST /admin/forms/{id}/freebie/turn-down":                          {"form2"},
	"POST /admin/forms/{id}/delete":                                     {"form"},
	"POST /admin/quarantine/picked":                                     {"held"},
	"POST /admin/forms/{formID}/submissions/{subID}/runs/{runID}/again": {"form", "message"},
	"POST /admin/quarantine/{id}/restore":                               {"held", "message"}, // a message is there already
	"POST /admin/quarantine/{id}/report":                                {"held"},
	"POST /admin/rules/{id}/delete":                                     {"rule"},
	"POST /admin/tokens/{id}/delete":                                    {"token"},
	"POST /admin/tokens/grants/{id}/delete":                             {"app"},
	"POST /admin/waitlists/{id}/edit":                                   {"waitlist"},
	"POST /admin/waitlists/{id}/delete":                                 {"waitlist"},
	"POST /admin/waitlists/{id}/entries/{entryID}/delete":               {"waitlist", "entry"},
	"GET /oauth/authorize":                                              {"client"},
	"POST /oauth/token":                                                 {"client"},
	"POST /admin/forms/{id}/freebie":                                    {"form2"},
	"GET /admin/forms/{id}/freebie/email":                               {"form2"},
	"GET /admin/forms/{id}/freebie/recipients":                          {"form2"},
	"POST /admin/forms/{id}/freebie/recipients/{message}/again":         {"gift"},
	"POST /admin/forms/{id}/freebie/remove":                             {"form2"},
	"POST /admin/forms/{id}/ready":                                      {"form"},
}

// TestALineOfTheLogNamesARealID, or nobody can tell from the log what a trouble was about.
func TestALineOfTheLogNamesARealID(t *testing.T) { // ORG-AC34, decided at the end of phase 3
	t.Parallel()
	eachLogged(t, nil, func(t *testing.T, w *logged) {
		if w.agent == "" {
			return // what it has beside the others is asked for above
		}
		for name, kinds := range namedInLines {
			method, path, _ := strings.Cut(name, " ")
			if !slices.Contains(w.routes, name) && !slices.Contains(w.routes, "* "+path) {
				t.Errorf("%s is no route", name)
			}
			said := ""
			for _, c := range w.callsWith(name) {
				r := w.fill(c, name, everywhere("own"))
				w.inTrouble(name, func() { w.sends(method, r, w.root, "") }, func(_ string, lines []string) {
					for _, line := range lines {
						if !strings.HasPrefix(line, "auth: ") { // which names the address of the page, and so each id in that
							said += line + "\n"
						}
					}
				})
			}
			for _, kind := range kinds {
				id := w.ids["own"][kind]
				if !ofOurForm.MatchString(id) {
					t.Fatalf("the id of the %s is %q, not one as the program makes them", kind, id)
				}
				if !strings.Contains(said, id) {
					t.Errorf("ORG-AC34 no line of the log names the %s that %s is about, %s: %.900s", kind, name, id, said)
				}
			}
		}
	})
}

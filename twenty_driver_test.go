package main

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Twenty, as somebody who has it works with it (T36 of phase 4; after-a-submit.md AC2, AC3, AC15,
// AC16, AC19 and AC20; drawn in planning/design/batch-3, connect.twenty and form.action.twenty).
//
//	/admin/twenty                             connect, what is connected, connect again
//	/admin/forms/{form}/after/new/twenty      what goes where, of a new step
//
// The Twenty is internal/twenty/twentytest, in a network in memory. Where a second message is
// sent the test runs on a clock that stands (onAClockThatStands): a minute has 60 requests.

const (
	addressOfTwenty = "Address of your Twenty"
	keyOfTwenty     = "API key"
	connectIt       = "Connect"
	connectItAgain  = "Connect again"
	disconnectIt    = "Disconnect"
	whatGoesWhere   = "What goes where"
	doNotSave       = "Do not save"
	savePerson      = "Save the person in Twenty"
	cloudOfTwenty   = "https://api.twenty.com"
	noLongerTaken   = "Twenty no longer accepts the API key"
	notConnected    = "Not connected"
)

// crm is an install with a form f1, called "Quote request", a Twenty that it can reach, and
// somebody signed in.
type crm struct {
	*twentytest.Twenty
	*followed
	t       *testing.T
	address string // where it is reached
	wrote   int    // how many visitors have written
}

// newCRM is one in which nobody looks for runs that wait: each is tried once, as its message comes.
func newCRM(t *testing.T, version ...twentytest.Version) *crm {
	t.Helper()
	return startCRM(t, twentytest.New(t, version...), routerWith, serverDeps{})
}

func startCRM(t *testing.T, tw *twentytest.Twenty, starts func(*testing.T, serverDeps) (*chi.Mux, *store.Store), d serverDeps) *crm {
	t.Helper()
	d.guard, d.webhook = tw.Guard(), webhook.NewGuardedSender(tw.Guard())
	r, s := starts(t, d)
	if value(t, s.DB(), "SELECT count(*) FROM forms") == "0" {
		aForm(t, s, "f1", "Quote request")
	}
	return &crm{Twenty: tw, t: t, address: twentytest.Address, followed: &followed{t: t, s: s, r: r, v: admin(t, r)}}
}

// aKeyThatHolds is a key as Twenty makes them, which says until when it holds: three parts, of
// which the second is read by whoever has it (planning/progress/phase-4/T33-source.md).
func (c *crm) aKeyThatHolds(until time.Time) string {
	c.t.Helper()
	part := func(v map[string]any) string {
		text, err := json.Marshal(v)
		if err != nil {
			c.t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(text)
	}
	key := part(map[string]any{"alg": "ES256", "typ": "JWT"}) + "." +
		part(map[string]any{"sub": "zz-workspace", "type": "API_KEY", "workspaceId": "zz-workspace", "iat": until.AddDate(0, -3, 0).Unix(), "exp": until.Unix()}) + ".zz-signature"
	c.AddKey(key)
	return key
}

// missedTwenty gives a form that has messages the step to Twenty, and one message whose step failed,
// for the walks that open every page. It is connected with an address of this computer at which
// nobody is, so that no page reaches anybody. What goes where is not chosen.
func missedTwenty(t *testing.T, s *store.Store, form string) {
	t.Helper()
	step := ofSteps(t, s, form, "twenty ")[0]
	for _, one := range []struct {
		does string
		with []any
	}{
		{"INSERT INTO connections (kind, address, api_key, since) VALUES ('twenty', 'https://127.0.0.1:9', 'zz-made-up.key.of-a-walk', '2026-12-20 10:00:00')", nil},
		{`INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries, said, ended_at)
			VALUES ('zz-missed', (SELECT id FROM submissions WHERE form_id = ? AND is_held = 0 LIMIT 1), ?, 'twenty', 9, 'failed', 'refused', 1, 'It was not taken', '2026-12-21 04:20:00')`, []any{form, step}},
	} {
		if _, err := s.DB().Exec(one.does, one.with...); err != nil {
			t.Fatal(err)
		}
	}
}

// connectsNothing is what the page that connects sends with nothing typed, for the walks that send
// what every page offers: once Twenty is connected, as missedTwenty has it, there is nothing to type.
func connectsNothing(root string) offer {
	return offer{method: "POST", path: root + "/admin/twenty", on: root + "/admin/twenty", fields: url.Values{}}
}

// ---- its page ----

func (c *crm) page() answer {
	c.t.Helper()
	return plainly(must(c.t, c.v.get(c.v.root+"/admin/twenty"), http.StatusOK))
}

// types fills in the page as it stands and presses Connect, or Connect again.
func (c *crm) types(page answer, address, key string) answer {
	c.t.Helper()
	button, what := connectIt, typing{addressOfTwenty: address, keyOfTwenty: key}
	if page.buttonOf(connectItAgain) != nil {
		button, what = connectItAgain, typing{keyOfTwenty: key}
	}
	return plainly(c.v.lands(c.v.press(page, button, what)))
}

// connects connects this Twenty with a key, and fails unless it is connected after it.
func (c *crm) connects(key string) answer {
	c.t.Helper()
	a := c.types(c.page(), c.address, key)
	c.is("", "connected with the right key", c.address+" "+key)
	return a
}

// is fails unless the connection stands like this: its address and its key, "none", or both and
// "lost".
func (c *crm) is(item, where, want string) {
	c.t.Helper()
	got := "none"
	held, there, err := c.s.Connection(store.StepTwenty)
	if err != nil {
		c.t.Fatal(err)
	}
	if there {
		if got = held.Address + " " + held.Key; !held.LostAt.IsZero() {
			got += " lost"
		}
	}
	if got != want {
		c.t.Fatalf("%s %s: the connection is %q, want %q", item, where, got, want)
	}
}

func (c *crm) holds(item, where, key string) {
	c.t.Helper()
	c.is(item, where, c.address+" "+key)
}

func (c *crm) isLost(item, where, key string) {
	c.t.Helper()
	c.is(item, where, c.address+" "+key+" lost")
}

// disconnects presses Disconnect, and yes on the page that asks.
func (c *crm) disconnects() (asks, after answer) {
	c.t.Helper()
	asks = mainOf(plainly(must(c.t, c.v.press(c.page(), disconnectIt, nil), http.StatusOK)))
	yes := buttonsOf(asks)
	if len(yes) != 1 {
		c.t.Fatalf("ACT-R10 the page before Twenty is disconnected has the buttons %q, want the one that says yes: %.600s", yes, asks.reads())
	}
	return asks, plainly(c.v.lands(c.v.press(asks, yes[0], nil)))
}

// allAgain is the button that tries all that were missed, whose words say how many.
var allAgain = regexp.MustCompile(`^Try .*?\b(\d+)\b.* again$`)

// missedIn is what that button says, "" where there is none.
func missedIn(page answer) string {
	for _, one := range buttonsOf(mainOf(page)) {
		if allAgain.MatchString(one) {
			return one
		}
	}
	return ""
}

// triesAll presses it, and fails unless it says this number.
func (c *crm) triesAll(item string, page answer, n int) answer {
	c.t.Helper()
	button := missedIn(page)
	if got := allAgain.FindStringSubmatch(button); got == nil || got[1] != fmt.Sprint(n) {
		c.t.Fatalf("%s the page of Twenty has the button %q, among %q; want one that tries %d again: %.600s", item, button, buttonsOf(mainOf(page)), n, mainOf(page).reads())
	}
	return plainly(c.v.lands(c.v.press(page, button, nil)))
}

// ---- what goes where ----

// pick is one choice of a page.
type pick struct {
	name   string
	of     []string // what can be chosen, as it reads
	sends  []string // what each of them sends
	chosen string
	label  string // what it is called for whoever does not see where it stands
	wrong  bool
}

var (
	aPicker = regexp.MustCompile(`(?s)<select\b([^>]*)>(.*?)</select>`)
	anOpt   = regexp.MustCompile(`(?s)<option\b([^>]*)>([^<]*)`)
)

// placed is a field of the form and where it goes in Twenty.
type placed struct{ from, to pick }

// rowsOn are the rows of what goes where, from top to bottom: in each the field of the form stands
// on the left and the one of Twenty on the right.
func rowsOn(t *testing.T, page answer) (rows []placed) {
	t.Helper()
	var all []pick
	for _, m := range aPicker.FindAllStringSubmatch(mainOf(page).body, -1) {
		opening, _ := readHTML("<select" + m[1] + ">")
		one := pick{name: opening[0].attr("name"), label: opening[0].attr("aria-label"), wrong: opening[0].attr("aria-invalid") == "true"}
		if id := opening[0].attr("id"); one.label == "" && id != "" && strings.Contains(page.body, `for="`+id+`"`) {
			one.label = id
		}
		for i, o := range anOpt.FindAllStringSubmatch(m[2], -1) {
			option, _ := readHTML("<option" + o[1] + ">")
			reads := strings.TrimSpace(bare(html.UnescapeString(o[2])))
			value := reads
			if option[0].has("value") {
				value = option[0].attr("value")
			}
			one.of, one.sends = append(one.of, reads), append(one.sends, value)
			if i == 0 || option[0].has("selected") {
				one.chosen = reads
			}
		}
		if one.name == "" || one.label == "" || len(one.of) == 0 {
			t.Errorf("ACT-AC3 a choice of %s has the name %q, is called %q and offers %q; want all three", page.path, one.name, one.label, one.of)
		}
		all = append(all, one)
	}
	if len(all) == 0 || len(all)%2 != 0 {
		t.Fatalf("ACT-AC2 %s (%d) has %d choices, want two for each field: %.600s", page.path, page.status, len(all), mainOf(page).reads())
	}
	for i := 0; i < len(all); i += 2 {
		rows = append(rows, placed{all[i], all[i+1]})
	}
	return rows
}

// goes is what goes where in words, without what is not saved: "name to Name, email to Email".
func goes(t *testing.T, page answer) string {
	t.Helper()
	var out []string
	for _, one := range rowsOn(t, page) {
		if one.to.chosen != doNotSave {
			out = append(out, one.from.chosen+" to "+one.to.chosen)
		}
	}
	return strings.Join(out, ", ")
}

// maps is what the page sends once these fields go there, "phone to Phones", and every other one
// as it stands. "nothing" before them has no other one saved.
func (c *crm) maps(page answer, button string, pairs ...string) (path string, form url.Values) {
	c.t.Helper()
	rows := rowsOn(c.t, page)
	path, form = c.v.fills(page, button, nil)
	if len(pairs) > 0 && pairs[0] == "nothing" {
		pairs = pairs[1:]
		for i := range rows {
			rows[i].to.chosen = doNotSave
		}
	}
	for _, pair := range pairs {
		from, to, _ := strings.Cut(pair, " to ")
		at := slices.IndexFunc(rows, func(r placed) bool { return r.from.chosen == from })
		if at < 0 { // a row that saves nothing gives its place
			at = slices.IndexFunc(rows, func(r placed) bool { return r.to.chosen == doNotSave && slices.Contains(r.from.of, from) })
		}
		if at < 0 || !slices.Contains(rows[at].to.of, to) {
			c.t.Fatalf("%s has no row for %q: %+v", page.path, pair, rows)
		}
		rows[at].from.chosen, rows[at].to.chosen = from, to
	}
	for _, r := range rows {
		form.Del(r.from.name)
		form.Del(r.to.name)
	}
	for _, r := range rows {
		for _, one := range []pick{r.from, r.to} {
			form.Add(one.name, one.sends[slices.Index(one.of, one.chosen)])
		}
	}
	return path, form
}

// wrongAt is the field of a page that is marked as wrong, by its label, "" where none is.
func wrongAt(page answer) string {
	for _, el := range page.elements {
		if el.attr("aria-invalid") == "true" {
			for label, name := range map[string]string{addressOfTwenty: "", keyOfTwenty: ""} {
				if f := cmp.Or(page.buttonOf(connectIt), page.buttonOf(connectItAgain)); f != nil {
					name = f.fields[label]
				}
				if name != "" && name == el.attr("name") {
					return label
				}
			}
			return el.attr("name")
		}
	}
	return ""
}

// saveOf is the button that saves what goes where: "Save" at once after connecting, and "Save
// action" on the page of the step.
func saveOf(page answer) string {
	if page.buttonOf(saveAction) != nil {
		return saveAction
	}
	return "Save"
}

// sets chooses what goes where, saves it, and gives the page after.
func (c *crm) sets(page answer, pairs ...string) answer {
	c.t.Helper()
	return plainly(c.v.lands(c.v.post(c.maps(page, saveOf(page), pairs...))))
}

// savesPeople gives a form the step, as its pages do, and fails unless it is there after.
func (c *crm) savesPeople(form string, pairs ...string) {
	c.t.Helper()
	before := strings.Count(flow(c.t, c.s, form), "twenty")
	a := c.sets(c.v.adds(form, kindNamed(store.StepTwenty)), pairs...)
	if after := flow(c.t, c.s, form); before != 0 || !strings.Contains(after, "twenty") {
		c.t.Fatalf("ACT-AC2 the steps of %s are %q after it was added on %s: %.600s", form, after, a.path, mainOf(a).reads())
	}
}

// aConnected is an install that is connected and whose form saves people there.
func (c *crm) aConnected(pairs ...string) *crm {
	c.t.Helper()
	c.connects(c.Key)
	c.savesPeople("f1", pairs...)
	c.Forget()
	return c
}

// opensPeople opens the page of the step that saves people of a form.
func (c *crm) opensPeople(form string) answer {
	c.t.Helper()
	page := c.v.theList(form)
	for _, one := range listOf(page) {
		if one.title == savePerson {
			return plainly(must(c.t, c.v.get(one.at), http.StatusOK))
		}
	}
	c.t.Fatalf("ACT-AC3 the list of %s has no step %q: %.600s", form, savePerson, page.reads())
	return answer{}
}

// ---- messages ----

// comes sends a message to a form from another computer each time, and gives its id. It waits for
// nothing.
func (c *crm) comes(form string, fields ...string) (id string) {
	c.t.Helper()
	c.wrote++
	return c.comesFrom(fmt.Sprintf("203.0.%d.%d", 113+c.wrote/250, 1+c.wrote%250), form, fields...)
}

func (c *crm) comesFrom(ip, form string, fields ...string) (id string) {
	c.t.Helper()
	typed := url.Values{}
	for _, one := range fields {
		name, says, _ := strings.Cut(one, "=")
		typed.Add(name, says)
	}
	count := "SELECT count(*) FROM submissions WHERE is_held = 0"
	before := value(c.t, c.s.DB(), count)
	must(c.t, newVisitor(c.t, from{ip, c.r}).post("/f/"+form, typed), http.StatusFound)
	if value(c.t, c.s.DB(), count) == before {
		c.t.Fatalf("the message %q was not let in", fields)
	}
	return value(c.t, c.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
}

// tried is comes, once the step of the message was tried, or has ended without it.
func (c *crm) tried(form string, fields ...string) (id string) {
	c.t.Helper()
	id = c.comes(form, fields...)
	c.isTried(id)
	return id
}

func (c *crm) isTried(id string) {
	c.t.Helper()
	support.Comes(c.t, "the step of the message to be tried", func() (any, bool) {
		left := value(c.t, c.s.DB(), "SELECT count(*) FROM runs WHERE submission_id = ? AND state = 'waits' AND (not_before = '' OR claimed_until <> '')", id)
		return left + " not yet", left == "0"
	})
}

// inTime has the time go by until something holds, and fails when it does not within that time. It
// is for a clock that stands alone.
func (c *crm) inTime(within time.Duration, what string, holds func() (last string, ok bool)) {
	c.t.Helper()
	for from := time.Now(); ; time.Sleep(time.Second) {
		last, ok := holds()
		if ok {
			return
		}
		if time.Since(from) > within {
			c.t.Fatalf("%s did not come within %v: %s", what, within, last)
		}
	}
}

// line is what the page of a message says of its step to Twenty.
func (c *crm) line(id string) stepLine {
	c.t.Helper()
	form := value(c.t, c.s.DB(), "SELECT form_id FROM submissions WHERE id = ?", id)
	h := happenedOn(mainOf(must(c.t, c.v.get(c.v.root+"/admin/forms/"+form+"/submissions/"+id), http.StatusOK)))
	for _, one := range h.lines {
		if strings.Contains(one.words, "Twenty") {
			return one
		}
	}
	c.t.Fatalf("ACT-AC19 the page of %s says nothing of Twenty: %q", id, h.words)
	return stepLine{}
}

// stood is how the step of a message to Twenty stands: its state, and how often it was tried.
func (c *crm) stood(id string) string {
	c.t.Helper()
	return value(c.t, c.s.DB(), "SELECT state || ' ' || tries FROM runs WHERE submission_id = ? AND kind = 'twenty'", id)
}

// saved fails unless the step of a message is done, and its page says so.
func (c *crm) saved(item, id string) {
	c.t.Helper()
	if stood := c.stood(id); !strings.HasPrefix(stood, "done ") {
		c.t.Errorf("%s the step of %s is %q, want done: %q", item, id, stood, c.line(id).words)
	} else if one := c.line(id); !one.done || one.again != nil {
		c.t.Errorf("%s of a person who is saved the page says %q (done: %v, a button: %v)", item, one.words, one.done, one.again != nil)
	}
}

// failed fails unless it has failed, and its page says each of these and has "Try again".
func (c *crm) failed(item, id string, says ...string) stepLine {
	c.t.Helper()
	one := c.line(id)
	if stood := c.stood(id); !strings.HasPrefix(stood, "failed ") || one.done || one.again == nil {
		c.t.Errorf("%s the step of %s is %q, and the page says %q (done: %v, a button: %v); want one that failed and can be tried again", item, id, stood, one.words, one.done, one.again != nil)
	}
	for _, want := range says {
		if !strings.Contains(one.words, want) {
			c.t.Errorf("%s the page of the message says %q, without %q", item, one.words, want)
		}
	}
	return one
}

// triesAgain presses "Try again" of the message's step to Twenty, and waits until it was tried.
func (c *crm) triesAgain(id string) {
	c.t.Helper()
	to := c.line(id).again
	if to == nil {
		c.t.Fatalf("ACT-AC19 %s has no \"Try again\"", id)
	}
	c.v.post(to.action, to.values)
	c.isTried(id)
}

// ---- what Twenty has ----

// people is everybody in it: "Ada Lovelace <ada@example.com> at Acme", the oldest first.
func (c *crm) people() []string {
	company := map[string]string{}
	for _, one := range c.Live(twentytest.Companies) {
		company[one.ID()] = one.Text("name")
	}
	var out []string
	for _, one := range c.Live(twentytest.People) {
		is := strings.TrimSpace(one.Text("name.firstName") + " " + one.Text("name.lastName"))
		if at := one.Text("emails.primaryEmail"); at != "" {
			is += " <" + at + ">"
		}
		if of := one.Text("companyId"); of != "" {
			is += " at " + company[of]
		}
		out = append(out, strings.TrimSpace(is))
	}
	return out
}

// notes are its notes, each with whom it is of: "Quote request: Hello. (Ada Lovelace)".
func (c *crm) notes() []string {
	c.t.Helper()
	who := map[string]string{}
	for i, one := range c.Live(twentytest.People) {
		who[one.ID()] = c.people()[i]
	}
	var out []string
	for _, one := range c.Live(twentytest.Notes) {
		var of []string
		for _, link := range c.Live(twentytest.NoteTargets) {
			if link.Text("noteId") == one.ID() {
				of = append(of, who[link.Text("targetPersonId")])
			}
		}
		out = append(out, fmt.Sprintf("%s: %s (%s)", one.Text("title"), c.NoteText(one), strings.Join(of, "; ")))
	}
	return out
}

// hasPeople fails unless Twenty has exactly these people.
func (c *crm) hasPeople(item string, want ...string) {
	c.t.Helper()
	if got := c.people(); !slices.Equal(got, want) {
		c.t.Errorf("%s Twenty has the people %q, want %q", item, got, want)
	}
}

func (c *crm) hasNotes(item string, want ...string) {
	c.t.Helper()
	if got := c.notes(); !slices.Equal(got, want) {
		c.t.Errorf("%s Twenty has the notes %q, want %q", item, got, want)
	}
}

// writesThere is how many requests asked for a change since the last Forget.
func (c *crm) writesThere() (n int) {
	for _, one := range c.Requests() {
		if one.Writes() {
			n++
		}
	}
	return n
}

// anEnded is what Twenty answers to a key that ended, for as long as is says so: a key that ended
// in twentytest stays so, and a colleague of the owner can make it hold again.
func anEnded(is func() bool, instead func(twentytest.Request) http.HandlerFunc) func(twentytest.Request) http.HandlerFunc {
	return func(r twentytest.Request) http.HandlerFunc {
		if is() && r.Key != "" && r.Path != "/client-config" {
			return twentytest.Page(http.StatusUnauthorized, "application/json; charset=utf-8", `{"statusCode":401,"messages":["Token has expired."],"error":"UNAUTHENTICATED"}`)
		}
		if instead != nil {
			return instead(r)
		}
		return nil
	}
}

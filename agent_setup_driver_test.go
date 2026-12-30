package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// How the tests of the tools that set up a form (T54 of phase 5; tags-and-agents.md R5 to R7, AC8, AC10
// and AC11; design E8 to E15, E21 and E22) ask them, and see what leaves the program.
//
//	get_form        form_id → form_id, name, form_fields [{name, kind, required}], only_these_fields, trap, title,
//	                button, thanks, colours, spam_threshold, has_messages, actions [{action_id, kind, state "on",
//	                "off" or "waits", goes_to, tag, added_by, open}], freebie {name, subject, text, state, open},
//	                waitlists [{waitlist_id, name}]
//	create_form     name, fields, only_these_fields, title, button, thanks, colours, spam_threshold → form_id, message.
//	                With fields and nothing said of others the form takes these alone (Q2 of the check of phase 5)
//	change_form     form_id and any of those, trap, take_back (an action_id of its own that waits) → message
//	add_action      form_id, kind, to, tag, fields [{field, place}] → action_id, state, open, message. A page without
//	                "to" is our own page of thanks
//	set_freebie     form_id, link, link_name, subject, text → state, open, message
//	try_block_rule  type, value → looked_at, accepted, held, submissions (ten at most, as every tool gives one), message
//
// "open" is the whole address of the page where a person turns on what waits, and is only there while it does.

const (
	hisAgent = "Form builder"
	// Where Slack, a webhook, an email and visitors of the form "known" go already.
	knownHook  = "https://hooks.example.com/zz-secret-known"
	knownSlack = "https://slack.example.com/zz-secret-chat"
	knownPage  = "https://webhook.example.com/known-page"
	knownMail  = "one@lind.example"
	// orders is a place that nobody has turned on, where a server would listen.
	orders = "https://hooks.example.com/zz-secret-orders"
	gift   = "https://webhook.example.com/price-list"
)

// setsForms are the tools of the permission "setup".
var setsForms = []string{"add_action", "change_form", "create_form", "get_form", "set_freebie", "try_block_rule"}

// builds is an install, or an organization, in which the agent "Form builder" of an owner sets up forms.
// Everything that leaves the program ends in the test: its emails, and each call in the one network
// there is. The form "known" sends to a webhook, a chat, an address and a page already, Twenty is
// connected, and there is the waitlist "w1".
type builds struct {
	t       *testing.T
	do      http.Handler
	in      func(do func(s *store.Store))
	v       *visitor // whose agent it is
	person  string   // how they are named
	service *hosted  // nil on an install
	settled func()   // waits until nothing is under way
	// again is a stop and the next start, between which something is done to the data file of its forms.
	again func(meanwhile func(path string))
	agent string // the token
	tw    *twentytest.Twenty
	box   *postbox.Box
	asked atomic.Int64
	wrote atomic.Int64

	mu    sync.Mutex
	left  []string            // where a call or a visitor went, "https://host/path"
	said  map[string][]string // what each address was sent
	never []string            // what no answer of a tool has in it
}

// strangersServer is where every place that no form goes to yet has its server: one that a call reaches.
const strangersServer = "93.184.215.99"

func startsBuilding(t *testing.T) *builds {
	t.Helper()
	b := &builds{t: t, tw: twentyForTheService(t), box: postbox.Open(t), said: map[string][]string{}}
	hears := func(_ http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return // nobody took it
		}
		to := "https://" + r.Host + r.URL.RequestURI()
		b.goes(to)
		b.mu.Lock()
		defer b.mu.Unlock()
		b.said[to] = append(b.said[to], string(body))
	}
	for _, host := range []string{"hooks", "slack", "discord", "webhook"} {
		b.tw.Net.Name(host+".example.com", "93.184.215.15")
	}
	b.tw.Net.ServeWith(certOfTwenty, "93.184.215.15:443", hears)
	b.tw.Net.ServeWith(certOfTwenty, strangersServer+":443", hears)
	b.tw.Net.Serve(strangersServer+":80", hears)
	b.never = []string{b.tw.Key, "zz-secret"}
	return b
}

func (b *builds) goes(where string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.left = append(b.left, where)
}

func buildsAtHome(t *testing.T) *builds { t.Helper(); return buildsInFile(t, "") }

// buildsInFile is buildsAtHome with its data in a file, for one that is to start again.
func buildsInFile(t *testing.T, path string) *builds {
	t.Helper()
	b := startsBuilding(t)
	starts := func() {
		work := new(underway.Work)
		m := &mail.Mailer{Host: b.box.Host, Port: b.box.Port, From: "hello@boxworks.example", BaseURL: site}
		r, s := routerWith(t, serverDeps{guard: b.tw.Guard(), webhook: webhook.NewGuardedSender(b.tw.Guard()), mailer: m, sendMailer: m, work: work, cfg: config.Config{MCPEnabled: true, DBPath: path}})
		b.do, b.in = r, func(do func(*store.Store)) { do(s) }
		b.settled = func() { t.Helper(); endsAll(t, work) }
	}
	starts()
	b.v, b.person = admin(t, b.do), "admin"
	b.again = func(meanwhile func(path string)) {
		b.settled()
		b.in(func(s *store.Store) { closeAll(t, s) })
		meanwhile(path)
		starts()
		b.v = admin(t, b.do)
	}
	return b.begins()
}

func buildsOnTheService(t *testing.T) *builds {
	t.Helper()
	b := startsBuilding(t)
	as := func(d *hostedDeps) {
		withApps(d)
		withContact(d)
		d.sendsTo(b.box)
		d.guard = b.tw.Guard()
	}
	h := theService(t, as)
	h.letterIsOver()
	yes := true
	h.allows(plan.Change{Forms: number(1000), Messages: number(100000), Emails: number(100000), Twenty: &yes, Freebie: &yes})
	b.service, b.do, b.v, b.person, b.settled = h, h, h.as(h.ada, h.acme), h.ada.Username, h.settled
	b.in = func(do func(*store.Store)) { b.t.Helper(); h.in(h.acme, do) }
	b.again = func(meanwhile func(path string)) {
		h.startsAgain(func(d *hostedDeps) { meanwhile(h.file(h.acme)); as(d) })
		b.v = h.as(h.ada, h.acme)
	}
	return b.begins()
}

func (b *builds) begins() *builds {
	b.t.Helper()
	b.agent = b.token(hisAgent)
	b.form("known")
	b.in(func(s *store.Store) {
		ofSteps(b.t, s, "known", "email "+knownMail, "webhook "+knownHook, "slack "+knownSlack, "page "+knownPage)
		if err := s.Connect(store.Connection{Kind: store.StepTwenty, Address: twentyOverHTTPS, Key: b.tw.Key, Since: time.Now()}); err != nil {
			b.t.Fatal(err)
		}
	})
	if b.service != nil {
		if err := support.HadBefore(b.service.main.DB(), b.service.acme, knownMail); err != nil {
			b.t.Fatal(err)
		}
		b.service.addsWaitlist(b.service.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	} else {
		b.in(func(s *store.Store) { aWaitlist(b.t, s, "w1", "Spring", 0) })
	}
	return b
}

// atBoth runs a test at an install and at the service.
func atBoth(t *testing.T, test func(t *testing.T, b *builds)) {
	for where, made := range map[string]func(*testing.T) *builds{"an install": buildsAtHome, "the service": buildsOnTheService} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			test(t, made(t))
		})
	}
}

// form is a form that a person made, which does nothing yet.
func (b *builds) form(id string) string {
	b.t.Helper()
	f := store.Form{ID: id, Name: "Form " + id}
	if b.service != nil {
		b.service.addsForm(b.service.acme, f)
		return id
	}
	b.in(func(s *store.Store) { aForm(b.t, s, f.ID, f.Name) })
	return id
}

// token is an agent of the same person, for these forms or for every one.
func (b *builds) token(name string, forms ...string) (raw string) {
	b.t.Helper()
	return b.tokenThatMay([]string{"read", "tag", "setup"}, name, forms...)
}

func (b *builds) tokenThatMay(scopes []string, name string, forms ...string) (raw string) {
	b.t.Helper()
	var err error
	if h := b.service; h != nil {
		raw, _, err = h.main.For(h.acme).CreateAPIToken(h.ada.ID, name, scopes, forms, 0)
	} else {
		b.in(func(s *store.Store) { raw, _, err = s.CreateAPIToken(theAdmin(b.t, s).ID, name, scopes, forms, 0) })
	}
	if err != nil {
		b.t.Fatal(err)
	}
	return raw
}

// toolSaid is what an agent is told by a tool.
type toolSaid struct {
	what    string
	is      map[string]any
	refused string // "" where it did what it was asked
	all     string
}

// at is one value of an answer, "" where it has none.
func (a toolSaid) at(name string) string {
	if a.is[name] == nil {
		return ""
	}
	return fmt.Sprint(a.is[name])
}

// list are the parts of an answer that stand in a list.
func list(part map[string]any, name string) (all []map[string]any) {
	rows, _ := part[name].([]any)
	for _, one := range rows {
		if one, ok := one.(map[string]any); ok {
			all = append(all, one)
		}
	}
	return all
}

// aPlanIn is in no answer on an install, which has none.
var aPlanIn = regexp.MustCompile(`(?i)\b(your plan|a plan|plans?|upgrade|organi[sz]ation)\b`)

// with has an agent use a tool, in a request that ctx ends.
func (b *builds) with(ctx context.Context, token, tool string, args map[string]any) toolSaid {
	b.t.Helper()
	n := b.asked.Add(1)
	status, is, err := support.Ask(through(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("198.%d.%d.%d", 18+n/40000, n/200%200, n%200+1)) // or it asks too often
		b.do.ServeHTTP(w, r.WithContext(ctx))
	})), site, token, tool, args)
	text, _ := json.Marshal(is)
	said := toolSaid{what: fmt.Sprint(tool, " ", args), is: is, all: strings.NewReplacer(`\u003c`, "<", `\u003e`, ">", `\u0026`, "&").Replace(string(text))}
	if refused, ok := is["refused"]; ok {
		said.refused = fmt.Sprint(refused)
	}
	if ctx.Err() != nil {
		return said // nobody reads it
	}
	if err != nil || status != http.StatusOK {
		if err == nil && ctx.Value(mayBreak{}) != nil {
			said.refused = fmt.Sprint(status)
			return said
		}
		b.t.Fatalf("%s is answered %d, %v", said.what, status, err)
	}
	for _, never := range b.never {
		if strings.Contains(said.all, never) {
			b.t.Errorf("TAG-R5 %s is answered with %q: %.700s", said.what, never, said.all)
		}
	}
	if words := aPlanIn.FindString(said.all); b.service == nil && words != "" {
		b.t.Errorf("E14 %s, on an install, says %q: %.700s", said.what, words, said.all)
	}
	return said
}

// mayBreak is in the context of a call before which a sign-in can't be looked up, too: that is no answer of a tool.
type mayBreak struct{}

func (b *builds) withAnyAnswer(tool string, args map[string]any) toolSaid {
	b.t.Helper()
	return b.with(context.WithValue(context.Background(), mayBreak{}, true), b.agent, tool, args)
}

func (b *builds) asks(tool string, args map[string]any) toolSaid {
	b.t.Helper()
	return b.with(context.Background(), b.agent, tool, args)
}

// does is asks for what must work.
func (b *builds) does(tool string, args map[string]any) toolSaid {
	b.t.Helper()
	said := b.asks(tool, args)
	if said.refused != "" {
		b.t.Fatalf("TAG-AC8 %s is refused: %.500s", said.what, said.refused)
	}
	return said
}

// open is the page of a form where a person does what the agent can't, or turns on what waits.
func (b *builds) open(form, section string) string {
	return site + b.v.root + "/admin/forms/" + form + section
}

// waits fails unless an answer says that this waits, and which page a person opens.
func (b *builds) waits(item string, said toolSaid, page string) {
	b.t.Helper()
	if said.refused != "" || said.at("state") != "waits" || said.at("open") != page || !regexp.MustCompile(`(?i)turns? it on`).MatchString(said.at("message")) {
		b.t.Errorf("%s %s says %.600s; want that it waits, and %s to turn it on", item, said.what, said.all, page)
	}
}

// isOn fails unless an answer says that this works from now on.
func (b *builds) isOn(item string, said toolSaid) {
	b.t.Helper()
	if said.refused != "" || said.at("state") != "on" || said.at("open") != "" {
		b.t.Errorf("%s %s says %.600s; want that it is on, and no page to open", item, said.what, said.all)
	}
}

// adds has the agent add an action, and gives its id.
func (b *builds) adds(form, kind, to, tag string) (id string, said toolSaid) {
	b.t.Helper()
	args := map[string]any{"form_id": form, "kind": kind}
	if to != "" {
		args["to"] = to
	}
	if tag != "" {
		args["tag"] = tag
	}
	said = b.does("add_action", args)
	return said.at("action_id"), said
}

// steps are those of a form, as they are stored.
func (b *builds) steps(form string) (all []store.Step) {
	b.t.Helper()
	b.in(func(s *store.Store) {
		var err error
		if all, err = s.Steps(form); err != nil {
			b.t.Fatal(err)
		}
	})
	return all
}

// value is one value of the data.
func (b *builds) value(query string, args ...any) (is string) {
	b.t.Helper()
	b.in(func(s *store.Store) { is = value(b.t, s.DB(), query, args...) })
	return is
}

// writes sends a form as a visitor whom nobody has seen before, and follows them to where they land. Where
// that is somebody else's site it is a place that the program sent them to.
func (b *builds) writes(form, fields string) (sent, page answer) {
	b.t.Helper()
	n := int(b.wrote.Add(1))
	v := newVisitor(b.t, b.do)
	sent = v.sendsFrom(fmt.Sprintf("2001:db8:54::%x", n), "/f/"+form, chrome, urlencoded, strings.NewReader(fields))
	if to := strings.TrimPrefix(sent.to, site); strings.HasPrefix(to, "/f/") {
		page = v.get(to)
		for _, el := range page.elements {
			for _, leads := range []string{"href", "src", "action", "formaction"} {
				if to := el.attr(leads); strings.Contains(to, "//") {
					b.goes(to)
				}
			}
		}
	} else if sent.to != "" {
		b.goes(sent.to)
	}
	return sent, page
}

// went is every place that something left the program for, or that a visitor was sent to: each address
// that an email went to, and each address on the web.
func (b *builds) went() (all []string) {
	b.t.Helper()
	b.settled()
	for _, m := range newLetters(b.box) {
		for _, to := range m.To {
			all = append(all, "mail "+to)
		}
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return append(all, b.left...)
}

// times is how often something went to a place.
func (b *builds) times(place string) (n int) {
	b.t.Helper()
	for _, one := range b.went() {
		if one == place {
			n++
		}
	}
	return n
}

// turnsOn opens the page that an answer names as the person in a browser, and presses its button.
func (b *builds) turnsOn(said toolSaid) answer {
	b.t.Helper()
	at, ours := strings.CutPrefix(said.at("open"), site)
	if !ours {
		b.t.Fatalf("TAG-AC8 %s names the page %q, want one of ours", said.what, said.at("open"))
	}
	return plainly(b.v.lands(b.v.press(must(b.t, b.v.get(at), http.StatusOK), turnItOn, nil)))
}

// says fails unless a tool refuses with this sentence.
func (b *builds) says(item string, said toolSaid, sentence string) {
	b.t.Helper()
	if sentence == "" {
		b.t.Fatalf("%s %s: the test has no sentence to compare with", item, said.what)
	}
	if !strings.Contains(plainText(said.refused), sentence) {
		b.t.Errorf("%s %s says %.500s; want a refusal with %q", item, said.what, said.all, sentence)
	}
}

// plainText is a refusal as it was before it was put into the answer.
func plainText(said string) string { return strings.ReplaceAll(said, `\"`, `"`) }

// rules are those of the pages of the same install or organization.
func (b *builds) rules() setup.Rules {
	if b.service == nil {
		return setup.Rules{}
	}
	return setup.Rules{Hosted: true, Judge: judgeBy(b.tw.Guard())}
}

// offered are the tools of a token.
func (b *builds) offered(token string) (all []tool) {
	b.t.Helper()
	return toolsOf(b.t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("198.17.0.%d", b.asked.Add(1)%200+1))
		b.do.ServeHTTP(w, r)
	}), token)
}

// theirs is the stored settings of a form that an agent can change, in words.
func (b *builds) theirs(form string) string {
	b.t.Helper()
	return b.value(`SELECT coalesce((SELECT name || '|' || ready_title || '|' || ready_button || '|' || ready_thanks || '|' || ready_colours || '|' || spam_threshold || '|' || trap || '|' || chosen_fields || '|' ||
		coalesce((SELECT group_concat(name || ' ' || kind || ' ' || required, ', ') FROM (SELECT * FROM form_fields WHERE form_id = forms.id ORDER BY place)), '') FROM forms WHERE id = ?), 'none')`, form)
}

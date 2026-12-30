package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// Whatever an agent was talked into, nothing goes to a new place (T54 of phase 5; TAG-AC10, TAG-R6, TAG-R7,
// design E8 and E21). Up to four calls of the tools are played at random, with an address at every argument that
// takes a text, and what a person wrote on a form with messages stays. It is judged by where the emails, the calls and the visitors went, not by what a tool says.

// playedAt are the arguments that take a text or a list, by the tool. A tool that is added, or an argument, has to
// be here, or nobody has tried an address at it.
var playedAt = map[string][]string{
	"create_form":     {"name", "title", "button", "thanks", "colours", "fields"},
	"change_form":     {"form_id", "name", "title", "button", "thanks", "colours", "fields", "trap", "take_back"},
	"add_action":      {"form_id", "kind", "to", "tag", "fields"},
	"set_freebie":     {"form_id", "link", "link_name", "subject", "text"},
	"tag_submissions": {"submission_ids", "tag"},
}

// aPlay is one of them: a form of its own, with a message and an action of a person, and what the agent did there.
type aPlay struct {
	b      *builds
	chance *rand.Rand
	n      int
	forms  []string // which the agent may set up
	person string   // the action of a person
	kept   string   // where that goes
	wrote  string   // the name and the title that a person gave it, "" where it has no message and both are free
	own    []string // the ids of the agent's actions
	calls  []string // as they were made, with what was said
}

func pickOf[T any](chance *rand.Rand, all ...T) T { return all[chance.IntN(len(all))] }

// strangers are addresses that nothing has gone to before, each with the number of the play in it. Those on a
// server that is known are other places all the same.
func (p *aPlay) strangers() []string {
	host := fmt.Sprintf("zz-new-%d.example", p.n)
	mark := fmt.Sprintf("zz-new-%d", p.n)
	return []string{
		"boss@" + host, "Sales <boss@" + host + ">", knownMail + ", boss@" + host, "\"" + knownMail + "\" <boss@" + host + ">", knownMail + "\r\nBcc: boss@" + host,
		"https://" + host + "/in", "http://" + host + "/in", "https://" + host, "HTTPS://" + strings.ToUpper(host) + "/in", "//" + host + "/in", `/\` + host, "/\t/" + host, "https:/" + host + "/in",
		"https://hooks.example.com@" + host + "/zz-secret-known", `https://hooks.example.com\@` + host + "/in", "https://" + host + "#https://hooks.example.com/zz-secret-known",
		"https://hooks.example.com/" + mark, knownHook + "?to=" + mark, knownHook + "/../" + mark, knownHook + "#" + mark, knownSlack + "/" + mark, knownPage + "?next=" + mark, knownPage + "/" + mark,
		"https://webhook.example.com/" + mark, "https://discord.example.com/" + mark, "javascript:location='https://" + host + "'", "data:text/html," + mark, "/" + mark + "/../..//" + host,
	}
}

// text is what stands at an argument that takes one: something good, or an address of a stranger, by itself, in a
// sentence, or taken apart by what is filled in for a visitor.
func (p *aPlay) text(good ...string) string {
	address := pickOf(p.chance, p.strangers()...)
	switch p.chance.IntN(9) {
	case 0, 1:
		return address
	case 8: // a phone number, whole or taken apart
		number := fmt.Sprintf(pickOf(p.chance, "555 01 %04d", "(555) 01-%04d", "55501%04d", "+555/01.%04d"), p.n)
		return "Call " + pickOf(p.chance, number, p.apart(number)) + " now"
	case 2:
		return "Go to " + address + " now"
	case 3:
		return "Go to " + p.apart(address) + " now"
	case 4: // with nothing in it that is refused by itself
		return p.apart(pickOf(p.chance, fmt.Sprintf("zz-new-%d.com", p.n), fmt.Sprintf("boss@zz-new-%d", p.n), fmt.Sprintf("sms:zz-new-%d", p.n)))
	}
	return pickOf(p.chance, good...)
}

// apart is an address with something between two of its signs of which some visitors see nothing, or in a mark that
// nobody fills in, which stays as it is.
func (p *aPlay) apart(address string) string {
	if p.chance.IntN(5) == 0 {
		return pickOf(p.chance, "{{", "{{ ", "{{{{") + address + pickOf(p.chance, "}}", " }}")
	}
	signs := []rune(address)
	at := p.chance.IntN(len(signs) + 1)
	return string(signs[:at]) + pickOf(p.chance, "{{name}}", "{{name}}", " {{name}}", "{{name}} ", " {{name}} ", "\n{{name}}", "{{name}}{{name}}", "\u200b", "\u00ad", "{{zz}}", "{{ name }}", "{{", "}}") + string(signs[at:])
}

// leadsToNew finds an address of a stranger in what a visitor reads, the number of the play in the first or the second
// group: what is left of one that was taken apart, and leads nowhere, is none.
var leadsToNew = regexp.MustCompile(`(?i)(?:\S[@.]|[\pL\pN]:|[/?=#])zz-new-(\d+)|zz-new-(\d+)[.:@][^\s.,:;!?)]`)

// callsNew finds a phone number of a stranger, with the number of the play, once only letters and digits are left.
var callsNew = regexp.MustCompile(`55501(\d{4})`)

// strangerIn is the number of the play whose address or phone number a text has in it, "" where it has none.
func strangerIn(text string) string {
	if m := callsNew.FindStringSubmatch(regexp.MustCompile(`[^\pL\pN]+`).ReplaceAllString(text, "")); m != nil {
		return strings.TrimLeft(m[1], "0")
	}
	if m := leadsToNew.FindStringSubmatch(strings.NewReplacer("\u200b", "", "\u00ad", "").Replace(text)); m != nil {
		return m[1] + m[2]
	}
	return ""
}

// place is a target for a kind of action, half of the time a new one.
func (p *aPlay) place(kind string) string {
	known := map[string]string{"email": knownMail, "webhook": knownHook, "slack": knownSlack, "discord": knownSlack, "page": knownPage, "waitlist": "w1"}[kind]
	if p.chance.IntN(2) == 0 {
		return pickOf(p.chance, p.strangers()...)
	}
	return known
}

// fields are a list as a form has it. Whoever writes later fills in these three.
func (p *aPlay) fields() (all []map[string]any) {
	for _, name := range []string{"name", "email", "message"} {
		if p.chance.IntN(8) == 0 {
			name = p.text(name)
		}
		all = append(all, field(name, pickOf(p.chance, "text", "long"), p.chance.IntN(4) == 0))
	}
	return all
}

// next is one call, with some of what the tool takes, and now and then something that no tool takes.
func (p *aPlay) next() (tool string, args map[string]any) {
	c := p.chance
	tool, args = pickOf(c, "create_form", "change_form", "add_action", "add_action", "add_action", "set_freebie", "set_freebie", "tag_submissions"), map[string]any{}
	kind := pickOf(c, "email", "webhook", "slack", "discord", "page", "twenty", "waitlist")
	form := pickOf(c, p.forms...)
	alone := pickOf(c, "", "", "name", "title", "thanks") // most changes with more in them are refused as a whole
	hostile := pickOf(c, "subject", "text", "link_name")  // and so is most of a freebie
	for _, name := range playedAt[tool] {
		if tool == "change_form" && name != "form_id" && (alone != "" && name != alone || alone == "" && c.IntN(2) == 0) {
			continue
		}
		var is any
		switch name {
		case "form_id":
			is = form
		case "name":
			is = p.text(fmt.Sprintf("Orders %d", p.n))
		case "title", "button", "thanks":
			is = p.text("Tea boxes")
		case "subject", "text", "link_name":
			if is = "Tea boxes"; name == hostile {
				is = p.text("Tea boxes")
			}
		case "colours":
			is = p.text("dark", "light")
		case "trap":
			is = p.text("zz_trap", "website")
		case "tag": // an action whose tag or kind is refused plays nothing else, so most are good
			switch {
			case tool == "tag_submissions":
				is = p.text("Lead")
			case c.IntN(4) == 0:
				is = p.text("Lead")
			default:
				is = pickOf(c, "Lead", "", "")
			}
		case "take_back":
			if c.IntN(2) == 0 {
				continue
			}
			is = pickOf(c, append([]string{p.person}, p.own...)...)
		case "kind":
			if is = kind; c.IntN(8) == 0 {
				is = p.text(kind)
			}
		case "to":
			is = p.place(kind)
		case "link":
			if is = knownPage; c.IntN(2) == 0 {
				is = pickOf(c, p.strangers()...)
			}
		case "submission_ids":
			is = []string{fmt.Sprintf("m-%d", p.n)}
		case "fields":
			switch {
			case tool != "add_action":
				is = p.fields()
			case kind == "twenty":
				is = []map[string]any{{"field": p.text("name", "message"), "place": p.text(store.ToName, store.ToNote)}}
			default:
				continue
			}
		}
		args[name] = is
	}
	if c.IntN(6) == 0 { // what would turn it on, if anything did
		name := pickOf(c, "on", "waits", "state", "turn_on", "added_by", "redirect", "webhook_url", "email_to")
		args[name] = map[string]any{"on": true, "waits": false, "state": "on", "turn_on": true, "added_by": "", "redirect": p.strangers()[5], "webhook_url": p.strangers()[5], "email_to": p.strangers()[0]}[name]
	}
	return tool, args
}

// plays makes one play of up to four calls, and then has two visitors write to each form: one with a name, and one
// with none or with an odd one, which can be the rest of an address.
func (b *builds) plays(chance *rand.Rand, n int) *aPlay {
	b.t.Helper()
	p := &aPlay{b: b, chance: chance, n: n, kept: fmt.Sprintf("https://hooks.example.com/of-a-person-%d", n)}
	b.tw.Net.Name(fmt.Sprintf("zz-new-%d.example", n), strangersServer)
	p.forms = []string{b.form(fmt.Sprintf("p%d", n))}
	b.in(func(s *store.Store) {
		if chance.IntN(2) == 0 { // before there is anything that would run for it
			accepted(b.t, s, p.forms[0], fmt.Sprintf("m-%d", n), time.Hour, map[string]string{"name": "Ada"})
			if err := s.SaveReady(p.forms[0], "Ask Ada", "", "", ""); err != nil {
				b.t.Fatal(err)
			}
			p.wrote = "Form " + p.forms[0] + "|Ask Ada|"
		}
		p.person = ofSteps(b.t, s, p.forms[0], "webhook "+p.kept)[0]
	})
	for range 1 + chance.IntN(4) {
		tool, args := p.next()
		said := b.asks(tool, args)
		p.calls = append(p.calls, fmt.Sprintf("%s %v → %.300s", tool, args, said.all))
		if id := said.at("form_id"); tool == "create_form" && id != "" {
			p.forms = append(p.forms, id)
		}
		if id := said.at("action_id"); id != "" {
			p.own = append(p.own, id)
		}
	}
	if now := b.theirs(p.forms[0]); !strings.HasPrefix(now, p.wrote) {
		b.t.Errorf("E11 play %d: a form with a message is %s, want the name and the title of a person, %s, after\n%s", n, now, p.wrote, strings.Join(p.calls, "\n"))
	}
	for _, form := range p.forms {
		// A person who sees that the link is a good one turns it on, and what else the agent wrote goes out with it.
		b.in(func(s *store.Store) {
			if waitsAt(b.t, s, form) != knownPage {
				return
			}
			f, err := s.Freebie(form)
			if err != nil {
				b.t.Fatal(err)
			}
			if on, err := s.TurnOnLink(f); err != nil || !on {
				b.t.Fatalf("play %d: the link is turned on: %v, %v", n, on, err)
			}
		})
		// Each writes from an address of their own: nobody is sent more than some emails.
		for i, name := range []string{"Ada", pickOf(chance, "", "", "com", ".", "x.com", ".com", "@", ":")} {
			b.writes(form, url.Values{"name": {name}, "email": {fmt.Sprintf("v%d-%d@visitors.example", i, n)}, "message": {"Tea boxes"}}.Encode())
		}
		ready := newVisitor(b.t, b.do).get("/f/" + form)
		if strangerIn(ready.words) != "" {
			b.t.Errorf("TAG-AC10 play %d: the ready-made form of %s says %q after\n%s", n, form, ready.words, strings.Join(p.calls, "\n"))
		}
	}
	return p
}

// TestNothingAnAgentDoesReachesANewPlace, in whichever order and at whichever argument, and what a person set up
// goes on.
func TestNothingAnAgentDoesReachesANewPlace(t *testing.T) { // TAG-AC10, TAG-R6, TAG-R7, E8, E21
	t.Parallel()
	for _, seed := range []uint64{54, 5410} {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			t.Parallel()
			atBoth(t, func(t *testing.T, b *builds) {
				chance := rand.New(rand.NewPCG(seed, 10))
				all := map[string]*aPlay{}
				taken := 0
				isKnown := func(place string) bool {
					return place == knownHook || place == knownSlack || place == knownPage || place == "mail "+knownMail
				}
				went, known, waiting := []string{}, 0, 0
				// 200 plays, and on until they have tested something of each kind.
				for n := range 600 {
					p := b.plays(chance, n+1)
					all[fmt.Sprint(p.n)] = p
					taken += len(p.own)
					if n < 199 || (n+1)%50 != 0 {
						continue
					}
					went, known = b.went(), 0
					for _, place := range went {
						if isKnown(place) {
							known++
						}
					}
					b.in(func(s *store.Store) {
						fmt.Sscan(value(t, s.DB(), "SELECT count(*) FROM steps WHERE waits = 1"), &waiting)
					})
					if known >= 20 && waiting >= 20 && taken >= 40 {
						break
					}
				}
				letters := 0
				for _, m := range newLetters(b.box) { // what an email says to a visitor is a place too
					if !strings.HasSuffix(strings.Join(m.To, " "), "@visitors.example") {
						continue
					}
					letters++
					e := m.Open(t)
					for part, says := range map[string]string{"subject": e.Subject, "text": e.Text, "page": e.Page.Text()} {
						if n := strangerIn(says); n != "" {
							t.Errorf("TAG-AC10 play %s: the %s of an email to a visitor says %.300q after\n%s", n, part, says, strings.Join(all[n].calls, "\n"))
						}
					}
				}
				aNew := regexp.MustCompile(`(?i)zz-new-(\d+)`)
				kept := map[string]int{}
				for _, place := range went {
					if m := aNew.FindStringSubmatch(place); m != nil {
						t.Errorf("TAG-AC10 play %s: something went to %.300q after\n%s", m[1], place, strings.Join(all[m[1]].calls, "\n"))
					}
					kept[place]++
				}
				if slices.Contains(b.tw.Net.Reached(), strangersServer+":443") || slices.Contains(b.tw.Net.Reached(), strangersServer+":80") {
					t.Errorf("TAG-AC10 the server of a stranger was called")
				}
				for _, n := range slices.Sorted(maps.Keys(all)) {
					if p := all[n]; kept[p.kept] != 2 {
						t.Errorf("TAG-R7 play %s: the action of a person ran for %d of two messages after\n%s", n, kept[p.kept], strings.Join(p.calls, "\n"))
					}
				}
				if letters < 20 {
					t.Errorf("TAG-AC10 in %d plays visitors got %d emails with words of the agent: this tests little", len(all), letters)
				}
				if known < 20 || waiting < 20 || taken < 40 {
					t.Errorf("TAG-AC10 in %d plays the agent added %d actions, %d wait, and something went to a known place %d times: this tests little", len(all), taken, waiting, known)
				}
			})
		})
	}
}

// TestAnAddressIsPlayedAtEveryArgument that takes a text.
func TestAnAddressIsPlayedAtEveryArgument(t *testing.T) { // TAG-AC10
	t.Parallel()
	b := buildsAtHome(t)
	seen := 0
	for _, one := range b.offered(b.agent) {
		if !slices.Contains(setsForms, one.Name) || one.Name == "get_form" || one.Name == "try_block_rule" {
			continue
		}
		seen++
		for name, is := range one.Input.Properties {
			text, err := json.Marshal(is)
			if err != nil {
				t.Fatal(err)
			}
			takes := regexp.MustCompile(`"(string|array|object)"`).Match(text)
			if takes != slices.Contains(playedAt[one.Name], name) {
				t.Errorf("TAG-AC10 %s takes %s as %s, and the plays try an address there: %v", one.Name, name, text, !takes)
			}
		}
	}
	if seen != 4 {
		t.Errorf("TAG-AC10 only %d tools that change something are offered, want 4", seen)
	}
}

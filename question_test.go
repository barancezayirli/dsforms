package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// needNoQuestion are the addresses a form may send to without asking first,
// each with why. "*" stands for what the page works out: where that is all there is of
// an address it says nothing, so the file stands before it. A button that sends a
// name and a value stands here with them, so that it excuses no other button of
// its form. Whatever is not here asks, with data-confirm on the form or on every
// button that sends it.
var needNoQuestion = map[string]string{
	"ask.html /admin/*":                         "the page is the question, and its one button the yes",
	"terms.html *":                              "the page is the question; who does not agree leaves by its foot",
	"/admin/login":                              "signing in changes nothing",
	"/privacy/dont-count":                       "the page is the question, and its one button the yes",
	"/admin/logout":                             "signing in again undoes it",
	"/oauth/authorize action=approve":           "the page is the question: allow or deny",
	"/oauth/authorize action=deny":              "the page is the question: allow or deny",
	"/oauth/authorize action=show":              "shows the forms of another organization, and grants nothing",
	"/service/oauth/authorize action=approve":   "the page is the question: allow or deny",
	"/service/oauth/authorize action=deny":      "the page is the question: allow or deny",
	"/service/deletions/* action=delete":        "the page is the question, and this answer takes the password",
	"/service/deletions/* action=keep":          "the page is the question: nothing is deleted",
	"/admin/forms/new":                          "adds a form, which can be deleted",
	"/admin/forms/*/edit":                       "saves what was typed, which can be typed again",
	"/admin/forms/*/fields":                     "saves what was typed, which can be typed again; a list that is not used is kept",
	"/admin/forms/*/fields do=add":              "gives the page again with an empty row, and saves nothing",
	"/admin/forms/*/fields do=remove-*":         "gives the page again without the row, and saves nothing",
	"/admin/forms/*/fields do=up-*":             "gives the page again with the row moved, and saves nothing",
	"/admin/forms/*/fields do=down-*":           "gives the page again with the row moved, and saves nothing",
	"/admin/forms/*/spam":                       "saves what was picked, which can be picked again",
	"/admin/forms/*/after/*":                    "saves what was typed, which can be typed again; a new step can be removed",
	"/admin/forms/*/after/* do=test":            "sends a test message to what is typed, and changes nothing here",
	"/admin/forms/*/after/*/on":                 "switches a step, which can be switched back",
	"/admin/forms/*/after/*/turn-on":            "the page is the question: turn it on where it goes, or remove it",
	"/admin/forms/*/freebie/turn-on":            "asks beside the link, which stands there whole: turn it on, or remove it",
	"/admin/forms/*/after/*/send-link":          "sends an email again, with a new link",
	"/admin/forms/*/after/*/move do=up":         "moves a step, which can be moved back",
	"/admin/forms/*/after/*/move do=down":       "moves a step, which can be moved back",
	"/admin/twenty":                             "connects Twenty, which can be disconnected",
	"/admin/twenty/again":                       "tries once more what had failed, and loses nothing",
	"/admin/forms/*/submissions/*/runs/*/again": "tries once more what had failed, and loses nothing",
	"/admin/forms/*/read-all":                   "marks messages as read, and loses none",
	"/admin/submissions/*/tag":                  "puts a label on a message, which its cross takes off",
	"/admin/submissions/*/tag remove=*":         "takes a label off a message, which can be typed again",
	"/admin/waitlists/new":                      "adds a waitlist, which can be deleted",
	"/admin/waitlists/*/edit":                   "saves what was typed, which can be typed again",
	"/admin/waitlists/*/broadcast":              "with nobody on the waitlist it sends nothing; else it asks (TestItIsOnlyAskedWhatWillHappen)",
	"/admin/quarantine/*/restore":               "moves a message to its inbox, and loses nothing",
	"/admin/quarantine/*/report":                "moves a message to its inbox, and loses nothing",
	"/admin/quarantine/picked do=restore":       "moves messages to their inboxes, and loses nothing",
	"/admin/rules":                              "adds a rule, which can be removed",
	"/admin/rules/*/delete":                     "removes a rule, which can be added again as it was",
	"/admin/users/new":                          "adds a person, who can be removed",
	"/admin/tokens":                             "adds a token, which can be revoked",
	"/admin/account/password":                   "asks for the password of today and the new one twice",
	"/admin/account/email":                      "asks for the password of today, and changes nothing until the link is used",
	"/admin/account/delete":                     "the page is the question: the password and the button, or close it",
	"/signup":                                   "makes an account, which goes away unless its email is verified",
	"/forgot":                                   "sends an email, and changes nothing",
	"/reset/*":                                  "the page asks for the new password twice",
	"/verify/again":                             "sends an email again",
	"/verify/*":                                 "the page is the question: confirm, or close it",
	"/notify/*":                                 "the page is the question: send them here, or close it",
	"/notify/end/*":                             "the page is the question: end these emails, or close it",
	"/admin/forms/*/send-link":                  "sends an email again, with a new link",
	"/address/*":                                "the page is the question: use the new address, or close it",
	"/invite":                                   "the page is the question: join, or no thanks",
	"/admin/organization":                       "saves what was typed, which can be typed again",
	"/admin/settings/branding":                  "moves a switch, which can be moved back",
	"/admin/settings/usage":                     "moves a switch, which can be moved back",
	"/admin/organization/delete":                "the page is the question, and asks for the name of the organization",
	"plan_pay.html *":                           "the page is the question: go on to the payment page, where it is paid, or cancel",
	"/admin/organization/data":                  "has a file made, and the one there is stays until the new one is whole",
	"/admin/plan/card":                          "leads to Stripe's page of the card, which changes nothing until it is saved there",
	"/admin/plan/receipts":                      "sends the receipts to whoever presses it, and another owner can have them back",
	"/admin/plan/keep":                          "takes back what was noted for the 1st, which can be noted again",
	"plan.html *":                               "to keep the plan takes back what was noted, which can be chosen again",
	"base.html *":                               "to confirm a payment leads to the page where the bank is answered, and changes nothing by itself",
	"plan_change.html *":                        "the page is the question: upgrade and pay the sum that it names, use another card, or cancel",
	"plan_down.html *":                          "the page is the question: go down on the day that it names, or keep the plan",
	"/admin/plan/fix":                           "takes the payment that is open, whose sum stands beside the button",
	"/admin/plan/fix/card":                      "leads to Stripe's page of the card, which changes nothing until it is saved there",
	"plan_extra.html *":                         "the page is the question: add the extra and pay the sum that it names, keep what there is, use another card, or cancel",
	"parts.html *":                              "\"Keep it\" takes back that an extra stops, which can be stopped again",
	"/admin/organizations/new":                  "adds an organization, and loses nothing",
	"/admin/members/invite":                     "sends an email, and the invite can be taken back",
	"/admin/members/*/role":                     "changes a role, which can be changed back",
	"/admin/members/invites/*/again":            "sends an email again, with a new link",
	"/admin/members/invites/*/back":             "takes an invite back, which can be sent again",
	" do=leave":                                 "the page is the question: leave the waitlist, or close it",
	" do=join":                                  "takes back the leaving, and the same link leaves again",
	"/admin/forms/*/freebie/recipients/*/again": "sends one email again to the person beside it, who got none",
	"/admin/forms/*/freebie":                    "saves what was typed or chosen, which can be again; to remove it asks",
	"/admin/forms/*/ready":                      "saves what was typed, which can be typed again",
	"/f/*":                                      "a visitor sends what they typed, as with any form of a website",
}

// unasked says which forms that change something could be sent without a
// question, and what in noQuestion is there for no form. Every branch of every
// template is read, the pieces for the side panel too.
func unasked(templates, noQuestion map[string]string) []string {
	var out []string
	add := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	excused := map[string]bool{}

	type reading struct {
		where    string
		elements []element
	}
	var pages []reading
	templates = withButtonsOfParts(templates)
	for _, file := range slices.Sorted(maps.Keys(templates)) {
		defined, err := readTemplate(file, templates[file])
		if err != nil {
			add("%s: %v", file, err)
			continue
		}
		for _, name := range slices.Sorted(maps.Keys(defined)) {
			pages = append(pages, reading{file, defined[name]})
		}
	}

	asks := func(el element) bool { return strings.TrimSpace(el.attr("data-confirm")) != "" }
	sends := func(el element) bool {
		if strings.EqualFold(el.attr("formmethod"), "dialog") && el.attr("formaction") == "" {
			// It sends nothing. As the first of a form it keeps Enter on a tick box from
			// sending it (T11's A10): a browser passes a disabled one over.
			return false
		}
		kind := strings.ToLower(strings.TrimSpace(el.attr("type")))
		return el.name == "button" && kind != "button" && kind != "reset" || el.name == "input" && (kind == "submit" || kind == "image")
	}
	for _, page := range pages {
		joined := map[string][]element{} // the buttons that stand outside their form, by its id
		ids := map[string]bool{}
		for _, el := range page.elements {
			if el.name == "form" {
				ids[el.attr("id")] = true
			}
			if !sends(el) {
				continue
			}
			for _, name := range []string{"formmethod", "formaction"} {
				if el.attr(name) != "" {
					add("%s: a button has %s: give it a form of its own, so that it can be read", page.where, name)
				}
			}
			if id := el.attr("form"); id != "" {
				joined[id] = append(joined[id], el)
			} else if el.form == 0 {
				add("%s: a button that sends a form stands in none: put it in the form, or name it with form=", page.where)
			}
		}
		for id := range joined {
			if !ids[id] {
				add("%s: a button sends the form %q, which is not in the same piece", page.where, id)
			}
		}
		for i, el := range page.elements {
			method := strings.ToLower(strings.TrimSpace(el.attr("method")))
			if el.name != "form" || method == "" || method == "get" || method == "dialog" {
				continue
			}
			if asks(el) {
				continue
			}
			buttons := slices.Clone(joined[el.attr("id")])
			if el.attr("id") == "" {
				buttons = nil
			}
			for _, in := range page.elements[i+1:] {
				if in.form != el.form || in.name == "form" {
					break
				}
				if sends(in) && in.attr("form") == "" {
					buttons = append(buttons, in)
				}
			}
			if len(buttons) == 0 {
				buttons = []element{{}} // sent by Enter, or by a script
			}
			for _, b := range buttons {
				if asks(b) {
					continue
				}
				to := el.attr("action")
				if name := b.attr("name"); name != "" {
					to += " " + name + "=" + b.attr("value")
				}
				if below := strings.TrimPrefix(to, workedOutMark); strings.HasPrefix(below, "/admin") {
					to = below // what is worked out before it is the root (root_guard_test.go)
				}
				to = strings.ReplaceAll(to, workedOutMark, "*")
				if to == "/admin/*" || strings.Contains(to, "*") && strings.Trim(to, "*/") == "" {
					to = page.where + " " + to // any form could send there
				}
				if _, ok := noQuestion[to]; ok {
					excused[to] = true
					continue
				}
				add("%s: the form that sends to %q asks nothing: put data-confirm on it, or say in needNoQuestion why it needs none", page.where, to)
			}
		}
	}
	for to, why := range noQuestion {
		if !excused[to] {
			add("needNoQuestion has %q, and no form without a question sends there: take it out", to)
		}
		if why == "" {
			add("needNoQuestion has %q without a reason", to)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

var (
	definesPart = regexp.MustCompile(`\{\{-?\s*define "([^"]+)"`)
	// itsForm is a button whose form the part is told, by a name. A tick box that is told one sends nothing.
	itsForm = regexp.MustCompile(`<button\s[^>]*?\bform="\{\{\.(\w+)\}\}"`)
)

// withButtonsOfParts has the button of a part stand where the part is used, if its form stands there
// and the part is told the form's id. It is left in the part, which is a problem, unless every use
// that tells one says it in so many letters.
func withButtonsOfParts(templates map[string]string) map[string]string {
	for _, file := range slices.Sorted(maps.Keys(templates)) {
		for _, at := range itsForm.FindAllStringSubmatchIndex(templates[file], -1) {
			said, name := templates[file][at[0]:at[1]], templates[file][at[2]:at[3]]
			before := definesPart.FindAllStringSubmatch(templates[file][:at[0]], -1)
			if len(before) == 0 {
				continue
			}
			use := regexp.MustCompile(`\{\{-?\s*template "` + regexp.QuoteMeta(before[len(before)-1][1]) + `"[^}]*\}\}`)
			told := regexp.MustCompile(`"` + name + `"\s+("([\w-]+)")?`)
			with, uses, known := map[string]string{}, 0, true
			for other, text := range templates {
				with[other] = use.ReplaceAllStringFunc(text, func(call string) string {
					id := told.FindStringSubmatch(call)
					if id == nil {
						return call
					}
					uses, known = uses+1, known && id[2] != ""
					return call + `<button form="` + id[2] + `"></button>`
				})
			}
			if uses > 0 && known {
				// In the part it is one that sends nothing.
				with[file] = strings.Replace(with[file], said, `<button formmethod="dialog"`, 1)
				return withButtonsOfParts(with)
			}
		}
	}
	return templates
}

// TestEveryFormThatChangesSomethingAsksFirst is T5-AC2, closed by default: a
// new form asks, or stands in the list with its reason.
func TestEveryFormThatChangesSomethingAsksFirst(t *testing.T) {
	t.Parallel()
	for _, problem := range unasked(shipped(t).templates, needNoQuestion) {
		t.Errorf("T5-AC2 %s", problem)
	}
}

func TestTheCheckOfTheQuestions(t *testing.T) { // T5-AC2
	t.Parallel()
	const (
		asks    = ` data-confirm="Sure?"`
		ofAPart = `{{define "p"}}{{if .R}}<button form="{{.R}}">Go</button>{{end}}{{end}}`
	)
	for _, tc := range []struct {
		name, page string
		want       []string
	}{
		{"on the form", `<form method="POST" action="/x"` + asks + `><button>Go</button></form>`, nil},
		{"on its only button", `<form method="POST" action="/x"><input name="a"><button` + asks + `>Go</button></form>`, nil},
		{"on a button outside", `<form id="f" method="POST" action="/x"></form><button form="f"` + asks + `>Go</button>`, nil},
		{"in the list", `<form method="POST" action="/free/{{.ID}}"><button>Go</button></form>`, nil},
		{"on none, and another file has leave to send where it is told", `<form method="POST" action="{{$.Root}}/admin/{{.Below}}"><button>Go</button></form>`, []string{`"a.html /admin/*" asks nothing`}},
		{"a search, and a box that closes", `<form action="/s"><button>Go</button></form><form method="dialog"><button>No</button></form>`, nil},
		{"nowhere", `<form method="POST" action="/x/{{.ID}}/delete"><button>Go</button></form>`, []string{`"/x/*/delete" asks nothing`}},
		{"nowhere, in small letters and single quotes", `<FORM METHOD='post' ACTION='/x'><BUTTON>Go</BUTTON></FORM>`, []string{`"/x" asks nothing`}},
		{"nowhere, and it sends to its own page", `<form method="POST"><button>Go</button></form>`, []string{`"" asks nothing`}},
		{"empty", `<form method="POST" action="/x" data-confirm=" "><button>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"on one button of two", `<form method="POST" action="/x"><button` + asks + `>Go</button><input type="submit"></form>`, []string{`"/x" asks nothing`}},
		{"on neither of two buttons, and the list has the address alone", `<form method="POST" action="/free/{{.ID}}"><button>Go</button><button name="do" value="delete">Delete</button></form>`, []string{`"/free/* do=delete" asks nothing`}},
		{"on the button inside, not on the one outside", `<form id="f" method="POST" action="/x"><button` + asks + `>Go</button></form><button form="f">Go</button>`, []string{`"/x" asks nothing`}},
		{"on a button that sends nothing", `<form method="POST" action="/x"><button type="button"` + asks + `>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"on every button but one that sends nothing", `<form id="f" method="POST" action="/x"><button formmethod="dialog" hidden></button></form><button form="f"` + asks + `>Go</button>`, nil},
		{"on no button, and one sends nothing", `<form method="POST" action="/x"><button formmethod="dialog"></button><button>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"on every button but one that is disabled", `<form method="POST" action="/x"><button disabled>Go</button><button` + asks + `>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"a button that sends nothing at times", `<form method="POST" action="/x"` + asks + `><button formmethod="{{.M}}">Go</button></form>`, []string{"has formmethod"}},
		{"a button that sends nothing, elsewhere", `<form method="POST" action="/x"` + asks + `><button formmethod="dialog" formaction="/y">Go</button></form>`, []string{"has formmethod", "has formaction"}},
		{"on the next form", `<form method="POST" action="/x"><button>Go</button></form><form method="POST" action="/y"` + asks + `><button` + asks + `>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"in one branch", `<form method="POST" action="/x"{{if .A}}` + asks + `{{end}}><button>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"in a branch hardly ever taken", `{{if .A}}{{else if .B}}{{else}}<form method="POST" action="/x"><button>Go</button></form>{{end}}`, []string{`"/x" asks nothing`}},
		{"in a piece", `{{define "drawer"}}<form method="POST" action="/x"><button>Go</button></form>{{end}}`, []string{`"/x" asks nothing`}},
		{"a method worked out", `<form method="{{.M}}" action="/x"><button>Go</button></form>`, []string{`"/x" asks nothing`}},
		{"a button that changes where it goes", `<form action="/s"><button formmethod="post" formaction="/x">Go</button></form>`, []string{"has formmethod", "has formaction"}},
		{"a button in no form", `<button>Go</button>`, []string{"stands in none"}},
		{"on a form whose button is in a part", ofAPart + `<form id="f" method="POST" action="/x"` + asks + `></form>{{template "p" (dict "R" "f")}}{{template "p" (dict "T" "a")}}`, nil},
		{"nowhere, and the button is in a part", ofAPart + `<form id="f" method="POST" action="/x"></form>{{template "p" (dict "R" "f")}}`, []string{`"/x" asks nothing`}},
		{"a part whose button has its form nowhere", ofAPart + `{{template "p" (dict "R" "f")}}`, []string{`sends the form "f"`}},
		{"a part that is told a form that is worked out", ofAPart + `<form id="f" method="POST" action="/x"` + asks + `></form>{{template "p" (dict "R" "f")}}{{template "p" (dict "R" .ID)}}`, []string{"not in the same piece"}},
		{"a part that nobody tells a form", ofAPart + `{{template "p" (dict "T" "a")}}`, []string{"not in the same piece"}},
		{"a button of a form that is elsewhere", `<button form="f"` + asks + `>Go</button>`, []string{`sends the form "f"`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := unasked(map[string]string{"a.html": tc.page, "free.html": `<form method="POST" action="/free/{{.ID}}"><button>Go</button></form><form method="POST" action="{{$.Root}}/admin/{{.Below}}"><button>Go</button></form>`},
				map[string]string{"/free/*": "it is free", "free.html /admin/*": "it is the question"})
			for _, want := range tc.want {
				if !slices.ContainsFunc(got, func(p string) bool { return strings.HasPrefix(p, "a.html: ") && strings.Contains(p, want) }) {
					t.Errorf("T5-AC2 no problem says %q", want)
				}
			}
			if len(got) != len(tc.want) {
				t.Errorf("T5-AC2 %d problems, want %d:\n%s", len(got), len(tc.want), strings.Join(got, "\n"))
			}
		})
	}
	t.Run("an entry of the list no form needs, and one without a reason", func(t *testing.T) {
		t.Parallel()
		got := unasked(map[string]string{"a.html": `<form method="POST" action="/a"><button>Go</button></form>`}, map[string]string{"/a": "", "/gone": "it was free"})
		if len(got) != 2 || !strings.Contains(got[0], `"/a" without a reason`) || !strings.Contains(got[1], `"/gone", and no form`) {
			t.Errorf("T5-AC2 got %q", got)
		}
	})
}

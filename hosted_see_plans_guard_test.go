package main

import (
	"go/ast"
	"go/parser"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// That every place which names a limit asks the one part that says what to do about it (T23 of
// phase 3). The places are read off the source: a page, an email, the answer of a tool or of a
// command that comes later is found by its words or by what it asks of the plan, and named here.
// What each place says is tested in hosted_see_plans_test.go.

// aLimit is what a text says that names a limit of a plan.
var aLimit = regexp.MustCompile(`(?i)\b(?:in|within|over|for|than) (?:your|the|its|their|this) plan\b|\bin its plan\b|\bbigger plan\b|\bmore room\b|\bfor room\b|\bin your plan\b|` +
	`\bfree (?:place|organization)\b|\bplaces for people\b|\bno place is\b|\b(?:email|emails|submissions?|messages?) left this month\b|^ left this month|\bmore emails\b|\bthe limit of\b|\bof this month reach\b`)

// ofWhoLeft is what is said of somebody who left a waitlist, which no plan changes (ACT-R21).
var ofWhoLeft = regexp.MustCompile(`(?i)\bgets? no more emails\b`)

// namesALimit says that a text names a limit of a plan.
func namesALimit(text string) bool { return aLimit.MatchString(ofWhoLeft.ReplaceAllString(text, "")) }

// inTheirPlace are the places that name a limit and are proven beside the list of the pages, each
// with the test that does.
var inTheirPlace = map[string]string{
	"internal/handler/limits_features.go notInPlan":     "TestEachLimitLeadsAnOwnerToThePlans",
	"internal/setup/plan.go lacking":                    "TestWhatIsNotInThePlanIsSaidInBothWays",
	"internal/hosted/organizations.go freeOne":          "TestASecondFreeOrganizationLeadsToThePlansOfTheFirst",
	"internal/hosted/limit_mail.go nearEmail":           "TestTheEmailsOfALimitLeadToThePlans",
	"internal/hosted/limit_mail.go nearEmailsEmail":     "TestTheEmailsOfALimitLeadToThePlans",
	"internal/hosted/limit_mail.go allEmailsUsedEmail":  "TestTheEmailsOfALimitLeadToThePlans",
	"internal/hosted/limit_mail.go overEmail":           "TestTheEmailsOfALimitLeadToThePlans",
	"internal/handler/limits_agents.go AgentsNotInPlan": "TestAnAgentIsToldWhoCanChangeThePlan",
	"internal/plan/plan.go HiddenWhy":                   "TestAnAgentIsToldWhoCanChangeThePlan",
}

// namesNoWay are those that name a limit and say nothing of how to get more, each with why.
var namesNoWay = map[string]string{
	"templates/plan_billing.html":                         "which card pays for a plan, and no limit",
	"internal/handler/limits_mail.go later":               "the question before an email goes out, which can hold no link: the page of one that waits has the box",
	"internal/handler/limits_mail.go unsureWhoGetsIt":     "the same question, where the number can't be read",
	"internal/hosted/invites.go joined":                   "to somebody who isn't in the organization, and learns of none who owns it: they are sent to who invited them",
	"internal/plan/plan.go Error":                         "for whoever wrote the code: a page says it in the box",
	"internal/config/hosted.go loadHosted":                "to whoever starts the service",
	"internal/steps/told.go leftOut":                      "what became of the step of one message then, whatever the plan is now: for an email the settings of its form have the box (\"the settings of a form\" of limitPlaces), and a step that comes later brings its own",
	"internal/handler/twenty_step.go twentyRows":          "a row of the list of a form, which leads to the page of its step, where the box is: TestAPlanWithoutTwenty",
	"internal/takeout/takeout.go about":                   "in the file that is taken along, which is read without the service",
	"internal/store/schema.go schema":                     "a note in the source of the database",
	"internal/hosted/turn.go owedEmail":                   "to whoever runs the service, of a note that Stripe does not take",
	"internal/hosted/change_show.go showChange":           "a line of the log",
	"internal/hosted/failed_pages.go noCardAny":           "of the card that pays for a plan, and no limit",
	"internal/service/organizations.go HasFreeOne":        "what an error in the log is about",
	"internal/service/notice_addresses.go ErrNoMoreLinks": "of an address that has got too many links, which no plan changes",
	"internal/handler/owed.go OutOfDay":                   "of an address that has had its emails of the day, which no plan changes",
}

// TestEveryPlaceThatNamesALimitSaysWhatToDo: each function and value whose words name a limit is
// on a list, with the page or the test that shows whom it leads where.
func TestEveryPlaceThatNamesALimitSaysWhatToDo(t *testing.T) { // PAY-R23, PAY-AC40
	t.Parallel()
	for text, is := range map[string]bool{
		"Email is not in your plan": true, "Agents are not in the plan of this organization.": true, " has no submissions in its plan.": true,
		"To write to a waitlist you need a bigger plan.": true, " when there is more room": true, " has no free place": true,
		"This feature is not in your plan": true, "the limit of %s is reached": true, " left this month": true,
		"Plan": false, "list plans: %w": false, "Everything, the plan too": false, "waiting: the plan": false, "This link works for 7 days.": false,
		"SELECT id FROM plans WHERE first = 1": false, "Submissions this month": false,
		"get no more emails": false, " gets no more emails about ": false, "You get no more emails about ": false,
		"No more emails this month": true, "For more emails, add Email.": true, "They get no more emails. There is no more room in your plan": true,
	} {
		if namesALimit(text) != is {
			t.Errorf("that %q names a limit is %v", text, !is)
		}
	}
	proven := map[string]bool{}
	for _, one := range limitPlaces() {
		for _, name := range one.from {
			proven[name] = true
		}
	}
	found := map[string]string{}
	for path, f := range everyFile(t) {
		for name, texts := range textsOf(f) {
			for _, text := range texts {
				if namesALimit(text) {
					found[path+" "+name] = text
				}
			}
		}
	}
	for text, name := range templateTexts(t) {
		if namesALimit(text) {
			found["templates/"+name] = text
		}
	}
	for place, text := range found {
		if !proven[place] && inTheirPlace[place] == "" && namesNoWay[place] == "" {
			t.Errorf("PAY-R23 %s names a limit, and nothing says that it leads an owner to the plans and tells anybody else who can change the plan: %.90q. Have it ask the one part, and add where it is met to limitPlaces", place, text)
		}
	}
	for _, all := range []map[string]string{inTheirPlace, namesNoWay} {
		for place, why := range all {
			if found[place] == "" {
				t.Errorf("%s names no limit any more: take it off the list (%s)", place, why)
			}
		}
	}
	for place := range proven {
		if file, _, _ := strings.Cut(place, " "); everyFile(t)[file] == nil {
			t.Errorf("there is no %s any more", place)
		}
	}
	if len(found) < 15 {
		t.Errorf("%d places name a limit, so this looks for the wrong thing", len(found))
	}
}

// meetsALimit is what the program asks to learn that a limit is met: whether there is room, what
// refused one more, whether the plan has a feature (ACT-R23), and the words that are made for that.
func meetsALimit(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.Ident:
		return slices.Contains([]string{"FullError", "HiddenWhy", "AgentsNotInPlan"}, n.Name)
	case *ast.CallExpr:
		of, ok := n.Fun.(*ast.SelectorExpr)
		return ok && (slices.Contains([]string{"Full", "Near", "Agents", "NotInPlan"}, of.Sel.Name) || of.Sel.Name == "Has" && asksForAFeature(n))
	}
	return false
}

// asksForAFeature says that a call of Has is given one of plan's: may.Has(plan.Twenty).
func asksForAFeature(n *ast.CallExpr) bool {
	if len(n.Args) != 1 {
		return false
	}
	of, ok := n.Args[0].(*ast.SelectorExpr)
	if !ok {
		return false
	}
	from, ok := of.X.(*ast.Ident)
	return ok && from.Name == "plan"
}

// learnsOfALimit are the functions that ask so and name no limit by words of their own, each with
// what they do with the answer.
var learnsOfALimit = map[string]string{
	"internal/hosted/limits.go allows":           "gives nothing to what is let in while the plan has no freebie; the section of the freebie has the box (limitPlaces)",
	"internal/handler/submit_thanks.go emailed":  "says nothing of an email that the plan has none for; the section of the freebie has the box (limitPlaces)",
	"internal/handler/admin_branding.go Shown":   "has the name on a visitor's page or email while the plan has no switch for it, and tells the visitor of no plan; the page of the switch has the box (limitPlaces)",
	"internal/hosted/plan_mail.go MayGive":       "says what becomes of the email of one message, in the words of told.go leftOut: on namesNoWay",
	"internal/hosted/agents.go Agents":           "gives whom to ask with the answer, to agentsBox and planOfAgents: TestAnAgentIsToldWhoCanChangeThePlan",
	"mcp.go planOfAgents":                        "refuses with AgentsNotInPlan: TestAnAgentIsToldWhoCanChangeThePlan",
	"internal/mcpserver/tools.go withHidden":     "tells HiddenWhy: TestAnAgentIsToldWhoCanChangeThePlan",
	"internal/handler/limits_mail.go later":      "asks before an email goes out: on namesNoWay",
	"internal/handler/happened.go noEmail":       "says what becomes of the email of one message, in the words of told.go leftOut: on namesNoWay",
	"internal/handler/limits_box.go noRoom":      "gives the box of Reached, or none",
	"internal/handler/twenty_page.go twentyBox":  "gives the box of NotInPlan, or none",
	"internal/handler/oauth.go standsInTheWay":   "gives the box of agentsBox, or none",
	"internal/handler/forms.go CreateForm":       "shows the page with the box of Reached again",
	"internal/hosted/members.go invite":          "shows the page with the box of noPlace again",
	"internal/hosted/invites.go joined":          "tells whoever was invited: on namesNoWay",
	"internal/hosted/plan.go fill":               "how full a row of the page of the plan is, beside that page's own way to more",
	"internal/hosted/extra.go usedEmails":        "how full the emails of the month are on the page of the plan, beside that page's own way to more",
	"internal/hosted/plan_mail.go oneEmail":      "has the owners told by an email of limit_mail.go",
	"internal/hosted/background.go sendDue":      "leaves out who may send none now",
	"internal/hosted/limit_mail.go noteMessages": "notes the emails of limit_mail.go",
	"internal/hosted/limit_mail.go noteEmails":   "notes the emails of limit_mail.go",
	"internal/hosted/limit_mail.go limitEmail":   "chooses between the emails that TestTheEmailsOfALimitLeadToThePlans reads",
	"internal/hosted/limit_mail.go emailsEmail":  "chooses between the emails that TestTheEmailsOfALimitLeadToThePlans reads",
	"internal/service/addresses.go roomForAForm": "refuses with a FullError, which CreateForm shows, and createForm tells an agent",
	"internal/mcpserver/make_form.go createForm": "refuses in the words of setup.FormsUsedUp: TestFormsAreUsedUpInTheWordsOfThePage",
	"internal/service/invites.go roomForAPerson": "refuses with a FullError, which invite and joined show",
}

// TestWhoeverLearnsOfALimitIsKnown: one that says it in words nobody thought of is found by what
// it asks.
func TestWhoeverLearnsOfALimitIsKnown(t *testing.T) { // PAY-R23, PAY-AC40, ACT-R23
	t.Parallel()
	for text, is := range map[string]bool{
		"room.Full()": true, "plan.Agents()": true, "b.NotInPlan(r, f)": true, "may.Has(plan.OwnName)": true,
		"may.Has(f)": false, "names.Has(other.Twenty)": false, "may.Has()": false,
	} {
		n, err := parser.ParseExpr(text)
		if err != nil {
			t.Fatal(err)
		}
		if meetsALimit(n) != is {
			t.Errorf("that %s asks whether a limit is met is %v", text, !is)
		}
	}
	proven := map[string]bool{}
	for _, one := range limitPlaces() {
		for _, name := range one.from {
			proven[name] = true
		}
	}
	found := map[string]bool{}
	for path, f := range everyFile(t) {
		if strings.HasPrefix(path, "internal/plan/") {
			continue // what is asked
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if n != nil && meetsALimit(n) {
					found[path+" "+fn.Name.Name] = true
				}
				return true
			})
		}
	}
	for place := range found {
		if !proven[place] && inTheirPlace[place] == "" && learnsOfALimit[place] == "" {
			t.Errorf("PAY-R23 %s asks whether a limit is met, and nothing says what it does then: have it ask the one part for what it says, and add where it is met to limitPlaces", place)
		}
	}
	for place, why := range learnsOfALimit {
		if !found[place] {
			t.Errorf("%s asks nothing of the kind any more: take it off the list (%s)", place, why)
		}
	}
}

// TestWhatToDoAboutALimitIsWrittenOnce: the words for an owner, and those for anybody else, stand
// in one place each, for the pages, the emails and the agents.
func TestWhatToDoAboutALimitIsWrittenOnce(t *testing.T) { // PAY-R23, PAY-AC40
	t.Parallel()
	for _, words := range []string{seePlans, askUs, "can change the plan"} {
		var stands []string
		for path, f := range everyFile(t) {
			for name, texts := range textsOf(f) {
				for _, text := range texts {
					// An owner is told when they can do it again: no limit, and nobody else is named.
					if strings.Contains(strings.ReplaceAll(text, "You can change the plan again", ""), words) {
						stands = append(stands, path+" "+name)
					}
				}
			}
		}
		for text, name := range templateTexts(t) {
			if strings.Contains(text, words) {
				stands = append(stands, "templates/"+name)
			}
		}
		slices.Sort(stands)
		if len(stands) != 1 || !strings.HasPrefix(stands[0], "internal/handler/") {
			t.Errorf("PAY-R23 %q is written in %q, want one place of internal/handler that everything else asks", words, stands)
		}
	}
}

// textsOf are the texts of a file, by the function or the value they are written in.
func textsOf(f *ast.File) map[string][]string {
	all := map[string][]string{}
	add := func(name string, n ast.Node) {
		if texts := astcheck.Strings(n); len(texts) > 0 {
			all[name] = append(all[name], texts...)
		}
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			add(d.Name.Name, d)
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch spec := spec.(type) {
				case *ast.ValueSpec:
					add(spec.Names[0].Name, spec)
				case *ast.TypeSpec:
					add(spec.Name.Name, spec)
				}
			}
		}
	}
	return all
}

// templateTexts are the texts of the templates, each with the file it is in.
func templateTexts(t *testing.T) map[string]string {
	t.Helper()
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil || len(names) < 20 {
		t.Fatalf("%d templates, %v", len(names), err)
	}
	all := map[string]string{}
	for _, name := range names {
		source, err := fs.ReadFile(templateFS, name)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range astcheck.InTemplate(string(source)) {
			all[strings.TrimSpace(text)] = strings.TrimPrefix(name, "templates/")
		}
	}
	return all
}

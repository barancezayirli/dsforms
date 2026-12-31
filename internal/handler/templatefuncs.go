package handler

import (
	"fmt"
	"html"
	"html/template"
	"regexp"
	"strings"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/redact"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/setup"
)

// TemplatePartials are the shared template files every page is parsed with,
// beside its own: the icon sprite, the access-fields block the API token form
// and the OAuth consent page both render, and the shared parts. One list, read by main.go and
// by the test harness, for the reason TemplateFuncs is one map.
var TemplatePartials = []string{"icons.html", "icons_hosted.html", "access_fields.html", "waitlist_fields.html", "delete_fields.html", "parts.html"}

// TemplateFuncs is the function map every template set is parsed with.
//
// It lives here, in one place, because there used to be five: the production map
// in main.go, one full copy of it in templates_test.go, and three single-entry
// stubs. The full copy is the dangerous one — a function added to production and
// not to it leaves the golden page tests rendering a template set that is not
// the one that ships, green while asserting nothing about the real pages. The
// stubs carry the opposite risk, a test template calling a function the harness
// never registered. TestTemplateFuncMapHasOneDefinition keeps it at one.
//
// The chart geometry entries exist so a viewBox in the markup can never drift
// from the coordinate space the paths in this package were generated in, and
// minPassword exists for the same reason one step further out: the account and
// new-user pages used to state a minimum as a hard-coded number, and it was
// wrong — the templates promised 12 while the store enforced none, then 8. A
// rule stated in two places is a rule that will disagree with itself.
func TemplateFuncs() template.FuncMap {
	return template.FuncMap{
		"dict": dict,
		// The page of a failure is given no data that says whose program it is. The hosted
		// service answers this itself (asOnTheService).
		"onService": func() bool { return false },
		"pct":       Percent,
		// inPasted escapes a value for an attribute of code that is shown to be
		// copied. The page escapes the whole again, so pasting gives the value.
		"inPasted":         html.EscapeString,
		"FormSparkViewBox": FormSparkViewBox,
		"ChartViewBox":     ChartViewBox,
		"BarWidth":         BarWidth,
		"ruleIcon":         RuleIcon,
		"ruleLabel":        screen.RuleLabel,
		"initial":          Initial,
		"isolate":          isolate,
		"breakable":        breakable,
		"withMarks":        withMarks,
		"payShut":          PayShut,
		"linkStops":        LinkStops,
		"unmarked":         unmarked,
		"breakBeforeAt":    breakBeforeAt,
		"breakAddress":     breakAddress,
		"readableEmail":    setup.ReadableEmail,
		// A listing row asks only whether to show a badge, so it gets the
		// cheap answer from the same package that gives the detailed one.
		"hasHidden": redact.Any,
		// Who sent a message, and how to answer them: one rule for every page.
		"count":       sender.Count,
		"minPassword": func() int { return access.MinPasswordLength },
		"passwordHint": func() string {
			return fmt.Sprintf("At least %d characters.", access.MinPasswordLength)
		},
		"legalPages":     func() []Piece { return legalPages },
		"tooManyTries":   func() string { return TooManyTries },
		"signInTries":    func() int { return SignInTries },
		"lockoutMinutes": func() int { return int(SignInLockout.Minutes()) },
	}
}

// legalPages are the legal pages of the hosted service, for a page of the app that leads to
// them. They stand below no organization, so their addresses have no root before them.
var legalPages = []Piece{
	{Text: "Terms", Href: "/terms"}, {Text: "Privacy", Href: "/privacy"},
	{Text: "Acceptable use", Href: "/acceptable-use"}, {Text: "Who is responsible for the data", Short: "Who is responsible", Href: "/data"},
}

// dict makes the values a shared part is given: names and values in turn.
func dict(pairs ...any) (map[string]any, error) {
	if len(pairs)%2 != 0 {
		return nil, fmt.Errorf("dict: %d values, want names and values in turn", len(pairs))
	}
	out := make(map[string]any, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		name, ok := pairs[i].(string)
		if !ok {
			return nil, fmt.Errorf("dict: a name is a %T, want text", pairs[i])
		}
		out[name] = pairs[i+1]
	}
	return out, nil
}

// breakable is a text for a page on which an address in it may go on to the next
// line after its "@" and after each of its dots. <wbr> is not copied with the text.
// A text without an "@" is given back as it is, for the template to escape as it
// does any other.
func breakable(typed string) any {
	if !strings.Contains(typed, "@") {
		return typed
	}
	// Escaped here, and only then given the one element of ours.
	return template.HTML(anAddress.ReplaceAllStringFunc(template.HTMLEscapeString(typed), func(address string) string {
		return strings.ReplaceAll(dotInside.ReplaceAllString(address, ".<wbr>$1"), "@", "@<wbr>")
	}))
}

// anAddress is a word with an "@", and dotInside a dot with more of the word after it.
var (
	anAddress = regexp.MustCompile(`\S*@\S*`)
	dotInside = regexp.MustCompile(`\.([^.,;:!?&)\x{2069}])`)
)

// breakBeforeAt is breakable for an address that stays on one line but for one place:
// before its "@".
func breakBeforeAt(address string) template.HTML {
	// Escaped here, and only then given the one element of ours.
	return template.HTML(strings.ReplaceAll(template.HTMLEscapeString(address), "@", "<wbr>@"))
}

// breakAddress is breakable for an address that is read whole: it may also go on after a "/",
// so that the name of its server stays in one piece.
func breakAddress(address string) template.HTML {
	// Escaped here, and only then given the one element of ours.
	return template.HTML(strings.NewReplacer("/", "/<wbr>", "@", "@<wbr>").Replace(template.HTMLEscapeString(address)))
}

// isolate sets a text that a person typed apart from the sentence around it, so
// that each keeps its own direction. It is for where no <bdi> can stand: an
// attribute, such as the words of a question.
// Signs of direction in the text are dropped, so that none reaches past it.
func isolate(typed string) string { return "\u2068" + turns.ReplaceAllString(typed, "") + "\u2069" }

// unmarked takes the marks of isolate out again, for where a text stands alone and no
// sentence is around it: the title of a tab.
func unmarked(text string) string { return turns.ReplaceAllString(text, "") }

// Isolate is isolate for a sentence that is made in Go.
func Isolate(typed string) string { return isolate(typed) }

// Unmarked is for a name that stands in a sentence which its own direction can't turn
// round, such as a heading that is found by its words: the signs of direction in it are
// dropped, and nothing is put round it.
func Unmarked(typed string) string { return unmarked(typed) }

// turns are the characters that change the direction of what comes after them.
var turns = regexp.MustCompile("[\u061C\u200E\u200F\u202A-\u202E\u2066-\u2069]")

// deleteTitle heads the question before the noun called name is deleted.
func deleteTitle(name, noun string) string {
	if name == "" {
		return "Delete this " + noun + "?"
	}
	return "Delete " + isolate(name) + "?"
}

// PayShut is said where Stripe did not open a page of its own, on a page or after a press.
func PayShut(nothingPaid bool) string {
	said := "The payment page does not open right now."
	if nothingPaid {
		said += " Nothing was paid."
	}
	return said + " Try again in a few minutes."
}

// LinkStops is what the question before a delete adds, where what is deleted has a link
// to a freebie that still works: it goes with the message. One sentence is true for one and for
// many, and where nobody ever got the key that was made for them.
func LinkStops(some bool) string {
	if !some {
		return ""
	}
	return " Any download link they got stops working, too."
}

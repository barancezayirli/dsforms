package handler

import (
	"fmt"
	"html"
	"html/template"
	"strings"

	"github.com/barancezayirli/formward/internal/redact"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// TemplatePartials are the shared template files every page is parsed with,
// beside its own: the icon sprite, the access-fields block the API token form
// and the OAuth consent page both render, and the shared parts. One list, read by main.go and
// by the test harness, for the reason TemplateFuncs is one map.
var TemplatePartials = []string{"icons.html", "access_fields.html", "waitlist_fields.html", "parts.html"}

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
		"add":  func(a, b int) int { return a + b },
		"sub":  func(a, b int) int { return a - b },
		"pct":  Percent,
		// inPasted escapes a value for an attribute of code that is shown to be
		// copied. The page escapes the whole again, so pasting gives the value.
		"inPasted":         html.EscapeString,
		"FormSparkViewBox": FormSparkViewBox,
		"ChartViewBox":     ChartViewBox,
		"BarWidth":         BarWidth,
		"ruleIcon":         RuleIcon,
		"ruleLabel":        RuleLabel,
		"initial":          Initial,
		"isolate":          isolate,
		"breakable":        breakable,
		// A listing row asks only whether to show a badge, so it gets the
		// cheap answer from the same package that gives the detailed one.
		"hasHidden": redact.Any,
		// Who sent a message, and how to answer them: one rule for every page.
		"sender":      sender.Label,
		"emailUnder":  sender.EmailUnder,
		"replyTo":     sender.ReplyTo,
		"preview":     sender.Preview,
		"minPassword": func() int { return store.MinPasswordLength },
	}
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
// line after its "@". <wbr> is not copied with the text.
func breakable(typed string) template.HTML {
	// Escaped here, and only then given the one element of ours.
	return template.HTML(strings.ReplaceAll(template.HTMLEscapeString(typed), "@", "@<wbr>"))
}

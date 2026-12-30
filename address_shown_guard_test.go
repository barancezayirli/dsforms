package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// That a page and a notice say an address of a form or a step as it is called: through readableAddress or
// readableEmail, which show a foreign letter as one (T58 of phase 5; TAG-AC9, design E9). It follows every
// such address through the program, by whichever helper it goes.

// asItIsTyped are the places that have such an address in its own letters, each with why nobody takes it for
// another there.
var asItIsTyped = map[string]string{
	"handler.stepFormData.Target": "the field that it is changed in",
	"handler.formEditData.Shown":  "what a save says again, on no page",
	"handler.owedEmail.to":        "whom an email goes to, on no page",
	"hosted.Background.failed":    "a count by address, on no page",
	"hosted.asked.key":            "what an address is known by, on no page",
	"hosted.asked.to":             "whom a link goes to, on no page",
	"hosted.emailSent.to":         "whom an email goes to, on no page",
	"hosted.unnamed.err":          "why an email did not go, for the log",
	"hosted.unnamed.said":         "why an email did not go, for the log",
}

func TestNoPageShowsAnAddressAsItIsTyped(t *testing.T) { // TAG-AC9, E9, T58
	t.Parallel()
	p := astcheck.Whole(t, ".")
	found := p.Filled(t,
		[]string{"store.Step.Target", "store.Run.Target", "store.Form.EmailTo", "store.Freebie.LinkWaits", "handler.Consent.Address", "setup.Step", "setup.Address"},
		[]string{"handler.readableAddress", "handler.readableEmail", "handler.otherLetters", "handler.shownAs", "handler.linkShownAs"})
	for where := range found {
		of, _, field := strings.Cut(where, ".")
		if field = strings.Count(where, ".") == 2; of != "handler" && of != "hosted" || !field && where != "handler.tell" {
			continue
		}
		if where != "handler.Consent.Address" && asItIsTyped[where] == "" {
			t.Errorf("T58 %s can have the address of a form or a step in its own letters: say it with readableAddress or readableEmail, or say here why nobody reads it", where)
		}
	}
	for where := range asItIsTyped {
		if !found[where] {
			t.Errorf("T58 %s has no such address any more: it needs no reason here", where)
		}
	}

	const step = "package fixture\nimport \"fmt\"\ntype step struct{ target string }\ntype page struct{ says string }\n" +
		"func readable(s string) string { return s + \".\" }\nfunc about(s string) string { return fmt.Sprintf(\"It goes to %s.\", s) }\n"
	for what, tc := range map[string]struct {
		code string
		want bool
	}{
		"as it is":                    {`func shows(s step) page { return page{says: s.target} }`, true},
		"in a sentence, by a helper":  {`func shows(s step) page { return page{says: about(s.target)} }`, true},
		"in a variable":               {`func shows(s step) (p page) { to := s.target; to += "!"; p.says = to; return p }`, true},
		"readable":                    {`func shows(s step) page { return page{says: readable(s.target)} }`, false},
		"readable, and in a sentence": {`func shows(s step) page { return page{says: about(readable(s.target))} }`, false},
		"whether there is one":        {`func shows(s step) (p page) { if s.target == "" { p.says = "None." }; return p }`, false},
	} {
		if got := p.Alone(t, step+tc.code).Filled(t, []string{"fixture.step.target"}, []string{"fixture.readable"})["fixture.page.says"]; got != tc.want {
			t.Errorf("T58 the guard finds an address %s: %v, want %v", what, got, tc.want)
		}
	}
}

var (
	actionsOfOne = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	// itsAddress is where an action has such an address, and notRead where nobody reads it for another one:
	// whether there is one, and the field that it is changed in.
	itsAddress = regexp.MustCompile(`\.(?:EmailTo|LinkWaits|Target)\b`)
	notRead    = regexp.MustCompile(`(?:\b(?:if|and|or|not)|"Value"|\breadable(?:Email|Address)) [$.\w]*\.(?:EmailTo|LinkWaits|Target)\b`)
)

func showsAnAddress(template string) (all []string) {
	for _, one := range actionsOfOne.FindAllString(template, -1) {
		if itsAddress.MatchString(notRead.ReplaceAllString(one, "")) {
			all = append(all, one)
		}
	}
	return all
}

func TestNoTemplateShowsAnAddressAsItIsTyped(t *testing.T) { // TAG-AC9, E9, T58
	t.Parallel()
	files, err := filepath.Glob("templates/*.html")
	if err != nil || len(files) == 0 {
		t.Fatalf("T58 there are no templates: %v", err)
	}
	seen := 0
	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		seen += len(itsAddress.FindAllString(string(text), -1))
		for _, one := range showsAnAddress(string(text)) {
			t.Errorf("T58 %s shows an address in its own letters: %s", file, one)
		}
	}
	if seen == 0 {
		t.Error("T58 no template has an address, so this looks for nothing")
	}
	for text, want := range map[string]bool{
		`{{.EmailTo}}`: true, `{{with .Form.EmailTo}}{{.}}{{end}}`: true, `{{breakAddress $.Step.Target}}`: true, `{{if .EmailTo}}{{.LinkWaits}}{{end}}`: true,
		`{{readableEmail .EmailTo}}`: false, `{{if .EmailTo}}x{{end}}`: false, `{{template "field" (dict "Value" .Form.EmailTo "Hint" "x")}}`: false, `{{.Targets}}`: false,
	} {
		if got := len(showsAnAddress(text)) > 0; got != want {
			t.Errorf("T58 %s is found: %v, want %v", text, got, want)
		}
	}
}

package handler

import (
	"bytes"
	"strings"
	"testing"
)

// A question names its other button, where "Cancel" would be read as the thing that is asked
// about: on the page of its own, and on the form that the box is fed by.
func TestTheOtherButtonOfAQuestionCanBeNamed(t *testing.T) { // PAY-AC25
	t.Parallel()
	templates := allTemplates(t)
	for no, want := range map[string]string{"": ">Cancel</a>", "Keep the plan": ">Keep the plan</a>"} {
		var page bytes.Buffer
		data := AskData{Question: Question{Title: "Cancel the plan?", Text: "t", Yes: "Cancel the plan", No: no}, Below: "plan/cancel", Back: "plan/payment"}
		if err := templates["ask.html"].ExecuteTemplate(&page, "base", data); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(page.String(), want) {
			t.Errorf("with %q the page has no %q", no, want)
		}
	}
}

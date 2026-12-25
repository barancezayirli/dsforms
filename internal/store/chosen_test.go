package store

import (
	"slices"
	"strings"
	"testing"
)

// What a token, an app or a page is limited to, and what somebody sees of a form who may not
// change it.

// TestAFormThatIsNotThereIsNeverLeftOutOfAChoice: a token would be good for less than was asked
// for, or, with nothing left, for every form.
func TestAFormThatIsNotThereIsNeverLeftOutOfAChoice(t *testing.T) { // ORG-AC15, T15-AC2
	t.Parallel()
	forms := []FormSummary{{Form: Form{ID: "contact", Name: "Contact"}}, {Form: Form{ID: "orders", Name: "Orders"}}}
	for typed, want := range map[string]string{
		"":                          "",
		" , ":                       "",
		"orders":                    "orders",
		" orders ,contact,,orders ": "orders contact",
		"contact,nope":              "no form with id nope",
		"nope, gone ,orders":        "no form with id nope, gone",
		"Contact":                   "no form with id Contact",
	} {
		chosen, err := ChosenForms(forms, strings.Split(typed, ","))
		got := strings.Join(chosen, " ")
		if err != nil {
			if chosen != nil {
				t.Errorf("ORG-AC15 of %q it says %v, and gives %q all the same", typed, err, chosen)
			}
			got = err.Error()
		}
		if got != want {
			t.Errorf("ORG-AC15 of %q it says %q, want %q", typed, got, want)
		}
	}
	if chosen, err := ChosenForms(forms, nil); chosen == nil || len(chosen) != 0 || err != nil {
		t.Errorf("ORG-AC15 of none it gives %#v, %v; want none, and not nothing", chosen, err)
	}
	if names := FormNames(forms); len(names) != 2 || names["contact"] != "Contact" || names["orders"] != "Orders" {
		t.Errorf("T15-AC2 the names are %v", names)
	}
}

// TestTheAddressesOfAFormAreForWhoMayChangeIt: they work like passwords. Everything else stays,
// and so does the form that they were taken from.
func TestTheAddressesOfAFormAreForWhoMayChangeIt(t *testing.T) { // ORG-AC12, ORG-AC36
	t.Parallel()
	whole := Form{ID: "f", Name: "Contact", EmailTo: "ada@people.example", Redirect: "https://box.example/thanks",
		WebhookURL: "https://chat.example/secret", WebhookFormat: "slack", CreatedAt: noon, SpamThreshold: 7}
	was := whole
	got := whole.WithoutAddresses()
	want := was
	want.EmailTo, want.WebhookURL = "", ""
	if got != want || whole != was {
		t.Errorf("ORG-AC12 it is seen as %+v, want %+v; and the form is %+v", got, want, whole)
	}
}

// TestAFormatThatNobodyKnowsIsTheGenericOne, as an older version or a copy may have it.
func TestAFormatThatNobodyKnowsIsTheGenericOne(t *testing.T) { // T15-AC2
	t.Parallel()
	var got []string
	for _, kept := range []string{"slack", "discord", "generic", "", "Slack", "teams"} {
		got = append(got, Form{WebhookFormat: kept}.SentAs())
	}
	if want := []string{"slack", "discord", "generic", "generic", "generic", "generic"}; !slices.Equal(got, want) {
		t.Errorf("T15-AC2 they go out as %q, want %q", got, want)
	}
}

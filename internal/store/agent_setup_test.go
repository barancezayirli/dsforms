package store

import "testing"

// The link that a form gives already waits for nobody when an agent names it again, and what
// the page calls it is changed at once.
func TestALinkThatIsGivenAlreadyTakesItsNewName(t *testing.T) { // T54
	t.Parallel()
	w := aWorld(t)
	given := Freebie{FormID: "f2", Link: "https://shop.example/prices", Name: "Prices", Subject: "Yours", Text: "Here."}
	yes := func(bool, Freebie) error { return nil }
	if _, err := w.SetWaitingLink(given, yes); err != nil {
		t.Fatal(err)
	}
	waits, err := w.Freebie("f2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.TurnOnLink(waits); err != nil {
		t.Fatal(err)
	}
	given.Name = "The prices of this year"
	now, err := w.SetWaitingLink(given, yes)
	if err != nil || now.Name != given.Name || now.Link != given.Link || now.LinkWaits != "" {
		t.Errorf("it gives %q as %q, and %q waits (%v); want the link under its new name", now.Link, now.Name, now.LinkWaits, err)
	}
}

package store

import "testing"

// The link that a form gives already waits for nobody when an agent names it again, and keeps
// the name that it has.
func TestALinkThatIsGivenAlreadyKeepsItsName(t *testing.T) { // T54
	t.Parallel()
	w := aWorld(t)
	given := Freebie{FormID: "f2", Link: "https://shop.example/prices", Name: "Prices", Subject: "Yours", Text: "Here."}
	asked := func(_, asked Freebie) Freebie { return asked }
	if _, err := w.SetWaitingLink(given, asked); err != nil {
		t.Fatal(err)
	}
	waits, err := w.Freebie("f2")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.TurnOnLink(waits); err != nil {
		t.Fatal(err)
	}
	given.Name = "Another name"
	now, err := w.SetWaitingLink(given, asked)
	if err != nil || now.Name != "Prices" || now.Link != given.Link || now.LinkWaits != "" {
		t.Errorf("it gives %q as %q, and %q waits (%v); want the link under the name that it had", now.Link, now.Name, now.LinkWaits, err)
	}
}

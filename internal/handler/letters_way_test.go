package handler

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// TestTheDigestReadsFromLeftToRight where a form, or whoever wrote, has a name that is written from right to left.
func TestTheDigestReadsFromLeftToRight(t *testing.T) { // T10-S1, GRD-AC36
	t.Parallel()
	const form, who = "מאפייה 24!", "נועה 7!"
	s, box, d := digestFixture(t)
	if _, err := s.DB().Exec("UPDATE forms SET name = ? WHERE id = 'f1'", form); err != nil {
		t.Fatal(err)
	}
	hold(t, s, "h1", map[string]string{"name": who}, 6, time.Now().UTC(), "markup")
	e := digested(t, d, box)
	e.Says(t, who, form, "Link markup")
	e.RunsRight(t, "T10-S1", who)
}

// TestTheEmailWithAFreebieReadsFromLeftToRight: its button is our word and the owner's name for what is given.
func TestTheEmailWithAFreebieReadsFromLeftToRight(t *testing.T) { // T10-S1
	t.Parallel()
	const form, gift, wrote = "מאפייה 24!", "מתכון 7!", "כל טוב"
	for what, given := range map[string]store.Freebie{"a file": {Name: gift}, "a link": {Name: gift, Link: "https://shop.example/x"}} {
		subject, l := letter.ForFreebie("Boxworks", form, gift, wrote, letter.Link{Text: giftButton(given), URL: "https://forms.example/gift"}, letter.Person{Email: "ada@people.example"})
		text, html, err := letter.Render(l)
		if err != nil {
			t.Fatal(err)
		}
		page, err := postbox.Parse(html)
		if err != nil {
			t.Fatal(err)
		}
		postbox.Email{Subject: subject, Text: text, HTML: html, Page: page}.RunsRight(t, "T10-S1 "+what+":", gift, wrote)
	}
}

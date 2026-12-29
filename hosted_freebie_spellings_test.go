package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The few emails a day for one address (TestOneAddressGetsAFewEmailsADay) where its domain is typed in
// another way. A mail server may read letters and dots beyond ASCII as the plain ones, so every such
// spelling, with the same name before the "@", shares one count (lead, on ACT-R17).

// spelled are other ways to write a domain, for a mail server the same.
func spelled(domain string) (all []string) {
	wide, bold := func(r rune) rune {
		if r > ' ' && r <= '~' && r != '.' {
			return r + 0xfee0
		}
		return r
	}, func(r rune) rune {
		if r >= 'a' && r <= 'z' {
			return r - 'a' + '\U0001d41a'
		}
		return r
	}
	all = []string{strings.Map(wide, domain), strings.ToUpper(strings.Map(wide, domain)), strings.Map(bold, domain), domain[:3] + "\u00ad" + domain[3:], domain[:3] + "\u200b" + domain[3:]}
	for _, dot := range "\u3002\uff0e\uff61\u2024\ufe52" { // as sender.Dots has them
		all = append(all, strings.ReplaceAll(domain, ".", string(dot)), strings.ReplaceAll(strings.Map(wide, domain), ".", string(dot)))
	}
	return all
}

// aDomain are two domains, each in its plain spellings and in the others.
func aDomain() map[string]struct{ plain, others []string } {
	return map[string]struct{ plain, others []string }{
		"example.com": {[]string{"example.com", "EXAMPLE.com", "example.com.", "Example.Com", "example.com"}, spelled("example.com")},
		// Its plain spelling is the one that the internet asks for.
		"bücher.example": {[]string{"xn--bcher-kva.example", "XN--BCHER-KVA.example", "xn--bcher-kva.example.", "Xn--Bcher-Kva.Example", "xn--bcher-kva.example"},
			append([]string{"bücher.example", "BÜCHER.example", "bu\u0308cher.example", "bücher.example.", "Bücher.Example"}, spelled("bücher.example")...)},
	}
}

// TestAnotherSpellingOfADomainIsNoNewDay: all spellings together have at most one day's emails more
// than the plain one, of one organization and of all.
func TestAnotherSpellingOfADomainIsNoNewDay(t *testing.T) { // ACT-R17, E30
	t.Parallel()
	const ofOne, inAll = 3, 10
	asks := map[string]func(g *gifts, id, at, address string){
		"freebies": func(g *gifts, id, at, address string) {
			g.addsForm(id, store.Form{ID: at, Name: at})
			g.hosted.gives(id, at, "list.pdf", priceList)
			g.visitors++
			// One that the form does not take sends nothing.
			if _, a := fillsIn(g.t, g, 100+g.visitors, at, chrome, typedBy("Somebody", address).Encode()); a.status != http.StatusFound && a.status != http.StatusBadRequest {
				g.t.Fatalf("the form answers %d to %q", a.status, address)
			}
			g.settled()
		},
		"confirmations": func(g *gifts, id, at, address string) {
			g.addsWaitlist(id, store.Waitlist{ID: at, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
			g.visitors++
			writes(g.t, g, 100+g.visitors, "/w/"+at, asJSON, url.Values{"email": {address}}.Encode())
			g.settled()
		},
	}
	for what, ask := range asks {
		for name, domain := range aDomain() {
			t.Run(what+" to "+name, func(t *testing.T) {
				t.Parallel()
				g := givesByEmail(t)
				ids := []string{g.acme, g.box2(), g.organizationOf(g.mia, "Of Mia"), g.organizationOf(g.jon, "Of Jon")}
				for n, id := range ids {
					for i, one := range slices.Concat(domain.plain, domain.others) {
						ask(g, id, fmt.Sprintf("at-%d-%d", n, i), "stranger@"+one)
						if i == len(domain.plain)-1 && n == 0 {
							if got := emailsTo(g.box, "stranger@"); got != ofOne {
								t.Fatalf("ACT-R17 the plain spelling has %d emails of one organization, want %d", got, ofOne)
							}
						}
					}
					want := 2 * min((n+1)*ofOne, inAll)
					if got := emailsTo(g.box, "stranger@"); got > want {
						t.Fatalf("ACT-R17 after %d organizations all spellings together have %d emails today, want at most %d, twice what the plain one may have:\n%s", n+1, got, want, strings.Join(addressed(g.box, "stranger@"), "\n"))
					}
				}
			})
		}
	}
}

// addressed is whom each email to an address of this beginning went to.
func addressed(box *postbox.Box, begins string) (all []string) {
	for _, m := range box.Got() {
		if len(m.To) == 1 && strings.HasPrefix(strings.ToLower(m.To[0]), begins) {
			all = append(all, fmt.Sprintf("%+q", m.To[0]))
		}
	}
	return all
}

// TestTwoDomainsBeyondASCIIAreTwoPeople, who share that count and nothing else: each gets the freebie
// of the same form.
func TestTwoDomainsBeyondASCIIAreTwoPeople(t *testing.T) { // ACT-AC36, E30
	t.Parallel()
	both := []string{"ada@bücher.example", "ada@müller.example"}
	want := []string{`"ada@b\u00fccher.example"`, `"ada@m\u00fcller.example"`}
	h, i := givesByEmail(t), newGiving(t)
	for _, who := range slices.Concat(both, both) { // who asks again has it already
		h.asksOn("f1", "Ada", who)
		i.asks("Ada", who)
	}
	for where, box := range map[string]*postbox.Box{"on hosted": h.box, "on an install": i.box} {
		if got := addressed(box, "ada@"); !slices.Equal(got, want) {
			t.Errorf("ACT-AC36 %s the freebie went to %q, want one email to each of %q", where, got, want)
		}
	}
}

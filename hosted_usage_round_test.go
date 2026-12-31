package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
)

// TestAFullRoundOfUseSendsNothingOfAnybody is LCH-AC7: from the first page to the end of the account, with a word of its own in
// everything that somebody types and in every address that somebody opens. The made-up OpenPanel keeps every byte, the heads of
// each request too, and is searched for all of them, and for each id and secret that was made on the way.
func TestAFullRoundOfUseSendsNothingOfAnybody(t *testing.T) { // LCH-AC7, LCH-R6, LCH-R7, E14, E15
	t.Parallel()
	c := thatCounts(t)
	none := map[string]string{} // what is searched for, and what it is
	const email = "zzolive@zzpeople.example"
	reader := []string{"Referer", "https://zzshop.example/zzpage?zzquery=1#zzplace"}

	v := c.someoneAt("10.88.99.111", aPhone, "Referer", "https://ok-news.example/zzstory?zzquery=2")
	must(t, v.get("/?utm_campaign=zzcampaign"), http.StatusOK)
	must(t, v.get("/pricing?zzquery=3"), http.StatusOK)
	link := c.signsUpAt(v, email)
	none[secretOf(t, link)] = "the secret of the link to confirm"
	v = c.goesIn(v, email, link)
	number := c.lastVisit()
	none[c.acme], none[c.ada.ID] = "the id of the organization", "the id of the account"
	n := len(lettersTo(c.letters, email))
	v.asksForReset(email)
	reset := linkAt(t, c.site, mailTo(t, c.letters, email, n+1))
	none[secretOf(t, reset)] = "the secret of the link for a new password"
	v.get(reset)

	form := c.makesForm(v, "zzform")
	none[form] = "the id of a form"
	list := madeID(makes(v, "waitlist", "zzlist"))
	none[list] = "the id of a waitlist"
	visitor := c.someone(reader...)
	for _, path := range []string{"/f/" + form + "/form?zzquery=4", "/f/" + form + "/thanks", "/embed.js"} {
		if a := visitor.get(path); a.status >= 400 && !strings.Contains(path, "/form?") { // which is closed: nobody published it
			t.Errorf("%s is answered %d", path, a.status)
		}
	}
	fields := url.Values{"name": {"zzname"}, "email": {"zzvisitor@visitors.example"}, "message": {"zztext of a message"}}
	thanked(t, "a visitor", visitor.sends("/f/"+form+"?zzquery=5", chrome, urlencoded, fields.Encode()))
	thanked(t, "a sign-up", visitor.sends("/w/"+list, chrome, urlencoded, "email=zzwaits@visitors.example"))
	c.settled()
	c.in(c.acme, func(s *store.Store) {
		none[value(t, s.DB(), "SELECT id FROM submissions WHERE instr(data, 'zztext') > 0")] = "the id of a message"
	})

	guestLink := c.invited(c.letters, v, "zzguest@zzpeople.example", "admin")
	none[secretOf(t, guestLink)] = "the secret of an invite"
	guest := c.someone()
	guest.lands(guest.joinsBy(guest.opens(guestLink)))
	none[c.account("zzguest@zzpeople.example")] = "the id of the guest"

	c.buys(v, "small")
	none[c.subscription()["id"].(string)] = "the id of the subscription"
	token := c.token(c.ada, c.acme)
	none[token] = "the token of an agent"
	c.asks(token, "create_form", aQuote("zzquote"))
	c.asks(token, "list_forms", nil)
	c.upgrades(v, "big")
	c.goesDown(v, "small")
	c.goesTo(utc(time.April, 5, 12, 0))
	c.cancels(v)
	c.goesTo(utc(time.May, 5, 12, 0))
	c.areTold("LCH-AC7", "in a full round", signedUp, firstForm, firstOne, signedUp, startedSmall, changedBig, changedSmall, endedSmall)
	guest.root = v.root
	c.must(c.main.SetRole(c.acme, c.account("zzguest@zzpeople.example"), "owner", c.ada.ID))
	v.deletes(hers)
	c.isGone("LCH-AC7", email)

	all := c.came()
	c.mayAllBeSent()
	raw := c.sent()
	for word, what := range none {
		if len(word) < 4 {
			t.Fatalf("%s is %q, so this tests nothing", what, word)
		}
		if strings.Contains(raw, word) {
			t.Errorf("LCH-AC7 OpenPanel was sent %s, %q", what, word)
		}
	}
	for _, word := range []string{"zz", "Of zzolive", "10.88.99.111", "7258", hers, url.QueryEscape(hers), strings.Repeat("a", 32), "@", "utm_", "/o/", "/f/", "/w/", "/reset", "/invite", "/signup", "/admin", c.price["small"], c.product["small"], "1100", "profileId", "__ip", "__timestamp"} {
		for at := raw; ; {
			i := strings.Index(at, word)
			if i < 0 {
				break
			}
			t.Errorf("LCH-AC7 OpenPanel was sent %q: %.200q", word, at[max(0, i-60):])
			break
		}
	}
	// What it was sent is what it is for: the way of one person from a page to a plan.
	var way []string
	for _, one := range all {
		if one.Number == number {
			way = append(way, one.Name)
		}
	}
	if got, want := strings.Join(way, " "), "screen_view screen_view signed_up first_form first_message plan_started plan_changed plan_changed plan_ended"; got != want {
		t.Errorf("LCH-R6 the way of who came is %q, want %q", got, want)
	}
	if !strings.Contains(c.panel.Bytes(), usagetest.ID) || !strings.Contains(raw, "ok-news.example") {
		t.Error("the made-up OpenPanel does not keep what it is sent, so this tests nothing")
	}
}

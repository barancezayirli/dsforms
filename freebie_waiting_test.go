package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
)

// A link that an agent set as the freebie of a form waits until a person turns it on, and visitors get
// what the form gave before until then (T52 of phase 5; TAG-R6, design E9 and E12). No picture has it:
// what it says goes by those of a step that waits, in planning/design/batch-9. It is put there past the
// store, which has no other way to set one before the tools of the agents (T53).
//
//	/admin/forms/{form}/freebie             what is given, and the link that waits
//	/admin/forms/{form}/freebie/turn-on     what "Turn it on" sends, with what was shown
//	/admin/forms/{form}/freebie/turn-down   takes the link that waits away, and nothing else

const (
	oldGuide  = "https://boxworks.example/old-guide"
	newGuide  = "https://files.example.net/lists/2027?of=boxes&for=you#prices"
	untilYou  = "until you turn it on"
	dropIt    = "Remove this link" // beside the "Remove" of what is given now
	boxPrices = "Box prices"       // which visitors read for the new one
	itsHour   = "Dec 3, 10:15"     // when it was set
	goesToo   = "The link that waits is taken away too."
	turnOn    = itsFreebie + "/turn-on"
	turnDown  = itsFreebie + "/turn-down"
)

// linkWaits has an agent set a link for a form, which can give nothing yet.
func linkWaits(t *testing.T, s *store.Store, form, link string) {
	t.Helper()
	linkWaitsAs(t, s, form, link, boxPrices)
}

// linkWaitsAs is that with the name that visitors are to read, "" for none.
func linkWaitsAs(t *testing.T, s *store.Store, form, link, name string) {
	t.Helper()
	if _, err := s.DB().Exec(`INSERT INTO freebies (form_id, id, link, name, subject, body, since, link_waits, link_name, link_by, link_at)
		VALUES (?, ? || '-gift', '', '', 'Yours', 'Here', '2026-12-02 09:00:00', ?, ?, ?, '2026-12-03 10:15:00')
		ON CONFLICT (form_id) DO UPDATE SET link_waits = excluded.link_waits, link_name = excluded.link_name, link_by = excluded.link_by, link_at = excluded.link_at`, form, form, link, name, formBuilder); err != nil {
		t.Fatal(err)
	}
}

// waitsAt is the link of a form that waits, "" for none.
func waitsAt(t *testing.T, s *store.Store, form string) string {
	t.Helper()
	return value(t, s.DB(), "SELECT coalesce((SELECT link_waits FROM freebies WHERE form_id = ?), '')", form)
}

// givesFirst is what a form can give while a link waits.
var givesFirst = map[string]func(t *testing.T, s *store.Store){
	"nothing": func(*testing.T, *store.Store) {},
	"a link":  func(t *testing.T, s *store.Store) { givesLink(t, s, "f1", oldGuide, "The guide") },
	"a file":  func(t *testing.T, s *store.Store) { givesFile(t, s, "f1", "Price list.pdf", someBytes(3000)) },
}

// TestThePageOfTheFreebieHasTheLinkThatWaits, whole, with who set it, beside what is given now.
func TestThePageOfTheFreebieHasTheLinkThatWaits(t *testing.T) { // TAG-R6, E9, E12
	t.Parallel()
	for what, gives := range givesFirst {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouterWith(t, throughMail(t))
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			gives(t, s)
			v.get(itsFreebie) // with nothing that waits
			plainly(v.get(itsFreebie)).saysNone(t, "TAG-R6", untilYou, turnItOn)
			linkWaits(t, s, "f1", newGuide)
			page := plainly(must(t, v.get(itsFreebie), http.StatusOK))
			page.saysAll(t, "E12 "+what, newGuide, "Name on the page "+boxPrices, "Added by "+formBuilder, "When "+itsHour, untilYou)
			for name, to := range map[string]string{turnItOn: turnOn, dropIt: turnDown} {
				if on := page.buttonOf(name); on == nil || on.action != to || !strings.EqualFold(on.method, "post") {
					t.Errorf("E12 %q sends %+v, want a post to %s; the buttons are %q", name, on, to, buttonsOf(mainOf(page)))
				}
			}
			switch what {
			case "nothing":
				page.saysNone(t, "E12 with nothing given yet", "The visitor gets it", "0 MB", "0 KB", "0 bytes")
				if a := v.get(itsFreebie + "?file=1"); a.status != http.StatusNotFound {
					t.Errorf("E12 the file of a form that gives none: %d, want 404", a.status)
				}
				if a := v.get(itsFreebie + "?see=1"); a.status >= 500 || strings.Contains(a.words, hereItIs) {
					t.Errorf("E12 what a visitor sees of nothing: %d, %q", a.status, a.words)
				}
			case "a link":
				if !slices.ContainsFunc(page.elements, func(el element) bool { return el.attr("name") == "link" && el.attr("value") == oldGuide }) {
					t.Error("E12 the link that is given does not stand in its field any more")
				}
			case "a file":
				page.saysAll(t, "E12 "+what, "Price list.pdf", "The visitor gets it on the thank-you page and by email.")
			}
		})
	}
}

// TestALinkWithoutANameSaysSo: visitors read its address then, and not the name of what is given now. A file from
// elsewhere can lack the time as well.
func TestALinkWithoutANameSaysSo(t *testing.T) { // TAG-R6, E9, E12
	t.Parallel()
	for what, gives := range givesFirst {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			gives(t, s)
			linkWaitsAs(t, s, "f1", newGuide, "")
			if _, err := s.DB().Exec("UPDATE freebies SET link_at = ''"); err != nil {
				t.Fatal(err)
			}
			page := plainly(must(t, v.get(itsFreebie), http.StatusOK))
			page.saysAll(t, "E12 "+what, newGuide, "Added by "+formBuilder)
			for _, never := range []string{"Name on the page The guide", "Name on the page Price list", "Jan 1, 00:00", "When Added", "When Turn"} {
				if strings.Contains(page.reads(), never) {
					t.Errorf("E12 a link without a name says %q: %.500q", never, mainOf(page).reads())
				}
			}
			v.lands(v.press(page, turnItOn, nil))
			if f, err := s.Freebie("f1"); err != nil || f.Link != newGuide || f.Name != "" {
				t.Errorf("E12 it gives %+v, %v; want the link, called by its address", f, err)
			}
			if _, _, at := isGiven(t, r, 1, "f1", "name=Ada&message=boxes"); strings.Contains(at.words, "The guide") || strings.Contains(at.words, "Price list") || !slices.Contains(hrefsOf(at), newGuide) {
				t.Errorf("E12 a visitor reads the name of what was given before: %q", at.words)
			}
		})
	}
}

// TestRemovingAFreebieTakesTheLinkThatWaits, and says so before.
func TestRemovingAFreebieTakesTheLinkThatWaits(t *testing.T) { // TAG-R6, E12
	t.Parallel()
	for what, gives := range givesFirst {
		if what == "nothing" { // which can't be removed
			continue
		}
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			gives(t, s)
			asked := func() (page answer, text string) {
				page = v.get(itsFreebie)
				remove := page.buttonOf("Remove")
				if remove == nil {
					t.Fatalf("ACT-AC34 the page has the buttons %q", buttonsOf(mainOf(page)))
				}
				_, text = questionBefore(page, remove.action)
				return page, text
			}
			if _, text := asked(); strings.Contains(text, "waits") || !strings.Contains(text, "no longer get it") {
				t.Errorf("E12 with none that waits it is asked %q", text)
			}
			linkWaits(t, s, "f1", newGuide)
			page, text := asked()
			if !strings.Contains(text, "no longer get it") || strings.Count(text, goesToo) != 1 {
				t.Errorf("E12 it is asked %q, want %q in it", text, goesToo)
			}
			v.lands(v.press(page, "Remove", nil))
			if now := plainly(v.get(itsFreebie)); givenBy(t, s, "f1") != "none" || waitsAt(t, s, "f1") != "" || now.buttonOf(turnItOn) != nil {
				t.Errorf("E12 removed, the form gives %.100q, and %q waits", givenBy(t, s, "f1"), waitsAt(t, s, "f1"))
			}
		})
	}
}

// TestAFalseLinkIsReadAsOne, as the address of a step is.
func TestAFalseLinkIsReadAsOne(t *testing.T) { // TAG-AC9, E9
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	for _, tc := range foreign {
		if _, link, _ := strings.Cut(tc.step, " "); tc.host != "" {
			linkWaits(t, s, "f1", link)
			page := plainly(v.get(itsFreebie))
			if !strings.Contains(page.reads(), tc.reads) {
				t.Errorf("E9 the page does not say %q: %.600q", tc.reads, mainOf(page).reads())
			}
			saysNoneOf(t, "the page", link, mainOf(page))
		}
	}
}

// TestVisitorsGetTheOldOneUntilTheClick, and the new one from then on.
func TestVisitorsGetTheOldOneUntilTheClick(t *testing.T) { // TAG-R6, E12
	t.Parallel()
	for what, gives := range givesFirst {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			owner := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			gives(t, s)
			linkWaits(t, s, "f1", newGuide)
			was := givenBy(t, s, "f1")
			page := owner.get(itsFreebie)

			const typed = "name=Ada&message=boxes"
			var first *visitor
			var kept string
			if what == "nothing" {
				v, a := fillsIn(t, r, 1, "f1", chrome, typed)
				if key := freebieKeyOf(t, "TAG-R6 nothing is given yet", a.to); key != "" {
					t.Errorf("E12 a visitor has a key of a freebie that waits, and lands on %q", a.to)
				}
				isPlain(t, "TAG-R6 nothing is given yet", v.get(a.to), false)
			} else {
				var at answer
				first, kept, at = isGiven(t, r, 1, "f1", typed)
				if strings.Contains(at.body, "files.example.net") || what == "a link" && !slices.Contains(hrefsOf(at), oldGuide) {
					t.Errorf("E12 while a link waits, a visitor gets %q", hrefsOf(at))
				}
			}
			if givenBy(t, s, "f1") != was {
				t.Errorf("E12 while a link waits, the form gives another")
			}

			done := plainly(owner.lands(owner.press(page, turnItOn, nil)))
			if !strings.Contains(notices(done), itIsOn) || done.path != itsFreebie || done.buttonOf(turnItOn) != nil || waitsAt(t, s, "f1") != "" {
				t.Errorf("TAG-R6 turned on, %s says %q, and %q waits", done.path, notices(done), waitsAt(t, s, "f1"))
			}
			_, _, at := isGiven(t, r, 2, "f1", typed)
			if !slices.Contains(hrefsOf(at), newGuide) || !strings.Contains(at.words, boxPrices) || strings.Contains(at.words, "The guide") {
				t.Errorf("TAG-R6 turned on, a visitor gets %q, and reads %q", hrefsOf(at), at.words)
			}
			if first != nil { // as whenever a freebie is replaced
				if again := first.get(kept); !slices.Contains(hrefsOf(again), newGuide) || slices.Contains(hrefsOf(again), oldGuide) {
					t.Errorf("E12 whoever got the old one finds %q", hrefsOf(again))
				}
			}
		})
	}
}

// hrefsOf is where the links of a page lead.
func hrefsOf(a answer) (all []string) {
	for _, el := range a.elements {
		if el.name == "a" {
			all = append(all, el.attr("href"))
		}
	}
	return all
}

// TestOnlyTheLinkThatWasShownIsGiven: neither one that came since, nor by another button, nor by what a
// program makes up.
func TestOnlyTheLinkThatWasShownIsGiven(t *testing.T) { // TAG-R6, E9, E12
	t.Parallel()
	const newer = "https://files.example.net/newer"
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	givesLink(t, s, "f1", oldGuide, "The guide")
	linkWaits(t, s, "f2", newer+"/2")
	linkWaits(t, s, "f1", newGuide)
	was := givenBy(t, s, "f1")
	page := v.get(itsFreebie)
	path, sent := v.fills(page, turnItOn, nil)
	linkWaits(t, s, "f1", newer)
	stays := func(what string, a answer) {
		t.Helper()
		if givenBy(t, s, "f1") != was || waitsAt(t, s, "f1") != newer || a.status >= 500 || strings.Contains(notices(a), itIsOn) {
			t.Errorf("TAG-R6 %s: %d, the page says %q, it gives %.200q, and %q waits", what, a.status, notices(a), givenBy(t, s, "f1"), waitsAt(t, s, "f1"))
		}
	}
	a := plainly(v.lands(v.post(path, sent)))
	stays("changed since it was shown", a)
	a.saysAll(t, "TAG-R6 the new one is shown first", newer)
	if !saysChanged.MatchString(notices(a)) || a.buttonOf(turnItOn) == nil {
		t.Errorf("TAG-R6 changed since, the page says %q, with the buttons %q", notices(a), buttonsOf(mainOf(a)))
	}
	other := url.Values{}
	for name := range sent {
		other.Set(name, "zz")
	}
	stays("with nothing that was shown", v.lands(v.post(path, nil)))
	stays("with other words", v.lands(v.post(path, other)))
	stays("opened by its address", v.lands(v.get(path+"?"+sent.Encode())))
	// Saved as it stands: what the person gives stays, and so does what waits.
	v.lands(v.saves(itsFreebie, urlencoded, strings.NewReader(url.Values{"give": {"link"}, "link": {oldGuide}, "link_name": {"The guide"}, "subject": {"Your freebie"}, "text": {"Hello"}}.Encode())))
	stays("the page is saved", v.get(itsFreebie))

	v.lands(v.press(a, turnItOn, nil))
	if f, err := s.Freebie("f1"); err != nil || f.Link != newer || f.Name != boxPrices || f.Subject != "Your freebie" {
		t.Errorf("TAG-R6 pressed on the page that shows it, the form gives %+v, %v", f, err)
	}
	if waitsAt(t, s, "f2") == "" {
		t.Error("TAG-R6 the link of another form waits no more")
	}
}

// TestALinkIsTurnedOnWhateverItsNameHas: a browser sends every line break as two signs, which is no change of
// it. Such a name can come with a file from elsewhere.
func TestALinkIsTurnedOnWhateverItsNameHas(t *testing.T) { // TAG-R6, E9, T58
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	for _, name := range []string{"Box\nprices", "Box\r\nprices", "Box\rprices", "Box\tprices\u2028", `"Box" 'prices' <b>&amp;`} {
		linkWaitsAs(t, s, "f1", newGuide, name)
		path, sent := v.fills(v.get(itsFreebie), turnItOn, nil)
		for field, all := range sent {
			for i, one := range all {
				one = strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(one)
				sent[field][i] = strings.ReplaceAll(one, "\n", "\r\n")
			}
		}
		a := v.lands(v.post(path, sent))
		if f, err := s.Freebie("f1"); err != nil || f.Link != newGuide || f.Name != name || f.LinkWaits != "" || !strings.Contains(notices(a), itIsOn) {
			t.Errorf("TAG-R6 with the name %+q the page says %q, and the form gives %+v, %v", name, notices(a), f, err)
		}
	}
}

// TestALinkWithAnotherNameIsShownFirst: the name is what visitors are to believe of it.
func TestALinkWithAnotherNameIsShownFirst(t *testing.T) { // TAG-R6, E9
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	givesLink(t, s, "f1", oldGuide, "The guide")
	linkWaits(t, s, "f1", newGuide)
	page, was := v.get(itsFreebie), givenBy(t, s, "f1")
	linkWaitsAs(t, s, "f1", newGuide, "Your bank")
	a := plainly(v.lands(v.press(page, turnItOn, nil)))
	if givenBy(t, s, "f1") != was || !saysChanged.MatchString(notices(a)) || !strings.Contains(a.reads(), "Name on the page Your bank") {
		t.Errorf("TAG-R6 with another name since, the page says %q, and the form gives %q: %.400q", notices(a), givenBy(t, s, "f1"), mainOf(a).reads())
	}
	v.lands(v.press(a, turnItOn, nil))
	if f, err := s.Freebie("f1"); err != nil || f.Link != newGuide || f.Name != "Your bank" {
		t.Errorf("TAG-R6 pressed on the page that shows it, the form gives %+v, %v", f, err)
	}
}

// TestALinkIsTurnedOnWithTheEmailThatWasShown: an agent can write the subject and the text again while its link waits.
// The page shows both, whatever the form gives now, and a person who pressed on others is shown the new ones first.
func TestALinkIsTurnedOnWithTheEmailThatWasShown(t *testing.T) { // TAG-R6, E9, E12, T58
	t.Parallel()
	for what, gives := range givesFirst {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			gives(t, s)
			linkWaits(t, s, "f1", newGuide)
			writes := func(subject, text string) {
				if _, err := s.DB().Exec("UPDATE freebies SET subject = ?, body = ? WHERE form_id = 'f1'", subject, text); err != nil {
					t.Fatal(err)
				}
			}
			writes("Your <b>prices</b>", "Hi {{name}},\n\nhere they are.")
			shows := func(a answer, subject, text string) {
				t.Helper()
				if reads := plainly(a).reads(); !strings.Contains(reads, "Subject "+subject+" Text of the email "+text) {
					t.Errorf("E9 the page does not say the subject %q and the text %q: %.600q", subject, text, mainOf(plainly(a)).reads())
				}
			}
			page := v.get(itsFreebie)
			shows(page, "Your <b>prices</b>", "Hi {{name}}, here they are.")
			for _, now := range [][2]string{{"Your bank", "Hi {{name}},\n\nhere they are."}, {"Your bank", "Hi {{name}}, your bank wrote."}} {
				writes(now[0], now[1])
				was := givenBy(t, s, "f1")
				a := v.lands(v.press(page, turnItOn, nil))
				if givenBy(t, s, "f1") != was || waitsAt(t, s, "f1") != newGuide || !saysChanged.MatchString(notices(a)) || !strings.Contains(notices(a), "email") {
					t.Errorf("TAG-R6 with another email since, the page says %q, the form gives %.200q, and %q waits", notices(a), givenBy(t, s, "f1"), waitsAt(t, s, "f1"))
				}
				shows(a, now[0], strings.Join(strings.Fields(now[1]), " "))
				page = a
			}
			v.lands(v.press(page, turnItOn, nil))
			if f, err := s.Freebie("f1"); err != nil || f.Link != newGuide || f.Subject != "Your bank" || f.Text != "Hi {{name}}, your bank wrote." {
				t.Errorf("TAG-R6 pressed on the page that shows it, the form gives %+v, %v", f, err)
			}
		})
	}
}

// TestASecondPressOnALinkChangesNothing, also once its owner has another freebie, or none, or no form.
func TestASecondPressOnALinkChangesNothing(t *testing.T) { // TAG-AC9, TAG-R6, E12
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	linkWaits(t, s, "f1", newGuide)
	page := v.get(itsFreebie)
	v.lands(v.press(page, turnItOn, nil))
	for what, does := range map[string]func(){
		"on already":     func() {},
		"another by now": func() { givesLink(t, s, "f1", oldGuide, "The guide") },
		"none by now": func() {
			if err := s.RemoveFreebie("f1"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		givesLink(t, s, "f1", newGuide, "")
		does()
		was := givenBy(t, s, "f1")
		a := v.lands(v.press(page, turnItOn, nil))
		if givenBy(t, s, "f1") != was || a.status >= 500 || what != "on already" && strings.Contains(notices(a), itIsOn) {
			t.Errorf("TAG-R6 pressed on an old page, %s: %d, %q, and the form gives %q, gave %q", what, a.status, notices(a), givenBy(t, s, "f1"), was)
		}
	}
	if err := s.DeleteForm("f1"); err != nil {
		t.Fatal(err)
	}
	if a := v.press(page, turnItOn, nil); a.status != http.StatusNotFound {
		t.Errorf("TAG-AC9 its form is gone: %d, want 404", a.status)
	}
}

// TestTwoTurnALinkOnAtOnce, on two pages: it is given, once, and nobody is told that it was changed.
func TestTwoTurnALinkOnAtOnce(t *testing.T) { // TAG-AC9
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	other := v.twin()
	for n := range 10 {
		form := fmt.Sprint("f", n)
		aForm(t, s, form, "Quote request")
		linkWaits(t, s, form, newGuide)
		at := "/admin/forms/" + form + "/freebie"
		var all sync.WaitGroup
		var got [2]answer
		pages := [2]answer{v.get(at), other.get(at)}
		for i, who := range []*visitor{v, other} {
			path, sends := who.fills(pages[i], turnItOn, nil)
			all.Go(func() { got[i] = who.post(path, sends) })
		}
		all.Wait()
		for i, who := range []*visitor{v, other} {
			if a := who.lands(got[i]); a.status != http.StatusOK || saysChanged.MatchString(notices(a)) {
				t.Errorf("TAG-AC9 one of the two is answered %d, %q", a.status, notices(a))
			}
		}
		if f, err := s.Freebie(form); err != nil || f.Link != newGuide || f.LinkWaits != "" {
			t.Fatalf("TAG-AC9 after two at once the form gives %+v, %v", f, err)
		}
	}
}

// TestAPersonSaysNoToALink: what the form gives stays.
func TestAPersonSaysNoToALink(t *testing.T) { // TAG-R6, E9, E12
	t.Parallel()
	for what, gives := range givesFirst {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			v := admin(t, r)
			aForm(t, s, "f1", "Quote request")
			gives(t, s)
			was := givenBy(t, s, "f1")
			linkWaits(t, s, "f1", newGuide)
			page := v.get(itsFreebie)
			a := v.press(page, dropIt, nil)
			// Where nothing is given nothing stays, and the question does not say that something does.
			_, box := questionBefore(page, turnDown)
			stays, says := "What the form gives now stays.", "The form gives nothing until you add a freebie."
			if what == "nothing" {
				stays, says = says, stays
			}
			for where, text := range map[string]string{"the box": box, "the page that asks": mainOf(plainly(a)).reads()} {
				if !strings.Contains(text, stays) || strings.Contains(text, says) {
					t.Errorf("E12 %s says %q, want %q in it", where, text, stays)
				}
			}
			if a.to == "" { // it may ask first
				yes := buttonsOf(mainOf(a))
				if len(yes) != 1 {
					t.Fatalf("E12 the page that asks first has the buttons %q", yes)
				}
				a = v.press(mainOf(a), yes[0], nil)
			}
			a = v.lands(a)
			if givenBy(t, s, "f1") != was || waitsAt(t, s, "f1") != "" || a.path != itsFreebie || notices(a) == "" || a.buttonOf(turnItOn) != nil {
				t.Errorf("E12 said no, %s says %q; the form gives %.200q, gave %.200q, and %q waits", a.path, notices(a), givenBy(t, s, "f1"), was, waitsAt(t, s, "f1"))
			}
			// Again, and turned on, on the page that is still open.
			for _, button := range []string{dropIt, turnItOn} {
				path, form := v.fills(page, button, nil)
				form.Del("ask") // as the question is answered
				a := v.lands(v.post(path, form))
				if givenBy(t, s, "f1") != was || a.status != http.StatusOK || strings.Contains(notices(a), itIsOn) {
					t.Errorf("E12 said no before, and %q is pressed: %d, %q, and the form gives %.200q", button, a.status, notices(a), givenBy(t, s, "f1"))
				}
			}
		})
	}
}

// TestALinkIsOnOrThePageSaysThatItIsNot, whichever query is refused.
func TestALinkIsOnOrThePageSaysThatItIsNot(t *testing.T) { // TAG-R6, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	v := admin(t, r)
	aForm(t, s, "f1", "Quote request")
	givesFile(t, s, "f1", "Price list.pdf", someBytes(3000))
	linkWaits(t, s, "f1", newGuide)
	page := v.get(itsFreebie)
	for _, does := range []string{"CREATE TABLE kept AS SELECT * FROM freebies", "CREATE TABLE kept_files AS SELECT * FROM freebie_files"} {
		if _, err := s.DB().Exec(does); err != nil {
			t.Fatal(err)
		}
	}
	was := givenBy(t, s, "f1")
	q := watchQueries(t, s)
	for _, button := range []string{turnItOn, dropIt} {
		path, form := v.fills(page, button, nil)
		form.Del("ask")
		q.eachRefused(v, func() answer { return v.post(path, form) }, func(where string, a answer) {
			q.Unwatched(func() {
				gives, waits := givenBy(t, s, "f1"), waitsAt(t, s, "f1")
				changed, half := gives != was || waits == "", false
				if button == turnItOn {
					half = (gives == was) != (waits != "") || changed && !strings.Contains(gives, newGuide)
				} else {
					half = gives != was
				}
				at := v.lands(a)
				if half || strings.Contains(notices(at), itIsOn) && !changed || !changed && a.status < 500 && notices(at) == "" {
					t.Errorf("TAG-R6 %s, %q: %d, the page says %q, the form gives %.100q, and %q waits", where, button, a.status, notices(at), gives, waits)
				}
				if changed {
					if _, err := s.DB().Exec("DELETE FROM freebies; DELETE FROM freebie_files; INSERT INTO freebies SELECT * FROM kept; INSERT INTO freebie_files SELECT * FROM kept_files"); err != nil {
						t.Fatal(err)
					}
				}
			})
		})
		if _, err := s.DB().Exec("DELETE FROM freebies; DELETE FROM freebie_files; INSERT INTO freebies SELECT * FROM kept; INSERT INTO freebie_files SELECT * FROM kept_files"); err != nil {
			t.Fatal(err)
		}
	}
	unread := regexp.MustCompile(`(?i)can't be read|may be wrong`)
	q.eachRefused(v, func() answer { return v.get(itsFreebie) }, func(where string, a answer) {
		if a.status == http.StatusOK && !strings.Contains(a.words, newGuide) && !unread.MatchString(a.words) {
			t.Errorf("GRD-D22 %s: the page has no link that waits, and does not say that something can't be read: %.400q", where, mainOf(a).words)
		}
	})
}

package main

import (
	"cmp"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// The page of a freebie as a browser sends it: every field of the form in its order, with the file
// before the link and the words of the email, whatever is chosen (T41 of phase 4).

// asOnThePage is that page with a file of so many bytes, and what somebody typed.
func asOnThePage(t *testing.T, give, name string, n int64, link, called, subject, words string) *feed {
	t.Helper()
	head, tail := around(chosen("file", name, ""), text("give", give))
	_, after := inParts(text("link", link), text("link_name", called), text("subject", subject), text("text", words))
	return everyByte(t, head, n, strings.Split(tail, "--"+boundary)[0]+after)
}

// isAtField says whether a page marks a field as wrong.
func isAtField(a answer, name string) bool {
	return slices.ContainsFunc(a.elements, func(el element) bool {
		return el.attr("name") == name && el.attr("aria-invalid") == "true" && el.attr("aria-describedby") != ""
	})
}

const brokeOff = `(?i)\b(broke|broken) off\b|\btook too long\b`

// didNotArrive is said where the file was so long that what stands behind it was not read.
const didNotArrive = "The file was too large to be sent along, so nothing was saved, and what you typed did not arrive."

// TestALinkIsSavedWithAFileThatIsStillChosen: somebody chose a file, and then gives a link. The
// file counts for nothing. Where it is so long that not all that comes after it is read, the page
// has what did come and says nothing of an upload that broke off.
func TestALinkIsSavedWithAFileThatIsStillChosen(t *testing.T) { // ACT-AC32, design E34, form.freebie.link
	t.Parallel()
	const link = "https://boxworks.example/guide"
	for _, mega := range []int64{1, 12, 39, 41, 50} {
		for _, first := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d MB, with a freebie from before: %v", mega, first), func(t *testing.T) {
				t.Parallel()
				r, s := testRouter(t)
				aForm(t, s, "f1", "Contact")
				if first {
					givesFile(t, s, "f1", "old.pdf", []byte("a list"))
				}
				before := givenBy(t, s, "f1")
				body := asOnThePage(t, "link", "big.pdf", mega<<20, link, "The guide", "My words", "My text")
				a := admin(t, r).saves(itsFreebie, inPartsType, body)
				now := givenBy(t, s, "f1")
				if a.status == http.StatusFound {
					if want := "The guide|" + link + "|My words|My text|"; now != want {
						t.Errorf("ACT-AC32 it is saved, and the form gives %.200q, want %q", now, want)
					}
					return
				}
				if mega < 40 {
					t.Fatalf("ACT-AC32 it is answered %d %q, want it saved", a.status, mainOf(a).words)
				}
				if now != before {
					t.Errorf("ACT-AC32 it is not saved, and the form gives %.200q now", now)
				}
				if a.status >= 500 || !strings.Contains(a.body, "</html>") {
					t.Fatalf("ACT-AC32 it is answered %d, want the page", a.status)
				}
				if said := regexp.MustCompile(brokeOff).FindString(a.words); said != "" {
					t.Errorf("ACT-AC32 the page says %q of a file that nobody wants: %q", said, mainOf(a).words)
				}
				if want := didNotArrive + " Give the link again."; !strings.Contains(a.words, want) {
					t.Errorf("ACT-AC32 N1 the page does not say %q: %q", want, mainOf(a).words)
				}
				form := filled(t, a, itsFreebie)
				if form.Get("give") != "link" {
					t.Errorf("ACT-AC32 a link was chosen, and the page has %q", form.Get("give"))
				}
				if first && (form.Get("subject") != "Your freebie" || form.Get("text") != "Hello {{name}}") {
					t.Errorf("ACT-AC32 the words did not arrive, and the page has %q and %q, want those that are kept", form.Get("subject"), form.Get("text"))
				}
			})
		}
	}
}

// tooSlow is a body whose time is up.
type tooSlow struct{ io.Reader }

func (l tooSlow) Read(p []byte) (int, error) {
	n, err := l.Reader.Read(p)
	if err == io.EOF {
		err = os.ErrDeadlineExceeded
	}
	return n, err
}

// TestWhatDidNotArriveStandsAsItIsKept: the page after an upload that was not read to its end has what
// was typed as far as it came, and of the rest what is kept. So whoever sends it again, as it says,
// loses nothing.
func TestWhatDidNotArriveStandsAsItIsKept(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	const mega = 1 << 20
	read := func(t *testing.T, name string, n int64, until string) string {
		all, err := io.ReadAll(asOnThePage(t, "file", name, n, "", "", "My words", "My text"))
		if err != nil {
			t.Fatal(err)
		}
		if until == "" {
			return string(all[:len(all)/2])
		}
		return string(all[:strings.LastIndex(string(all), until)+len(until)])
	}
	for what, tc := range map[string]struct {
		body          func(t *testing.T) io.Reader
		subject, text string // "" is what is kept
	}{
		"broken off in the file": {func(t *testing.T) io.Reader { return cutOff{strings.NewReader(read(t, "new.pdf", mega, ""))} }, "", ""},
		"too slow in the file":   {func(t *testing.T) io.Reader { return tooSlow{strings.NewReader(read(t, "new.pdf", mega, ""))} }, "", ""},
		"broken off before the text": {func(t *testing.T) io.Reader {
			return cutOff{strings.NewReader(read(t, "new.pdf", mega, "My words\r\n--"+boundary+"\r\n"))}
		}, "My words", ""},
		"broken off within the subject": {func(t *testing.T) io.Reader { return cutOff{strings.NewReader(read(t, "new.pdf", mega, "My wo"))} }, "", ""},
		"longer than is read": {func(t *testing.T) io.Reader {
			return asOnThePage(t, "file", "new.pdf", 45*mega, "", "", "My words", "My text")
		}, "", ""},
		"longer than is read, behind the words": {func(t *testing.T) io.Reader {
			head, tail := around(chosen("file", "new.pdf", ""), text("give", "file"), text("link", ""), text("link_name", ""), text("subject", "My words"), text("text", "My text"))
			return everyByte(t, head, 45*mega, tail)
		}, "My words", "My text"},
		"too large, and all of it came": {func(t *testing.T) io.Reader {
			return asOnThePage(t, "file", "new.pdf", 11*mega, "", "", "My words", "My text")
		}, "My words", "My text"},
	} {
		for kept, gives := range map[string]func(t *testing.T, s *store.Store) url.Values{
			"a file": func(t *testing.T, s *store.Store) url.Values {
				givesFile(t, s, "f1", "old.pdf", []byte("a list"))
				return url.Values{"subject": {"Your freebie"}, "text": {"Hello {{name}}"}, "link": {""}, "link_name": {""}}
			},
			"a link": func(t *testing.T, s *store.Store) url.Values {
				givesLink(t, s, "f1", "https://boxworks.example/guide", "The guide")
				return url.Values{"subject": {"Your freebie"}, "text": {"Hello"}, "link": {"https://boxworks.example/guide"}, "link_name": {"The guide"}}
			},
		} {
			t.Run(what+", with "+kept+" that is kept", func(t *testing.T) {
				t.Parallel()
				r, s := testRouter(t)
				aForm(t, s, "f1", "Contact")
				want := gives(t, s)
				if what == "too large, and all of it came" {
					want.Set("link", "")
					want.Set("link_name", "")
				}
				before := givenBy(t, s, "f1")
				owner := admin(t, r)
				a := owner.saves(itsFreebie, inPartsType, tc.body(t))
				if a.to != "" || a.status >= 500 {
					t.Fatalf("ACT-AC32 it is answered %d to %q, want the page", a.status, a.to)
				}
				for name, typed := range map[string]string{"subject": tc.subject, "text": tc.text} {
					if typed != "" {
						want.Set(name, typed)
					}
				}
				// Said of what did not arrive, and of nothing that did or that broke off.
				if says, want := strings.Contains(a.words, didNotArrive+" Choose a file up to 10 MB."), what == "longer than is read"; says != want || !want && strings.Contains(a.words, didNotArrive) {
					t.Errorf("ACT-AC32 N1 the page says that the file was too large to be sent along: %v, want %v: %q", !want, want, mainOf(a).words)
				}
				form := filled(t, a, itsFreebie)
				if form.Get("give") != "file" {
					t.Errorf("ACT-AC32 a file was chosen, and the page has %q", form.Get("give"))
				}
				for name := range want {
					// Broken off after the link, that one came as it was typed: empty.
					if strings.HasPrefix(name, "link") && kept == "a link" && (tc.subject != "" || strings.Contains(what, "subject")) {
						continue
					}
					if got := form.Get(name); got != want.Get(name) {
						t.Errorf("ACT-AC32 the page has %q as the %s, want %q", got, name, want.Get(name))
					}
				}
				if now := givenBy(t, s, "f1"); now != before {
					t.Errorf("ACT-AC32 nothing is saved, and the form gives %.200q", now)
				}
				// Sent again, as the page has it, with a file that is whole.
				kind, body := inParts(text("give", form.Get("give")), chosen("file", "new.pdf", "whole"), text("link", form.Get("link")), text("link_name", form.Get("link_name")),
					text("subject", form.Get("subject")), text("text", form.Get("text")))
				isSaved(t, "sent again", owner.saves(itsFreebie, kind, strings.NewReader(body)))
				if now, all := givenBy(t, s, "f1"), fmt.Sprintf("new.pdf||%s|%s|%x", want.Get("subject"), want.Get("text"), "whole"); now != all {
					t.Errorf("ACT-AC32 sent again, the form gives %.200q, want %q", now, all)
				}
			})
		}
	}
}

// TestWordsThatWereEmptiedStayEmpty: they came, and are not taken for what did not.
func TestWordsThatWereEmptiedStayEmpty(t *testing.T) { // ACT-AC32, form.freebie.big
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	givesFile(t, s, "f1", "old.pdf", []byte("a list"))
	a := admin(t, r).saves(itsFreebie, inPartsType, asOnThePage(t, "file", "new.pdf", 11<<20, "", "", "", ""))
	if form := filled(t, a, itsFreebie); a.to != "" || form.Get("subject") != "" || form.Get("text") != "" {
		t.Errorf("ACT-AC32 both words were emptied, and beside a file that is too large the page has %q and %q", form.Get("subject"), form.Get("text"))
	}
}

// mostOfALink is how long a link may be.
const mostOfALink = 2000

// TestALinkThatIsTooLongIsRefusedAtItsField, and never cut.
func TestALinkThatIsTooLongIsRefusedAtItsField(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	owner := admin(t, r)
	link := func(long int) string {
		const begins = "https://boxworks.example/"
		return begins + strings.Repeat("a", long-len(begins))
	}
	for how, sends := range map[string]func(link string) answer{
		"as a browser sends it": func(link string) answer {
			kind, body := inParts(text("give", "link"), chosen("file", "", ""), text("link", link), text("link_name", ""), text("subject", "S"), text("text", "T"))
			return owner.saves(itsFreebie, kind, strings.NewReader(body))
		},
		"as a program does": func(link string) answer {
			return owner.post(itsFreebie, url.Values{"give": {"link"}, "link": {link}, "subject": {"S"}, "text": {"T"}})
		},
	} {
		longest := link(mostOfALink)
		isSaved(t, "a link of 2,000 signs, "+how, sends(longest))
		if now := givenBy(t, s, "f1"); now != "|"+longest+"|S|T|" {
			t.Errorf("ACT-AC32 a link of 2,000 signs, %s, is kept with %d", how, len(now)-len("||S|T|"))
		}
		for _, long := range []int{mostOfALink + 1, 60 << 10, 70 << 10} {
			if how == "as a program does" && long > 60<<10 {
				continue // more than such a post may have
			}
			a := sends(link(long))
			if a.to != "" || a.status >= 500 || !isAtField(a, "link") {
				t.Errorf("ACT-AC32 a link of %d signs, %s: %d to %q %.300q, want it refused at its field", long, how, a.status, a.to, mainOf(a).words)
			}
			if typed := link(mostOfALink + 1); long == len(typed) && a.to == "" && filled(t, a, itsFreebie).Get("link") != typed {
				t.Errorf("ACT-AC32 a link of %d signs, %s, is refused, and the page has another one", long, how)
			}
			if now := givenBy(t, s, "f1"); now != "|"+longest+"|S|T|" {
				t.Errorf("ACT-AC32 a link of %d signs, %s, is refused, and the form gives one of %d", long, how, len(now)-len("||S|T|"))
			}
		}
	}
}

// TestALinkIsTakenWithoutWhatWasCopiedAroundIt, as the address of an action is.
func TestALinkIsTakenWithoutWhatWasCopiedAroundIt(t *testing.T) { // ACT-AC32
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	owner := admin(t, r)
	for n, around := range []string{"%s ", " %s", "\t%s\r\n", "\u00a0%s\u00a0"} {
		link := fmt.Sprintf("https://boxworks.example/guide-%d?a=b%%20c", n)
		kind, body := inParts(text("give", "link"), chosen("file", "", ""), text("link", fmt.Sprintf(around, link)), text("link_name", ""), text("subject", "S"), text("text", "T"))
		a := owner.saves(itsFreebie, kind, strings.NewReader(body))
		if now := givenBy(t, s, "f1"); a.status != http.StatusFound || now != "|"+link+"|S|T|" {
			t.Errorf("ACT-AC32 the link %q: %d %q, and the form gives %q", fmt.Sprintf(around, link), a.status, mainOf(a).words, now)
		}
	}
}

// ---- a visitor whose first answer was lost ----

// TestAFormThatIsSentAgainShowsTheGiftOfItsFirstTry: the answer to the first was lost, and the same
// filled-in form is sent once more. It leads to the same page, and there is one gift.
func TestAFormThatIsSentAgainShowsTheGiftOfItsFirstTry(t *testing.T) { // ACT-AC33, ACT-AC30, E50
	t.Parallel()
	r, s, _ := public(t, nil)
	givesFile(t, s, "f1", "list.pdf", []byte("a list"))
	gifts := func() string { return value(t, s.DB(), "SELECT count(*) FROM gifts") }
	// Each filled-in form is sent from a computer of its own: whoever sends much is held.
	land := func(what string, v *visitor, from int, accept string, form url.Values) string {
		t.Helper()
		a := v.sendsFrom(fmt.Sprintf("203.0.113.%d", from), "/f/f1", accept, urlencoded, strings.NewReader(form.Encode()))
		if accept == asJSON {
			return strings.TrimPrefix(toldTheProgram(t, "ACT-AC28 "+what, a).Thanks, site)
		}
		if a.status != http.StatusFound {
			t.Fatalf("ACT-AC33 %s is answered %d", what, a.status)
		}
		return strings.TrimPrefix(a.to, site)
	}
	for n, first := range []string{chrome, asJSON} {
		v := newVisitor(t, r)
		form := filledInOnce(t, v, "f1", fmt.Sprint("zz-plain-", n))
		at := land("the first try", v, n+1, first, form)
		if freebieKeyOf(t, "ACT-AC33 the first try", at) == "" {
			t.Fatalf("ACT-AC33 the first try leads to %q, which gives nothing", at)
		}
		had := gifts()
		for _, accept := range []string{chrome, asJSON} {
			if again := land("the second try", v, n+1, accept, form); again != at {
				t.Errorf("ACT-AC33 the form is sent again, and leads to %q, want %q as the first time", again, at)
			}
		}
		if now := gifts(); now != had {
			t.Errorf("ACT-AC33 the form is sent again, and there are %s gifts, want %s", now, had)
		}
		isDownload(t, "ACT-AC33 the file of the page", v.get(at+"/file"), "list.pdf", []byte("a list"))
		// Another filled-in form is another message with a gift of its own.
		if other := land("another form", v, n+11, chrome, filledInOnce(t, v, "f1", fmt.Sprint("zz-other-", n))); other == at || freebieKeyOf(t, "ACT-AC33 another form", other) == "" {
			t.Errorf("ACT-AC33 another filled-in form leads to %q, and the first one to %q", other, at)
		}
	}
	// Who is held learns nothing of a gift, however often they send it.
	v, had := newVisitor(t, r), gifts()
	form := filledInOnce(t, v, "f1", "zz-spam "+casino)
	for range 3 {
		at := land("a message that is held", v, 21, chrome, form)
		isPlain(t, "ACT-AC33 a message that is held, sent again", v.get(at), false)
	}
	if now := gifts(); now != had {
		t.Errorf("ACT-AC33 a held message was sent three times, and there are %s gifts, want %s", now, had)
	}
	// The address is blocked between the two tries, so a second one that is no try of the first is held.
	late := newVisitor(t, r)
	form = filledInOnce(t, late, "f1", "zz-late")
	at := land("the first try", late, 31, chrome, form)
	if freebieKeyOf(t, "ACT-AC33 the first try", at) == "" {
		t.Fatalf("ACT-AC33 the first try leads to %q, which gives nothing", at)
	}
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "ada@example.com", ""); err != nil {
		t.Fatal(err)
	}
	if again := land("the second try, once its address is blocked", late, 31, chrome, form); again != at {
		t.Errorf("ACT-AC33 the form is sent again once its address is blocked, and leads to %q, want %q as the first time", again, at)
	}
	isPlain(t, "ACT-AC33 another message from there", late.get(land("another message from there", late, 32, chrome, filledInOnce(t, late, "f1", "zz-later"))), false)
}

// TestAGiftIsShownToNobodyElse: whoever has the words of a message has not its key, and a key is one
// of its own form.
func TestAGiftIsShownToNobodyElse(t *testing.T) { // ACT-AC33, E50
	t.Parallel()
	r, s, _ := public(t, nil)
	aForm(t, s, "f2", "Quotes")
	for _, form := range []string{"f1", "f2"} {
		givesFile(t, s, form, form+".pdf", []byte("a list"))
	}
	v := newVisitor(t, r)
	form := filledInOnce(t, v, "f1", "zz-first")
	sends := func(from int, path string, form url.Values) answer {
		return v.sendsFrom(fmt.Sprintf("203.0.113.%d", from), path, chrome, urlencoded, strings.NewReader(form.Encode()))
	}
	at := sends(1, "/f/f1", form).to
	first := freebieKeyOf(t, "ACT-AC33 the first", at)
	for what, again := range map[string]func() answer{
		"the same words in another form": func() answer {
			return sends(2, "/f/f1", filledInOnce(t, v, "f1", "zz-first"))
		},
		"the same words with no key": func() answer {
			plain := url.Values{}
			for name, values := range form {
				if name != "_sent" {
					plain[name] = values
				}
			}
			return sends(3, "/f/f1", plain)
		},
		"the same key at another form": func() answer { return sends(4, "/f/f2", form) },
	} {
		a := again()
		if key := freebieKeyOf(t, "ACT-AC33 "+what, a.to); a.status != http.StatusFound || key == "" || key == first {
			t.Errorf("ACT-AC33 %s: %d to %q, want a gift of its own", what, a.status, a.to)
		}
	}
}

// TestAFileThatComesWithoutWhatIsChosenCounts: a script sends a file and leaves "give" out, where the
// form gives a link. The file is what it wants to give, and one that can't be is refused with why.
func TestAFileThatComesWithoutWhatIsChosenCounts(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	words := []entry{text("subject", "New words"), text("text", "New text")}
	first := func(name string, n int64) *feed { // the words come first
		head, tail := around(chosen("file", name, ""), words...)
		return everyByte(t, head, n, tail)
	}
	last := func(name string, n int64) *feed {
		head, _ := around(chosen("file", name, ""))
		_, after := inParts(words...)
		return everyByte(t, head, n, "\r\n"+after)
	}
	const tooLarge = `big\.pdf is (?:[0-9.]+|over 10) MB\. Choose a file up to 10 MB, or give a link\.`
	for what, tc := range map[string]struct {
		body *feed
		why  string // at the field of the file, "" where it is saved
		now  string // what the form gives then, "" for what it gave
	}{
		"a small one":                             {first("new.pdf", 10), "", "new.pdf||New words|New text|" + fmt.Sprintf("%x", content[:10])},
		"a small one, before the words":           {last("new.pdf", 10), "", "new.pdf||New words|New text|" + fmt.Sprintf("%x", content[:10])},
		"one of 11 MB":                            {first("big.pdf", 11<<20), tooLarge, ""},
		"one of 11 MB, before the words":          {last("big.pdf", 11<<20), tooLarge, ""},
		"one that is longer than is read":         {first("big.pdf", 41<<20), tooLarge, ""},
		"an empty one":                            {first("new.pdf", 0), `new\.pdf is empty\. Choose another file\.`, ""},
		"none, so the new words are for the link": {first("", 0), "", "The guide|https://boxworks.example/guide|New words|New text|"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			aForm(t, s, "f1", "Contact")
			if err := s.SaveFreebie(store.Freebie{FormID: "f1", Link: "https://boxworks.example/guide", Name: "The guide", Subject: "Old", Text: "Old", Since: time.Now()}, nil); err != nil {
				t.Fatal(err)
			}
			before := givenBy(t, s, "f1")
			a := admin(t, r).saves(itsFreebie, inPartsType, tc.body)
			now, want := givenBy(t, s, "f1"), cmp.Or(tc.now, before)
			if now != want {
				t.Errorf("ACT-AC32 the form gives %.200q, want %.200q", now, want)
			}
			if tc.why == "" {
				if a.status != http.StatusFound {
					t.Errorf("ACT-AC32 it is answered %d %q, want it saved", a.status, mainOf(a).words)
				}
				return
			}
			if a.to != "" || a.status >= 500 {
				t.Fatalf("ACT-AC32 it is answered %d to %q, want the page with why", a.status, a.to)
			}
			if !regexp.MustCompile(tc.why).MatchString(a.words) || !isAtField(a, "file") {
				t.Errorf("ACT-AC32 the page does not say %s at the file: %q", tc.why, mainOf(a).words)
			}
		})
	}
}

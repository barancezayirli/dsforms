package letter_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/postbox"
)

// The postal address at the foot of an email to a waitlist (T72 of phase 6). What is expected comes from
// LCH-R17, LCH-AC16 and E21, the picture waitlist.write.address.errors, and the cases of T72; how many
// lines and characters there may be, and the sentences that the picture doesn't have, were chosen with
// these tests. Every address is made up.

// What is said of an address that is refused.
const (
	typeIt     = "Type the address people can write to."
	noLinks    = "Leave out links and email addresses. If there is none, put a space after each dot or colon."
	noGaps     = "Leave no empty line in the address."
	notShown   = "The address has a character that can't be shown. Type it again."
	tooMany    = "The address has too many lines: at most 6."
	tooLong    = "The address is too long: at most 300 characters."
	sixLines   = "Boxworks B.V.\nc/o Jane Doe\nFlat 3, 2nd floor\n1 Sample Street\n00000 Exampletown\nNowhereland"
	exampleTwo = "1 Sample Street\n00000 Exampletown"
)

// goodAddresses are what people write on an envelope. Each is kept as it was typed.
var goodAddresses = map[string]string{
	"one line":                           "1 Sample Street, 00000 Exampletown",
	"two lines":                          exampleTwo,
	"six lines":                          sixLines,
	"a PO box":                           "PO Box 12\n00000 Exampletown",
	"a PO box with dots":                 "P.O. Box 12\n00000 Exampletown",
	"numbers in groups":                  "Postfach 10 01 01\n00000 Exampletown",
	"a street that is cut":               "Musterstr. 5\n00000 Beispielstadt",
	"a street that is cut, with no gap":  "Musterstr.5\n00000 Beispielstadt",
	"St. and Nr.":                        "St. Example, Nr. 5",
	"companies with dots":                "Example S.p.A.\nExample s.r.o.\nExample a.s.\nExample e.V.\nExample S.A. de C.V.",
	"a number with a dot":                "Km 12.5, Example Road",
	"signs":                              "Unit #12-34 (rear) & Yard 5/7, O'Brien's \"Villa\"",
	"a colon":                            "Attn: Jane Doe\n1 Sample Street",
	"what looks like markup":             "<Haus B>\n&amp; <b>1 Sample Street</b>",
	"what looks like a blank to fill in": "{{name}}\n1 Sample Street",
	"two blanks inside a line":           "1  Sample Street\n  00000 Exampletown",
	"a tab inside a line":                "1 Sample Street\n00000\tExampletown", // as it is copied out of a sheet
	"accents":                            "Größe Straße 1\nŁódź, Kraków",
	"Japanese":                           "〒000-0000\n見本県見本市見本町1−1",
	"Arabic":                             "شارع المثال ١٢\nمدينة المثال",
	"Hebrew":                             "רחוב הדוגמה 12",
	"Persian, with a joiner":             "خیابان نمونه\u200cها ۱۲",
	"a flag":                             "Exampletown 🇪🇺",
	"another shape of a Han letter":      "〒000-0000 葛\U000E0100飾区見本1-2-3", // as a city itself writes its name
	"the last of these shapes":           "葛\U000E01EF飾\U000E0101",
	"300 characters":                     strings.Repeat("a b ", 74) + "abcd",
	"300 characters of two bytes":        strings.Repeat("ß ü ", 74) + "äöüß",
}

func TestAnAddressIsKeptAsItIsTyped(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	for name, typed := range goodAddresses {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got, wrong := letter.Postal(typed); got != typed || wrong != "" {
				t.Errorf("LCH-R17 %q is kept as %q, and %q is said of it", typed, got, wrong)
			}
			// A browser ends each line so, and people leave a line or a blank behind.
			sent := "\r\n " + strings.ReplaceAll(typed, "\n", "\r\n") + " \r\n\r\n"
			if got, wrong := letter.Postal(sent); got != typed || wrong != "" {
				t.Errorf("LCH-R17 as a browser sends it, %q is kept as %q, and %q is said of it", sent, got, wrong)
			}
		})
	}
	if n := utf8.RuneCountInString(goodAddresses["300 characters"]); n != letter.PostalLongest || strings.Count(sixLines, "\n") != letter.PostalLines-1 {
		t.Errorf("the longest here has %d characters: this test looks past the limit", n)
	}
}

func TestAnAddressThatCanNotStandInAnEmailIsRefused(t *testing.T) { // LCH-R17, LCH-AC16, T72
	t.Parallel()
	in := func(what string) string { return "Boxworks\n" + what + "\n00000 Exampletown" }
	refused := map[string]map[string]string{
		typeIt: {
			"nothing": "", "a blank": " ", "blanks and lines": "\r\n \t\r\n", "blanks of other kinds": "\u00a0\u3000\u2003\ufeff",
		},
		noLinks: {
			"a link": in("https://boxworks.example/visit"), "in capitals": in("HTTP://BOXWORKS.EXAMPLE"), "with www": in("www.boxworks.example"),
			"without either": in("boxworks.example"), "with a big letter": in("Boxworks.Example"), "in a sentence": in("see boxworks.example, please"),
			"with a path": in("boxworks.example/visit"), "of numbers and an ending": in("163.example"), "an email address": in("jane@boxworks.example"),
			"an email address in brackets": in("Jane <jane@boxworks.example>"), "one that writes an email": in("mailto:jane@boxworks.example"),
			"a script": in("javascript:alert(1)"), "a call": in("tel:+10005550100"), "a word right behind a colon": in("Attn:Jane"), "no scheme": in("//boxworks.example"),
			"the address of a server": in("192.0.2.1"), "wide letters": in("ｂｏｘｗｏｒｋｓ．ｅｘａｍｐｌｅ"), "another dot": in("boxworks\u3002example"),
			"another script": in("例え.テスト"), "in an element": in(`<a href="https://boxworks.example">1 Sample Street</a>`),
			"the only line": "boxworks.example", "at the very end": "1 Sample Street, boxworks.example",
			"a box that is an ending": in("P.O.Box 12"), // ".box" is one, and an email program makes a link of it: the sentence says how to write it
		},
		noGaps: {
			"an empty line": "1 Sample Street\r\n\r\n00000 Exampletown", "a line of blanks": "1 Sample Street\n \t \n00000 Exampletown",
			"many": "1 Sample Street" + strings.Repeat("\r\n", 40) + "00000 Exampletown", "a line of another blank": "1 Sample Street\n\u3000\n00000 Exampletown",
		},
		notShown: {},
		tooMany: {
			"seven lines": sixLines + "\nEarth", "many": strings.Repeat("a\n", 100) + "a",
		},
		tooLong: {
			"301 characters": strings.Repeat("a", 301), "500 letters": strings.Repeat("a", 500), "301 of four bytes": strings.Repeat("𝔞", 301),
			"on six lines": strings.Join(slices.Repeat([]string{strings.Repeat("a", 60)}, 6), "\n"), "a book": strings.Repeat("a", 60000),
		},
	}
	// Whatever ends a line for one program and not for another, turns the direction, or is not seen.
	for name, one := range map[string]string{
		"a lone return": "\r", "a vertical tab": "\v", "a page break": "\f", "a next line": "\u0085", "a line separator": "\u2028", "a paragraph separator": "\u2029",
		"a zero": "\x00", "a bell": "\x07", "an escape": "\x1b", "a delete": "\x7f", "no UTF-8": "\xff",
		"right to left": "\u202e", "left to right": "\u202d", "a part from the right": "\u202b", "a part from the left": "\u202a", "its end": "\u202c",
		"an isolate from the left": "\u2066", "an isolate from the right": "\u2067", "an isolate": "\u2068", "the end of an isolate": "\u2069",
		"a mark from the left": "\u200e", "a mark from the right": "\u200f", "an Arabic mark": "\u061c",
		"a shape of no letter": "\U000E0100", "the last shape of no letter": "\U000E01EF", "a shape of a Japanese letter that has none": "の\U000E0100", "two shapes of one letter": "葛\U000E0100\U000E0101",
		"what stands behind the shapes": "葛\U000E01F0", "a direction behind a Han letter": "葛\u202e", "a direction behind a shape": "葛\U000E0100\u202e", "no width behind a Han letter": "葛\u200b",
		"no width": "\u200b", "a joiner of words": "\u2060", "letters of a flag alone": "\U000E0061",
	} {
		refused[notShown][name] = "1 Sample" + one + "Street\n00000 Exampletown"
	}
	for says, all := range refused {
		for name, typed := range all {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				if got, wrong := letter.Postal(typed); wrong != says || got != "" {
					t.Errorf("LCH-R17 of %.80q is said %q, and %.80q is kept; want %q and nothing", typed, wrong, got, says)
				}
			})
		}
	}
}

// TestOneThingIsSaidOfAnAddressAtATime: with two wrong, what has to be mended first, so that nobody is told of a link in
// what they can't see, or to cut lines that are empty.
func TestOneThingIsSaidOfAnAddressAtATime(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	const link, hidden, long = "https://boxworks.example", "\u202e", 400
	for name, tt := range map[string]struct{ typed, says string }{
		"signs alone":                  {hidden + "\u200b", notShown},
		"a sign, and a link":           {"1 Sample" + hidden + "Street\n" + link, notShown},
		"a sign, and an empty line":    {"1 Sample" + hidden + "Street\n\n00000 Exampletown", notShown},
		"a sign, and too many lines":   {"1 Sample" + hidden + "Street\n" + sixLines, notShown},
		"a sign, and too long":         {"1 Sample" + hidden + strings.Repeat("a", long), notShown},
		"an empty line, and a link":    {"1 Sample Street\n\n" + link, noGaps},
		"empty lines, and so too many": {"1 Sample Street" + strings.Repeat("\n", 9) + "00000 Exampletown", noGaps},
		"an empty line, and too long":  {strings.Repeat("a", long) + "\n\n00000 Exampletown", noGaps},
		"too many lines, and a link":   {sixLines + "\n" + link, tooMany},
		"too many lines, and too long": {sixLines + "\n" + strings.Repeat("a", long), tooMany},
		"too long, and a link":         {strings.Repeat("a", long) + "\n" + link, tooLong},
		"every one of them":            {hidden + "a" + hidden + strings.Repeat("a\n\n", long) + link, notShown},
	} {
		if got, wrong := letter.Postal(tt.typed); wrong != tt.says || got != "" {
			t.Errorf("LCH-R17 of %s is said %q, and %.40q is kept; want %q and nothing", name, wrong, got, tt.says)
		}
	}
}

// waitlistLetter is an email to a waitlist with these two at its foot.
func waitlistLetter(organization, postal string) letter.Letter {
	_, l := letter.ForWaitlist("Workshop places", "We open", "Come in.", letter.Person{Position: 3})
	l.Leave, l.Organization, l.Postal = leaves, organization, postal
	return l
}

// TestTheFootSaysWhoWritesAndWhere, in both versions: why it came, who writes, their address line by line,
// and after all that the way out.
func TestTheFootSaysWhoWritesAndWhere(t *testing.T) { // LCH-R17, LCH-AC16, E21
	t.Parallel()
	const why, out = "You get this because you joined Workshop places", "Leave the list"
	for _, tt := range []struct {
		name, organization, postal string
		want                       []string
	}{
		{"both", "Boxworks", exampleTwo, []string{why, "Boxworks", "1 Sample Street", "00000 Exampletown", out}},
		{"six lines", "Boxworks", sixLines, append(append([]string{why, "Boxworks"}, strings.Split(sixLines, "\n")...), out)},
		{"a name of two lines", "Box\r\nworks", exampleTwo, []string{why, "Box works", "1 Sample Street", "00000 Exampletown", out}},
		{"the name alone", "Boxworks", "", []string{why, "Boxworks", out}},
		{"the address alone", "", exampleTwo, []string{why, "1 Sample Street", "00000 Exampletown", out}},
		{"neither", "", "", []string{why, out}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := render(t, waitlistLetter(tt.organization, tt.postal))
			for version, text := range map[string]string{"plain": strings.Replace(e.Text, out+": "+leaves, out, 1), "styled": e.Page.Text()} {
				lines := slices.DeleteFunc(strings.Split(text, "\n"), func(line string) bool { return line == "" })
				from := slices.Index(lines, why)
				if from < 0 || !slices.Equal(lines[from:], tt.want) {
					t.Errorf("LCH-R17 the foot of the %s version is %q, want %q", version, lines[max(from, 0):], tt.want)
				}
			}
		})
	}
}

// TestWhatFollowsTheFootHasItsGap: the name and the address are 8 px below why the email came, also the address of an
// install, which has no name above it.
func TestWhatFollowsTheFootHasItsGap(t *testing.T) { // LCH-R17, LCH-R16, T72
	t.Parallel()
	for name, of := range map[string][2]string{"both": {"Boxworks", exampleTwo}, "the address alone": {"", exampleTwo}, "the name alone": {"Boxworks", ""}} {
		e := render(t, waitlistLetter(of[0], of[1]))
		var after *postbox.Page // the paragraph behind the one that says why
		foot := false
		var walk func(p *postbox.Page)
		walk = func(p *postbox.Page) {
			if p.Name == "p" {
				if foot && after == nil {
					after = p
				}
				foot = foot || strings.HasPrefix(strings.TrimSpace(p.Text()), "You get this because")
			}
			for _, kid := range p.Kids {
				walk(kid)
			}
		}
		walk(e.Page)
		if after == nil {
			t.Fatalf("LCH-R17 with %s nothing follows the foot:\n%s", name, e.HTML)
		}
		_, margin, _ := strings.Cut(after.Attrs["style"], "margin:")
		if top, _, _ := strings.Cut(margin, " "); top != "8px" {
			t.Errorf("LCH-R17 with %s what follows the foot is %q below it, want 8px: %q", name, top, strings.TrimSpace(after.Text()))
		}
	}
}

// TestAnAddressStaysInItsPlace, also one that the rule would have refused and that a data file from
// elsewhere has: it is text, opens nothing, moves nothing, and is not filled in.
func TestAnAddressStaysInItsPlace(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	harmless := render(t, waitlistLetter("Boxworks", exampleTwo))
	all := map[string]string{"empty lines": "1 Sample Street\n\n\n\n00000 Exampletown", "a second way out": "Leave the list: https://evil.example/leave\n1 Sample Street",
		"a header": "1 Sample Street\r\nBcc: eve@evil.example\r\n\r\nHello", "the person": "{{name}} {{email}} {{position}}", "another shape of a Han letter": "葛\U000E0100飾区"}
	for name, typed := range hostile {
		all[name] = typed
	}
	for name, typed := range all {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := render(t, waitlistLetter("Boxworks", typed))
			if got, want := e.Page.Shape(), harmless.Page.Shape(); got != want {
				t.Errorf("LCH-R17 the address changed the elements to\n%s\nwant\n%s", got, want)
			}
			if got := e.Page.Links(); !slices.Equal(got, []string{leaves}) {
				t.Errorf("LCH-R17 with this address the email leads to %q", got)
			}
			// In the plain version a part is what stands between two empty lines, and the last has all of the foot.
			parts := strings.Split(strings.TrimSpace(e.Text), "\n\n")
			last := parts[len(parts)-1]
			if !strings.HasPrefix(last, "You get this because you joined Workshop places\nBoxworks\n") || !strings.HasSuffix(last, "\nLeave the list: "+leaves) ||
				len(parts) != strings.Count(strings.TrimSpace(harmless.Text), "\n\n")+1 {
				t.Errorf("LCH-R17 the address left its place in the plain version:\n%s", e.Text)
			}
			if name != "control characters" && name != "text turned around" {
				for _, line := range strings.FieldsFunc(postbox.Newlines(typed), func(r rune) bool { return r == '\n' }) {
					e.Says(t, line, "Leave the list")
				}
			}
		})
	}
}

// TestAnAddressTakesItsOwnDirection, and so does the name of whoever writes.
func TestAnAddressTakesItsOwnDirection(t *testing.T) { // LCH-R17, GRD-D17
	t.Parallel()
	e := render(t, waitlistLetter("the organization", "the street"))
	for _, words := range []string{"the organization", "the street"} {
		found := false
		var walk func(p *postbox.Page, dir string)
		walk = func(p *postbox.Page, dir string) {
			if own, set := p.Attrs["dir"]; set {
				dir = own
			}
			found = found || strings.TrimSpace(p.Data) == words && dir == "auto"
			for _, kid := range p.Kids {
				walk(kid, dir)
			}
		}
		walk(e.Page, "")
		if !found {
			t.Errorf("LCH-R17 %q does not run its own way (auto):\n%s", words, e.HTML)
		}
	}
}

package main

import (
	"fmt"
	"html"
	"maps"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

// What a stranger can type that no one expects: a field without a name, blanks
// of every kind, and signs made of several characters (T9, the second look).

var (
	namedIn   = regexp.MustCompile(`class="person-name[^"]*"[^>]*>([^<]*)<`)
	previewed = regexp.MustCompile(`(?:cell-preview|recent-line)[^>]*>([^<]*)<`)
)

// typedIn is a text of a row as it was sent, with every blank it has.
func typedIn(t *testing.T, row answer, at *regexp.Regexp) string {
	t.Helper()
	m := at.FindStringSubmatch(row.body)
	if m == nil {
		t.Fatalf("%s has no such text: %q", row.path, row.words)
	}
	return html.UnescapeString(m[1])
}

func TestAFieldWithoutANameIsAnOrdinaryField(t *testing.T) { // GRD-D23, GRD-AC20, GRD-AC21
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	const words, stranger, ada = "Nameless words", "stranger@example.com", "ada@example.com"
	// email is what the screener takes for the sender: the field "email", and no
	// other. text is the message, when there is one.
	type data struct {
		fields            map[string]string
		name, email, text string
	}
	var all []data
	for _, value := range []string{words, stranger} {
		for _, d := range []data{
			{map[string]string{}, value, "", ""},
			{map[string]string{"email": "  "}, value, "", ""},
			{map[string]string{"name": "Ada"}, "Ada", "", ""},
			{map[string]string{"NAME": " ", "Full Name": "Ada Lind"}, "Ada Lind", "", ""},
			{map[string]string{"email": ada}, ada, ada, ""},
			{map[string]string{"name": "Ada", "EMAIL": ada}, "Ada", ada, ""},
			{map[string]string{"from": "Oslo office"}, "Oslo office", "", ""},
			{map[string]string{"subject": "Refund please"}, "Refund please", "", ""},
			{map[string]string{"name": "Ada", "rating": "5"}, "Ada", "", ""},
			{map[string]string{"message": "What she wrote"}, "", "", "What she wrote"},
			{map[string]string{"name": "Ada", "body": "What she wrote"}, "Ada", "", "What she wrote"},
			{map[string]string{"name": "Ada", "email": ada, "Content": "What she wrote"}, "Ada", ada, "What she wrote"},
			{map[string]string{"name": "Ada", "message": " "}, "Ada", "", ""},
		} {
			d.fields = maps.Clone(d.fields)
			d.fields[""] = value
			all = append(all, d)
		}
	}
	for i, d := range all {
		id, value := fmt.Sprintf("m%d", i), d.fields[""]
		where := fmt.Sprintf("GRD-D23 %q", d.fields)
		fields := maps.Clone(d.fields)
		fields["zz"] = "findme"
		accepted(t, s, "f1", id, time.Minute, fields)
		held(t, s, "f1", "held", time.Minute, fields)

		for list, row := range listed(t, v, "f1", id, "findme") {
			if name := typedIn(t, row, namedIn); d.name != "" && name != d.name {
				t.Errorf("%s: %s names %q, want %q", where, list, name, d.name)
			}
			preview := typedIn(t, row, previewed)
			if d.text != "" && preview != d.text {
				t.Errorf("%s: the preview in %s is %q, want %q", where, list, preview, d.text)
			}
			// By itself: there is no name to put before it.
			if d.text == "" && !strings.HasPrefix(preview, value) {
				t.Errorf("%s: the preview in %s is %q, want it to begin with %q", where, list, preview, value)
			}
			if under := regexp.MustCompile(`person-email[^>]*>([^<]*)<`).FindStringSubmatch(row.body); under != nil && under[1] != d.email {
				t.Errorf("%s: %s shows %q as their address, want %q", where, list, under[1], d.email)
			}
		}
		bothWays(t, v, "/admin/forms/f1/submissions/"+id, func(page string, a answer) {
			if name := typedIn(t, a, namedIn); d.name != "" && name != d.name {
				t.Errorf("%s, %s: it names %q, want %q", where, page, name, d.name)
			}
			if !strings.Contains(a.words, value) {
				t.Errorf("%s, %s: what was typed is not shown", where, page)
			}
			var want []string
			if d.email != "" {
				want = []string{"mailto:" + d.email}
			}
			if got := hrefs(a, "Reply"); strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("%s, %s: Reply writes to %q, want %q", where, page, got, want)
			}
			if under := regexp.MustCompile(`person-email[^>]*>([^<]*)<`).FindStringSubmatch(a.body); under != nil && under[1] != d.email {
				t.Errorf("%s, %s: it shows %q as their address, want %q", where, page, under[1], d.email)
			}
		})
		quarantine := mainOf(must(t, v.get("/admin/quarantine?sel=held"), 200))
		if _, row, _ := strings.Cut(quarantine.body, "<tbody"); d.name != "" && !strings.HasPrefix(strings.TrimPrefix(piece(quarantine, "row", row).words, "> "), d.name+" ") {
			t.Errorf("%s: the quarantine does not name %q", where, d.name)
		}
		if got := senderRules(quarantine); d.email == "" && len(got) != 0 || d.email != "" && (len(got) != 2 || got["block"] != d.email || got["allow"] != d.email) {
			t.Errorf("%s: the quarantine blocks and allows %v, and the screener takes %q for the sender", where, got, d.email)
		}
		if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
			t.Fatal(err)
		}
	}
}

// senderRules are the addresses that the quarantine's buttons would block and
// allow, by the kind of rule.
func senderRules(a answer) map[string]string {
	rules := map[string]string{}
	for _, form := range strings.Split(a.body, "<form ")[1:] {
		form, _, _ = strings.Cut(form, "</form>")
		els, _ := readHTML("<form " + form)
		sent := map[string]string{}
		for _, el := range els {
			if el.name == "input" {
				sent[el.attr("name")] = el.attr("value")
			}
		}
		if sent["type"] == "email" {
			rules[sent["kind"]] = sent["value"]
		}
	}
	return rules
}

func TestTheAddressTheQuarantineAllowsIsTheOneTheScreenerKnows(t *testing.T) { // GRD-D23
	t.Parallel()
	for _, extra := range []map[string]string{{}, {"": "stranger@example.com"}, {"name": "", "": "x"}, {"from": "other@example.com", "Email address": "third@example.com"}, {"Another email": "fourth@example.com"}} {
		r, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		v := admin(t, r)
		fields := url.Values{"Email": {"ada@example.com"}, "message": {"[url=http://x.example]buy[/url] <a href=\"http://x.example\">now</a>"}}
		for k, value := range extra {
			fields.Set(k, value)
		}
		count := func(is string) (n int) {
			t.Helper()
			if err := s.DB().QueryRow("SELECT COUNT(*) FROM submissions WHERE " + is).Scan(&n); err != nil {
				t.Fatal(err)
			}
			return n
		}
		newVisitor(t, r).post("/f/f1", fields)
		if count("is_held = 1") != 1 {
			t.Fatalf("%q: this test needs a message that is held", extra)
		}
		allow := senderRules(must(t, v.get("/admin/quarantine"), 200))["allow"]
		must(t, v.post("/admin/rules", url.Values{"kind": {"allow"}, "type": {"email"}, "value": {allow}}), 303)
		newVisitor(t, r).post("/f/f1", fields)
		if held, taken := count("is_held = 1"), count("is_held = 0"); held != 1 || taken != 1 {
			t.Errorf("GRD-D23 %q: %q was allowed, and the next message of the same sender: %d held, %d taken", extra, allow, held, taken)
		}
	}
}

// signs are what a reader sees as one character, and what it is made of.
var signs = map[string]string{
	"a flag": "🇳🇴", "a family": "👨‍👩‍👧‍👦", "a skin tone": "👍🏽", "a heart": "❤️", "a job with a skin tone": "👩🏽‍🚀", "a keycap": "1️⃣",
	"a letter with an accent": "e\u0301", "a letter with four marks": "q\u0301\u0323\u0308\u0332", "Arabic with a vowel": "بِ", "Hebrew with points": "שָּׁ",
	"Thai with a tone": "ที่", "Hindi with a vowel": "नि", "one character": "ğ", "a letter from right to left": "ש",
}

func TestACutNeverSplitsWhatAReaderSeesAsOne(t *testing.T) { // GRD-AC20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	// both looks at a name and a preview in every list, in one message: text gives
	// what was typed and what is shown of it, for a limit.
	both := func(what string, text func(limit int) (typed, want string)) {
		t.Helper()
		name, wantName := text(100)
		message, wantPreview := text(200)
		accepted(t, s, "f1", "m", time.Minute, map[string]string{"name": name, "message": message, "zz": "findme"})
		for list, row := range listed(t, v, "f1", "m", "findme") {
			for of, tt := range map[string]struct{ got, want string }{
				"name": {typedIn(t, row, namedIn), wantName}, "preview": {typedIn(t, row, previewed), wantPreview},
			} {
				if tt.got != tt.want {
					t.Errorf("GRD-AC20 %s, the %s in %s: %d characters that end in %+q, want %d that end in %+q",
						what, of, list, utf8.RuneCountInString(tt.got), end(tt.got), utf8.RuneCountInString(tt.want), end(tt.want))
				}
			}
			if list == "the inbox" && !strings.Contains(html.UnescapeString(row.body), `Delete submission from `+wantName+`"`) {
				t.Errorf("GRD-AC20 %s: a screen reader is not told the same", what)
			}
		}
		if err := s.DeleteSubmission("m"); err != nil {
			t.Fatal(err)
		}
	}
	for what, sign := range signs {
		n := utf8.RuneCountInString(sign)
		// The sign ends right before the limit, on it, and past it by each of its
		// parts: only one that fits whole is shown.
		for over := -1; over <= n; over++ {
			before := func(limit int) string { return "N" + strings.Repeat("w", limit+over-n-1) }
			if over < 1 || over == n {
				both(fmt.Sprintf("%s, %+d", what, over), func(limit int) (string, string) {
					if over > 0 {
						return before(limit) + sign, before(limit) + "…"
					}
					return before(limit) + sign, before(limit) + sign
				})
			}
			// More of it behind, so that the cut is not at the end.
			if over >= 0 {
				both(fmt.Sprintf("%s, %+d, and more", what, over), func(limit int) (string, string) {
					if over > 0 {
						return before(limit) + sign + " and more", before(limit) + "…"
					}
					return before(limit) + sign + " and more", before(limit) + sign + "…"
				})
			}
		}
		// One after another: two and a half of four fit, or two when it has one part.
		both(what+", four in a row", func(limit int) (string, string) {
			before := "N" + strings.Repeat("w", limit-1-2*n-n/2)
			return before + strings.Repeat(sign, 4), before + strings.Repeat(sign, 2) + "…"
		})
	}
	// Too many to step back over: cut where the limit is.
	both("60,000 marks on one letter", func(limit int) (string, string) {
		marks := "a" + strings.Repeat("\u0301", 60_000)
		return marks, string([]rune(marks)[:limit]) + "…"
	})
	for what, letters := range map[string]string{"Hebrew": "שלום עולם ", "Arabic": "مرحبا بالعالم "} {
		both(what, func(limit int) (string, string) {
			text := []rune(strings.Repeat(letters, 40))
			for !unicode.IsLetter(text[0]) || !unicode.IsLetter(text[limit-1]) || !unicode.IsLetter(text[limit]) {
				text = text[1:]
			}
			return strings.TrimSpace(string(text)), string(text[:limit]) + "…"
		})
	}
}

func end(s string) string {
	r := []rune(s)
	return string(r[max(0, len(r)-8):])
}

// blanks are all that Unicode counts as white space.
var blanks = func() (all []string) {
	for r := rune(0); r <= 0xFFFF; r++ {
		if unicode.IsSpace(r) {
			all = append(all, string(r))
		}
	}
	return append(all, "\r\n", " \u00a0\t\u3000 ")
}()

func TestBlanksCountAsOneAndABlankTextAsNone(t *testing.T) { // GRD-AC20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	w := func(n int) string { return strings.Repeat("w", n) }
	for i, b := range blanks {
		three := strings.Repeat(b, 3)
		// Counted once, a text is as long as the limit, or one more: the name and
		// the message by turns.
		type data = struct {
			fields        map[string]string
			name, preview string
		}
		full := data{map[string]string{"name": w(50) + three + w(49), "message": three + w(100) + three + w(100)}, w(50) + " " + w(49), w(100) + " " + w(99) + "…"}
		if i%2 == 1 {
			full = data{map[string]string{"name": w(50) + three + w(50), "message": b + w(100) + three + w(99) + three}, w(50) + " " + w(49) + "…", w(100) + " " + w(99)}
		}
		for what, tt := range map[string]data{
			"around and between": {map[string]string{"name": three + "Ada" + three + "Lind" + b, "message": b + "Hello" + b + "there" + three}, "Ada Lind", "Hello there"},
			"nothing else":       {map[string]string{"name": three, "email": "ada@example.com", "message": three, "rating": "5"}, "ada@example.com", "rating 5"},
			"in another field":   {map[string]string{"name": strings.Repeat(b, 300) + "Ada", "how" + three + "far": b + "Not" + three + "very" + b, "why": three}, "Ada", "how far Not very"},
			"at the limit":       full,
		} {
			tt.fields["zz"] = "findme"
			accepted(t, s, "f1", "m", time.Minute, tt.fields)
			for list, row := range listed(t, v, "f1", "m", "findme") {
				if name := typedIn(t, row, namedIn); name != tt.name {
					t.Errorf("GRD-AC20 %+q %s: %s names %+q, want %+q", b, what, list, name, tt.name)
				}
				if preview := strings.TrimSuffix(typedIn(t, row, previewed), " · zz findme"); preview != tt.preview {
					t.Errorf("GRD-AC20 %+q %s: the preview in %s is %+q, want %+q", b, what, list, preview, tt.preview)
				}
			}
			if err := s.DeleteSubmission("m"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

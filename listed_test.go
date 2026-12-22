package main

import (
	"fmt"
	"html"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// What a list shows of a message: which field is its text, what the preview
// leaves out, and how much of it is sent (T9, after the review).

// listed is one message in each list that shows a preview, by the list's name:
// its row, and all that a screen reader is told there.
func listed(t *testing.T, v *visitor, form, id, word string) map[string]answer {
	t.Helper()
	return map[string]answer{
		"the inbox": theRow(t, must(t, v.get("/admin/forms/"+form), 200), id),
		"Home":      lineOf(t, mainOf(must(t, v.get("/admin"), 200)), "Home", form, id),
		"search":    lineOf(t, mainOf(must(t, v.get("/admin/search?q="+word), 200)), "search", form, id),
	}
}

// lineOf is what the <main> of Home or of a search has on a message.
func lineOf(t *testing.T, main answer, name, form, id string) answer {
	t.Helper()
	at := regexp.MustCompile(`href="/admin/forms/` + form + `/submissions/` + id + `(?:\?[^"]*)?"`).FindStringIndex(main.body)
	if at == nil {
		t.Fatalf("%s does not show the message %s", name, id)
	}
	text, _, _ := strings.Cut(main.body[at[0]:], "</a>")
	return piece(main, name, "<a "+text+"</a>")
}

// aListed is a message, and what to look at in each list that has it.
type aListed struct {
	fields map[string]string
	check  func(list string, row answer)
}

// eachListed does what listed does for many messages, and reads each list once
// for as many as it shows: the 50 newest in the inbox and in a search, and the 5
// newest on Home. Every message is newer than the one before it.
func eachListed(t *testing.T, all []aListed) {
	t.Helper()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	id := func(i int) string { return fmt.Sprintf("m%d", i) }
	inbox, home := 0, 0 // the first message that these have not shown
	for i, m := range all {
		fields := maps.Clone(m.fields)
		fields["zz"] = "findme"
		accepted(t, s, "f1", id(i), 24*time.Hour-time.Duration(i)*time.Minute, fields)
		last := i == len(all)-1
		if i-home == 4 || last {
			page := mainOf(must(t, v.get("/admin"), 200))
			for ; home <= i; home++ {
				all[home].check("Home", lineOf(t, page, "Home", "f1", id(home)))
			}
		}
		if i-inbox == 49 || last {
			_, rows := inboxRows(must(t, v.get("/admin/forms/f1?size=50"), 200))
			found := mainOf(must(t, v.get("/admin/search?q=findme"), 200))
			for ; inbox <= i; inbox++ {
				row, ok := rows[id(inbox)]
				if !ok {
					t.Fatalf("the inbox does not show the message %s", id(inbox))
				}
				all[inbox].check("the inbox", row)
				all[inbox].check("search", lineOf(t, found, "search", "f1", id(inbox)))
			}
		}
	}
}

func TestTheTextOfAMessageIsTheSameFieldEverywhere(t *testing.T) { // GRD-AC21, GRD-AC20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	// The best first: the text is the first of them that was filled in.
	kinds := []string{"message", "body", "content"}
	spellings := map[string]func(string) string{
		"small": strings.ToLower, "capital": func(k string) string { return strings.ToUpper(k[:1]) + k[1:] }, "capitals": strings.ToUpper,
		"mixed": func(k string) string { return k[:2] + strings.ToUpper(k[2:]) },
	}
	n := 0
	check := func(fields map[string]string, text string) {
		t.Helper()
		n++
		id := fmt.Sprintf("m%d", n)
		fields["name"], fields["zz"] = "Ada", "findme"
		accepted(t, s, "f1", id, time.Minute, fields)
		var others []string // each under its own name
		for _, k := range sorted(fields) {
			if fields[k] != "" && fields[k] != text {
				others = append(others, k+" "+fields[k])
			}
		}
		for where, row := range listed(t, v, "f1", id, "findme") {
			for _, k := range sorted(fields) {
				if strings.HasPrefix(fields[k], "What the ") && strings.Contains(row.words, fields[k]) != (fields[k] == text) {
					t.Errorf("GRD-AC20 %v: %s shows %q, want of these only %q", fields, where, row.words, text)
				}
			}
		}
		bothWays(t, v, "/admin/forms/f1/submissions/"+id, func(where string, a answer) {
			at := strings.LastIndex(a.words, text)
			for _, other := range others {
				if i := strings.Index(a.words, other); i < 0 || i > at {
					t.Errorf("GRD-AC21 %v, %s: %q does not stand before the text %q", fields, where, other, text)
				}
			}
		})
		if err := s.DeleteSubmission(id); err != nil {
			t.Fatal(err)
		}
	}
	said := func(kind string) string { return "What the " + kind + " says" }
	for _, spelled := range spellings {
		for set := 1; set < 1<<len(kinds); set++ {
			fields, text := map[string]string{}, ""
			for i, kind := range kinds {
				if set&(1<<i) != 0 {
					fields[spelled(kind)] = said(kind)
					if text == "" {
						text = said(kind)
					}
				}
			}
			check(fields, text)
		}
	}
	// Each in a spelling of its own, so that no order of the names helps.
	check(map[string]string{"message": said("message"), "Body": said("body"), "CONTENT": said("content")}, said("message"))
	check(map[string]string{"MESSAGE": said("message"), "body": said("body"), "Content": said("content")}, said("message"))
	check(map[string]string{"body": said("body"), "CONTENT": said("content")}, said("body"))
	check(map[string]string{"message": "", "BODY": said("body"), "content": said("content")}, said("body"))
}

func sorted(fields map[string]string) (keys []string) {
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestAPreviewLeavesOutOnlyWhatStandsAboveIt(t *testing.T) { // GRD-AC20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	for i, tt := range []struct {
		fields       map[string]string
		shown, never []string // in the preview; never is what the name and the address say already
	}{
		{map[string]string{"name": "C", "subject": "Refund please", "from": "Oslo office"}, []string{"Refund please", "Oslo office"}, []string{"name C"}},
		{map[string]string{"NAME": "Chris", "Subject": "Refund please", "FROM": "Oslo office", "rating": "5"}, []string{"Refund please", "Oslo office", "rating 5"}, []string{"Chris"}},
		{map[string]string{"name": "Chris", "email": "chris@example.com", "subject": "Refund please"}, []string{"Refund please"}, []string{"Chris", "chris@example.com"}},
		{map[string]string{"email": "chris@example.com", "subject": "Refund please", "from": "Oslo office"}, []string{"Refund please", "Oslo office"}, []string{"chris@example.com"}},
		{map[string]string{"from": "Oslo office", "subject": "Refund please"}, []string{"Refund please"}, []string{"Oslo office"}},
		{map[string]string{"subject": "Refund please", "rating": "5"}, []string{"rating 5"}, []string{"Refund please"}},
		{map[string]string{"name": "Chris", "Full Name": "Chris Berg", "rating": "5"}, []string{"Chris Berg", "rating 5"}, nil},
		{map[string]string{"name": " ", "full_name": "Chris Berg", "rating": "5"}, []string{"rating 5"}, []string{"Chris Berg"}},
	} {
		id := fmt.Sprintf("m%d", i)
		tt.fields["zz"] = "findme"
		accepted(t, s, "f1", id, time.Minute, tt.fields)
		for where, row := range listed(t, v, "f1", id, "findme") {
			// After the name and the address, wherever they stand.
			_, preview, ok := strings.Cut(row.body, "cell-preview")
			if !ok {
				_, preview, ok = strings.Cut(row.body, "recent-line")
			}
			if !ok {
				t.Errorf("GRD-AC20 %v: %s has no preview: %q", tt.fields, where, row.words)
				continue
			}
			_, preview, _ = strings.Cut(preview, ">")
			preview, _, _ = strings.Cut(preview, "<")
			preview = html.UnescapeString(preview)
			for _, want := range tt.shown {
				if !strings.Contains(preview, want) {
					t.Errorf("GRD-AC20 %v: the preview in %s is %q, without %q", tt.fields, where, preview, want)
				}
			}
			for _, no := range tt.never {
				if strings.Contains(preview, no) {
					t.Errorf("GRD-AC20 %v: the preview in %s is %q, and %q stands above it", tt.fields, where, preview, no)
				}
			}
		}
		if err := s.DeleteSubmission(id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAListShowsTheStartOfALongTextAndTheMessageAllOfIt(t *testing.T) { // GRD-AC20, GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	// long is one capital, then letters of 1 to 4 bytes. Wherever a list has the
	// capital, its text is whole, or cut at the limit with "…" after it.
	long := func(first, letter string, length int) string { return first + strings.Repeat(letter, length-1) }
	check := func(where, body, first, letter string, length, limit int) {
		t.Helper()
		found := regexp.MustCompile(first+`(?:`+letter+`)+…?`).FindAllString(html.UnescapeString(body), -1)
		if len(found) == 0 {
			t.Errorf("GRD-AC20 %s does not show the text of %d %q", where, length, letter)
		}
		for _, got := range found {
			n := utf8.RuneCountInString(strings.TrimSuffix(got, "…"))
			if whole := n == length && !strings.HasSuffix(got, "…"); length <= limit && !whole {
				t.Errorf("GRD-AC20 %s cuts a text of %d %q, and may show %d", where, length, letter, limit)
			} else if cut := strings.HasSuffix(got, "…") && (n == limit || n == limit-1); length > limit && !cut {
				t.Errorf("GRD-AC20 %s shows %d of %d %q, want %d and \"…\"", where, n, length, letter, limit)
			}
		}
		if strings.Contains(body, "\uFFFD") || !utf8.ValidString(body) {
			t.Errorf("GRD-AC20 %s cuts in the middle of %q", where, letter)
		}
	}
	for i, letter := range []string{"w", "ğ", "漢", "😀"} {
		for j, over := range []int{0, 1, 700} {
			id := fmt.Sprintf("m%d-%d", i, j)
			name, text := long("N", letter, 100+over), long("M", letter, 200+over)
			fields := map[string]string{"name": name, "message": text, "zz": "findme"}
			accepted(t, s, "f1", id, time.Minute, fields)
			for where, row := range listed(t, v, "f1", id, "findme") {
				// With what a screen reader is told: a label, a title.
				check(where+", the name", row.body, "N", letter, 100+over, 100)
				check(where+", the preview", row.body, "M", letter, 200+over, 200)
			}
			bothWays(t, v, "/admin/forms/f1/submissions/"+id, func(where string, a answer) {
				if !strings.Contains(a.words, name) || !strings.Contains(a.words, text) {
					t.Errorf("GRD-AC21 %s does not show all of a name and a text of %d %q", where, 200+over, letter)
				}
			})
			held(t, s, "f1", "h"+id, time.Minute, fields)
			_, row, _ := strings.Cut(mainOf(must(t, v.get("/admin/quarantine"), 200)).body, "<tbody")
			row, _, _ = strings.Cut(row, "</tbody>")
			check("the quarantine, the name", row, "N", letter, 100+over, 100)

			// Without a text the preview is made of the other fields, names and all.
			accepted(t, s, "f1", "odd"+id, time.Minute, map[string]string{"name": "Ada", "k" + long("K", letter, 150): long("V", letter, 200+over), "zz": "findme"})
			for where, row := range listed(t, v, "f1", "odd"+id, "findme") {
				longest := regexp.MustCompile(`kK(?:`+letter+`)+ ?(?:V(?:`+letter+`)*)?…?`).FindAllString(row.words, -1)
				for _, got := range longest {
					if n := utf8.RuneCountInString(got); n > 201 || !strings.HasSuffix(got, "…") {
						t.Errorf("GRD-AC20 %s shows %d characters of a field and its value, and may show 200 and \"…\"", where, n)
					}
				}
				if len(longest) == 0 {
					t.Errorf("GRD-AC20 %s does not show the field", where)
				}
			}
			if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAPageOfTheLongestMessagesStaysSmall(t *testing.T) { // GRD-AC20, GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	big := strings.Repeat("w", 12<<10) // 100 of them are over 1 MB
	kinds := []map[string]string{
		{"name": big}, {"name": "Ada", "message": big}, {"email": big + "@example.com"}, {"name": "Ada", "email": big + "@example.com"},
		{"rating": big}, {"name": "Ada", "k" + big: "5"}, {"subject": big, "from": "Oslo"},
	}
	// One kind that is not cut is too little for 1 MB, so its text is looked for
	// too. The quarantine shows all of the first message beside its list.
	small := func(path string) {
		t.Helper()
		a := must(t, v.get(path), 200)
		if len(a.body) >= 1<<20 {
			t.Errorf("GRD-AC20 %s is %d KB, want less than 1 MB", path, len(a.body)>>10)
		}
		list := mainOf(a).body
		if strings.Contains(path, "quarantine") {
			_, list, _ = strings.Cut(list, "<tbody")
			list, _, _ = strings.Cut(list, "</tbody>")
		}
		if !strings.Contains(list, "www") {
			t.Fatalf("%s shows none of the messages", path)
		}
		if strings.Contains(list, strings.Repeat("w", 201)) {
			t.Errorf("GRD-AC20 %s has more than 200 characters of a long text", path)
		}
	}
	for i := range 100 {
		fields := map[string]string{"zz": "findme"}
		for k, value := range kinds[i%len(kinds)] {
			fields[k] = value
		}
		ago := time.Hour - time.Duration(i)*time.Second
		accepted(t, s, "f1", fmt.Sprintf("m%d", i), ago, fields)
		held(t, s, "f1", fmt.Sprintf("h%d", i), ago, fields)
		if i == 4 || i == len(kinds)-1 { // Home shows five: all kinds in two looks
			small("/admin")
		}
	}
	for _, path := range []string{"/admin/forms/f1?size=100", "/admin/search?q=findme", "/admin", "/admin/quarantine?size=100"} {
		small(path)
	}
}

func TestAnAddressThatNamesTheSenderIsThereOnce(t *testing.T) { // GRD-D23, GRD-AC20
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	for i, tt := range []struct {
		fields map[string]string
		want   int
	}{
		{map[string]string{"email": "ada@example.com"}, 1},
		{map[string]string{"EMAIL": "ada@example.com", "name": "  "}, 1},
		{map[string]string{"email": "ada@example.com", "name": "ada@example.com"}, 1},
		{map[string]string{"email": "ada@example.com", "name": "Ada"}, 1},
	} {
		id := fmt.Sprintf("m%d", i)
		tt.fields["message"] = "Hello"
		accepted(t, s, "f1", id, time.Minute, tt.fields)
		if row := theRow(t, must(t, v.get("/admin/forms/f1"), 200), id); strings.Count(row.words, "ada@example.com") != tt.want {
			t.Errorf("GRD-D23 %v: the row says %q, want the address once", tt.fields, row.words)
		}
		bothWays(t, v, "/admin/forms/f1/submissions/"+id, func(where string, a answer) {
			_, head, _ := strings.Cut(a.body, `class="message-head"`)
			head, _, _ = strings.Cut(head, "<hr")
			if n := strings.Count(piece(a, "the head", "<div "+head).words, "ada@example.com"); n != tt.want {
				t.Errorf("GRD-D23 %v, %s: the address is there %d times over the fields, want once", tt.fields, where, n)
			}
		})
	}
}

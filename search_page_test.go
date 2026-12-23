package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

// The page of search (T9).

const thereAreMore = "There are more. Add a word to narrow it down."

var searchHit = regexp.MustCompile(`href="/admin/forms/([^/"]+)/submissions/([^/"?]+)(?:\?[^"]*)?"`)

// hits are the messages a page of search shows, from top to bottom.
func hits(a answer) (out []string) {
	for _, m := range searchHit.FindAllStringSubmatch(mainOf(a).body, -1) {
		out = append(out, m[2])
	}
	return out
}

func TestSearchShowsAcceptedMessagesWithTheirForm(t *testing.T) { // GRD-AC22, search.results.1, 2, 3
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	aForm(t, s, "f2", "Contact")
	accepted(t, s, "f1", "a", 2*time.Hour, map[string]string{"name": "Ada Lind", "message": "Boxes for tea"})
	held(t, s, "f1", "h", time.Hour, map[string]string{"name": "A seller", "message": "Cheap boxes"})
	accepted(t, s, "f2", "b", time.Hour, map[string]string{"email": "omar@example.com", "wants": "boxes"})
	accepted(t, s, "f2", "c", time.Hour, map[string]string{"name": "Kenji", "message": "Labels"})
	v := admin(t, r)
	a := must(t, v.get("/admin/search?q=boxes"), 200)
	if got := hits(a); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("GRD-AC22 it finds %v, want the two accepted ones, the newest first", got)
	}
	if words := mainOf(a).words; strings.Contains(words, "A seller") || !strings.Contains(words, "2 results for boxes") {
		t.Errorf("GRD-AC22 it says %q", words)
	}
	rows := strings.Split(mainOf(a).body, "/submissions/")[1:]
	for i, want := range [][2]string{{"omar@example.com", "Contact"}, {"Ada Lind", "Quote request"}} {
		if i >= len(rows) {
			break
		}
		if _, words := readHTML("<a " + rows[i]); !strings.Contains(words, want[0]) || !strings.Contains(words, want[1]) {
			t.Errorf("GRD-AC22 result %d is %q, want %q of the form %q", i+1, words, want[0], want[1])
		}
	}
	a = must(t, v.get("/admin/search?q=labels"), 200)
	if words := mainOf(a).words; !strings.Contains(words, "1 result for labels") {
		t.Errorf("GRD-AC22 it says %q", words)
	}
	a = must(t, v.get("/admin/search?q=nowhere"), 200)
	if words := mainOf(a).words; !strings.Contains(words, "Nothing matched") || !slices.Contains(hrefs(mainOf(a), "Check quarantine"), "/admin/quarantine") {
		t.Errorf("GRD-AC22 with nothing found it says %q", words)
	}
	for _, path := range []string{"/admin/search", "/admin/search?q=", "/admin/search?q=+++"} {
		a := must(t, v.get(path), 200)
		if words := mainOf(a).words; !strings.Contains(words, "Matches are across every field of every accepted submission.") || strings.Contains(words, "Nothing matched") || len(hits(a)) != 0 {
			t.Errorf("GRD-AC22 %s says %q", path, words)
		}
	}
}

func TestSearchTakesAnythingThatIsTyped(t *testing.T) { // GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "O'Brien", "message": `20% off "boxes"`})
	v := admin(t, r)
	for typed, finds := range map[string]bool{
		`"boxes"`: true, `20%`: true, `O'Brien`: true, `"`: false, `%`: false, `50%_`: false, `'; DROP TABLE submissions;--`: false,
		`<script>alert(1)</script>`: false, `"><img src=x onerror=alert(2)>`: false, `{{.Nav}}`: false, `boxes AND`: false, `NEAR(boxes, 2)`: false,
		`data:boxes`: false, `^boxes*`: true, "\x00": false, "caf\xe9 ü 漢字": false, `&amp;`: false, strings.Repeat("w", 4000): false,
	} {
		a := must(t, v.get("/admin/search?"+url.Values{"q": {typed}}.Encode()), 200)
		if got := len(hits(a)) == 1; got != finds {
			t.Errorf("GRD-AC22 %.40q finds the message: %v, want %v", typed, got, finds)
		}
		onlyWords(t, a.path, a)
		if strings.ContainsAny(typed, "\x00\xe9") {
			continue // no page can show them
		}
		inField := slices.ContainsFunc(a.elements, func(el element) bool { return el.attr("name") == "q" && el.attr("value") == typed })
		if words := mainOf(a).words; !inField || !strings.Contains(words, typed) {
			t.Errorf("GRD-AC22 %.40q is not shown as typed: in the field %v, in %.200q", typed, inField, words)
		}
	}
}

func TestSearchShowsThe50NewestAndSaysWhenThereAreMore(t *testing.T) { // GRD-D24, GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	v := admin(t, r)
	many(t, s, "f1", 50)
	held(t, s, "f1", "h", time.Hour, map[string]string{"message": "boxes"}) // it would be the 51st
	want := make([]string, 50)
	for i := range want {
		want[i] = fmt.Sprintf("f1-%d", i+1)
	}
	look := func(hint bool) {
		t.Helper()
		a := must(t, v.get("/admin/search?q=boxes"), 200)
		if got := hits(a); !slices.Equal(got, want) {
			t.Errorf("GRD-D24 it shows %d messages, %.60v…, want the 50 newest", len(got), got)
		}
		if got := strings.Contains(a.words, thereAreMore); got != hint {
			t.Errorf("GRD-D24 with %d that match it says %q: %v, want %v", len(ids(t, s, "f1"))-1, thereAreMore, got, hint)
		}
	}
	look(false)
	// One older, which says "boxes" more often than any other.
	accepted(t, s, "f1", "older", 48*time.Hour, map[string]string{"message": "boxes boxes boxes"})
	look(true)
}

func TestSearchIsNeverFalseWhenAQueryFails(t *testing.T) { // GRD-AC22, design E9
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	accepted(t, s, "f1", "a", time.Hour, map[string]string{"name": "Ada", "message": "Boxes"})
	v := admin(t, r)
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/admin/search?q=boxes") }, func(where string, a answer) {
		if a.status != 200 {
			inTheLook(t, "GRD-AC22 "+where, a, 500, "Something went wrong")
			return
		}
		if !strings.Contains(a.words, notAll) {
			t.Errorf("GRD-AC22 %s: no warning", where)
		}
		if got := hits(a); len(got) != 1 || strings.Contains(a.words, "Nothing matched") {
			t.Errorf("GRD-AC22 %s: it shows %v and says %q", where, got, mainOf(a).words)
		}
	})
}

func TestASearchCountsItsFirst50DifferentWords(t *testing.T) { // GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	word := func(kind string, n int) (out []string) {
		for i := range n {
			out = append(out, fmt.Sprintf("%s%05d", kind, i))
		}
		return out
	}
	there := word("word", 60)
	accepted(t, s, "f1", "m", time.Hour, map[string]string{"message": strings.Join(there, " ")})
	v := admin(t, r)
	for _, tt := range []struct {
		what  string
		words []string
		found bool
	}{
		{"50 that are there, then one that is not", append(slices.Clone(there[:50]), "absent"), true},
		{"49 that are there, then one that is not", append(slices.Clone(there[:49]), "absent"), false},
		{"one of them 60 times, then one that is not", append(slices.Repeat(there[:1], 60), "absent"), false},
		{"one of them 5,000 times", slices.Repeat(there[:1], 5000), true},
		{"50 that are there, then 20,000 that are not", append(slices.Clone(there[:50]), word("absent", 20_000)...), true},
	} {
		a := v.get("/admin/search?q=" + strings.Join(tt.words, "+"))
		if a.status != 200 {
			t.Errorf("GRD-AC22 %s: %d", tt.what, a.status)
		} else if found := len(hits(a)) == 1; found != tt.found {
			t.Errorf("GRD-AC22 %s: found %v, want %v", tt.what, found, tt.found)
		}
	}
}

// joiners are what can stand between two words: all of ASCII that is no letter
// or digit, and some of what is beyond it.
func joiners() (all []string) {
	for r := rune(1); r < 0x7F; r++ {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			all = append(all, string(r))
		}
	}
	return append(all, "—", "·", "’", "…", "€", "°", "\u00a0", "\u200b", "\u2028", "😀", "。", "--", ".-_", "@.")
}

func TestASearchCountsTheSameWordsWhateverJoinsThem(t *testing.T) { // GRD-AC22
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	var there, gone []string
	for i := range 50 {
		there, gone = append(there, fmt.Sprintf("word%02d", i)), append(gone, fmt.Sprintf("gone%02d", i))
	}
	accepted(t, s, "f1", "m", time.Hour, map[string]string{"message": strings.Join(there, " ")})
	v := admin(t, r)
	for _, j := range joiners() {
		for what, tt := range map[string]struct {
			words []string
			found bool
		}{
			"50 that are there, then 50 that are not": {append(slices.Clone(there), gone...), true},
			"49 that are there, then one that is not": {append(slices.Clone(there[:49]), gone[0]), false},
			"one that is not, then 50 that are there": {append([]string{gone[0]}, there...), false},
		} {
			a := v.get("/admin/search?" + url.Values{"q": {strings.Join(tt.words, j)}}.Encode())
			if a.status != 200 {
				t.Errorf("GRD-AC22 joined with %+q, %s: %d", j, what, a.status)
			} else if found := len(hits(a)) == 1; found != tt.found {
				t.Errorf("GRD-AC22 joined with %+q, %s: found %v, want %v", j, what, found, tt.found)
			}
		}
		// Some joined, some with a space: the words are counted over all of them.
		mixed := strings.Join(there[:20], j) + " " + strings.Join(there[20:40], j) + " " + strings.Join(append(slices.Clone(there[40:]), gone...), j)
		if a := v.get("/admin/search?" + url.Values{"q": {mixed}}.Encode()); len(hits(a)) != 1 {
			t.Errorf("GRD-AC22 joined with %+q in three parts, 50 that are there and then 50 that are not: not found", j)
		}
	}
}

func TestANormalSearchFindsWhatItLooksLike(t *testing.T) { // GRD-AC22
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	for id, text := range map[string]string{
		"ada": "Write to ada@example.com please", "turned": "The example.com of ada", "bob": "bob@example.com",
		"hyphen": "A well-known shop", "spaced": "A well known shop", "backwards": "It is known well",
		"obrien": "Mrs O'Brien called", "brien": "Brien, from O", "accents": "Two cafés in Zürich, one Café", "plain": "One cafe in Zurich",
		"number": "Order 2026-12-21, no. 4.5", "file": "my_file_name.pdf", "greek": "Καλημέρα",
	} {
		accepted(t, s, "f1", id, time.Hour, map[string]string{"message": text})
	}
	v := admin(t, r)
	for query, want := range map[string]string{
		"ada@example.com": "ada", "ADA@Example.com": "ada", "example.com": "ada bob turned", "ada example.com": "ada turned", "@example.com": "ada bob turned",
		"well-known": "hyphen spaced", "well known": "backwards hyphen spaced", "known-well": "backwards",
		"O'Brien": "obrien", "o'brien called": "obrien", "brien o": "brien obrien",
		"café": "accents plain", "cafe": "accents plain", "cafés": "accents", "ZURICH": "accents plain", "Zürich café": "accents plain",
		"2026-12-21": "number", "21-12-2026": "", "4.5": "number", "my_file_name.pdf": "file", "file_name": "file", "name_file": "", "ΚΑΛΗΜΈΡΑ": "greek", "καλημέρα": "greek",
		"shop?": "hyphen spaced", "sho": "", "\"well shop\"": "hyphen spaced", "...": "",
	} {
		a := must(t, v.get("/admin/search?"+url.Values{"q": {query}}.Encode()), 200)
		var ids []string
		for _, m := range searchHit.FindAllStringSubmatch(a.body, -1) {
			ids = append(ids, m[2])
		}
		slices.Sort(ids)
		if got := strings.Join(ids, " "); got != want {
			t.Errorf("GRD-AC22 %q finds %q, want %q", query, got, want)
		}
	}
}

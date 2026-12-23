package webhook_test

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
)

// What Slack and Discord take of a message, by their own pages, read 2026-12-22, and
// what a chat notice says of a part that does not fit. The tests read what is sent, as
// the service does, and know nothing of how it is made.

// address is the one of a chat, without a network: it keeps what it is sent.
type address [][]byte

func (a *address) RoundTrip(r *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(r.Body)
	*a = append(*a, body)
	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, err
}

// posted is what the address of a form gets for one message.
func posted(t *testing.T, format string, form store.Form, sub store.Submission) [][]byte {
	t.Helper()
	var got address
	form.WebhookURL, form.WebhookFormat = "https://chat.example/hook", format
	by := webhook.Sender{Client: &http.Client{Transport: &got}}
	if err := by.Send(form, sub); err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatalf("%s got nothing", format)
	}
	return got
}

// size is how long a text is for either service. Neither page says how it counts an
// emoji: as one or as the two halves of UTF-16. So the larger number has to fit.
func size(s string) int { return len(utf16.Encode([]rune(s))) }

// taken are the texts of one post, and what the service would refuse in it. Blanks at
// the ends are dropped by Discord, so a text of blanks alone is an empty one.
type taken struct{ texts, refused []string }

func (k *taken) text(what, s string, most int) int {
	k.texts = append(k.texts, s)
	if n := size(s); strings.TrimSpace(s) == "" || n > most {
		k.refused = append(k.refused, fmt.Sprintf("%s has %d characters, want 1 to %d", what, n, most))
	}
	return size(s)
}

func (k *taken) number(what string, n, least, most int) {
	if n < least || n > most {
		k.refused = append(k.refused, fmt.Sprintf("%d %s, want %d to %d", n, what, least, most))
	}
}

// bySlack is docs.slack.dev: a text has 1 to 3000 characters, one in a header 150; a
// message has 50 blocks, a section 10 fields of 2000, a context 10 elements.
func bySlack(t *testing.T, payload []byte) (k taken) {
	t.Helper()
	type text struct{ Type, Text string }
	var p struct {
		Text   string
		Blocks []struct {
			Type             string
			Text             *text
			Fields, Elements []text
		}
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatal(err)
	}
	k.text("the text beside the blocks", p.Text, 3000)
	k.number("blocks", len(p.Blocks), 1, 50)
	for _, b := range p.Blocks {
		most := 3000
		switch b.Type {
		case "header":
			most = 150
			if b.Text == nil {
				k.refused = append(k.refused, "a header has no text")
			}
		case "section":
			if b.Text == nil {
				k.number("fields in a section without a text", len(b.Fields), 1, 10)
			}
			k.number("fields in a section", len(b.Fields), 0, 10)
		case "context":
			k.number("elements in a context", len(b.Elements), 1, 10)
		}
		if b.Text != nil {
			k.text("the text of a "+b.Type, b.Text.Text, most)
		}
		for _, f := range b.Fields {
			k.text("a field", f.Text, 2000)
		}
		for _, e := range b.Elements {
			k.text("an element", e.Text, 3000)
		}
	}
	return k
}

// byDiscord is docs.discord.com: a title and a field's name have 256 characters, a
// value 1024, a description 4096, a footer 2048; 25 fields, and 6000 in all.
func byDiscord(t *testing.T, payload []byte) (k taken) {
	t.Helper()
	var p struct {
		Content string
		Embeds  []struct {
			Title, Description string
			Footer             struct{ Text string }
			Fields             []struct{ Name, Value string }
		}
	}
	if err := json.Unmarshal(payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.Content != "" {
		k.text("the content", p.Content, 2000)
	}
	k.number("embeds", len(p.Embeds), 1, 10)
	all := 0
	for _, e := range p.Embeds {
		all += k.text("a title", e.Title, 256)
		if e.Description != "" {
			all += k.text("a description", e.Description, 4096)
		}
		if e.Footer.Text != "" {
			all += k.text("a footer", e.Footer.Text, 2048)
		}
		k.number("fields", len(e.Fields), 0, 25)
		for _, f := range e.Fields {
			all += k.text("the name of a field", f.Name, 256) + k.text("a value", f.Value, 1024)
		}
	}
	k.number("characters in all", all, 1, 6000)
	return k
}

var chats = map[string]func(*testing.T, []byte) taken{"slack": bySlack, "discord": byDiscord}

// notice is all that a chat shows of a message. It fails for what the chat refuses.
func notice(t *testing.T, format string, form store.Form, sub store.Submission) string {
	t.Helper()
	var texts []string
	for _, payload := range posted(t, format, form, sub) {
		k := chats[format](t, payload)
		if len(k.refused) > 0 {
			t.Errorf("%s refuses it: %q", format, k.refused[:min(5, len(k.refused))])
		}
		texts = append(texts, k.texts...)
	}
	return strings.Join(texts, "\n")
}

// How a notice says that there is more: fields as the email says it, and of a text
// that it goes on, or how many characters are shown.
var (
	moreFields = regexp.MustCompile(`And (\d+) more field(s?)\.`)
	moreText   = regexp.MustCompile(`(?i)\bgoes on\b|\bfirst [\d,]+ characters\b`)
)

// filled is a message of so many fields. Each begins with a number of its own, the
// name as "f007" and the value as "v007", and goes on with the letter.
type filled struct {
	letter             string
	form, names, texts int // how long, as size counts it; the form's is the letter alone, or 0 for another
	fields             int
}

func (f filled) of(start string, long int) string {
	return start + strings.Repeat(f.letter, max(0, (long-len(start))/size(f.letter)))
}

// fits sends f to a chat. It has to be taken, to say what is not in it and nothing
// more, and to end between two letters.
func (f filled) fits(t *testing.T, format string) {
	t.Helper()
	data := map[string]string{}
	for i := range f.fields {
		data[f.of(fmt.Sprintf("f%03d", i), f.names)] = f.of(fmt.Sprintf("v%03d", i), f.texts)
	}
	named := "Contact"
	if f.form > 0 {
		named = f.of("", f.form)
	}
	shows := notice(t, format, store.Form{ID: "f1", Name: named}, store.Submission{Data: data})

	missing, letters, seen := 0, 0, strings.Count(shows, f.letter)
	for name, value := range data {
		if !strings.Contains(shows, value[:4]) {
			missing++
			continue
		}
		if !strings.Contains(shows, name[:4]) {
			t.Errorf("%s shows the value %s without its name", format, value[:4])
		}
		letters += strings.Count(name+value, f.letter)
	}
	said, plural := 0, ""
	if m := moreFields.FindStringSubmatch(shows); m != nil {
		said, _ = strconv.Atoi(m[1])
		plural = m[2]
	}
	if said != missing || missing > 0 && (plural == "s") != (missing > 1) {
		t.Errorf("%s leaves out %d of %d fields, and says %q", format, missing, f.fields, moreFields.FindString(shows))
	}
	switch {
	case f.form > 0: // the form is named more than once, so its letters say nothing
		if !strings.Contains(shows, named) && !strings.Contains(shows, "…") {
			t.Errorf("%s cuts the form's name, and does not say so", format)
		}
	case f.names > 100:
		if seen < letters && !strings.Contains(shows, "…") {
			t.Errorf("%s shows %d of %d letters, and nothing says that something is cut", format, seen, letters)
		}
	default: // what is cut can only be a value
		if goesOn := moreText.MatchString(shows); goesOn != (seen < letters) {
			t.Errorf("%s shows %d of %d letters of what it shows, and says that there is more: %v", format, seen, letters, goesOn)
		}
	}
	// Long enough to be of use: as many fields and letters as the email has, and more.
	least := 1
	if f.names+f.texts < 200 {
		least = min(f.fields, 24)
	}
	if shown := f.fields - missing; shown < least {
		t.Errorf("%s shows %d of %d fields, want at least %d", format, shown, f.fields, least)
	}
	if f.fields == 1 && seen*size(f.letter) < min(f.texts-4, 900)-size(f.letter) {
		t.Errorf("%s shows %d letters of a text of %d", format, seen, f.texts)
	}
	rest := strings.ReplaceAll(shows, f.letter, "")
	for _, part := range f.letter + "\uFFFD" {
		if part > unicode.MaxASCII && strings.ContainsRune(rest, part) {
			t.Fatalf("%s: a letter is cut in two: %U is left of %q", format, part, f.letter)
		}
	}
}

// letters are what a text is made of: of one byte and of up to four, two that are one
// for a reader, a flag, and a family.
var letters = []string{"Z", "ü", "漢", "😀", "Z\u0301", "-🇩🇪", "👨\u200d👩\u200d👧"}

// TestAChatTakesEveryNotice is for each limit of either service: at it, one below and
// one above, and far above.
func TestAChatTakesEveryNotice(t *testing.T) { // GRD-AC26, fix-end R2
	t.Parallel()
	around := func(limits ...int) (all []int) {
		for _, n := range limits {
			all = append(all, n-1, n, n+1)
		}
		return all
	}
	long := around(65, 128, 256, 1000, 1024, 2000, 3000, 6000)
	groups := map[string][]filled{}
	add := func(group string, f filled) { groups[group] = append(groups[group], f) }
	for _, l := range letters {
		for _, n := range append(long, 5, 60_000) {
			add("a text", filled{letter: l, names: 4, texts: n, fields: 1})
			add("the name of a field", filled{letter: l, names: n, texts: 9, fields: 1})
			add("the name of a form", filled{letter: l, form: n, names: 4, texts: 9, fields: 1})
		}
		for _, n := range around(134, 135, 240, 241, 2983) { // with words before it
			add("the name of a form", filled{letter: l, form: n, names: 4, texts: 9, fields: 1})
		}
		add("all at once", filled{letter: l, form: 256, names: 256, texts: 1024, fields: 25})
		add("all at once", filled{letter: l, form: 3000, names: 2000, texts: 3000, fields: 60})
	}
	for _, n := range append(around(5, 10, 25, 50, 240, 245, 250), 1, 1000) {
		for _, long := range []int{4, 60, 200, 230, 1024, 3000} {
			add("many fields", filled{letter: "ü", names: 4, texts: long, fields: n})
			add("many fields", filled{letter: "ü", names: 60, texts: long, fields: n})
		}
	}
	for format := range chats {
		for group, all := range groups {
			t.Run(format+", "+group, func(t *testing.T) {
				t.Parallel()
				wrong := 0
				for _, f := range all {
					if !t.Run(fmt.Sprintf("%+v", f), func(t *testing.T) { f.fits(t, format) }) {
						wrong++
					}
					if wrong == 3 { // enough to see what is wrong
						return
					}
				}
			})
		}
	}
}

// TestAChatNoticeHasNoFieldWithoutAValue: either service refuses the whole message for
// one. Nothing was left out then, so nothing says so.
func TestAChatNoticeHasNoFieldWithoutAValue(t *testing.T) { // GRD-AC26, fix-end R2
	t.Parallel()
	form := store.Form{ID: "f1", Name: "Contact"}
	for format := range chats {
		for _, blank := range []string{"", " ", "\r\n\t", "\u00a0\u3000"} {
			shows := notice(t, format, form, store.Submission{Data: map[string]string{"name": "Ann", "phone": blank, "message": "Hello"}})
			if strings.Contains(shows, "phone") || !strings.Contains(shows, "Ann") || !strings.Contains(shows, "Hello") {
				t.Errorf("%s with %q for a phone: %q", format, blank, shows)
			}
			if moreFields.MatchString(shows) || moreText.MatchString(shows) {
				t.Errorf("%s says that there is more, with %q for a phone: %q", format, blank, shows)
			}
			for what, data := range map[string]map[string]string{"nothing filled in": {"name": blank, "message": blank}, "no field": {}} {
				if shows := notice(t, format, form, store.Submission{Data: data}); !strings.Contains(shows, "Contact") {
					t.Errorf("%s with %s does not name the form: %q", format, what, shows)
				}
			}
		}
	}
}

// TestAChatNoticeNamesAFieldWithoutAName as the message's page does: it has no name.
func TestAChatNoticeNamesAFieldWithoutAName(t *testing.T) { // GRD-AC26, fix-end R2
	t.Parallel()
	noName := regexp.MustCompile(`(?i)\bno name\b`)
	for format := range chats {
		for _, long := range []int{1, 300} { // a chat may show them in different ways
			data := map[string]string{"": strings.Repeat("first ", long), "  ": strings.Repeat("other ", long), "name": "Ann"}
			shows := notice(t, format, store.Form{ID: "f1", Name: "Contact"}, store.Submission{Data: data})
			for _, want := range []string{"first", "other", "Ann"} {
				if !strings.Contains(shows, want) {
					t.Errorf("%s does not show %q: %.300q", format, want, shows)
				}
			}
			if n := len(noName.FindAllString(shows, -1)); n != 2 {
				t.Errorf("%s says %d times that a field has no name, want 2: %.300q", format, n, shows)
			}
		}
	}
}

// TestAPlainNotificationHasEveryFieldWhole: somebody's own program reads it, and has
// none of the limits of a chat.
func TestAPlainNotificationHasEveryFieldWhole(t *testing.T) { // GRD-R1, fix-end R2
	t.Parallel()
	want := map[string]string{"": "nameless", "phone": "", "notes": " \n", "message": strings.Repeat("漢😀", 9000), strings.Repeat("n", 3000): "x"}
	for i := range 300 {
		want[fmt.Sprint("f", i)] = "v"
	}
	for _, payload := range posted(t, "generic", store.Form{ID: "f1", Name: "Contact"}, store.Submission{Data: want}) {
		var got struct{ Fields map[string]string }
		if err := json.Unmarshal(payload, &got); err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got.Fields, want) {
			t.Errorf("it has %d fields, want all %d as they were sent", len(got.Fields), len(want))
		}
	}
}

// TestANotificationSaysWhenTheMessageWasSent, and not when the notification was: one
// that was held is told of days later. All three say it in UTC, as the email does.
func TestANotificationSaysWhenTheMessageWasSent(t *testing.T) { // GRD-AC26, fix-end R3
	t.Parallel()
	west := time.FixedZone("west", -5*60*60)
	for _, sent := range []time.Time{
		time.Date(2024, 2, 29, 23, 59, 59, 0, time.UTC),
		time.Date(2025, 12, 31, 22, 30, 0, 0, west), // the next year in UTC
	} {
		form := store.Form{ID: "f1", Name: "Contact"}
		sub := store.Submission{ID: "s1", CreatedAt: sent, Data: map[string]string{"name": "Ann"}}
		at := func(format, name string) []string {
			var all []string
			for _, payload := range posted(t, format, form, sub) {
				for _, m := range regexp.MustCompile(`"`+name+`":"([^"]*)"`).FindAllStringSubmatch(string(payload), -1) {
					all = append(all, m[1])
				}
			}
			return all
		}
		want := []string{sent.UTC().Format(time.RFC3339)}
		for format, name := range map[string]string{"generic": "submitted_at", "": "submitted_at", "discord": "timestamp"} {
			if got := at(format, name); !slices.Equal(got, want) {
				t.Errorf("%q says that it was sent at %q, want %q", format, got, want)
			}
		}
		if shows, day := notice(t, "slack", form, sub), sent.UTC().Format("2006-01-02"); !strings.Contains(shows, day) {
			t.Errorf("slack does not say that it was sent on %s: %q", day, shows)
		}
	}
}

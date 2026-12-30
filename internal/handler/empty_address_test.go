package handler

import (
	"fmt"
	"maps"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// typed is one field as it was typed.
type typed struct{ name, value string }

// sendAs posts fields to a form, as a browser sends them or in parts, for a
// person or for a program, each time from a computer of its own.
func (in *inside) sendAs(path string, inParts, program bool, from string, fields ...typed) answered {
	in.t.Helper()
	kind, body := "multipart/form-data; boundary=zz", ""
	if inParts {
		var each [][2]string
		for _, f := range fields {
			each = append(each, field(`name="`+f.name+`"`, f.value))
		}
		body = parts(each...)
	} else {
		kind = "application/x-www-form-urlencoded"
		var each []string
		for _, f := range fields {
			each = append(each, url.QueryEscape(f.name)+"="+url.QueryEscape(f.value))
		}
		body = strings.Join(each, "&")
	}
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", kind)
	r.Header.Set("Accept", map[bool]string{true: "application/json", false: "text/html"}[program])
	r.Header.Set("X-Forwarded-For", from)
	return in.do(r)
}

// emailsSent is a mailer that keeps what it was to send.
type emailsSent chan store.Submission

func (e emailsSent) SendNotification(_ store.Form, sub store.Submission) error {
	e <- sub
	return nil
}

type chatsSent chan store.Submission

func (c chatsSent) Send(_ store.Form, sub store.Submission) error {
	c <- sub
	return nil
}

// An address field left empty counts as no address: the message is taken, and it
// is stored, judged and sent like the same one without the field.
func TestAnAddressLeftEmptyIsNoAddress(t *testing.T) { // GRD-D27
	t.Parallel()
	in := newInside(t)
	emails, chats := make(emailsSent, 1), make(chatsSent, 1)
	in.submit.Notifier, in.submit.Webhook = emails, chats
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact", EmailTo: "me@example.com", WebhookURL: "https://hooks.example/a", WebhookFormat: "slack"}); err != nil {
		t.Fatal(err)
	}
	for _, rule := range [][3]string{{screen.KindBlock, screen.TypeKeyword, "zeppelin"}, {screen.KindAllow, screen.TypeEmail, "friend@example.org"}} {
		if _, err := in.s.AddFilterRule(rule[0], rule[1], rule[2], ""); err != nil {
			t.Fatal(err)
		}
	}
	// result is all that becomes of one message.
	type result struct {
		answer, fields, judged, sent string
	}
	computers := 0
	outcome := func(t *testing.T, inParts, program bool, fields ...typed) (out result) {
		computers++
		a := in.sendAs("/f/f", inParts, program, fmt.Sprintf("2001:db8::%x", computers), fields...)
		out.answer = fmt.Sprintf("%d %s %.60s", a.code, a.to, a.words)
		subs, err := in.s.ListSubmissions("f")
		if err != nil {
			t.Fatal(err)
		}
		held, err := in.s.HeldSubmissionsWhere(store.HeldFilter{Forms: access.OnlyForms([]string{"f"})}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		all := append(subs, held...)
		if len(all) != 1 {
			out.fields = fmt.Sprint(len(all), " messages")
			return out
		}
		one := all[0]
		signals, err := in.s.SubmissionSignals(one.ID)
		if err != nil {
			t.Fatal(err)
		}
		out.fields = spelled(one.Data)
		out.judged = fmt.Sprintf("held %v with %d of %d for %+v", len(held) == 1, one.SpamScore, one.HeldThreshold, signals)
		if len(held) == 0 {
			for _, sent := range []chan store.Submission{emails, chats} {
				select {
				case sub := <-sent:
					out.sent += spelled(sub.Data)
				case <-time.After(20 * time.Second):
					t.Fatal("the email or the chat's message did not go out")
				}
			}
		}
		if err := in.s.DeleteSubmission(one.ID); err != nil {
			t.Fatal(err)
		}
		return out
	}

	for name, message := range map[string]typed{
		"a message":             {"message", "Is there parking?"},
		"one with a point":      {"message", "a zeppelin"},
		"an advert":             {"message", `<a href="http://example.org/offer">zeppelin</a>`},
		"one of an empty field": {"message", ""},
	} {
		for _, inParts := range []bool{false, true} {
			for _, program := range []bool{false, true} {
				want := outcome(t, inParts, program, typed{"name", "Ada"}, message)
				if !strings.HasPrefix(want.answer, "302 ") && !strings.HasPrefix(want.answer, "200 ") {
					t.Fatalf("%s without the field: %+v", name, want)
				}
				for _, empty := range []typed{{"email", ""}, {"email", "   "}, {"email", "\t\r\n"}, {"email", "\u00a0"}, {"Email", ""}, {"EMAIL", " "}} {
					if got := outcome(t, inParts, program, typed{"name", "Ada"}, empty, message); got != want {
						t.Errorf("GRD-D27 %s with %q as %q, in parts %v, by a program %v:\n%+v\nwant it like the one without the field:\n%+v",
							name, empty.value, empty.name, inParts, program, got, want)
					}
				}
			}
		}
	}
}

func spelled(data map[string]string) string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(data)) {
		out = append(out, fmt.Sprintf("%q=%q", name, data[name]))
	}
	return "{" + strings.Join(out, " ") + "}"
}

// What is typed and is no address is refused as before, and so are two fields for
// one: an empty one beside it never lets a sender in whom a rule allows. A waitlist
// needs an address.
func TestAnEmptyAddressOpensNoOtherDoor(t *testing.T) { // GRD-D27
	t.Parallel()
	in, _ := newFilled(t) // ada@example.com is allowed
	hello := typed{"message", "[url=https://x.example]casino[/url] [url=https://y.example]casino[/url]"}
	const ada = "ada@example.com"
	computers := 0
	for _, tt := range []struct {
		name, path string
		fields     []typed
		page, bare string
	}{
		{"a text that is none", "/f/f1", []typed{{"email", "call me"}, hello}, "Check the email address", "invalid email\n"},
		{"a sign alone", "/f/f1", []typed{{"email", "@"}, hello}, "Check the email address", "invalid email\n"},
		{"an empty one first", "/f/f1", []typed{{"email", ""}, {"Email", ada}, hello}, "Check the email address", "invalid email\n"},
		{"an empty one last", "/f/f1", []typed{{"email", ada}, {"EMAIL", ""}, hello}, "Check the email address", "invalid email\n"},
		{"one of blanks first", "/f/f1", []typed{{"Email", "  "}, {"email", ada}, hello}, "Check the email address", "invalid email\n"},
		{"the same field twice, no address first", "/f/f1", []typed{{"email", ""}, {"email", "call me"}, {"email", ada}, hello}, "Check the email address", "invalid email\n"},
		{"nothing but an empty one", "/f/f1", []typed{{"email", ""}}, "Nothing could be read", "no form data\n"},
		{"nothing but one of blanks", "/f/f1", []typed{{"Email", " \t"}}, "Nothing could be read", "no form data\n"},
		{"a waitlist, empty", "/w/w1", []typed{{"email", ""}, {"name", "Ada"}}, "An email address is needed", "email is required\n"},
		{"a waitlist, blanks", "/w/w1", []typed{{"email", " \t"}, {"name", "Ada"}}, "An email address is needed", "email is required\n"},
	} {
		for _, inParts := range []bool{false, true} {
			for _, program := range []bool{false, true} {
				had := in.rows()
				computers++
				a := in.sendAs(tt.path, inParts, program, fmt.Sprintf("2001:db8::%x", computers), tt.fields...)
				if program && a.body != tt.bare || !program && !strings.Contains(a.words, tt.page) || a.code != 400 {
					t.Errorf("GRD-D27 %s, in parts %v, by a program %v: %d %.200q, want 400 with %q or %q", tt.name, inParts, program, a.code, a.words, tt.page, tt.bare)
				}
				if now := in.rows(); now != had {
					t.Errorf("GRD-D27 %s, in parts %v, by a program %v: it is stored", tt.name, inParts, program)
				}
			}
		}
	}
}

// Of an address that was sent several times the first that is filled in counts: it is taken as if it came
// alone, with an empty one before or after it, and with another one after it.
func TestOfAnAddressSentTwiceTheFirstFilledInCounts(t *testing.T) { // GRD-D27, TAG-R14, E23, E24
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	const ada = "ada@example.com"
	hello := typed{"message", "Is there parking?"}
	computers := 0
	for _, tt := range []struct {
		name   string
		fields []typed
		stored string // "" when it is refused
	}{
		{"the address alone", []typed{{"email", ada}, hello}, `{"email"="ada@example.com" "message"="Is there parking?"}`},
		{"the address, then empty", []typed{{"email", ada}, {"email", ""}, hello}, `{"email"="ada@example.com" "message"="Is there parking?"}`},
		{"empty, then the address", []typed{{"email", ""}, {"email", ada}, hello}, `{"email"="ada@example.com" "message"="Is there parking?"}`},
		{"the address twice", []typed{{"email", ada}, {"email", ada}, hello}, `{"email"="ada@example.com" "message"="Is there parking?"}`},
		{"empty twice", []typed{{"email", ""}, {"email", " "}, hello}, `{"message"="Is there parking?"}`},
		{"the address, then another", []typed{{"email", ada}, {"email", "eve@example.com"}, hello}, `{"email"="ada@example.com" "message"="Is there parking?"}`},
		{"empty, the address, then another", []typed{{"email", ""}, {"email", ada}, {"email", "eve@example.com"}, hello}, `{"email"="ada@example.com" "message"="Is there parking?"}`},
		{"no address, then the address", []typed{{"email", "call me"}, {"email", ada}, hello}, ""},
	} {
		for _, inParts := range []bool{false, true} {
			for _, program := range []bool{false, true} {
				computers++
				a := in.sendAs("/f/f", inParts, program, fmt.Sprintf("2001:db8::%x", computers), tt.fields...)
				subs, err := in.s.ListSubmissions("f")
				if err != nil {
					t.Fatal(err)
				}
				stored := ""
				for _, sub := range subs {
					stored += spelled(sub.Data)
					if err := in.s.DeleteSubmission(sub.ID); err != nil {
						t.Fatal(err)
					}
				}
				if stored != tt.stored || (a.code == 400) != (tt.stored == "") {
					t.Errorf("GRD-D27 %s, in parts %v, by a program %v: %d, and %s is stored, want %q", tt.name, inParts, program, a.code, stored, tt.stored)
				}
			}
		}
	}
}

// rows is how many messages and people there are.
func (in *inside) rows() (n int) {
	in.t.Helper()
	if err := in.s.DB().QueryRow("SELECT (SELECT COUNT(*) FROM submissions) + (SELECT COUNT(*) FROM waitlist_entries)").Scan(&n); err != nil {
		in.t.Fatal(err)
	}
	return n
}

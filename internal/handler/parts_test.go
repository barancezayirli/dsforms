package handler

import (
	"fmt"
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

// sent_in_parts_test.go in the root package sends posts as browsers and programs
// do. This is the reading itself, one rule at a time.

// parts is a form sent in parts: the headers and text of each.
func parts(each ...[2]string) string {
	var b strings.Builder
	for _, p := range each {
		fmt.Fprintf(&b, "--zz\r\n%s\r\n\r\n%s\r\n", p[0], p[1])
	}
	return b.String() + "--zz--"
}

func field(params, text string) [2]string {
	return [2]string{"Content-Disposition: form-data; " + params, text}
}

func (in *inside) postParts(path, contentType, body string) answered {
	in.t.Helper()
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	r.Header.Set("Accept", "application/json")
	return in.do(r)
}

// stored is the one message of a form without messages, which is empty again after it.
func (in *inside) stored(form string) map[string]string {
	in.t.Helper()
	subs, err := in.s.ListSubmissions(form)
	if err != nil {
		in.t.Fatal(err)
	}
	held, err := in.s.HeldSubmissionsWhere(store.HeldFilter{Forms: access.OnlyForms([]string{form})}, 10, 0)
	if err != nil {
		in.t.Fatal(err)
	}
	subs = append(subs, held...)
	if len(subs) == 0 {
		return nil
	}
	if len(subs) > 1 {
		in.t.Fatalf("%d messages are stored, want one", len(subs))
	}
	if err := in.s.DeleteSubmission(subs[0].ID); err != nil {
		in.t.Fatal(err)
	}
	return subs[0].Data
}

func TestAFormSentInPartsIsReadAsItWasTyped(t *testing.T) { // T15-AC2, GRD-R22, GRD-D25, GRD-D26
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	hello := field(`name="message"`, "Hello")
	for _, tt := range []struct {
		name  string
		parts [][2]string
		want  map[string]string
	}{
		{"text", [][2]string{field(`name="name"`, "Ada"), hello}, map[string]string{"name": "Ada", "message": "Hello"}},
		{"line breaks and what looks like a boundary", [][2]string{field(`name="message"`, "a\r\n--zy\r\nb\n")}, map[string]string{"message": "a\r\n--zy\r\nb\n"}},
		{"a name with a quote and a line break in it", [][2]string{field(`name="a %22b%22%0D%0Ac 100%"`, "x")}, map[string]string{"a \"b\"\r\nc 100%": "x"}},
		{"a name that ends in a backslash", [][2]string{field(`name="C:\"`, "x")}, map[string]string{`C:\`: "x"}},
		{"a chosen file", [][2]string{field(`name="photo"; filename="cat.jpg"`, "\xff\xd8"), hello}, map[string]string{"photo": "cat.jpg (file not kept)", "message": "Hello"}},
		{"a file with a folder before its name", [][2]string{field(`name="photo"; filename="C:\\pictures\\cat.jpg"`, "x"), hello}, map[string]string{"photo": "cat.jpg (file not kept)", "message": "Hello"}},
		{"a file whose name ends in a backslash", [][2]string{field(`name="photo"; filename="cat\"`, "x"), hello}, map[string]string{"photo": "(file not kept)", "message": "Hello"}},
		{"a file whose name can't be read", [][2]string{field(`name="photo"; filename*=UTF-9''cat`, "x"), hello}, map[string]string{"photo": "(file not kept)", "message": "Hello"}},
		{"no file chosen", [][2]string{field(`name="photo"; filename=""`, ""), hello}, map[string]string{"message": "Hello"}},
		{"text called filename", [][2]string{field(`name="a; filename=b"`, "x")}, map[string]string{"a; filename=b": "x"}},
		{"a file as the address to go to", [][2]string{field(`name="_redirect"; filename="https://evil.example"`, "x"), hello}, map[string]string{"message": "Hello"}},
	} {
		a := in.postParts("/f/f", "multipart/form-data; boundary=zz", parts(tt.parts...))
		if got := in.stored("f"); a.code != 200 || !maps.Equal(got, tt.want) {
			t.Errorf("T15-AC2 %s: stored %q (%d %s), want %q", tt.name, got, a.code, a.body, tt.want)
		}
	}
}

func TestWhatIsNoWholeFormInPartsIsRefused(t *testing.T) { // T15-AC2, GRD-R22, GRD-AC50, GRD-AC51
	t.Parallel()
	in := newInside(t)
	if err := in.s.CreateForm(store.Form{ID: "f", Name: "Contact"}); err != nil {
		t.Fatal(err)
	}
	const inParts = "multipart/form-data; boundary=zz"
	hello := field(`name="message"`, "Hello")
	many := func(n int) string {
		each := make([][2]string, n)
		for i := range each {
			each[i] = field(fmt.Sprintf(`name="f%d"`, i), "x")
		}
		return parts(each...)
	}
	header := func(n int) string { // a header line that takes n bytes, its line end with it
		return "X-Long: " + strings.Repeat("a", n-len("X-Long: \r\n"))
	}
	var longNames [][2]string
	for i := range 10 {
		longNames = append(longNames, field(`name="`+strings.Repeat(itoa(i), 7000)+`"`, ""))
	}
	own := len("Content-Disposition: form-data; name=\"message\"\r\n")
	for _, tt := range []struct {
		name, kind, body string
		taken            bool
	}{
		{"whole", inParts, parts(hello), true},
		{"a line end behind it, as browsers write", inParts, parts(hello) + "\r\n", true},
		{"cut off in the text", inParts, strings.TrimSuffix(parts(hello), "lo\r\n--zz--"), false},
		{"cut off in the last boundary", inParts, strings.TrimSuffix(parts(hello), "-"), false},
		{"cut off in a header", inParts, "--zz\r\nContent-Dispo", false},
		{"cut off in the second part's header", inParts, strings.TrimSuffix(parts(hello), "--") + "\r\nContent-Dispo", false},
		{"10 MB behind the end", inParts, parts(hello) + "\r\n" + strings.Repeat("x", 10<<20), false},
		{"no boundary", "multipart/form-data", parts(hello), false},
		{"another boundary", "multipart/form-data; boundary=yy", parts(hello), false},
		{"a part that is no field", inParts, parts([2]string{"Content-Disposition: attachment; name=\"message\"", "Hello"}), false},
		{"a part without a header", inParts, parts([2]string{"X-Other: 1", "Hello"}), false},
		{"1,000 parts", inParts, many(1000), true},
		{"1,001 parts", inParts, many(1001), false},
		{"8 KB of headers", inParts, parts([2]string{hello[0] + "\r\n" + header(8<<10-own), "Hello"}), true},
		{"one byte more", inParts, parts([2]string{hello[0] + "\r\n" + header(8<<10-own+1), "Hello"}), false},
		{"headers without an end", inParts, "--zz\r\n" + strings.Repeat("X-A: b\r\n", 1<<16), false},
		{"64 KB of text", inParts, parts(field(`name="message"`, strings.Repeat("ab ", 1<<16)[:1<<16-len("message")])), true},
		{"one byte more of it", inParts, parts(field(`name="message"`, strings.Repeat("ab ", 1<<16)[:1<<16-len("message")+1])), false},
		{"names of 70 KB without a text", inParts, parts(longNames...), false},
		{"a file of 9 MB", inParts, parts(hello, field(`name="a"; filename="a.jpg"`, strings.Repeat("x", 9<<20))), true},
		{"a file of 10 MB, and the rest", inParts, parts(hello, field(`name="a"; filename="a.jpg"`, strings.Repeat("x", 10<<20))), false},
		{"text as always, 64 KB", "application/x-www-form-urlencoded", "message=" + strings.Repeat("a", 1<<16-len("message=")), true},
		{"one byte more of that", "application/x-www-form-urlencoded", "message=" + strings.Repeat("a", 1<<16-len("message=")+1), false},
		{"text as always that is none", "application/x-www-form-urlencoded", "message=%zz", false},
	} {
		a := in.postParts("/f/f", tt.kind, tt.body)
		got := in.stored("f")
		if taken := got != nil; taken != tt.taken || tt.taken != (a.code == 200) || !tt.taken && (a.code != 400 || a.body != "bad request\n") {
			t.Errorf("T15-AC2 %s: taken %v, and the website is told %d %.80q, want taken %v", tt.name, taken, a.code, a.body, tt.taken)
		}
		if tt.name == "a file of 9 MB" && (got["a"] != "a.jpg (file not kept)" || len(got) != 2) {
			t.Errorf("T15-AC2 %s: %d fields, %.80q", tt.name, len(got), got["a"])
		}
	}
	// An address with a query that can't be read, which a form in parts has its own reading of.
	if a := in.postParts("/f/f?a=%zz", inParts, parts(hello)); a.code != 400 || in.stored("f") != nil {
		t.Errorf("T15-AC2 a query that can't be read: %d", a.code)
	}
	// What stands in the address is a field too, behind the one that was typed.
	if a := in.postParts("/f/f?message=no&from=ad", inParts, parts(hello)); a.code != 200 {
		t.Errorf("T15-AC2 a query beside the parts: %d %s", a.code, a.body)
	}
	if got := in.stored("f"); got["message"] != "Hello" {
		t.Errorf("T15-AC2 a query beside the parts: stored %q, want what was typed", got)
	}
}

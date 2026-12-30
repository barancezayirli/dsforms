package sender_test

import (
	"go/ast"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/sender"
)

// GRD-D23, GRD-AC20: the rules as the pages have them (inbox_test.go,
// message_test.go and listed_test.go check them there), at the place they are in.
func TestWhoWroteAndWhat(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("w", 300)
	for _, tt := range []struct {
		data                       map[string]string
		name, label, text, preview string
		others                     []sender.Field
	}{
		{map[string]string{"name": "Ada", "email": "ada@example.com", "city": "London", "message": "Hello"},
			"Ada", "Ada", "Hello", "Hello", []sender.Field{{"city", "London"}, {"email", "ada@example.com"}, {"name", "Ada"}}},
		{map[string]string{"Full Name": "Ada Byron", "EMAIL": "ada@example.com", "city": "London"},
			"Ada Byron", "Ada Byron", "", "city London", []sender.Field{{"EMAIL", "ada@example.com"}, {"Full Name", "Ada Byron"}, {"city", "London"}}},
		{map[string]string{"content": "c", "body": "b", "Message": "m"},
			"m", "m", "m", "m", []sender.Field{{"body", "b"}, {"content", "c"}}},
		{map[string]string{"message": " ", "body": "b", "subject": "s", "from": "f"},
			"f", "f", "b", "b", []sender.Field{{"from", "f"}, {"message", " "}, {"subject", "s"}}},
		{map[string]string{"message": "\uFEFF", "body": "b", "name": "\uFEFF ", "subject": "\uFEFF", "from": "f"}, // S3
			"f", "f", "b", "b", []sender.Field{{"from", "f"}, {"message", "\uFEFF"}, {"name", "\uFEFF "}, {"subject", "\uFEFF"}}},
		{map[string]string{"name": "\uFEFF", "city": "\uFEFF"}, // S3
			"Submission", "Submission", "", "", []sender.Field{{"city", "\uFEFF"}, {"name", "\uFEFF"}}},
		{map[string]string{"": "nameless", "company name": "Acme"},
			"nameless", "nameless", "", "nameless · company name Acme", []sender.Field{{"", "nameless"}, {"company name", "Acme"}}},
		{map[string]string{"name": long, "message": long},
			long, long[:100] + "…", long, long[:200] + "…", []sender.Field{{"name", long}}},
		{nil, "Submission", "Submission", "", "", nil},
	} {
		who := fields.Rules{Any: true}.Writer(tt.data)
		if got := who.Name(); got != tt.name {
			t.Errorf("GRD-D23 %v is from %q, want %q", tt.data, got, tt.name)
		}
		if got := who.Label(); got != tt.label {
			t.Errorf("GRD-AC20 %v is from %q in a list, want %q", tt.data, got, tt.label)
		}
		if got := sender.Label(tt.data); got != tt.label {
			t.Errorf("GRD-AC20 %v is from %q in a list without a form, want %q", tt.data, got, tt.label)
		}
		if got := strings.TrimSpace(who.Preview()); got != tt.preview {
			t.Errorf("GRD-AC20 the preview of %v is %q, want %q", tt.data, got, tt.preview)
		}
		if others, text := sender.Split(tt.data); text != tt.text || !slices.Equal(others, tt.others) {
			t.Errorf("GRD-AC20 %v has the text %q and the fields %q, want %q and %q", tt.data, text, others, tt.text, tt.others)
		}
	}
}

// The same person on every render: Go gives a map's fields in any order, and a
// submission may carry both "name" and "Name".
func TestTheSenderIsTheSameEveryTime(t *testing.T) {
	t.Parallel()
	for want, data := range map[string]map[string]string{
		"Beta":    {"name": "Alpha", "Name": "Beta", "message": "hi"},
		"a@x.com": {"From": "a@x.com", "from": "b@y.com"},
		"first":   {"zz": "last", "aa": "first", "mm": "middle"},
		"U":       {"Subject": "S", "subject": "T", "SUBJECT": "U"},
	} {
		for range 200 {
			if got := sender.Label(data); got != want {
				t.Fatalf("%v is from %q, want %q every time", data, got, want)
			}
		}
	}
}

// decides finds a file with a rule of its own for who wrote, for which field is
// the text, or for how a list cuts a text at a whole character.
var decides = astcheck.Detector{
	Name: "has its own rule for the fields of a submission",
	Match: func(f *ast.File) bool {
		for _, decl := range f.Decls {
			said := map[string]bool{}
			for _, text := range astcheck.Strings(decl) {
				said[strings.ToLower(text)] = true
			}
			if said["message"] && said["body"] && said["content"] || said["name"] && said["email"] && (said["from"] || said["subject"] || said["fullname"]) {
				return true
			}
		}
		found := false
		as := astcheck.ImportedAs(f, "unicode")
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && slices.Contains([]string{"Regional_Indicator", "Other_Grapheme_Extend", "Join_Control"}, sel.Sel.Name) {
				if pkg, ok := sel.X.(*ast.Ident); ok && as[pkg.Name] {
					found = true
				}
			}
			return true
		})
		return found
	},
	Positive: map[string]string{
		"who wrote, as a list":     `package x; var kinds = []string{"name", "fullname", "email", "from", "subject"}`,
		"who wrote, as a switch":   `package x; func f(k string) bool { switch k { case "Name", "email", "from": return true }; return false }`,
		"the text, as a map":       `package x; var texts = map[string]bool{"message": true, "body": true, "content": true}`,
		"the text, one by one":     `package x; func f(k string) bool { return k == "message" || k == "body" || k == "content" }`,
		"a cut at whole signs":     `package x; import "unicode"; func f(r rune) bool { return unicode.Is(unicode.Regional_Indicator, r) }`,
		"a cut, by another import": `package x; import u "unicode"; var on = u.Join_Control`,
	},
	Negative: map[string]string{
		"one that asks":          `package x; import "github.com/barancezayirli/formward/internal/sender"; func f(d map[string]string) string { return sender.Label(d) }`,
		"the address of a form":  `package x; func f(k string) bool { return k == "email" || k == "name" }`,
		"a subject and its text": `package x; func f(get func(string) string) (string, string) { return get("subject"), get("body") }`,
		"a letter that is one":   `package x; import "unicode"; func f(r rune) bool { return unicode.IsLetter(r) }`,
	},
}

// GRD-D23, AGENTS.md §3
func TestTheRulesAreInOnePlace(t *testing.T) {
	t.Parallel()
	decides.Verify(t)
	var here []string
	for _, dir := range astcheck.Folders(t, "../..") {
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			if !decides.Match(f) {
				continue
			}
			if dir == "../../internal/sender" {
				here = append(here, path)
			} else {
				t.Errorf("GRD-D23 %s has its own rule for who wrote, which field is the text or how a list cuts it. Ask internal/sender.", path)
			}
		}
	}
	if len(here) == 0 {
		t.Error("GRD-D23 internal/sender has no such rule, or this test no longer knows one")
	}
}

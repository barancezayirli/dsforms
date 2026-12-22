package letter_test

import (
	"fmt"
	"go/ast"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/quick"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/postbox"
)

const button = "https://forms.example.com/admin/quarantine"

// render renders a letter and reads both versions back.
func render(t *testing.T, l letter.Letter) postbox.Email {
	t.Helper()
	text, html, err := letter.Render(l)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	page, err := postbox.Parse(html)
	if err != nil {
		t.Fatalf("%v\n%.3000s", err, html)
	}
	return postbox.Email{Text: postbox.Newlines(text), HTML: html, Page: page}
}

// filled is a letter with something in every field there is, also in one that is
// added later: say gives the words of the nth. Every list has two of its kind.
func filled(say func(n int) string) (letter.Letter, int) {
	var l letter.Letter
	n := 0
	var fill func(v reflect.Value)
	fill = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.String:
			n++
			v.SetString(say(n))
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem())
		case reflect.Slice:
			v.Set(reflect.MakeSlice(v.Type(), 2, 2))
			fill(v.Index(0))
			fill(v.Index(1))
		case reflect.Struct:
			for i := range v.NumField() {
				fill(v.Field(i))
			}
		case reflect.Bool, reflect.Int:
		default:
			panic("a letter has a " + v.Kind().String() + ": say here how to fill it")
		}
	}
	fill(reflect.ValueOf(&l).Elem())
	l.Button.URL = button
	return l, n
}

var marker = regexp.MustCompile(`word\d{3}`)

// GRD-AC37, GRD-R14
func TestBothVersionsSayEveryPartOfALetterInTheSameOrder(t *testing.T) {
	t.Parallel()
	l, n := filled(func(n int) string { return fmt.Sprintf("word%03d", n) })
	e := render(t, l)
	styled, plain := marker.FindAllString(e.Page.Text(), -1), marker.FindAllString(e.Text, -1)
	if !slices.Equal(styled, plain) {
		t.Errorf("GRD-AC37 the styled version says %q\nthe plain one %q", styled, plain)
	}
	// All but the button's address, which both have in full.
	if len(styled) != n-1 || len(slices.Compact(slices.Sorted(slices.Values(styled)))) != n-1 {
		t.Errorf("GRD-AC37 the styled version says %d of the %d parts, each once: %q", len(styled), n-1, styled)
	}
	if !strings.Contains(e.Text, button) || !slices.Equal(e.Page.Links(), []string{button}) {
		t.Errorf("GRD-AC37 the button's address: plain %q, styled %q", e.Text, e.Page.Links())
	}
}

// GRD-AC37: read alone, the plain text is not a pile of words.
func TestThePlainTextKeepsPartsApart(t *testing.T) {
	t.Parallel()
	e := render(t, letter.Letter{
		Brand: "Formward", Title: "Ada wrote to you", Intro: "in Contact",
		Facts: []letter.Fact{{"city", "Berlin"}, {"phone", "030"}}, Body: []letter.Span{{Text: "Hello"}},
		Button: &letter.Link{"Read and answer", button}, Foot: "The end.",
	})
	lines := strings.Split(e.Text, "\n")
	for _, want := range []string{"Formward", "Ada wrote to you", "in Contact", "Hello", "The end."} {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.TrimSpace(l) == want }) {
			t.Errorf("GRD-AC37 %q has no line of its own:\n%s", want, e.Text)
		}
	}
	for _, f := range [][2]string{{"city", "Berlin"}, {"phone", "030"}} {
		if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, f[0]) && strings.HasSuffix(l, f[1]) }) {
			t.Errorf("GRD-AC37 the field %s and its value are not on one line:\n%s", f[0], e.Text)
		}
	}
}

func TestALetterWithoutAPartLeavesNoTrace(t *testing.T) {
	t.Parallel()
	e := render(t, letter.Letter{Brand: "Boxworks", Title: "Places open"})
	if got := strings.Join(strings.Fields(e.Text), " "); got != "Boxworks Places open" {
		t.Errorf("the plain version says %q", got)
	}
	if got := strings.Join(strings.Fields(e.Page.Text()), " "); got != "Boxworks Places open" {
		t.Errorf("the styled version says %q", got)
	}
	e.LoadsNothing(t)
}

// hostile are things a visitor types to become a part of the email.
var hostile = map[string]string{
	"formatting":           `<b>bold</b><h1>big</h1>`,
	"a picture":            `<img src="https://evil.example/x.png">`,
	"a link":               `<a href="https://evil.example">your account</a>`,
	"a bare address":       `https://evil.example/login`,
	"an address, no http":  `www.evil.example`,
	"a script address":     `javascript:alert(1)`,
	"an end":               `</td></tr></table></div></body></html>`,
	"a way out of quotes":  `" onmouseover="alert(1)" style="background:url(//evil.example)`,
	"a style":              `</style><style>*{display:none}</style>`,
	"a comment":            `<!-- hidden`,
	"a comment, then text": `--><p>text</p>`,
	"a blank to fill in":   `{{.Title}} {{name}} {{template "x"}} %s`,
	"already escaped":      `&lt;b&gt; &amp; &#60;`,
	"control characters":   "a\x00b\x07c\x1bd",
	"text turned around":   "moc.live\u202eevil.example\u202c",
}

// GRD-AC38, design E8: whatever is typed, and in whichever part of a letter.
func TestWhatIsTypedIsTextInEveryPartOfALetter(t *testing.T) {
	t.Parallel()
	plain, _ := filled(func(int) string { return "word" })
	want := render(t, plain).Page.Shape()
	for name, typed := range hostile {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			l, n := filled(func(int) string { return typed })
			e := render(t, l)
			if got := e.Page.Shape(); got != want {
				t.Errorf("GRD-AC38 what was typed changed the elements to\n%s\nwant\n%s", got, want)
			}
			e.LoadsNothing(t, button)
			if name == "control characters" {
				return // what a program shows for them is its own affair
			}
			if got := strings.Count(e.Page.Text(), typed); got != n-1 {
				t.Errorf("GRD-AC38 the styled version shows it as typed %d times, want %d:\n%s", got, n-1, e.Page.Text())
			}
			if got := strings.Count(e.Text, typed); got != n-1 {
				t.Errorf("GRD-AC38 the plain version shows it as typed %d times, want %d:\n%s", got, n-1, e.Text)
			}
		})
	}
}

// GRD-AC38: "never" needs more than the examples above.
func TestNoTextAVisitorTypesBecomesPartOfTheEmail(t *testing.T) {
	t.Parallel()
	pieces := []string{"<", ">", "&", `"`, "'", "a", "b", " ", "/", "=", "href", "https://", "evil.example", "{{", "}}", "<!--", "-->", "]]>", "<a ", "</p>", "&#x3c;", "ü"}
	shape := render(t, letter.Letter{Title: "t", Facts: []letter.Fact{{"f", "x"}}, Body: []letter.Span{{Text: "x"}}}).Page.Shape()
	holds := func(picks []uint8) bool {
		typed := "x"
		for _, p := range picks {
			typed += pieces[int(p)%len(pieces)]
		}
		typed += "x"
		e := render(t, letter.Letter{Title: "t", Facts: []letter.Fact{{"f", typed}}, Body: []letter.Span{{Text: typed}}})
		read := strings.Join(strings.Fields(typed), " ")
		ok := e.Page.Shape() == shape && len(e.Page.Links()) == 0 && strings.Count(strings.Join(strings.Fields(e.Page.Text()), " "), read) == 2
		if !ok {
			t.Logf("typed %q", typed)
		}
		return ok
	}
	if err := quick.Check(holds, &quick.Config{MaxCount: 300}); err != nil {
		t.Errorf("GRD-AC38 %v", err)
	}
}

// GRD-D17, GRD-AC38
func TestOnlyAnAddressTheOwnerWroteCanBeClicked(t *testing.T) {
	t.Parallel()
	own := func(s string) letter.Span { return letter.Span{Text: s, Own: true} }
	typed := func(s string) letter.Span { return letter.Span{Text: s} }
	for name, tc := range map[string]struct {
		body  []letter.Span
		links []string
	}{
		"the owner's":                     {[]letter.Span{own("See https://boxworks.example/places")}, []string{"https://boxworks.example/places"}},
		"without https":                   {[]letter.Span{own("See http://boxworks.example")}, []string{"http://boxworks.example"}},
		"the visitor's":                   {[]letter.Span{typed("See https://evil.example/")}, nil},
		"both on one line":                {[]letter.Span{own("Hi "), typed("https://evil.example"), own(", see https://boxworks.example/a today")}, []string{"https://boxworks.example/a"}},
		"at the end of a sentence":        {[]letter.Span{own("See https://boxworks.example/a. Or not")}, []string{"https://boxworks.example/a"}},
		"in brackets":                     {[]letter.Span{own("Us (https://boxworks.example/a)")}, []string{"https://boxworks.example/a"}},
		"with a question":                 {[]letter.Span{own("https://boxworks.example/?a=1&b=2")}, []string{"https://boxworks.example/?a=1&b=2"}},
		"two of them":                     {[]letter.Span{own("https://a.example\nhttps://b.example")}, []string{"https://a.example", "https://b.example"}},
		"the visitor ends what was begun": {[]letter.Span{own("Go to https://"), typed("evil.example/x")}, nil},
		"a script":                        {[]letter.Span{own("javascript:alert(1) data:text/html,x")}, nil},
		"nothing that is an address":      {[]letter.Span{own("https:// is how one begins")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := render(t, letter.Letter{Title: "Hello", Body: tc.body})
			if got := e.Page.Links(); !slices.Equal(got, tc.links) {
				t.Errorf("GRD-D17 the links are %q, want %q", got, tc.links)
			}
			var said strings.Builder
			for _, s := range tc.body {
				said.WriteString(s.Text)
			}
			e.Says(t, "Hello", said.String())
			e.LoadsNothing(t, tc.links...)
		})
	}
}

// The owner's text is text as well: only an address in it is more.
func TestTheOwnersOwnTextIsShownAsTyped(t *testing.T) {
	t.Parallel()
	const typed = `<b>We open</b> & "soon" <script>x</script>`
	e := render(t, letter.Letter{Title: "t", Body: []letter.Span{{Text: typed, Own: true}}})
	e.Says(t, typed)
	e.LoadsNothing(t)
}

// GRD-AC37
func TestLineBreaksAccentsAndEmojiAreKept(t *testing.T) {
	t.Parallel()
	const typed = "Merhaba Yılmaz,\n\n  çok güzel 👩‍👩‍👧 – naïve\n\n\nשלום"
	want := []string{"Merhaba Yılmaz,", "", "çok güzel 👩‍👩‍👧 – naïve", "", "", "שלום"}
	for _, end := range []string{"\n", "\r\n"} {
		for _, own := range []bool{true, false} {
			e := render(t, letter.Letter{Title: "t", Body: []letter.Span{{Text: strings.ReplaceAll(typed, "\n", end), Own: own}}, Foot: "end"})
			for version, text := range map[string]string{"plain": e.Text, "styled": e.Page.Text()} {
				var lines []string
				for _, l := range strings.Split(text, "\n") {
					lines = append(lines, strings.TrimSpace(l))
				}
				at := slices.Index(lines, want[0])
				if at < 0 || len(lines) < at+len(want) || !slices.Equal(lines[at:at+len(want)], want) {
					t.Errorf("GRD-AC37 with line ends %q the %s version is\n%q\nwant in it\n%q", end, version, lines, want)
				}
			}
			if !strings.Contains(e.Text, typed) {
				t.Errorf("GRD-AC37 the plain text is not as typed: %q", e.Text)
			}
		}
	}
}

// AGENTS.md §3
func TestTheLetterIsALeaf(t *testing.T) {
	t.Parallel()
	_, files := astcheck.Package(t, ".")
	for path, f := range files {
		for _, dep := range imports(f) {
			if strings.HasPrefix(dep, "github.com/") {
				t.Errorf("%s imports %s, and may import only the standard library", path, dep)
			}
		}
	}
}

func imports(f *ast.File) (out []string) {
	for _, imp := range f.Imports {
		if path, err := strconv.Unquote(imp.Path.Value); err == nil {
			out = append(out, path)
		}
	}
	return out
}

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

const (
	button = "https://forms.example.com/admin/quarantine"
	change = "https://forms.example.com/admin/forms/f1/edit"
)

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
// It returns how many there are, without the two addresses. The one to leave a
// waitlist by is no words, and has its tests in leave_test.go.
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
	l.Button.URL, l.FootLink.URL, l.Leave = button, change, ""
	l.Sender = "" // the sender's name, which stands in the head and in neither version
	return l, n - 4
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
	if len(styled) != n || len(slices.Compact(slices.Sorted(slices.Values(styled)))) != n {
		t.Errorf("GRD-AC37 the styled version says %d of the %d parts, each once: %q", len(styled), n, styled)
	}
	// Both have the two addresses in full.
	if !strings.Contains(e.Text, button) || !strings.Contains(e.Text, change) || !slices.Equal(e.Page.Links(), []string{button, change}) {
		t.Errorf("GRD-AC37 the addresses: plain %q, styled %q", e.Text, e.Page.Links())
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
			e.LoadsNothing(t, button, change)
			if name == "control characters" {
				return // what a program shows for them is its own affair
			}
			if got := strings.Count(e.Page.Text(), typed); got != n {
				t.Errorf("GRD-AC38 the styled version shows it as typed %d times, want %d:\n%s", got, n, e.Page.Text())
			}
			if got := strings.Count(e.Text, typed); got != n {
				t.Errorf("GRD-AC38 the plain version shows it as typed %d times, want %d:\n%s", got, n, e.Text)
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

// GRD-D17: an address with a blank to fill in is not the owner's alone, and half
// of it would lead nowhere. It is no link, and all of it is there to be read.
func TestAnAddressWithABlankInItIsNoLink(t *testing.T) {
	t.Parallel()
	for name, address := range map[string]string{
		"at the start":  "https://{{name}}.boxworks.example/claim",
		"in the middle": "https://boxworks.example/{{position}}/claim",
		"at the end":    "https://boxworks.example/claim?email={{email}}",
		"alone":         "https://{{name}}",
		"and another":   "https://boxworks.example/{{position}}?next=https://boxworks.example/b",
		"two of them":   "https://boxworks.example/{{position}}?name={{name}}&email={{email}}",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, p := range []letter.Person{
				{Name: "ada", Email: "ada@example.com", Position: 7},
				{Email: "ada@example.com"}, // the blank is left empty, and was there all the same
				{Name: "<b>ada", Email: "ada@example.com", Position: 7},
			} {
				// T10-S5: an empty name has no blank before it.
				said := strings.NewReplacer(" {{name}}", strings.TrimRight(" "+p.Name, " "), "{{name}}", p.Name, "{{email}}", p.Email, "{{position}}", map[int]string{7: "7"}[p.Position])
				text := "Claim it (" + address + "), or see https://boxworks.example/help. Until then, {{name}}, https://boxworks.example/a"
				_, l := letter.ForWaitlist("Workshop places", "Hello", text, p)
				e := render(t, l)
				if got, want := e.Page.Links(), []string{"https://boxworks.example/help", "https://boxworks.example/a"}; !slices.Equal(got, want) {
					t.Errorf("GRD-D17 with the name %q the links are %q, want %q", p.Name, got, want)
				}
				e.Says(t, "Hello", said.Replace(text))
			}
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

// AGENTS.md §3. A name in a waitlist email is cut by the rule a list has (T10-N1),
// so a letter may ask the sender package, and no other.
func TestTheLetterAsksTheSenderPackageAloneAndThatAsksNone(t *testing.T) {
	t.Parallel()
	for dir, may := range map[string]string{".": "github.com/barancezayirli/formward/internal/sender", "../sender": ""} {
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			for _, dep := range imports(f) {
				if strings.HasPrefix(dep, "github.com/") && dep != may {
					t.Errorf("%s imports %s, and may import only the standard library and %q", path, dep, may)
				}
			}
		}
	}
}

// T10-S1: what a person typed runs in its own direction, and only that. An
// element that says nothing runs as the one around it does.
func TestWhatAPersonTypedTakesItsOwnDirection(t *testing.T) {
	t.Parallel()
	for _, quoted := range []bool{false, true} {
		e := render(t, letter.Letter{
			Brand: "Formward", Title: "the title", Intro: "the intro", Quoted: quoted,
			Facts:  []letter.Fact{{Name: "field one", Value: "value one"}, {Name: "field two", Value: "value two"}},
			Body:   []letter.Span{{Text: "the text https://boxworks.example/a goes on", Own: true}},
			Items:  []letter.Item{{Title: "sender one", Note: "reason one", Value: "score 1"}, {Title: "sender two", Note: "reason two", Value: "score 2"}},
			Button: &letter.Link{Text: "the button", URL: button}, After: "the quiet lines", Foot: "the foot", FootLink: &letter.Link{Text: "the link", URL: change},
		})
		runs := map[string]string{}
		var walk func(p *postbox.Page, dir string)
		walk = func(p *postbox.Page, dir string) {
			if own, set := p.Attrs["dir"]; set {
				dir = own
			}
			if words := strings.TrimSpace(p.Data); words != "" {
				runs[words] = dir
			}
			for _, kid := range p.Kids {
				walk(kid, dir)
			}
		}
		walk(e.Page.All("body")[0], "")
		for _, typed := range []string{"the title", "the intro", "value one", "value two", "the text", "goes on", "sender one", "sender two"} {
			if got := runs[typed]; got != "auto" {
				t.Errorf("T10-S1 %q runs %q, want its own way (auto)", typed, got)
			}
		}
		for _, ours := range []string{"field one", "field two", "reason one", "score 1", "reason two", "score 2", "the button", "the quiet lines", "the foot", "the link"} {
			if got, there := runs[ours]; !there || got != "" && got != "ltr" {
				t.Errorf("T10-S1 %q runs %q (there: %v), want it to stay from left to right", ours, got, there)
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

// TestANameInASentenceIsOneName: no sign in it reads as the end of the quotes it stands in, nor is
// it hidden, and nothing is lost that is read.
func TestANameInASentenceIsOneName(t *testing.T) { // ORG-AC32
	t.Parallel()
	for _, sign := range "\"＂“”„‟«»❝❞〝〞〟" {
		if got := letter.NameInASentence("Acme" + string(sign) + " was closed"); got != "Acme' was closed" {
			t.Errorf("ORG-AC32 with %q (%U) in it a name stands as %q", sign, sign, got)
		}
	}
	for name, want := range map[string]string{
		"Boxworks":                   "Boxworks",
		"Söhne & Co. – l'été, 5″":    "Söhne & Co. – l'été, 5″",
		"  Box \n works\u2028 now ":  "Box works now",
		"Bo\u200bx\u00adwor\u2060ks": "Boxworks",
		"👩\u200d🌾 Farm":              "👩\u200d🌾 Farm",
		"evil.example":               "evil. example",
		"a@b":                        "a @ b",
		"https://evil":               "https: //evil",
	} {
		if got := letter.NameInASentence(name); got != want {
			t.Errorf("ORG-AC32 the name %q stands as %q, want %q", name, got, want)
		}
	}
}

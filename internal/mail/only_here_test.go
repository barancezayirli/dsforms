package mail_test

import (
	"go/ast"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// mailHeaders are the headers an email begins with. The two versions inside have
// headers of their own, Content-Type among them, so that one is not here.
var mailHeaders = []string{"from", "to", "cc", "bcc", "reply-to", "sender", "subject", "date", "message-id", "mime-version"}

// headerWriters are the functions of a file that write a header of an email, by
// its name alone ("Subject") or as the start of a line ("Subject: ").
func headerWriters(f *ast.File) (out []string) {
	for _, decl := range f.Decls {
		name := "a variable"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			name = fn.Name.Name
		}
		if slices.ContainsFunc(astcheck.Strings(decl), isHeader) {
			out = append(out, name)
		}
	}
	return out
}

func isHeader(text string) bool {
	name, rest, colon := strings.Cut(strings.TrimLeft(text, "\r\n"), ":")
	return slices.Contains(mailHeaders, strings.ToLower(name)) && (!colon || rest == "" || rest[0] == ' ')
}

// makesAnEmail finds a file that puts an email together: it speaks to a mail
// server, writes the versions of an email or a line of its head, or asks for
// both versions of a letter instead of having it sent.
var makesAnEmail = astcheck.Detector{
	Name:  "puts an email together",
	Match: func(f *ast.File) bool { return writesAnEmail(f) || renders(f, f) > 0 },
	Positive: map[string]string{
		"it speaks to a mail server":  `package x; import "net/smtp"; var _ = smtp.SendMail`,
		"under another name":          `package x; import post "net/smtp"; var _ = post.SendMail`,
		"a line of the head":          `package x; import "fmt"; func f(to string) string { return fmt.Sprintf("Subject: %s\r\n", to) }`,
		"a head all in one":           `package x; const head = "MIME-Version: 1.0\r\n"`,
		"the versions":                `package x; import "mime/multipart"; var _ = multipart.NewWriter(nil)`,
		"the versions of a letter":    `package x; import l "github.com/barancezayirli/formward/internal/letter"; func f() { l.Render(l.Letter{}) }`,
		"an encoded name in a header": `package x; import "mime"; var _ = mime.QEncoding.Encode("utf-8", "ü")`,
	},
	Negative: map[string]string{
		"a letter that is handed on": `package x; import "github.com/barancezayirli/formward/internal/letter"; func f(send func(letter.Letter)) { send(letter.Letter{Title: "Hello"}) }`,
		"a file that is uploaded":    `package x; import ("mime/multipart"; "net/http"); func f(r *http.Request) (*multipart.Reader, error) { return r.MultipartReader() }`,
		"a field called subject":     `package x; var kinds = []string{"name", "from", "subject"}`,
		"a page's own header":        `package x; import "net/http"; func f(w http.ResponseWriter) { w.Header().Set("Content-Type", "text/html; charset=utf-8") }`,
		"an address that is read":    `package x; import "net/mail"; var _, _ = mail.ParseAddress("a@x.example")`,
	},
}

// writesAnEmail is all of that but for the versions of a letter.
func writesAnEmail(f *ast.File) bool {
	for _, path := range []string{"net/smtp", "mime/quotedprintable"} {
		if len(astcheck.ImportedAs(f, path)) > 0 {
			return true
		}
	}
	if uses(f, f, "mime/multipart", "NewWriter") > 0 || uses(f, f, "mime", "QEncoding", "BEncoding") > 0 {
		return true
	}
	return slices.ContainsFunc(astcheck.Strings(f), func(text string) bool {
		low := strings.ToLower(text)
		return strings.Contains(text, ":") && isHeader(text) ||
			strings.Contains(low, "multipart/alternative") || strings.Contains(low, "mime-version")
	})
}

// renders is how often a part of f asks for both versions of a letter.
func renders(f *ast.File, in ast.Node) int {
	return uses(f, in, "github.com/barancezayirli/formward/internal/letter", "Render")
}

// uses is how often a part of f names one of these of a package.
func uses(f *ast.File, in ast.Node, path string, names ...string) (n int) {
	as := astcheck.ImportedAs(f, path)
	ast.Inspect(in, func(at ast.Node) bool {
		if sel, ok := at.(*ast.SelectorExpr); ok && slices.Contains(names, sel.Sel.Name) {
			if pkg, ok := sel.X.(*ast.Ident); ok && as[pkg.Name] {
				n++
			}
		}
		return true
	})
	return n
}

// showsAnEmail are the functions that ask for the versions of a letter once, to show it on a page, each
// with why. Nothing else of an email is made in their files, and they send nothing.
var showsAnEmail = map[string]string{
	"../../internal/handler/form_people.go FreebieEmail": "\"See the email\": what the owner sees has to be what goes out, so it is made by the same function",
}

// onlyShows says what is wrong with a file whose function name is on that list, "" for nothing.
func onlyShows(f *ast.File, name string) string {
	at := slices.IndexFunc(f.Decls, func(d ast.Decl) bool {
		fn, ok := d.(*ast.FuncDecl)
		return ok && fn.Name.Name == name
	})
	if at < 0 || renders(f, f.Decls[at]) == 0 {
		return "shows no email any more: take it off showsAnEmail"
	}
	sends := false
	ast.Inspect(f.Decls[at], func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		sends = sends || ok && strings.HasPrefix(strings.ToLower(id.Name), "send")
		return true
	})
	switch {
	case sends:
		return "sends what it is to show. Give a letter.Letter to SendLetter elsewhere."
	case renders(f, f) > 1 || writesAnEmail(f):
		return "stands in a file that puts an email together beside it. Give a letter.Letter to SendLetter."
	}
	return ""
}

// GRD-R14, T10-AC1, ACT-AC34: what the one exception allows, and no more.
func TestAFunctionThatShowsAnEmailDoesNothingElseWithIt(t *testing.T) {
	t.Parallel()
	const show, more = `func (h *H) Show() { _, page, _ := letter.Render(l); h.write(page) }`, `package x; import "github.com/barancezayirli/formward/internal/letter"; `
	for name, tc := range map[string]struct{ src, says string }{
		"it shows it":                {more + show, ""},
		"another sends a letter":     {more + show + `; func (h *H) other() { h.Mailer.SendLetter(to, l) }`, ""},
		"it asks for it twice":       {more + `func (h *H) Show() { letter.Render(l); letter.Render(l) }`, "beside it"},
		"another asks for it too":    {more + show + `; func other() { letter.Render(l) }`, "beside it"},
		"it writes a line of a head": {more + `func (h *H) Show() { letter.Render(l); h.write("Subject: " + s) }`, "beside it"},
		"another writes a head":      {more + show + `; const head = "MIME-Version: 1.0\r\n"`, "beside it"},
		"it speaks to a mail server": {`package x; import ("net/smtp"; "github.com/barancezayirli/formward/internal/letter"); func Show() { letter.Render(l); smtp.SendMail(a) }`, "sends"},
		"it sends it":                {more + `func (h *H) Show() { letter.Render(l); h.Mailer.SendLetter(to, l) }`, "sends"},
		"it hands it to a sender":    {more + `func (h *H) Show() { _, page, _ := letter.Render(l); sendPage(to, page) }`, "sends"},
		"another shows it now":       {more + `func (h *H) Show() {}; func other() { letter.Render(l) }`, "any more"},
		"it is gone":                 {more + `func other() {}`, "any more"},
	} {
		if says := onlyShows(astcheck.File(t, tc.src), "Show"); (tc.says == "") != (says == "") || !strings.Contains(says, tc.says) {
			t.Errorf("T10-AC1 where %s it is said %q, want %q", name, says, tc.says)
		}
	}
}

// GRD-R14, T10-AC1: an email that is put together somewhere else has none of
// what this package promises.
func TestAnEmailIsPutTogetherHereAlone(t *testing.T) {
	t.Parallel()
	makesAnEmail.Verify(t)
	astcheck.Declared(t, "../..", "github.com/barancezayirli/formward/internal/letter.Render")
	folders := astcheck.Folders(t, "../..")
	for _, must := range []string{"../..", "../../internal/handler", "../../internal/broadcaster", "../../internal/webhook"} {
		if !slices.Contains(folders, must) {
			t.Fatalf("%s was not looked at, only %q", must, folders)
		}
	}
	excepted := map[string]string{} // by file, its function
	for place := range showsAnEmail {
		path, name, _ := strings.Cut(place, " ")
		excepted[path] = name
	}
	for _, dir := range folders {
		if dir == "../../internal/mail" || dir == "../../internal/postbox" {
			continue // postbox is a mail server, for tests alone
		}
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			if name, is := excepted[path]; is {
				delete(excepted, path)
				if wrong := onlyShows(f, name); wrong != "" {
					t.Errorf("T10-AC1 %s: %s %s", path, name, wrong)
				}
				continue
			}
			if makesAnEmail.Match(f) {
				t.Errorf("T10-AC1 %s puts an email together. Give a letter.Letter to SendLetter.", path)
			}
		}
	}
	for path, name := range excepted {
		t.Errorf("T10-AC1 there is no %s any more: take its %s off showsAnEmail", path, name)
	}
}

// T10-AC1: what is taken out of a header is taken out in one place.
func TestOneFunctionWritesEveryHeader(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		src  string
		want int
	}{
		"two of them":       {`package x; func a() string { return "From: " }; func b() string { return "\r\nSubject: x" }`, 2},
		"by name":           {`package x; func a(h func(k, v string)) { h("Subject", "x"); h("To", "y") }`, 1},
		"a list beside one": {`package x; var names = []string{"From"}; func a() string { return "Date: %s" }`, 2},
		"nothing like it":   {`package x; func a() string { return "from here: to there" }; type T struct{ To string }`, 0},
	} {
		if got := headerWriters(astcheck.File(t, tc.src)); len(got) != tc.want {
			t.Fatalf("%s: found %q, want %d", name, got, tc.want)
		}
	}
	var writers []string
	_, files := astcheck.Package(t, ".")
	for _, f := range files {
		writers = append(writers, headerWriters(f)...)
	}
	if len(writers) != 1 {
		t.Errorf("T10-AC1 %d places write the headers of an email: %q, want one", len(writers), writers)
	}
}

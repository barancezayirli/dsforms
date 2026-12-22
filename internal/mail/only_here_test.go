package mail_test

import (
	"go/ast"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
		if slices.ContainsFunc(texts(decl), isHeader) {
			out = append(out, name)
		}
	}
	return out
}

func isHeader(text string) bool {
	name, rest, colon := strings.Cut(strings.TrimLeft(text, "\r\n"), ":")
	return slices.Contains(mailHeaders, strings.ToLower(name)) && (!colon || rest == "" || rest[0] == ' ')
}

// texts are the strings written out in a piece of code.
func texts(n ast.Node) (out []string) {
	ast.Inspect(n, func(n ast.Node) bool {
		if _, ok := n.(*ast.ImportSpec); ok {
			return false
		}
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if text, err := strconv.Unquote(lit.Value); err == nil {
				out = append(out, text)
			}
		}
		return true
	})
	return out
}

// makesAnEmail finds a file that puts an email together: it speaks to a mail
// server, writes the versions of an email or a line of its head, or asks for
// both versions of a letter instead of having it sent.
var makesAnEmail = astcheck.Detector{
	Name: "puts an email together",
	Match: func(f *ast.File) bool {
		for _, path := range []string{"net/smtp", "mime/quotedprintable"} {
			if len(astcheck.ImportedAs(f, path)) > 0 {
				return true
			}
		}
		if calls(f, "mime/multipart", "NewWriter") || calls(f, "mime", "QEncoding", "BEncoding") ||
			calls(f, "github.com/barancezayirli/formward/internal/letter", "Render") {
			return true
		}
		return slices.ContainsFunc(texts(f), func(text string) bool {
			low := strings.ToLower(text)
			return strings.Contains(text, ":") && isHeader(text) ||
				strings.Contains(low, "multipart/alternative") || strings.Contains(low, "mime-version")
		})
	},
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

// calls reports whether f uses one of these names of a package.
func calls(f *ast.File, path string, names ...string) (found bool) {
	as := astcheck.ImportedAs(f, path)
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && slices.Contains(names, sel.Sel.Name) {
			if pkg, ok := sel.X.(*ast.Ident); ok && as[pkg.Name] {
				found = true
			}
		}
		return true
	})
	return found
}

// GRD-R14, T10-AC1: an email that is put together somewhere else has none of
// what this package promises.
func TestAnEmailIsPutTogetherHereAlone(t *testing.T) {
	t.Parallel()
	makesAnEmail.Verify(t)
	folders := goFolders(t, "../..")
	for _, must := range []string{"../..", "../../internal/handler", "../../internal/broadcaster", "../../internal/webhook"} {
		if !slices.Contains(folders, must) {
			t.Fatalf("%s was not looked at, only %q", must, folders)
		}
	}
	for _, dir := range folders {
		if dir == "../../internal/mail" || dir == "../../internal/postbox" {
			continue // postbox is a mail server, for tests alone
		}
		_, files := astcheck.Package(t, dir)
		for path, f := range files {
			if makesAnEmail.Match(f) {
				t.Errorf("T10-AC1 %s puts an email together. Give a letter.Letter to SendLetter.", path)
			}
		}
	}
}

// goFolders is every folder of the program with code in it, tests aside.
func goFolders(t *testing.T, root string) (out []string) {
	t.Helper()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || slices.Contains([]string{"node_modules", "testdata", "planning", "work", "e2e"}, name)) {
			return fs.SkipDir
		}
		entries, err := os.ReadDir(path)
		if slices.ContainsFunc(entries, func(e fs.DirEntry) bool {
			return strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go")
		}) {
			out = append(out, strings.TrimSuffix(path, "/"))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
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

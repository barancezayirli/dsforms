package freebie_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/freebie"
)

// What is expected comes from the cases of ACT-AC32 in planning/epics/phase-4-after-a-submit.md, T41.

// Signs that nobody sees, written out because nobody would see them here either.
const (
	turns    = "\u202e" // turns the reading direction: "invoice" + turns + "fdp.exe" is read as "invoiceexe.pdf"
	noWidth  = "\u200b"
	joiner   = "\u200d" // holds the parts of some emoji together
	aMark    = "\ufeff"
	isolates = "\u2066"
)

func TestAFileKeepsTheLastPartOfItsPathAsItsName(t *testing.T) { // ACT-AC32
	t.Parallel()
	for sent, want := range map[string]string{
		"Price list 2027.pdf":              "Price list 2027.pdf",
		"Prix & coûts, été.pdf":            "Prix & coûts, été.pdf",
		"価格表.pdf":                          "価格表.pdf",
		"لائحة الأسعار.pdf":                "لائحة الأسعار.pdf",
		"price 🎁.pdf":                      "price 🎁.pdf",
		`C:\Users\ada\Desktop\list.pdf`:    "list.pdf",
		`\\server\share\list.pdf`:          "list.pdf",
		"/home/ada/list.pdf":               "list.pdf",
		"../../etc/list.pdf":               "list.pdf",
		`..\..\list.pdf`:                   "list.pdf",
		`mixed\of/both\list.pdf`:           "list.pdf",
		"list.pdf" + noWidth:               "list.pdf",
		aMark + "list.pdf":                 "list.pdf",
		"li" + turns + "st.pdf":            "list.pdf",
		isolates + "list.pdf":              "list.pdf",
		"li\r\nst.pdf":                     "list.pdf",
		"li\x00st.pdf":                     "list.pdf",
		"li\x1b[2Kst.pdf":                  "li[2Kst.pdf",
		"  list.pdf  ":                     "list.pdf",
		"archive.tar.gz":                   "archive.tar.gz",
		"no ending":                        "no ending",
		"":                                 "freebie",
		"...":                              "freebie",
		" . . ":                            "freebie",
		"/":                                "freebie",
		`C:\`:                              "freebie",
		noWidth + turns:                    "freebie",
		".pdf":                             "freebie.pdf",
		"..pdf":                            "freebie.pdf",
		noWidth + ".pdf":                   "freebie.pdf",
		"/home/ada/.pdf":                   "freebie.pdf",
		"list.pdf\r\nSet-Cookie: zz=1.pdf": "list.pdfSet-Cookie: zz=1.pdf",
	} {
		if got := freebie.Name(sent); got != want && got != computers(want) {
			t.Errorf("ACT-AC32 a file sent as %q is called %q, want %q", sent, got, want)
		}
	}
}

// computers is a name without the signs that Windows takes in none. Whether they are left out here or
// where the file is written is the build's choice, but nothing else may become of them.
func computers(name string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(`:*?"<>|`, r) {
			return '-'
		}
		return r
	}, name)
}

// TestANameIsNeverMoreThanAName asks the same of whatever a program may send.
func TestANameIsNeverMoreThanAName(t *testing.T) { // ACT-AC32
	t.Parallel()
	const holds = '\u200d'               // an emoji together, which is then seen as one
	long := strings.Repeat("Größe ", 50) // 300 signs
	for _, sent := range []string{
		long + ".pdf", strings.Repeat("a", 300) + ".pdf", strings.Repeat("価", 300) + ".pdf", strings.Repeat("🎁", 300) + ".pdf",
		"list." + strings.Repeat("a", 300), strings.Repeat("a.", 300), strings.Repeat(".", 300) + "pdf", strings.Repeat("a/", 300) + "list.pdf",
		`say "hi".pdf`, `a\"; filename="b.exe`, "a;b=c.pdf", "a%0d%0ab.pdf", "a\xffb.pdf", "\xff\xfe", "a\u2028b.pdf", "a\u0085b.pdf", "a\tb.pdf",
		"family " + "👩" + joiner + "👧" + ".pdf", "NUL", "con.pdf", "list.pdf. . .", "\x7f.pdf", strings.Repeat(noWidth, 300) + "list.pdf",
	} {
		got := freebie.Name(sent)
		units := len(utf16.Encode([]rune(got)))
		switch {
		case got == "" || !utf8.ValidString(got):
			t.Errorf("ACT-AC32 a file sent as %.60q is called %q, which is no name", sent, got)
		case len(got) > 255 || units > 255: // what Linux and what Windows take of one name
			t.Errorf("ACT-AC32 a file sent as %.60q has a name of %d bytes and %d signs", sent, len(got), units)
		case strings.ContainsAny(got, "/\\") || strings.Trim(got, " .") != got:
			t.Errorf("ACT-AC32 a file sent as %.60q is called %.80q, which is a path, or loses its end on Windows", sent, got)
		}
		for _, r := range got {
			if unicode.IsControl(r) || r != holds && unicode.Is(unicode.Cf, r) || unicode.In(r, unicode.Zl, unicode.Zp) {
				t.Errorf("ACT-AC32 a file sent as %.60q has the sign %U in its name, which nobody sees", sent, r)
			}
		}
		if again := freebie.Name(got); again != got {
			t.Errorf("ACT-AC32 the name %.60q becomes %.60q when it is sent again", got, again)
		}
	}
	for _, sent := range []string{long + ".pdf", strings.Repeat("価", 300) + ".pdf", strings.Repeat("🎁", 300) + ".pdf"} {
		got := freebie.Name(sent)
		start, whole := strings.CutSuffix(got, ".pdf")
		if !whole || !strings.HasPrefix(sent, start) || len(start) < 100 {
			t.Errorf("ACT-AC32 a long name is shortened to %q, want its beginning and its ending", got)
		}
	}
}

func TestAProgramIsKnownByItsNameOrItsFirstBytes(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	const (
		pdf     = "%PDF-1.7\n"
		windows = "MZ\x90\x00\x03\x00\x00\x00"
		linux   = "\x7fELF\x02\x01\x01\x00"
		mac     = "\xcf\xfa\xed\xfe\x07\x00\x00\x01"
		both    = "\xca\xfe\xba\xbe\x00\x00\x00\x02" // of a Mac, for two kinds of processor
		script  = "#!/bin/sh\necho hi\n"
		zipped  = "PK\x03\x04\x14\x00"
		text    = "just words"
	)
	for _, one := range []struct {
		name, first string
		is          bool
	}{
		{"setup.exe", windows, true}, {"Setup.EXE", text, true}, {"list.pdf.exe", pdf, true}, {"setup.exe.", text, true}, {"setup.exe . .", text, true},
		{"setup.exe" + noWidth, text, true}, {"setup" + turns + "fdp.exe", text, true}, {`C:\a\setup.exe`, text, true}, {"setup.e\x00xe", text, true},
		{strings.Repeat("a", 300) + ".exe", text, true}, {".exe", text, true},
		{"setup.msi", text, true}, {"run.bat", text, true}, {"run.cmd", text, true}, {"run.com", text, true}, {"saver.scr", text, true},
		{"run.ps1", text, true}, {"run.vbs", text, true}, {"run.js", text, true}, {"run.jar", zipped, true}, {"run.sh", text, true},
		{"list.pdf", windows, true}, {"list.pdf", linux, true}, {"list.pdf", mac, true}, {"list.pdf", both, true}, {"list.pdf", script, true}, {"list", script, true},

		{"list.pdf", pdf, false}, {"Price list 2027.PDF", pdf, false}, {"all.zip", zipped, false}, {"page.html", "<!doctype html><script>alert(1)</script>", false},
		{"list.xlsx", zipped, false}, {"photo.jpg", "\xff\xd8\xff\xe0", false}, {"notes.txt", text, false}, {"list", text, false}, {"book.epub", zipped, false},
		{"exe", text, false}, {"about setup.exe.pdf", pdf, false}, {"example.com.pdf", pdf, false}, {"song.mp3", "ID3\x04", false},
		{"M.txt", "M", false}, {"empty.txt", "", false}, {"Mozart.txt", "Mozart was born", false}, {"css.txt", "# a title", false},
	} {
		if got := freebie.Program(one.name, []byte(one.first)); got != one.is {
			t.Errorf("ACT-AC32 %.60q, which begins with %q, is a program: %v, want %v", one.name, one.first, got, one.is)
		}
	}
}

func TestALinkIsAFullAddressOfAWebsite(t *testing.T) { // ACT-AC32
	t.Parallel()
	for typed, want := range map[string]bool{
		"https://boxworks.example/guide":              true,
		"http://boxworks.example/guide":               true,
		"HTTPS://Boxworks.example/Guide?a=b&c=d#page": true,
		"https://boxworks.example":                    true,
		"https://boxworks.example:8443/guide":         true,
		"https://größe.example/preis?q=é":             true,
		"https://203.0.113.7/guide":                   true,

		"":                                       false,
		"boxworks.example/guide":                 false,
		"//boxworks.example/guide":               false,
		"/guide":                                 false,
		"https://":                               false,
		"https:///guide":                         false,
		"https://:443/guide":                     false,
		"https:boxworks.example":                 false,
		"ftp://boxworks.example/guide":           false,
		"javascript:alert(1)":                    false,
		"JavaScript://boxworks.example/%0aalert": false,
		"data:text/html,hi":                      false,
		"file:///etc/passwd":                     false,
		"mailto:ada@example.com":                 false,
		"https://ada:secret@boxworks.example/":   false,
		"https://ada@boxworks.example/":          false,
		"https://boxworks.example/a\nb":          false,
		"https://boxworks.example/a\r\nX: y":     false,
		"https://boxworks.example/\x00":          false,
		"https://box works.example/":             false,
		`https:\\boxworks.example\guide`:         false,
	} {
		if got := freebie.Link(typed); got != want {
			t.Errorf("ACT-AC32 %q can be given: %v, want %v", typed, got, want)
		}
	}
}

func TestASizeThatIsRefusedNeverReadsAsOneThatIsTaken(t *testing.T) { // ACT-AC32, AC32, design E34
	t.Parallel()
	const mega = 1 << 20
	for bytes, want := range map[int64]string{
		freebie.Most: "10 MB", 24 * mega: "24 MB", mega * 18 / 10: "1.8 MB", mega: "1 MB", 2 * mega: "2 MB",
	} {
		if got := freebie.Size(bytes); got != want {
			t.Errorf("ACT-AC32 %d bytes are %q, want %q", bytes, got, want)
		}
	}
	for bytes, want := range map[int64]string{
		freebie.Most + 1: "10.1 MB", 10*mega + mega/2: "10.5 MB", 10*mega + mega/2 + 1: "10.6 MB", 11 * mega: "11 MB", 11*mega + 1: "11.1 MB",
		24 * mega: "24 MB", 3000 * mega: "3000 MB",
	} {
		if got := freebie.Over(bytes); got != want {
			t.Errorf("ACT-AC32 %d bytes are too many, and are said to be %q, want %q", bytes, got, want)
		}
	}
	for bytes, not := range map[int64]string{1: "0", 200: "0", 60_000: "0"} { // a small one is not nothing
		if got := freebie.Size(bytes); got == "" || strings.HasPrefix(got, not) {
			t.Errorf("ACT-AC32 %d bytes are said to be %q", bytes, got)
		}
	}
}

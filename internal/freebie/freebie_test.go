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

// TestALongNameIsCutBetweenSigns: the last letter that fits keeps its accent, or is left out with it.
func TestALongNameIsCutBetweenSigns(t *testing.T) { // T58, ACT-AC32
	t.Parallel()
	for what, tt := range map[string]struct{ sent, want string }{
		"an accent":            {strings.Repeat("a", 95) + "e\u0301 and more.pdf", strings.Repeat("a", 95) + ".pdf"},
		"a hand with its skin": {strings.Repeat("a", 94) + "👍🏽 and more.pdf", strings.Repeat("a", 94) + ".pdf"},
		"a flag":               {strings.Repeat("a", 94) + "🇩🇪 and more.pdf", strings.Repeat("a", 94) + ".pdf"},
		"one that fits":        {strings.Repeat("a", 92) + "🇩🇪.pdf", strings.Repeat("a", 92) + "🇩🇪.pdf"},
	} {
		if got := freebie.Name(tt.sent); got != tt.want {
			t.Errorf("T58 %s: the name is %+q, want %+q", what, got, tt.want)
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
		{"list.pdf", "MZ\x00\x00", true}, {"list.pdf", "MZ\x01\x00\x02\x00", true}, {"list.pdf", "MZ\x80\x00\x01\x00", true}, {"list.pdf", "MZ\xff\xff", true}, {"list.pdf", "MZ\x7f\x00", true}, {"list.pdf", "MZP\x00\x02", true},
		{"list.pdf", "\xef\xbb\xbf" + script, true}, {"list", "\xef\xbb\xbf#!/usr/bin/env python3\r\n", true},
		{"list.pdf", windows, true}, {"list.pdf", linux, true}, {"list.pdf", mac, true}, {"list.pdf", both, true}, {"list.pdf", script, true}, {"list", script, true},

		{"list.pdf", pdf, false}, {"Price list 2027.PDF", pdf, false}, {"all.zip", zipped, false}, {"page.html", "<!doctype html><script>alert(1)</script>", false},
		{"list.xlsx", zipped, false}, {"photo.jpg", "\xff\xd8\xff\xe0", false}, {"notes.txt", text, false}, {"list", text, false}, {"book.epub", zipped, false},
		{"exe", text, false}, {"about setup.exe.pdf", pdf, false}, {"example.com.pdf", pdf, false}, {"song.mp3", "ID3\x04", false},
		{"list.txt", "MZ list", false}, {"list.txt", "MZ", false}, {"list.txt", "MZ\nAD\n", false}, {"list.txt", "MZ\r\nAD", false}, {"list.txt", "MZ\t27", false}, {"list.txt", "MZ-27", false}, {"list.txt", "MZP list", false},
		{"list.csv", "\xef\xbb\xbfa;b", false}, {"notes.md", "\xef\xbb\xbf# a title", false}, {"notes.txt", "\xef\xbb\xbf", false}, {"notes.txt", " #! is how it begins", false},
		{"M.txt", "M", false}, {"empty.txt", "", false}, {"Mozart.txt", "Mozart was born", false}, {"css.txt", "# a title", false},
	} {
		if got := freebie.Program(one.name, []byte(one.first)); got != one.is {
			t.Errorf("ACT-AC32 %.60q, which begins with %q, is a program: %v, want %v", one.name, one.first, got, one.is)
		}
	}
}

// opensAndRuns are the endings of what a computer or a phone runs, installs, or opens as a disk or a
// shortcut to something else, when somebody presses it.
var opensAndRuns = strings.Fields(`
	.apk .app .appx .bash .bat .bin .cmd .com .command .cpl .deb .dll .dmg .exe .hta .ipa .jar .js .jse .lnk .msc .msi .msix .msp
	.php .pif .pkg .pl .ps1 .psm1 .py .rb .reg .rpm .run .scpt .scr .sh .vbe .vbs .wsf .wsh .zsh
	.appimage .application .appref-ms .appxbundle .chm .gadget .jnlp .msixbundle .mst .scf .url .ws .xll
	.img .iso .vhd .vhdx
	.csh .desktop .diagcab .fish .inf .ksh .library-ms .mpkg .msu .phar .ps1xml .psd1 .pyw .pyz .sct
	.settingcontent-ms .terminal .vb .workflow .wsc`)

func TestWhatRunsWhenItIsOpenedIsAProgram(t *testing.T) { // ACT-AC32, design E34
	t.Parallel()
	for _, ending := range opensAndRuns {
		for _, sent := range []string{"setup" + ending, "Setup" + strings.ToUpper(ending), "list.pdf" + ending, "setup" + ending + " ."} {
			if !freebie.Program(sent, []byte("just words")) {
				t.Errorf("ACT-AC32 %q is no program, and runs when it is opened", sent)
			}
		}
	}
	for _, ending := range strings.Fields(`
		.pdf .doc .docx .odt .rtf .txt .md .pages .xls .xlsx .ods .numbers .csv .tsv .ppt .pptx .odp .key .ics .vcf .html .htm .xml .json
		.jpg .jpeg .png .gif .webp .avif .heic .svg .tif .tiff .bmp .psd .ai .eps .indd .fig .sketch .dwg .dxf .stl .gpx .kml
		.mp3 .m4a .wav .flac .ogg .aac .mid .mp4 .m4v .mov .avi .mkv .webm .srt
		.zip .7z .rar .gz .tar .tgz .ttf .otf .woff .woff2 .epub .mobi .azw3`) {
		for _, sent := range []string{"list" + ending, "LIST" + strings.ToUpper(ending), "about setup.exe" + ending} {
			if freebie.Program(sent, []byte("just words")) {
				t.Errorf("ACT-AC32 %q is taken for a program, and is something to give", sent)
			}
		}
	}
}

// TestTheNameThatIsGivenOutIsJudgedToo: a long name is cut, and what the visitor gets must not end as a
// program does where the name that was sent did not. Each ending comes to stand at each place around the
// two cuts, which are at 100 signs of Windows and at 180 bytes.
func TestTheNameThatIsGivenOutIsJudgedToo(t *testing.T) { // ACT-AC32
	t.Parallel()
	near := func(is, cut int) bool { return is >= cut-3 && is <= cut+3 }
	behind := []string{strings.Repeat("x", 17), strings.Repeat("x", 40), strings.Repeat("é", 40), strings.Repeat("価", 40), strings.Repeat("🎁", 40), strings.Repeat("x ", 40), strings.Repeat("x", 40) + ".pdf"}
	for _, ending := range append([]string{".pdf", ".価格", ".été"}, opensAndRuns...) {
		tried, other, given := 0, 0, 0
		for _, letter := range []string{"a", "é", "価", "🎁"} {
			for _, between := range []string{"", " ", ".", " . ", "...", noWidth} {
				for n := 1; n <= 104; n++ {
					start := strings.Repeat(letter, n) + ending + between
					if !near(len(utf16.Encode([]rune(start))), 100) && !near(len(start), 180) {
						continue
					}
					for _, more := range behind {
						sent := start + more
						tried++
						got := freebie.Name(sent)
						if again := freebie.Name(got); again != got && other < 1 {
							other++
							t.Errorf("ACT-AC32 %q is called %q, and that %q when it is sent again", sent, got, again)
						}
						if freebie.Program(got, nil) && !freebie.Program(sent, nil) && given < 1 {
							given++
							t.Errorf("ACT-AC32 %q is no program, and is given out as %q, which is one", sent, got)
						}
					}
				}
			}
		}
		if tried == 0 {
			t.Errorf("%s never came near a cut", ending)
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
		"https://boxworks.example:65535/guide":        true,
		"https://boxworks.example/%E2%80%AEgpj":       true, // it is seen as it stands there

		"":                                               false,
		"boxworks.example/guide":                         false,
		"//boxworks.example/guide":                       false,
		"/guide":                                         false,
		"https://":                                       false,
		"https:///guide":                                 false,
		"https://:443/guide":                             false,
		"https:boxworks.example":                         false,
		"ftp://boxworks.example/guide":                   false,
		"javascript:alert(1)":                            false,
		"JavaScript://boxworks.example/%0aalert":         false,
		"data:text/html,hi":                              false,
		"file:///etc/passwd":                             false,
		"mailto:ada@example.com":                         false,
		"https://ada:secret@boxworks.example/":           false,
		"https://ada@boxworks.example/":                  false,
		"https://boxworks.example/a\nb":                  false,
		"https://boxworks.example/a\r\nX: y":             false,
		"https://boxworks.example/\x00":                  false,
		"https://box works.example/":                     false,
		`https:\\boxworks.example\guide`:                 false,
		"https://boxworks.example:65536/guide":           false,
		"https://boxworks.example:99999/":                false,
		"http://[2001:db8::1]:70000/":                    false,
		"https://boxworks.example:18446744073709551617/": false,
	} {
		if got := freebie.Link(typed); got != want {
			t.Errorf("ACT-AC32 %q can be given: %v, want %v", typed, got, want)
		}
	}
}

// TestALinkHasNothingThatNobodySees, wherever in it that is: what is read is where it leads.
func TestALinkHasNothingThatNobodySees(t *testing.T) { // ACT-AC32, F5
	t.Parallel()
	for name, sign := range map[string]string{
		"a turn to the left": "\u202e", "an end of a turn": "\u202c", "a mark of a direction": "\u200f", "a turn by itself": "\u2067", "a sign without width": "\u200b",
		"a joiner": "\u200d", "a byte order mark": "\ufeff", "a soft hyphen": "\u00ad", "a sign of a tag": "\U000e0041", "a sign of a variation": "\ufe0f", "a filler": "\u3164",
	} {
		for _, at := range []string{"%shttps://boxworks.example/guide", "https://%sboxworks.example/guide", "https://box%sworks.example/guide", "https://boxworks.example/%sguide",
			"https://boxworks.example/guide?a=%sb", "https://boxworks.example/guide#%spage", "https://boxworks.example/guide%s"} {
			if typed := strings.ReplaceAll(at, "%s", sign); freebie.Link(typed) {
				t.Errorf("ACT-AC32 F5 %+q can be given, with %s in it", typed, name)
			}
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

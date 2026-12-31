package usage

import (
	"go/ast"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"testing/quick"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// What is cut off a visitor, and who isn't counted (T69 of phase 6). What is expected comes from E14 and E17 of
// planning/designs/phase-6-ready-to-launch.md and from what was tried with the real OpenPanel
// (planning/research/phase-6-openpanel.md, section 1 and 2). The addresses are those that are kept free for examples.

func TestAnAddressLosesItsLastPart(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	for address, want := range map[string]string{
		"203.0.113.7": "203.0.113.0", "203.0.113.0": "203.0.113.0", "203.0.113.255": "203.0.113.0", "198.51.100.23": "198.51.100.0",
		// Of a new one the half that a home or an office can choose from goes, and what it was given goes with it.
		"2001:db8:1234:5678:9abc:def0:1234:5678": "2001:db8:1234::", "2001:db8:1234::1": "2001:db8:1234::", "2001:DB8:12::": "2001:db8:12::", "2001:db8::1": "2001:db8::",
		// An old one, written the new way.
		"::ffff:203.0.113.7": "203.0.113.0",
		// What a proxy or a stranger can write there instead.
		"": "", "unknown": "", "Ada Lovelace": "", "203.0.113": "", "203.0.113.7.9": "", "203.0.113.7 ": "", "203.0.113.7, 198.51.100.23": "", "203.0.113.7:443": "", "ada@people.example": "", "fe80::1%ada": "",
	} {
		if got := CutAddress(address); got != want {
			t.Errorf("E14 %q is cut to %q, want %q", address, got, want)
		}
	}
}

// TestNoAddressIsKnownAfterwards: whatever stands in the part that goes, what is left is the same, and is an address.
func TestNoAddressIsKnownAfterwards(t *testing.T) { // LCH-R7, LCH-AC7, E14
	t.Parallel()
	if err := quick.Check(func(old, other [4]byte, new, another [16]byte) bool {
		copy(other[:3], old[:3])
		copy(another[:6], new[:6])
		for _, two := range [][2]netip.Addr{{netip.AddrFrom4(old), netip.AddrFrom4(other)}, {netip.AddrFrom16(new), netip.AddrFrom16(another)}} {
			a, b := CutAddress(two[0].String()), CutAddress(two[1].String())
			if _, err := netip.ParseAddr(a); err != nil || a != b {
				t.Logf("%s is cut to %q, and %s to %q", two[0], a, two[1], b)
				return false
			}
		}
		return true
	}, nil); err != nil {
		t.Errorf("E14 %v", err)
	}
}

// wrapping are the networks whose addresses have one of the old style in them, as internal/config lists them, which refuses to
// write such a one: one that is added there is tried here.
func wrapping(t *testing.T) (all []netip.Prefix) {
	t.Helper()
	raw, err := os.ReadFile("../config/hosted.go")
	if err != nil {
		t.Fatal(err)
	}
	list := regexp.MustCompile(`(?m)^var wrapped = .*$`).FindString(string(raw))
	for _, m := range regexp.MustCompile(`"([0-9a-f:]+/[0-9]+)"`).FindAllStringSubmatch(list, -1) {
		all = append(all, netip.MustParsePrefix(m[1]))
	}
	if len(all) < 3 {
		t.Fatalf("internal/config lists %v, want three networks at least", all)
	}
	return append(all, netip.MustParsePrefix("::ffff:0:0/96"), netip.MustParsePrefix("::/96"))
}

// TestAWrappedAddressLosesItsLastPartToo: in each of those networks the old address stands right behind what they have in common.
// Two that differ in its last part, and in all that follows it, are the same once they are cut.
func TestAWrappedAddressLosesItsLastPartToo(t *testing.T) { // LCH-R7, LCH-AC7, E14
	t.Parallel()
	for _, network := range wrapping(t) {
		at := network.Bits() / 8
		if err := quick.Check(func(old [4]byte, last byte, rest, other [16]byte) bool {
			one, two := network.Addr().As16(), network.Addr().As16()
			copy(one[at:], old[:])
			copy(two[at:], old[:])
			two[at+3] = last
			copy(one[at+4:], rest[:])
			copy(two[at+4:], other[:])
			from, of := netip.AddrFrom16(one).String(), netip.AddrFrom16(two).String()
			a, b := CutAddress(from), CutAddress(of)
			if _, err := netip.ParseAddr(a); err != nil || a != b {
				t.Logf("%s is cut to %q, and %s to %q", from, a, of, b)
				return false
			}
			return true
		}, nil); err != nil {
			t.Errorf("E14 an old address in %s is known afterwards: %v", network, err)
		}
	}
	if got := CutAddress("2002:cb00:714d::1"); strings.Contains(got, "714d") { // 203.0.113.77
		t.Errorf("E14 2002:cb00:714d::1 is cut to %q, with the whole of 203.0.113.77 in it", got)
	}
}

// TestOnlyTheBeginningOfABrowsersNameIsRead: a stranger may write a megabyte there. It is held by what is read and by what is
// kept in memory for it, not by time.
func TestOnlyTheBeginningOfABrowsersNameIsRead(t *testing.T) { // LCH-R7, E16, E17
	long := strings.Repeat("Zz-Long ", 900<<10/8)
	if IsRobot(aPhone + long + "Googlebot") {
		t.Error("E17 what stands behind 900 kB of a browser's name is read")
	}
	costs := func(name string) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		for range 10 {
			IsRobot(name)
			CutBrowser(plain(name))
		}
		runtime.ReadMemStats(&after)
		return (after.TotalAlloc - before.TotalAlloc) / 10
	}
	// Under -race the looks through a name take tens of kB more or less, by chance; a copy of the long one takes 900.
	if few, many := costs(aPhone+long[:8<<10]), costs(aPhone+long); many > few+200<<10 {
		t.Errorf("E16 for a name of 8 kB %d bytes are taken, and for one of 900 kB %d", few, many)
	}
}

// TestWhoIsACrawlerIsAskedOnce for a visit, on its whole way through internal/hosted and this package: it is a look through all of
// what a stranger wrote.
func TestWhoIsACrawlerIsAskedOnce(t *testing.T) { // E17
	t.Parallel()
	does := map[string]map[string]*ast.FuncDecl{"usage": {}, "hosted": {}}
	for name, all := range does {
		_, files := astcheck.Package(t, "../"+name)
		for path, f := range files {
			for _, d := range f.Decls {
				if fn, ok := d.(*ast.FuncDecl); ok && (name == "usage" || filepath.Base(path) == "usage.go") {
					all[fn.Name.Name] = fn
				}
			}
		}
	}
	var asks func(in, name string) int
	asks = func(in, name string) (n int) {
		if name == "IsRobot" {
			return 1
		}
		fn := does[in][name]
		if fn == nil {
			return 0
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			if call, ok := node.(*ast.CallExpr); ok {
				switch to := call.Fun.(type) {
				case *ast.Ident:
					n += asks(in, to.Name)
				case *ast.SelectorExpr:
					on, _ := to.X.(*ast.Ident)
					through, _ := to.X.(*ast.SelectorExpr)
					if in == "hosted" && (on != nil && on.Name == "usage" || through != nil && through.Sel.Name == "counter") {
						n += asks("usage", to.Sel.Name)
					}
				}
			}
			return true
		})
		return n
	}
	if n := asks("hosted", "Visit"); n != 1 {
		t.Errorf("E17 for one visit it is asked %d times whether it is a crawler's, want once", n)
	}
	if n := asks("hosted", "Account"); n != 1 {
		t.Errorf("E17 for one sign-up it is asked %d times whether it is a crawler's, want once", n)
	}
}

// The browsers of people, each as it is written, and as it was cut when it was tried.
var browsers = map[string]string{
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.7258.66 Safari/537.36":                                                "Mozilla/5 (Windows NT 10; Win64; x64) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Safari/537",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36 Edg/139.0.3405.86":                                  "Mozilla/5 (Windows NT 10; Win64; x64) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Safari/537 Edg/139",
	"Mozilla/5.0 (X11; Linux x86_64; rv:141.0) Gecko/20100101 Firefox/141.0":                                                                                             "Mozilla/5 (X11; Linux x86_64; rv:141) Gecko/20100101 Firefox/141",
	"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.6 Safari/605.1.15":                                              "Mozilla/5 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605 (KHTML, like Gecko) Version/18 Safari/605",
	"Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.7258.143 Mobile Safari/537.36":                                         "Mozilla/5 (Linux; Android 15; Pixel 9) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Mobile Safari/537",
	"Mozilla/5.0 (Linux; Android 9; CUBOT_X18_Plus) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.7204.179 Mobile Safari/537.36":                                   "Mozilla/5 (Linux; Android 9; CUBOT_X18_Plus) AppleWebKit/537 (KHTML, like Gecko) Chrome/138 Mobile Safari/537",
	"Mozilla/5.0 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/139.0.7258.76 Mobile/15E148 Safari/604.1":                     "Mozilla/5 (iPhone; CPU iPhone OS 18_6 like Mac OS X) AppleWebKit/605 (KHTML, like Gecko) CriOS/139 Mobile/15E148 Safari/604",
	"Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/28.0 Chrome/130.0.0.0 Mobile Safari/537.36":                         "Mozilla/5 (Linux; Android 14; SM-S918B) AppleWebKit/537 (KHTML, like Gecko) SamsungBrowser/28 Chrome/130 Mobile Safari/537",
	"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36 OPR/121.0.0.0":                                      "Mozilla/5 (Windows NT 10; Win64; x64) AppleWebKit/537 (KHTML, like Gecko) Chrome/138 Safari/537 OPR/121",
	"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36":                                                              "Mozilla/5 (X11; Linux x86_64) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Safari/537",
	"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Safari/537.36":                                                     "Mozilla/5 (X11; CrOS x86_64 14541) AppleWebKit/537 (KHTML, like Gecko) Chrome/139 Safari/537",
	"Mozilla/5.0 (Linux; Android 13; SM-A536B; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/139.0.7258.94 Mobile Safari/537.36 Instagram 390.0.0.43.81": "Mozilla/5 (Linux; Android 13; SM-A536B; wv) AppleWebKit/537 (KHTML, like Gecko) Version/4 Chrome/139 Mobile Safari/537 Instagram 390",
}

func TestABrowserLosesItsSmallVersion(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	for name, want := range browsers {
		got := CutBrowser(name)
		if got != want {
			t.Errorf("E14 %q\nis cut to %q,\nwant       %q", name, got, want)
		}
		if again := CutBrowser(got); again != got {
			t.Errorf("E14 cut twice it is %q, and once %q", again, got)
		}
	}
}

// TestNoVersionIsLeftInWhateverABrowserSays: also in what no browser is called.
func TestNoVersionIsLeftInWhateverABrowserSays(t *testing.T) { // LCH-R7, E14
	t.Parallel()
	small := regexp.MustCompile(`[0-9]\.[0-9]`)
	pieces := []string{"Mozilla/", "Chrome/", "5", "0", "1234", "0", ".", ".", ".", "..", " ", "(", "ü", "\xff"}
	random, had := rand.New(rand.NewPCG(1, 2)), 0
	for range 5000 {
		var name strings.Builder
		for range random.IntN(20) {
			name.WriteString(pieces[random.IntN(len(pieces))])
		}
		if small.MatchString(name.String()) {
			had++
		}
		if got := CutBrowser(name.String()); small.MatchString(got) || len(got) > name.Len() {
			t.Fatalf("E14 %q is cut to %q", name.String(), got)
		}
	}
	if had < 500 {
		t.Errorf("only %d of them had a version, so this tests little", had)
	}
}

func TestAKnownCrawlerIsNoVisitor(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	for _, name := range []string{
		"Mozilla/5.0 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X Build/MMB29P) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/139.0.0.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; bingbot/2.0; +http://www.bing.com/bingbot.htm) Chrome/116.0.1938.76 Safari/537.36",
		"DuckDuckBot/1.1; (+http://duckduckgo.com/duckduckbot.html)",
		"Mozilla/5.0 (compatible; YandexBot/3.0; +http://yandex.com/bots)",
		"Mozilla/5.0 (compatible; Baiduspider/2.0; +http://www.baidu.com/search/spider.html)",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.4 Safari/605.1.15 (Applebot/0.1; +http://www.apple.com/go/applebot)",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; GPTBot/1.2; +https://openai.com/gptbot",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko; compatible; ClaudeBot/1.0; +claudebot@anthropic.com)",
		"Mozilla/5.0 (compatible; AhrefsBot/7.0; +http://ahrefs.com/robot/)",
		"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)",
		"Slackbot-LinkExpanding 1.0 (+https://api.slack.com/robots)", "Twitterbot/1.0", "WhatsApp/2.23.20.0",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/139.0.0.0 Safari/537.36",
		// A program, or nothing. OpenPanel would take each for a server and throw the number away.
		"Java/21.0.2 (Linux; amd64)", "okhttp/4.12.0 (Android 15)",
		"curl/8.7.1", "Wget/1.21.4", "python-requests/2.32.3", "Go-http-client/1.1", "Go-http-client/2.0", "axios/1.7.2", "formward/1.0", "", " ", "Mozilla/5.0",
	} {
		if !IsRobot(name) {
			t.Errorf("E17 %q is taken for a person", name)
		}
	}
	// And whoever isn't one is counted, also with a phone that is called CUBOT.
	for name := range browsers {
		if IsRobot(name) {
			t.Errorf("E17 %q is taken for a crawler", name)
		}
	}
}

func TestWhoAsksNotToBeCounted(t *testing.T) { // LCH-R7, E17
	t.Parallel()
	for _, one := range []struct {
		head, value string
		asks        bool
	}{
		{"DNT", "1", true}, {"Sec-GPC", "1", true}, {"Cookie", PauseCookie + "=1", true}, {"Cookie", "formward_session=zz; " + PauseCookie + "=1", true},
		{"DNT", "0", false}, {"DNT", "", false}, {"DNT", "null", false}, {"Sec-GPC", "0", false}, {"X-None", "1", false},
		{"Cookie", "formward_session=1", false}, {"Cookie", "not_" + PauseCookie + "=1", false}, {"Cookie", "other=" + PauseCookie, false},
	} {
		r := httptest.NewRequest(http.MethodGet, "/pricing", nil)
		r.Header.Set(one.head, one.value)
		if got := AsksNotToBeCounted(r); got != one.asks {
			t.Errorf("E17 with %s: %s they ask not to be counted: %v, want %v", one.head, one.value, got, one.asks)
		}
	}
}

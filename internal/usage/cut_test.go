package usage

import (
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"regexp"
	"strings"
	"testing"
	"testing/quick"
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
		new[0], another[0] = 0x20, 0x20 // none that wraps an old one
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

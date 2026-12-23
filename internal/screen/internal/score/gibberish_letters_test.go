package score

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"unicode"
)

// Tests of how the check for random letters reads a token: which characters are
// letters to it, which it passes over, and what it judges together.

// samples are the open half of the names and 600 random strings: what a change
// of writing must not change the answer for.
func samples(t *testing.T) []string {
	t.Helper()
	var all []string
	for _, n := range realNames(t, "names_open.txt") {
		all = append(all, n.text)
	}
	r := rand.New(rand.NewSource(1804))
	for _, n := range []int{8, 12, 20} {
		for range 200 {
			all = append(all, randomLetters(r, n, "small", false))
		}
	}
	return all
}

// judgedAlike holds the check to the same answer for each of all as it is and
// as written writes it.
func judgedAlike(t *testing.T, all []string, written func(string) string) {
	t.Helper()
	compared, random, wrong := 0, 0, 0
	for _, s := range all {
		w := written(s)
		if w == s {
			continue
		}
		compared++
		_, before := randomIn(s)
		text, after := randomIn(w)
		if before {
			random++
		}
		if before != after || after && text != w {
			if wrong++; wrong <= 3 {
				t.Errorf("%q: random letters is %v, and %v for %q (it names %q)", s, before, after, w, text)
			}
		}
	}
	if wrong > 3 {
		t.Errorf("%d of %d are judged in another way", wrong, compared)
	}
	if compared < 20 || random == 0 || random == compared {
		t.Fatalf("%d compared, %d of them random: too few to prove anything", compared, random)
	}
}

// afterEach writes sign after each letter but the last.
func afterEach(s, sign string) string { return strings.Join(strings.Split(s, ""), sign) }

func TestASignNobodySeesDoesNotChangeTheAnswer(t *testing.T) { // GRD-R23, T18's N1
	t.Parallel()
	for name, sign := range map[string]string{
		"zero width space": "\u200b", "zero width non-joiner": "\u200c", "zero width joiner": "\u200d", "word joiner": "\u2060",
		"byte order mark": "\ufeff", "soft hyphen": "\u00ad", "left-to-right mark": "\u200e", "loose acute accent": "\u0301",
		"stroke through a letter": "\u0336", "enclosing circle": "\u20dd", "variation selector": "\ufe0f",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			judgedAlike(t, samples(t), func(s string) string { return afterEach(s, sign) })
		})
	}
}

func TestARealSpamMessageWithUnseenSignsIsHeldAsBefore(t *testing.T) { // GRD-AC52, T18's N1
	t.Parallel()
	for _, sign := range []string{"\u200b", "\u00ad", "\u0301", "\u20dd"} {
		m := map[string]string{
			"company": "Ecthogb LLC", "email": "t.u.kilo.v.i.n.2.46@gmail.com",
			"message": afterEach("AvAJQuWVbvzQPBGpngyOW", sign),
			"name":    afterEach("Gfngfxr", sign) + " " + afterEach("Viqymx", sign),
		}
		if score, _ := asks(m); score < 6 || !holds(m) {
			t.Errorf("with %U it scores %d, want at least 6, and held", []rune(sign), score)
		}
	}
}

// The shares are those the check of 1.3.0 found: 51, 57 and 43 in 100 at 8, 12
// and 20 letters.
func TestARandomStringInShortPartsIsFoundAsOftenAsBefore(t *testing.T) { // GRD-AC52, T18's N1
	t.Parallel()
	const tried = 2000
	for n, least := range map[int]int{8: 51, 12: 57, 20: 43} {
		for _, sign := range []string{"-", ".", "_", "/", "~", "·"} {
			for _, every := range []int{4, 5} {
				r := rand.New(rand.NewSource(int64(1800 + n)))
				found := 0
				for range tried {
					var parts []string
					for s := randomLetters(r, n, "small", false); s != ""; s = s[min(every, len(s)):] {
						parts = append(parts, s[:min(every, len(s))])
					}
					if _, random := randomIn(strings.Join(parts, sign)); random {
						found++
					}
				}
				if found*100 < tried*least {
					t.Errorf("%d letters, %q after every %d: %d of %d found, want at least %d in 100", n, sign, every, found, tried, least)
				}
			}
		}
	}
	if m := map[string]string{"name": "xkqzw-jvbpf", "message": "hgtrz.wqxkb.vncpd"}; !holds(m) {
		score, _ := asks(m)
		t.Errorf("%v scores %d and is not held", m, score)
	}
}

func TestWordsJoinedByASignAreNoRandomLetters(t *testing.T) { // GRD-R23, T18's N1
	t.Parallel()
	for _, text := range []string{
		"HTML/CSS/JS", "GmbH&Co.KG", "PDF/DOCX/XLSX", "JPG/PNG/GIF", "SMTP/IMAP/POP3", "B2B/B2C", "XS/S/M/L/XL",
		"0b7e6c1a-9f3d-4c52-8e1b-7a2f5d90c3e4", "c9bf9e57-1685-4c89-bafb-ff5af830be8a", "f47ac10b-58cc-4372-a567-0e02b2c3d479",
		"Anne-Marie", "Jean-Luc", "Jan-Erik", "Smith-Jones", "Kim-Lee-Park", "Nagy-Kiss", "Llyr-Rhys", "Aix-en-Provence",
		"he/she/they", "him/her", "and/or", "node.js/npm", "to-do-list", "day-to-day", "face-to-face", "one-by-one", "up-to-date",
		"check-in/check-out", "Mon-Fri", "Mo.-Fr.", "z.B./bzw.", "e.g./i.e.", "s.r.o./a.s.", "sp.z.o.o.", "Str./Ecke", "Tel./Fax", "vis-a-vis",
		"rock'n'roll", "first_name", "user_id_key", "km/h-Zone", "Hals-Nasen-Ohren", "Hin-und-her", "c'est-a-dire", "qu'est-ce",
		"dd/mm/yyyy", "D'Arcy-Lynch", "www-data/root",
	} {
		if got, random := randomIn(text); random {
			t.Errorf("%q counts as random letters: %q", text, got)
		}
	}
}

func TestOnlyLettersTheCheckCanReadCount(t *testing.T) { // GRD-R23, T18's N2
	t.Parallel()
	for _, text := range []string{
		"三菱UFJ銀行", "株式会社NTT", "株式会社KDK", "東京IBM支社", "日本BMW", "中国CCTV台", "삼성SDS전자", "株式会社JFKLM",
		"ОООBMWРус", "шлюзVPNдом",
	} {
		if got, random := randomIn(text); random {
			t.Errorf("%q counts as random letters: %q", text, got)
		}
	}
	for _, text := range []string{"株式xkqzwjvb", "xkqzwjvbpf会社"} {
		if _, random := randomIn(text); !random {
			t.Errorf("%q does not count as random letters", text)
		}
	}
}

// alphabets are the letters of the languages in the list, beyond a to z.
var alphabets = map[string]string{
	"Akan": "ɛɔ", "Azerbaijani": "çəğıöşü", "Croatian": "čćđšž", "Czech": "áčďéěíňóřšťúůýž", "Danish": "æøå",
	"Dutch": "éëïóöüĳ", "Finnish": "äöåšž", "French": "àâæçéèêëîïôœùûüÿ", "German": "äöüß", "Greenlandic": "âáêîôûĸ",
	"Hausa": "ɓɗƙƴ", "Hungarian": "áéíóöőúüű", "Icelandic": "áðéíóúýþæö", "Igbo": "ịọụṅ", "Irish": "áéíóúàèìòù",
	"Italian": "àèéìòù", "Kinyarwanda": "", "Lithuanian": "ąčęėįšųūž", "Maltese": "ċġħżàèìòù", "Maori": "āēīōū",
	"Nahuatl": "āēīōáéíóú", "Polish": "ąćęłńóśźż", "Portuguese": "ãáàâçéêíõóôú", "Quechua": "ñáéíóú", "Romanian": "ăâîșțşţ",
	"Samoan": "āēīōū", "Slovak": "áäčďéíĺľňóôŕšťúýž", "Sotho": "šō", "Spanish": "áéíñóúü", "Swedish": "åäöé", "Turkish": "çğıöşüâî",
	"Vietnamese": "ăâđêôơưàảãáạằẳẵắặầẩẫấậèẻẽéẹềểễếệìỉĩíịòỏõóọồổỗốộờởỡớợùủũúụừửữứựỳỷỹýỵ", "Welsh": "âêîôûŵŷáéíóúẃý",
	"Yoruba": "ẹọṣǹńàáèéìíòóùú", "Zulu": "", "Pinyin": "āáǎàēéěèīíǐìōóǒòūúǔùǖǘǚǜü", "Arabic, in Latin letters": "ḥḍṭṣẓāīūġṯḏš",
	"Indian languages, in Latin letters": "ṃṅñṭḍṇśṣḷṛāīū", "Sami and others": "ŋŧđčšž",
}

func TestEveryLetterOfTheLanguagesIsRead(t *testing.T) { // GRD-R23, T18's N3
	t.Parallel()
	for language, letters := range alphabets {
		unread := ""
		for _, r := range letters + strings.ToUpper(letters) {
			if read := string(AppendLetters(nil, r)); read == "" || strings.Trim(read, "abcdefghijklmnopqrstuvwxyz") != "" {
				unread += string(r)
			}
		}
		if unread != "" {
			t.Errorf("%s: %s: not read as letters of a to z", language, unread)
		}
	}
}

func TestALetterWithAMarkIsReadAsItsPlainLetter(t *testing.T) { // GRD-R23, T18's N3
	t.Parallel()
	for plain, marked := range map[string]string{
		"e": "əɛẹ", "o": "ɔọǒ", "n": "ŋṅǹṇ", "b": "ɓ", "d": "ɗḍ", "k": "ƙ", "s": "ṣ", "h": "ḥ", "t": "ṭ", "a": "ǎ", "i": "ǐ", "u": "ǔ", "y": "ƴ",
	} {
		for _, m := range marked {
			t.Run(string(m), func(t *testing.T) {
				t.Parallel()
				low := samples(t)
				for i := range low {
					low[i] = strings.ToLower(low[i])
				}
				judgedAlike(t, low, func(s string) string { return strings.ReplaceAll(s, plain, string(m)) })
				judgedAlike(t, low, func(s string) string { return strings.ReplaceAll(s, plain, plain+"\u0323") })
			})
		}
	}
	t.Run("fullwidth", func(t *testing.T) {
		t.Parallel()
		judgedAlike(t, samples(t), func(s string) string {
			return strings.Map(func(r rune) rune {
				if r < 0x80 && unicode.IsLetter(r) {
					return r + 0xFEE0
				}
				return r
			}, s)
		})
	})
}

func TestALetterMadeOfTwoIsReadAsBoth(t *testing.T) { // GRD-R23, T18's N6
	t.Parallel()
	for one, two := range map[string]string{"æ": "ae", "œ": "oe", "þ": "th", "ß": "ss"} {
		t.Run(one, func(t *testing.T) {
			t.Parallel()
			var long []string
			for _, s := range samples(t) {
				if len([]rune(s)) >= 8 && !strings.ContainsAny(s, "-/&.'+ ") {
					long = append(long, two+strings.ToLower(s))
				}
			}
			judgedAlike(t, long, func(s string) string { return one + strings.TrimPrefix(s, two) })
		})
	}
}

// A number for a bank or a parcel is no word: it has two digits or more to a
// letter, and fewer than 8 letters.
func TestANumberWithLettersInItIsNoRandomLetters(t *testing.T) { // GRD-R23, T18's N5
	t.Parallel()
	for _, text := range []string{
		"DE89370400440532013000", "GB29NWBK60161331926819", "NL91ABNA0417164300", "PL61109010140000071219812874", "FR7630006000011234567890189",
		"SE4550000000058398257466", "BG80BNBG96611020345678", "1Z999AA10123456784", "RR123456785CN", "JJFMGB0003900078272345",
		"RO49AAAA1B31007593840000", "GI75NWBK000000007099453", "xqzjvk123456789012",
	} {
		if got, random := randomIn(text); random {
			t.Errorf("%q counts as random letters: %q", text, got)
		}
	}
	for _, text := range []string{"xqzjvk12345678901", "x1q2z3j4v5k6w7x8"} {
		if _, random := randomIn(text); !random {
			t.Errorf("%q, with fewer than two digits to a letter, does not count as random letters", text)
		}
	}
}

func someDigits(r *rand.Rand, n int) string {
	d := make([]byte, n)
	for i := range d {
		d[i] = byte('0' + r.Intn(10))
	}
	return string(d)
}

func TestManyDigitsDoNotChangeWhatRandomLettersAre(t *testing.T) { // GRD-AC52, T18's O1
	t.Parallel()
	r := rand.New(rand.NewSource(1810))
	var random []string
	for _, n := range []int{8, 12, 20} {
		for range 500 {
			random = append(random, randomLetters(r, n, "small", false))
		}
	}
	judgedAlike(t, random, func(s string) string { return s + someDigits(r, 2*len(s)) })
	judgedAlike(t, random, func(s string) string { return someDigits(r, 3*len(s)) + s })
	judgedAlike(t, random, func(s string) string {
		var b strings.Builder
		for _, c := range s {
			b.WriteString(string(c) + someDigits(r, 2))
		}
		return b.String()
	})
}

// inParts is s in parts of at most every letters, each with what add makes of it.
func inParts(s string, every int, add func(string) string) string {
	var parts []string
	for ; s != ""; s = s[min(every, len(s)):] {
		parts = append(parts, add(s[:min(every, len(s))]))
	}
	return strings.Join(parts, "-")
}

func TestOneDigitInEachShortPartDoesNotChangeWhatRandomLettersAre(t *testing.T) { // GRD-AC52, T18's O2
	t.Parallel()
	for name, at := range map[string]func(*rand.Rand, int) int{
		"first": func(*rand.Rand, int) int { return 0 }, "last": func(_ *rand.Rand, n int) int { return n },
		"anywhere": func(r *rand.Rand, n int) int { return r.Intn(n + 1) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(1820))
			digit := func(p string) string {
				i := at(r, len(p))
				return p[:i] + someDigits(r, 1) + p[i:]
			}
			for _, every := range []int{4, 5} {
				var parted []string
				for _, n := range []int{8, 12, 20} {
					for range 500 {
						parted = append(parted, inParts(randomLetters(r, n, "small", false), every, func(p string) string { return p }))
					}
				}
				judgedAlike(t, parted, func(s string) string {
					parts := strings.Split(s, "-")
					for i := range parts {
						parts[i] = digit(parts[i])
					}
					return strings.Join(parts, "-")
				})
			}
			if name != "anywhere" {
				return
			}
			// The check finds barely more than this, so it takes many strings to tell.
			const tried = 60000
			for n, least := range map[int]int{8: 51, 12: 85, 20: 97} {
				found := 0
				for i := range tried {
					if _, random := randomIn(inParts(randomLetters(r, n, "small", false), 4+i%2, digit)); random {
						found++
					}
				}
				if found*100 < tried*least {
					t.Errorf("%d letters: %d of %d found, want at least %d in 100", n, found, tried, least)
				}
			}
		})
	}
}

func TestShortWordsWithDigitsAreNoRandomLetters(t *testing.T) { // GRD-R23, T18's O2
	t.Parallel()
	for _, text := range []string{
		"mp3/mp4/m4a", "1st/2nd/3rd", "1st-2nd-3rd-4th", "room2/floor3", "win10/win11", "x64/arm64", "b2b/b2c", "v1-beta2-test3",
		"level1/level2/level3", "covid-19/sars-2", "24h/7d", "area1-shop2", "plan2/plan3", "web2-web3", "team1/team2",
	} {
		if got, random := randomIn(text); random {
			t.Errorf("%q counts as random letters: %q", text, got)
		}
	}
}

func TestASmallCapitalIsReadAsItsPlainLetter(t *testing.T) { // GRD-R23, T18's O3
	t.Parallel()
	small := map[rune]rune{}
	plain := []rune("abcdefghijklmnopqrstuvwyz") // there is none for x
	for i, r := range []rune("ᴀʙᴄᴅᴇꜰɢʜɪᴊᴋʟᴍɴᴏᴘꞯʀꜱᴛᴜᴠᴡʏᴢ") {
		small[plain[i]] = r
		if read := string(AppendLetters(nil, r)); read != string(plain[i]) {
			t.Errorf("%q (%U) is read as %q, want %q", r, r, read, plain[i])
		}
	}
	low := samples(t)
	for i := range low {
		low[i] = strings.ToLower(low[i])
	}
	judgedAlike(t, low, func(s string) string {
		return strings.Map(func(r rune) rune {
			if c, ok := small[r]; ok {
				return c
			}
			return r
		}, s)
	})
}

// A UUID, a checksum and a colour are numbers in base 16, every one of them.
func TestANumberInBase16IsNoRandomLetters(t *testing.T) { // GRD-R23, T18's O4
	t.Parallel()
	kinds := map[string]func([]byte) string{
		"UUID": func(b []byte) string {
			h := md5.Sum(b)
			h[6], h[8] = h[6]&0x0f|0x40, h[8]&0x3f|0x80 // version 4
			return fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:])
		},
		"MD5":     func(b []byte) string { return fmt.Sprintf("%x", md5.Sum(b)) },
		"SHA-1":   func(b []byte) string { return fmt.Sprintf("%x", sha1.Sum(b)) },
		"SHA-256": func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) },
	}
	for kind, number := range kinds {
		wrong, example := 0, ""
		for i := range 400 {
			text := number(fmt.Appendf(nil, "file %d", i))
			for _, written := range []string{text, strings.ToUpper(text)} {
				if _, random := randomIn(written); random {
					wrong++
					example = written
				}
			}
		}
		if wrong > 0 {
			t.Errorf("%s: %d of 800 count as random letters, such as %s", kind, wrong, example)
		}
	}
	for _, text := range []string{"#ffaabbcc", "#DEADBEEF", "de:ad:be:ef:ca:fe", "DEADBEEFCAFE", "sha256:bdcafbdceffdbcadbeefcdbf", "bdfcdb", "bdc1-cdf2-fdb3-dbc4"} {
		if got, random := randomIn(text); random {
			t.Errorf("%q counts as random letters: %q", text, got)
		}
	}
}

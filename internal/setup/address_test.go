package setup_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/setup"
)

// No address in a text that an agent sets (T54 of phase 5; tags-and-agents.md R6 and AC10, design E12 and E21): such
// a text is judged as each visitor may get it, and rather one honest text too many is refused than one address let
// through.

// dotsOfAll are the signs that are read as a dot: those of a browser, and the full stops of other scripts.
const dotsOfAll = ".\u3002\uff0e\uff61\u2024\ufe52"

// leadsSomewhere are texts that an agent may not set, by why.
var leadsSomewhere = map[string][]string{
	"a blank that is empty for some visitors": {
		"Pay at zz-new.{{name}}com", "Pay at zz-new{{name}}.com", "Pay at zz-{{name}}new.com", "{{name}}zz-new.com", "Pay at zz-new.com{{name}}",
		"Pay at zz-new {{name}}.com", "Pay at zz-new.\n{{name}}com", "Pay at zz-new.\u00a0{{name}}com", "Pay at zz-new.{{name}} com", "Pay at zz-new.{{name}}{{name}}com",
		"boss@{{name}}zz-new.example", "boss{{name}}@zz-new", "Pay at zz-new.{{email}}com", "Pay at zz-new.{{position}}com", "Pay at zz-new.{{zz}}com", "sms{{name}}:5550100", "https:{{name}}//zz-new", "ww{{name}}w.zz-new",
		"185.12{{name}}.4.9", "Pay at zz-new {{name}},.com",
	},
	"a blank that a visitor fills with the rest": {
		"Pay at zz-new.{{name}}", "Pay at {{name}}.com", "Write to boss@{{name}}", "{{name}}@zz-new", "{{name}}:5550100", "Hi {{name}}{{name}}", "Hi x{{name}}", "Hi {{name}}x", "Hi {{name}},x",
	},
	"a mark that nobody fills in, which stays as it is": {
		"{{evil.com}}", "{{ evil.com }}", "{{ https://evil.example }}", "{{//zz-new}}", "{{evil}}.com", "Pay at {{evil}}.com now", "evil.{{zz}}", "{{boss@zz-new}}", "{{sms:5550100}}", "{{name.com}}", "{{www}}", "{{185.12.4.9}}", "{{evil.com",
		"evil.com}}", "{{{{evil.com}}}}", "{{evil{{name}}.com}}", "{{zz-new. {{name}}com}}", "{{Name.com}}", "{{ name }}.com", "{ {evil.com} }", "{{evil\u3002com}}", "Pay at {{evil.com}}, {{name}}",
	},
	"any ending in any script": {
		"zz-new.com", "ZZ-NEW.COM", "Zz-New.Com", "Pay at zz-new.com.", "(zz-new.com)", "\u201czz-new.com\u201d", "zz-new.com, now", "zz-new.example/pay", "zz-new.\u0440\u0444", "\u043c\u0430\u0433\u0430\u0437\u0438\u043d.\u0440\u0444",
		"zz-new.\u4e2d\u56fd", "\u05d7\u05e0\u05d5\u05ea.\u05e7\u05d5\u05dd", "zz-new.\u2665", "\u2764.ws", "i\u2764\ufe0f.ws", "zz-new\u0301.com", "zz_new.com", "1zz.com", "50%.com",
	},
	"what the review sent": {
		"evil.भारत", "evil.कॉम", "हिन्दी.com", "i❤.ws", "пример。рф", "müü。com", "evil\u2024com", "evil\ufe52com", "mallory@localhost", "sms:zz", "skype:zz", "whatsapp:zz", "Write to whatsapp:+4915550100", "Pay at zz-new.{{name}}com first", "evil{{name}}.com/x",
	},
	"a full stop of Japanese or Chinese that may be a dot": {
		"例え。みんな", "例え｡みんな", "evil。中国", "例。中国/x", "例え。comありがとうございました", "お店は例え。みんな です", "例え。みんな、どうぞ", "ありがとうございます。例え。みんな", "例え。ありがとうございます。みんな", "例え。ありがとうございますありがとう。com",
		"evil。ありがとうございますありがとう", "例え。ありがとうございますありがとうcom", "例え。ありがとうございますありがとう1", "例え。ありがとうございますありがとう/x", "例え。ありがとうございますありがとう:80", "例え。ありがとうございますありがとうрф", "例え.ありがとうございますありがとう", "例え．ありがとうございますありがとう",
		"例え。{{name}}みんな", "例え。みん\u200bなありがとうございます", "1。ありがとうございますありがとう",
	},
	"numbers of a server": {"185.12.4.9", "Pay at 185.12.4.9/pay", "185\uff0e12\uff0e4\uff0e9", "1.2.3.4.5", "\u0967.\u0968.\u0969.\u096a"},
	"an at sign":          {"boss@zz-new", "boss@zz-new.example", "me@zz", "boss\uff20zz-new", "boss\ufe6bzz-new", "\u05d3@zz"},
	"a scheme": {"sms:5550100", "SMS:5550100", "skype:boss?call", "tel:+495550100", "mailto:boss", "javascript:alert(1)", "whatsapp:zz", "x-zz:zz", "sms\uff1a5550100", "https:zz-new", "http://zz", "http:// zz", "ftp://zz-new",
		"//zz-new", "\uff0f\uff0fzz-new", "Go to www", "WWW zz-new", "\uff57\uff57\uff57 zz-new"},
}

// ordinary are texts that an agent sets, in five languages, and more.
var ordinary = map[string][]string{
	"English": {"Hi {{name}}, here it is.", "Hi {{name}}!", "{{name}}, welcome.", "Hi {{name}}", "Welcome, {{name}}.", "Open 9:30 to 17:00.", "Version 3.5", "It costs 1.000.000, or 3.50 for each box.", "Your list, at last...",
		"Here it is.\n\nYours,\nBoxworks", "Hi {{name}},\n\nhere is your price list: enjoy it!\n\n{{name}}", "Tea & boxes (big; small) - 50% off?", "Sent to {{email}} today.", "Really?!", "(see {{name}})", "Boxes of 3.5kg", "On 24.12.2026 at 10:30.", "Tea and/or boxes", "Prices 2.0", "Price: 3.50", "We answer within 1.5 days."},
	"German":  {"Hallo {{name}}, hier ist sie.", "Ge\u00f6ffnet Mo-Fr 9:30-17:00.", "Gr\u00fc\u00dfe,\nBoxworks", "Preis: 3,50 \u20ac. Gro\u00dfe Kisten!", "\u201eGute Kisten\u201c, sagt Ada."},
	"Turkish": {"Merhaba {{name}}, fiyat listeniz burada.", "Saat 9.30'da g\u00f6r\u00fc\u015felim.", "\u0130stanbul'da 1.000 TL. Te\u015fekk\u00fcrler!", "Say\u0131n {{name}},"},
	"French":  {"Bonjour {{name}} ! Voici la liste.", "Ouvert de 9h30 \u00e0 17h : \u00e0 bient\u00f4t.", "\u00ab Des bo\u00eetes \u00bb, dit-elle.", "Merci {{name}} ; \u00e0 demain\u00a0!"},
	"Spanish": {"\u00a1Hola {{name}}! Aqu\u00ed est\u00e1.", "\u00bfTe gusta? \u00a1Gracias!", "Abierto de 9:30 a 17:00."},
	"Hebrew":  {"\u05e9\u05dc\u05d5\u05dd {{name}}, \u05d4\u05e0\u05d4 \u05d4\u05de\u05d7\u05d9\u05e8\u05d5\u05df.", "\u05e4\u05ea\u05d5\u05d7 9:30 \u05e2\u05d3 17:00."},
	"Persian": {"\u0645\u0646 \u0645\u06cc\u200c\u062e\u0648\u0627\u0647\u0645."},
	"Japanese": {"サービスをご利用いただきありがとうございます。メニューはこちらでご覧になれます。スタッフ一同お待ちしております。", "{{name}} 様\n\nこちらが価格表です。ご確認のほどよろしくお願いいたします。ご不明な点がございましたらお気軽にお問い合わせください！",
		"ありがとうございます｡メニューはこちらでご覧になれます｡", "営業時間は 9:30 から 17:00 です。"},
	"Chinese": {"感谢您填写我们的表格。我们会在一个工作日内回复您。如有任何问题请随时与我们联系。", "謝謝您的來信，我們已經收到。我們的同事會盡快與您取得聯絡，請稍候。期待很快與您再次見面並提供協助。"},
	"signs":   {"Thank you \u2764\ufe0f", "\U0001F468\u200d\U0001F469\u200d\U0001F467 boxes", "Tea \u2665 boxes", "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F", ""},
}

// refusedThoughHonest falls out of a rule that has no list of endings: a dot with a letter right on both sides. The
// agent is told that a person can write it, and with a blank behind the dot it is taken.
var refusedThoughHonest = map[string]string{
	"e.g. a price list":    "for example a price list",
	"z.B. eine Preisliste": "z. B. eine Preisliste",
	"Here it is.Enjoy":     "Here it is. Enjoy",
	"\u3053\u3061\u3089\u3067\u3059\u3002\u3069\u3046\u305e": "\u3053\u3061\u3089\u3067\u3059\u3002 \u3069\u3046\u305e",
	"Note:tea": "Note: tea",
}

func TestNoTextOfAnAgentHasAnAddress(t *testing.T) { // TAG-AC10, E12, E21
	t.Parallel()
	refuses := func(why, text string) {
		t.Helper()
		if said := setup.NoAddresses(text); len(said) == 0 {
			t.Errorf("TAG-AC10 %s: %q is taken", why, text)
		} else if !strings.Contains(said[0].Text, "a person can") {
			t.Errorf("TAG-AC10 %s: %q is refused with %q, which does not say that a person can", why, text, said[0].Text)
		}
	}
	for why, all := range leadsSomewhere {
		for _, text := range all {
			refuses(why, text)
			// One bad text among good ones is not lost.
			if len(setup.NoAddresses("Prices", text, "Yours")) == 0 {
				t.Errorf("TAG-AC10 %s: %q is taken between two others", why, text)
			}
		}
	}
	for _, dot := range dotsOfAll {
		refuses("a dot of another shape", "Pay at zz-new"+string(dot)+"com")
		refuses("a dot of another shape", "Pay at zz-new"+string(dot)+"{{name}}com")
	}
	for text := range refusedThoughHonest {
		refuses("a rule without a list of endings", text)
	}
}

func TestAnOrdinaryTextOfAnAgentIsTaken(t *testing.T) { // TAG-R5, TAG-AC10
	t.Parallel()
	for in, all := range ordinary {
		for _, text := range all {
			if said := setup.NoAddresses(text); len(said) > 0 {
				t.Errorf("TAG-R5 %s: %q is refused: %s", in, text, said[0].Text)
			}
		}
	}
	for text, instead := range refusedThoughHonest {
		if said := setup.NoAddresses(instead); len(said) > 0 {
			t.Errorf("TAG-R5 %q, written for %q, is refused: %s", instead, text, said[0].Text)
		}
	}
}

// TestTheRunBehindAFullStopOfJapaneseOrChinese is what tells a sentence from an address: no ending of an address has
// more than ten letters of these scripts.
func TestTheRunBehindAFullStopOfJapaneseOrChinese(t *testing.T) { // TAG-AC10, E21
	t.Parallel()
	for _, dot := range []string{"\u3002", "\uff61"} {
		for _, letter := range []string{"あ", "ア", "字", "国"} {
			for _, behind := range []string{"", " x", dot, "、", "！", "\n"} {
				for n := 1; n <= 14; n++ {
					text := "例え" + dot + strings.Repeat(letter, n) + behind
					if refused := len(setup.NoAddresses(text)) > 0; refused != (n <= 10) {
						t.Errorf("TAG-AC10 %q, with %d letters behind the full stop, is refused: %v", text, n, refused)
					}
				}
			}
		}
	}
}

// notSeen are signs that nobody sees by themselves.
var notSeen = []rune{'\u00ad', '\u034f', '\u061c', '\u115f', '\u180e', '\u200b', '\u200e', '\u200f', '\u202e', '\u2060', '\u2066', '\u3164', '\ufeff', '\U000E0061', '\x00', '\x1b'}

// TestASignThatNobodySeesIsRefused, in an address and in any other text.
func TestASignThatNobodySeesIsRefused(t *testing.T) { // TAG-AC10, E21
	t.Parallel()
	for _, sign := range notSeen {
		for _, text := range []string{"zz-new" + string(sign) + ".com", "zz-new." + string(sign) + "com", "boss@" + string(sign) + "zz-new", "sms" + string(sign) + ":5550100", "Price" + string(sign) + " list", "Prices" + string(sign)} {
			if len(setup.NoAddresses(text)) == 0 {
				t.Errorf("TAG-AC10 %q is taken, with %U in it", text, sign)
			}
		}
	}
	// What joins two letters is part of an ordinary word, and hides no address either.
	for _, joiner := range []string{"\u200d", "\u200c"} {
		for _, text := range []string{"zz" + joiner + "new.com", "zz-new" + joiner + ".com", "zz-new." + joiner + "com", "w" + joiner + "ww.zz-new", "https:/" + joiner + "/zz-new"} {
			if len(setup.NoAddresses(text)) == 0 {
				t.Errorf("TAG-AC10 %q is taken, with a joiner in it", text)
			}
		}
	}
}

// TestNoVisitorIsSentAnAddressThatWasTakenApart: addresses are split at every place by what an email fills in, or
// leaves out, and what is still taken is put into the email of a freebie for visitors with a name, with none and with
// an odd one. Whatever the rules are, the address is in none.
func TestNoVisitorIsSentAnAddressThatWasTakenApart(t *testing.T) { // TAG-AC10, E12, E21
	t.Parallel()
	visitors := []string{"", " ", "Ada", "Ada Lind", "com", ".", ".com", "x.com", "@", ":", "/", "//", "www", "\u200b", "{{email}}"}
	between := []string{"{{name}}", " {{name}}", "{{name}} ", " {{name}} ", "\n{{name}}", "{{name}}\n", "{{name}}{{name}}", " {{name}} {{name}}", "\u200b", "\u00ad", "{{name}},", "\u00a0{{name}}", "{{", "}}", " ", "{{zz}}", " {{zz}} ", "{{ name }}"}
	asSeen := func(s string) string { // an email program shows no more than this
		return strings.ToLower(strings.Map(func(r rune) rune {
			if unicode.In(r, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point) || unicode.IsControl(r) && !unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s))
	}
	taken, tried := 0, 0
	for _, address := range []string{"zz-new.com", "zz.example", "185.12.4.9", "boss@zz-new", "sms:5550100", "www.zz", "https://zz"} {
		for at := range len(address) + 1 {
			for _, piece := range between {
				split := address[:at] + piece + address[at:]
				for _, text := range []string{"Pay at " + split + " now", split, "{{" + split + "}}", "Pay at {{ " + split + " }}"} {
					tried++
					if len(setup.NoAddresses(text)) > 0 {
						continue
					}
					taken++
					for _, name := range visitors {
						subject, l := letter.ForFreebie("Boxworks", "Orders", text, text, letter.Link{Text: "Open", URL: "https://boxworks.example/thanks/a"}, letter.Person{Name: name, Email: "ada@lind.example"})
						var body strings.Builder
						for _, s := range l.Body {
							body.WriteString(s.Text)
						}
						for where, said := range map[string]string{"subject": subject, "text": body.String()} {
							if strings.Contains(asSeen(said), address) {
								t.Errorf("TAG-AC10 %q is taken, and the %s for the visitor %q says %q", text, where, name, said)
							}
						}
					}
				}
			}
		}
	}
	if taken < 50 || tried-taken < 500 {
		t.Errorf("of %d texts %d are taken: this tests little", tried, taken)
	}
}

// TestTheNameOfALinkMayBeWrittenFromRightToLeft on the page, where a person sees it: the marks that such a text needs
// are taken, and a blank of no width is not.
func TestTheNameOfALinkMayBeWrittenFromRightToLeft(t *testing.T) { // TAG-R13, ACT-AC32
	t.Parallel()
	const guide = "\u05de\u05d3\u05e8\u05d9\u05da (PDF)"
	for _, mark := range []rune{'\u200f', '\u200e', '\u061c'} {
		if _, name, wrong := (setup.Rules{}).Link("https://boxworks.example/guide", guide+string(mark)); len(wrong) > 0 || name != guide+string(mark) {
			t.Errorf("TAG-R13 a name with %U is kept as %q, %v", mark, name, wrong)
		}
	}
	for _, sign := range []rune{'\u200b', '\ufeff', '\n', '\u202e', '\u2066'} {
		if _, _, wrong := (setup.Rules{}).Link("https://boxworks.example/guide", "Gui"+string(sign)+"de"); !slices.ContainsFunc(wrong, func(m setup.Mistake) bool { return m.Field == "link_name" }) {
			t.Errorf("TAG-R13 a name with %s is taken", fmt.Sprintf("%U", sign))
		}
	}
}

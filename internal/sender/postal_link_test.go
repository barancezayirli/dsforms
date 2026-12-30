package sender_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/sender"
)

// What in a postal address an email program makes a link of (T72 of phase 6). What is expected comes from LCH-R17, from how
// people write an address in their country, and from what the ending of a web address can be: two letters at least, and no
// digit first (RFC 1123, and the list of endings). The addresses are made up.

// TestAnAddressOnAnEnvelopeIsNoLink: words cut short with a dot, by the style of a country.
func TestAnAddressOnAnEnvelopeIsNoLink(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	for country, all := range map[string][]string{
		"America":     {"123 N. Sample St., Apt. 4B", "P.O. Box 12", "Bldg.3B, Fl.2", "Acme Inc.\nSte. 100", "Washington, D.C. 00000", "Unit A.1"},
		"Britain":     {"Flat 3, 1 St. Example's Rd., London N.W.1", "Example Ltd., c/o J.R. Doe"},
		"Germany":     {"Musterstr.5", "Musterstr. 12a", "Postf. 10 01 01", "Example e.V.", "z.H. Frau Muster", "Nr.5a, 3. OG"},
		"Netherlands": {"Example B.V., t.a.v. Jan", "Postbus 12"},
		"France":      {"B.P.123", "Example S.A.R.L., 12 bis, rue de l'Exemple", "Z.I. Nord, Bât. B"},
		"Italy":       {"Example S.p.A.\nVia Esempio, 5/a", "Example S.r.l."},
		"Spain":       {"C/ Ejemplo, n.º 5, 1.ª planta", "Avda. Ejemplo 5, 3.º B", "Example S.A. de C.V."},
		"Portugal":    {"R. Exemplo, n.º 5, r/c Dto."},
		"Brazil":      {"Av. Exemplo, 1.234\n01.234-567"},
		"Poland":      {"Example sp. z o.o.\nul. Przykładowa 5 m. 3", "Sp.z o.o."},
		"Czechia":     {"Example s.r.o.\nč.p. 12", "Example a.s."},
		"Greece":      {"Τ.Θ. 5\nΤ.Κ. 000 00"},
		"Russia":      {"ул. Примерная, д.5, кв.3а"},
		"Turkey":      {"Örnek Mah. Deneme Sk. No: 5 D: 3"},
		"Israel":      {"ת.ד.12"},
		"Egypt":       {"ص.ب. 123\nشارع المثال ١٢"},
		"India":       {"S. No. 12/3, 2nd Cross"},
		"Vietnam":     {"P.5, Q.3, TP. Ví Dụ"},
		"Japan":       {"〒000-0000 見本県見本市1-2-3"},
		"anywhere":    {"Km 12.5", "1.2.3", "A sign: here", "3 @ the corner"},
	} {
		for _, address := range all {
			if sender.HoldsLink(address) {
				t.Errorf("LCH-R17 an address in %s is taken for a link: %q", country, address)
			}
		}
	}
}

// TestANumberBehindAColonIsNoLink: "No:5" is how a house is written in Turkey, and no program opens anything with it.
func TestANumberBehindAColonIsNoLink(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	for _, address := range []string{"Örnek Mah. Deneme Sk. No:5 D:3", "Örnek Cad. No:12/A Kat:2 Daire:3", "Apt:4B", "Postbus:12"} {
		if sender.HoldsLink(address) {
			t.Errorf("LCH-R17 an address is taken for a link: %q", address)
		}
	}
}

// TestWhatLooksLikeALinkIsNoneOnceItIsSetApart: some honest words can't be told from a web address without a list of
// endings, and a few are one (".box", ".so", ".no", ".tv"). They are refused, and taken once whoever types them does what
// the page says: a space after the dot or the colon.
func TestWhatLooksLikeALinkIsNoneOnceItIsSetApart(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	for _, address := range []string{"P.O.Box 12", "C.so Esempio 1", "P.zza Esempio 1", "V.le Esempio 1", "H.No.12-3", "Eksempelvej 1, 2.tv", "Straße des 17.Juni 1", "ul.Przykładowa 5",
		"г.Пример, ул.Примерная", "ถ.ตัวอย่าง", "TP.HCM", "Hs.Nr.5", "Bldg.B2", "Attn:Jane Doe", "c/o:J.R. Doe"} {
		if !sender.HoldsLink(address) {
			t.Errorf("LCH-R17 %q is taken, and an email program may make a link of it", address)
		}
		if apart := strings.TrimSpace(strings.NewReplacer(".", ". ", ":", ": ").Replace(address)); sender.HoldsLink(apart) {
			t.Errorf("LCH-R17 %q is refused still, though it has the spaces that the page asks for", apart)
		}
	}
}

// TestALinkInAnAddressIsFound, however it is written, also beside words that are cut short.
func TestALinkInAnAddressIsFound(t *testing.T) { // LCH-R17, T72
	t.Parallel()
	links := []string{
		"boxworks.example", "BOXWORKS.EXAMPLE", "Boxworks.Example", "x.y.example", "s.p.a.example", "boxworks.a.example", "a.co", "1.fm", "2001.example", "boxworks.7up.example",
		"boxworks.example.", "(boxworks.example)", "\"boxworks.example\"", "boxworks.example:8080", "a.b.example/c", "bit.example/x", "box-works.example",
		"boxworks.xn--p1ai", "boxworks.भारत", "例え.中国", "例え。テスト", "葛\U000E0100飾.example", "葛飾.葛\U000E0100飾", "boxworks.ไทย", "مثال.امارات", "пример.рф",
		"boxworks．ｅｘａｍｐｌｅ", "boxworks․example", "boxworks﹒example", "boxworks.𝐞𝐱𝐚𝐦𝐩𝐥𝐞", "boxworks.\u00adexample", "boxworks.e\u200bxample", "boxworks.e\u0301xample",
		"192.0.2.1", "Str.192.0.2.1", "http://a", "HTTPS://boxworks", "//boxworks", "www.b", "mailto:jane", "javascript:x", "file:x",
		"jane@boxworks", "jane＠boxworks", "j.r@b", "tel:+10005550100",
	}
	for _, link := range links {
		for _, around := range []string{"%", "Example S.p.A.\nMusterstr.5, %\n00000 Exampletown", "P.O. Box 12 (%)"} {
			if address := strings.ReplaceAll(around, "%", link); !sender.HoldsLink(address) {
				t.Errorf("LCH-R17 a link is not found: %q", address)
			}
		}
	}
}

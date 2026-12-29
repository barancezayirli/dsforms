package main

import (
	"encoding/csv"
	"encoding/json"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// What a stranger types, and what an owner has as a name, all the way of a message on an install (T46).

const hostileFile = `=1+1"><img src=x onerror=zz()>; filename=zz.exe;'.pdf`

// hostile is a message that tries it in each of its fields and in their names. What starts with a sign of a
// formula stands in fields of its own, as it does only at the start of a cell.
var hostile = url.Values{
	"name":  {"Elif <script>zz()</script>\r\nBcc: thief@evil.example"},
	"email": {"o'hara+{{name}}&zz=1@example.com"},
	"message": {`"><svg onload=zz()> <a href="javascript:zz()">a</a> <https://evil.example/a|here> [here](https://evil.example/b)` +
		"\r\n<!channel> @everyone {{.Secret}} {{position}}"},
	`<img src=x onerror="zz()">`:                    {`</td></table><style>*{display:none}</style>`},
	`=HYPERLINK("https://evil.example/c","zz")`:     {`=HYPERLINK("https://evil.example/d","zz")`},
	"Bcc: thief@evil.example\r\nX-Zz: 1\r\n\r\nzz":  {"\r\nBcc: thief@evil.example\r\n\r\nzz"},
	`{{range .}}zz{{end}} javascript:zz()`:          {"+1+cmd|' /C calc'!A0"},
	"@SUM(1)":                                       {"-1-1"},
	"\u202egnp.zz <b onmouseover=zz()>zz</b>\u2066": {"\u202egnp.zz\u2066"},
}

// isOnlyText fails if anything on a page came of what was typed: an element that does something, an attribute,
// or a link that leads there.
func isOnlyText(t *testing.T, where string, a answer) {
	t.Helper()
	for _, el := range a.elements {
		runs := slices.Contains([]string{"script", "style"}, el.name) && (strings.Contains(el.text, "zz()") || strings.Contains(el.text, "display:none}"))
		if runs || el.name == "img" && el.attr("src") == "x" {
			t.Errorf("ACT-AC50 %s has what was typed as a <%s>: %+v", where, el.name, el.attrs)
		}
		for _, one := range el.attrs {
			value := strings.ToLower(strings.TrimSpace(one.value))
			leads := slices.Contains([]string{"href", "src", "action", "formaction"}, one.name) && (strings.HasPrefix(value, "javascript:") || strings.Contains(value, "//evil.example"))
			if leads || strings.HasPrefix(one.name, "on") && strings.Contains(value, "zz") {
				t.Errorf("ACT-AC50 %s has what was typed as %s=%q of a <%s>", where, one.name, one.value, el.name)
			}
		}
	}
	for head, all := range a.header {
		if strings.Contains(head, "Zz") || head == "Bcc" || strings.ContainsAny(strings.Join(all, ""), "\r\n") {
			t.Errorf("ACT-AC50 %s has the head %s: %q", where, head, all)
		}
	}
}

// inOneLine is a text as a browser shows it, with one blank for any number of them.
func inOneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// TestWhateverIsTypedStaysTextAllTheWay: with it as the names of the form, of its waitlist and of its file too.
func TestWhateverIsTypedStaysTextAllTheWay(t *testing.T) { // ACT-AC50
	t.Parallel()
	o, c := wholeWay(t, true, priceList)
	const form, list = `Quote <script>zz()</script> {{.Secret}}`, `=1+1 <img src=x onerror=zz()>`
	c.sql("UPDATE forms SET spam_threshold = 1000, name = '" + form + "'") // or it is held for its links
	c.sql("UPDATE waitlists SET name = '" + list + "'")
	isSaved(t, "a file with a hostile name", c.v.uploadsWhole(itsFreebie, hostileFile, priceList))
	who := hostile.Get("email")
	v, page := fillsInThere(t, c.r, 1, "f1", hostile)
	id := value(t, c.s.DB(), "SELECT id FROM submissions")
	c.tries(id)
	o.has("ACT-AC50", who, theWholeWay...)
	saysTheWay(t, "ACT-AC50", c.opens(id), nil)

	// Behind the sign-in.
	pages := map[string]answer{}
	for _, path := range everyPage(c, id) {
		pages[path] = plainly(must(t, c.v.get(path), http.StatusOK))
		isOnlyText(t, path, pages[path])
	}
	shows := func(path string, typed ...string) {
		t.Helper()
		for _, one := range typed {
			if !strings.Contains(inOneLine(pages[path].words), inOneLine(one)) {
				t.Errorf("ACT-AC50 %s does not show %q as it was typed", path, one)
			}
		}
	}
	all := []string{form}
	for field, values := range hostile {
		if !strings.Contains(field, "\u202e") { // which way it is read is for its own tests
			all = append(append(all, field), values...)
		}
	}
	shows("/admin/forms/f1/submissions/"+id, all...)
	shows("/admin/forms/f1", form)
	shows("/admin/forms/f1/freebie", form, hostileFile)
	shows("/admin/forms/f1/freebie/email", hostileFile)
	shows("/admin/forms/f1/freebie/recipients", who)
	shows("/admin/waitlists/w1", list, who, hostile.Get("name"))

	// What the visitor sees.
	page = must(t, v.get(page.path), http.StatusOK)
	pages[page.path] = page
	isOnlyText(t, "the visitor's page", page)
	shows(page.path, hostileFile, alsoSent+who)
	download := v.get(page.path + "/file")
	isDownload(t, "ACT-AC50", download, hostileFile, priceList)
	isOnlyText(t, "the download", answer{header: download.header})

	// The emails: to one person each, with no head and no link of a stranger's.
	mine := map[string]bool{}
	for _, m := range o.box.Got() {
		e := m.Open(t)
		if len(m.To) != 1 || m.To[0] != theOwner && m.To[0] != who {
			t.Errorf("ACT-AC50 an email goes to %q", m.To)
		}
		for head := range e.Header {
			if head == "Bcc" || head == "Cc" || strings.HasPrefix(head, "X-Zz") {
				t.Errorf("ACT-AC50 the email %q has the head %s: %q", e.Subject, head, e.Header[head])
			}
		}
		var ours []string
		for _, to := range e.Page.Links() {
			if strings.HasPrefix(to, site+"/") || to == "https://formward.dev" || strings.HasPrefix(to, "mailto:") && !strings.Contains(to, "evil.example") {
				ours = append(ours, to)
			}
		}
		e.LoadsNothing(t, ours...)
		mine[m.To[0]] = true
	}
	if !mine[theOwner] || !mine[who] {
		t.Errorf("ACT-AC50 there are emails to %v, want the owner and the visitor", slices.Collect(maps.Keys(mine)))
	}
	e := gotBy(t, o.box, "ACT-AC50", theOwner, 1)[0]
	e.Says(t, `<img src=x onerror="zz()">`)
	e.Says(t, `{{.Secret}} {{position}}`)
	e.Says(t, `<https://evil.example/a|here>`)

	// The chats, the webhook and Twenty.
	got := o.reached(who)
	for way, says := range map[string]string{"slack": "<!channel>", "discord": "[here](https://evil.example/b)"} {
		var body any
		if err := json.Unmarshal([]byte(o.came[way][0]), &body); err != nil {
			t.Errorf("ACT-AC50 what %s got is no JSON: %v", way, err)
		}
		written, err := json.Marshal(body) // with \u003c for a "<" that was sent as it is
		if err != nil {
			t.Fatal(err)
		}
		in, err := json.Marshal(says)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(written), strings.Trim(string(in), `"`)) {
			t.Errorf("ACT-AC50 %s reads %q in what was typed: %s", way, says, written)
		}
	}
	if !json.Valid([]byte(o.came["webhook"][0])) {
		t.Errorf("ACT-AC50 what the webhook got is no JSON: %q", o.came["webhook"])
	}
	if len(got["twenty"]) == 1 && inOneLine(got["twenty"][0]) != inOneLine(hostile.Get("message")) {
		t.Errorf("ACT-AC50 the note is %q, want what was typed", got["twenty"][0])
	}
	if people := c.people(); len(people) != 1 || !strings.Contains(people[0], who) {
		t.Errorf("ACT-AC50 in Twenty there are %q", people)
	}

	// The files.
	for _, path := range []string{"/admin/forms/f1/export", "/admin/waitlists/w1/export"} {
		a := must(t, c.v.get(path), http.StatusOK)
		isOnlyText(t, path, answer{header: a.header})
		rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(a.body, "\ufeff"))).ReadAll()
		if err != nil || len(rows) != 2 {
			t.Fatalf("ACT-AC50 %s has %d rows, want the head and one: %v", path, len(rows), err)
		}
		for _, cell := range slices.Concat(rows...) {
			if strings.HasPrefix(strings.TrimSpace(cell), "=") || cell != "" && strings.Contains("+-@\t\r", cell[:1]) {
				t.Errorf("ACT-AC50 %s has a formula: %q", path, cell)
			}
		}
	}
}

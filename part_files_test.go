package main

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

func TestAChosenFileIsNamedAndNotKept(t *testing.T) { // GRD-AC51, GRD-D26, T17-3
	t.Parallel()
	in := newInstall(t)
	where := "GRD-D26 a message with a file"
	const kept, note = "zz-content", "cv.pdf (file not kept)"
	kind, body := inParts(text("name", "Ada"), text("email", "ada@example.org"), chosen("cv", "cv.pdf", "%PDF "+kept), text("message", "hello"))
	if a := newVisitor(t, in.r).sends("/f/f2", chrome, kind, body); a.status != http.StatusFound || a.to != "/f/f2/thanks" {
		t.Fatalf("%s: %d, to %q, %q; want it taken", where, a.status, a.to, a.words)
	}
	left, _ := lastOf(t, in.s, "/f/f2")
	if want := map[string]string{"name": "Ada", "email": "ada@example.org", "cv": note, "message": "hello"}; !maps.Equal(left.fields, want) || left.held || left.score != 0 {
		t.Errorf("%s: stored is %+v, want %q", where, left, want)
	}
	id := in.messages()[0]
	shown := map[string]string{}
	page := must(t, in.owner.get("/admin/forms/f2/submissions/"+id), 200)
	shown["its page"] = mainOf(page).words
	mails, passed := in.deliveries(1, 1)
	shown["the email"], shown["the styled email"] = mails[0].Text, mails[0].Page.Text()
	shown["the chat service"] = passed[0].Data["cv"]
	shown["the export"] = in.export("f2")[0]["cv"]
	shown["what an agent sees"] = in.agentSees(id)
	for what, words := range shown {
		if !strings.Contains(words, note) {
			t.Errorf("%s: %s does not say %q: %.600q", where, what, note, words)
		}
		if strings.Contains(words, kept) {
			t.Errorf("%s: %s has what is in the file: %.600q", where, what, words)
		}
	}
	if strings.Contains(mails[0].Raw, kept) || strings.Contains(page.body, kept) {
		t.Errorf("%s: what is in the file is in the email or on the page", where)
	}

	kind, body = inParts(chosen("cv", "cv.pdf", "%PDF"), text("email", "ada@example.org"))
	if a := newVisitor(t, in.r).sends("/w/w1", chrome, kind, body); a.status != http.StatusFound || a.to != "/success?position=1" {
		t.Errorf("GRD-D26 a sign-up with a file: %d, to %q, %q", a.status, a.to, a.words)
	}
	if left, _ := lastOf(t, in.s, "/w/w1"); left.email != "ada@example.org" || !maps.Equal(left.fields, map[string]string{"cv": note}) {
		t.Errorf("GRD-D26 a sign-up with a file: stored is %+v", left)
	}
	if a := must(t, in.owner.get("/admin/waitlists/w1/export"), 200); !strings.Contains(a.body, note) {
		t.Errorf("GRD-D26 the export of a waitlist does not say %q: %q", note, a.body)
	}
}

// TestAFieldForAFile: what each combination of files and texts becomes.
func TestAFieldForAFile(t *testing.T) { // GRD-D25, GRD-AC51, T17-3, T17-7
	t.Parallel()
	in := newInstall(t)
	type fields = map[string]string
	const (
		address = "Check the email address"
		needed  = "An email address is needed"
		nothing = "Nothing could be read"
	)
	email, hello, none := text("email", "ada@example.org"), text("message", "hello"), chosen("cv", "", "")
	cv := chosen("cv", "cv.pdf", "%PDF")
	for _, tt := range []struct {
		what, path string
		sent       []entry
		to         string // or the title of the page
		left       fields // nil when nothing is stored
	}{
		{"only a file", "/f/f2", []entry{cv}, "/f/f2/thanks", fields{"cv": "cv.pdf (file not kept)"}},
		{"a file with nothing in it", "/f/f2", []entry{chosen("cv", "cv.pdf", "")}, "/f/f2/thanks", fields{"cv": "cv.pdf (file not kept)"}},
		{"nothing chosen", "/f/f2", []entry{hello, none}, "/f/f2/thanks", fields{"message": "hello"}},
		{"nothing chosen, and nothing else", "/f/f2", []entry{none, chosen("photo", "", "")}, nothing, nil},
		{"several files of one field", "/f/f2", []entry{cv, chosen("cv", "second.pdf", "%PDF")}, "/f/f2/thanks", fields{"cv": "cv.pdf (file not kept), second.pdf (file not kept)"}},
		{"the same file twice, and none", "/f/f2", []entry{cv, none, cv}, "/f/f2/thanks", fields{"cv": "cv.pdf (file not kept)"}},
		{"nothing chosen, and a text of the same name", "/f/f2", []entry{none, text("cv", "I have none")}, "/f/f2/thanks", fields{"cv": "I have none"}},
		{"a text, and a file of the same name", "/f/f2", []entry{text("cv", "see the file"), cv}, "/f/f2/thanks", fields{"cv": "see the file, cv.pdf (file not kept)"}},
		{"a file, and a text of the same name", "/f/f2", []entry{cv, text("cv", "see the file")}, "/f/f2/thanks", fields{"cv": "cv.pdf (file not kept), see the file"}},
		{"an empty text, and a file of the same name", "/f/f2", []entry{text("cv", ""), cv}, "/f/f2/thanks", fields{"cv": "cv.pdf (file not kept)"}},
		{"a file without a field's name", "/f/f2", []entry{hello, chosen("", "cv.pdf", "%PDF")}, "/f/f2/thanks", fields{"message": "hello", "": "cv.pdf (file not kept)"}},
		{"text that looks like a file", "/f/f2", []entry{text("cv", "paper.pdf (file not kept)")}, "/f/f2/thanks", fields{"cv": "paper.pdf (file not kept)"}},

		// The words in brackets after an address are a comment (RFC 5322, 3.2.2), so a
		// reader of addresses takes this one.
		{"a file in the place of the address", "/f/f2", []entry{chosen("email", "cv.pdf", "%PDF"), hello}, address, nil},
		{"one named like an address", "/f/f2", []entry{chosen("email", "ada@example.org", "%PDF"), hello}, address, nil},
		{"one named like an address with a name", "/f/f2", []entry{chosen("Email", "Ada <ada@example.org>", "%PDF"), hello}, address, nil},
		{"a file and then an address", "/f/f2", []entry{chosen("email", "eve@example.org", "%PDF"), email}, address, nil},
		{"an address and then a file", "/f/f2", []entry{email, chosen("email", "eve@example.org", "%PDF")}, address, nil},
		{"an address and then a file named like it", "/f/f2", []entry{email, chosen("email", "ada@example.org", "%PDF")}, address, nil},
		{"no address and then a file named like one", "/f/f2", []entry{text("email", ""), chosen("email", "eve@example.org", "%PDF"), hello}, address, nil},
		{"an address and then no file", "/f/f2", []entry{email, chosen("email", "", "")}, "/f/f2/thanks", fields{"email": "ada@example.org"}},
		{"no file in the place of the address", "/f/f2", []entry{chosen("email", "", ""), hello}, "/f/f2/thanks", fields{"message": "hello"}},
		{"a sign-up with a file in the place of the address", "/w/w2", []entry{chosen("email", "cv.pdf", "%PDF"), text("name", "Ada")}, address, nil},
		{"a sign-up with one named like an address", "/w/w2", []entry{chosen("email", "ada@example.org", "%PDF")}, address, nil},
		{"a sign-up with an address and then a file named like it", "/w/w2", []entry{email, chosen("email", "ada@example.org", "%PDF")}, address, nil},
		{"a sign-up with no address and then a file named like one", "/w/w2", []entry{text("email", ""), chosen("email", "ada@example.org", "%PDF")}, address, nil},
		{"a sign-up with no file in the place of the address", "/w/w2", []entry{chosen("email", "", ""), text("name", "Ada")}, needed, nil},
		{"a sign-up with nothing chosen", "/w/w2", []entry{chosen("email", "", "")}, nothing, nil},

		// What is for us alone.
		{"a file as the page to go to", "/f/f3", []entry{hello, chosen("_redirect", "other", "x")}, "https://shop.example/thanks", fields{"message": "hello"}},
		{"a file as the hidden field", "/f/f2", []entry{hello, chosen("_honeypot", "x", "x")}, "/f/f2/thanks", nil},
		{"nothing, and then a file as the hidden field", "/f/f2", []entry{text("_honeypot", ""), hello, chosen("_honeypot", "x", "x")}, "/f/f2/thanks", nil},
		{"no file as the hidden field", "/f/f2", []entry{hello, chosen("_honeypot", "", "")}, "/f/f2/thanks", fields{"message": "hello"}},
		{"only a file that is for us", "/f/f2", []entry{chosen("_subject", "x", "x")}, nothing, nil},
	} {
		for how, put := range map[string]func(...entry) (string, string){"by a browser": inParts, "by a program": byAProgram} {
			where := fmt.Sprintf("GRD-AC51 %s, %s", tt.what, how)
			_, had := lastOf(t, in.s, tt.path)
			kind, body := put(tt.sent...)
			a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8:%x::%x", len(how), len(where)*1000+had), tt.path, chrome, kind, strings.NewReader(body))
			left, has := lastOf(t, in.s, tt.path)
			if strings.Contains(tt.to, "/") && (a.status != http.StatusFound || a.to != tt.to) ||
				!strings.Contains(tt.to, "/") && (a.status != http.StatusBadRequest || !strings.Contains(a.words, tt.to)) {
				t.Errorf("%s: %d, to %q, %q; want %q", where, a.status, a.to, a.words, tt.to)
			}
			switch {
			case tt.left == nil && has != had:
				t.Errorf("%s: it is stored: %+v", where, left)
			case tt.left != nil && (has != had+1 || !maps.Equal(left.fields, tt.left) || left.held || left.score != 0):
				t.Errorf("%s: %d more are stored, the last %+v, want one: %q", where, has-had, left, tt.left)
			}
		}
	}
}

// TestAFilesNameIsTextLikeAnyOther: of a name only what stands after the last folder is
// shown, as what it is.
func TestAFilesNameIsTextLikeAnyOther(t *testing.T) { // GRD-AC51, T17-3
	t.Parallel()
	in := newInstall(t)
	const notKept = " (file not kept)"
	long := strings.Repeat("long ", 500) + "name.pdf"
	n := 0
	for sent, want := range map[string]string{ // as it stands in the header
		`filename="cv.pdf"`:                        "cv.pdf",
		`filename=cv.pdf`:                          "cv.pdf",
		`filename="C:\fakepath\cv.pdf"`:            "cv.pdf",
		`filename="C:\new\test\report.pdf"`:        "report.pdf",
		`filename="\\\\server\\share\\report.pdf"`: "report.pdf",
		`filename="/home/ada/cv.pdf"`:              "cv.pdf",
		`filename="../../../etc/passwd"`:           "passwd",
		`filename="C:\a/b\c.txt"`:                  "c.txt",
		`filename=".htaccess"`:                     ".htaccess",
		`filename="Größe 你好 👩‍👩‍👧.pdf"`:            "Größe 你好 👩‍👩‍👧.pdf",
		`filename="my %22last%22 cv.pdf"`:          `my "last" cv.pdf`,
		`filename="my \"last\" cv.pdf"`:            `my "last" cv.pdf`,
		`filename="100% %41 %2F.pdf"`:              "100% %41 %2F.pdf",
		`filename="a; b=c & d.pdf"`:                "a; b=c & d.pdf",
		`filename="<img src=x onerror=alert(1)>"`:  "<img src=x onerror=alert(1)>",
		`filename="{{.}} =1+1.csv"`:                "{{.}} =1+1.csv",
		"filename=\"invoice\u202efdp.exe\"":        "invoice\u202efdp.exe",
		`filename*=UTF-8''na%C3%AFve.pdf`:          "naïve.pdf",
		`filename="blob"`:                          "blob",
		`filename="cv.pdf (file not kept)"`:        "cv.pdf (file not kept)",
		`filename="` + long + `"`:                  long,
	} {
		n++
		where := fmt.Sprintf("GRD-AC51 a file with %.60s", sent)
		_, body := inParts(chosen("cv", "zz-here", "%PDF zz-content"))
		body = strings.Replace(body, `filename="zz-here"`, sent, 1)
		a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8::%x", n), "/f/f2", chrome, inPartsType, strings.NewReader(body))
		left, has := lastOf(t, in.s, "/f/f2")
		if a.status != http.StatusFound || has != n || !maps.Equal(left.fields, map[string]string{"cv": want + notKept}) {
			t.Fatalf("%s: %d %q, stored is %.200q, want %.200q", where, a.status, a.words, fmt.Sprint(left.fields), want+notKept)
		}
		ids := in.messages()
		page := must(t, in.owner.get("/admin/forms/f2/submissions/"+ids[len(ids)-1]), 200)
		if want != "invoice\u202efdp.exe" && !strings.Contains(strings.Join(strings.Fields(page.words), " "), want+notKept) {
			t.Errorf("%s: its page does not say %.200q", where, want)
		}
		for _, el := range page.elements {
			if el.name == "img" || el.attr("onerror") != "" {
				t.Errorf("%s: the name became a part of the page: <%s>", where, el.name)
			}
		}
	}
	for _, line := range in.export("f2") {
		if strings.HasPrefix(line["cv"], "=") {
			t.Errorf("GRD-AC51 the export has a formula: %q", line["cv"])
		}
	}

	// A header that makes no sense: what is in the file is not taken for text, whatever
	// the answer is.
	for _, sent := range []string{`filename="a.pdf"; filename="b.pdf"`, `filename=`, `filename=""`, `filename="a.pdf`, `filename="/"`, `filename="C:\"`, `filename="a/"`, `filename=" "`, `filename*=UTF-9''a.pdf`, `filename*0="a"; filename*1=".pdf"`, "filename=\"\x00\"", "FILENAME=\"a.pdf\""} {
		for _, p := range []string{"/f/f2", "/w/w1"} {
			n++
			_, body := inParts(text("email", fmt.Sprintf("p%d@example.org", n)), chosen("cv", "zz-here", "%PDF zz-content"))
			body = strings.Replace(body, `filename="zz-here"`, sent, 1)
			a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8::%x", n), p, chrome, inPartsType, strings.NewReader(body))
			if a.status != http.StatusFound && a.status != http.StatusBadRequest {
				t.Errorf("GRD-AC51 a file with %s, to %s: %d", sent, p, a.status)
			}
			if left, _ := lastOf(t, in.s, p); strings.Contains(fmt.Sprint(left.fields), "zz-content") {
				t.Errorf("GRD-AC51 a file with %s, to %s: what is in it is stored: %q", sent, p, left.fields)
			}
		}
	}
}

// TestAFileMakesNoMessageLookLikeSpam: a camera's names are no words, and two of them
// were enough. All that is typed is judged as always.
func TestAFileMakesNoMessageLookLikeSpam(t *testing.T) { // GRD-AC51, T17-3
	t.Parallel()
	in := newInstall(t)
	if err := in.s.CreateForm(store.Form{ID: "f4", Name: "Strict", SpamThreshold: screen.MinThreshold}); err != nil {
		t.Fatal(err)
	}
	hello := text("message", "Hello, the photos are here.")
	photos := []entry{chosen("photo1", "IMG_4711.JPG", "x"), chosen("photo2", "IMG_4712.JPG", "x"), chosen("photo3", "DSC_0042.JPG", "x")}
	scans := []entry{chosen("a", "XKQWRTPL-2291.pdf", "x"), chosen("b", "aGVsbG8gV29ybGQ.png", "x"), chosen("name", "bcdfghjk.pdf", "x"), chosen("c", "WhatsApp Image 2026-12-22 at 10.14.03.jpeg", "x"), chosen("d", "mtlg_dwg_rvt.dwg", "x")}
	odd := text("message", "XKQWRTPL")
	ofOne := func(field string, files ...entry) (out []entry) { // as from a field that takes several
		for _, f := range files {
			f.name = field
			out = append(out, f)
		}
		return out
	}
	for i, tt := range []struct {
		what  string
		sent  []entry
		score int
		held  bool // by a form with the usual limit
	}{
		{"photos", append([]entry{hello}, photos...), 0, false},
		{"only photos", photos, 0, false},
		{"scans", append([]entry{hello}, scans...), 0, false},
		{"photos in one field", append([]entry{hello}, ofOne("photos", photos...)...), 0, false},
		{"scans in one field", append([]entry{hello}, ofOne("scans", scans...)...), 0, false},
		{"photos and odd words in one field", append(ofOne("photos", photos...), text("photos", "XKQWRTPL")), 3, false},
		{"odd words and photos in one field", append([]entry{text("photos", "XKQWRTPL")}, ofOne("photos", photos...)...), 3, false},
		{"photos and a link in code in one field", append(ofOne("photos", photos...), text("photos", `<a href="http://example.org/offer">look</a>`)), 6, true},
		{"photos and odd words", append([]entry{odd}, photos...), 3, false},
		{"a photo and a link in code", append([]entry{text("message", `<a href="http://example.org/offer">look</a>`)}, photos...), 6, true},
		{"a photo from somebody blocked", append([]entry{text("email", "blocked@example.org")}, photos...), 6, true},
		{"odd words that say they are a file", []entry{text("photo", "XKQWRTPL.JPG (file not kept)")}, 3, false},
	} {
		for _, form := range []string{"f2", "f4"} {
			held := tt.held || form == "f4" && tt.score > 0
			score := tt.score
			if form == "f4" && strings.Contains(tt.what, "blocked") {
				score = screen.MinThreshold // a rule counts as much as the limit
			}
			kind, body := inParts(tt.sent...)
			a := newVisitor(t, in.r).sendsFrom(fmt.Sprintf("2001:db8::%x", i+1), "/f/"+form, chrome, kind, strings.NewReader(body))
			if left, _ := lastOf(t, in.s, "/f/"+form); a.status != http.StatusFound || left.held != held || left.score != score {
				t.Errorf("GRD-AC51 %s, to the form %s: %d, held %v with a score of %d, want %v with %d: %q", tt.what, form, a.status, left.held, left.score, held, score, left.fields)
			}
		}
	}
}

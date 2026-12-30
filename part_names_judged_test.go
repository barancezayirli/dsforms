package main

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// way is one way to send a form.
type way struct {
	how string
	put func(...entry) (kind, body string)
}

// inPartsWays are the ways that a file can be sent, and allWays the ones for text.
var (
	inPartsWays = []way{{"in parts", inParts}, {"in parts, by a program", byAProgram}}
	allWays     = append([]way{{"as always", asAlways}}, inPartsWays...)
)

// judged sends a message and fails unless it is stored with this score, held or not. It
// returns what the filter noted of one that is held, and whether it went as it should.
func (in *anInstall) judged(where string, w way, ip, form string, score int, held bool, sent ...entry) ([]store.SpamSignal, bool) {
	in.t.Helper()
	kind, body := w.put(sent...)
	_, had := lastOf(in.t, in.s, "/f/"+form)
	a := newVisitor(in.t, in.r).sendsFrom(ip, "/f/"+form, chrome, kind, strings.NewReader(body))
	left, has := lastOf(in.t, in.s, "/f/"+form)
	if a.status != http.StatusFound || has != had+1 || left.score != score || left.held != held {
		in.t.Errorf("%s: %d, %d more are stored, the last held %v with a score of %d, want %v with %d: %q", where, a.status, has-had, left.held, left.score, held, score, left.fields)
		return nil, false
	}
	ids := in.messages()
	why, err := in.s.SubmissionSignals(ids[len(ids)-1])
	if err != nil {
		in.t.Fatal(err)
	}
	return why, true
}

// TestAnAdvertInAFilesNameIsJudgedAsTyped: the filter reads a file's name as it reads
// the same words in a text field, but for the check of letters that are no word. What is
// a file is known from how it was sent, never from the words behind the name.
func TestAnAdvertInAFilesNameIsJudgedAsTyped(t *testing.T) { // GRD-AC51, GRD-AC50, T17-3
	t.Parallel()
	in := newInstall(t)
	if err := in.s.CreateForm(store.Form{ID: "f5", Name: "Lower", SpamThreshold: 5}); err != nil {
		t.Fatal(err)
	}
	const notKept, letters = " (file not kept)", "xkqzvtr.jpg (file not kept)"
	hello := text("message", "Hello, here it is.")
	n := 0
	judged := func(what string, w way, form string, score int, held bool, check screen.Check, sent ...entry) {
		t.Helper()
		n++
		where := fmt.Sprintf("GRD-AC51 %s, sent %s, to the form %s", what, w.how, form)
		why, ok := in.judged(where, w, fmt.Sprintf("2001:db8::%x", n), form, score, held, sent...)
		if ok && held && !slices.ContainsFunc(why, func(s store.SpamSignal) bool { return s.Check == check && s.Field == "cv" }) {
			t.Errorf("%s: it is held for %+v, want %s in the field cv", where, why, check)
		}
	}

	for _, tt := range []struct {
		what, form, file string
		score            int
		held             bool
		check            screen.Check
		typedToo         int // what the check of letters adds when it is typed
	}{
		{"a link in code", "f2", `<a href="www.example.org">.jpg`, 6, true, screen.CheckMarkup, 0},
		{"a link in the code of a forum", "f2", "[url=example.org]offer.pdf", 6, true, screen.CheckMarkup, 0},
		{"two words of the filter", "f2", "casino viagra.pdf", 10, true, screen.CheckKeyword, 0},
		{"one word of it", "f2", "casino.pdf", 5, false, "", 0},
		{"a word the owner blocks and one of the filter", "f2", "Zeppelin casino.pdf", 10, true, screen.CheckKeyword, 0},
		{"a word the owner blocks", "f5", "ZEPPELIN.pdf", 5, true, screen.CheckKeyword, 0},
		{"two links", "f2", "www.example.org www.example.com.pdf", 2, false, "", 0},
		{"an advert and letters that are no word", "f2", "XKQWRTPL casino viagra.pdf", 10, true, screen.CheckKeyword, 3},
	} {
		for _, w := range inPartsWays {
			judged(tt.what+" as a file's name", w, tt.form, tt.score, tt.held, tt.check, hello, chosen("cv", tt.file, "x"))
		}
		for _, w := range allWays {
			judged(tt.what+" as typed", w, tt.form, tt.score+tt.typedToo, tt.held, tt.check, hello, text("cv", tt.file+notKept))
		}
	}

	for _, w := range allWays {
		judged("letters typed as if they were a file", w, "f2", 3, false, "", hello, text("cv", letters))
	}
	for _, w := range inPartsWays {
		file := chosen("cv", "xkqzvtr.jpg", "x")
		judged("letters as a file's name", w, "f2", 0, false, "", hello, file)
		judged("letters typed so, beside a file", w, "f2", 3, false, "", text("photo", letters), file)
		judged("letters typed so, and a file of the same field", w, "f2", 3, false, "", text("cv", letters), file)
		judged("a file, and letters typed so in the same field", w, "f2", 3, false, "", file, text("cv", letters))
		judged("a file, and then an advert as another file's name", w, "f2", 10, true, screen.CheckKeyword, hello, file, chosen("cv", "casino viagra.pdf", "x"))
		judged("letters typed so, and nothing chosen in the same field", w, "f2", 3, false, "", chosen("cv", "", ""), text("cv", letters))
	}
}

// TestTheFilterNeverSeesTheWordsBehindAFilesName: an owner may block "file" or "kept".
// Who types those words is judged by them, and so is a file with them in its own name.
func TestTheFilterNeverSeesTheWordsBehindAFilesName(t *testing.T) { // GRD-AC51, GRD-D26, T17-3
	t.Parallel()
	in := newInstall(t)
	// Each counts 5, and a form holds from 6 on. The last one begins in a name.
	for _, word := range []string{"file", "kept", "invoice", "png (file"} {
		must(t, in.owner.post("/admin/rules", url.Values{"kind": {"block"}, "type": {"keyword"}, "value": {word}}), http.StatusSeeOther)
	}
	hello, photo := text("message", "Hello, here it is."), chosen("file", "photo.jpg", "x")
	// noName is a file whose name can't be read as one.
	noName := func(fields ...entry) (kind, body string) {
		kind, body = inParts(fields...)
		return kind, strings.Replace(body, `filename="zz-here"`, `filename="photos/"`, 1)
	}
	for i, tt := range []struct {
		what  string
		ways  []way
		sent  []entry
		score int
		held  bool
		left  map[string]string // beside the message: what everybody sees
	}{
		{"a file", inPartsWays, []entry{hello, photo}, 0, false, map[string]string{"file": "photo.jpg (file not kept)"}},
		{"only a file", inPartsWays, []entry{photo}, 0, false, map[string]string{"file": "photo.jpg (file not kept)"}},
		{"three files", inPartsWays, []entry{hello, photo, chosen("cv", "a.png", "x"), chosen("name", "me.jpg", "x")}, 0, false,
			map[string]string{"file": "photo.jpg (file not kept)", "cv": "a.png (file not kept)", "name": "me.jpg (file not kept)"}},
		{"several files in one field", inPartsWays, []entry{hello, photo, chosen("file", "second.jpg", "x")}, 0, false, map[string]string{"file": "photo.jpg (file not kept), second.jpg (file not kept)"}},
		{"a file without a name", []way{{"in parts", noName}}, []entry{hello, chosen("file", "zz-here", "x")}, 0, false, nil},

		{"a blocked word in the name", inPartsWays, []entry{hello, chosen("cv", "Invoice.pdf", "x")}, 5, false, map[string]string{"cv": "Invoice.pdf (file not kept)"}},
		{"one that is also behind it", inPartsWays, []entry{hello, chosen("cv", "kept.pdf", "x")}, 5, false, map[string]string{"cv": "kept.pdf (file not kept)"}},
		{"two in the name", inPartsWays, []entry{hello, chosen("cv", "invoice file.pdf", "x")}, 10, true, map[string]string{"cv": "invoice file.pdf (file not kept)"}},
		{"all of the words in the name", inPartsWays, []entry{hello, chosen("cv", "photo.jpg (file not kept)", "x")}, 10, true, map[string]string{"cv": "photo.jpg (file not kept) (file not kept)"}},
		{"several files, a blocked word in the first", inPartsWays, []entry{hello, chosen("cv", "invoice.pdf", "x"), chosen("cv", "a.jpg", "x")}, 5, false, map[string]string{"cv": "invoice.pdf (file not kept), a.jpg (file not kept)"}},
		{"several files, a blocked word in the last", inPartsWays, []entry{hello, chosen("cv", "a.jpg", "x"), chosen("cv", "b.jpg", "x"), chosen("cv", "invoice.pdf", "x")}, 5, false, map[string]string{"cv": "a.jpg (file not kept), b.jpg (file not kept), invoice.pdf (file not kept)"}},
		{"a link as a name", inPartsWays, []entry{hello, chosen("name", "invoice www.example.org.pdf", "x")}, 9, true, map[string]string{"name": "invoice www.example.org.pdf (file not kept)"}},
		{"a file named as somebody blocked", inPartsWays, []entry{hello, chosen("cv", "blocked@example.org", "x")}, 6, true, map[string]string{"cv": "blocked@example.org (file not kept)"}},

		{"the words typed", allWays, []entry{hello, text("cv", "photo.jpg (file not kept)")}, 10, true, map[string]string{"cv": "photo.jpg (file not kept)"}},
		{"the words typed after another ending", allWays, []entry{hello, text("cv", "a.png (file not kept)")}, 15, true, map[string]string{"cv": "a.png (file not kept)"}},
		{"the words typed, beside a file", inPartsWays, []entry{photo, text("cv", "photo.jpg (file not kept)")}, 10, true, map[string]string{"file": "photo.jpg (file not kept)", "cv": "photo.jpg (file not kept)"}},
		{"the words typed, and a file of the same field", inPartsWays, []entry{hello, text("cv", "photo.jpg (file not kept)"), chosen("cv", "a.jpg", "x")}, 10, true, map[string]string{"cv": "photo.jpg (file not kept), a.jpg (file not kept)"}},
		{"a file, and the words typed in the same field", inPartsWays, []entry{hello, chosen("cv", "a.jpg", "x"), text("cv", "photo.jpg (file not kept)")}, 10, true, map[string]string{"cv": "a.jpg (file not kept), photo.jpg (file not kept)"}},
		{"nothing chosen, and a word typed in the same field", inPartsWays, []entry{hello, chosen("cv", "", ""), text("cv", "it was not kept")}, 5, false, map[string]string{"cv": "it was not kept"}},
	} {
		for j, w := range tt.ways {
			where := fmt.Sprintf("GRD-AC51 %s, sent %s", tt.what, w.how)
			why, _ := in.judged(where, w, fmt.Sprintf("2001:db8:%x::%x", j+1, i+1), "f2", tt.score, tt.held, tt.sent...)
			left, _ := lastOf(t, in.s, "/f/f2")
			for field, want := range tt.left {
				if left.fields[field] != want {
					t.Errorf("GRD-D26 %s: the field %s is %q, want %q", where, field, left.fields[field], want)
				}
			}
			if strings.Contains(tt.what, "the words typed") {
				continue
			}
			for _, one := range why { // the owner reads these beside the message
				if tt.what != "all of the words in the name" && strings.Contains(one.Match, "not kept") {
					t.Errorf("%s: the filter noted %q in the field %s, which is ours", where, one.Match, one.Field)
				}
			}
		}
	}
	// It is only the filter that does not see them.
	kind, body := inParts(hello, photo)
	must(t, newVisitor(t, in.r).sendsFrom("2001:db8:9::1", "/f/f3", chrome, kind, strings.NewReader(body)), http.StatusFound)
	ids := in.messages()
	id := ids[len(ids)-1]
	for what, words := range map[string]string{
		"its page":           must(t, in.owner.get("/admin/forms/f3/submissions/"+id), 200).words,
		"the export":         fmt.Sprint(in.export("f3")),
		"what an agent sees": in.agentSees(id),
	} {
		if !strings.Contains(words, "photo.jpg (file not kept)") {
			t.Errorf("GRD-D26 %s does not say that the file is not kept: %.400q", what, words)
		}
	}
	for { // the emails and the chat service are the same for every message
		select {
		case sub := <-in.passedOn:
			if sub.ID != id {
				continue
			}
			if sub.Data["file"] != "photo.jpg (file not kept)" {
				t.Errorf("GRD-D26 the chat service is told %q", sub.Data)
			}
			return
		case <-time.After(30 * time.Second):
			t.Fatal("waited 30 seconds for the message to be passed on")
		}
	}
}

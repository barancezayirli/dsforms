package main

import (
	"encoding/csv"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"unicode"
)

// The address of a person on a waitlist is the one that was stored, which is the
// one that gets the emails. What a stranger sends beside it can't take its place.

// spellings are the ways to write a word in large and small letters.
func spellings(word string) []string {
	all := []string{""}
	for _, r := range word {
		var next []string
		for _, start := range all {
			next = append(next, start+string(r), start+string(unicode.ToUpper(r)))
		}
		all = next
	}
	return all
}

func TestAPersonOfAWaitlistIsNamedByTheStoredAddress(t *testing.T) { // GRD-AC27, T13-findings P1
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 0)
	stranger := newVisitor(t, r)
	// Three people: with no name, with a name, and with a name that looks like
	// another address. Each sends a field for every other spelling of "email".
	people := []struct{ address, name string }{
		{"plain@example.com", ""},
		{"named@example.com", "Ada Lind"},
		{"liar@example.com", "boss@elsewhere.example"},
	}
	for _, p := range people {
		sent := url.Values{"email": {p.address}}
		for i, spelled := range spellings("email") {
			if spelled != "email" {
				sent.Set(spelled, fmt.Sprintf("other%d@elsewhere.example", i))
			}
		}
		if p.name != "" {
			sent.Set("name", p.name)
		}
		must(t, stranger.post("/w/w1", sent), 302)
	}
	v := admin(t, r)
	page := must(t, v.get("/admin/waitlists/w1"), 200)
	_, rows := listRows(page, personLink)
	if len(rows) != len(people) {
		t.Fatalf("%d people are listed, want %d", len(rows), len(people))
	}
	for id, row := range rows {
		var address string
		if err := s.DB().QueryRow("SELECT email FROM waitlist_entries WHERE id = ?", id).Scan(&address); err != nil {
			t.Fatal(err)
		}
		name := ""
		for _, p := range people {
			if p.address == address {
				name = p.name
			}
		}
		title, asks := questionBefore(page, removes(page, id))
		button := strings.Join(buttonsOf(row), " ")
		for what, says := range map[string]string{"the row": row.words, "the button": button, "the title of the question": title, "the question": asks} {
			if !strings.Contains(says, address) {
				t.Errorf("%s of %s does not have the stored address: %q", what, address, says)
			}
			if strings.Contains(says, "other") {
				t.Errorf("%s of %s has an address from a field that was sent: %q", what, address, says)
			}
		}
		if name != "" && !strings.Contains(row.words, name) {
			t.Errorf("the row of %s does not show the name %q: %q", address, name, row.words)
		}
	}

	file, err := csv.NewReader(strings.NewReader(must(t, v.get("/admin/waitlists/w1/export"), 200).body)).ReadAll()
	if err != nil || len(file) != len(people)+1 || file[0][1] != "email" {
		t.Fatalf("the download is %q (%v)", file, err)
	}
	for _, line := range file[1:] {
		if !strings.HasSuffix(line[1], "@example.com") {
			t.Errorf("the download's address is %q, want the stored one", line[1])
		}
	}
}

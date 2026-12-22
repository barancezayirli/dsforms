package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/screen/internal/score"
)

func TestEverySourceIsNamedWithItsChecksum(t *testing.T) {
	t.Parallel()
	all, err := languages(sourceList)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 49 {
		t.Fatalf("%d languages, want 49", len(all))
	}
	sentences := 0
	for _, l := range all {
		files := []source{l.declaration}
		if l.sentences.url != "" {
			files = append(files, l.sentences)
			sentences++
		}
		for _, s := range files {
			if len(s.sum) != 2*sha256.Size {
				t.Errorf("%s: %q is no SHA-256", s.url, s.sum)
			}
		}
	}
	if sentences != 44 {
		t.Errorf("%d languages have a file of Common Voice, want 44", sentences)
	}
	if _, err := languages("en abc eng"); err == nil {
		t.Error("a line with a checksum missing is accepted")
	}
}

func TestFetchGivesOnlyTheFileOfTheChecksum(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/text" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte("a text"))
	}))
	defer srv.Close()

	sum := sha256.Sum256([]byte("a text"))
	good := hex.EncodeToString(sum[:])
	if body, err := fetch(srv.Client(), source{srv.URL + "/text", good}); err != nil || string(body) != "a text" {
		t.Errorf("fetch = %q, %v", body, err)
	}
	if _, err := fetch(srv.Client(), source{srv.URL + "/text", strings.Repeat("0", 64)}); err == nil {
		t.Error("a file with another checksum is accepted")
	}
	// The checksum of what a missing file is answered with, so that only the
	// status refuses it.
	gone := sha256.Sum256([]byte("404 page not found\n"))
	if _, err := fetch(srv.Client(), source{srv.URL + "/gone", hex.EncodeToString(gone[:])}); err == nil {
		t.Error("an answer that is no file is accepted")
	}
}

func TestTheSameTextsGiveTheSameTable(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"en": "The quick brown fox jumps over the lazy dog. Zły Łoś, Straße, Dvor\u030ca\u0301k.",
		"de": `<udhr><note><para>qqqqqq</para></note><title>Alle Menschen sind frei und gleich</title></udhr>`,
	}
	get := func(s source) ([]byte, error) { return []byte(files[s.url]), nil }
	all := []language{{sentences: source{url: "en"}, declaration: source{url: "de"}}}

	first, err := build(all, get)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != score.TripleBytes {
		t.Fatalf("the table is %d bytes, want %d", len(first), score.TripleBytes)
	}
	for range 5 {
		again, err := build(all, get)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(first, again) {
			t.Fatal("the same texts gave another table")
		}
	}
}

func TestALanguageCommonVoiceHasNoFileOfIsItsDeclaration(t *testing.T) {
	t.Parallel()
	all, err := languages("- - mri abc")
	if err != nil {
		t.Fatal(err)
	}
	var asked []string
	table, err := build(all, func(s source) ([]byte, error) {
		asked = append(asked, s.url)
		return []byte("<udhr><para>The quick brown fox jumps over the lazy dog</para></udhr>"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || !strings.HasSuffix(asked[0], "udhr_mri.xml") {
		t.Errorf("asked for %q, want the Declaration alone", asked)
	}
	// A byte for every triple, and not all of one level.
	if len(table) != score.TripleEntries || bytes.Count(table, table[:1]) == len(table) {
		t.Errorf("a table of %d bytes, want %d levels", len(table), score.TripleEntries)
	}
}

func TestWordsAreCountedAsTheCheckReadsThem(t *testing.T) {
	t.Parallel()
	words := map[string]int{}
	countWords(words, "Straße STRASSE, Dvor\u030ca\u0301k's a Łoś-Łoś Москва")
	want := map[string]int{"strasse": 2, "dvorak": 1, "los": 2}
	if len(words) != len(want) {
		t.Errorf("words = %v, want %v", words, want)
	}
	for w, n := range want {
		if words[w] != n {
			t.Errorf("%q is counted %d times, want %d", w, words[w], n)
		}
	}
}

func TestTheNotesOfADeclarationAreNotItsText(t *testing.T) {
	t.Parallel()
	text, err := declarationText([]byte(`<udhr><title>One</title><note><para>Two</para></note><para>Three</para></udhr>`))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(text); strings.Join(got, " ") != "One Three" {
		t.Errorf("text = %q, want One Three", got)
	}
	if _, err := declarationText([]byte(`<udhr><para>`)); err == nil {
		t.Error("XML that breaks off is accepted")
	}
}

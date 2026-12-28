package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// How the tests of the fields of a form (T38 of phase 4) choose them, and read what a visitor is
// told whose message is refused for one.

const usualTrap = "_honeypot" // as every copy of the code has it that is on a website today

func aField(name string, kind fields.Kind) fields.Field { return fields.Field{Name: name, Kind: kind} }

func needed(name string, kind fields.Kind) fields.Field {
	return fields.Field{Name: name, Kind: kind, Required: true}
}

// choose has a form accept only these fields.
func choose(t *testing.T, s *store.Store, form, trap string, list ...fields.Field) {
	t.Helper()
	if err := s.SaveFields(form, fields.Rules{List: list}, trap); err != nil {
		t.Fatal(err)
	}
}

// aWrong is one field as a visitor is told of it: a page has its label, and a program its name.
type aWrong struct{ name, label, why string }

// What is said of a field, in the words that the list of the kinds has.
const (
	isMissing   = "This is needed."
	isNoAddress = "This is not an email address."
	isNoNumber  = "This is not a number."
	isTwoLines  = "This has to be one line."
	isTwice     = "This was sent twice, under two spellings."
)

// saysTheFields fails unless an answer is the 422 that names these fields and no other, on a page
// in this order.
func saysTheFields(t *testing.T, where, accept string, a answer, want ...aWrong) {
	t.Helper()
	const status = http.StatusUnprocessableEntity
	if accept == asJSON {
		var said struct {
			Error  string
			Fields map[string]string
		}
		read := json.NewDecoder(strings.NewReader(a.body))
		read.DisallowUnknownFields()
		if err := read.Decode(&said); err != nil || a.status != status || a.to != "" || a.header.Get("Content-Type") != "application/json" || said.Error == "" || len(said.Error) > 80 {
			t.Errorf(`%s: %d %q %.300q, %v; want 422 and {"error": "a few words", "fields": {…}}`, where, a.status, a.header.Get("Content-Type"), a.body, err)
			return
		}
		for _, one := range want {
			if got := said.Fields[one.name]; got != one.why {
				t.Errorf("%s: a program is told %q of %q, want %q", where, got, one.name, one.why)
			}
		}
		if len(said.Fields) != len(want) {
			t.Errorf("%s: a program is told of %q, want of %d fields", where, said.Fields, len(want))
		}
		if strings.Contains(a.body, "zz-") {
			t.Errorf("%s: the answer repeats what was sent: %q", where, a.body)
		}
		publicHeaders(t, where, a)
		return
	}
	says := []string{notSent("message"), wayBack, tellThem}
	if len(want) > 0 {
		var inOrder []string
		for _, one := range want {
			inOrder = append(inOrder, regexp.QuoteMeta(one.label)+`\W{1,4}`+regexp.QuoteMeta(one.why))
		}
		says = append(says, `(?s)`+strings.Join(inOrder, `\W{1,4}`))
	}
	ownPage(t, where, a, status, says...)
	told := 0
	for _, why := range []string{isMissing, isNoAddress, isNoNumber, isTwoLines, isTwice} {
		told += strings.Count(a.words, why)
	}
	if told != len(want) {
		t.Errorf("%s: the page says %d things of fields, want %d: %q", where, told, len(want), a.words)
	}
}

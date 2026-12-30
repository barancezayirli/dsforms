package main

import (
	"fmt"
	"maps"
	"net/url"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/store"
)

// Whose address a message has (T50 of phase 5; TAG-R11, TAG-AC17, design E20): it is in the field called
// "email", and where a form has none, in the first field of the kind Email in its list. The rule itself is
// tested in internal/fields/address_test.go; here are the places that go by it. What an agent is told is
// in internal/mcpserver/address_field_test.go, the daily list of what is held in
// internal/handler/digest_address_test.go, and that no place looks by itself in
// person_address_guard_test.go.

const (
	atWork = "Work email"
	atHome = "Home email"
)

// oneOf is the rules of a form that accepts only these fields, beside a name and a text.
func oneOf(list ...fields.Field) fields.Rules {
	return fields.Rules{List: append(append([]fields.Field{aField("name", fields.Text)}, list...), aField("message", fields.Long))}
}

// aPerson is a form and a message in it, and the address of whoever wrote it, "" where nobody gave one.
type aPerson struct {
	what  string
	rules fields.Rules
	gave  map[string]string // beside a name and a text
	who   string
}

func everyPerson() []aPerson {
	anyField := fields.Rules{Any: true, List: oneOf(aField(atWork, fields.Email)).List}
	return []aPerson{
		{"one of the kind Email", oneOf(aField(atWork, fields.Email)), map[string]string{atWork: "ada@work.example"}, "ada@work.example"},
		{"email beside it", oneOf(aField(atWork, fields.Email), aField("email", fields.Email)), map[string]string{atWork: "ada@work.example", "email": "ada@own.example"}, "ada@own.example"},
		{"email beside it, of the kind Text", oneOf(aField(atWork, fields.Email), aField("EMAIL", fields.Text)), map[string]string{atWork: "ada@work.example", "EMAIL": "ada@own.example"}, "ada@own.example"},
		{"email beside it, left empty", oneOf(aField("email", fields.Email), aField(atWork, fields.Email)), map[string]string{atWork: "ada@work.example"}, ""},
		{"two of the kind", oneOf(aField(atWork, fields.Email), aField(atHome, fields.Email)), map[string]string{atWork: "ada@work.example", atHome: "ada@home.example"}, "ada@work.example"},
		{"two of the kind, the first left empty", oneOf(aField(atWork, fields.Email), aField(atHome, fields.Email)), map[string]string{atWork: "", atHome: "ada@home.example"}, ""},
		{"of the kind Text", oneOf(aField(atWork, fields.Text)), map[string]string{atWork: "ada@work.example"}, ""},
		{"any field, with a list from before", anyField, map[string]string{atWork: "ada@work.example"}, ""},
		{"any field, and an email", anyField, map[string]string{atWork: "ada@work.example", "email": "ada@own.example"}, "ada@own.example"},
	}
}

// accepts has a form accept what these rules say.
func accepts(t *testing.T, s *store.Store, form string, rules fields.Rules) {
	t.Helper()
	if err := s.SaveFields(form, rules, usualTrap); err != nil {
		t.Fatal(err)
	}
}

// wrote is all that a person of the table sent. named is whether they gave their name.
func (p aPerson) wrote(named bool) map[string]string {
	all := maps.Clone(p.gave)
	all["message"] = "How much are the boxes?"
	if named {
		all["name"] = "Ada Lind"
	}
	return all
}

// typed is wrote as a browser sends it.
func (p aPerson) typed() url.Values {
	all := url.Values{}
	for name, value := range p.wrote(true) {
		all.Set(name, value)
	}
	return all
}

// inForms makes a form for each of these people, "p0", "p1" and so on, puts in it what they wrote as puts
// does, under the id "m0" and so on, and only then chooses the fields: what came before is read by what is
// chosen now.
func inForms(t *testing.T, s *store.Store, people []aPerson, named bool, puts func(*testing.T, *store.Store, string, string, time.Duration, map[string]string)) {
	t.Helper()
	for i, p := range people {
		form := fmt.Sprint("p", i)
		aForm(t, s, form, fmt.Sprint("Form ", i))
		puts(t, s, form, fmt.Sprint("m", i), time.Hour, p.wrote(named))
		accepts(t, s, form, p.rules)
	}
}

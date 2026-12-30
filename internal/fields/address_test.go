package fields

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Which field of a message is the address of whoever wrote it (T50 of phase 5; TAG-R11, design E20):
// the one called "email", and where there is none, the first of the kind Email in the form's list. What
// is done with it is tested in person_address_test.go of the program.

const work, home = "Work email", "Home email"

func TestWhichFieldIsThePersonsAddress(t *testing.T) { // TAG-AC17, TAG-R11, E20
	t.Parallel()
	chosen := func(list ...Field) Rules { return Rules{List: list} }
	open := func(list ...Field) Rules { return Rules{Any: true, List: list} }
	name, note := Field{Name: "name", Kind: Text}, Field{Name: "message", Kind: Long}
	atWork, atHome := Field{Name: work, Kind: Email}, Field{Name: home, Kind: Email}
	for _, tc := range []struct {
		what  string
		rules Rules
		data  map[string]string
		want  string // "" is nobody
	}{
		{"one of the kind Email", chosen(name, atWork, note), map[string]string{"name": "Ada", work: "ada@work.example"}, work},
		{"one that has to be filled in", chosen(Field{Name: work, Kind: Email, Required: true}), map[string]string{work: "ada@work.example"}, work},
		{"beside email", chosen(name, Field{Name: "email", Kind: Email}, atWork), map[string]string{"email": "ada@home.example", work: "ada@work.example"}, "email"},
		{"before email", chosen(atWork, Field{Name: "email", Kind: Email}), map[string]string{"email": "ada@home.example", work: "ada@work.example"}, "email"},
		{"beside an email of the kind Text", chosen(atWork, Field{Name: "EMail", Kind: Text}), map[string]string{"EMail": "ada@home.example", work: "ada@work.example"}, "EMail"},
		{"beside an email that was left empty", chosen(Field{Name: "email", Kind: Email}, atWork), map[string]string{"email": "", work: "ada@work.example"}, ""},
		{"beside an email of blanks", chosen(Field{Name: "email", Kind: Email}, atWork), map[string]string{"email": " \t\ufeff", work: "ada@work.example"}, ""},
		{"beside an email that is not in the message", chosen(Field{Name: "Email", Kind: Email}, atWork), map[string]string{work: "ada@work.example"}, ""},

		{"two, by the list and not by the name", chosen(atWork, atHome), map[string]string{work: "ada@work.example", home: "ada@home.example"}, work},
		{"two, the other way round", chosen(name, atHome, note, atWork), map[string]string{work: "ada@work.example", home: "ada@home.example"}, home},
		{"two, the first left empty", chosen(atWork, atHome), map[string]string{work: "", home: "ada@home.example"}, ""},
		{"two, the first not in the message", chosen(atWork, atHome), map[string]string{home: "ada@home.example"}, ""},

		{"of the kind Text", chosen(Field{Name: work, Kind: Text}), map[string]string{work: "ada@work.example"}, ""},
		{"of the kind Long, before one of the kind Email", chosen(Field{Name: home, Kind: Long}, atWork), map[string]string{home: "ada@home.example", work: "ada@work.example"}, work},
		{"of a kind that there is none of", chosen(Field{Name: work, Kind: "EMAIL"}), map[string]string{work: "ada@work.example"}, ""},

		{"any field", open(), map[string]string{work: "ada@work.example"}, ""},
		{"any field, with a list from before", open(atWork), map[string]string{work: "ada@work.example"}, ""},
		{"any field, with email", open(atWork), map[string]string{work: "ada@work.example", "Email": "ada@home.example"}, "Email"},
		{"rules that could not be read", Rules{}, map[string]string{work: "ada@work.example"}, ""},
		{"rules that could not be read, with email", Rules{}, map[string]string{"email": "ada@home.example"}, "email"},

		// Messages from before the fields were chosen have the names that were sent.
		{"another spelling, from before", chosen(atWork), map[string]string{" WORK email ": "ada@work.example"}, " WORK email "},
		{"an email from before, which is in the list no more", chosen(atWork), map[string]string{"email": "ada@home.example", work: "ada@work.example"}, "email"},
		{"an empty one from before", chosen(atWork), map[string]string{"email": "", work: "ada@work.example"}, ""},
		{"a name that only looks like it", chosen(atWork), map[string]string{"Work e-mail": "ada@work.example", "Work": "x@y.example"}, ""},
		{"a field without a name", chosen(atWork), map[string]string{"": "ada@work.example"}, ""},
		{"nothing at all", chosen(atWork), nil, ""},
	} {
		if got, ok := tc.rules.Address(tc.data); got != tc.want || ok != (tc.want != "") {
			t.Errorf("TAG-AC17 %s: the address is in %q (%v), want %q", tc.what, got, ok, tc.want)
		}
	}
}

// before is where the address was found when no kind counted: the first field called "email", in any
// letters, that was filled in.
func before(data map[string]string) string {
	for _, k := range slices.Sorted(maps.Keys(data)) {
		if strings.EqualFold(k, "email") && strings.Trim(data[k], " \t\ufeff") != "" {
			return k
		}
	}
	return ""
}

// TestNoOtherPersonWhereThereIsAnEmail: whatever the list and the message are, one that has a field called
// "email", in the form or in the message, has the person that it had before; and no field is taken that the
// owner did not give the kind Email, or that was left empty.
func TestNoOtherPersonWhereThereIsAnEmail(t *testing.T) { // TAG-AC17, TAG-R13, E20
	t.Parallel()
	const seed = 50
	r := rand.New(rand.NewPCG(seed, seed))
	names := []string{"email", "Email", "EMAIL", work, "work EMAIL", home, "e-mail", "name", "message", ""}
	values := []string{"", " ", "\ufeff", "ada@work.example", "eve@evil.example", "call me"}
	others := 0
	for n := range 60_000 {
		rules, seen := Rules{Any: r.IntN(4) == 0}, map[string]bool{}
		for range r.IntN(5) {
			f := Field{Name: names[r.IntN(len(names)-1)], Kind: Kinds[r.IntN(len(Kinds))]}
			if key := strings.ToLower(f.Name); !seen[key] {
				seen[key], rules.List = true, append(rules.List, f)
			}
		}
		data := map[string]string{}
		for range r.IntN(6) {
			data[names[r.IntN(len(names))]] = values[r.IntN(len(values))]
		}
		where := fmt.Sprintf("seed %d, try %d: %+v of %q", seed, n, rules, data)
		got, ok := rules.Address(data)
		if ok != (got != "") {
			t.Fatalf("E20 %s: %q, %v", where, got, ok)
		}
		sent := slices.ContainsFunc(slices.Collect(maps.Keys(data)), func(k string) bool { return strings.EqualFold(k, "email") })
		if rules.Any || seen["email"] || sent {
			if want := before(data); got != want {
				t.Fatalf("TAG-R13 %s: the address is in %q, and before in %q", where, got, want)
			}
			continue
		}
		if !ok {
			continue
		}
		others++
		first := slices.IndexFunc(rules.List, func(f Field) bool { return f.Kind == Email })
		if first < 0 || !strings.EqualFold(rules.List[first].Name, got) || strings.Trim(data[got], " \ufeff") == "" {
			t.Fatalf("E20 %s: %q is not the first of the kind Email, filled in", where, got)
		}
	}
	if others < 100 {
		t.Errorf("only %d of the messages have their address in another field, so this shows little", others)
	}
}

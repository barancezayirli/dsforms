package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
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

// aRow is one field as it stands on the page where the fields are chosen.
type aRow struct {
	name, kind string
	required   bool
}

const (
	acceptsAny  = "any"
	acceptsList = "list"
)

// typedFields is that page as a person fills it in. Each row has a key of its own, which only ties
// together what belongs to it: their order is that of the rows.
func typedFields(accept, trap string, rows ...aRow) url.Values {
	out := url.Values{"accept": {accept}, "trap": {trap}}
	for i, r := range rows {
		key := strconv.Itoa(i + 1)
		out.Add("row", key)
		out.Set("name-"+key, r.name)
		out.Set("kind-"+key, r.kind)
		if r.required {
			out.Set("required-"+key, "on")
		}
	}
	return out
}

// shownFields is what stands on that page.
func shownFields(t *testing.T, a answer, action string) (accept, trap string, rows []aRow) {
	t.Helper()
	typed := filled(t, a, action)
	for _, key := range typed["row"] {
		rows = append(rows, aRow{typed.Get("name-" + key), typed.Get("kind-" + key), typed.Get("required-"+key) != ""})
	}
	return typed.Get("accept"), typed.Get("trap"), rows
}

// ofTheForm is every column of a form, and its chosen fields.
func ofTheForm(t *testing.T, db *sql.DB, id string) map[string]string {
	t.Helper()
	out := map[string]string{}
	rows, err := db.Query("SELECT * FROM forms WHERE id = ?", id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil || !rows.Next() {
		t.Fatalf("there is no form %s: %v", id, err)
	}
	values := make([]sql.NullString, len(names))
	into := make([]any, len(names))
	for i := range values {
		into[i] = &values[i]
	}
	if err := errors.Join(rows.Scan(into...), rows.Close()); err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		out[name] = values[i].String
	}
	out["form_fields"] = value(t, db, "SELECT coalesce(group_concat(place || ' ' || name || ' ' || kind || ' ' || required, '; '), '') FROM (SELECT * FROM form_fields WHERE form_id = ? ORDER BY place)", id)
	out["freebies"] = value(t, db, "SELECT coalesce(group_concat(link || ' ' || name || ' ' || subject || ' ' || body), '') FROM freebies WHERE form_id = ?", id)
	return out
}

// refusedOf reads the lines that the log has of refused messages: how many there are for each
// form and number of wrong fields. A line that has one of the names, or that says no number, fails.
func refusedOf(t *testing.T, log string, names ...string) map[string]int {
	t.Helper()
	found := map[string]int{}
	for line := range strings.Lines(log) {
		if !strings.Contains(line, "refused submission") {
			continue
		}
		for _, name := range names { // an owner may name a field by an address
			if strings.Contains(strings.ToLower(line), strings.ToLower(name)) {
				t.Errorf("ACT-AC25 the log names the field %q: %q", name, line)
			}
		}
		if m := aRefusal.FindStringSubmatch(line); m == nil {
			t.Errorf("ACT-AC25 the log does not say which form refused a message, and for how many fields: %q", line)
		} else {
			found[m[1]+": "+m[2]]++
		}
	}
	return found
}

// aRefusal is such a line: the id of the form, where the message came from, and how many.
var aRefusal = regexp.MustCompile(`refused submission for form (\S+) from \S+ \D*\b(\d+)\b\D*$`)

package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// A form and a waitlist take JSON (T49 of phase 5). What is expected comes from TAG-R10 of
// planning/specs/tags-and-agents.md and E16 to E18 of its design. That a post in JSON leads to
// what the same form leads to is in TestAPostMeansTheSameHoweverItIsSent; what a browser asks
// before it sends one is in asked_first_test.go.

// asAnObject is how a script sends the same: a field that is there several times is a list.
func asAnObject(fields ...entry) (kind, body string) {
	written := func(v any) string {
		out, err := json.Marshal(v)
		if err != nil {
			panic(err) // a text is always written
		}
		return string(out)
	}
	var names []string
	values := map[string][]string{}
	for _, f := range fields {
		if len(values[f.name]) == 0 {
			names = append(names, f.name)
		}
		values[f.name] = append(values[f.name], f.value)
	}
	for i, name := range names {
		var value any = values[name]
		if len(values[name]) == 1 {
			value = values[name][0]
		}
		names[i] = written(name) + ":" + written(value)
	}
	return asJSON, "{" + strings.Join(names, ",") + "}"
}

// scripts sends a body as JSON, as a page's script does that says nothing of what it takes: the
// nth visitor, from a computer of their own.
func scripts(t *testing.T, r http.Handler, n int, path, body string) answer {
	t.Helper()
	return newVisitor(t, r).sendsFrom(fmt.Sprintf("2001:db8:49::%x", n+1), path, "*/*", asJSON, strings.NewReader(body))
}

// saysInJSON fails unless a post is refused in JSON, with a few words. Where one field is to blame
// it is named, with what to do, as for a field that is not right.
func saysInJSON(t *testing.T, where string, a answer, status int, field string, does ...string) {
	t.Helper()
	if field == "" {
		ownJSON(t, where, a, status)
		return
	}
	var said struct {
		Error  string
		Fields map[string]string
	}
	read := json.NewDecoder(strings.NewReader(a.body))
	read.DisallowUnknownFields()
	if err := read.Decode(&said); err != nil || a.status != status || a.to != "" || a.header.Get("Content-Type") != asJSON || said.Error == "" || len(said.Error) > 80 {
		t.Errorf(`%s: %d %q %.300q, %v; want %d and {"error": "a few words", "fields": {%q: "what to do"}}`, where, a.status, a.header.Get("Content-Type"), a.body, err, status, field)
		return
	}
	if len(said.Fields) != 1 || said.Fields[field] == "" {
		t.Errorf("%s: a program is told of %q, want of the field %q alone, and what to do", where, said.Fields, field)
	}
	for _, pattern := range does {
		if !regexp.MustCompile(pattern).MatchString(said.Fields[field]) {
			t.Errorf("%s: of the field %q a program is told %q, which does not say %s", where, field, said.Fields[field], pattern)
		}
	}
	if strings.Contains(a.body, "zz-typed") {
		t.Errorf("%s: the answer repeats what was sent: %q", where, a.body)
	}
	publicHeaders(t, where, a)
}

func TestTheValuesOfJSONAreKeptAsAForms(t *testing.T) { // TAG-R10, E16
	t.Parallel()
	r, s, places := public(t, nil)
	digits := strings.Repeat("1234567890", 2000)
	small, smallKept := []string{}, map[string]string{}
	for i := range 900 {
		small, smallKept[fmt.Sprint("field", i)] = append(small, fmt.Sprintf(`"field%d":%d`, i, i)), fmt.Sprint(i)
	}
	for n, tt := range []struct {
		what, body string // of the object, what stands in it
		kept       map[string]string
	}{
		{"text", `"name":"Ada","message":"one\ntwo\t\u00fc \ud83d\ude42 \"x\" \/ \\"`, map[string]string{"name": "Ada", "message": "one\ntwo\tü 🙂 \"x\" / \\"}},
		{"an empty text", `"name":"","message":" "`, map[string]string{"name": "", "message": " "}},
		{"whole numbers", `"a":42,"b":0,"c":-7,"d":-0`, map[string]string{"a": "42", "b": "0", "c": "-7", "d": "-0"}},
		{"broken numbers", `"a":1.50,"b":-0.10,"c":100.00`, map[string]string{"a": "1.50", "b": "-0.10", "c": "100.00"}},
		{"numbers with a power", `"a":1e3,"b":1E+3,"c":2.5e-7,"d":1e999`, map[string]string{"a": "1e3", "b": "1E+3", "c": "2.5e-7", "d": "1e999"}},
		{"a number longer than a computer counts", `"a":12345678901234567890123.10`, map[string]string{"a": "12345678901234567890123.10"}},
		{"a very long number", `"a":` + digits, map[string]string{"a": digits}},
		{"true and false", `"a":true,"b":false`, map[string]string{"a": "true", "b": "false"}},
		{"null, which is not sent", `"a":null,"b":"x"`, map[string]string{"b": "x"}},
		{"the words themselves", `"a":"null","b":"true","c":"1.0"`, map[string]string{"a": "null", "b": "true", "c": "1.0"}},
		// A form keeps all of a field that is there several times (TAG-R14, E23).
		{"lists", `"a":["one","two"],"b":[3.10,"x"],"c":[false],"d":["","x"]`, map[string]string{"a": "one, two", "b": "3.10, x", "c": "false", "d": "x"}},
		{"lists of numbers and words", `"a":[1,1.0,1],"b":[true,null,false,true],"c":[" x "],"d":["",""]`, map[string]string{"a": "1, 1.0", "b": "true, false", "c": " x ", "d": ""}},
		{"an empty list, which is not sent", `"a":[],"b":"x"`, map[string]string{"b": "x"}},
		{"null in a list, which is not sent", `"a":[null,"x"],"b":[null],"c":"y"`, map[string]string{"a": "x", "c": "y"}},
		{"names of any kind", `"__proto__":"a","constructor":"b"," c ":"d","\u0065\u0301":"f","How many?":3,"":"g"`, map[string]string{"__proto__": "a", "constructor": "b", " c ": "d", "e\u0301": "f", "How many?": "3", "": "g"}},
		{"names that only look alike", `"size":1,"Size":2,"size ":3`, map[string]string{"size": "1", "Size": "2", "size ": "3"}},
		{"what is for us", `"_subject":"x","_redirect":"/zz-other","_honeypot":"","a":"b"`, map[string]string{"a": "b"}},
		{"code", `"<b>":"<script>alert(1)</script>{{.}}"`, map[string]string{"<b>": "<script>alert(1)</script>{{.}}"}},
		{"900 small fields", strings.Join(small, ","), smallKept},
	} {
		for _, p := range places {
			where := fmt.Sprintf("TAG-R10 %s, to %s", tt.what, p.what)
			_, had := lastOf(t, s, p.path)
			body := "\r\n { " + tt.body + " }\n"
			if p.path == "/w/w1" {
				body = fmt.Sprintf(`{"email":"p%d@example.org",%s}`, n, tt.body)
			}
			a := scripts(t, r, n, p.path, body)
			left, has := lastOf(t, s, p.path)
			if a.status != http.StatusOK || !strings.Contains(a.body, `"success":true`) || a.header.Get("Content-Type") != asJSON {
				t.Errorf("%s: %d %q %.200q, want it taken, and that said in JSON", where, a.status, a.header.Get("Content-Type"), a.body)
			}
			publicHeaders(t, where, a)
			if has != had+1 || !maps.Equal(left.fields, tt.kept) {
				t.Errorf("%s: %d more are stored, the last %.300q; want one: %.300q", where, has-had, left.fields, tt.kept)
			}
		}
	}
}

// refusedAsJSON fails unless a post in JSON is refused so, and nothing of it is stored.
func (p place) refusedAsJSON(t *testing.T, r http.Handler, s *store.Store, what string, body io.Reader, status int, field string, does ...string) {
	t.Helper()
	where := fmt.Sprintf("TAG-R10 %s, to %s", what, p.what)
	before := everything(t, s)
	saysInJSON(t, where, newVisitor(t, r).sendsFrom("", p.path, "*/*", asJSON, body), status, field, does...)
	if after := everything(t, s); after != before {
		t.Errorf("%s: something is stored:\n%s\nbefore: %s", where, after, before)
	}
}

func TestJSONThatIsNoFormIsRefusedWithTheFieldAndWhatToDo(t *testing.T) { // TAG-R10, E16, E17
	t.Parallel()
	r, s, places := public(t, nil)
	const (
		noJSON = http.StatusBadRequest
		simple = `(?i)\b(text|numbers?|lists?)\b` // what a field may be
		once   = `(?i)\b(once|twice|list)\b`
	)
	deep := func(open, close string) string {
		return `{"address":` + strings.Repeat(open, 10_000) + "1" + strings.Repeat(close, 10_000) + `}`
	}
	for _, tt := range []struct {
		what, body, field string
		does              []string
	}{
		{"an object in it", `{"email":"ada@example.org","address":{"city":"zz-typed"}}`, "address", []string{simple}},
		{"an empty object in it", `{"email":"ada@example.org","address":{}}`, "address", []string{simple}},
		{"a list in a list", `{"email":"ada@example.org","address":["zz-typed",["x"]]}`, "address", []string{simple}},
		{"an empty list in a list", `{"address":[[]],"email":"ada@example.org"}`, "address", []string{simple}},
		{"an object in a list", `{"email":"ada@example.org","address":["zz-typed",{"a":1}]}`, "address", []string{simple}},
		{"the page to go to as an object", `{"email":"ada@example.org","_redirect":{"to":"/zz-typed"}}`, "_redirect", []string{simple}},
		{"a name with code", `{"email":"ada@example.org","<b>\"x\"":{}}`, `<b>"x"`, []string{simple}},
		{"10,000 brackets", deep("[", "]"), "address", []string{simple}},
		{"objects 10,000 deep", deep(`{"a":`, "}"), "address", []string{simple}},
		{"a name twice", `{"email":"ada@example.org","size":"zz-typed","message":"x","size":"zz-typed"}`, "size", []string{once}},
		{"a name twice, written in two ways", `{"email":"ada@example.org","size":1,"\u0073ize":1}`, "size", []string{once}},
		{"a name twice, one of them null", `{"email":"ada@example.org","size":null,"size":"zz-typed"}`, "size", []string{once}},
		{"a name twice, with empty lists", `{"email":"ada@example.org","size":[],"size":[]}`, "size", []string{once}},
		{"the address twice", `{"email":"ada@example.org","email":"eve@example.org"}`, "email", []string{once}},
		{"two names that are no text, and so the same", "{\"email\":\"ada@example.org\",\"\xfe\":1,\"\xff\":2}", "\ufffd", []string{once}},
		{"the hidden field twice, first empty", `{"email":"ada@example.org","_honeypot":"","_honeypot":"zz-typed"}`, "_honeypot", []string{once}},

		{"a list", `["zz-typed"]`, "", nil},
		{"a list of objects", `[{"email":"ada@example.org"}]`, "", nil},
		{"a text", `"zz-typed"`, "", nil},
		{"a number", `3`, "", nil},
		{"true", `true`, "", nil},
		{"null", `null`, "", nil},
		{"nothing at all", ``, "", nil},
		{"blanks", " \n", "", nil},
		{"a mark of the byte order before it", "\ufeff" + `{"email":"ada@example.org"}`, "", nil},
		{"a form that says it is JSON", `email=ada@example.org&message=zz-typed`, "", nil},
		{"a name without quotes", `{email:"ada@example.org"}`, "", nil},
		{"other quotes", `{'email':'ada@example.org'}`, "", nil},
		{"a comma too many", `{"email":"ada@example.org",}`, "", nil},
		{"a number with a nought before it", `{"email":"ada@example.org","a":01}`, "", nil},
		{"no number", `{"email":"ada@example.org","a":NaN}`, "", nil},
		{"undefined", `{"email":"ada@example.org","a":undefined}`, "", nil},
		{"a line end in a text", "{\"email\":\"ada@example.org\",\"a\":\"x\ny\"}", "", nil},
		{"a remark", `{"email":"ada@example.org"/* zz-typed */}`, "", nil},
		{"two objects", `{"email":"ada@example.org"}{"email":"eve@example.org"}`, "", nil},
		{"words after it", `{"email":"ada@example.org"} zz-typed`, "", nil},
		{"a bracket too many", `{"email":"ada@example.org"}}`, "", nil},

		// What has nothing in it is refused as an empty form is.
		{"an empty object", `{}`, "", nil},
		{"only null", `{"email":null,"a":null}`, "", nil},
		{"only empty lists", `{"email":[],"a":[null]}`, "", nil},
		{"only what is for us", `{"_subject":"zz-typed","_redirect":"/zz-typed"}`, "", nil},
		{"an address that is none", `{"email":"zz-typed","message":"hello"}`, "", nil},
		{"an address that is a number", `{"email":3,"message":"hello"}`, "", nil},
	} {
		for _, p := range places {
			p.refusedAsJSON(t, r, s, tt.what, strings.NewReader(tt.body), noJSON, tt.field, tt.does...)
		}
	}
	// It is the post that was wrong, not the form: the next is taken.
	for n, p := range places {
		if a := scripts(t, r, n, p.path, `{"email":"ada@example.org"}`); a.status != http.StatusOK {
			t.Errorf("TAG-R10 after all of these %s answers %d %q", p.what, a.status, a.body)
		}
	}
}

// TestANameThatIsRefusedComesBackCut, as on the page: whoever sends a long one gets no longer answer
// than anybody. One that is not too long is named as it was sent.
func TestANameThatIsRefusedComesBackCut(t *testing.T) { // TAG-R10, E17, ACT-AC25
	t.Parallel()
	r, s, places := public(t, nil)
	aForm(t, s, "f2", "Quote")
	choose(t, s, "f2", usualTrap, needed("topic", fields.Text))
	const most = 8 << 10 // bytes of an answer, where each sign of a name may be written as six
	named := func(where, want string, a answer, status int) {
		t.Helper()
		var said struct{ Fields map[string]string }
		if err := json.Unmarshal([]byte(a.body), &said); err != nil || a.status != status || len(said.Fields) != 1 || len(a.body) > most {
			t.Errorf("TAG-R10 %s: %d with %d bytes and %d fields, %v: %.200q; want %d, one field and at most %d bytes", where, a.status, len(a.body), len(said.Fields), err, a.body, status, most)
			return
		}
		if _, is := said.Fields[want]; want != "" && !is {
			t.Errorf("TAG-R10 %s: named are %.300q, want %.300q", where, said.Fields, want)
		}
	}
	signs := func(sign string, n int) string { return strings.Repeat(sign, n) }
	for _, tt := range []struct{ what, name, want string }{
		{"a short name", "size", "size"},
		{"a name with blanks around it", " size ", " size "},
		{"a name of 200 signs", signs("ö", 200), signs("ö", 200)},
		{"a name of 201 signs", signs("ö", 201), signs("ö", 200) + "…"},
		// What a reader sees as one sign is several to a program, and stays whole or is left out.
		{"a name cut at an accent", signs("w", 199) + "e\u0301", signs("w", 199) + "…"},
		{"a name cut at an emoji of three", signs("w", 197) + "👩\u200d👩\u200d👧", signs("w", 197) + "…"},
		{"a name cut at a flag", signs("w", 199) + "🇩🇪", signs("w", 199) + "…"},
		{"a name of 200 that ends in a flag", signs("w", 198) + "🇩🇪", signs("w", 198) + "🇩🇪"},
		{"a name of 32,000 signs", signs("<", 32_000), signs("<", 200) + "…"},
		{"a name of blanks alone", signs(" ", 32_000), ""}, // however it is named
		{"a name with blanks after it", "size" + signs(" ", 32_000), ""},
	} {
		for _, p := range places {
			named(tt.what+", nested, to "+p.what, tt.want, newVisitor(t, r).sends(p.path, "*/*", asJSON, `{"`+tt.name+`":{}}`), http.StatusBadRequest)
			named(tt.what+", twice, to "+p.what, tt.want, newVisitor(t, r).sends(p.path, "*/*", asJSON, `{"`+tt.name+`":1,"`+tt.name+`":1}`), http.StatusBadRequest)
		}
	}
	named("the longest there can be", signs("<", 200)+"…", newVisitor(t, r).sends("/f/f1", "*/*", asJSON, `{"`+signs("<", 65_000)+`":{}}`), http.StatusBadRequest)

	// No page saves such a field, but a copy that is put back can have one.
	if _, err := s.DB().Exec("UPDATE form_fields SET name = ? WHERE form_id = 'f2'", signs("<", 60_000)); err != nil {
		t.Fatal(err)
	}
	for kind, body := range map[string]string{urlencoded: "other=x", asJSON: `{"other":"x"}`} {
		for from, says := range map[string]map[string]string{"a script": {"Accept": asJSON}, "the ready-made form": {"Accept": asJSON, "Formward-Form": "1"}} {
			named("a field that is missing, for "+from+", sent as "+kind, signs("<", 200)+"…", programSends(t, r, "/f/f2", kind, body, says), http.StatusUnprocessableEntity)
		}
	}
}

// TestGoodJSONAtAnAddressThatCanNotBeReadIsNotBlamed: what is wrong stands behind the "?".
func TestGoodJSONAtAnAddressThatCanNotBeReadIsNotBlamed(t *testing.T) { // TAG-R10, E17
	t.Parallel()
	r, s, places := public(t, nil)
	before := everything(t, s)
	for _, p := range places {
		where := "TAG-R10 good JSON to " + p.what + "?x=%zz"
		said := ownJSON(t, where, newVisitor(t, r).sends(p.path+"?x=%zz", "*/*", asJSON, `{"email":"ada@example.org"}`), http.StatusBadRequest)
		if blamed := regexp.MustCompile(`(?i)\bJSON\b|\bobject\b|\bfields?\b|\blong\b`).FindString(said); blamed != "" {
			t.Errorf("%s: a program is told %q, which blames the body with %q", where, said, blamed)
		}
	}
	if after := everything(t, s); after != before {
		t.Errorf("TAG-R10 something is stored:\n%s\nbefore: %s", after, before)
	}
}

// TestJSONThatIsPackedIsNotTaken: nothing unpacks it, so that a small body can't become a large one.
func TestJSONThatIsPackedIsNotTaken(t *testing.T) { // TAG-R10, E17
	t.Parallel()
	r, s, places := public(t, nil)
	var packed bytes.Buffer
	w := gzip.NewWriter(&packed)
	if _, err := io.WriteString(w, `{"email":"ada@example.org"}`); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	before := everything(t, s)
	for _, p := range places {
		ownJSON(t, "TAG-R10 packed, to "+p.what, programSends(t, r, p.path, asJSON, packed.String(), map[string]string{"Content-Encoding": "gzip"}), http.StatusBadRequest)
	}
	if after := everything(t, s); after != before {
		t.Errorf("TAG-R10 something is stored:\n%s\nbefore: %s", after, before)
	}
}

// TestJSONThatBreaksOffIsNotTaken wherever it does.
func TestJSONThatBreaksOffIsNotTaken(t *testing.T) { // TAG-R10, E17
	t.Parallel()
	r, s, places := public(t, nil)
	const body = `{"email":"ada@example.org","size":-1.5e3,"more":["a",true,null],"x":"\u00fc"}`
	for _, p := range places {
		for at := range len(body) + 1 {
			for how, cut := range map[string]io.Reader{"cut": strings.NewReader(body[:at]), "lost": brokenOff(body[:at])} {
				if at == len(body) && how == "cut" {
					continue // which is whole
				}
				p.refusedAsJSON(t, r, s, fmt.Sprintf("%s after %d bytes", how, at), cut, http.StatusBadRequest, "")
			}
			if t.Failed() {
				return
			}
		}
		if a := scripts(t, r, 0, p.path, body); a.status != http.StatusOK {
			t.Errorf("TAG-R10 %s, whole: %d %q, want it taken", p.what, a.status, a.body)
		}
	}
}

func TestJSONMayHaveSixtyFourKilobytes(t *testing.T) { // TAG-R10, E17
	t.Parallel()
	const limit, tooLong = 64 << 10, http.StatusRequestEntityTooLarge
	r, s, places := public(t, nil)
	long := func(size int) string {
		const head, tail = `{"email":"ada@example.org","message":"`, `"}`
		return head + strings.Repeat("a", size-len(head)-len(tail)) + tail
	}
	names := make([]string, 10_000)
	for i := range names {
		names[i] = fmt.Sprintf(`"n%d":1`, i)
	}
	for n, p := range places {
		if a := scripts(t, r, n, p.path, long(limit)); a.status != http.StatusOK {
			t.Errorf("TAG-R10 %s, as long as it may be: %d %q", p.what, a.status, a.body)
		}
		if left, _ := lastOf(t, s, p.path); len(left.fields["message"]) != limit-len(`{"email":"ada@example.org","message":""}`) {
			t.Errorf("TAG-R10 %s, as long as it may be: %d letters are stored", p.what, len(left.fields["message"]))
		}
		for what, body := range map[string]string{
			"one letter more":          long(limit + 1),
			"65 KB":                    long(65 << 10),
			"blanks after it":          long(1000) + strings.Repeat(" ", limit),
			"blanks before it":         strings.Repeat("\n", limit) + long(1000),
			"10,000 names":             "{" + strings.Join(names, ",") + "}",
			"a number of 70,000 signs": `{"email":"ada@example.org","a":` + strings.Repeat("7", 70_000) + "}",
		} {
			p.refusedAsJSON(t, r, s, what, strings.NewReader(body), tooLong, "")
		}
		// What has no end is not read to the end, whether it says so or not.
		for what, f := range map[string]*feed{
			"a text":   {head: `{"message":"`, fill: "zz-typed "},
			"names":    {head: `{"a":1`, fill: `,"zz-typed":1`},
			"brackets": {head: `{"a":`, fill: "["},
			"blanks":   {head: `{"a":1}`, fill: "    "},
		} {
			for _, length := range []int64{-1, 1 << 40} {
				endless := &feed{t: t, head: f.head, fill: f.fill, n: 1 << 40, length: length}
				before := everything(t, s)
				a := newVisitor(t, r).sendsFrom("", p.path, "*/*", asJSON, endless)
				if a.status != tooLong && (what == "a text" || what == "blanks" || a.status != http.StatusBadRequest) {
					t.Errorf("TAG-R10 %s without an end, to %s: %d %.200q, want it refused", what, p.what, a.status, a.body)
				}
				if endless.read > 1<<20 || everything(t, s) != before {
					t.Errorf("TAG-R10 %s without an end, to %s: %d bytes are read, and 64 KB may be sent; stored is\n%s\nbefore: %s", what, p.what, endless.read, everything(t, s), before)
				}
			}
		}
	}
}

// TestAPostIsReadByWhatItSaysItIs, never by what it looks like.
func TestAPostIsReadByWhatItSaysItIs(t *testing.T) { // TAG-R10
	t.Parallel()
	r, s, places := public(t, nil)
	const object = `{"email":"ada@example.org","message":"hello"}`
	n := 0
	from := func() string { n++; return fmt.Sprintf("2001:db8:4a::%x", n) }
	for _, kind := range []string{"application/json", "application/json; charset=utf-8", "application/json;charset=UTF-8", "APPLICATION/JSON", `Application/Json ; Charset="utf-8"`, "application/json;", " application/json "} {
		for _, p := range places {
			email := fmt.Sprintf("p%d@example.org", n)
			a := newVisitor(t, r).sendsFrom(from(), p.path, chrome, kind, strings.NewReader(strings.Replace(object, "ada@example.org", email, 1)))
			left, _ := lastOf(t, s, p.path)
			if a.status != http.StatusOK || left.fields["message"] != "hello" || left.fields["email"]+left.email != email {
				t.Errorf("TAG-R10 %q to %s: %d %.200q, and the last is %+v; want it read as JSON", kind, p.what, a.status, a.body, left)
			}
		}
	}
	// JSON in a form is the text of a form.
	if a := newVisitor(t, r).sendsFrom(from(), "/f/f1", chrome, urlencoded, strings.NewReader(object)); a.status != http.StatusFound {
		t.Errorf("TAG-R10 JSON sent as a form is answered %d, want as any form", a.status)
	}
	if left, _ := lastOf(t, s, "/f/f1"); !maps.Equal(left.fields, map[string]string{object: ""}) {
		t.Errorf("TAG-R10 JSON sent as a form is kept as %q, want as the name of an empty field", left.fields)
	}
	kind, body := inParts(text("message", object))
	must(t, newVisitor(t, r).sendsFrom(from(), "/f/f1", chrome, kind, strings.NewReader(body)), http.StatusFound)
	if left, _ := lastOf(t, s, "/f/f1"); !maps.Equal(left.fields, map[string]string{"message": object}) {
		t.Errorf("TAG-R10 JSON in a field of a form is kept as %q", left.fields)
	}
	// Whatever says that it is something else is no post that is read, as before.
	for _, kind := range []string{"", "text/plain", "text/plain;charset=UTF-8", "text/json", "application/jsonx", "application/json5", "application/ld+json", "application/x-json", "application/octet-stream", "json"} {
		for _, p := range places {
			before := everything(t, s)
			ownPage(t, fmt.Sprintf("TAG-R10 %q to %s", kind, p.what), newVisitor(t, r).sendsFrom(from(), p.path, chrome, kind, strings.NewReader(object)), http.StatusBadRequest, "Nothing could be read")
			if after := everything(t, s); after != before {
				t.Errorf("TAG-R10 %q to %s: something is stored:\n%s\nbefore: %s", kind, p.what, after, before)
			}
		}
	}
}

// TestWhoSendsJSONIsAnsweredInJSON, whatever else they say they take, and before their post is read.
func TestWhoSendsJSONIsAnsweredInJSON(t *testing.T) { // TAG-R10, E18
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		r, s, places := public(t, nil)
		if err := s.CreateForm(store.Form{ID: "f2", Name: "Shop", Redirect: "https://shop.example/thanks"}); err != nil {
			t.Fatal(err)
		}
		broken, itsStore, _ := public(t, nil)
		if err := itsStore.DB().Close(); err != nil {
			t.Fatal(err)
		}
		busy, _, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1 })
		const filled = `{"email":"ada@example.org","message":"hello"}`
		for i, as := range asking {
			sends := func(by http.Handler, path, body string) answer {
				return newVisitor(t, by).sendsFrom(fmt.Sprintf("2001:db8:4b::%x", i+1), path, as.accept, asJSON, strings.NewReader(body))
			}
			for path, body := range map[string]string{
				"/f/f1": `{"message":"hello","_redirect":"/zz-typed"}`,
				"/f/f2": `{"message":"hello","_redirect":"https://shop.example/other"}`,
			} {
				a := sends(r, path, body)
				if a.status != http.StatusOK || a.to != "" || a.header.Get("Content-Type") != asJSON || a.body != `{"success":true}`+"\n" {
					t.Errorf("TAG-R10 %s, %s: %d, to %q, %q", as.who, path, a.status, a.to, a.body)
				}
				publicHeaders(t, "TAG-R10 "+as.who, a)
			}
			for _, p := range places {
				where := fmt.Sprintf("TAG-R10 %s, to %s", as.who, p.what)
				if said := ownJSON(t, where+" that is gone", sends(r, p.path+"-gone", filled), http.StatusNotFound); !strings.Contains(said, "not found") {
					t.Errorf("%s that is gone: a program is told %q", where, said)
				}
				notStored(t, where+" without its data", sends(broken, p.path, filled), "")
				ownJSON(t, where+", too often", untilTooMany(newVisitor(t, busy), func() answer { return sends(busy, p.path, filled) }), http.StatusTooManyRequests)
				ownJSON(t, where+", that can't be read", sends(r, p.path, "{"), http.StatusBadRequest)
			}
		}
	})
}

func TestTheFieldsOfAFormHoldForJSON(t *testing.T) { // TAG-R10, E18
	t.Parallel()
	r, s, _ := public(t, nil)
	choose(t, s, "f1", "website", needed("Name", fields.Text), aField("email", fields.Email), aField("size", fields.Number))
	for n, tt := range []struct {
		what, body string
		wrong      []aWrong
		kept       map[string]string
	}{
		{"all is well", `{"name":"Ada","size":400,"zz-more":"x"}`, nil, map[string]string{"Name": "Ada", "size": "400"}},
		{"all of a list", `{"name":["Ada","","Eve"],"size":[-1.50,4]}`, nil, map[string]string{"Name": "Ada, Eve", "size": "-1.50, 4"}},
		{"one of a list is wrong", `{"name":["Ada","Eve\nzz"],"size":[3,"zz-many"],"email":["zz","ada@example.org"]}`, []aWrong{{"Name", "Name", isTwoLines}, {"email", "Email", isNoAddress}, {"size", "Size", isNoNumber}}, nil},
		{"the first address of a list", `{"name":"Ada","email":["",null,"ada@example.org","eve@example.org","zz"]}`, nil, map[string]string{"Name": "Ada", "email": "ada@example.org"}},
		{"a required one is a list of nothing", `{"name":[""," ",null]}`, []aWrong{{"Name", "Name", isMissing}}, nil},
		{"a required one is missing", `{"size":3}`, []aWrong{{"Name", "Name", isMissing}}, nil},
		{"a required one is null", `{"name":null}`, []aWrong{{"Name", "Name", isMissing}}, nil},
		{"a required one is an empty list", `{"name":[]}`, []aWrong{{"Name", "Name", isMissing}}, nil},
		{"nothing is there", `{}`, []aWrong{{"Name", "Name", isMissing}}, nil},
		{"of another kind", `{"name":"Ada","size":true,"email":3}`, []aWrong{{"email", "Email", isNoAddress}, {"size", "Size", isNoNumber}}, nil},
		// As it was written, and so is a number in a form.
		{"a number with a power", `{"name":"Ada","size":1e3}`, []aWrong{{"size", "Size", isNoNumber}}, nil},
		{"in two spellings", `{"name":"Ada","NAME":"Eve"}`, []aWrong{{"Name", "Name", isTwice}}, nil},
		{"the trap, and a field missing", `{"website":"x"}`, []aWrong{{"Name", "Name", isMissing}}, nil},
		{"the trap", `{"name":"zz-robot","website":"x"}`, nil, nil},
		{"the trap, last in a list", `{"name":"zz-robot","website":["","","x"]}`, nil, nil},
		{"the trap left empty", `{"name":"Ada","website":"","_honeypot":"x"}`, nil, map[string]string{"Name": "Ada"}},
	} {
		where := "TAG-R10 " + tt.what
		_, had := lastOf(t, s, "/f/f1")
		a := scripts(t, r, n, "/f/f1", tt.body)
		left, has := lastOf(t, s, "/f/f1")
		if tt.wrong != nil {
			saysTheFields(t, where, asJSON, a, tt.wrong...)
		} else {
			takenAsAny(t, where, a)
		}
		if tt.kept == nil && has != had || tt.kept != nil && (has != had+1 || !maps.Equal(left.fields, tt.kept)) {
			t.Errorf("%s: %d more are stored, the last %q; want %q", where, has-had, left.fields, tt.kept)
		}
	}
}

// TestJSONTakesFromTheSameLimit as a form: whoever sends in two ways has no more than in one.
func TestJSONTakesFromTheSameLimit(t *testing.T) { // TAG-R10, E18
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		for _, path := range []string{"/f/f1", "/w/w1"} {
			r, _, _ := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 3, 1 })
			v := newVisitor(t, r)
			post := func(kind string) answer {
				return v.sends(path, asJSON, kind, map[string]string{urlencoded: "email=ada@example.org", asJSON: `{"email":"ada@example.org"}`}[kind])
			}
			must(t, post(asJSON), http.StatusOK)
			must(t, post(urlencoded), http.StatusOK)
			if a := v.sends(path, asJSON, asJSON, "{"); a.status != http.StatusBadRequest {
				t.Errorf("TAG-R10 %s: one that is refused is answered %d", path, a.status)
			}
			for _, kind := range []string{asJSON, urlencoded} {
				ownJSON(t, "TAG-R10 "+path+", after three", post(kind), http.StatusTooManyRequests)
			}
		}
	})
}

// TestJSONSentAgainWithItsKeyIsOneMessage, as a filled-in form is that is tried again.
func TestJSONSentAgainWithItsKeyIsOneMessage(t *testing.T) { // TAG-R10, E18
	t.Parallel()
	r, s, _ := public(t, nil)
	const body = `{"_sent":"a-key-of-one-filled-in-form","message":"hello"}`
	for range 4 {
		takenAsAny(t, "TAG-R10 with a key", newVisitor(t, r).sends("/f/f1", "*/*", asJSON, body))
	}
	if left, n := lastOf(t, s, "/f/f1"); n != 1 || left.held || !maps.Equal(left.fields, map[string]string{"message": "hello"}) {
		t.Errorf("TAG-R10 one message sent four times is there %d times, the last %+v", n, left)
	}
}

// TestWhoSendsJSONIsToldOfTheFreebie for each message alike, and has it if it is let in.
func TestWhoSendsJSONIsToldOfTheFreebie(t *testing.T) { // TAG-R10, E18
	t.Parallel()
	r, s, _ := public(t, nil)
	givesLink(t, s, "f1", "https://boxworks.example/guide", "The guide")
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeEmail, "blocked@example.org", ""); err != nil {
		t.Fatal(err)
	}
	for n, tt := range []struct {
		what, body string
		has        bool
	}{
		{"let in", `{"email":"ada@example.org"}`, true},
		{"held", `{"email":"blocked@example.org"}`, false},
		{"a robot's", `{"email":"ada@example.org","_honeypot":"x"}`, false},
	} {
		where := "TAG-R10 the message is " + tt.what
		a := scripts(t, r, n, "/f/f1", tt.body)
		publicHeaders(t, where, a)
		isKeptNowhere(t, where, a)
		at, ours := strings.CutPrefix(toldTheProgram(t, where, a).Thanks, site)
		if !ours {
			t.Errorf("%s: a program is told %q, want an address of ours", where, a.body)
			continue
		}
		if page := newVisitor(t, r).get(at); strings.Contains(page.words, "The guide") != tt.has {
			t.Errorf("%s: the page of thanks says %q; want the freebie there: %v", where, page.words, tt.has)
		}
	}
}

// TestTheLogHasNothingOfJSONThatIsRefused but which form or waitlist it was sent to.
func TestTheLogHasNothingOfJSONThatIsRefused(t *testing.T) { // TAG-R10
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	said := ownprocess.LogOf(t)
	r, _, places := public(t, nil)
	bodies := []string{
		`{"zz-name":{"zz-inner":"zz-typed"}}`, `{"zz-name":["zz-typed",[1]]}`, `{"zz-name":1,"zz-name":"zz-typed"}`, `["zz-typed"]`, `{"zz-name":zz-typed}`,
		`{"zz-name":☃}`, `{"zz-name":"zz-typed"} ☃`, `{"zz-name":"\☃"}`, `{"zz-name":1e☃}`, `{☃`, `{"zz-name":"zz-typed`, `zz-name=zz-typed`, `{"email":"zz-typed"}`,
		`{"zz-name":"` + strings.Repeat("zz-typed ", 8000) + `"}`,
	}
	for _, p := range places {
		for _, body := range bodies {
			if a := newVisitor(t, r).sends(p.path, "*/*", asJSON, body); a.status != http.StatusBadRequest && a.status != http.StatusRequestEntityTooLarge {
				t.Errorf("TAG-R10 %.40q to %s is answered %d, want it refused", body, p.what, a.status)
			}
		}
	}
	log := said.String()
	// Of a sign that is no JSON a reader says which it was: in Go's words, its first byte.
	for _, never := range []string{"zz-", "☃", "character '", "â"} {
		if strings.Contains(log, never) {
			t.Errorf("TAG-R10 the log has %q, which was sent:\n%s", never, log)
		}
	}
	byTheForm := regexp.MustCompile(`\bf1\b`) // and not where a random id has these signs
	lines := slices.DeleteFunc(strings.Split(log, "\n"), func(line string) bool { return !byTheForm.MatchString(line) })
	if len(lines) < len(bodies) {
		t.Errorf("TAG-R10 of %d messages that were refused the log tells of %d, by their form:\n%s", len(bodies), len(lines), log)
	}
}

package astcheck

import (
	"maps"
	"testing"
)

const beforeACut = `package a

import ("fmt"; "io"; "regexp"; "strings"; "unicode/utf8")

const most = 20
type page struct{ Most int }
func WholeSigns(r []rune, limit int) int { return limit }
var _, _, _, _, _ = fmt.Sprint, io.EOF, regexp.MustCompile, strings.Index, utf8.RuneLen

`

// TestAShortenedTextIsSeen, in each of the ways to write one, and what is no such place is not.
func TestAShortenedTextIsSeen(t *testing.T) { // T58
	t.Parallel()
	program := Whole(t, "../..")
	for what, tt := range map[string]struct {
		src  string
		cuts bool
	}{
		"runes, to a constant":         {`func zz(s string) string { return string([]rune(s)[:most]) }`, true},
		"runes, in a variable":         {`func zz(s string) string { r := []rune(s); if len(r) > 20 { r = r[:20] }; return string(r) }`, true},
		"to what it is given":          {`func zz(s string, n int) string { return s[:n] }`, true},
		"to a field":                   {`func zz(s string, p page) string { return s[:p.Most] }`, true},
		"to a variable":                {`func zz(s string) string { n := 20; return s[:n] }`, true},
		"to the smaller of two":        {`func zz(s string) string { return s[:min(len(s), most)] }`, true},
		"the end of it":                {`func zz(s string) string { return s[len(s)-4:] }`, true},
		"counted in a range":           {`func zz(s string) string { n := 0; for i := range s { if n == most { return s[:i] }; n++ }; return s }`, true},
		"rune by rune":                 {`func zz(s string) string { n := 0; for n < most { _, w := utf8.DecodeRuneInString(s[n:]); n += w }; return s[:n] }`, true},
		"by a function of ours":        {`func end(s string) int { return most }; func zz(s string) string { return s[:end(s)] }`, true},
		"a type of its own":            {`type name string; func zz(s name) name { return s[:most] }`, true},
		"bytes that were a text":       {`func zz(s string) []byte { b := []byte(s); return b[:most] }`, true},
		"bytes that become one":        {`func zz(b []byte) string { return string(b[:most]) }`, true},
		"in a function within another": {`func zz() func(string) string { return func(s string) string { return s[:most] } }`, true},
		"by a format":                  {`func zz(s string) string { return fmt.Sprintf("%.20s", s) }`, true},
		"by a format, to a number":     {`func zz(s string) string { return fmt.Sprintf("%-10.*q", most, s) }`, true},
		"in SQL":                       {"func zz() string { return `SELECT SUBSTR(name, 1,\n\t200) FROM a` }", true},

		"where the signs are whole":     {`func zz(s string) string { r := []rune(s); return string(r[:WholeSigns(r, most)]) }`, false},
		"where they are, in a variable": {`func zz(s string) string { r := []rune(s); at := WholeSigns(r, most); return string(r[:at]) }`, false},
		"at what was looked up":         {`func zz(s string) string { return s[strings.LastIndex(s, "/")+1:] }`, false},
		"at that, in a variable":        {`func zz(s string) string { at := strings.Index(s, "@"); if at < 0 { return "" }; return s[:at] }`, false},
		"at what a pattern found":       {`func zz(s string, p *regexp.Regexp) string { at := p.FindStringIndex(s); return s[at[0]:at[1]] }`, false},
		"behind a word":                 {`func zz(s string) string { return s[len("send: "):] }`, false},
		"the first byte":                {`func zz(s string) string { return strings.ToUpper(s[:1]) + s[1:] }`, false},
		"a list":                        {`func zz(all []string) []string { return all[:most] }`, false},
		"bytes that are read":           {`func zz(r io.Reader, b []byte) (int, error) { return r.Read(b[:most]) }`, false},
		"a number with two places":      {`func zz(n float64) string { return fmt.Sprintf("%.2f of %s", n, "all") }`, false},
		"an id within another, in SQL":  {`func zz() string { return "SELECT 1 WHERE substr(a, 1, length(b)) = b" }`, false},
	} {
		want := map[string]bool{}
		if tt.cuts {
			want["fixture.go zz"] = true
		}
		if got := program.Alone(t, beforeACut+tt.src).Cuts("WholeSigns"); !maps.Equal(got, want) {
			t.Errorf("T58 %s: %v, want %v\n%s", what, got, want, tt.src)
		}
	}
}

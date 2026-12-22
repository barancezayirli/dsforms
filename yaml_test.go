package main

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// There is no YAML reader among the dependencies, and a test is no reason to add
// one. This reads the part of YAML our workflows and Compose files are written
// in, and refuses everything else, so that nothing is read as what it is not.

// readYAML returns mappings as map[string]any, lists as []any, a value as a
// string, and nothing as nil.
func readYAML(text string) (value any, err error) {
	r := &yamlReader{lines: strings.Split(text, "\n")}
	defer func() {
		if failed := recover(); failed != nil {
			said, ours := failed.(yamlError)
			if !ours {
				panic(failed)
			}
			value, err = nil, said
		}
	}()
	value = r.block(0)
	if r.next(); r.at < len(r.lines) {
		r.fail("this is less far in than the lines before it")
	}
	return value, nil
}

type yamlError string

func (e yamlError) Error() string { return string(e) }

type yamlReader struct {
	lines []string
	at    int
}

func (r *yamlReader) fail(format string, args ...any) {
	panic(yamlError(fmt.Sprintf("line %d: ", r.at+1) + fmt.Sprintf(format, args...)))
}

// next goes to the next line with something on it, and returns how far in it is
// and what it says, -1 at the end.
func (r *yamlReader) next() (in int, says string) {
	for ; r.at < len(r.lines); r.at++ {
		line := strings.TrimRight(r.lines[r.at], " \r")
		says = strings.TrimLeft(line, " ")
		if says == "" || says[0] == '#' {
			continue
		}
		if strings.Contains(line, "\t") {
			r.fail("a tab")
		}
		return len(line) - len(says), says
	}
	return -1, ""
}

var yamlKey = regexp.MustCompile(`^("[^"\\]*"|'[^']*'|[\w./${}-][^:#"']*?):(?: +(.*))?$`)

// block reads the mapping or the list whose lines are this far in.
func (r *yamlReader) block(in int) any {
	if _, says := r.next(); says == "-" || strings.HasPrefix(says, "- ") {
		return r.list(in)
	}
	return r.mapping(in)
}

func (r *yamlReader) mapping(in int) any {
	values := map[string]any{}
	for {
		at, says := r.next()
		if at < in || strings.HasPrefix(says, "- ") {
			return values
		}
		parts := yamlKey.FindStringSubmatch(says)
		if at > in || parts == nil {
			r.fail("this is not a key at the place of the one before it: %s", says)
		}
		key := strings.Trim(parts[1], `"'`)
		if _, twice := values[key]; twice {
			r.fail("%s is there twice", key)
		}
		values[key] = r.after(in, parts[2])
	}
}

func (r *yamlReader) list(in int) any {
	values := []any{}
	for {
		at, says := r.next()
		if at != in || says != "-" && !strings.HasPrefix(says, "- ") {
			if at > in {
				r.fail("this belongs to no entry of the list: %s", says)
			}
			return values
		}
		rest := strings.TrimLeft(says[1:], " ")
		if yamlKey.MatchString(rest) {
			// The mapping begins beside the dash: read the line as if the dash
			// were not there.
			inner := at + len(says) - len(rest)
			r.lines[r.at] = strings.Repeat(" ", inner) + rest
			values = append(values, r.mapping(inner))
			continue
		}
		values = append(values, r.after(in+1, rest))
	}
}

// after reads what comes after a key or a dash: on the same line, or below it.
func (r *yamlReader) after(in int, rest string) any {
	if rest == "" || rest[0] == '#' {
		r.at++
		at, says := r.next()
		if at > in || at == in && strings.HasPrefix(says, "- ") {
			return r.block(at)
		}
		return nil
	}
	if rest == "|" || rest == "|-" {
		return r.text(in, rest)
	}
	value := r.inline(rest)
	r.at++
	return value
}

// text reads a "|" text: its lines as they are.
func (r *yamlReader) text(in int, kind string) string {
	var lines []string
	far := -1
	for r.at++; r.at < len(r.lines); r.at++ {
		line := strings.TrimRight(r.lines[r.at], "\r")
		says := strings.TrimLeft(line, " ")
		if says == "" {
			lines = append(lines, "")
			continue
		}
		at := len(line) - len(says)
		if at <= in {
			break
		}
		if far < 0 {
			far = at
		}
		if at < far {
			r.fail("this is less far in than the text's first line")
		}
		lines = append(lines, line[far:])
	}
	all := strings.TrimRight(strings.Join(lines, "\n"), "\n")
	if kind == "|" && all != "" {
		all += "\n"
	}
	return all
}

var (
	yamlQuoted  = regexp.MustCompile(`^(?:"([^"\\]*)"|'([^']*)')(?: +#.*)?$`)
	yamlComment = regexp.MustCompile(` +#.*$`)
)

func (r *yamlReader) inline(says string) any {
	if m := yamlQuoted.FindStringSubmatch(says); m != nil {
		return m[1] + m[2]
	}
	says = yamlComment.ReplaceAllString(says, "")
	if strings.HasPrefix(says, "[") {
		if !strings.HasSuffix(says, "]") || strings.ContainsAny(says[1:], "[{") {
			r.fail("a list this does not read: %s", says)
		}
		values := []any{}
		if inside := strings.TrimSpace(says[1 : len(says)-1]); inside != "" {
			for _, one := range strings.Split(inside, ",") {
				values = append(values, r.inline(strings.TrimSpace(one)))
			}
		}
		return values
	}
	// What these begin means something else in YAML.
	if says == "" || strings.ContainsRune("&*!%@`{}]|>\"',?", rune(says[0])) || strings.Contains(says, ": ") || strings.HasSuffix(says, ":") {
		r.fail("a value this does not read: %s", says)
	}
	return says
}

// yamlAt returns what is under these keys, nil when nothing is.
func yamlAt(value any, keys ...string) any {
	for _, key := range keys {
		mapping, _ := value.(map[string]any)
		value = mapping[key]
	}
	return value
}

// yamlText is the value under these keys, "" when there is none.
func yamlText(value any, keys ...string) string {
	text, _ := yamlAt(value, keys...).(string)
	return text
}

func TestTheYAMLReader(t *testing.T) {
	t.Parallel()
	type m = map[string]any
	for text, want := range map[string]any{
		"a: b\n":                                             m{"a": "b"},
		"# x\na: b # y\n\nc:\nd: 'e # f'":                    m{"a": "b", "c": nil, "d": "e # f"},
		"a:\n  b:\n    c: \"d: e\"\nf: g":                    m{"a": m{"b": m{"c": "d: e"}}, "f": "g"},
		"a: [\"v*\", b, 'c/**']\nd: []":                      m{"a": []any{"v*", "b", "c/**"}, "d": []any{}},
		"a:\n  - b\n  - c: d\n    e: f\n  -\n    g: h\ni: j": m{"a": []any{"b", m{"c": "d", "e": "f"}, m{"g": "h"}}, "i": "j"},
		"a:\n- b\n- c\nd: e":                                 m{"a": []any{"b", "c"}, "d": "e"},
		"a: |\n  b: c\n\n    # d\n  e\nf: |-\n  g\n":         m{"a": "b: c\n\n  # d\ne\n", "f": "g"},
		"- a: |\n    b\n  c: d\n- e":                         []any{m{"a": "b\n", "c": "d"}, "e"},
		"a: ${{ b.c || d.e }}\nf: x@v4\ng: 8080:8080":        m{"a": "${{ b.c || d.e }}", "f": "x@v4", "g": "8080:8080"},
	} {
		if got, err := readYAML(text); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q is read as %v (%v), want %v", text, got, err, want)
		}
	}
	for _, text := range []string{
		"a: b\na: c", "a: &x b", "a: *x", "a: >\n  b", "a: {b: c}", "a:\n\t- b", "a: b\n  c: d", "a: b\n  c",
		"a: \"b\\n\"", "a: b: c", "a:\n    b: c\n  d: e", "a: [b, [c]]", "a: [b,\n  c]", "a: !x b", "just words", "a: |+\n  b",
		"a:\n  - b\n    - c",
	} {
		if got, err := readYAML(text); err == nil {
			t.Errorf("%q is read as %v, and this reader does not know what it means", text, got)
		}
	}
}

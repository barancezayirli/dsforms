package twentytest

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// How Twenty is asked: its filters with their faults, its pages, and its list of fields.

// list answers a look for records.
func (tw *Twenty) list(kind string, r Request) (any, *refusal) {
	for name, values := range r.Query {
		if !slices.Contains([]string{"filter", "limit", "order_by", "starting_after", "depth"}, name) || len(values) != 1 {
			return nil, tw.untried("%s=%q in a look for %s", name, values, kind)
		}
	}
	found := slices.Clone(tw.records[kind])
	filter := r.Query.Get("filter")
	if strings.ContainsRune(filter, 0) {
		return nil, invalidData()
	}
	is, no := tw.filter(kind, filter)
	if no != nil {
		return nil, no
	}
	deleted := strings.Contains(filter, "deletedAt[")
	found = slices.DeleteFunc(found, func(r Record) bool { return r["deletedAt"] != nil && !deleted || !is(r) })

	byAge := func(a, b Record) int {
		return cmp.Or(strings.Compare(a.Text("createdAt"), b.Text("createdAt")), strings.Compare(a.ID(), b.ID()))
	}
	switch order := r.Query.Get("order_by"); order {
	case "createdAt[AscNullsFirst]":
		slices.SortFunc(found, byAge)
	case "": // by nothing that means anything: the newest first shows whoever counts on their age
		slices.SortFunc(found, func(a, b Record) int { return byAge(b, a) })
	default:
		return nil, tw.untried("order_by=%s", order)
	}
	total := len(found)

	limit := 60
	if asked := r.Query.Get("limit"); asked != "" {
		n, err := strconv.Atoi(asked)
		if err != nil || n < 0 {
			return nil, bad("limit '%s' is invalid. Should be an integer", asked)
		}
		limit = min(n, 200)
	}
	if after := r.Query.Get("starting_after"); after != "" {
		if r.Query.Get("order_by") == "" {
			return nil, tw.untried("a next page without order_by")
		}
		at := slices.IndexFunc(found, func(r Record) bool { return cursor(r) == after })
		if at < 0 {
			return nil, tw.untried("starting_after=%s, which is no endCursor of this look", after)
		}
		if tw.is == Today {
			at++ // the old one gives the last of the page before once more
		}
		found = found[at:]
	}
	more := len(found) > limit
	found = found[:min(limit, len(found))]
	page := map[string]any{"startCursor": nil, "endCursor": nil, "hasNextPage": more, "hasPreviousPage": r.Query.Has("starting_after")}
	shown := make([]Record, len(found))
	for i, r := range found {
		shown[i] = tw.shown(kind, r)
		page["endCursor"] = cursor(r)
	}
	if len(found) > 0 {
		page["startCursor"] = cursor(found[0])
	}
	return map[string]any{"data": map[string]any{kind: shown}, "totalCount": total, "pageInfo": page}, nil
}

func cursor(r Record) string {
	text, err := json.Marshal([]string{r.Text("createdAt"), r.ID()})
	if err != nil {
		panic(err)
	}
	return base64.RawStdEncoding.EncodeToString(text)
}

var condition = regexp.MustCompile(`^([\w.]+)\[(\w+)\]:(.*)$`)

// filter reads one as Twenty does. A value in quotes can't have the same quotes in it, since
// nothing escapes them, and the old one counts the brackets in a value too.
func (tw *Twenty) filter(kind, text string) (func(Record) bool, *refusal) {
	if text == "" {
		return func(Record) bool { return true }, nil
	}
	parts, open := split(text)
	if tw.is == Old {
		open = strings.Count(text, "(") - strings.Count(text, ")")
	}
	switch {
	case open > 0:
		return nil, bad("'filter' invalid. %d close bracket is missing in the query", open)
	case open < 0:
		return nil, bad("'filter' invalid. %d open bracket is missing in the query", -open)
	}
	var all []func(Record) bool
	for _, part := range parts {
		inner, isOr := strings.CutPrefix(part, "or(")
		if !isOr {
			inner, _ = strings.CutPrefix(part, "and(")
		}
		if inner != part && strings.HasSuffix(inner, ")") {
			var any []func(Record) bool
			each, _ := split(strings.TrimSuffix(inner, ")"))
			for _, one := range each {
				is, no := tw.condition(kind, one)
				if no != nil {
					return nil, no
				}
				any = append(any, is)
			}
			all = append(all, func(r Record) bool {
				holds := func(is func(Record) bool) bool { return is(r) }
				if isOr {
					return slices.ContainsFunc(any, holds)
				}
				return !slices.ContainsFunc(any, func(is func(Record) bool) bool { return !is(r) })
			})
			continue
		}
		is, no := tw.condition(kind, part)
		if no != nil {
			return nil, no
		}
		all = append(all, is)
	}
	return func(r Record) bool {
		return !slices.ContainsFunc(all, func(is func(Record) bool) bool { return !is(r) })
	}, nil
}

// split parts a filter at its commas, but for those in quotes and in brackets. open is how many
// brackets outside of quotes are not closed.
func split(text string) (parts []string, open int) {
	var quote rune
	from := 0
	for i, r := range text {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			open++
		case r == ')':
			open--
		case r == ',' && open <= 0:
			parts = append(parts, text[from:i])
			from = i + 1
		}
	}
	return append(parts, text[from:]), open
}

func (tw *Twenty) condition(kind, text string) (func(Record) bool, *refusal) {
	m := condition.FindStringSubmatch(text) // "." is no line break, so a value with one fails
	if m == nil {
		return nil, bad("'filter' invalid for '%s'. eg: price[gte]:10", text)
	}
	field, does, value := m[1], m[2], m[3]
	for _, quote := range []string{`"`, `'`} {
		if len(value) >= 2 && strings.HasPrefix(value, quote) && strings.HasSuffix(value, quote) {
			value = value[1 : len(value)-1]
			break
		}
	}
	tried := map[string][]string{
		People: {"emails.primaryEmail[eq]", "emails.primaryEmail[ilike]"}, Companies: {"name[eq]", "name[ilike]"},
		NoteTargets: {"noteId[eq]", "targetPersonId[eq]"},
	}
	switch what := field + "[" + does + "]"; {
	case what == "deletedAt[is]" && value == "NOT_NULL":
		return func(r Record) bool { return r["deletedAt"] != nil }, nil
	case what != "id[eq]" && !slices.Contains(tried[kind], what):
		return nil, tw.untried("the filter %s of %s", what, kind)
	case does == "ilike":
		if slashes := len(value) - len(strings.TrimRight(value, `\`)); slashes%2 == 1 {
			return nil, invalidData()
		}
		return func(r Record) bool { return like([]rune(r.Text(field)), []rune(value)) }, nil
	}
	return func(r Record) bool { return r.Text(field) == value }, nil
}

// like is ILIKE: "%" is any text, "_" any sign, "\" takes that from the next one, and capitals
// don't count, sign by sign.
func like(text, pattern []rune) bool {
	if len(pattern) == 0 {
		return len(text) == 0
	}
	switch p := pattern[0]; {
	case p == '%':
		for i := range len(text) + 1 {
			if like(text[i:], pattern[1:]) {
				return true
			}
		}
		return false
	case len(text) == 0:
		return false
	case p == '_':
		return like(text[1:], pattern[1:])
	case p == '\\' && len(pattern) > 1:
		pattern = pattern[1:]
	}
	return unicode.ToLower(text[0]) == unicode.ToLower(pattern[0]) && like(text[1:], pattern[1:])
}

// asksForFields is the one question for the fields that was tried and gives all of them.
var asksForFields = regexp.MustCompile(`^\{objects\(paging:\{first:200\}\)\{edges\{node\{([\w ]*)fieldsList\{([\w ]+)\}([\w ]*)\}\}\}\}$`)

var aroundSigns = regexp.MustCompile(`\s*([{}():,])\s*`)

// metadata is the list of fields. No right is asked for it, and it is not counted.
func (tw *Twenty) metadata(r Request) ([]byte, *refusal) {
	failed := func(code, message string) ([]byte, *refusal) {
		out, err := json.Marshal(map[string]any{"errors": []any{map[string]any{"message": message, "extensions": map[string]any{"code": code}}}})
		if err != nil {
			panic(err)
		}
		return out, nil
	}
	if r.Key == "" {
		return nil, tw.untried("/metadata without a key")
	}
	if _, no := tw.judge(r); no != nil {
		var said struct {
			Messages []string
			Error    string
		}
		if err := json.Unmarshal([]byte(no.body), &said); err != nil {
			panic(err)
		}
		code := "UNAUTHENTICATED"
		switch no.status {
		case http.StatusForbidden:
			code = "FORBIDDEN"
		case http.StatusBadRequest:
			code = "BAD_USER_INPUT"
		}
		return failed(code, said.Messages[0])
	}
	var asked struct{ Query string }
	if err := json.Unmarshal([]byte(r.Body), &asked); err != nil {
		return nil, tw.untried("/metadata with a body that is no JSON: %v", err)
	}
	query := aroundSigns.ReplaceAllString(strings.TrimSpace(asked.Query), "$1")
	m := asksForFields.FindStringSubmatch(strings.TrimPrefix(query, "query"))
	if m == nil {
		return nil, tw.untried("this question to /metadata: %s", asked.Query)
	}
	ofObject, ofField := strings.Fields(m[1]+" "+m[3]), strings.Fields(m[2])
	const twentys, theirs = "00000000-0000-4000-8000-00000000aaaa", "00000000-0000-4000-8000-00000000bbbb"
	var nodes []any
	for i, object := range []string{"company", "person", "note"} {
		fields := []Field{{Name: "name", Label: "Name", Type: "TEXT"}, {Name: object + "Only", Label: "Of a " + object, Type: "TEXT"}}
		if object == "person" {
			fields = tw.fields
		}
		var list []any
		for j, f := range fields {
			app := twentys
			if f.own {
				app = theirs
			}
			all := map[string]any{"id": tw.fieldID(i, j), "name": f.Name, "label": f.Label, "type": f.Type, "isActive": !f.Off,
				"isSystem": f.Name == "id", "isNullable": true, "isUnique": false, "options": nil, "applicationId": app}
			if tw.is == Old {
				all["isCustom"] = f.own
			}
			one, unknown := only(all, ofField)
			if unknown != "" {
				return failed("GRAPHQL_VALIDATION_FAILED", `Cannot query field "`+unknown+`" on type "Field".`)
			}
			list = append(list, one)
		}
		node, unknown := only(map[string]any{"id": tw.fieldID(i, 999), "nameSingular": object, "applicationId": twentys}, ofObject)
		if unknown != "" {
			return nil, tw.untried("%s of an object", unknown)
		}
		node["fieldsList"] = list
		nodes = append(nodes, map[string]any{"node": node})
	}
	out, err := json.Marshal(map[string]any{"data": map[string]any{"objects": map[string]any{"edges": nodes}}})
	if err != nil {
		panic(err)
	}
	return out, nil
}

func (tw *Twenty) fieldID(object, field int) string {
	return "00000000-0000-4000-9000-" + strconv.Itoa(100000000000+object*1000+field)
}

// only are the values that were asked for, or the name of one that there is not.
func only(all map[string]any, names []string) (out map[string]any, unknown string) {
	out = map[string]any{}
	for _, name := range names {
		value, ok := all[name]
		if !ok {
			return nil, name
		}
		out[name] = value
	}
	return out, ""
}

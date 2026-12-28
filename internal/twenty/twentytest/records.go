package twentytest

import (
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
)

// What Twenty takes into its records, refuses, and finds twice.

// create makes a record, or refuses it. by is nil for a colleague, who may do anything.
func (tw *Twenty) create(kind string, sent Record, by *key) (Record, *refusal) {
	made := empty(kind, tw.is)
	tw.made++
	id := fmt.Sprintf("00000000-0000-4000-8000-%012d", tw.made)
	if given, ok := sent["id"]; ok {
		id, _ = given.(string)
		if parsed, err := uuid.Parse(id); err != nil || parsed == uuid.Nil {
			return nil, coded(http.StatusBadRequest, "INVALID_QUERY_INPUT", fmt.Sprintf("Value %q is not a valid UUID", id))
		}
	}
	made["id"], made["createdAt"] = id, tw.now()
	if no := tw.write(kind, made, sent, by); no != nil {
		return nil, no
	}
	tw.records[kind] = append(tw.records[kind], made)
	return made, nil
}

// empty is a record that nothing was sent for.
func empty(kind string, is Version) Record {
	r := Record{"id": "", "createdAt": "", "updatedAt": "", "deletedAt": nil}
	switch kind {
	case People:
		emails, phones := map[string]any{"primaryEmail": "", "additionalEmails": []any{}}, noPhone(is)
		r["name"] = map[string]any{"firstName": "", "lastName": ""}
		r["emails"], r["phones"], r["jobTitle"], r["companyId"] = emails, phones, "", nil
		if is == Today {
			emails["categories"] = nil
		} else {
			r["city"] = ""
		}
	case Companies:
		r["name"] = ""
	case Notes:
		r["title"], r["bodyV2"] = "", map[string]any{"blocknote": nil, "markdown": nil}
	case NoteTargets:
		r["noteId"], r["targetPersonId"] = nil, nil
	}
	return r
}

func noPhone(is Version) map[string]any {
	none := map[string]any{"primaryPhoneNumber": "", "primaryPhoneCountryCode": "", "primaryPhoneCallingCode": "", "additionalPhones": []any{}}
	if is == Today {
		none["primaryPhoneCategory"] = nil
	}
	return none
}

// write puts what was sent into a record, and nothing else. All of it is judged first.
func (tw *Twenty) write(kind string, into, sent Record, by *key) *refusal {
	next := maps.Clone(into)
	for _, name := range slices.Sorted(maps.Keys(sent)) {
		value := sent[name]
		var no *refusal
		switch {
		case name == "id":
		case kind == People && name == "name":
			next[name], no = tw.name(into, value)
		case kind == People && name == "emails":
			next[name], no = tw.emails(into, value)
		case kind == People && name == "companyId":
			no = tw.companyID(value, by)
			next[name] = value
		case kind == People:
			next[name], no = tw.field(into, name, value)
		case kind == Companies && name == "name", kind == Notes && name == "title":
			if _, ok := value.(string); !ok {
				no = tw.untried("%s.%s = %v", kind, name, value)
			}
			next[name] = value
		case kind == Notes && name == "bodyV2":
			next[name], no = tw.noteBody(value)
		case kind == NoteTargets && (name == "noteId" || name == "targetPersonId"):
			no = tw.linked(name, value, by)
			next[name] = value
		case kind == Companies || kind == NoteTargets && name == "targetCompanyId":
			no = tw.untried("%s.%s", kind, name)
		default:
			no = bad("Object %s doesn't have any \"%s\" field.", kinds[kind].one, name)
		}
		if no != nil {
			return no
		}
	}
	if kind == NoteTargets && (next["noteId"] == nil || next["targetPersonId"] == nil) {
		return tw.untried("a link without a note or a person")
	}
	if no := tw.unique(kind, into, next); no != nil {
		return no
	}
	next["updatedAt"] = tw.now()
	maps.Copy(into, next)
	return nil
}

// unique refuses what is there already. Of a kind each id is there once, deleted or not. A live
// person's address is too, and on the old one a deleted person's; today's has each note linked
// to a person once.
func (tw *Twenty) unique(kind string, was, next Record) *refusal {
	one := kinds[kind].one
	for _, r := range tw.records[kind] {
		if same(r, was) {
			continue
		}
		live := r["deletedAt"] == nil
		switch address := next.Text("emails.primaryEmail"); {
		case r.ID() == was.ID():
			return tw.duplicate(one + "." + one + "_pkey")
		case kind == People && address != "" && r.Text("emails.primaryEmail") == address && (live || tw.is == Old):
			return tw.duplicate("person.IDX_UNIQUE_of_a_test")
		case kind == NoteTargets && tw.is == Today && live && r["noteId"] == next["noteId"] && r["targetPersonId"] == next["targetPersonId"]:
			return tw.duplicate("noteTarget.IDX_UNIQUE_of_a_test")
		}
	}
	return nil
}

// same says whether two are the one record, and not two that look alike.
func same(a, b Record) bool { return reflect.ValueOf(a).Pointer() == reflect.ValueOf(b).Pointer() }

// upsert writes over what is there, and brings back what was deleted: by its id on both, by its
// address on the old one alone.
func (tw *Twenty) upsert(kind string, sent Record, by *key) (Record, *refusal) {
	if kind != People {
		return nil, tw.untried("an upsert into %s, which would write over a colleague's change", kind)
	}
	address := strings.ToLower(sent.Text("emails.primaryEmail"))
	var byID, byAddress Record
	for _, r := range tw.records[People] {
		if id := sent.ID(); id != "" && r.ID() == id {
			byID = r
		}
		if live := r["deletedAt"] == nil; address != "" && r.Text("emails.primaryEmail") == address && (live || tw.is == Old) && (byAddress == nil || live) {
			byAddress = r
		}
	}
	if byID != nil && byAddress != nil && !same(byID, byAddress) {
		return nil, tw.untried("an upsert with the id of one person and the address of another")
	}
	found := byID
	if found == nil {
		found = byAddress
	}
	if found == nil {
		return tw.create(kind, sent, by)
	}
	if no := tw.write(kind, found, sent, by); no != nil {
		return nil, no
	}
	found["deletedAt"] = nil
	return found, nil
}

// parts are the parts of a value that has some, laid over what was there.
func (tw *Twenty) parts(field string, was, value any, known ...string) (map[string]any, *refusal) {
	sent, ok := value.(map[string]any)
	if !ok {
		if text, isText := value.(string); isText && tw.is == Old {
			return nil, bad("Invalid object value '%s' for field \"%s\"", text, field)
		} else if isText {
			return nil, bad("Invalid object value '%s' for field \"%s\". Expected an object with sub-fields: %s.", text, field, strings.Join(known, ", "))
		}
		return nil, tw.untried("%s = %v", field, value)
	}
	out := map[string]any{}
	if before, ok := was.(map[string]any); ok {
		maps.Copy(out, before)
	}
	for part, v := range sent {
		if !slices.Contains(known, part) {
			return nil, tw.untried("%s.%s", field, part)
		}
		out[part] = v
	}
	return out, nil
}

func (tw *Twenty) name(was Record, value any) (any, *refusal) {
	next, no := tw.parts("name", was["name"], value, "firstName", "lastName")
	for part, v := range next {
		if _, ok := v.(string); !ok {
			return nil, tw.untried("name.%s = %v", part, v)
		}
	}
	return next, no
}

func (tw *Twenty) emails(was Record, value any) (any, *refusal) {
	next, no := tw.parts("emails", was["emails"], value, "primaryEmail", "additionalEmails", "categories")
	if no != nil {
		return nil, no
	}
	if sent, _ := value.(map[string]any); !has(sent, "primaryEmail") {
		return nil, tw.untried("emails without primaryEmail")
	}
	address, ok := next["primaryEmail"].(string)
	if !ok && next["primaryEmail"] != nil {
		return nil, tw.untried("emails.primaryEmail = %v", next["primaryEmail"])
	}
	if tw.is == Today && address != "" && !anAddress(address) {
		return nil, bad("Invalid string value '%s' for email field \"emails.primaryEmail\"", address)
	}
	next["primaryEmail"] = strings.ToLower(address)
	return next, nil
}

func has(m map[string]any, name string) bool { _, ok := m[name]; return ok }

// anAddress is what today's Twenty takes for an address, as far as it was tried: no blanks,
// quotes, signs that turn the direction or second "@", 64 letters before it, and 63 between dots.
func anAddress(s string) bool {
	before, after, ok := strings.Cut(s, "@")
	long := func(label string) bool { return len(label) > 63 }
	return ok && before != "" && after != "" && len(before) <= 64 && !slices.ContainsFunc(strings.Split(after, "."), long) && !strings.Contains(after, "@") &&
		!strings.ContainsFunc(s, func(r rune) bool {
			return unicode.IsSpace(r) || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || strings.ContainsRune(`"<>`, r)
		})
}

// field is any other field of a person.
func (tw *Twenty) field(was Record, name string, value any) (any, *refusal) {
	i := slices.IndexFunc(tw.fields, func(f Field) bool { return f.Name == name })
	if i < 0 {
		return nil, bad("Object person doesn't have any \"%s\" field.", name)
	}
	switch f := tw.fields[i]; f.Type { // one that is switched off takes it too
	case "TEXT":
		if text, ok := value.(string); ok || value == nil {
			return text, nil
		}
		return nil, bad("Invalid string value %v for text field \"%s\"", value, name)
	case "PHONES":
		return tw.phones(was, name, value)
	default:
		return nil, tw.untried("a value for %s, of the kind %s", name, f.Type)
	}
}

func (tw *Twenty) phones(was Record, name string, value any) (any, *refusal) {
	before := was[name]
	if before == nil {
		before = noPhone(tw.is)
	}
	next, no := tw.parts(name, before, value, "primaryPhoneNumber", "primaryPhoneCountryCode", "primaryPhoneCallingCode", "additionalPhones", "primaryPhoneCategory")
	if no != nil {
		return nil, no
	}
	sent, _ := value.(map[string]any)
	if len(sent) != 1 || !has(sent, "primaryPhoneNumber") {
		return nil, tw.untried("%s with other parts than primaryPhoneNumber: %v", name, value)
	}
	typed, ok := sent["primaryPhoneNumber"].(string)
	if !ok || typed == "" {
		return nil, tw.untried("%s.primaryPhoneNumber = %v", name, sent["primaryPhoneNumber"])
	}
	number := typed
	if at := strings.IndexFunc(typed, unicode.IsLetter); at > 0 && tw.is == Old {
		number = typed[:at] // and the rest is gone, without a word
	}
	digits := strings.NewReplacer(" ", "", "-", "", ".", "", "(", "", ")", "").Replace(number)
	invalid := coded(http.StatusBadRequest, "INVALID_PHONE_NUMBER", "Provided phone number is invalid "+typed)
	if tw.refused[typed] || tw.refused[digits] || !strings.HasPrefix(digits, "+") || strings.ContainsFunc(digits[1:], func(r rune) bool { return r < '0' || r > '9' }) {
		return nil, invalid
	}
	for calling, c := range map[string]struct {
		country string
		length  int
	}{"+31": {"NL", 9}, "+1": {"US", 10}} {
		rest, ok := strings.CutPrefix(digits, calling)
		if !ok {
			continue
		}
		if len(rest) != c.length {
			return nil, invalid
		}
		next["primaryPhoneNumber"], next["primaryPhoneCallingCode"], next["primaryPhoneCountryCode"] = rest, calling, c.country
		return next, nil
	}
	if len(digits) > 16 {
		return nil, invalid
	}
	return nil, tw.untried("a phone number of another country than +31 and +1: %s", typed)
}

// missing is a record that is pointed to and isn't there. A deleted one is.
func (tw *Twenty) missing(table string) *refusal {
	if tw.is == Old {
		return invalidData()
	}
	return bad("insert or update on table \"%s\" violates foreign key constraint \"FK_of_a_test\"", table)
}

// unseen is a record that is pointed to by a key that may not see it, which the old one takes.
func (tw *Twenty) unseen(kind string, by *key) bool {
	return by != nil && !by.may["see "+kind] && tw.is == Today
}

func (tw *Twenty) companyID(value any, by *key) *refusal {
	id, ok := value.(string)
	switch {
	case value == nil:
		return nil
	case !ok || id == "":
		return tw.untried("companyId = %v", value)
	case tw.unseen(Companies, by):
		return notReadable()
	case tw.find(Companies, id) == nil:
		return tw.missing("person")
	}
	return nil
}

func notReadable() *refusal {
	return coded(http.StatusBadRequest, "RLS_VALIDATION_FAILED", "Relation target record is not readable by your current role")
}

// NotReadable is what today's Twenty says of a record that is pointed to and that the key may
// not see, for Before.
var NotReadable = Page(http.StatusBadRequest, "application/json; charset=utf-8", notReadable().body)

func (tw *Twenty) linked(name string, value any, by *key) *refusal {
	kind := map[string]string{"noteId": Notes, "targetPersonId": People}[name]
	id, ok := value.(string)
	switch {
	case !ok || id == "":
		return tw.untried("noteTargets.%s = %v", name, value)
	case tw.unseen(kind, by):
		return notReadable()
	case tw.find(kind, id) == nil:
		return tw.missing("noteTarget")
	}
	return nil
}

func (tw *Twenty) noteBody(value any) (any, *refusal) {
	sent, ok := value.(map[string]any)
	text, isText := sent["blocknote"].(string)
	switch {
	case ok && has(sent, "markdown"):
		return nil, tw.untried("a note in markdown that stays as it was typed: links, lists and HTML in it are changed")
	case !ok || !isText || len(sent) != 1:
		return nil, tw.untried("bodyV2 = %v", value)
	}
	if _, err := paragraphs(text); err != nil {
		return nil, tw.untried("a note like this: %v", err)
	}
	return map[string]any{"blocknote": text, "markdown": nil}, nil
}

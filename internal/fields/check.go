package fields

import (
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
)

// UsualTrap is the name of the field that people don't see, until somebody renames it.
const UsualTrap = "_honeypot"

// SentKey is the hidden field with the key of one filled-in ready-made form: the same key with the
// same words at the same form is one message.
const SentKey = "_sent"

// Own are the names that a post is read by the program itself: never a field of a message.
//
// _subject is here without being implemented anywhere, deliberately. The README advertised it as
// a custom notification subject for five months and nothing ever read it, so live forms may still
// be posting one, which must not start showing up as an ordinary field. It stays unimplemented:
// the value would come from an anonymous submitter, who would then write the subject line of mail
// arriving in the owner's inbox.
var Own = map[string]bool{UsualTrap: true, "_redirect": true, "_subject": true, SentKey: true}

// What can be wrong with a list and a trap that somebody wants to save.
const (
	NoName      Why = "Type a name."
	SameName    Why = "There is already a field with this name."
	NameOneLine Why = "A name has to be one line."
	OwnName     Why = "The form uses this name itself."
	TrapsName   Why = "This is the name of the trap field."
	TooMany     Why = "A form can have 50 fields."
	NoRows      Why = "Choose at least one field."
	RealName    Why = "Real messages have a field with this name."
	LongName    Why = "At most 200 characters."
	EmailsKind  Why = "The field email needs the kind Email or Text."
)

// MostOfAName is how many characters the name of a field or of the trap can have.
const MostOfAName = 200

// holdsAddress are the kinds that take an address, which a field named email has to: see judge.
var holdsAddress = []Kind{Text, Email, Long}

// Mistakes is what is wrong with what somebody wants to save.
type Mistakes struct {
	Any  bool  // any field was chosen, so the rows stop nothing
	Rows []Why // one for each of Rules.List, in its order, "" where nothing is wrong
	List Why   // of the list as a whole
	Trap Why
}

// Refused says that nothing is to be saved.
func (m Mistakes) Refused() bool {
	return m.Trap != "" || !m.Any && (m.List != "" || m.wrongRows())
}

// KeepStored says that the rows are not to take the place of the list that is stored: any field
// was chosen, and they have mistakes.
func (m Mistakes) KeepStored() bool { return m.Any && m.wrongRows() }

func (m Mistakes) wrongRows() bool {
	return slices.ContainsFunc(m.Rows, func(w Why) bool { return w != "" })
}

// Error names no field: a name is what somebody typed.
func (m Mistakes) Error() string { return "the fields and the trap can't be saved as they are" }

// Check says what is wrong with rules and the name of a trap, both without blanks around their
// names. trapFilledIn says that accepted messages of the form have filled in a field of the trap's
// name.
func Check(rules Rules, trap string, trapFilledIn bool) Mistakes {
	m := Mistakes{Any: rules.Any, Rows: make([]Why, len(rules.List)), Trap: checkTrap(trap, trapFilledIn)}
	if len(rules.List) == 0 {
		m.List = NoRows
	}
	seen := map[string]bool{}
	for i, f := range rules.List {
		key := folded(f.Name)
		switch {
		case i >= Most:
			m.Rows[i] = TooMany
		case sender.Blank(f.Name):
			m.Rows[i] = NoName
		case strings.ContainsAny(f.Name, lineBreaks):
			m.Rows[i] = NameOneLine
		case utf8.RuneCountInString(f.Name) > MostOfAName:
			m.Rows[i] = LongName
		case Own[key]:
			m.Rows[i] = OwnName
		case key == folded(trap):
			m.Rows[i] = TrapsName
		case seen[key]:
			m.Rows[i] = SameName
		case !slices.Contains(Kinds, f.Kind):
			m.Rows[i] = ofNoKind
		case key == "email" && !slices.Contains(holdsAddress, f.Kind):
			m.Rows[i] = EmailsKind
		}
		seen[key] = true
	}
	return m
}

// peopleFill are names that forms usually have, which a trap can't have: every real message
// would be thrown away unseen.
var peopleFill = []string{"name", "email", "message"}

func checkTrap(trap string, filledIn bool) Why {
	key := folded(trap)
	switch {
	case sender.Blank(trap):
		return NoName
	case strings.ContainsAny(trap, lineBreaks):
		return NameOneLine
	case utf8.RuneCountInString(trap) > MostOfAName:
		return LongName
	case Own[key] && key != UsualTrap:
		return OwnName
	case slices.Contains(peopleFill, key) || filledIn:
		return RealName
	}
	return ""
}

// Lacking are the required fields, by the owner's names and in their order, that a message does
// not have at all. A form that accepts any field lacks none.
func (r Rules) Lacking(data map[string]string) (names []string) {
	if r.Any {
		return nil
	}
	for _, f := range r.List {
		if f.Required && !slices.ContainsFunc(slices.Collect(maps.Keys(data)), func(k string) bool { return Same(k, f.Name) }) {
			names = append(names, f.Name)
		}
	}
	return names
}

// Same says that two names are one field to Judge.
func Same(a, b string) bool { return folded(a) == folded(b) }

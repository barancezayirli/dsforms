package setup

import (
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
)

// What an agent asks a form to be, and what it may not change once the form has messages
// (design E11 of phase 5): it may only add there.

// Refused is why nothing is changed: every mistake, in its order.
type Refused []Mistake

// Error are the sentences, each once.
func (r Refused) Error() string {
	var all []string
	for _, one := range r {
		if !slices.Contains(all, one.Text) {
			all = append(all, one.Text)
		}
	}
	return strings.Join(all, " ")
}

// The sections of a form where a person changes what an agent can't, as Mistake.Field names them
// on a form with messages.
const (
	InBasics  = "edit"
	InFields  = "fields"
	InSpam    = "spam"
	InReady   = "ready"
	InFreebie = "freebie"
	InList    = "after"
)

const (
	nameStays      = "This form has messages, so an agent can't rename it."                                                                                                          // not drawn
	fieldsStay     = "This form has messages, so an agent can only add fields that are not required to it."                                                                          // not drawn
	filterStays    = "This form has messages, so an agent can't change its spam filter."                                                                                             // not drawn
	onlyLong       = "This form has messages and takes only its own fields, so an agent adds only a field of the kind long that is not required and not named for an email address." // not drawn
	wordsStay      = "This form has messages, so an agent writes only the texts and colours that nobody chose yet."                                                                  // not drawn
	notYours       = "An agent takes back only an action of its own that waits."                                                                                                     // not drawn
	noSuchColours  = "The colours are light, dark or visitor."                                                                                                                       // not drawn
	noSuchStrength = "The spam filter is a number from 1 to 20, or 0 for the usual one."                                                                                             // not drawn
)

// Asked is what an agent asks a form to have. nil leaves what it has.
type Asked struct {
	Name, Title, Button, Thanks, Colours, Trap *string
	Threshold                                  *int
	OnlyChosen                                 *bool
	Fields                                     []fields.Field
}

// Shape is what an agent can set of a form.
type Shape struct {
	Form  store.Form
	Rules fields.Rules
}

// Nothing says that nothing is asked: an empty list and empty colours ask for nothing.
func (a Asked) Nothing() bool {
	return a.Name == nil && a.Title == nil && a.Button == nil && a.Thanks == nil && a.Trap == nil && a.Threshold == nil &&
		a.OnlyChosen == nil && len(a.Fields) == 0 && (a.Colours == nil || *a.Colours == "")
}

// NoAddressField says that no message of these rules can have the address of who wrote it. Of a
// form that takes any field nobody knows.
func NoAddressField(r fields.Rules) bool {
	return !r.Any && !slices.ContainsFunc(r.List, func(f fields.Field) bool { return f.Kind == fields.Email || sender.NamedAddress(f.Name) })
}

// NewShape is that of a form before it is made.
func NewShape() Shape {
	return Shape{store.Form{Trap: fields.UsualTrap}, fields.Rules{Any: true}}
}

// Agent is a form as it is after what an agent asks, or everything that stops it. was is the form
// as it is, hasMessages whether it has or ever had one.
//
// A list that an agent gives counts: of a form that never had messages it is all that is taken,
// unless the agent says otherwise, and then the list would do nothing and is refused. An empty
// list asks for nothing.
func (r Rules) Agent(was Shape, hasMessages bool, asked Asked) (Shape, []Mistake) {
	listed := len(asked.Fields) > 0
	if listed && asked.OnlyChosen != nil && !*asked.OnlyChosen {
		return was, []Mistake{{"only_these_fields", listInert}}
	}
	is := was
	is.Rules.List = slices.Clone(was.Rules.List)
	var wrong []Mistake
	set := func(to *string, typed *string) {
		if typed != nil {
			*to = *typed
		}
	}
	set(&is.Form.Name, asked.Name)
	set(&is.Form.ReadyTitle, asked.Title)
	set(&is.Form.ReadyButton, asked.Button)
	set(&is.Form.ReadyThanks, asked.Thanks)
	name := is.Form.Name // one that is refused, however long, is not looked through for addresses
	// A name that stays is not asked again. A new form has none, so it is always asked then.
	if asked.Name != nil && (is.Form.Name != was.Form.Name || was.Form.Name == "") {
		_, found, _ := r.Basics(store.Form{Name: is.Form.Name}, nil, nil) // nothing is read, so no error
		if wrong = append(wrong, found...); len(found) > 0 {
			name = was.Form.Name
		}
	}

	words, found := Ready(store.Form{ReadyTitle: is.Form.ReadyTitle, ReadyButton: is.Form.ReadyButton, ReadyThanks: is.Form.ReadyThanks})
	wrong = append(wrong, found...)
	is.Form.ReadyTitle, is.Form.ReadyButton, is.Form.ReadyThanks = words.ReadyTitle, words.ReadyButton, words.ReadyThanks
	if asked.Colours != nil && *asked.Colours != "" {
		chosen, _ := Ready(store.Form{ReadyColours: *asked.Colours})
		if chosen.ReadyColours == "" {
			wrong = append(wrong, Mistake{"colours", noSuchColours})
		} else {
			is.Form.ReadyColours = chosen.ReadyColours
		}
	}
	if asked.Threshold != nil {
		if t := *asked.Threshold; t != 0 && (t < screen.MinThreshold || t > screen.MaxThreshold) {
			wrong = append(wrong, Mistake{"spam_threshold", noSuchStrength})
		} else {
			is.Form.SpamThreshold = t
		}
	}
	if asked.Trap != nil {
		is.Form.Trap = sender.TrimBlank(*asked.Trap)
	}
	if asked.OnlyChosen != nil {
		is.Rules.Any = !*asked.OnlyChosen
	} else if listed && !hasMessages {
		is.Rules.Any = false
	}
	if listed {
		is.Rules.List = slices.Clone(asked.Fields)
		for i := range is.Rules.List {
			is.Rules.List[i].Name = sender.TrimBlank(is.Rules.List[i].Name)
		}
	}

	// Only what the agent writes is held to have no address: what a person wrote may have one.
	var written []string
	for _, one := range [][2]string{{was.Form.Name, name}, {was.Form.ReadyTitle, is.Form.ReadyTitle},
		{was.Form.ReadyButton, is.Form.ReadyButton}, {was.Form.ReadyThanks, is.Form.ReadyThanks}, {was.Form.Trap, is.Form.Trap}} {
		if one[0] != one[1] {
			written = append(written, one[1])
		}
	}
	for _, f := range is.Rules.List {
		if !slices.ContainsFunc(was.Rules.List, func(o fields.Field) bool { return o.Name == f.Name }) {
			written = append(written, f.Name)
		}
	}
	wrong = append(wrong, NoAddressesAsTheyStand(written...)...)

	// The fields and the trap are judged whether or not only the chosen ones are accepted: what is
	// wrong would else be dropped without a word.
	if listed || asked.OnlyChosen != nil || asked.Trap != nil {
		judged := is.Rules
		judged.Any = false
		m := fields.Check(judged, is.Form.Trap, false)
		if len(judged.List) == 0 && is.Rules.Any {
			m.List = ""
		}
		for _, said := range append(m.Rows, m.List, m.Trap) {
			if said != "" {
				wrong = append(wrong, Mistake{InFields, string(said)})
			}
		}
	}
	if hasMessages {
		wrong = append(wrong, onlyAdds(was, is, listed)...)
	}
	return is, wrong
}

// stays says whether what a person chose, a text or the colours, would be another.
func stays(was, is string) bool { return was != "" && was != is }

// onlyAdds is what of a change could lose a message, or stands where a person's word stood.
// listed says that a list was given, which a form that takes any field has no use for.
func onlyAdds(was, is Shape, listed bool) (wrong []Mistake) {
	if was.Form.Name != is.Form.Name {
		wrong = append(wrong, Mistake{InBasics, nameStays})
	}
	list := was.Rules.List
	kept := len(is.Rules.List) >= len(list) && slices.Equal(is.Rules.List[:len(list)], list)
	var added []fields.Field
	if kept {
		added = is.Rules.List[len(list):]
	}
	if listed && was.Rules.Any {
		wrong = append(wrong, Mistake{InFields, takesAny})
	} else if !kept || slices.ContainsFunc(added, func(f fields.Field) bool { return f.Required }) || was.Rules.Any != is.Rules.Any || was.Form.Trap != is.Form.Trap {
		wrong = append(wrong, Mistake{InFields, fieldsStay})
	} else if !was.Rules.Any && slices.ContainsFunc(added, func(f fields.Field) bool { return !f.RefusesNothing() }) {
		// A field of another kind refuses what it can't read, and a message would be lost.
		wrong = append(wrong, Mistake{InFields, onlyLong})
	}
	if was.Form.SpamThreshold != is.Form.SpamThreshold {
		wrong = append(wrong, Mistake{InSpam, filterStays})
	}
	if stays(was.Form.ReadyTitle, is.Form.ReadyTitle) || stays(was.Form.ReadyButton, is.Form.ReadyButton) ||
		stays(was.Form.ReadyThanks, is.Form.ReadyThanks) || stays(was.Form.ReadyColours, is.Form.ReadyColours) {
		wrong = append(wrong, Mistake{InReady, wordsStay})
	}
	return wrong
}

// TrapRefused is what the store alone can see of a trap: that messages have filled in a field
// of its name.
func TrapRefused(m fields.Mistakes) Refused {
	return Refused{{InFields, string(m.Trap)}}
}

// Given is what set_freebie stores, where a form gives what was already: what a person turned
// on or set keeps its words, and an agent writes only those that are empty. A new link waits
// beside it under its own name.
func Given(was, asked store.Freebie) store.Freebie {
	if was.Empty() {
		return asked
	}
	if was.Subject != "" {
		asked.Subject = was.Subject
	}
	if was.Text != "" {
		asked.Text = was.Text
	}
	return asked
}

// MayTakeBack says whether the agent of this token may take this step out of its list.
func MayTakeBack(step store.Step, token string) []Mistake {
	if !step.Waits || token == "" || step.AddedToken != token {
		return []Mistake{{InList, notYours}}
	}
	return nil
}

package twenty

// A save: the person, their company, the note and its link. All that is made has an id from
// the message, so that a try after any failure finds what an earlier one left.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"

	"github.com/barancezayirli/formward/internal/sender"
)

// ids is the space of the ids that come from a message. It must never change: a run that is
// tried again would make everything twice.
var ids = uuid.MustParse("5d0a7a1e-6f43-4d0b-9a52-2f8f3c1b7e90")

// message is a Person as it is saved: without zero characters, which Twenty can't store.
type message struct {
	Person
	address      string // "" for none that can be read
	badAddress   bool   // the typed one can't be sent as an address
	refused      []bool // by the place in More
	noCompany    bool
	people       kind // people, read with the fields that More names
	idOf         func(of string) string
	newFirstName string
	newLastName  string
}

func clean(s string) string { return strings.ReplaceAll(s, "\x00", "") }

func (c *Client) read(p Person) *message {
	m := &message{Person: p, refused: make([]bool, len(p.More))}
	m.idOf = func(of string) string { return uuid.NewSHA1(ids, []byte(of+":"+p.Message)).String() }
	m.Title, m.Note = clean(p.Title), clean(p.Note)
	m.Name, m.Company = strings.TrimSpace(clean(p.Name)), strings.TrimSpace(clean(p.Company))
	m.Email = Typed{Label: clean(p.Email.Label), Text: clean(p.Email.Text)}
	m.More = slices.Clone(p.More)
	m.people = people
	for i := range m.More {
		m.people.also = append(m.people.also, m.More[i].Field.Name)
		m.More[i].Label, m.More[i].Text = clean(m.More[i].Label), clean(m.More[i].Text)
	}
	if typed := strings.TrimSpace(m.Email.Text); typed != "" {
		// Judged here: an older Twenty takes any text for an address.
		if address, err := sender.OneAddress(typed, c.open); err == nil {
			m.address = strings.ToLower(address)
		} else {
			m.badAddress = true
		}
	}
	first := strings.IndexFunc(m.Name, unicode.IsSpace)
	if first < 0 {
		m.newFirstName = m.Name
	} else {
		m.newFirstName, m.newLastName = m.Name[:first], strings.TrimSpace(m.Name[first:])
	}
	return m
}

// labels are those of what Twenty can't take, in the order of the form, the address first.
func (m *message) labels() (all []string) {
	if m.badAddress {
		all = append(all, m.Email.Label)
	}
	for i, refused := range m.refused {
		if refused {
			all = append(all, m.More[i].Label)
		}
	}
	return all
}

// saving is how long a save has in all, where ctx does not end it sooner: a step gives its try
// one minute. What is done by then stays, and the next try goes on.
const saving = 2 * time.Minute

// Save makes the person or finds them, fills what is empty, and adds the note. It may be called
// again after any failure: whatever is there already is found again.
//
// The saves of one connection are to run one after the other (T36): two at once that name the
// same new company each make it.
func (c *Client) Save(ctx context.Context, p Person) (Saved, error) {
	m := c.read(p)
	if m.Name == "" && m.address == "" {
		return Saved{}, ErrNobody
	}
	ctx, done := context.WithTimeout(ctx, saving)
	defer done()
	if err := c.save(ctx, m); err != nil {
		return Saved{}, shown(err)
	}
	return Saved{Refused: m.labels(), NoCompany: m.noCompany}, nil
}

func (c *Client) save(ctx context.Context, m *message) error {
	person, err := c.person(ctx, m)
	if err != nil || person == nil {
		return err
	}
	if err := c.fill(ctx, m, person); err != nil {
		return err
	}
	if err := c.company(ctx, m, person); err != nil {
		return err
	}
	return c.note(ctx, m, person.id())
}

// byAddress is the filter for the people of an address.
func byAddress(address string) string {
	return ilike("emails.primaryEmail", anySign.Replace(address))
}

func hasAddress(address string) func(record) bool {
	return func(r record) bool { return strings.ToLower(r.text("emails", "primaryEmail")) == address }
}

// deleted is the condition for those that somebody deleted.
const deleted = ",deletedAt[is]:NOT_NULL"

// person is who the message is from, found or made. It is nil, without an error, when a
// colleague deleted the contact that an earlier try made: the run is done.
func (c *Client) person(ctx context.Context, m *message) (record, error) {
	if m.address != "" {
		found, err := c.find(ctx, m.people, byAddress(m.address), hasAddress(m.address))
		if err != nil || found != nil {
			return found, err
		}
	}
	id := m.idOf("person")
	add := func() (record, error) {
		body := map[string]any{"id": id}
		if m.Name != "" {
			body["name"] = map[string]string{"firstName": m.newFirstName, "lastName": m.newLastName}
		}
		if m.address != "" {
			body["emails"] = map[string]string{"primaryEmail": m.address}
		}
		return c.create(ctx, m.people, body)
	}
	made, err := add()
	// Today's Twenty refuses some addresses that we can read.
	if errors.Is(err, errValue) && m.address != "" {
		m.address, m.badAddress = "", true
		if m.Name == "" {
			return nil, ErrNobody
		}
		made, err = add()
	}
	if !errors.Is(err, errTwice) {
		return made, err
	}
	// It is there already: by our id, or by the address, made meanwhile or deleted.
	if found, err := c.get(ctx, m.people, id); err != nil || found != nil {
		return found, err
	}
	if m.address != "" {
		if found, err := c.find(ctx, m.people, byAddress(m.address), hasAddress(m.address)); err != nil || found != nil {
			return found, err
		}
	}
	ours, err := c.find(ctx, m.people, `id[eq]:"`+id+`"`+deleted, func(r record) bool { return r.id() == id })
	if err != nil || ours != nil {
		return nil, err
	}
	if m.address != "" {
		old, err := c.find(ctx, m.people, byAddress(m.address)+deleted, hasAddress(m.address))
		if err != nil {
			return nil, err
		}
		if old != nil {
			// Only an older Twenty comes here, which has an address once. Nothing but the
			// address is sent: the old contact comes back as it was.
			return c.one(ctx, http.MethodPost, m.people, "create"+people.one, nil, url.Values{"upsert": {"true"}},
				map[string]any{"emails": map[string]string{"primaryEmail": m.address}})
		}
	}
	return nil, away{}
}

// change is one field of a person to fill, its place in More, or -1, and whether it is still
// empty in the person as they stand.
type change struct {
	field string
	value any
	place int
	empty func(record) bool
}

// write is the one way of writing into a person who is there: they are read again, and only
// what is still empty then is sent. Between that look and the PATCH a colleague can still
// write and be written over: Twenty has no "only if it is empty".
func (c *Client) write(ctx context.Context, m *message, id string, all []change) error {
	person, err := c.get(ctx, m.people, id)
	if err != nil {
		return err
	}
	if person == nil {
		return errGone
	}
	body := map[string]any{}
	for _, one := range all {
		if one.empty(person) {
			body[one.field] = one.value
		}
	}
	if len(body) == 0 {
		return nil
	}
	return c.change(ctx, m.people, id, body)
}

// isPhone says whether a text is a phone number as both versions keep it whole: an older one
// cuts off what follows a number, without a word.
func isPhone(text string) bool {
	rest, ok := strings.CutPrefix(text, "+")
	return ok && strings.Trim(rest, "0123456789 -.()") == "" && strings.ContainsAny(rest, "0123456789")
}

// empty says whether a field of a person holds nothing.
func empty(person record, f Field) bool {
	h := person[f.Name]
	if f.Type == phoneType {
		return strings.TrimSpace(h.parts["primaryPhoneNumber"]) == ""
	}
	return !h.other && h.parts == nil && strings.TrimSpace(h.text) == ""
}

func nameless(person record) bool {
	return strings.TrimSpace(person.text("name", "firstName")) == "" && strings.TrimSpace(person.text("name", "lastName")) == ""
}

// fill writes what the message has into what is empty, and nothing else.
func (c *Client) fill(ctx context.Context, m *message, person record) error {
	var all []change
	if m.Name != "" {
		all = append(all, change{"name", map[string]string{"firstName": m.newFirstName, "lastName": m.newLastName}, -1, nameless})
	}
	for i, more := range m.More {
		text := strings.TrimSpace(more.Text)
		if text == "" {
			continue
		}
		var value any = text
		if more.Field.Type == phoneType {
			if !isPhone(text) {
				m.refused[i] = true
				continue
			}
			value = map[string]string{"primaryPhoneNumber": text}
		}
		if !slices.ContainsFunc(all, func(one change) bool { return one.field == more.Field.Name }) {
			all = append(all, change{more.Field.Name, value, i, func(person record) bool { return empty(person, more.Field) }})
		}
	}
	// What is filled already needs no second look.
	all = slices.DeleteFunc(all, func(one change) bool { return !one.empty(person) })
	if len(all) == 0 {
		return nil
	}
	err := c.write(ctx, m, person.id(), all)
	if !refusesAValue(err) {
		return err
	}
	// Twenty does not say which one, so each goes by itself.
	for _, one := range all {
		err := c.write(ctx, m, person.id(), []change{one})
		switch {
		case refusesAValue(err) && one.place >= 0:
			m.refused[one.place] = true
		case err != nil:
			return err
		}
	}
	return nil
}

// refusesAValue: a value of a field of one's own that has to be its own is refused as a
// second one.
func refusesAValue(err error) bool { return errors.Is(err, errValue) || errors.Is(err, errTwice) }

// company links the person to the company that they typed, when they have none.
func (c *Client) company(ctx context.Context, m *message, person record) error {
	if m.Company == "" {
		return nil
	}
	// Twenty keeps the id of a company that was deleted.
	deletedOne := person.text("companyId")
	if deletedOne != "" {
		if theirs, err := c.get(ctx, companies, deletedOne); err != nil || theirs != nil {
			return err
		}
	}
	// Names are kept with their blanks, so the pattern allows for them.
	pattern := anySign.Replace(m.Company)
	filter := "or(" + ilike("name", pattern) + "," + ilike("name", pattern+" %") + "," + ilike("name", " %"+pattern+"%") + ")"
	company, err := c.find(ctx, companies, filter, func(r record) bool {
		return strings.EqualFold(strings.TrimSpace(r.text("name")), m.Company)
	})
	if errors.Is(err, errMany) {
		m.noCompany = true // it costs only the company
		return nil
	}
	if err != nil {
		return err
	}
	if company == nil {
		id := m.idOf("company")
		company, err = c.create(ctx, companies, map[string]string{"id": id, "name": m.Company})
		if errors.Is(err, errTwice) {
			// Ours, from an earlier try. Gone is a colleague's delete, and it is not linked.
			company, err = c.get(ctx, companies, id)
		}
		if err != nil || company == nil {
			return err
		}
	}
	// Still theirs to get: none, or the deleted one.
	without := func(person record) bool {
		id := person.text("companyId")
		return id == "" || id == deletedOne
	}
	return c.write(ctx, m, person.id(), []change{{"companyId", company.id(), -1, without}})
}

// note adds the message's note and links it to the person, once. A message without a text, of
// which all could be sent, has none.
func (c *Client) note(ctx context.Context, m *message, person string) error {
	if strings.TrimSpace(m.Note) == "" && len(m.cant()) == 0 {
		return nil
	}
	body, err := m.blocknote()
	if err != nil {
		return err
	}
	id := m.idOf("note")
	_, err = c.create(ctx, notes, map[string]any{"id": id, "title": m.Title, "bodyV2": map[string]string{"blocknote": body}})
	if errors.Is(err, errTwice) {
		// Gone is a colleague's delete: it is not linked again.
		note, gone := c.get(ctx, notes, id)
		if gone != nil || note == nil {
			return gone
		}
	} else if err != nil {
		return err
	}
	// An older Twenty links twice what has no id of its own.
	_, err = c.create(ctx, noteTargets, map[string]string{"id": m.idOf("noteTarget"), "noteId": id, "targetPersonId": person})
	if errors.Is(err, errTwice) {
		return nil
	}
	return err
}

// cant are the lines of the note for what can't be sent.
func (m *message) cant() (cant []string) {
	if m.noCompany {
		cant = append(cant, cmp.Or(clean(m.CompanyLabel), "Company")+": "+m.Company)
	}
	if m.badAddress {
		cant = append(cant, m.Email.Label+": "+m.Email.Text)
	}
	for i, refused := range m.refused {
		if refused {
			cant = append(cant, m.More[i].Label+": "+m.More[i].Text)
		}
	}
	return cant
}

// blocknote is the note in the form in which Twenty keeps its own text, a paragraph for each
// line, which both versions show as it was typed. Below it stands what can't be sent.
func (m *message) blocknote() (string, error) {
	text := m.Note
	if cant := m.cant(); len(cant) > 0 {
		text += "\n\n" + strings.Join(cant, "\n")
	}
	type piece struct {
		Type   string   `json:"type"`
		Text   string   `json:"text"`
		Styles struct{} `json:"styles"`
	}
	type paragraph struct {
		Type    string  `json:"type"`
		Content []piece `json:"content"`
	}
	var all []paragraph
	for line := range strings.SplitSeq(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		p := paragraph{Type: "paragraph", Content: []piece{}}
		if line != "" {
			p.Content = append(p.Content, piece{Type: "text", Text: line})
		}
		all = append(all, p)
	}
	var out bytes.Buffer
	as := json.NewEncoder(&out)
	as.SetEscapeHTML(false) // it is escaped once more, as a part of the request
	if err := as.Encode(all); err != nil {
		return "", fmt.Errorf("write a note: %w", err)
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

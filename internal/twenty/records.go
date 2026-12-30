package twenty

// The records of Twenty: looked for, read, made and changed.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// held is what a field of a record holds, as far as we ask: a text, or the texts in its
// parts. other is anything else.
type held struct {
	text  string
	parts map[string]string
	other bool
}

// record is what is read of a record: id, name, emails, companyId and the fields that the kind
// names beside them.
type record map[string]held

// text is the text at a path in it, "name", "firstName", and "" when there is none.
func (r record) text(path ...string) string {
	if len(path) == 1 {
		return r[path[0]].text
	}
	return r[path[0]].parts[path[1]]
}

func (r record) id() string { return r.text("id") }

// partsRead are the parts that are read of a field that has parts.
var partsRead = []string{"firstName", "lastName", "primaryEmail", "primaryPhoneNumber"}

// UnmarshalJSON keeps of a value what is asked of it, and makes nothing of the rest.
func (h *held) UnmarshalJSON(value []byte) error {
	switch value[0] {
	case 'n':
	case '"':
		return json.Unmarshal(value, &h.text)
	case '{':
		h.parts = map[string]string{}
		s := stream{json.NewDecoder(bytes.NewReader(value))}
		return s.object(func(part string) error {
			if !slices.Contains(partsRead, part) {
				return s.skip()
			}
			var text string
			err := s.text(&text)
			h.parts[part] = text
			return err
		})
	default:
		h.other = true
	}
	return nil
}

// record reads one record of a kind. One without an id is none of Twenty's.
func (s stream) record(k kind) (record, error) {
	r := record{}
	err := s.object(func(name string) error {
		if name != "id" && name != "name" && name != "emails" && name != "companyId" && !slices.Contains(k.also, name) {
			return s.skip()
		}
		var h held
		err := s.Decode(&h)
		r[name] = h
		return err
	})
	if err == nil && r.id() == "" {
		err = errShape
	}
	return r, err
}

// anySign is a text as a pattern of Twenty's that finds it, and more.
// Every sign that means something in a filter stands for any sign.
// "%" and "_" do not: a "\" makes each stand for itself.
// Quoting does not do: a filter has no way to write its own quotes,
// and a line break fails.
var anySign = strings.NewReplacer(`"`, "_", `'`, "_", "(", "_", ")", "_", "[", "_", "]", "_", ",", "_", "%", `\%`, "_", `\_`, `\`, "_", ":", "_",
	"\n", "_", "\r", "_", "\u2028", "_", "\u2029", "_")

// ilike is the condition that field is like the pattern, capitals aside.
func ilike(field, pattern string) string { return field + `[ilike]:"` + pattern + `"` }

// page is one page of a look of most records, and where the next one starts, "" at the end.
func (c *Client) page(ctx context.Context, k kind, query url.Values, most int) (all []record, next string, err error) {
	next, err = c.records(ctx, http.MethodGet, k, k.many, nil, query, nil, func(s stream) error {
		return s.array(most, func() error {
			r, err := s.record(k)
			all = append(all, r)
			return err
		})
	})
	return all, next, err
}

// pageSize is the most that Twenty gives at once.
const pageSize = 200

// errMany is a look that has more pages than are worth going through. It is not "there is
// none": whoever believed that would make a second one.
var errMany = errors.New("Twenty has too many records that look alike")

// find is the oldest record that a filter gives and that is the one, or nil.
func (c *Client) find(ctx context.Context, k kind, filter string, is func(record) bool) (record, error) {
	query := url.Values{"filter": {filter}, "limit": {strconv.Itoa(pageSize)}, "order_by": {"createdAt[AscNullsFirst]"}}
	for range k.pages {
		all, next, err := c.page(ctx, k, query, pageSize)
		if err != nil {
			return nil, err
		}
		for _, r := range all {
			if is(r) {
				return r, nil
			}
		}
		if next == "" {
			return nil, nil
		}
		query.Set("starting_after", next)
	}
	return nil, errMany
}

// one reads the record that an answer has under name.
func (c *Client) one(ctx context.Context, method string, k kind, name string, path []string, query url.Values, body any) (r record, err error) {
	_, err = c.records(ctx, method, k, name, path, query, body, func(s stream) error {
		r, err = s.record(k)
		return err
	})
	if err != nil {
		return nil, err
	}
	return r, nil
}

// get is the record of an id, or nil for one that is deleted or never was.
func (c *Client) get(ctx context.Context, k kind, id string) (record, error) {
	r, err := c.one(ctx, http.MethodGet, k, strings.ToLower(k.one[:1])+k.one[1:], []string{id}, nil, nil)
	if errors.Is(err, errGone) {
		return nil, nil
	}
	return r, err
}

func (c *Client) create(ctx context.Context, k kind, body any) (record, error) {
	return c.one(ctx, http.MethodPost, k, "create"+k.one, nil, nil, body)
}

// change writes what is in body, and nothing else, into a record.
func (c *Client) change(ctx context.Context, k kind, id string, body any) error {
	_, err := c.one(ctx, http.MethodPatch, k, "update"+k.one, []string{id}, nil, body)
	return err
}

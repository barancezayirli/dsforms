package twenty

// The records of Twenty: looked for, read, made and changed.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// record is a record as Twenty answers it.
type record map[string]any

// text is the text at a path in it, "name", "firstName", and "" when there is none.
func (r record) text(path ...string) string {
	var at any = map[string]any(r)
	for _, step := range path {
		in, _ := at.(map[string]any)
		at = in[step]
	}
	s, _ := at.(string)
	return s
}

func (r record) id() string { return r.text("id") }

// anySign is a text as a pattern of Twenty's that finds it, and more: every sign that means
// something in a filter stands for any sign. Quoting does not do, since a filter has no way
// to write its own quotes, and a line break fails.
var anySign = strings.NewReplacer(`"`, "_", `'`, "_", "(", "_", ")", "_", "[", "_", "]", "_", ",", "_", "%", "_", `\`, "_", ":", "_",
	"\n", "_", "\r", "_", "\u2028", "_", "\u2029", "_")

// ilike is the condition that field is like the pattern, capitals aside.
func ilike(field, pattern string) string { return field + `[ilike]:"` + pattern + `"` }

// page is one page of a look, and where the next one starts, "" at the end.
func (c *Client) page(ctx context.Context, k kind, query url.Values) (all []record, next string, err error) {
	data, body, err := c.rest(ctx, http.MethodGet, k, k.many, nil, query, nil)
	if err != nil {
		return nil, "", err
	}
	var about struct {
		PageInfo struct {
			EndCursor   string `json:"endCursor"`
			HasNextPage bool   `json:"hasNextPage"`
		} `json:"pageInfo"`
	}
	if json.Unmarshal(data, &all) != nil || json.Unmarshal(body, &about) != nil {
		return nil, "", away{}
	}
	if about.PageInfo.HasNextPage {
		next = about.PageInfo.EndCursor
	}
	return all, next, nil
}

// mostPages bounds a look: a pattern of signs alone is like half of everything. It is 10000
// records, and no look ends early for it in silence.
const mostPages = 50

// find is the oldest record that a filter gives and that is the one, or nil.
func (c *Client) find(ctx context.Context, k kind, filter string, is func(record) bool) (record, error) {
	query := url.Values{"filter": {filter}, "limit": {"200"}, "order_by": {"createdAt[AscNullsFirst]"}}
	for range mostPages {
		all, next, err := c.page(ctx, k, query)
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
	// Not "there is none": whoever believed that would make a second one.
	return nil, fmt.Errorf("Twenty has more than %d pages of records that look alike", mostPages)
}

// one reads the record that an answer has under name.
func (c *Client) one(ctx context.Context, method string, k kind, name string, path []string, query url.Values, body any) (record, error) {
	data, _, err := c.rest(ctx, method, k, name, path, query, body)
	if err != nil {
		return nil, err
	}
	var r record
	if json.Unmarshal(data, &r) != nil || r.id() == "" {
		return nil, away{}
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

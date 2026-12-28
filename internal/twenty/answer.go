package twenty

// One request to Twenty, and the one place that turns its answer into an outcome: by the code
// and the words of the answer, since the versions say the same with different numbers.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
)

// kind is a kind of record: the name in an address, one of them in an answer, and what
// Twenty's pages call them.
type kind struct{ many, one, label string }

var (
	people      = kind{"people", "Person", "People"}
	companies   = kind{"companies", "Company", "Companies"}
	notes       = kind{"notes", "Note", "Notes"}
	noteTargets = kind{"noteTargets", "NoteTarget", "Note Targets"}
)

// What Twenty says of one record or value, for Save to act on. Whoever else gets one gets it
// as ErrAway: see shown.
var (
	errTwice = errors.New("Twenty has it already")
	errGone  = errors.New("Twenty has no such record")
	errValue = errors.New("Twenty does not take a value")
)

// shown is err as the outside of this package sees it: what only says something about a
// record is to be tried later.
func shown(err error) error {
	if errors.Is(err, errTwice) || errors.Is(err, errGone) || errors.Is(err, errValue) {
		return away{err}
	}
	return err
}

// away is no answer of Twenty's. Its words are ours, and cause is kept only when it can hold
// nothing of what was sent or answered.
type away struct{ cause error }

func (a away) Error() string {
	if a.cause == nil {
		return ErrAway.Error()
	}
	return ErrAway.Error() + ": " + a.cause.Error()
}

func (a away) Unwrap() []error {
	if a.cause == nil {
		return []error{ErrAway}
	}
	return []error{ErrAway, a.cause}
}

// unanswered is why a request has no answer. The errors of net/http repeat the address, which
// holds who is looked for, and may hold what the other side sent, so most of their words are
// not passed on.
func unanswered(err error) error {
	var network *net.OpError
	var name *net.DNSError
	switch {
	case errors.Is(err, reach.ErrRefused):
		return reach.ErrRefused // and nothing about what stands there
	case errors.Is(err, reach.ErrUnread):
		return away{reach.ErrUnread}
	case errors.Is(err, context.DeadlineExceeded):
		return away{context.DeadlineExceeded}
	case errors.Is(err, context.Canceled):
		return away{context.Canceled}
	case errors.As(err, &name):
		return away{name}
	case errors.As(err, &network):
		return away{network}
	}
	return away{}
}

// mostAnswer is more than any answer to what we ask: 200 records, or all the fields.
const mostAnswer = 8 << 20

// answer is what came back.
type answer struct {
	status int
	wait   string // its Retry-After
	body   []byte
}

// send makes one request. keyed says whether the key goes with it.
func (c *Client) send(ctx context.Context, method string, path []string, query url.Values, body any, keyed bool) (answer, error) {
	at, err := url.Parse(c.address)
	if err != nil {
		return answer{}, away{}
	}
	at = at.JoinPath(path...)
	at.RawQuery = query.Encode()
	var sent io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return answer{}, fmt.Errorf("write a request to Twenty: %w", err)
		}
		sent = bytes.NewReader(text)
	}
	r, err := http.NewRequestWithContext(ctx, method, at.String(), sent)
	if err != nil {
		return answer{}, away{}
	}
	if keyed {
		r.Header.Set("Authorization", "Bearer "+c.key())
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(r)
	if err != nil {
		return answer{}, unanswered(err)
	}
	defer res.Body.Close()
	got, err := io.ReadAll(io.LimitReader(res.Body, mostAnswer+1))
	if err != nil {
		return answer{}, unanswered(err)
	}
	if len(got) > mostAnswer {
		return answer{}, away{}
	}
	return answer{res.StatusCode, res.Header.Get("Retry-After"), got}, nil
}

// lost are the words of Twenty for a key that does not hold.
var lost = []string{"Token invalid.", "Token has expired.", "This API Key is revoked", "No payload", "Unknown token error.", "Missing authentication token"}

// no is what a refusal ends as. what is the right that was asked for, as in "Edit People",
// and see the one to see a record that the request points to.
func (c *Client) no(a answer, what, see string) error {
	var said struct {
		StatusCode int      `json:"statusCode"`
		Messages   []string `json:"messages"`
		Code       string   `json:"code"`
	}
	// Whoever stands between us and Twenty answers in other shapes, and is never believed.
	if json.Unmarshal(a.body, &said) != nil || said.StatusCode == 0 || len(said.Messages) == 0 {
		return away{}
	}
	message := said.Messages[0]
	switch {
	case slices.Contains(lost, message):
		return ErrLost
	case said.Code == "PERMISSION_DENIED":
		return fmt.Errorf("%w: it needs %s", ErrMayNot, what)
	case said.Code == "RLS_VALIDATION_FAILED":
		return fmt.Errorf("%w: it needs %s", ErrMayNot, see)
	case a.status == http.StatusTooManyRequests:
		return c.slow(a.wait)
	case a.status == http.StatusBadRequest && strings.HasPrefix(message, "A duplicate entry was detected"):
		return errTwice
	case a.status == http.StatusNotFound && message == "Record not found":
		return errGone
	case said.Code == "INVALID_PHONE_NUMBER" || said.Code == "INVALID_URL",
		a.status == http.StatusBadRequest && strings.HasPrefix(message, "Invalid "),
		strings.Contains(message, "violates foreign key constraint"),
		a.status == http.StatusInternalServerError && message == "Data validation error.":
		return errValue
	case a.status >= http.StatusInternalServerError:
		return away{}
	}
	// Not its words: they may repeat what was typed.
	return fmt.Errorf("Twenty refused the request: status %d %s", a.status, said.Code)
}

// longestWait is the latest that Twenty may put off the next try.
const longestWait = time.Hour

// slow is SlowDown with the time that wait, a number of seconds, names.
func (c *Client) slow(wait string) SlowDown {
	if wait == "" || strings.Trim(wait, "0123456789") != "" {
		return SlowDown{}
	}
	// A number too large for it is given as the largest.
	seconds, _ := strconv.ParseUint(wait, 10, 64)
	if seconds == 0 {
		return SlowDown{}
	}
	return SlowDown{Until: c.now().Add(time.Duration(min(seconds, uint64(longestWait/time.Second))) * time.Second)}
}

// ok says whether the answer is a yes.
func (a answer) ok() bool { return a.status >= 200 && a.status < 300 }

// rest asks about records and gives the value that data has under name. An answer that lacks
// it is not Twenty's.
func (c *Client) rest(ctx context.Context, method string, k kind, name string, path []string, query url.Values, body any) (json.RawMessage, []byte, error) {
	a, err := c.send(ctx, method, append([]string{"rest", k.many}, path...), query, body, true)
	if err != nil {
		return nil, nil, err
	}
	if !a.ok() {
		right := "Edit "
		if method == http.MethodGet {
			right = "See "
		}
		// A person points to a company, and a link to a person, whose note was just made.
		see := companies
		if k == noteTargets {
			see = people
		}
		return nil, nil, c.no(a, right+k.label, "See "+see.label)
	}
	var got struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	if json.Unmarshal(a.body, &got) != nil || len(got.Data[name]) == 0 || string(got.Data[name]) == "null" {
		return nil, nil, away{}
	}
	return got.Data[name], a.body, nil
}

// version is what Twenty says of itself, to anybody.
func (c *Client) version(ctx context.Context) (string, error) {
	a, err := c.send(ctx, http.MethodGet, []string{"client-config"}, nil, nil, false)
	if err != nil {
		return "", err
	}
	if !a.ok() {
		return "", shown(c.no(a, "nothing", "nothing"))
	}
	var got struct {
		Version string `json:"appVersion"`
	}
	if json.Unmarshal(a.body, &got) != nil || got.Version == "" {
		return "", away{}
	}
	return got.Version, nil
}

// fields asks /metadata, which needs no right and gives every field, on both versions.
func (c *Client) fields(ctx context.Context) ([]Field, error) {
	question := map[string]string{"query": "{objects(paging:{first:200}){edges{node{nameSingular fieldsList{name label type isActive isSystem}}}}}"}
	a, err := c.send(ctx, http.MethodPost, []string{"metadata"}, nil, question, true)
	if err != nil {
		return nil, err
	}
	if !a.ok() {
		return nil, c.no(a, "the list of fields", "the list of fields")
	}
	var got struct {
		Data struct {
			Objects struct {
				Edges []struct {
					Node struct {
						Name   string `json:"nameSingular"`
						Fields []struct {
							Name, Label, Type  string
							IsActive, IsSystem bool
						} `json:"fieldsList"`
					} `json:"node"`
				} `json:"edges"`
			} `json:"objects"`
		} `json:"data"`
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code    string `json:"code"`
				SubCode string `json:"subCode"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	if json.Unmarshal(a.body, &got) != nil {
		return nil, away{}
	}
	// A failure of GraphQL comes with status 200.
	for _, e := range got.Errors {
		switch {
		case slices.Contains(lost, e.Message):
			return nil, ErrLost
		case e.Extensions.SubCode == "PERMISSION_DENIED":
			return nil, fmt.Errorf("%w: it needs the list of fields", ErrMayNot)
		case e.Extensions.Code == "RATE_LIMITED":
			return nil, SlowDown{}
		}
		return nil, away{}
	}
	for _, edge := range got.Data.Objects.Edges {
		if edge.Node.Name != "person" {
			continue
		}
		var fields []Field
		for _, f := range edge.Node.Fields {
			if f.IsActive && !f.IsSystem {
				fields = append(fields, Field{Name: f.Name, Label: f.Label, Type: f.Type})
			}
		}
		return fields, nil
	}
	return nil, away{}
}

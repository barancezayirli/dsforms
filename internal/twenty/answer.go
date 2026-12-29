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
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/reach"
)

// kind is a kind of record: the name in an address, one of them in an answer, and what
// Twenty's pages call them. also names the fields of a record that are read beside the usual
// ones, and pages is how many of a look are worth going through.
type kind struct {
	many, one, label string
	pages            int
	also             []string
}

// A pattern of signs alone is like half of everything. A person who is not found would be made
// twice, so their look goes far: 10000 records. A company costs only itself, and few of the
// requests that there are in a minute.
var (
	people      = kind{many: "people", one: "Person", label: "People", pages: 50}
	companies   = kind{many: "companies", one: "Company", label: "Companies", pages: 10}
	notes       = kind{many: "notes", one: "Note", label: "Notes"}
	noteTargets = kind{many: "noteTargets", one: "NoteTarget", label: "Note Targets"}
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
		return away{words: err.Error(), cause: err}
	}
	return err
}

// away is no answer of Twenty's. Its words are ours. cause is kept only when it is one of ours
// or a plain one, which hold nothing of the network, of what was sent or of what was answered.
type away struct {
	words string
	cause error
}

func (a away) Error() string {
	if a.words == "" {
		return ErrAway.Error()
	}
	return ErrAway.Error() + ": " + a.words
}

func (a away) Unwrap() []error {
	if a.cause == nil {
		return []error{ErrAway}
	}
	return []error{ErrAway, a.cause}
}

// unanswered is why a request has no answer, or not all of one.
func unanswered(err error) error {
	if errors.Is(err, reach.ErrRefused) {
		return reach.ErrRefused // and nothing about what stands there
	}
	why := away{words: reach.Reason(err)}
	for _, plain := range []error{reach.ErrUnread, context.DeadlineExceeded, context.Canceled} {
		if errors.Is(err, plain) {
			why.cause = plain
		}
	}
	return why
}

// What an answer may have: mostAnswer in all, which is more than 200 records or all the fields
// are, and mostRefusal of one that is a no, which may repeat what was typed.
const (
	mostAnswer  = 8 << 20
	mostRefusal = 1 << 20
)

// send makes one request. keyed says whether the key goes with it. The caller closes the body.
func (c *Client) send(ctx context.Context, method string, path []string, query url.Values, body any, keyed bool) (*http.Response, error) {
	// A key that no header can carry is a wrong one, not a Twenty that did not answer.
	key := c.key()
	if keyed && (key == "" || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r >= 0x7f })) {
		return nil, ErrLost
	}
	if c.before != nil {
		if err := c.before(ctx); err != nil {
			return nil, err
		}
	}
	at, err := url.Parse(c.address)
	if err != nil {
		return nil, away{}
	}
	at = at.JoinPath(path...)
	at.RawQuery = query.Encode()
	var sent io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("write a request to Twenty: %w", err)
		}
		sent = bytes.NewReader(text)
	}
	r, err := http.NewRequestWithContext(ctx, method, at.String(), sent)
	if err != nil {
		return nil, away{}
	}
	if keyed {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	res, err := c.http.Do(r)
	if err != nil {
		return nil, unanswered(err)
	}
	return res, nil
}

// answered sends a request and has read take what a yes brings, as it arrives. what and see are
// the rights to name when the answer is that one is missing.
func (c *Client) answered(ctx context.Context, method string, path []string, query url.Values, body any, keyed bool, what, see string,
	read func(stream) error) error {
	res, err := c.send(ctx, method, path, query, body, keyed)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	err = c.answer(res, what, see, read)
	var slow SlowDown
	if c.slowed != nil && errors.As(err, &slow) {
		c.slowed(slow)
	}
	return err
}

// answer is what an answer ends as: nil where read took what it brings.
func (c *Client) answer(res *http.Response, what, see string, read func(stream) error) error {
	from := &broken{from: res.Body}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		said, err := io.ReadAll(io.LimitReader(from, mostRefusal))
		if err != nil {
			return unanswered(err)
		}
		return c.no(res.StatusCode, res.Header.Get("Retry-After"), said, what, see)
	}
	err := read(stream{json.NewDecoder(io.LimitReader(from, mostAnswer))})
	var no refusedByAnswer
	switch {
	case err == nil:
		return nil
	case from.with != nil:
		return unanswered(from.with)
	case errors.As(err, &no):
		return no.error
	}
	return away{} // not the shape of an answer of Twenty's
}

// broken notes why a body could not be read to its end.
type broken struct {
	from io.Reader
	with error
}

func (b *broken) Read(p []byte) (int, error) {
	n, err := b.from.Read(p)
	if err != nil && err != io.EOF {
		b.with = err
	}
	return n, err
}

// refusedByAnswer is a no that stands inside an answer that says yes.
type refusedByAnswer struct{ error }

// lost are the words of Twenty for a key that does not hold.
var lost = []string{"Token invalid.", "Token has expired.", "This API Key is revoked", "No payload", "Unknown token error.", "Missing authentication token"}

// no is what a refusal ends as. what is the right that was asked for, as in "Edit People",
// and see the one to see a record that the request points to.
func (c *Client) no(status int, wait string, body []byte, what, see string) error {
	var said struct {
		StatusCode int      `json:"statusCode"`
		Messages   []string `json:"messages"`
		Code       string   `json:"code"`
	}
	// Whoever stands between us and Twenty answers in other shapes, and is never believed.
	if json.Unmarshal(body, &said) != nil || said.StatusCode == 0 || len(said.Messages) == 0 {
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
	case status == http.StatusTooManyRequests:
		return c.slow(wait)
	case status == http.StatusBadRequest && strings.HasPrefix(message, "A duplicate entry was detected"):
		return errTwice
	case status == http.StatusNotFound && message == "Record not found":
		return errGone
	case said.Code == "INVALID_PHONE_NUMBER" || said.Code == "INVALID_URL",
		status == http.StatusBadRequest && strings.HasPrefix(message, "Invalid "),
		strings.Contains(message, "violates foreign key constraint"),
		status == http.StatusInternalServerError && message == "Data validation error.":
		return errValue
	case status >= http.StatusInternalServerError:
		return away{}
	}
	// Not its words: they may repeat what was typed. A code is said only where it has the shape
	// of one.
	if !aCode.MatchString(said.Code) {
		said.Code = ""
	}
	return fmt.Errorf("Twenty refused the request: status %d %s", status, said.Code)
}

// aCode is what a code of Twenty's looks like.
var aCode = regexp.MustCompile(`^[A-Z_]{1,64}$`)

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

// records asks about records and has read take the value that data has under name. An answer
// that lacks it is not Twenty's. next is where the page after this one starts, "" at the end.
func (c *Client) records(ctx context.Context, method string, k kind, name string, path []string, query url.Values, body any,
	read func(stream) error) (next string, err error) {
	right := "Edit "
	if method == http.MethodGet {
		right = "See "
	}
	// A person points to a company, and a link to a person, whose note was just made.
	see := companies
	if k.many == noteTargets.many {
		see = people
	}
	err = c.answered(ctx, method, append([]string{"rest", k.many}, path...), query, body, true, right+k.label, "See "+see.label,
		func(s stream) error {
			found, more := false, false
			err := s.object(func(part string) error {
				switch part {
				case "data":
					return s.object(func(has string) error {
						if has != name {
							return s.skip()
						}
						found = true
						return read(s)
					})
				case "pageInfo":
					return s.object(func(about string) error {
						switch about {
						case "endCursor":
							return s.text(&next)
						case "hasNextPage":
							return s.Decode(&more)
						}
						return s.skip()
					})
				}
				return s.skip()
			})
			if err == nil && !found {
				return errShape
			}
			if !more {
				next = ""
			}
			return err
		})
	return next, err
}

// version is what Twenty says of itself, to anybody.
func (c *Client) version(ctx context.Context) (version string, err error) {
	err = c.answered(ctx, http.MethodGet, []string{"client-config"}, nil, nil, false, "nothing", "nothing", func(s stream) error {
		if err := s.object(func(name string) error {
			if name == "appVersion" {
				return s.text(&version)
			}
			return s.skip()
		}); err != nil {
			return err
		}
		if version == "" {
			return errShape
		}
		return nil
	})
	return version, shown(err)
}

// The most that a list of fields may have, of objects and of fields of one.
const mostObjects, mostFields = 200, 2000

// fields asks /metadata, which needs no right and gives every field, on both versions.
func (c *Client) fields(ctx context.Context) ([]Field, error) {
	question := map[string]string{"query": "{objects(paging:{first:200}){edges{node{nameSingular fieldsList{name label type isActive isSystem}}}}}"}
	var person []Field
	found := false
	err := c.answered(ctx, http.MethodPost, []string{"metadata"}, nil, question, true, "the list of fields", "the list of fields",
		func(s stream) error {
			return s.object(func(part string) error {
				switch part {
				case "data":
					return s.object(func(name string) error {
						if name != "objects" {
							return s.skip()
						}
						return s.object(func(name string) error {
							if name != "edges" {
								return s.skip()
							}
							return s.array(mostObjects, func() error {
								of, all, err := s.node()
								if of == "person" {
									person, found = all, true
								}
								return err
							})
						})
					})
				case "errors":
					return s.failed()
				}
				return s.skip()
			})
		})
	if err == nil && !found {
		return nil, away{}
	}
	return person, err
}

// node reads one edge of the objects: the object's name, and its fields that are in use.
func (s stream) node() (of string, all []Field, err error) {
	err = s.object(func(name string) error {
		if name != "node" {
			return s.skip()
		}
		return s.object(func(name string) error {
			switch name {
			case "nameSingular":
				return s.text(&of)
			case "fieldsList":
				return s.array(mostFields, func() error {
					var f Field
					var active, system bool
					err := s.object(func(name string) error {
						switch name {
						case "name":
							return s.text(&f.Name)
						case "label":
							return s.text(&f.Label)
						case "type":
							return s.text(&f.Type)
						case "isActive":
							return s.Decode(&active)
						case "isSystem":
							return s.Decode(&system)
						}
						return s.skip()
					})
					if active && !system {
						all = append(all, f)
					}
					return err
				})
			}
			return s.skip()
		})
	})
	return of, all, err
}

// failed reads the errors of GraphQL, which come with status 200: the first says it all.
func (s stream) failed() error {
	first := true
	var message, code, subCode string
	err := s.array(mostObjects, func() error {
		if !first {
			return s.skip()
		}
		first = false
		return s.object(func(name string) error {
			switch name {
			case "message":
				return s.text(&message)
			case "extensions":
				return s.object(func(name string) error {
					switch name {
					case "code":
						return s.text(&code)
					case "subCode":
						return s.text(&subCode)
					}
					return s.skip()
				})
			}
			return s.skip()
		})
	})
	switch {
	case err != nil || first:
		return err
	case slices.Contains(lost, message):
		return refusedByAnswer{ErrLost}
	case subCode == "PERMISSION_DENIED":
		return refusedByAnswer{fmt.Errorf("%w: it needs the list of fields", ErrMayNot)}
	case code == "RATE_LIMITED":
		return refusedByAnswer{SlowDown{}}
	}
	return errShape
}

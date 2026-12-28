package twenty

// An answer is read as it arrives and only as far as was asked: whoever answers chose its size,
// and a small answer read into maps costs many times its bytes.

import (
	"encoding/json"
	"errors"
)

// errShape is an answer that is not the shape that was asked for.
var errShape = errors.New("not the shape of an answer")

// stream is an answer that is being read.
type stream struct{ *json.Decoder }

// opens reads the sign that begins an object or an array.
func (s stream) opens(sign json.Delim) error {
	token, err := s.Token()
	if err != nil {
		return err
	}
	if token != sign {
		return errShape
	}
	return nil
}

// object reads an object, and has member read or skip the value of each name.
func (s stream) object(member func(name string) error) error {
	if err := s.opens('{'); err != nil {
		return err
	}
	return s.members(member)
}

// mostNames is more than the names that any object of Twenty's has.
const mostNames = 4096

// members reads the rest of an object that has begun. An object that says a name twice is none
// of Twenty's: whoever takes the last, the first or both together believes something else than
// the next reader, and each repetition would begin a count of records anew.
func (s stream) members(member func(name string) error) error {
	seen := map[string]bool{}
	for s.More() {
		token, err := s.Token()
		if err != nil {
			return err
		}
		name, ok := token.(string)
		if !ok || seen[name] || len(seen) == mostNames {
			return errShape
		}
		seen[name] = true
		if err := member(name); err != nil {
			return err
		}
	}
	_, err := s.Token()
	return err
}

// array reads an array of most values at the most, and has value read each.
func (s stream) array(most int, value func() error) error {
	if err := s.opens('['); err != nil {
		return err
	}
	for n := 0; s.More(); n++ {
		if n == most {
			return errShape
		}
		if err := value(); err != nil {
			return err
		}
	}
	_, err := s.Token()
	return err
}

// The values below are taken by Decode, which gathers a value whole and makes nothing of what
// is inside it. Token, which makes a value of every sign it passes, only walks the names.

// ignored is a value that nothing is kept of.
type ignored struct{}

func (*ignored) UnmarshalJSON([]byte) error { return nil }

// skip reads past a value.
func (s stream) skip() error { return s.Decode(&ignored{}) }

// textInto is a value that is kept when it is a text.
type textInto struct{ into *string }

func (t textInto) UnmarshalJSON(value []byte) error {
	if value[0] != '"' {
		return nil
	}
	return json.Unmarshal(value, t.into)
}

// text reads a value into into when it is a text, and skips it when it is not.
func (s stream) text(into *string) error { return s.Decode(&textInto{into}) }

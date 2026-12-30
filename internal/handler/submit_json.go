package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"

	"github.com/barancezayirli/formward/internal/fields"
)

// A visitor's post in JSON: one object of simple fields, read into the same r.PostForm and
// r.Form that a form fills.

// errNotJSON is all that is said of a body that is no object in JSON: what encoding/json says
// quotes what was sent, which does not belong in the log.
var errNotJSON = errors.New("not an object in JSON")

// badField is the one field of a post in JSON that can't be taken. Its name is for whoever
// sent it, and stays out of what the error says.
type badField struct {
	told fields.Problem
	what string
}

func (b *badField) Error() string { return "a field in JSON " + b.what }

// saysJSON says whether a post says that it is JSON.
func saysJSON(r *http.Request) bool {
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && kind == "application/json"
}

// What a sender is told to do about a field.
const (
	sendSimple = "Send text, a number, true or false, or a list of these."
	sendOnce   = "Send this name once. For several values, send a list."
)

// readJSON reads the fields of a post in JSON into r.PostForm and r.Form as a form's fields:
// a number as it was written, true and false as these words, a list as a field that was sent
// several times, and null as not sent.
//
// unticked has each name of which every value is false, null or "", and one false at least: a
// box that nobody ticked. A form sends nothing for it.
//
// It goes by tokens and stops at the first field that is nested or there twice, so that the
// field is named however deep the rest is. Token lets some text pass that is no JSON, which
// json.Valid finds once nothing is nested.
func readJSON(w http.ResponseWriter, r *http.Request) (unticked map[string]bool, err error) {
	// For this kind ParseForm reads the address only.
	if err := r.ParseForm(); err != nil {
		return nil, err
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxText))
	if err != nil {
		return nil, err
	}
	read := json.NewDecoder(bytes.NewReader(body))
	read.UseNumber()
	if open, err := read.Token(); err != nil || open != json.Delim('{') {
		return nil, errNotJSON
	}
	unticked = map[string]bool{}
	seen := map[string]bool{}
	for read.More() {
		token, err := read.Token()
		name, isName := token.(string)
		if err != nil || !isName {
			return nil, errNotJSON
		}
		if seen[name] {
			return nil, &badField{fields.Problem{Name: name, Why: sendOnce}, "is there twice"}
		}
		seen[name] = true
		value, err := read.Token()
		if err != nil {
			return nil, errNotJSON
		}
		list := value == json.Delim('[')
		ticked, isFalse := false, false
		// Once for a value that stands alone, and once for each of a list.
		for !list || read.More() {
			if list {
				if value, err = read.Token(); err != nil {
					return nil, errNotJSON
				}
			}
			text, sent, ok := simple(value)
			if !ok {
				return nil, &badField{fields.Problem{Name: name, Why: sendSimple}, "is nested"}
			}
			isFalse = isFalse || value == false
			ticked = ticked || value != nil && value != false && value != ""
			if sent {
				r.PostForm.Add(name, text)
			}
			if !list {
				break
			}
		}
		if list {
			if _, err := read.Token(); err != nil {
				return nil, errNotJSON
			}
		}
		if isFalse && !ticked {
			unticked[name] = true
		}
	}
	if !json.Valid(body) {
		return nil, errNotJSON
	}
	putFirst(r)
	return unticked, nil
}

// simple is a value of JSON as the text of a field. sent is false for null, and ok for what
// is nested.
func simple(value json.Token) (text string, sent, ok bool) {
	switch v := value.(type) {
	case nil:
		return "", false, true
	case string:
		return v, true, true
	case json.Number:
		return v.String(), true, true
	case bool:
		return strconv.FormatBool(v), true, true
	}
	return "", false, false
}

// putFirst adds what was posted to r.Form, before what the address says.
func putFirst(r *http.Request) {
	for name, values := range r.PostForm {
		r.Form[name] = append(slices.Clone(values), r.Form[name]...)
	}
}

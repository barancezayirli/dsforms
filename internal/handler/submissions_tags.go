package handler

import (
	"errors"
	"net/http"
)

// The tags on a message, as a person puts them there and takes them off.

// errTagsToCome is the answer until the pages have tags (T51).
var errTagsToCome = errors.New("tags are not on the pages yet")

// TagSubmission handles POST to put a tag on a message, "add", or to take one off, "remove", and
// leads back to the message, at the place in the list that it was opened from.
func (h *AdminHandler) TagSubmission(w http.ResponseWriter, _ *http.Request) {
	h.Broke(w, errTagsToCome)
}

package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/tags"
	"github.com/go-chi/chi/v5"
)

// The tags on messages: the filter of an inbox by one, the line over its list, and a person who
// puts one on a message and takes it off.

// filterOf is the filter that a request's address or form asks for, and the tag's name, "" for none.
// ok is false for what can be no tag, which filters by nothing: no list is shown or marked for it.
func filterOf(r *http.Request) (filter store.TagFilter, name string, ok bool) {
	// An address of which a part can't be read may have lost the tag, so it filters by nothing too.
	if err := r.ParseForm(); err != nil {
		return store.TagFilter{}, "", false
	}
	asked, is := r.Form["tag"]
	if !is {
		return store.AnyTag(), "", true
	}
	tag, err := tags.Clean(asked[0])
	if err != nil {
		return store.TagFilter{}, "", false
	}
	return store.TagFilter{Key: tag.Key}, tag.Name, true
}

// tagQuery is what an address says to ask for a tag. A blank is %20 and no "+", which a page
// would write as a character reference.
func tagQuery(name string) string {
	return "tag=" + strings.ReplaceAll(url.QueryEscape(name), "+", "%20")
}

// tagPill is one part of the line over an inbox: "All", or a tag.
type tagPill struct {
	Name, Count, To string
	Chosen          bool
}

// pills is that line, from the counts of the form's tags. listed is how many the filtered list
// has, so that the chosen tag stands in it also where it is not among the most used.
func (d formDetailData) pills(counts []store.TagCount, filter store.TagFilter, listed int) []tagPill {
	if len(counts) == 0 && d.Tag == "" {
		return nil
	}
	list := d.Root + "/admin/forms/" + d.Form.ID
	to := func(name string) string { return list + Place{Tag: name, Size: d.Pager.PageSize}.Query("page") }
	line := []tagPill{{Name: "All", Count: d.Total(), To: to(""), Chosen: d.Tag == ""}}
	shown := false
	for _, one := range counts {
		chosen := d.Tag != "" && one.Key == filter.Key
		shown = shown || chosen
		line = append(line, tagPill{Name: one.Name, Count: sender.Count(one.Count), To: to(one.Name), Chosen: chosen})
	}
	if d.Tag != "" && !shown && (d.ListUnknown || listed > 0) {
		line = append(line, tagPill{Name: d.Tag, Count: numberOr(listed, d.ListUnknown), To: to(d.Tag), Chosen: true})
	}
	return line
}

// tagNames is the tags of a message as one text.
func tagNames(all []store.Tagged) string {
	names := make([]string, len(all))
	for i, one := range all {
		names[i] = one.Name
	}
	return strings.Join(names, ", ")
}

// TagSubmission handles POST to put a tag on a message, "add", or to take one off, "remove", and
// leads back to the message, at the place in the list that it was opened from. A tag that is
// refused is said there.
func (h *AdminHandler) TagSubmission(w http.ResponseWriter, r *http.Request) {
	sub, ok := h.readSubmission(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	// Noted before a step can wait for the tag, so that a start after a stop finds it.
	defer noteTries(h.Limits)()
	var err error
	if r.PostFormValue("remove") != "" {
		_, err = h.Store.Untag(sub.ID, r.PostForm.Get("remove"), h.Limits.Now())
	} else {
		_, err = h.Store.Tag(sub.ID, r.PostFormValue("add"), false, h.Limits.Now())
	}
	var refused tags.Refusal
	switch {
	case errors.Is(err, store.ErrSubmissionGone):
		h.NotFound(w, r)
		return
	case errors.As(err, &refused):
		h.tell(w, "error", refused.Error())
	case err != nil:
		h.Broke(w, fmt.Errorf("tag submission %s: %w", logline.ID(sub.ID), err))
		return
	default:
		h.Runner.Message(sub.ID) // for what now waits, and nothing where nothing does
	}
	http.Redirect(w, r, h.Root+"/admin/forms/"+sub.FormID+"/submissions/"+sub.ID+placeOf(r, fromPage).Query(fromPage), http.StatusSeeOther)
}

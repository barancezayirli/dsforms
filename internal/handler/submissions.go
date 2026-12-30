package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/logline"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/sheet"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/tags"
	"github.com/go-chi/chi/v5"
)

// A form's inbox, what can be done there, and the export. One message is in
// submissions_reader.go.

// formDetailData holds the data passed to form_detail.html.
type formDetailData struct {
	CameIn map[string]any
	PageData
	Addresses    Addresses
	Form         store.Form
	Submissions  []store.Submission
	Rules        fields.Rules    // the form's, for whose address a message has
	Links        map[string]bool // of those listed, whose link to a freebie still works
	TotalCount   int
	TotalUnknown bool
	// Tag is the tag the list is filtered by, "" for none; ListUnknown is when how many the
	// list has can't be read.
	Tag           string
	ListUnknown   bool
	Pills         []tagPill // the line over the list, empty where no message has a tag
	MoreTags      bool      // only the most used stand in it
	Tags          map[string][]store.Tagged
	UnreadCount   int
	UnreadUnknown bool
	HeldCount     int
	HeldUnknown   bool
	Pager         Pagination
	// Box says how many of the form's wait for room, and WaitingDays by day. Nothing else
	// is said of them.
	Box         map[string]any
	WaitingDays []WaitingRow
}

// Writer is who wrote a message of the list.
func (d formDetailData) Writer(sub store.Submission) sender.Writer { return d.Rules.Writer(sub.Data) }

// Total is what stands as the number of messages.
func (d formDetailData) Total() string { return numberOr(d.TotalCount, d.TotalUnknown) }

// Unread is what stands as the number of unread ones, and the line under it.
func (d formDetailData) Unread() string { return numberOr(d.UnreadCount, d.UnreadUnknown) }

// UnreadLine says what the unread number means.
func (d formDetailData) UnreadLine() string {
	switch {
	case d.UnreadUnknown:
		return "count unavailable"
	case d.UnreadCount > 0:
		return "waiting for you"
	default:
		return "inbox zero"
	}
}

// Held is what stands as the number of held messages.
func (d formDetailData) Held() string { return numberOr(d.HeldCount, d.HeldUnknown) }

// HeldLine says what the held number means.
func (d formDetailData) HeldLine() string {
	switch {
	case d.HeldUnknown:
		return "count unavailable"
	case d.HeldCount > 0:
		return "review them"
	default:
		return "nothing quarantined"
	}
}

// HeldLink leads to the quarantine when there is something in it.
func (d formDetailData) HeldLink() string {
	if d.HeldUnknown || d.HeldCount == 0 {
		return ""
	}
	return quarantinePath(d.Root)
}

// Place is what the address of a delete says of the page of the list, and
// LinkPlace what the address of a message says of it.
func (d formDetailData) Place() string { return d.place().Query("page") }

// LinkPlace is that for a link to a message.
func (d formDetailData) LinkPlace() string { return d.place().Query(fromPage) }

func (d formDetailData) place() Place {
	return Place{Page: d.Pager.Page, Size: d.Pager.PageSize, Tag: d.Tag}
}

// PagesURL is the address of a page of this list, up to the page's number.
func (d formDetailData) PagesURL() string {
	return pagesURL(d.Root+"/admin/forms/"+d.Form.ID, d.Tag, d.Pager.PageSize)
}

// pagesURL is the address of a page of the list at path, up to the page's number.
func pagesURL(path, tag string, size int) string {
	path += "?"
	if tag != "" {
		path += tagQuery(tag) + "&"
	}
	if size != PageSizes[0] {
		path += "size=" + strconv.Itoa(size) + "&"
	}
	return path + "page="
}

func numberOr(n int, unknown bool) string {
	if unknown {
		return dash
	}
	return sender.Count(n)
}

// nothingTicked is what a bar says that was sent with no row ticked.
const nothingTicked = "Nothing was ticked, so nothing was done."

// fromPage is what the address of a message calls the page of the list it was
// opened from. Every link that says "page" leads to a page of a list.
const fromPage = "from"

// Place is where a person is in a list: its page, the rows a page has, the
// message that is chosen, and the row that takes the focus. It writes its own
// query, for an inbox and for the quarantine.
type Place struct {
	Page, Size    int
	Chosen, Focus string
	// Tag is the tag that an inbox is filtered by.
	Tag string
}

// Query is the query that keeps a person there: "" for the first page at the
// usual size with nothing chosen. name is what the page is called in it. Its
// numbers are made by us, and what a request named is escaped.
func (p Place) Query(name string) string {
	var parts []string
	if p.Chosen != "" {
		parts = append(parts, "sel="+url.QueryEscape(p.Chosen))
	}
	if p.Page > 1 {
		parts = append(parts, name+"="+strconv.Itoa(p.Page))
	}
	if size := NormalisePageSize(p.Size); size != PageSizes[0] {
		parts = append(parts, "size="+strconv.Itoa(size))
	}
	if p.Tag != "" {
		parts = append(parts, tagQuery(p.Tag))
	}
	if p.Focus != "" {
		parts = append(parts, "focus="+url.QueryEscape(p.Focus))
	}
	if len(parts) == 0 {
		return ""
	}
	return "?" + strings.Join(parts, "&")
}

// placeOf is the place that a request's form or address names, the page under
// the name given.
func placeOf(r *http.Request, name string) Place {
	page, _ := strconv.Atoi(r.FormValue(name))
	size, _ := strconv.Atoi(r.FormValue("size"))
	// One that can be no tag filters by nothing, and is left behind.
	tag, _ := tags.Clean(r.FormValue("tag"))
	return Place{Page: page, Size: size, Tag: tag.Name}
}

// pageWithoutTotal is the pager of a list whose length can't be read: the page
// asked for, the one before, and the one after when this one is full.
func pageWithoutTotal(r *http.Request) Pagination {
	at := placeOf(r, "page")
	// Kept small enough that the offset can't run over.
	page := min(max(at.Page, 1), 1<<30)
	return Pagination{Page: page, PageSize: NormalisePageSize(at.Size), HasPrev: page > 1, PrevPage: max(1, page-1), NextPage: page + 1}
}

// readForm reads the form of an address, and answers when there is none.
func (h *AdminHandler) readForm(w http.ResponseWriter, r *http.Request, id string) (store.Form, bool) {
	form, err := h.Store.GetForm(id)
	return found(&h.Base, w, r, "form "+logline.ID(id), h.shown(r, form), err)
}

// FormDetail renders the paginated list of a form's messages.
func (h *AdminHandler) FormDetail(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "id")
	form, ok := h.readForm(w, r, formID)
	if !ok {
		return
	}

	filter, tag, ok := filterOf(r)
	if !ok {
		h.NotFound(w, r)
		return
	}

	// A total that can't be read is a dash; the messages are still listed.
	total, totalErr := h.Store.CountSubmissions(formID)
	if totalErr != nil {
		log.Printf("admin: count submissions for %s: %v", formID, totalErr)
	}
	var counts []store.TagCount
	var more bool
	var countsErr error
	listed, listedErr := total, totalErr // how many the list has
	if tag != "" {
		counts, more, countsErr = h.Store.TagCounts(formID)
		listed, listedErr = h.countTag(formID, filter, counts, more, countsErr)
		if listedErr != nil {
			log.Printf("admin: count the messages of a tag for %s: %v", formID, listedErr)
		}
	}
	var pager Pagination
	if listedErr != nil {
		pager = pageWithoutTotal(r)
	} else {
		pager = PaginationFrom(r, listed)
	}

	subs, err := h.listed(formID, filter, pager)
	if err != nil {
		h.Broke(w, fmt.Errorf("list submissions for %s: %w", formID, err))
		return
	}
	if listedErr != nil {
		pager.HasNext = len(subs) == pager.PageSize
	}
	// Where the page has all of the inbox, its messages say what else would be asked of it.
	whole := tag == "" && totalErr == nil && total == len(subs)
	ids := make([]string, len(subs))
	unread := 0
	for i, sub := range subs {
		ids[i] = sub.ID
		if !sub.Read {
			unread++
		}
	}
	// "inbox zero" is a positive assertion, so a swallowed error here is worse
	// than the bare 0 it renders: it tells the operator there is nothing waiting.
	// Same treatment as the Held stat below.
	var unreadErr error
	if !whole {
		unread, unreadErr = h.Store.UnreadCount(formID)
	}
	if unreadErr != nil {
		log.Printf("admin: unread count for %s: %v", formID, unreadErr)
	}
	// The Held stat is the only per-form sign that this form's submissions are
	// being quarantined, so a swallowed error here tells an operator debugging
	// "why did my client's enquiry never arrive" that nothing is held — which
	// may be false. HeldUnknown makes the template render "—" instead of "0".
	held, heldErr := h.Store.HeldCountForForm(formID)
	if heldErr != nil {
		log.Printf("admin: held count for %s: %v", formID, heldErr)
	}

	days, waitingErr := h.Store.Waiting(access.OnlyForms([]string{formID}))
	if waitingErr != nil {
		log.Printf("admin: waiting for %s: %v", formID, waitingErr)
	}
	data := formDetailData{
		PageData:      h.Shell(w, r, form.Name, "forms"),
		Addresses:     h.addresses(),
		Form:          form,
		Submissions:   subs,
		TotalCount:    total,
		TotalUnknown:  totalErr != nil,
		UnreadCount:   unread,
		UnreadUnknown: unreadErr != nil,
		HeldCount:     held,
		HeldUnknown:   heldErr != nil,
		Pager:         pager,
		WaitingDays:   h.waitingRows(days),
		Tag:           tag,
		ListUnknown:   listedErr != nil,
	}
	if tag == "" && !whole {
		counts, more, countsErr = h.Store.TagCounts(formID)
	}
	// Where the inbox has no tag, neither has a message of it, and the other way round.
	var tagsOf map[string][]store.Tagged
	var tagsErr error
	if whole || countsErr != nil || len(counts) > 0 {
		tagsOf, tagsErr = h.Store.TagsOf(ids)
	}
	if whole && (tagsErr != nil || len(tagsOf) > 0) {
		counts, more, countsErr = h.Store.TagCounts(formID)
	}
	data.Tags, data.MoreTags = tagsOf, more
	data.Pills = data.pills(counts, filter, listed)
	data.Degraded = logged("admin: the tags of "+formID, tagsErr) || data.Degraded
	data.Degraded = logged("admin: the counts of the tags of "+formID, countsErr) || data.Degraded || listedErr != nil
	rules, rulesErr := h.addressRules(form)
	data.Rules = rules
	data.Degraded = logged("admin: the fields of "+formID, rulesErr) || data.Degraded
	links, err := h.Store.LinksAtWork(ids, h.Limits.Now())
	data.Links, data.Degraded = links, logged("admin: the links of "+formID, err) || data.Degraded
	// Both ask the address only where there is something to say of the emails.
	mails := func(may plan.InForce, oldest func() time.Time) bool {
		// Whoever may not see the form's address reads none, so it is read here.
		kept, err := h.Store.GetForm(formID)
		data.Degraded = logged("admin: the address of "+formID, err) || data.Degraded
		return may.Emails > 0 && kept.EmailTo != "" && emailGoes(h.Consents, kept.EmailTo, oldest())
	}
	waitingSince := func() time.Time {
		oldest, err := h.Store.OldestWaiting(formID)
		data.Degraded = logged("admin: the oldest that waits for "+formID, err) || data.Degraded
		return oldest
	}
	box, read := h.waits(r, h.Store.Tally, days, func(may plan.InForce) bool { return mails(may, waitingSince) })
	data.Box = box
	data.Degraded = data.Degraded || !read || totalErr != nil || unreadErr != nil || heldErr != nil || waitingErr != nil
	var since time.Time // of the oldest that the box speaks of
	missed := func() bool {
		may, err := h.Plan.InForce()
		data.Degraded = logged("admin: what is in force for "+formID, err) || data.Degraded
		return err == nil && h.emailsLeft(1) && mails(may, func() time.Time { return since })
	}
	came, all := h.cameIn(r, formID, "", missed, func(user string, joined func() (time.Time, error), now time.Time) (store.CameIn, error) {
		told, err := h.Store.TellCameIn(formID, "", user, joined, now)
		since = told.Oldest
		return told, err
	})
	data.CameIn, data.Degraded = came, data.Degraded || !all
	h.Render(w, "form_detail.html", data)
}

// MarkAllRead handles POST to mark all submissions for a form as read.
func (h *AdminHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, ok := h.readForm(w, r, id); !ok {
		return
	}
	filter, tag, ok := filterOf(r)
	if !ok {
		h.NotFound(w, r)
		return
	}
	if err := h.Store.MarkFilteredRead(id, filter); err != nil {
		h.Broke(w, fmt.Errorf("mark all read, form %s: %w", id, err))
		return
	}
	http.Redirect(w, r, h.Root+"/admin/forms/"+id+Place{Tag: tag}.Query("page"), http.StatusFound)
}

// countTag is how many messages of a form's inbox have the tag of a filter. The counts of its tags
// say it, and only a tag that is not among the most used is counted by itself.
func (h *AdminHandler) countTag(formID string, filter store.TagFilter, counts []store.TagCount, more bool, countsErr error) (int, error) {
	if countsErr != nil {
		return 0, countsErr
	}
	if i := slices.IndexFunc(counts, func(one store.TagCount) bool { return one.Key == filter.Key }); i >= 0 {
		return counts[i].Count, nil
	}
	if !more {
		return 0, nil
	}
	return h.Store.CountFiltered(formID, filter)
}

// listed is the page of a form's inbox, all of it or those of one tag.
func (h *AdminHandler) listed(formID string, filter store.TagFilter, pager Pagination) ([]store.Submission, error) {
	if filter == store.AnyTag() {
		return h.Store.ListSubmissionsPaged(formID, pager.PageSize, pager.Offset())
	}
	return h.Store.ListSubmissionsFiltered(formID, store.ReadAny, filter, access.AllForms(), pager.PageSize, pager.Offset())
}

// DeleteSubmission handles POST to delete a single submission, and leads back
// to the page of the list it was on.
func (h *AdminHandler) DeleteSubmission(w http.ResponseWriter, r *http.Request) {
	sub, ok := h.readSubmission(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	switch err := h.Store.DeleteSubmission(sub.ID); {
	case errors.Is(err, store.ErrNotFound): // deleted in another window meanwhile
		h.NotFound(w, r)
		return
	case err != nil:
		h.Broke(w, fmt.Errorf("delete submission %s: %w", sub.ID, err))
		return
	}
	h.deleted(w, r, sub.FormID, 1)
}

// BulkDeleteSubmissions handles POST to delete multiple submissions for a
// form at once. Missing/empty "ids" deletes nothing.
func (h *AdminHandler) BulkDeleteSubmissions(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "id")
	if _, ok := h.readForm(w, r, formID); !ok {
		return
	}
	ids := r.PostFormValue("ids")
	if ids == "" {
		h.tell(w, "error", nothingTicked)
	}
	n, err := h.Store.DeleteSubmissions(formID, r.PostForm["ids"])
	if err != nil {
		h.Broke(w, fmt.Errorf("bulk delete, form %s: %w", formID, err))
		return
	}
	h.deleted(w, r, formID, n)
}

// addressRules are those of a form that was read: one that accepts any field asks nothing
// more of the database.
func (h *AdminHandler) addressRules(form store.Form) (fields.Rules, error) {
	if !form.OnlyChosen {
		return fields.Rules{Any: true}, nil
	}
	return h.Store.FieldRules(form.ID)
}

// deleted says how many were deleted, on the page of the list it leads back to.
func (h *AdminHandler) deleted(w http.ResponseWriter, r *http.Request, formID string, n int) {
	if n > 0 {
		said := "Submission deleted."
		if n > 1 {
			said = plural(n, "submission") + " deleted."
		}
		h.tell(w, "success", said)
	}
	http.Redirect(w, r, h.Root+"/admin/forms/"+formID+placeOf(r, "page").Query("page"), http.StatusFound)
}

// ExportCSV handles GET to export submissions as CSV.
func (h *AdminHandler) ExportCSV(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	f, ok := h.readForm(w, r, id)
	if !ok {
		return
	}

	subs, err := h.Store.ListSubmissions(id)
	if err != nil {
		h.Broke(w, fmt.Errorf("export csv: list submissions for %s: %w", id, err))
		return
	}

	ids := make([]string, len(subs))
	for i, sub := range subs {
		ids[i] = sub.ID
	}
	tagged, err := h.Store.TagsOf(ids)
	if err != nil {
		h.Broke(w, fmt.Errorf("export csv: the tags of %s: %w", id, err))
		return
	}

	rules, err := h.addressRules(f)
	if err != nil {
		h.Broke(w, fmt.Errorf("export csv: the fields of %s: %w", id, err))
		return
	}

	err = sendCSV(w, f.ID+"-submissions.csv", []string{"id", "submitted_at", "ip", "read", "tags"}, subs, rules.Theirs, func(s store.Submission) ([]string, map[string]string) {
		return []string{s.ID, sheet.Stamp(s.CreatedAt), s.IP, strconv.FormatBool(s.Read), tagNames(tagged[s.ID])}, s.Data
	})
	if err != nil {
		// Nothing can be done for this response — a 200 and part of the body have
		// already gone out. Logged with the form and the counts so a short file
		// is diagnosable instead of a mystery. It used to be neither.
		log.Printf("export csv: form %s download is truncated: %v", id, err)
	}
}

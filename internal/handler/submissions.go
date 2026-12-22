package handler

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/internal/flash"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

// A form's inbox, what can be done there, and the export. One message is in
// submissions_reader.go.

// pageSize is how many signups a waitlist's page lists (waitlist_admin.go).
const pageSize = 20

// formDetailData holds the data passed to form_detail.html.
type formDetailData struct {
	PageData
	Form          store.Form
	Submissions   []store.Submission
	TotalCount    int
	TotalUnknown  bool
	UnreadCount   int
	UnreadUnknown bool
	HeldCount     int
	HeldUnknown   bool
	Pager         Pagination
}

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
	return "/admin/quarantine"
}

// Place is what the address of a delete says of the page of the list, and
// LinkPlace what the address of a message says of it.
func (d formDetailData) Place() string { return d.place().Query("page") }

// LinkPlace is that for a link to a message.
func (d formDetailData) LinkPlace() string { return d.place().Query(fromPage) }

func (d formDetailData) place() Place { return Place{Page: d.Pager.Page, Size: d.Pager.PageSize} }

// PagesURL is the address of a page of this list, up to the page's number.
func (d formDetailData) PagesURL() string {
	return pagesURL("/admin/forms/"+d.Form.ID, d.Pager.PageSize)
}

// pagesURL is the address of a page of the list at path, up to the page's number.
func pagesURL(path string, size int) string {
	path += "?"
	if size != PageSizes[0] {
		path += "size=" + strconv.Itoa(size) + "&"
	}
	return path + "page="
}

func numberOr(n int, unknown bool) string {
	if unknown {
		return dash
	}
	return strconv.Itoa(n)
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
	return Place{Page: page, Size: size}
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
	switch {
	case errors.Is(err, store.ErrNotFound):
		h.NotFound(w, r)
		return store.Form{}, false
	case err != nil:
		h.broke(w, fmt.Errorf("get form %s: %w", id, err))
		return store.Form{}, false
	}
	return form, true
}

// FormDetail renders the paginated list of a form's messages.
func (h *AdminHandler) FormDetail(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "id")
	form, ok := h.readForm(w, r, formID)
	if !ok {
		return
	}

	// A total that can't be read is a dash; the messages are still listed.
	total, totalErr := h.Store.CountSubmissions(formID)
	var pager Pagination
	if totalErr != nil {
		log.Printf("admin: count submissions for %s: %v", formID, totalErr)
		pager = pageWithoutTotal(r)
	} else {
		pager = PaginationFrom(r, total)
	}

	subs, err := h.Store.ListSubmissionsPaged(formID, pager.PageSize, pager.Offset())
	if err != nil {
		h.broke(w, fmt.Errorf("list submissions for %s: %w", formID, err))
		return
	}
	if totalErr != nil {
		pager.HasNext = len(subs) == pager.PageSize
	}
	// "inbox zero" is a positive assertion, so a swallowed error here is worse
	// than the bare 0 it renders: it tells the operator there is nothing waiting.
	// Same treatment as the Held stat below.
	unread, unreadErr := h.Store.UnreadCount(formID)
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

	data := formDetailData{
		PageData:      h.Shell(w, r, form.Name, "forms"),
		Form:          form,
		Submissions:   subs,
		TotalCount:    total,
		TotalUnknown:  totalErr != nil,
		UnreadCount:   unread,
		UnreadUnknown: unreadErr != nil,
		HeldCount:     held,
		HeldUnknown:   heldErr != nil,
		Pager:         pager,
	}
	data.Degraded = data.Degraded || totalErr != nil || unreadErr != nil || heldErr != nil
	h.Render(w, "form_detail.html", data)
}

// MarkRead handles POST to mark a single submission as read.
func (h *AdminHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	sub, ok := h.readSubmission(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	if err := h.Store.MarkRead(sub.ID); err != nil {
		h.broke(w, fmt.Errorf("mark read %s: %w", sub.ID, err))
		return
	}
	http.Redirect(w, r, "/admin/forms/"+sub.FormID, http.StatusFound)
}

// MarkAllRead handles POST to mark all submissions for a form as read.
func (h *AdminHandler) MarkAllRead(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.Store.MarkAllRead(id); err != nil {
		h.broke(w, fmt.Errorf("mark all read, form %s: %w", id, err))
		return
	}
	http.Redirect(w, r, "/admin/forms/"+id, http.StatusFound)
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
		h.broke(w, fmt.Errorf("delete submission %s: %w", sub.ID, err))
		return
	}
	h.deleted(w, r, sub.FormID, 1)
}

// BulkDeleteSubmissions handles POST to delete multiple submissions for a
// form at once. Missing/empty "ids" deletes nothing.
func (h *AdminHandler) BulkDeleteSubmissions(w http.ResponseWriter, r *http.Request) {
	formID := chi.URLParam(r, "id")
	ids := r.PostFormValue("ids")
	if ids == "" {
		flash.Set(w, h.SecretKey, "error", nothingTicked)
	}
	n, err := h.Store.DeleteSubmissions(formID, r.PostForm["ids"])
	if err != nil {
		h.broke(w, fmt.Errorf("bulk delete, form %s: %w", formID, err))
		return
	}
	h.deleted(w, r, formID, n)
}

// deleted says how many were deleted, on the page of the list it leads back to.
func (h *AdminHandler) deleted(w http.ResponseWriter, r *http.Request, formID string, n int) {
	if n > 0 {
		flash.Set(w, h.SecretKey, "success", plural(n, "submission")+" deleted.")
	}
	http.Redirect(w, r, "/admin/forms/"+formID+placeOf(r, "page").Query("page"), http.StatusFound)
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
		h.broke(w, fmt.Errorf("export csv: list submissions for %s: %w", id, err))
		return
	}

	// Collect union of all data keys
	keySet := make(map[string]struct{})
	for _, s := range subs {
		for k := range s.Data {
			keySet[k] = struct{}{}
		}
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	filename := fmt.Sprintf("%s-submissions.csv", f.ID)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))

	header := append([]string{"id", "submitted_at", "ip", "read"}, keys...)
	rows := make([][]string, 0, len(subs))
	for _, s := range subs {
		readVal := "false"
		if s.Read {
			readVal = "true"
		}
		row := []string{s.ID, s.CreatedAt.Format("2006-01-02T15:04:05Z"), s.IP, readVal}
		for _, k := range keys {
			row = append(row, s.Data[k])
		}
		rows = append(rows, row)
	}

	if err := writeCSV(w, header, rows); err != nil {
		// Nothing can be done for this response — a 200 and part of the body have
		// already gone out. Logged with the form and the counts so a short file
		// is diagnosable instead of a mystery. It used to be neither.
		log.Printf("export csv: form %s download is truncated: %v", id, err)
	}
}

package handler

import (
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/letter"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
)

// AdminStore is what the forms admin needs from storage.
//
// This is the widest surface any handler declares, and that is worth reading as
// a signal about AdminHandler rather than about the store: forms, submissions,
// read state, bulk delete and the stats queries are a lot for one handler. The
// routes already draw the line — the forms half and the submissions half share
// only GetForm. Splitting it is a separate change; naming the surface is the
// precondition for seeing that it wants splitting.
type AdminStore interface {
	TellCameIn(formID, waitlistID, userID string, since func() (time.Time, error), now time.Time) (store.CameIn, error)
	LinksAtWork(ids []string, now time.Time) (map[string]bool, error)
	reasoned

	Waiting(forms access.FormScope) ([]store.WaitingDay, error)
	OldestWaiting(formID string) (time.Time, error)
	ListWaitlists() ([]store.WaitlistSummary, error)
	Tally(month string) (store.Tally, error)
	CountAllSubmissions(forms access.FormScope) (int, error)
	CountSubmissions(formID string) (int, error)
	CreateForm(f store.Form) error
	DeleteForm(id string) error
	DeleteSubmission(id string) error
	DeleteSubmissions(formID string, ids []string) (int, error)
	Forms(forms access.FormScope) ([]store.Form, error)
	GetForm(id string) (store.Form, error)
	GetSubmission(id string) (store.Submission, error)
	// RunsOf and AgainRun are what "What happened next" reads and "Try again" notes.
	RunsOf(submissionID string) ([]store.RunNow, error)
	GiftOf(submissionID string) (store.Gift, error)
	AgainRun(runID string, now time.Time) (mine bool, err error)
	HeldCountForForm(formID string) (int, error)
	ListSubmissions(formID string) ([]store.Submission, error)
	ListSubmissionsPaged(formID string, limit, offset int) ([]store.Submission, error)
	// MarkFilteredRead, CountFiltered and ListSubmissionsFiltered are the inbox of one tag.
	MarkFilteredRead(formID string, tag store.TagFilter) error
	CountFiltered(formID string, tag store.TagFilter) (int, error)
	ListSubmissionsFiltered(formID string, read store.ReadFilter, tag store.TagFilter, forms access.FormScope, limit, offset int) ([]store.Submission, error)
	Tag(submissionID, name string, byAgent bool, now time.Time) (added bool, err error)
	Untag(submissionID, name string, now time.Time) (gone bool, err error)
	TagsOf(ids []string) (map[string][]store.Tagged, error)
	TagCounts(formID string) (counts []store.TagCount, more bool, err error)
	HowManyTags(formID string) (int, error)
	MarkRead(submissionID string) error
	Neighbours(formID, subID string, tag store.TagFilter) (newerID, olderID string, position, total int, err error)
	PerFormStats(forms access.FormScope) ([]store.FormStats, error)
	SubmissionsPerFormPerDay(days int) (map[string][]int, error)
	UnreadCount(formID string) (int, error)
	SaveBasics(form, name, emailTo string) error
	SaveBasicsSeen(form, name, emailTo, shown string) error
	SaveStrictness(form string, threshold int) error
	Steps(formID string) ([]store.Step, error)
	Failing(formID string) (map[string]int, error)
	AddStep(one store.Step) (store.Step, error)
	ChangeStep(one store.Step) error
	TurnOn(shown store.Step) (bool, error)
	SwitchOnStep(id string) error
	SwitchOffStep(id string) error
	ShiftStep(id string, by int) error
	MoveStep(id string, place int) error
	RemoveStep(id string) error
	SaveReady(form, title, button, thanks, colours string) error
	Freebie(form string) (store.Freebie, error)
	SaveFreebie(f store.Freebie, file io.Reader) error
	RemoveFreebie(form string) error
	TurnOnLink(shown store.Freebie) (bool, error)
	DropLink(form string) error
	GiftLines(form string, offset, limit int, now time.Time) ([]store.GiftLine, bool, error)
	SendFreebieAgain(form, submission string, now time.Time) (run string, sends bool, err error)
	FreebieFile(f store.Freebie, into io.Writer) error
	FieldRules(form string) (fields.Rules, error)
	SaveFields(form string, rules fields.Rules, trap string) error
	// What the pages of Twenty have beside these. Its key is read to call Twenty, and is shown by
	// none of them.
	Connection(kind store.StepKind) (store.Connection, bool, error)
	Connect(c store.Connection) error
	Disconnect(kind store.StepKind) error
	LoseConnection(kind store.StepKind, key, why string, now time.Time) (lost bool, err error)
	ConnectionHolds(kind store.StepKind, key string) error
	Missed(kind store.StepKind) (int, error)
	TryMissed(kind store.StepKind) (int, error)
	FormsWithStep(kind store.StepKind) ([]string, error)
}

// AdminHandler handles admin dashboard and forms management pages.
type AdminHandler struct {
	Base
	Store  AdminStore
	Limits Limits
	// RetentionDays is how long held messages are kept where no plan says, as of
	// QuarantineHandler.
	RetentionDays int
	Webhook       WebhookSender
	// DefaultThreshold is the score that holds a message of a form with none of its own.
	DefaultThreshold int
	// MayTest says, where test messages are limited, why this one is not sent, or "". nil
	// on an install, which sends each.
	MayTest func() (refusal string)
	// Consents is asked, where an address outside of the organization has to say yes before
	// messages go there. nil on an install, which writes to whomever it is told.
	Consents Consents
	// EndedAmong is Consents.Of for each of these addresses that Consent.Ended says it of, by one
	// question for all of them, as a list of steps needs it. nil where Consents is.
	EndedAmong func(addresses []string) (map[string]Consent, error)
	// Mailer sends the test email of a step, as it sends the email of a message. nil where no
	// mail server is set up.
	Mailer Notifier
	// Work says whether a line of the log keeps the words of another server.
	Work *underway.Work
	// Judge says whether an address that was typed may be called, as of reach.Guard, with
	// lookingUp also by where its name leads. nil on an install, which calls any.
	Judge func(address string, lookingUp bool) error
	// Runner does the steps of a message that somebody asks to be tried again.
	Runner *runs.Runner
	// Letters sends the emails of freebies, and names whose they are where there is a plan.
	Letters ConfirmationMailer
	// Sign has an email to a visitor say of us what it shall, as one that is sent does
	// (MadeWith.Sign).
	Sign func(*letter.Letter)
	// Uploads is what files of freebies may take.
	Uploads Uploads
	// Unhurried gives the request the time that an upload may take.
	Unhurried func(http.ResponseWriter)
	// SetAside puts the file of a freebie beside the database, as store.PutAsideFreebie does.
	SetAside func(file io.Reader) (*store.Aside, error)
	// Turns is how the pages of Twenty call it: the one object by which all calls are counted.
	Turns *twenty.Turns
}

// FlashData holds a flash message for display in templates via .Flash.Type and .Flash.Message.
type FlashData struct {
	Type    string
	Message string
}

// newFlash returns a *FlashData if msgType is non-empty, otherwise nil.
func newFlash(msgType, message string) *FlashData {
	if msgType == "" {
		return nil
	}
	return &FlashData{Type: msgType, Message: message}
}

// Success renders the public success page (no auth required).
func (h *AdminHandler) Success(w http.ResponseWriter, r *http.Request) {
	err := writeVisitorPage(w, h.Templates, "success.html", http.StatusOK, map[string]any{"AssetVer": h.AssetVer})
	if err != nil {
		h.Broke(w, fmt.Errorf("success.html: %w", err))
	}
}

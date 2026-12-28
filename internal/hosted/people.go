package hosted

import (
	"errors"
	"fmt"
	"time"

	"github.com/barancezayirli/formward/internal/ratelimit"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Our mail server writes to addresses that somebody typed, so invites are slowed: for the
// address, over all organizations, and for the organization and the person who sends.
const (
	invitesToOne  = 3             // at once to one address
	nextInviteTo  = 4 * time.Hour // and one more after this
	invitesInADay = 20            // by one organization, and by one person
	exportsAtATry = 5             // files of everything, by one organization and by one person
	nextExport    = 5 * time.Hour // and one more after this
)

// tooManyInvites is the same whichever count refused, and whatever is known of the address.
const tooManyInvites = "Too many invites were sent. Try again later."

// tooManyExports is said of a file of everything that was not begun.
const tooManyExports = "Too many exports were asked for. Try again later."

// countSent makes the counts of the invites, those of the links that ask an address for its
// yes, as large and of their own (notify.go), and those of the files that are asked for, each
// of which sends an email (export.go).
func (a *Accounts) countSent() {
	count := func(burst int, every time.Duration) *ratelimit.Limiter {
		return slowly(burst, every, a.Now, a.Work)
	}
	day := func() *ratelimit.Limiter { return count(invitesInADay, 24*time.Hour/invitesInADay) }
	a.invitesOf, a.invitesBy, a.invitesTo = day(), day(), count(invitesToOne, nextInviteTo)
	a.linksOf, a.linksBy = day(), day()
	a.exportsOf, a.exportsBy = count(exportsAtATry, nextExport), count(exportsAtATry, nextExport)
}

// slowly is a count that fills up again slowly, and is kept until it is full, so that none
// begins anew too soon.
func slowly(burst int, every time.Duration, now func() time.Time, work *underway.Work) *ratelimit.Limiter {
	l := ratelimit.NewSlowLimiter(burst, every, now)
	l.StartCleanup(work, 10*time.Minute, time.Duration(burst)*every)
	return l
}

// MayInvite takes one invite off what one person and one organization may send in a day, and
// off what may go to one address from all of them, whether or not it has an account. refusal is what
// the page says when there is none left, and "" otherwise. by is the id of an account.
func (a *Accounts) MayInvite(organization, by, email string) (refusal string) {
	_, refusal = a.takeInvite(organization, by, email)
	return refusal
}

// takeInvite is MayInvite whose invite back gives back, where none was sent after all.
func (a *Accounts) takeInvite(organization, by, email string) (back func(), refusal string) {
	// The address comes last: what is refused for another reason uses up nothing of it.
	back, ok := oneOfEach(share{a.invitesOf, organization}, share{a.invitesBy, by}, share{a.invitesTo, countedAs(email)})
	if !ok {
		return nil, tooManyInvites
	}
	return back, ""
}

// share is what one key has of one count.
type share struct {
	in  *ratelimit.Limiter
	key string
}

// oneOfEach takes one off each share, or off none where one of them is used up. back gives
// back what was taken.
func oneOfEach(shares ...share) (back func(), ok bool) {
	var taken []func()
	back = func() {
		for _, back := range taken {
			back()
		}
	}
	for _, one := range shares {
		give, ok := one.in.Try(one.key)
		if !ok {
			back()
			return nil, false
		}
		taken = append(taken, give)
	}
	return back, true
}

// SettleLeavers takes the addresses of those who are out of an organization off its forms, and
// notes it. s is the organization's own database. What fails is found again the next time: it is
// called after each removal, and once a night.
func SettleLeavers(main *service.Main, organization string, s *store.Store) error {
	gone, err := main.Leavers(organization)
	if err != nil {
		return fmt.Errorf("settle who left organization %s: %w", organization, err)
	}
	var failed []error
	for _, email := range gone {
		_, err := s.StopTelling(email)
		if err == nil {
			err = main.LeaverDone(organization, email)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("settle who left organization %s: %w", organization, err))
		}
	}
	return errors.Join(failed...)
}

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
)

// tooManyInvites is the same whichever count refused, and whatever is known of the address.
const tooManyInvites = "Too many invites were sent. Try again later."

// countInvites makes the counts of the invites.
func (a *Accounts) countInvites() {
	count := func(burst int, every time.Duration) *ratelimit.Limiter {
		return slowly(burst, every, a.Now, a.Work)
	}
	day := func() *ratelimit.Limiter { return count(invitesInADay, 24*time.Hour/invitesInADay) }
	a.invitesOf, a.invitesBy, a.invitesTo = day(), day(), count(invitesToOne, nextInviteTo)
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
	var taken []func()
	// The address comes last: what is refused for another reason uses up nothing of it.
	for _, one := range []struct {
		in  *ratelimit.Limiter
		key string
	}{{a.invitesOf, organization}, {a.invitesBy, by}, {a.invitesTo, countedAs(email)}} {
		back, ok := one.in.Try(one.key)
		if !ok {
			for _, back := range taken {
				back()
			}
			return tooManyInvites
		}
		taken = append(taken, back)
	}
	return ""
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

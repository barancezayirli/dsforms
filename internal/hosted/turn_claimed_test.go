package hosted_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// A program that is still ending holds the claim of the email to one owner: the one that starts beside it sends
// that one nothing and does not count the turn as told, and once the claim is over the email goes, once.
func TestAnEmailToAnOwnerThatAnotherProgramHasClaimedWaits(t *testing.T) {
	t.Parallel()
	whoPays(t, "big", func(t *testing.T, b *buyer) {
		b.startHasRoom()
		b.itIs(marchThe(31, 23, 0))
		var form url.Values
		_, form, _ = b.offered(ada, "small")
		mended := b.stripe.Breaks("* *", stripetest.Away)
		b.sends(ada, "small", form)
		b.goesTo(aprilThe(1, 12, 0))
		b.r.catchesUp()
		turn := b.changing().Turn
		b.by(func(m *service.Main) error {
			u, err := m.GetUserByUsername(ada)
			if err != nil {
				return err
			}
			return m.NoteWarned(fmt.Sprintf("formward.late/%s/%d/%s/sending", b.ids[0], turn.Unix(), u.ID))
		})
		mended()
		b.hearsAll()
		about := func(who string) (n int) {
			for _, one := range b.lettersTo(who) {
				if strings.Contains(one, "a month later") {
					n++
				}
			}
			return n
		}
		if about(ada) != 0 || about(mia) == 0 || b.changing().Kind != service.ChangeLate {
			t.Fatalf("while it is claimed ada has %d emails, mia %d, and what waits is %q", about(ada), about(mia), b.changing().Kind)
		}
		b.turnsFor(2*time.Hour, 5*time.Minute, func() int { return 0 })
		b.hasOneLetter("claimed", ada, "Your plan changes a month later")
		b.hasOneLetter("claimed", mia, "Your plan changes a month later")
		b.is("left to be done is", b.changing().Kind, "")
	})
}

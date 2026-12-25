package hosted_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestTwoLooksAtOnceTellOfASecondOneOnce: that of each minute, that of the night, and that of
// somebody who is back from Stripe can come together, and an email takes its time. Whoever runs
// the service gets one, and the money goes back once.
func TestTwoLooksAtOnceTellOfASecondOneOnce(t *testing.T) { // PAY-AC32, design E6
	t.Parallel()
	looks := map[string]func(b *buyer){
		"each minute's":       func(b *buyer) { b.r.LookAtStripe(context.Background()) },
		"that of who is back": func(b *buyer) { _ = b.r.Look(context.Background(), b.ids[0]) },
	}
	for first := range looks {
		for second := range looks {
			for _, owed := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, then %s, with only the email left %v", first, second, owed), func(t *testing.T) {
					t.Parallel()
					atTheTill(t, func(t *testing.T, b *buyer) {
						customer, _ := b.buys(0, "small")
						b.hears(b.r)
						b.r.catchesUp()
						b.goes(time.Hour)
						b.buysAgain(0, customer, "big")
						b.hears(b.r)
						if owed {
							b.answers(func(string) error { return fmt.Errorf("zz the mail server is away") })
							b.r.catchesUp()
							b.is("PAY-AC32 while the mail server is away there are", b.money(customer), "2 taken, 1 back")
						}
						goesOut := make(chan struct{})
						b.answers(func(line string) error {
							if strings.Contains(line, runner) {
								<-goesOut
							}
							return nil
						})
						for _, one := range []string{first, second} {
							b.r.work.Go("a look", func() { looks[one](b) })
							support.Passes(time.Second) // it is as far as it comes while the email is on its way
						}
						b.hasWritten("while the email is on its way", 0)
						close(goesOut)
						b.r.settled()
						b.r.catchesUp()
						b.hasWritten("after two looks at once", 1)
						b.is("PAY-AC32 there are", b.money(customer), "2 taken, 1 back")
						b.is("PAY-AC32 it has", b.gets(0), onSmall)
					})
				})
			}
		}
	}
}

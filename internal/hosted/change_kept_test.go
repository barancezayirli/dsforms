package hosted_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
)

// TestAChoiceIsKeptOrItIsSaidThatItIsNot, whichever question the main database refuses as a button
// is pressed: a choice that comes to nothing is never answered as one that was made. The driver is
// in changer_test.go.
func TestAChoiceIsKeptOrItIsSaidThatItIsNot(t *testing.T) { // PAY-AC14, PAY-R16, E15
	t.Parallel()
	const parts = 2
	for what, one := range map[string]struct{ noted, was, then string }{
		"a smaller plan": {"", "big", "big; then small"},
		"to keep it":     {"small", "big; then small", "big"},
	} {
		for part := range parts {
			t.Run(fmt.Sprintf("%s, part %d", what, part+1), func(t *testing.T) {
				t.Parallel()
				whoPays(t, "big", func(t *testing.T, b *buyer) {
					path := keepIt
					if one.noted != "" {
						b.hasNoted(one.noted)
					} else {
						path = b.payFor("small")
					}
					undo := func() {
						if key := fmt.Sprint("zz-undo-", b.now().UnixNano()); one.noted == "" {
							b.must(b.client.KeepAsIs(context.Background(), key, b.standing(0).Subscription))
						} else if b.stripeHas() != one.was {
							b.must(b.client.ChangeLater(context.Background(), key, b.standing(0).Subscription, b.priced(one.noted)))
						}
					}
					db := b.r.base.DB()
					kept := dbfail.Keep(t, db)
					q := dbfail.Watch(t, db)
					var g got
					press := func() {
						if one.noted != "" {
							g = b.asksAt(0, ada, "POST", path, nil)
							return
						}
						var form url.Values
						q.Unwatched(func() { _, form, _ = b.offered(ada, "small") })
						g = b.asksAt(0, ada, "POST", path, form)
					}
					q.EachAloneOf(t, part, parts, press, func(refused string) {
						q.Unwatched(func() {
							landed := b.lands(ada, g)
							b.lastsUntilDone()
							b.r.catchesUp()
							switch has := b.stripeHas(); {
							case strings.Contains(g.body, dbfail.Word):
								t.Errorf("E15 %s the page names the database's words", refused)
							case has == one.then: // it was made, whatever was said at once
							case has != one.was:
								t.Errorf("PAY-AC14 %s Stripe has %q", refused, has)
							case g.code < 500 && !landed.says(notDone) && !(g.code == http.StatusOK && landed.says("Go down on April 1")):
								t.Errorf("PAY-R16 %s nothing is noted, and it is answered %d, to %q: %s", refused, g.code, g.to, landed.words)
							}
							undo()
							kept.Back()
							clear(b.jars[ada])
						})
					})
				})
			})
		}
	}
}

package pay

import (
	"slices"
	"strings"
)

// againOf is how the wish begins by which a newer purchase is had again where a late one took its
// place. After it come the wish of the newer one and that of the late one.
const againOf = "again/"

// Again is that wish, the same whenever it is made of the two.
func Again(newer, late string) string { return againOf + newer + "/" + late }

// Purchases is the payments without those that only cancel each other: a late purchase that took no
// money, and the one that had the newer one again from what that left on the balance. Neither is a
// purchase of its own. What is there is the newer one, and whatever becomes of its money says what
// becomes of what it bought. It is for how a subscription is read, so that all that goes by its
// payments says the same.
func Purchases(payments []Payment) []Payment {
	free := func(p Payment) bool { return p.Change && p.Sum.Amount == 0 }
	var gone []string // the wishes that are no purchases
	for _, p := range payments {
		rest, is := strings.CutPrefix(p.Wish, againOf)
		if !is || !free(p) {
			continue
		}
		late := rest[strings.LastIndex(rest, "/")+1:]
		if slices.ContainsFunc(payments, func(l Payment) bool { return l.Wish == late && free(l) }) {
			gone = append(gone, p.Wish, late)
		}
	}
	if gone == nil {
		return payments
	}
	return slices.DeleteFunc(slices.Clone(payments), func(p Payment) bool { return free(p) && slices.Contains(gone, p.Wish) })
}

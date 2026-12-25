package hosted

import (
	"slices"
	"time"
)

// Those that couldn't be asked about are asked last by a turn of the news, so that a few that
// always fail hold up nobody. Which failed is kept while the program runs.

// failedLast puts them at the end, the one that failed longest ago first.
func failedLast[T any](b *Background, all []T, organization func(T) string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	slices.SortStableFunc(all, func(x, y T) int {
		return b.till.failedAt[organization(x)].Compare(b.till.failedAt[organization(y)])
	})
}

// asking keeps whether asking about an organization failed.
func (b *Background) asking(organization string, err error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err == nil {
		delete(b.till.failedAt, organization)
		return
	}
	if b.till.failedAt == nil {
		b.till.failedAt = map[string]time.Time{}
	}
	b.till.failedAt[organization] = b.o.Now()
}

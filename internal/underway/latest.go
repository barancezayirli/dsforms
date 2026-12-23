package underway

import "sync"

// Latest has the newest value of each key written in the background, for writes that must
// not hold up whoever asks: a last use, or what was used last. Its zero value is ready.
type Latest[V any] struct {
	mu      sync.Mutex
	waiting map[string]V   // the newest, while its write has not taken it
	writing map[string]int // writes that are not done
}

// Later keeps value for key and has write done in work, where it is counted under kind.
// At most one write of a key waits: it asks take for the newest value there is when its
// turn comes, so a value given meanwhile replaces the one before it. needless, when there
// is one, is asked only while no write of the key is under way, and keeps none from
// being begun.
func (l *Latest[V]) Later(work *Work, kind, key string, value V, needless func() bool, write func(take func() V)) {
	l.mu.Lock()
	idle := l.writing[key] == 0
	l.mu.Unlock()
	if idle && needless != nil && needless() {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	_, waits := l.waiting[key]
	if l.waiting == nil {
		l.waiting, l.writing = map[string]V{}, map[string]int{}
	}
	l.waiting[key] = value
	if waits {
		return
	}
	l.writing[key]++
	work.Go(kind, func() {
		taken := false
		take := func() V {
			l.mu.Lock()
			defer l.mu.Unlock()
			newest := l.waiting[key]
			delete(l.waiting, key)
			taken = true
			return newest
		}
		defer func() {
			// Also when the write breaks or gets no turn: else no later one is begun.
			if !taken {
				take()
			}
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.writing[key]--; l.writing[key] == 0 {
				delete(l.writing, key)
			}
		}()
		write(take)
	})
}

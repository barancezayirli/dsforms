package underway

import "sync"

// Gathered has the newest value of each key written in the background, all of them by one write
// after another: whatever comes while a write waits for its turn goes with it, so one waits at
// most, however many keys there are. Its zero value is ready.
type Gathered[K comparable, V any] struct{ all waiting[struct{}, K, V] }

// Later keeps value for key and has write done in work, where it is counted under kind. write
// asks take once it has its turn, and take gives the newest value of every key there is by then.
// What comes after that goes with the next write, which one that breaks or gets no turn keeps
// from nothing.
func (g *Gathered[K, V]) Later(work *Work, kind string, key K, value V, write func(take func() map[K]V)) {
	g.all.later(work, kind, struct{}{}, key, value, write)
}

// waiting is what Gathered and Latest are made of: at most one write of each group waits,
// and takes all that was given for its group by the time it asks.
type waiting[G, K comparable, V any] struct {
	mu   sync.Mutex
	next map[G]map[K]V // of each write that has not taken its values
}

func (w *waiting[G, K, V]) later(work *Work, kind string, group G, key K, value V, write func(take func() map[K]V)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if of, waits := w.next[group]; waits {
		of[key] = value
		return
	}
	if w.next == nil {
		w.next = map[G]map[K]V{}
	}
	w.next[group] = map[K]V{key: value}
	work.Go(kind, func() {
		var all map[K]V
		taken := false
		take := func() map[K]V {
			w.mu.Lock()
			defer w.mu.Unlock()
			if !taken { // what is there after that is the next write's
				all, taken = w.next[group], true
				delete(w.next, group)
			}
			return all
		}
		// Also when the write breaks or gets no turn: else no later one is begun.
		defer take()
		write(take)
	})
}

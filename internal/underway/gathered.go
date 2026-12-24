package underway

import (
	"maps"
	"sync"
)

// Gathered has the newest value of each key written in the background, all of them by one write
// after another: whatever comes while a write waits for its turn goes with it, so one waits at
// most, however many keys there are. What a write could not write is kept and goes with the
// next one, whoever's that is, and at a stop it is tried once more. Its zero value is ready.
type Gathered[K comparable, V any] struct{ all waiting[struct{}, K, V] }

// Later keeps value for key and has write done in work, where it is counted under kind. write
// asks take once it has its turn, and take gives the newest value of every key there is by then.
// What comes after that goes with the next write, which one that breaks or gets no turn keeps
// from nothing.
//
// write takes out of what take gave each value that it has written, or that can never be
// written. What it leaves there is kept, unless a newer value of that key has come meanwhile.
func (g *Gathered[K, V]) Later(work *Work, kind string, key K, value V, write func(take func() map[K]V)) {
	g.all.later(work, kind, struct{}{}, key, value, write, true)
}

// waiting is what Gathered and Latest are made of: at most one write of each group waits,
// and takes all that was given for its group by the time it asks.
type waiting[G, K comparable, V any] struct {
	mu   sync.Mutex
	next map[G]map[K]V // of each write that has not taken its values

	// The rest is for Gathered alone, which has one group.
	kept    map[K]V             // what could not be written
	flights map[*flight[K]]bool // the writes that have taken their values
	atStop  bool                // a stop has kept tried once more
}

// flight is one write: newer are the keys that got a value after it took its own.
type flight[K comparable] struct{ newer map[K]bool }

// keeps says that what a write leaves is kept.
func (w *waiting[G, K, V]) later(work *Work, kind string, group G, key K, value V, write func(take func() map[K]V), keeps bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.kept, key)
	for f := range w.flights {
		f.newer[key] = true
	}
	if of, waits := w.next[group]; waits {
		of[key] = value
		return
	}
	if w.next == nil {
		w.next = map[G]map[K]V{}
	}
	w.next[group] = map[K]V{key: value}
	work.Go(kind, func() {
		w.run(work, kind, write, func() map[K]V {
			all := w.next[group]
			delete(w.next, group)
			return all
		}, keeps, false)
	})
}

// run is one write of what pick gives, which is called with mu held. last says that it is
// the one try of a stop: what it can't write is not kept.
func (w *waiting[G, K, V]) run(work *Work, kind string, write func(take func() map[K]V), pick func() map[K]V, keeps, last bool) {
	var all map[K]V
	var mine *flight[K]
	take := func() map[K]V {
		w.mu.Lock()
		defer w.mu.Unlock()
		if mine != nil { // what is there after that is the next write's
			return all
		}
		all = pick()
		mine = &flight[K]{map[K]bool{}}
		if !keeps {
			return all
		}
		// A key that was given again has left kept.
		if len(w.kept) > 0 {
			if all == nil {
				all = map[K]V{}
			}
			maps.Copy(all, w.kept)
			w.kept = nil
		}
		if w.flights == nil {
			w.flights = map[*flight[K]]bool{}
		}
		w.flights[mine] = true
		return all
	}
	over := func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		delete(w.flights, mine)
	}
	// Also when the write breaks or gets no turn: else no later one is begun.
	defer func() { take(); over() }()
	write(take)
	take()
	if !keeps || len(all) == 0 {
		return
	}
	all = maps.Clone(all) // the map that take gave stays the write's own
	w.mu.Lock()
	for key := range mine.newer {
		delete(all, key)
	}
	// Not kept at a stop, which has its one try here.
	stops := work.Stopped()
	if !stops {
		if w.kept == nil {
			w.kept = map[K]V{}
		}
		maps.Copy(w.kept, all) // none of another write: that key was given again since
	}
	again := !stops && !w.atStop && len(w.kept) > 0
	if again {
		w.atStop = true
	}
	w.mu.Unlock()
	switch {
	case again: // not under mu: a stop that has begun does it at once
		work.AtStop(kind, func() { w.flush(work, kind, write) })
	case stops && !last && len(all) > 0:
		w.run(work, kind, write, func() map[K]V { return all }, true, true)
	}
}

// flush is the try of a stop at what is kept.
func (w *waiting[G, K, V]) flush(work *Work, kind string, write func(take func() map[K]V)) {
	w.mu.Lock()
	none := len(w.kept) == 0
	w.mu.Unlock()
	if !none {
		w.run(work, kind, write, func() map[K]V { return nil }, true, true)
	}
}

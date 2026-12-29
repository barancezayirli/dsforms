package repeat

import "sync"

// Tracker records repeat submissions from the same (formID, ip) pair. Bounded by
// maxEntries, evicting the oldest-inserted pair on overflow. Deliberately
// count-based, not time-based (unlike ratelimit.Limiter) — there is no cadence
// requirement here, just a cap on memory. This means it does not persist across
// process restarts; that's an accepted tradeoff (see design doc), not a bug.
type Tracker struct {
	mu     sync.Mutex
	counts map[string]int
	// tries are the tries of a pair that were counted, were no repeat and are not stored yet,
	// so two at most. Once stored a try is dropped, and the store knows it from there.
	tries      map[string]map[string]bool
	order      []string
	maxEntries int
}

// NewTracker creates a Tracker bounded to maxEntries distinct (formID, ip) pairs.
func NewTracker(maxEntries int) *Tracker {
	if maxEntries <= 0 {
		panic("screen: maxEntries must be > 0")
	}
	return &Tracker{
		counts:     make(map[string]int),
		tries:      make(map[string]map[string]bool),
		maxEntries: maxEntries,
	}
}

// Seen records a submission from (formID, ip) and reports whether this is the
// 3rd or later submission from that pair — the threshold at which repeat
// behavior is treated as spam rather than a legitimate resubmission (e.g. a
// visitor fixing a typo and sending again).
func (t *Tracker) Seen(formID, ip string) bool {
	repeated, _ := t.SeenTry(formID, ip, "")
	return repeated
}

// SeenTry is Seen for a submission that names its try: one that was counted, was no repeat
// and is not stored yet is not counted again, and is no repeat. counted says whether this
// call counted. "" names no try.
func (t *Tracker) SeenTry(formID, ip, try string) (repeated, counted bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	key := formID + "\x00" + ip
	if try != "" && t.tries[key][try] {
		return false, false
	}
	if _, exists := t.counts[key]; !exists {
		if len(t.counts) >= t.maxEntries {
			oldest := t.order[0]
			t.order = t.order[1:]
			delete(t.counts, oldest)
			delete(t.tries, oldest)
		}
		t.order = append(t.order, key)
	}
	t.counts[key]++
	repeated = t.counts[key] >= 3
	if try != "" && !repeated {
		if t.tries[key] == nil {
			t.tries[key] = map[string]bool{}
		}
		t.tries[key][try] = true
	}
	return repeated, true
}

// Taken tells what the store did with a try that SeenTry answered: it keeps the message
// now, or again says that it had it already. However the tries of one message end, it is
// counted once: what was counted for one that was there is taken back, and one that is stored
// without having been counted is counted now, unless the count of another still stands for it.
func (t *Tracker) Taken(formID, ip, try string, again, repeated, counted bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	key := formID + "\x00" + ip
	stands := t.tries[key][try] // a count of this try, which nobody has settled
	if again {
		if !counted {
			return
		}
		if (repeated || stands) && t.counts[key] > 0 {
			t.counts[key]--
		}
	} else if _, known := t.counts[key]; known && !counted && !stands {
		t.counts[key]++
	}
	delete(t.tries[key], try)
	if len(t.tries[key]) == 0 {
		delete(t.tries, key)
	}
}

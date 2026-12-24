package ratelimit

import "sync"

// AtOnce bounds how much of one key is under way at one moment. It keeps nothing of a key
// that has nothing under way, so that there is nothing to sweep.
type AtOnce struct {
	Most  int // for each key
	mu    sync.Mutex
	under map[string]int
}

// Take counts one more of a key, unless it has most already. done, which is called once, is
// that it has ended.
func (a *AtOnce) Take(key string) (done func(), ok bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.under[key] >= a.Most {
		return nil, false
	}
	if a.under == nil {
		a.under = map[string]int{}
	}
	a.under[key]++
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.under[key]--; a.under[key] == 0 {
			delete(a.under, key)
		}
	}, true
}

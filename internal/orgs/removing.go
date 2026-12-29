package orgs

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// ErrRemoved is the answer to whoever asks for an organization while it is being removed.
var ErrRemoved = errors.New("the organization is being removed")

// removal is one organization that is being removed.
type removal struct {
	done chan struct{} // closed when it has ended
	err  error         // set before done is closed
}

// Remove closes one organization for good and deletes its files: its database, what stands
// beside that, and what a stopped restore of it left there and in the service's folder. It
// returns when that is done.
// Nobody gets into it from the first moment on: whoever asks is told ErrRemoved, and one that
// is being closed isn't opened again for those who wait for it. Whoever is in it ends first,
// and so does what goes on in its background, which is told to stop. No other organization
// waits for any of that.
//
// One that is removed already is no error, and neither is one that never had a file. What
// can't be deleted is an error, and asked again it goes on from there. Once it is done nothing
// is remembered of it here: a copy that is put back under the same id is opened as any other.
func (a *Orgs) Remove(id string) error {
	path, err := a.path(id)
	if err != nil {
		return err
	}
	a.mu.Lock()
	if other := a.removing[id]; other != nil {
		a.mu.Unlock()
		<-other.done
		return other.err
	}
	r := &removal{done: make(chan struct{}), err: errors.New("the organization could not be removed")}
	a.removing[id] = r
	// It asks for no place any more, and whoever waits for one in it stops.
	a.wishesNoMore(id)
	a.free()
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.removing, id)
		a.free()
		a.mu.Unlock()
		close(r.done)
	}()
	a.closeForGood(id)
	if r.err = errors.Join(removeFiles(path), removeCut(a.o.Dir, id)); r.err != nil {
		r.err = fmt.Errorf("organization %s: %w", id, r.err)
	}
	return r.err
}

// Removing says whether the organization is being removed: what is under way in it is waited
// for, and nothing more should be begun.
func (a *Orgs) Removing(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.removing[id] != nil
}

// closeForGood returns once the database of an organization that is being removed is not open
// and nobody is in it. Nobody new comes in meanwhile (take).
func (a *Orgs) closeForGood(id string) {
	for {
		a.mu.Lock()
		h := a.held[id]
		var wait <-chan struct{}
		switch {
		case h == nil:
			a.mu.Unlock()
			return
		case h.closing != nil:
			wait = h.closing
		case h.org == nil:
			wait = h.ready
		case h.users > 0:
			// What waits in it for its work to stop would else never leave.
			work, changed := h.org.Work, a.changed
			a.mu.Unlock()
			work.Stop()
			select {
			case <-changed:
			case <-time.After(lookAgain):
			}
			continue
		default:
			h.closing = make(chan struct{})
			a.mu.Unlock()
			a.shut(id, h)
			return
		}
		a.mu.Unlock()
		<-wait
	}
}

// removeFiles deletes every file of the database at path, and those that a restore of it that
// was stopped made beside its place.
func removeFiles(path string) error {
	dir, name := filepath.Dir(path), filepath.Base(path)
	all, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	unfinished := regexp.MustCompile(`^\.unfinished-[0-9]+-` + regexp.QuoteMeta(name) + `$`)
	var failed []error
	for _, one := range all {
		of := one.Name()
		if !slices.ContainsFunc(store.Files(), func(ending string) bool {
			base, ok := strings.CutSuffix(of, ending)
			return ok && (base == name || unfinished.MatchString(base))
		}) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, of)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

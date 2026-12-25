package orgs

import "errors"

// ErrRemoved is the answer to whoever asks for an organization while it is being removed.
var ErrRemoved = errors.New("the organization is being removed")

// Remove closes one organization for good and deletes its files: its database, what stands
// beside that, and what a stopped restore of it left there. It returns when that is done.
// Nobody gets into it from the first moment on: whoever asks is told ErrRemoved, and one that
// is being closed isn't opened again for those who wait for it. Whoever is in it ends first,
// and so does what goes on in its background, which is told to stop. No other organization
// waits for any of that.
//
// One that is removed already is no error, and neither is one that never had a file. What
// can't be deleted is an error, and asked again it goes on from there. Once it is done nothing
// is remembered of it here: a copy that is put back under the same id is opened as any other.
func (a *Orgs) Remove(id string) error { panic("todo") }

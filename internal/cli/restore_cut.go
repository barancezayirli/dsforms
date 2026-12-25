package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/barancezayirli/formward/internal/orgs"
)

// A restore that is stopped leaves a note in the service's folder, so that the next one can
// say how far it came, and finish it. The note is there from before anything is written
// until all of it is done. Whether the organization's database was written is not in the
// note but in the database: the one write notes the mark of its entry there.

// cutNote is what is noted: nothing, until every row is in and only the end of the write is
// to come.
type cutNote struct {
	Mark int32    `json:"mark,omitempty"` // of that write
	Gone []string `json:"gone,omitempty"` // the forms and waitlists whose addresses lead to nothing with it
	Kept string   `json:"kept,omitempty"` // the copy of what it replaced
}

// cutPrefix begins the name of a note, before the id of the organization.
const cutPrefix = orgs.CutPrefix

func cutPath(dir, organization string) string {
	return filepath.Join(dir, cutPrefix+organization)
}

// readCut is the note of an organization, and false when there is none. One that can't be
// read is an error: it is not known what is left to do.
func readCut(dir, organization string) (note cutNote, there bool, err error) {
	content, err := os.ReadFile(cutPath(dir, organization))
	if errors.Is(err, fs.ErrNotExist) {
		return cutNote{}, false, nil
	}
	if err == nil {
		err = json.Unmarshal(content, &note)
	}
	if err != nil {
		return cutNote{}, false, fmt.Errorf("the note of an earlier restore: %w", err)
	}
	return note, true, nil
}

// writeCut puts the note in the place of the earlier one, whole or not at all, and returns
// once it is on the disk.
func writeCut(dir, organization string, note cutNote) error {
	content, err := json.Marshal(note)
	if err != nil {
		return err
	}
	path := cutPath(dir, organization)
	next := path + ".next"
	if err := os.WriteFile(next, content, 0o600); err != nil {
		return err
	}
	if err := onDisk(next); err != nil {
		return err
	}
	if err := os.Rename(next, path); err != nil {
		return err
	}
	return onDisk(dir)
}

func removeCut(dir, organization string) error {
	err := os.Remove(cutPath(dir, organization))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

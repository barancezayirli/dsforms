package orgs

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A restore of one organization that was cut off leaves a note in the service's folder, and a
// copy of what it replaced among the copies ("formward org restore"). Their names are here, so
// that removing the organization takes them away: what the note asks to be done, nobody could.

// CutPrefix begins the name of such a note, before the id of the organization, and
// ReplacedPrefix that of such a copy.
const (
	CutPrefix      = "restoring-"
	ReplacedPrefix = "before-restore-"
)

// removeCut deletes the note of the organization id in dir, and the copy that the note names
// where that is one of this organization's by its name. Whatever else stands in a note stays.
func removeCut(dir, id string) error {
	note := filepath.Join(dir, CutPrefix+id)
	var says struct {
		Kept string `json:"kept"`
	}
	content, err := os.ReadFile(note)
	switch {
	case err == nil:
		if json.Unmarshal(content, &says) != nil {
			says.Kept = "" // one that can't be read names nothing
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	// The copy first: once the note is gone nothing names it.
	name := filepath.Base(says.Kept)
	if strings.HasPrefix(name, ReplacedPrefix+id+"-") && strings.HasSuffix(name, ".db") {
		if err := removeFiles(says.Kept); err != nil {
			return err
		}
	}
	for _, one := range []string{note, note + ".next"} {
		if err := os.Remove(one); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

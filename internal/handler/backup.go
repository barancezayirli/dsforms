package handler

import (
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/freebie"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// restored is the kind of the message that the page to sign in reads.
const restored = "restored"

// BackupStore is what the backup screen needs from storage: the handle to snapshot
// from, and what a restore asks for.
//
// DB() is a real hole in the narrowing, not a clean seam: whoever holds it has
// unrestricted SQL, so this constrains who may reach the database rather than
// what they may do with it.
type BackupStore = backup.Store

// BackupHandler handles backup export and import.
type BackupHandler struct {
	Base
	Store  BackupStore
	Counts ContentsCounter
	// Room is how many bytes are free in a folder; nil asks the system.
	Room func(dir string) (free uint64, err error)
	// rooms is what the restores that are under way still take.
	rooms sqlfile.Rooms
}

// Export streams the database as a downloadable backup file.
func (h *BackupHandler) Export(w http.ResponseWriter, r *http.Request) {
	tmpPath, err := backup.Export(h.Store.DB())
	if err != nil {
		h.Broke(w, fmt.Errorf("backup export: %w", err))
		return
	}
	defer backup.Discard(tmpPath)

	f, err := os.Open(tmpPath)
	if err != nil {
		h.Broke(w, fmt.Errorf("backup export: open temp file: %w", err))
		return
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		h.Broke(w, fmt.Errorf("backup export: stat: %w", err))
		return
	}

	filename := fmt.Sprintf("formward-backup-%s.db", time.Now().UTC().Format("2006-01-02"))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", fi.Size()))

	if _, err := io.Copy(w, f); err != nil {
		log.Printf("backup export: stream to response: %v", err)
	}
}

// Import handles uploading a .db file and restoring it as the live database. The file may have
// any size for which the disk has room: it is read into a file beside the database, and none of
// it is held in memory.
func (h *BackupHandler) Import(w http.ResponseWriter, r *http.Request) {
	back := func(message string) {
		h.tell(w, "error", message)
		http.Redirect(w, r, h.Root+"/admin/backups", http.StatusFound)
	}
	// The upload is staged beside the live database, not in the system temp
	// directory, which can be small or in memory: this is where there is room for
	// all of the data, and where a start looks for what a killed restore left.
	tmp, err := os.CreateTemp(filepath.Dir(h.DBPath), backup.StagedUploadPattern)
	if err != nil {
		log.Printf("backup import: create temp file beside %s: %v", h.DBPath, err)
		back("Could not stage the upload next to the database. Your database is unchanged.")
		return
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	defer tmp.Close() // closed below, where its error counts

	// Asked before anything is read.
	release, most, short := h.takeCopy(tmpPath, r.ContentLength)
	if short > 0 {
		back(noRoom(short))
		return
	}
	defer release()
	r.Body = &atMost{ReadCloser: r.Body, left: most}

	file, err := filePart(r, "file")
	switch {
	case errors.Is(err, errNoRoom):
		back(noRoom(0))
		return
	case errors.Is(err, http.ErrMissingFile):
		log.Printf("backup import: get form file: %v", err)
		back("No file uploaded.")
		return
	case err != nil:
		log.Printf("backup import: parse multipart: %v", err)
		back("Failed to read uploaded file.")
		return
	}

	_, err = io.Copy(tmp, file)
	if err = errors.Join(err, tmp.Close()); err != nil {
		log.Printf("backup import: write temp file: %v", err)
		if errors.Is(err, errNoRoom) {
			back(noRoom(0))
			return
		}
		back("The uploaded file could not be taken over whole. Your database is unchanged.")
		return
	}

	if err := backup.Restore(h.Store, tmpPath); err != nil {
		// Whose fault it was decides what is said: one message for all told an
		// operator whose file was fine that it was corrupt.
		log.Printf("backup import error: %v", err)
		switch {
		case errors.Is(err, backup.ErrNotAttempted):
			// Before ErrRejected, which this also is. The obstacle is on this side —
			// another write that did not end, or a failure of the machine. So "that
			// file was rejected" would send the operator to re-export and re-upload
			// the one thing that was not the problem.
			h.tell(w, "error",
				"The restore could not be started, and not because of the file you "+
					"uploaded. Your database is unchanged. Check the server log for "+
					"what is in the way, then try again.")
		case errors.Is(err, backup.ErrRejected):
			h.tell(w, "error",
				"That file was rejected. Your database is unchanged.")
		default:
			// Never the reassuring message. AGENTS.md §4: in a switch over a closed
			// set the safe outcome is not default. Every return from Restore carries
			// a sentinel today, so this is unreachable — which is exactly when the
			// next unsentinelled return starts telling an operator their database
			// is fine while nobody has established that.
			h.tell(w, "error",
				"Restore failed in an unexpected way. Check the server log and verify "+
					"the database before retrying.")
		}
		http.Redirect(w, r, h.Root+"/admin/backups", http.StatusFound)
		return
	}

	// Everyone is signed out. The browser that did it is told so on the page to
	// sign in, and no other: a mark of its own says which one it is.
	http.SetCookie(w, auth.ClearSessionCookie())
	h.tell(w, restored, "")
	http.Redirect(w, r, h.Root+"/admin/login", http.StatusFound)
}

// copyTimes is how many times its own size a copy needs free while it is put back.
const copyTimes = 3

// takeCopy takes the room for an upload that is put aside in file and says it is length bytes
// long, or -1 for one that does not say, which takes all there is. most is how much of it may be
// read. short is how many bytes are missing on the disk to take it at all. Where the free room
// can't be read nothing is refused for it: the disk says so itself.
func (h *BackupHandler) takeCopy(file string, length int64) (release func(), most, short int64) {
	none := func() {}
	room := h.Room
	if room == nil {
		room = sqlfile.FreeRoom
	}
	needs := copyTimes * length
	if length < 0 {
		free, err := room(filepath.Dir(file))
		if err != nil {
			log.Printf("backup import: how much room there is: %v", err)
			return none, math.MaxInt64, 0
		}
		// One byte at least is asked for, so that a disk with nothing to give is refused.
		needs = max(h.rooms.Left(free), 1)
	}
	release, short, err := h.rooms.Take(room, file, needs)
	switch {
	case err != nil:
		log.Printf("backup import: %v", err)
		return none, math.MaxInt64, 0
	case short > 0:
		return none, 0, short
	}
	return release, needs / copyTimes, 0
}

// noRoom says that the disk can't take a copy. short is how much is missing, 0 where the upload
// did not say how long it is.
func noRoom(short int64) string {
	missing := "Free some disk space"
	if short > 0 {
		missing = "Free at least " + freebie.Over(short) + " of disk space"
	}
	return "There is not enough room on the disk to restore this copy: it takes three times its size, and " +
		freebie.Size(sqlfile.RoomToSpare) + " more for the messages that come meanwhile. " + missing +
		", then try again. Your database is unchanged."
}

var errNoRoom = errors.New("there is no room for more of it")

// atMost is a body of which no more than left bytes are read.
type atMost struct {
	io.ReadCloser
	left int64
}

func (a *atMost) Read(p []byte) (int, error) {
	if a.left <= 0 {
		return 0, errNoRoom
	}
	n, err := a.ReadCloser.Read(p[:min(int64(len(p)), a.left)])
	a.left -= int64(n)
	return n, err
}

// filePart is the file that was sent under name, to be read as it comes in. Returns
// http.ErrMissingFile if there is none.
func filePart(r *http.Request, name string) (*multipart.Part, error) {
	parts, err := r.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := parts.NextPart()
		// The very end is told by EOF alone; one that is wrapped is of a body that broke off.
		if err == io.EOF {
			return nil, http.ErrMissingFile
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() == name && part.FileName() != "" {
			return part, nil
		}
	}
}

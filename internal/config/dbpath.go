package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/barancezayirli/formward/internal/backup"
)

// The data file's names. An install made before the new name keeps the old one:
// renaming a live database is a risk with nothing to gain.
const (
	oldDataFile = "dsforms.db"
	newDataFile = "formward.db"
)

// logSuffix names SQLite's write-ahead log beside a data file.
const logSuffix = "-wal"

// lstat is a variable only for the tests, which move the file between two looks,
// as a restore does. Every look at a name in the data file's folder goes through
// it.
var lstat = os.Lstat

// DataFile is the data file the server and every command use. One that is New is
// not there yet and is made by store.New. Any other was found, and store.Open
// opens it without ever making one: it can be gone by then, set aside by a
// restore, and an empty one in its place would cost the owner both copies.
type DataFile struct {
	Path string
	New  bool
}

// ResolveDBPath says which data file that is. Stub: New is never set, and the
// callers still use store.New for every file.
func ResolveDBPath() (DataFile, error) {
	path, err := resolvePath()
	return DataFile{Path: path}, err
}

// resolvePath returns the data file the server and every command use: DB_PATH
// when it is set, else the one in the data folder. It only looks; it never
// creates, moves or removes. It refuses, with what was found and what to do,
// where opening a file could show an empty install beside data that is there.
func resolvePath() (string, error) {
	path := os.Getenv("DB_PATH")
	switch {
	case path == "":
		return defaultDataFile()
	case path == ":memory:" || strings.HasPrefix(path, "file:"):
		// Not a file's name but an instruction to SQLite, passed on as it is.
		return path, nil
	}
	f, err := lookAt(path)
	if err != nil {
		return "", err
	}
	if f.lostItsDataFile() {
		return "", errors.New(f.lostLog())
	}
	return f.open()
}

// defaultDataFile chooses between the two names in the data folder.
func defaultDataFile() (string, error) {
	older, err := lookAt(filepath.Join(dataDir, oldDataFile))
	if err != nil {
		return "", err
	}
	newer, err := lookAt(filepath.Join(dataDir, newDataFile))
	if err != nil {
		return "", err
	}

	var lost []string
	for _, f := range []dataFile{older, newer} {
		if f.lostItsDataFile() {
			lost = append(lost, f.lostLog())
		}
	}
	if len(lost) > 0 {
		return "", errors.New(strings.Join(lost, " "))
	}

	switch {
	case older.there() && newer.there():
		return "", fmt.Errorf("Found both %s and %s. Set DB_PATH to the one to use.", older.path, newer.path)
	case older.there() && newer.onlyParked():
		return "", fileAndParked(older, newer)
	case newer.there() && older.onlyParked():
		return "", fileAndParked(newer, older)
	case older.onlyParked() && newer.onlyParked():
		return "", fmt.Errorf("Found only %s and %s, the copies interrupted restores set aside. "+
			"Move the one to use back to its name without %s, and start again.",
			older.parkedPath(), newer.parkedPath(), backup.RollbackSuffix)
	case older.there() || older.onlyParked():
		return older.open()
	}
	return newer.open()
}

func fileAndParked(file, other dataFile) error {
	return fmt.Errorf("Found both %s and %s, the copy an interrupted restore set aside. "+
		"Set DB_PATH to %s to use it, or move the copy back to %s and set DB_PATH to that.",
		file.path, other.parkedPath(), file.path, other.path)
}

type kind int

const (
	absent  kind = iota
	empty        // a file with nothing in it
	filled       // a file with something in it
	notFile      // a folder, a link that leads nowhere, or the like
)

// dataFile is one data file's place, with what is there and beside it.
type dataFile struct {
	path   string
	kind   kind
	parked bool // the copy an interrupted restore set aside is there
	log    bool // there is a log with something in it
}

func (f dataFile) parkedPath() string { return f.path + backup.RollbackSuffix }

// onlyParked: what this file held is in the parked copy alone. A file with
// nothing in it holds none of it.
func (f dataFile) onlyParked() bool { return f.parked && (f.kind == absent || f.kind == empty) }

// there: something is in this file's place that a choice must take into account.
func (f dataFile) there() bool { return f.kind != absent && !f.onlyParked() }

// lostItsDataFile: SQLite drops the log of a file that is missing or has nothing
// in it, and with it messages that are nowhere else.
func (f dataFile) lostItsDataFile() bool { return f.log && (f.kind == absent || f.kind == empty) }

func (f dataFile) lostLog() string {
	beside := ""
	if f.parked {
		beside = fmt.Sprintf(" (%s, the copy an interrupted restore set aside, is there too)", f.parkedPath())
	}
	return fmt.Sprintf("%s may hold messages that are nowhere else, and %s, the data file it belongs to, "+
		"is missing or empty%s. Put that data file back and start again.", f.path+logSuffix, f.path, beside)
}

// open is the answer for a file that was chosen.
func (f dataFile) open() (string, error) {
	if f.onlyParked() {
		return "", fmt.Errorf("%s is missing or empty, and %s, the copy an interrupted restore set aside, is there. "+
			"Move it back to %s and start again.", f.path, f.parkedPath(), f.path)
	}
	if f.kind == notFile {
		return "", fmt.Errorf("%s is not a data file: it is a folder, or a link that leads nowhere. "+
			"Put the data file there, or set DB_PATH to the data file, and start again.", f.path)
	}
	return f.path, nil
}

// lookAt reads what is at a data file's place. Its folder must be there and
// readable: a folder that cannot be looked into is not an empty one.
func lookAt(path string) (dataFile, error) {
	f := dataFile{path: path}
	folder := filepath.Dir(path)
	info, err := os.Stat(folder)
	if err == nil && !info.IsDir() {
		err = syscall.ENOTDIR
	}
	if err != nil {
		return f, unreadable(folder, err)
	}
	if f.kind, _, err = kindOf(path); err != nil {
		return f, unreadable(folder, err)
	}
	logKind, _, err := kindOf(path + logSuffix)
	if err != nil {
		return f, unreadable(folder, err)
	}
	f.log = logKind == filled
	_, there, err := kindOf(f.parkedPath())
	if err != nil {
		return f, unreadable(folder, err)
	}
	f.parked = there
	return f, nil
}

// kindOf says what is at path, following a link; there is false when nothing,
// not even a link, has that name.
func kindOf(path string) (k kind, there bool, err error) {
	info, err := lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return absent, false, nil
	}
	if err != nil {
		return absent, false, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		info, err = os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return notFile, true, nil
		}
		if err != nil {
			return absent, true, err
		}
	}
	switch {
	case !info.Mode().IsRegular():
		return notFile, true, nil
	case info.Size() == 0:
		return empty, true, nil
	}
	return filled, true, nil
}

// unreadable is the refusal for a data folder that does not give an answer.
func unreadable(folder string, err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Errorf("Cannot read the data folder %s: %w. Make sure it is there and that this user can read it.", folder, err)
}

package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/sqlfile"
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
	Path string // a file's name, or the file: address that was set
	New  bool
	// link is the name that was chosen, when it is a link and Path is what it
	// leads to: a restore must change that file and leave the link.
	link string
}

// Name is the file's name, also when Path is an address.
func (d DataFile) Name() string {
	name, _, memory := sqlfile.Parse(d.Path)
	if memory || name == d.Path {
		return d.Path
	}
	if clean, err := sqlfile.Clean(name); err == nil {
		return clean
	}
	return name
}

// ParkedCopies are the copies and logs an interrupted restore set aside that lie
// beside a data file which is in use. They can hold more than the file does.
func (d DataFile) ParkedCopies() []string {
	if _, _, memory := sqlfile.Parse(d.Path); memory || d.New {
		return nil
	}
	name := d.link
	if name == "" {
		name = d.Name()
	}
	f, err := lookAt(name)
	if err != nil {
		// The file was already chosen; a look that fails now warns of nothing.
		return nil
	}
	return f.copies()
}

// restoreAdvice ends every refusal that a running restore can cause.
const restoreAdvice = "If a restore is running, wait and try again."

// ResolveDBPath says which data file the server and every command use: DB_PATH
// when it is set, else the one in the data folder. It only looks; it never
// creates, moves or removes. It refuses, with what was found and what to do,
// where opening a file could show an empty install beside data that is there.
func ResolveDBPath() (DataFile, error) {
	d, err := resolveOnce()
	if err == nil && d.New {
		// A restore moves files while we look, and one look can miss them all.
		// Whatever it had moved by then is in its place for a second one.
		return resolveOnce()
	}
	return d, err
}

func resolveOnce() (DataFile, error) {
	set := os.Getenv("DB_PATH")
	if set == "" {
		return defaultDataFile()
	}
	name, query, memory := sqlfile.Parse(set)
	if memory {
		return DataFile{Path: set, New: true}, nil
	}
	address := name != set
	if !address {
		// Options after a plain name never reached SQLite, so they are dropped.
		if i := strings.IndexByte(name, '?'); i >= 1 {
			name = name[:i]
		}
	}
	clean, err := sqlfile.Clean(name)
	if err != nil {
		return DataFile{}, unreadable(name, err)
	}
	f, err := lookAt(clean)
	if err != nil {
		return DataFile{}, err
	}
	if f.lostItsDataFile() {
		return DataFile{}, errors.New(f.lostLog())
	}
	d, err := f.open()
	if err == nil && address {
		if d.link == "" {
			d.Path = set
		} else {
			d.Path = sqlfile.Address(d.Path, query)
		}
	}
	return d, err
}

// defaultDataFile chooses between the two names in the data folder.
func defaultDataFile() (DataFile, error) {
	older, err := lookAt(filepath.Join(dataDir, oldDataFile))
	if err != nil {
		return DataFile{}, err
	}
	newer, err := lookAt(filepath.Join(dataDir, newDataFile))
	if err != nil {
		return DataFile{}, err
	}

	var lost []string
	for _, f := range []dataFile{older, newer} {
		if f.lostItsDataFile() {
			lost = append(lost, f.lostLog())
		}
	}
	if len(lost) > 0 {
		return DataFile{}, errors.New(strings.Join(lost, "\n"))
	}

	switch {
	case older.there() && newer.there():
		return DataFile{}, fmt.Errorf("Found both %s and %s. Set DB_PATH to the one to use.\n%s\n%s",
			older.path, newer.path, older.describe(), newer.describe())
	case older.there() && newer.onlyParked():
		return DataFile{}, fileAndParked(older, newer)
	case newer.there() && older.onlyParked():
		return DataFile{}, fileAndParked(newer, older)
	case older.onlyParked() && newer.onlyParked():
		return DataFile{}, fmt.Errorf("Found only %s, which interrupted restores set aside.\n"+
			restoreAdvice+"\nIf none is, move those to use back to their names without %s, and start again.",
			strings.Join(append(older.copies(), newer.copies()...), " and "), backup.RollbackSuffix)
	case older.there() || older.onlyParked():
		return older.open()
	}
	return newer.open()
}

func fileAndParked(file, other dataFile) error {
	if len(other.parked) == 0 {
		log := other.parkedLogs[0]
		return fmt.Errorf("Found both %s and %s, a log an interrupted restore set aside without its data file.\n"+
			restoreAdvice+"\nTo use %s, set DB_PATH to it, or move the log to another folder.", file.path, log, file.path)
	}
	aside := other.aside()
	return fmt.Errorf("Found both %s and %s, set aside by an interrupted restore.\n"+
		restoreAdvice+"\nTo use %s, set DB_PATH to it.\nTo use what was set aside, %s and set DB_PATH to %s.",
		file.path, strings.Join(aside, " and "), file.path, moveBack(aside), original(aside[0]))
}

// original is the name a file had before a restore set it aside.
func original(parked string) string {
	i := strings.LastIndex(parked, backup.RollbackSuffix)
	return parked[:i] + parked[i+len(backup.RollbackSuffix):]
}

// moveBack says how to give what was set aside its names again.
func moveBack(aside []string) string {
	if len(aside) == 1 {
		return "move it back to " + original(aside[0])
	}
	return fmt.Sprintf("move both back, to %s and %s,", original(aside[0]), original(aside[1]))
}

type kind int

const (
	absent  kind = iota
	empty        // a file with nothing in it
	filled       // a file with something in it
	notFile      // a folder, a link that leads nowhere, or the like
)

// dataFile is one data file's place, with what is there and beside it. Where the
// place is a link, SQLite keeps the log beside what it leads to, so the log and
// the parked copy are looked for beside both.
type dataFile struct {
	path     string
	kind     kind
	dangling bool        // a link that leads nowhere
	info     fs.FileInfo // of the file, when there is one
	target   string      // what the place leads to: path itself unless it is a link
	changed  time.Time   // the last change of the file or of a log beside it
	parked   []string    // the copies an interrupted restore set aside
	// parkedLogs are the logs it set aside that have something in them.
	parkedLogs []string
	logs       []string // the names that have a log with something in it beside them
}

// copies is everything a restore set aside and left here.
func (f dataFile) copies() []string { return slices.Concat(f.parked, f.parkedLogs) }

// aside is the parked copy to name in a message, with its log if that has
// something in it. There must be a parked copy.
func (f dataFile) aside() []string {
	aside := []string{f.parked[0]}
	if slices.Contains(f.parkedLogs, f.parked[0]+logSuffix) {
		aside = append(aside, f.parked[0]+logSuffix)
	}
	return aside
}

// holdsNothing: whatever this install had is not in the file.
func (f dataFile) holdsNothing() bool { return f.kind == absent || f.kind == empty || f.dangling }

// onlyParked: what this file held is in what was set aside alone.
func (f dataFile) onlyParked() bool { return len(f.copies()) > 0 && f.holdsNothing() }

// there: something is in this file's place that a choice must take into account.
func (f dataFile) there() bool { return f.kind != absent && !f.onlyParked() }

// lostItsDataFile: SQLite drops the log of a file that is missing or has nothing
// in it, and with it messages that are nowhere else.
func (f dataFile) lostItsDataFile() bool { return len(f.logs) > 0 && f.holdsNothing() }

func (f dataFile) lostLog() string {
	var beside string
	for _, parked := range f.copies() {
		beside += fmt.Sprintf("%s, the copy an interrupted restore set aside, is there too.\n"+restoreAdvice+"\n", parked)
	}
	said := make([]string, len(f.logs))
	for i, name := range f.logs {
		said[i] = fmt.Sprintf("%s may hold messages that are nowhere else.\n"+
			"Its data file, %s, is missing or empty.\n%s"+
			"Put that data file back and start again,\nor move the log to another folder if you do not need it.",
			name+logSuffix, name, beside)
	}
	return strings.Join(said, "\n")
}

// describe is one line that tells this file apart from another.
func (f dataFile) describe() string {
	if f.info == nil {
		return f.path + ": not a data file."
	}
	return fmt.Sprintf("%s: %d bytes, last changed %s.", f.path, f.info.Size(), f.changed.Format("2006-01-02 15:04"))
}

// open is the answer for a file that was chosen.
func (f dataFile) open() (DataFile, error) {
	if f.onlyParked() {
		if len(f.parked) == 0 {
			return DataFile{}, fmt.Errorf("%s is missing or empty.\n%s, a log an interrupted restore set aside, "+
				"may hold messages that are nowhere else.\n"+restoreAdvice+"\nIf none is, put its data file back "+
				"and move the log back to %s,\nor move the log to another folder if you do not need it.",
				f.path, f.parkedLogs[0], original(f.parkedLogs[0]))
		}
		aside := f.aside()
		return DataFile{}, fmt.Errorf("%s is missing or empty.\n%s, set aside by an interrupted restore, is there.\n"+
			restoreAdvice+"\nIf none is, %s and start again.", f.path, strings.Join(aside, " and "), moveBack(aside))
	}
	if f.kind == notFile {
		return DataFile{}, fmt.Errorf("%s is not a data file: it is a folder, or a link that leads nowhere.\n"+
			"Put the data file there, or set DB_PATH to the data file, and start again.", f.path)
	}
	if f.target != f.path {
		return DataFile{Path: f.target, link: f.path}, nil
	}
	return DataFile{Path: f.path, New: f.kind == absent}, nil
}

// lookAt reads what is at a data file's place. Its folder must be there and
// readable: a folder that cannot be looked into is not an empty one. It looks at
// the file, then its log, then its parked copy.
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

	target, info, err := follow(path)
	if errors.Is(err, syscall.ELOOP) {
		return f, fmt.Errorf("%s is a link that leads back to itself, in a loop.\n"+
			"Put the data file there, or set DB_PATH to the data file, and start again.", path)
	}
	if err != nil {
		return f, unreadable(folder, err)
	}
	f.target = target
	switch {
	case info == nil && target == path:
		f.kind = absent
	case info == nil:
		f.kind, f.dangling = notFile, true
	case !info.Mode().IsRegular():
		f.kind = notFile
	case info.Size() == 0:
		f.kind, f.info, f.changed = empty, info, info.ModTime()
	default:
		f.kind, f.info, f.changed = filled, info, info.ModTime()
	}

	names := []string{path}
	if target != path {
		names = append(names, target)
	}
	for _, name := range names {
		_, log, err := follow(name + logSuffix)
		if err != nil {
			return f, unreadable(folder, err)
		}
		if log != nil && log.Mode().IsRegular() && log.Size() > 0 {
			f.logs = append(f.logs, name)
			if log.ModTime().After(f.changed) {
				f.changed = log.ModTime()
			}
		}
	}
	for _, name := range names {
		parked := name + backup.RollbackSuffix
		_, err := lstat(parked)
		switch {
		case err == nil:
			f.parked = append(f.parked, parked)
		case !errors.Is(err, fs.ErrNotExist):
			return f, unreadable(folder, err)
		}
		_, log, err := follow(parked + logSuffix)
		if err != nil {
			return f, unreadable(folder, err)
		}
		if log != nil && log.Mode().IsRegular() && log.Size() > 0 {
			f.parkedLogs = append(f.parkedLogs, parked+logSuffix)
		}
	}
	return f, nil
}

// mostLinks is how many links in a row are followed before they are a loop.
const mostLinks = 40

// follow says where path leads and what is there. info is nil when nothing is;
// target is then the name that is missing, path itself unless it is a link.
func follow(path string) (target string, info fs.FileInfo, err error) {
	target = path
	for range mostLinks {
		info, err = lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return target, nil, nil
		}
		if err != nil {
			return target, nil, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return target, info, nil
		}
		next, err := os.Readlink(target)
		if errors.Is(err, fs.ErrNotExist) {
			return target, nil, nil // gone since the look at it
		}
		if err != nil {
			return target, nil, err
		}
		if !filepath.IsAbs(next) {
			next = filepath.Dir(target) + "/" + next
		}
		clean, err := sqlfile.Clean(next)
		if errors.Is(err, fs.ErrNotExist) {
			return next, nil, nil
		}
		if err != nil {
			return target, nil, err
		}
		target = clean
	}
	return target, nil, syscall.ELOOP
}

// unreadable is the refusal for a data folder that does not give an answer.
func unreadable(folder string, err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Errorf("Cannot read the data folder %s: %w.\nMake sure it is there and that this user can read it.", folder, err)
}

package sqlfile

import (
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
)

// What a database keeps beside its file, by what is added to the file's name.
// SQLite plays a journal or a log into whatever file has the name it is beside,
// so the file and these are moved, removed and named together.
const (
	Journal = "-journal"
	Log     = "-wal"
	Shared  = "-shm"
)

// Aside is what a restore of a version up to 1.3.0 added to a database's name for
// the one it set aside. A restore moves nothing any more; one that was interrupted
// then can still have left the only copy of messages.
const Aside = ".rollback"

// Files lists what is added to a database's name for each of its files.
func Files() []string { return []string{Journal, Log, Shared, ""} }

// Standing is what stands beside one database's name.
type Standing struct {
	Name    string
	Logs    []string  // the journal and log beside Name that hold something
	Changed time.Time // the last change of one of them

	Parked     string   // the file a restore set aside, "" when there is none
	ParkedLogs []string // its journal and log that hold something
	Left       []string // every file of it that is there, but no shared memory alone
}

// Look says what stands beside name. look follows links and there does not; both
// give nil and no error when nothing is there.
func Look(name string, there, look func(string) (fs.FileInfo, error)) (Standing, error) {
	s := Standing{Name: name}
	filled := func(path string) (fs.FileInfo, error) {
		info, err := look(path)
		if err != nil || info == nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return nil, err
		}
		return info, nil
	}
	for _, part := range []string{Journal, Log} {
		info, err := filled(name + part)
		if err != nil {
			return s, err
		}
		if info != nil {
			s.Logs = append(s.Logs, name+part)
			if info.ModTime().After(s.Changed) {
				s.Changed = info.ModTime()
			}
		}
	}
	// The file before its logs: that restore removed or moved back the logs first,
	// so a file that is gone here has taken its logs with it.
	for _, part := range []string{"", Journal, Log, Shared} {
		parked := name + Aside + part
		info, err := there(parked)
		if err != nil {
			return s, err
		}
		// Shared memory without its file holds no message, and nobody's lock.
		if info == nil || part == Shared && s.Parked == "" {
			continue
		}
		s.Left = append(s.Left, parked)
		switch part {
		case "":
			s.Parked = parked
		case Journal, Log:
			info, err := filled(parked)
			if err != nil {
				return s, err
			}
			if info != nil {
				s.ParkedLogs = append(s.ParkedLogs, parked)
			}
		}
	}
	return s, nil
}

// LookOnDisk is Look with the file system as it is.
func LookOnDisk(name string) (Standing, error) {
	nothing := func(info fs.FileInfo, err error) (fs.FileInfo, error) {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return info, err
	}
	return Look(name,
		func(path string) (fs.FileInfo, error) { return nothing(os.Lstat(path)) },
		func(path string) (fs.FileInfo, error) { return nothing(os.Stat(path)) })
}

// The words for what to do with files. Every message that asks an owner to move
// one is made of these, with each file's whole name.

// List is "a", "a and b" or "a, b and c".
func List(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Original is the name a file had before a restore set it aside.
func Original(parked string) string {
	i := strings.LastIndex(parked, Aside)
	return parked[:i] + parked[i+len(Aside):]
}

// Move says to give each of parked its name again; to is " to " or " back to ".
// onto, when given, is the database that gets them: the one a link leads to,
// for what stands beside the link, which is never replaced.
func Move(parked []string, to string, onto ...string) string {
	each := make([]string, len(parked))
	for i, name := range parked {
		goal := Original(name)
		if len(onto) > 0 {
			goal = onto[0] + name[strings.LastIndex(name, Aside)+len(Aside):]
		}
		each[i] = name + to + goal
	}
	return "move " + List(each)
}

// Away says to take files out of the folder.
func Away(files []string) string { return "move " + List(files) + " to another folder" }

// SameKind says whether one of others is of the kind of log: a journal for a
// journal, a log for a log.
func SameKind(log string, others []string) bool {
	kind := Log
	if strings.HasSuffix(log, Journal) {
		kind = Journal
	}
	return slices.ContainsFunc(others, func(name string) bool { return strings.HasSuffix(name, kind) })
}

// Return says how to have a database again that a restore set aside: parked is
// its file and then its logs, logs are what stands beside the empty place, and
// empty says that a file with nothing in it is there. A journal or log beside
// the place is the parked file's, unless that has one of the same kind aside
// too (a restore moves the two one after the other), or it is a journal beside
// an empty file: then it would be played into the wrong file. leave is what to
// say about those that stay, or "".
func Return(parked, logs []string, empty bool) (do, leave string) {
	var away []string
	for _, log := range logs {
		if SameKind(log, parked[1:]) || empty && strings.HasSuffix(log, Journal) {
			away = append(away, log)
		} else {
			leave += " Leave " + log + " where it is."
		}
	}
	do = Move(parked, " back to ")
	if len(away) > 0 {
		do = Away(away) + " and then " + do
	}
	return do, leave
}

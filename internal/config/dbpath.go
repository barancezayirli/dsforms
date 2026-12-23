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

	"github.com/barancezayirli/formward/internal/sqlfile"
)

// The data file's names. An install made before the new name keeps the old one:
// renaming a live database is a risk with nothing to gain.
const (
	oldDataFile = "dsforms.db"
	newDataFile = "formward.db"
)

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

// ParkedCopies are the copies, logs and journals an interrupted restore set aside that lie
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

// DataBeside are the files with data that lie, by one of the app's two names,
// beside a path that was set and has no data file yet, with what a restore set
// aside there. The start goes on, for the path was chosen: this is only to say.
func (d DataFile) DataBeside() []string {
	if _, _, memory := sqlfile.Parse(d.Path); memory || !d.New {
		return nil
	}
	own := filepath.Clean(d.Name())
	var found []string
	for _, name := range []string{oldDataFile, newDataFile} {
		f, err := lookAt(filepath.Join(filepath.Dir(own), name))
		if err != nil {
			// The path was chosen; a look that fails now warns of nothing.
			continue
		}
		if f.path != own && f.kind == filled {
			found = append(found, f.path)
		}
		found = append(found, f.copies()...)
	}
	return found
}

// UnusedLogs says of each log and journal beside a link to the data file that
// SQLite does not read it. ResolveDBPath has refused where a start would make
// one of no use: what is left here can only be kept.
func (d DataFile) UnusedLogs() []string {
	if d.link == "" {
		return nil
	}
	f, err := lookAt(d.link)
	if err != nil {
		// The file was already chosen; a look that fails now warns of nothing.
		return nil
	}
	var said []string
	for _, log := range f.beside[0].Logs {
		said = append(said, f.notUsed([]string{log})+" "+sentence(sqlfile.Away([]string{log})))
	}
	return said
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
	if errors.Is(err, syscall.ELOOP) {
		return DataFile{}, loop(name)
	}
	if err != nil {
		return DataFile{}, unreadable(name, err)
	}
	f, err := lookAt(clean)
	if err != nil {
		return DataFile{}, err
	}
	if fault := f.fault(); fault != "" {
		return DataFile{}, errors.New(fault)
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

	var faults []string
	for _, f := range []dataFile{older, newer} {
		if fault := f.fault(); fault != "" {
			faults = append(faults, fault)
		}
	}
	if len(faults) > 0 {
		return DataFile{}, errors.New(strings.Join(faults, "\n"))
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
		return DataFile{}, bothParked(older, newer)
	case older.there() || older.onlyParked():
		return older.open()
	}
	return newer.open()
}

// fileAndParked is the refusal for a data file, and beside it what a restore set
// aside under the other name.
func fileAndParked(file, other dataFile) error {
	if other.parked() == nil {
		return fmt.Errorf("Found %s, and %s, set aside by an interrupted restore without its data file.\n"+
			restoreAdvice+"\nTo use %s, set DB_PATH to it.", file.path, sqlfile.List(other.parkedLogs()), file.path)
	}
	return fmt.Errorf("Found %s, and %s set aside by an interrupted restore.\n"+
		restoreAdvice+"\nTo use %s, set DB_PATH to it.\n%s",
		file.path, sqlfile.List(other.parked()), file.path, other.toUse())
}

func bothParked(older, newer dataFile) error {
	var ways []string
	for _, f := range []dataFile{older, newer} {
		if f.parked() != nil {
			ways = append(ways, f.toUse())
		}
	}
	if len(ways) == 0 {
		return errors.New(older.logsAlone() + "\n" + newer.logsAlone())
	}
	return fmt.Errorf("Found only %s, set aside by interrupted restores.\n"+restoreAdvice+"\n%s",
		sqlfile.List(append(older.copies(), newer.copies()...)), strings.Join(ways, "\n"))
}

type kind int

const (
	absent  kind = iota
	empty        // a file with nothing in it
	filled       // a file with something in it
	notFile      // a folder, a link that leads nowhere, or the like
)

// dataFile is one data file's place, with what is there and beside it. Where the
// place is a link, SQLite keeps the log beside what it leads to, so what stands
// beside both names counts.
type dataFile struct {
	path     string
	kind     kind
	dangling bool        // a link that leads nowhere
	info     fs.FileInfo // of the file, when there is one
	target   string      // what the place leads to: path itself unless it is a link
	changed  time.Time   // the last change of the file or of a log beside it
	beside   []sqlfile.Standing
}

// at is what stands beside the name the data file has: what the place leads to,
// when it is a link. SQLite keeps the logs there, and there alone.
func (f dataFile) at() sqlfile.Standing { return f.beside[len(f.beside)-1] }

// parked is the file a restore set aside for this place and then its logs, or
// nil when there is no such file. The one beside the data file's own name comes
// before the one beside a link to it.
func (f dataFile) parked() []string {
	for i := len(f.beside) - 1; i >= 0; i-- {
		if s := f.beside[i]; s.Parked != "" {
			return append([]string{s.Parked}, s.ParkedLogs...)
		}
	}
	return nil
}

// linked: the data file's place is a link, so beside[0] is what stands beside
// the link itself, which SQLite never reads.
func (f dataFile) linked() bool { return len(f.beside) > 1 }

// putBack says how to have the parked file again, under the data file's own
// name. A link to it is never replaced.
func (f dataFile) putBack() (do, leave string) {
	if f.at().Parked != "" {
		return sqlfile.Return(f.parked(), f.at().Logs, f.kind == empty)
	}
	return f.fromLink(), ""
}

// fromLink says how to use the copy beside the link, as the file the link leads
// to. What stands beside the link is the copy's own, unless that has one of the
// same kind aside; what stands beside the target is another file's.
func (f dataFile) fromLink() string {
	link, to := f.beside[0], f.at().Name
	away := slices.Clone(f.at().Logs)
	var own []string
	for _, log := range link.Logs {
		if sqlfile.SameKind(log, link.ParkedLogs) {
			away = append(away, log)
		} else {
			own = append(own, log)
		}
	}
	do := sqlfile.Move(f.parked(), " to ", to)
	if len(own) > 0 {
		do += " and " + moveOver(own, link.Name, to)
	}
	if len(away) > 0 {
		do = sqlfile.Away(away) + " and then " + do
	}
	return do
}

// moveOver says to move the logs beside one name to beside another.
func moveOver(logs []string, from, to string) string {
	each := make([]string, len(logs))
	for i, log := range logs {
		each[i] = log + " to " + to + strings.TrimPrefix(log, from)
	}
	return "move " + sqlfile.List(each)
}

// sentence makes what to do a sentence of its own.
func sentence(do string) string { return strings.ToUpper(do[:1]) + do[1:] + "." }

func (f dataFile) parkedLogs() (logs []string) {
	for _, s := range f.beside {
		logs = append(logs, s.ParkedLogs...)
	}
	return logs
}

// copies is everything that holds something and that a restore set aside here.
func (f dataFile) copies() (copies []string) {
	for _, s := range f.beside {
		if s.Parked != "" {
			copies = append(copies, s.Parked)
		}
	}
	return append(copies, f.parkedLogs()...)
}

// holdsNothing: whatever this install had is not in the file.
func (f dataFile) holdsNothing() bool { return f.kind == absent || f.kind == empty || f.dangling }

// onlyParked: what this file held is in what was set aside alone.
func (f dataFile) onlyParked() bool { return len(f.copies()) > 0 && f.holdsNothing() }

// there: something is in this file's place that a choice must take into account.
func (f dataFile) there() bool { return f.kind != absent && !f.onlyParked() }

// fault is why nothing may be opened while this place is as it is, or "". What
// stands beside one name is judged on its own, never with the other name's.
func (f dataFile) fault() string {
	var said []string
	switch {
	case !f.holdsNothing():
		for _, s := range f.beside {
			said = append(said, f.stillAside(s))
		}
		if f.linked() {
			said = append(said, f.leftBesideLink())
		}
	case f.at().Parked != "":
		// That is what to have back, and open says how.
	case f.linked() && f.beside[0].Parked != "" && len(f.at().Logs)+len(f.beside[0].Logs) > 0:
		return f.copyOrFile()
	default:
		if len(f.at().Logs) > 0 {
			said = append(said, f.lost(f.at()))
		}
		if f.linked() {
			said = append(said, f.leftBesideLink())
		}
	}
	said = slices.DeleteFunc(said, func(s string) bool { return s == "" })
	return strings.Join(said, "\n")
}

// copyOrFile is the refusal for a data file that is missing, with a copy beside
// the link to it, and a log or journal beside one of the two names: either the
// file is had back, or the copy is used.
func (f dataFile) copyOrFile() string {
	file := f.at().Name
	verb := "is"
	if len(f.parked()) > 1 {
		verb = "are"
	}
	return fmt.Sprintf("%s is missing or empty.\n%s, set aside by an interrupted restore, %s beside a link to it.\n"+
		restoreAdvice+"\nPut %s back and start again, or %s.",
		file, sqlfile.List(f.parked()), verb, file, f.fromLink())
}

// notUsed says what a log or journal beside a link is.
func (f dataFile) notUsed(logs []string) string {
	verb, they := "is", "It"
	if len(logs) > 1 {
		verb, they = "are", "They"
	}
	return fmt.Sprintf("%s %s not used: %s leads to %s. %s may hold messages that are nowhere else.",
		sqlfile.List(logs), verb, f.beside[0].Name, f.at().Name, they)
}

// leftBesideLink is the fault of a log or journal beside the link: its owner may
// have moved the data file away from there without it. A log of the same kind
// where the link leads shows that the file has been in use since, and then the
// one beside the link can only be kept: the start says so and goes on.
func (f dataFile) leftBesideLink() string {
	link, file := f.beside[0], f.at().Name
	var ask, away []string
	for _, log := range link.Logs {
		if sqlfile.SameKind(log, f.at().Logs) {
			away = append(away, log)
		} else {
			ask = append(ask, log)
		}
	}
	missing := f.holdsNothing()
	if len(ask) == 0 && (!missing || len(away) == 0) {
		return ""
	}
	said, do := ask, ""
	if missing {
		said = link.Logs
		if len(f.at().Logs) == 0 {
			do = "Put " + file + " back. "
		}
		if len(away) > 0 {
			do += sentence(sqlfile.Away(away)) + " "
		}
	}
	if len(ask) > 0 {
		do += "If you moved " + link.Name + " to " + file + " and have not started the app since, " +
			moveOver(ask, link.Name, file) + ". If not, " + sqlfile.Away(ask) + "."
	}
	return f.notUsed(said) + "\n" + do + "\nThen start again."
}

// lost is the fault of a journal or log beside a name whose data file is missing
// or empty: SQLite drops it, and with it messages that are nowhere else.
func (f dataFile) lost(s sqlfile.Standing) string {
	// A start that was stopped while it made a new file leaves it empty, with a
	// journal. There is nothing to lose.
	begun := f.kind == empty && len(f.copies()) == 0 && !slices.ContainsFunc(s.Logs,
		func(log string) bool { return !strings.HasSuffix(log, sqlfile.Journal) })
	if begun {
		return ""
	}
	need := "it"
	if len(s.Logs) > 1 {
		need = "them"
	}
	file := f.at().Name
	return fmt.Sprintf("%s may hold messages that are nowhere else.\n"+
		"The data file, %s, is missing or empty.\nPut %s back and start again,\n"+
		"or move %s to another folder if you do not need %s.",
		sqlfile.List(s.Logs), file, file, sqlfile.List(s.Logs), need)
}

// stillAside is the fault of a data file that is back, or restored, while a log
// or journal is still set aside without its file: it can hold the newest
// messages of the file that was there before, and only the owner knows whether
// this is that file. A file with a log of the same kind has been in use since.
func (f dataFile) stillAside(s sqlfile.Standing) string {
	if s.Parked != "" || len(s.ParkedLogs) == 0 {
		return ""
	}
	file := f.at().Name
	var ask, away []string
	for _, log := range s.ParkedLogs {
		if sqlfile.SameKind(log, f.at().Logs) {
			away = append(away, log)
		} else {
			ask = append(ask, log)
		}
	}
	do := ""
	switch {
	case len(ask) == 0:
		do = "If none is, " + sqlfile.Away(away) + "."
	default:
		if len(away) > 0 {
			do = sentence(sqlfile.Away(away)) + "\n"
		}
		do += "If you moved " + s.Name + sqlfile.Aside + " back to " + file + ", " +
			sqlfile.Move(ask, " to ", file) + ". If not, " + sqlfile.Away(ask) + "."
	}
	return fmt.Sprintf("Found %s beside %s, set aside by an interrupted restore. "+
		"The newest messages may be there.\n"+restoreAdvice+"\n%s", sqlfile.List(s.ParkedLogs), file, do)
}

// logsAlone is the refusal for logs a restore set aside, without their file.
func (f dataFile) logsAlone() string {
	logs := f.parkedLogs()
	return fmt.Sprintf("%s is missing or empty.\nFound %s, set aside by an interrupted restore without the data file, "+
		"with messages that may be nowhere else.\n"+restoreAdvice+"\nIf none is, put %s back and %s, "+
		"or %s if you do not need what was set aside.",
		f.at().Name, sqlfile.List(logs), f.at().Name, sqlfile.Move(logs, " back to ", f.at().Name), sqlfile.Away(logs))
}

// toUse says how to use what was set aside for this place. It must have a parked
// file.
func (f dataFile) toUse() string {
	do, leave := f.putBack()
	return fmt.Sprintf("To use %s, %s and set DB_PATH to %s.%s", f.path, do, f.path, leave)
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
		parked := f.parked()
		if parked == nil {
			return DataFile{}, errors.New(f.logsAlone())
		}
		verb := "is"
		if len(parked) > 1 {
			verb = "are"
		}
		do, leave := f.putBack()
		return DataFile{}, fmt.Errorf("%s is missing or empty.\n%s, set aside by an interrupted restore, %s there.\n"+
			restoreAdvice+"\nIf none is, %s.%s\nThen start again.", f.path, sqlfile.List(parked), verb, do, leave)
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
// the file, then at what stands beside it.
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
		return f, loop(path)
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
		beside, err := sqlfile.Look(name, there, func(path string) (fs.FileInfo, error) {
			_, info, err := follow(path)
			return info, err
		})
		if err != nil {
			return f, unreadable(folder, err)
		}
		if beside.Changed.After(f.changed) {
			f.changed = beside.Changed
		}
		f.beside = append(f.beside, beside)
	}
	return f, nil
}

// there is what is at a name, a link itself and not what it leads to.
func there(path string) (fs.FileInfo, error) {
	info, err := lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return info, err
}

// follow is sqlfile.Follow, with this package's look at a name.
func follow(path string) (target string, info fs.FileInfo, err error) {
	return sqlfile.Follow(path, lstat)
}

// loop is the refusal for links that lead back to themselves.
func loop(path string) error {
	return fmt.Errorf("%s is a link that leads back to itself, in a loop.\n"+
		"Put the data file there, or set DB_PATH to the data file, and start again.", path)
}

// unreadable is the refusal for a data folder that does not give an answer.
func unreadable(folder string, err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return fmt.Errorf("Cannot read the data folder %s: %w.\nMake sure it is there and that this user can read it.", folder, err)
}

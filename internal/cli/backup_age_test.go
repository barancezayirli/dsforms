package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dirstate"
)

// "formward backup create" on the hosted service removes its own copies that are older than KEEP_BACKUPS_DAYS (T63 of
// phase 6), which is how long the page about privacy says that they are there. What is expected comes from LCH-R3, whose
// case says: only after the new one is whole, and nothing else in that folder. The driver is in offices_test.go, which sets 30 days.

const aDay = 24 * time.Hour

// madeOn is a whole copy made at that moment, by its name.
func (o *offices) madeOn(moment time.Time) string {
	o.t.Helper()
	o.at(moment)
	return filepath.Base(o.copies())
}

// isLeft fails unless the folder of the copies has these and nothing else.
func (o *offices) isLeft(when string, want ...string) {
	o.t.Helper()
	got := o.inBackups()
	slices.Sort(got)
	want = slices.Sorted(slices.Values(want))
	if !slices.Equal(got, want) {
		o.t.Errorf("LCH-R3 %s the folder has\n%q, want\n%q", when, got, want)
	}
}

func TestCopiesThatAreTooOldGoOnceANewOneIsWhole(t *testing.T) { // LCH-R3
	o := newOffices(t)
	// When a copy was made stands in its name: one that was moved to another disk has a new date there.
	first, second := o.madeOn(then), o.madeOn(then.Add(11*aDay))
	// One that is not whole has everybody's messages in it too.
	partly := "not-whole-" + wholeName + then.Add(aDay).Format(stamp)
	o.must(os.CopyFS(filepath.Join(o.backups, partly), os.DirFS(filepath.Join(o.backups, first))))
	o.must(os.Remove(filepath.Join(o.backups, partly, "orgs", o.box+".db")))

	third := o.madeOn(then.Add(30*aDay - 2*time.Hour))
	o.isLeft("two hours before the first is 30 days old", first, partly, second, third)

	o.at(then.Add(30*aDay + 2*time.Hour))
	said := works(t, "backup", "create")
	fourth := wholeName + then.Add(30*aDay+2*time.Hour).Format(stamp)
	o.isLeft("two hours after it", partly, second, third, fourth)
	if !strings.Contains(said, first) || strings.Contains(said, second) || strings.Contains(said, partly) {
		t.Errorf("LCH-R3 it says %q, want which copy it removed", said)
	}

	last := o.madeOn(then.Add(200 * aDay))
	o.isLeft("months later, with the newest one before it", fourth, last)
	o.isWhole(filepath.Join(o.backups, last), []string{o.box, o.acme, o.pub})

	// The setting is what counts, and it is read each time.
	next := o.madeOn(then.Add(201 * aDay))
	t.Setenv("KEEP_BACKUPS_DAYS", "7")
	seventh := o.madeOn(then.Add(208*aDay + time.Hour))
	o.isLeft("with another number of days", next, seventh)
}

// TestTwoWholeCopiesStayWhateverTheirAge: the new one and the newest whole one before it. After a long pause, or with a clock
// that is years ahead, one night would else take all but one.
func TestTwoWholeCopiesStayWhateverTheirAge(t *testing.T) { // LCH-R3
	o := newOffices(t)
	first, second := o.madeOn(then), o.madeOn(then.Add(aDay))
	// These are newer than the second, and none that everything could be put back from.
	partly := "not-whole-" + wholeName + then.Add(2*aDay).Format(stamp)
	o.must(os.CopyFS(filepath.Join(o.backups, partly), os.DirFS(filepath.Join(o.backups, second))))
	o.must(os.Remove(filepath.Join(o.backups, partly, "orgs", o.box+".db")))
	empty := wholeName + then.Add(3*aDay).Format(stamp)
	o.must(os.Mkdir(filepath.Join(o.backups, empty), 0o700))
	want := dirstate.Of(t, filepath.Join(o.backups, second))

	years := then.Add(20 * 365 * aDay)
	o.at(years)
	out, errOut, code := run("backup", "create")
	third := wholeName + years.Format(stamp)
	o.isLeft("years later", second, empty, third)
	if dirstate.Of(t, filepath.Join(o.backups, second)) != want {
		t.Error("LCH-R3 the one that stays is not as it was")
	}
	if code != 1 || !strings.Contains(out, "Backup created: ") || !strings.Contains(out, first) || !strings.Contains(errOut, empty) || strings.Contains(errOut, second) {
		t.Errorf("LCH-R3 it ends with %d, %q and %q; want 1 for the folder with nothing in it", code, out, errOut)
	}
	o.must(os.Remove(filepath.Join(o.backups, empty)))

	fourth := o.madeOn(years.Add(aDay))
	o.isLeft("once a further one stands beside it", third, fourth)
}

// staysOf makes a copy that finds an old one which it is to leave alone, and to name with why. It gives the new one.
func (o *offices) staysOf(moment time.Time, old string) string {
	o.t.Helper()
	o.at(moment)
	was := dirstate.Of(o.t, filepath.Join(o.backups, old))
	out, errOut, code := run("backup", "create")
	if code != 1 || !strings.Contains(out, "Backup created: ") || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, old) || !strings.Contains(errOut, "organization") {
		o.t.Errorf("LCH-R3 beside an old copy of another service it ends with %d, %q and %q; want 1, the new copy, and that %s has none of its organizations", code, out, errOut, old)
	}
	if now := dirstate.Of(o.t, filepath.Join(o.backups, old)); now != was {
		o.t.Errorf("LCH-R3 the old copy of another service is not as it was:\n%s\nwas\n%s", now, was)
	}
	return wholeName + moment.Format(stamp)
}

// TestAFolderWithNothingInItTakesNoRealCopyAway: the disk with the service's folder isn't there, for some nights, and the
// command makes the folder anew.
func TestAFolderWithNothingInItTakesNoRealCopyAway(t *testing.T) { // LCH-R3
	o := newOffices(t)
	real := o.madeOn(then)
	hostedIn(t, t.TempDir())
	var empty []string
	for n := range 3 {
		empty = append(empty, o.staysOf(then.Add(time.Duration(100+n)*aDay), real))
	}
	o.isLeft("after three nights without the disk", append([]string{real}, empty...)...)

	// The disk is back. Of copies with nothing in them none is the second good one.
	t.Setenv("HOSTED_DIR", o.dir)
	back := o.madeOn(then.Add(103 * aDay))
	o.isLeft("with the disk back", append([]string{real, back}, empty...)...)
	next := o.madeOn(then.Add(104 * aDay))
	o.isLeft("a day later", append([]string{back, next}, empty...)...)
	last := o.madeOn(then.Add(200 * aDay)) // one with nothing in it is too old some day, too
	o.isLeft("months later", next, last)
}

// TestTwoServicesInOneFolderTakeNothingFromEachOther: each has its own two, and says of the other's that they stay.
func TestTwoServicesInOneFolderTakeNothingFromEachOther(t *testing.T) { // LCH-R3
	o := newOffices(t)
	mine := o.madeOn(then)
	other := hostedIn(t, t.TempDir())
	works(t, "plan", "set", "small", "name=Small", "forms=9", "users=9", "messages=70", "held-days=9", "emails=9", "agents=yes", "twenty=yes", "freebie=yes", "own-name=yes")
	id := other.organization("Harbour", "nora@people.example")
	other.must(other.opens(id).Close())
	theirs := o.staysOf(then.Add(100*aDay), mine)
	o.isWhole(filepath.Join(o.backups, theirs), []string{id})

	t.Setenv("HOSTED_DIR", o.dir)
	second := o.madeOn(then.Add(100*aDay + time.Hour)) // the newest one before it is the other's
	o.isLeft("with one of its own and one of the other's before it", mine, theirs, second)
	third := o.madeOn(then.Add(101 * aDay))
	o.isLeft("with two of its own", theirs, second, third)
	fourth := o.staysOf(then.Add(200*aDay), theirs)
	o.isLeft("months later", theirs, third, fourth)
}

// TestOneOrganizationInCommonIsEnough: others came and went since.
func TestOneOrganizationInCommonIsEnough(t *testing.T) { // LCH-R3
	o := newOffices(t)
	old := o.madeOn(then)
	for _, id := range []string{o.box, o.acme} {
		databases := filepath.Join(o.backups, old, "orgs")
		o.must(os.Rename(filepath.Join(databases, id+".db"), filepath.Join(databases, "00000000-0000-4000-8000-"+id[len(id)-12:]+".db")))
	}
	next, last := o.madeOn(then.Add(aDay)), o.madeOn(then.Add(100*aDay))
	o.isLeft("months later", next, last)
}

// TestNothingElseInTheFolderGoes: whatever is not a copy exactly as the command makes it stays as it is, however old.
func TestNothingElseInTheFolderGoes(t *testing.T) { // LCH-R3
	o := newOffices(t)
	old := o.madeOn(then)
	o.madeOn(then.Add(aDay)) // so that it is not one of the two that stay
	made := filepath.Join(o.backups, old)
	of := func(day string) string { return wholeName + "2027-02-" + day + "-033000" }
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	o.must(os.CopyFS(elsewhere, os.DirFS(made)))
	like := func(name string, change func(folder string) error) string {
		t.Helper()
		folder := filepath.Join(o.backups, name)
		o.must(os.CopyFS(folder, os.DirFS(made)))
		o.must(change(folder))
		return name
	}
	writes := func(path string) error { return os.WriteFile(path, []byte("mine"), 0o600) }
	nothing := func(string) error { return nil }

	// These have the name of a copy, and what is in them is not that of one: somebody uses the folder. They are told so.
	odd := []string{
		like(of("01"), func(f string) error { return writes(filepath.Join(f, "notes.txt")) }),
		like(of("02"), func(f string) error { return writes(filepath.Join(f, "orgs", "notes.txt")) }),
		like(of("03"), func(f string) error { return os.Mkdir(filepath.Join(f, "exports"), 0o700) }),
		like(of("04"), func(f string) error { return os.Mkdir(filepath.Join(f, "orgs", "zz.db"), 0o700) }),
		like(of("05"), func(f string) error { return os.Symlink(elsewhere, filepath.Join(f, "orgs", "zz.db")) }),
		like(of("06"), func(f string) error { return os.Remove(filepath.Join(f, "service.db")) }),
		like(of("07"), func(f string) error {
			return errors.Join(os.Rename(filepath.Join(f, "orgs"), filepath.Join(f, "more")), os.Symlink(elsewhere, filepath.Join(f, "orgs")))
		}),
		like("not-whole-"+of("08"), func(f string) error { return writes(filepath.Join(f, "why.txt")) }),
	}
	// These are something else by their name or their kind, and nobody has to hear of them.
	stays := []string{
		like(of("10")+"-mine", nothing), like("my-"+of("11"), nothing), like(wholeName+"2027-02-31-033000", nothing), like(wholeName+"2027-02-12", nothing),
		like("copies-of-2026", nothing), like(strings.ToUpper(of("13")), nothing),
		of("14"), of("15"), "before-restore-" + o.box + "-2027-02-01-033000.db", "formward-2027-02-01.db", "notes.txt",
	}
	o.must(writes(filepath.Join(o.backups, of("14")))) // a file
	o.must(os.Symlink(elsewhere, filepath.Join(o.backups, of("15"))))
	for _, name := range stays[len(stays)-3:] {
		o.must(writes(filepath.Join(o.backups, name)))
	}
	when := then.Add(-400 * aDay)
	for _, name := range append(slices.Clone(odd), stays...) {
		if name != of("15") {
			o.must(os.Chtimes(filepath.Join(o.backups, name), when, when))
		}
	}
	was := map[string]string{}
	state := func(name string) string {
		if info, err := os.Lstat(filepath.Join(o.backups, name)); err != nil {
			return "gone"
		} else if !info.IsDir() {
			return info.Mode().String()
		}
		return dirstate.Of(t, filepath.Join(o.backups, name))
	}
	for _, name := range append(slices.Clone(odd), stays...) {
		was[name] = state(name)
	}
	outside := dirstate.Of(t, elsewhere)

	o.at(then.Add(100 * aDay))
	out, errOut, code := run("backup", "create")
	if code != 1 || !strings.Contains(out, "Backup created: ") {
		t.Errorf("LCH-R3 it ends with %d, %q and %q; want 1, as something too old stays", code, out, errOut)
	}
	if _, err := os.Stat(made); err == nil {
		t.Error("LCH-R3 the old copy is still there, so this tests nothing")
	}
	for name, before := range was {
		if now := state(name); now != before {
			t.Errorf("LCH-R3 %s is not as it was:\n%s\nwas\n%s", name, now, before)
		}
	}
	if dirstate.Of(t, elsewhere) != outside {
		t.Error("LCH-R3 a link in the folder led it to remove what is somewhere else")
	}
	for _, name := range odd {
		if !strings.Contains(errOut, name) {
			t.Errorf("LCH-R3 it does not say that %s stays, which is too old and has something else in it: %q", name, errOut)
		}
	}
	for _, name := range stays {
		if strings.Contains(errOut, name+" ") || strings.Contains(errOut, name+":") || strings.Contains(out, name+"\n") {
			t.Errorf("LCH-R3 it speaks of %s, which is none of its own: %q %q", name, out, errOut)
		}
	}
}

// TestNoCopyGoesWhereTheNewOneIsNotWhole: the old one may be the last that has everything.
func TestNoCopyGoesWhereTheNewOneIsNotWhole(t *testing.T) { // LCH-R3
	for name, breaks := range map[string]func(t *testing.T, o *offices){
		"an organization can't be read": func(t *testing.T, o *offices) {
			o.must(os.WriteFile(o.file(o.box), []byte(strings.Repeat("no database ", 900)), 0o600))
		},
		"nothing can be written": func(t *testing.T, o *offices) { t.Cleanup(mayNotWrite(t, o.backups)) },
	} {
		t.Run(name, func(t *testing.T) {
			o := newOffices(t)
			old := o.madeOn(then)
			o.madeOn(then.Add(aDay))
			before := dirstate.Of(t, filepath.Join(o.backups, old))
			o.at(then.Add(100 * aDay))
			breaks(t, o)
			if out, errOut, code := run("backup", "create"); code != 1 || strings.Contains(out, "created") {
				t.Errorf("it ends with %d, %q and %q, so this tests nothing", code, out, errOut)
			}
			if !slices.Contains(o.inBackups(), old) || dirstate.Of(t, filepath.Join(o.backups, old)) != before {
				t.Errorf("LCH-R3 the old copy is not as it was, and there is no whole new one: %q", o.inBackups())
			}
		})
	}
}

// TestWithoutTheNumberOfDaysACopyIsMadeAndNoneGoes: a copy too many is better than none, and whoever runs it hears why.
func TestWithoutTheNumberOfDaysACopyIsMadeAndNoneGoes(t *testing.T) { // LCH-R3
	for _, value := range []string{"", "0", "-30", "thirty", "3"} {
		t.Run("KEEP_BACKUPS_DAYS="+value, func(t *testing.T) {
			o := newOffices(t)
			old := o.madeOn(then)
			o.madeOn(then.Add(aDay))
			o.at(then.Add(100 * aDay))
			t.Setenv("KEEP_BACKUPS_DAYS", value)
			out, errOut, code := run("backup", "create")
			if code != 1 || !strings.Contains(out, "Backup created: ") || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, "KEEP_BACKUPS_DAYS") {
				t.Errorf("LCH-R3 it ends with %d, %q and %q; want 1, the new copy, and which setting is wrong", code, out, errOut)
			}
			if all := o.whole(); len(all) != 3 || !slices.Contains(all, old) {
				t.Errorf("LCH-R3 there are the copies %q, want the old ones and the new one", all)
			}
		})
	}
}

// TestAnOldCopyThatCanNotBeRemovedIsNamed: the page about privacy is not true until it is gone. What is left of one that
// was removed halfway never has the name of a whole copy, or somebody puts it back.
func TestAnOldCopyThatCanNotBeRemovedIsNamed(t *testing.T) { // LCH-R3
	o := newOffices(t)
	old, before := o.madeOn(then), o.madeOn(then.Add(aDay))
	may := o.staysFull(old)
	o.at(then.Add(100 * aDay))
	out, errOut, code := run("backup", "create")
	if code != 1 || !strings.Contains(out, "Backup created: ") || !strings.Contains(errOut, old) {
		t.Errorf("LCH-R3 it ends with %d, %q and %q; want 1, the new copy, and which one could not be removed", code, out, errOut)
	}
	for _, name := range o.whole() {
		o.isWhole(filepath.Join(o.backups, name), []string{o.box, o.acme, o.pub})
	}
	if strings.Contains(out, old) {
		t.Errorf("LCH-R3 it says %q, as if it were gone", out)
	}

	// The next copy takes away what is left. Whatever else has a name like that stays.
	like := []string{".removing-notes", ".removing-" + old + "-mine", ".removing-" + wholeName + "2027-02-01-033000"}
	o.must(errors.Join(os.Mkdir(filepath.Join(o.backups, like[0]), 0o700), os.Mkdir(filepath.Join(o.backups, like[1]), 0o700),
		os.WriteFile(filepath.Join(o.backups, like[2]), []byte("mine"), 0o600)))
	may()
	second := wholeName + then.Add(100*aDay).Format(stamp)
	third := o.madeOn(then.Add(101 * aDay))
	o.isLeft("a day later, when it can be removed", append(like, second, third)...)
	if slices.Contains(o.whole(), before) {
		t.Errorf("LCH-R3 %s is still there, with two newer ones", before)
	}
}

// staysFull keeps the databases of a copy from being removed, wherever it is by then, until may is called.
func (o *offices) staysFull(copied string) (may func()) {
	o.t.Helper()
	o.must(os.Chmod(filepath.Join(o.backups, copied, "orgs"), 0o500))
	may = func() {
		found, err := filepath.Glob(filepath.Join(o.backups, "*", "orgs"))
		hidden, hiddenErr := filepath.Glob(filepath.Join(o.backups, ".*", "orgs"))
		o.must(errors.Join(err, hiddenErr))
		for _, one := range append(found, hidden...) {
			o.must(os.Chmod(one, 0o700))
		}
	}
	o.t.Cleanup(may)
	return may
}

// notNow is a line of its own. Another copy that looks for old ones keeps this one from it as well, and nobody can tell which it is.
const notNow = "No old copy is removed now: a restore or another copy is at work.\n"

// TestACopyThatARestoreReadsStays until a copy is made after it, and whoever makes one meanwhile is told.
func TestACopyThatARestoreReadsStays(t *testing.T) { // LCH-R3, ORG-AC31
	s := newStory(t)
	s.madeOn(then.Add(20 * aDay)) // so that the one it reads is not one of the two that stay
	restore := atWork(t, s)
	s.at(then.Add(100 * aDay))
	if said := works(t, "backup", "create"); !strings.HasPrefix(said, "Backup created: ") || strings.Count(said, notNow) != 1 || strings.Count(said, "\n") != 2 {
		t.Errorf("LCH-R3 beside a restore it says %q, want where the copy is and %q", said, notNow)
	}
	if _, err := os.Stat(s.given); err != nil {
		t.Errorf("LCH-R3 the copy that a restore reads is gone: %v", err)
	}
	restore.goesOn()
	if out, errOut, code := restore.ends(); code != 0 {
		t.Errorf("ORG-AC31 the restore beside it ends with %d, %q and %q", code, out, errOut)
	}
	s.at(then.Add(100*aDay + time.Hour))
	if said := works(t, "backup", "create"); strings.Contains(said, notNow) {
		t.Errorf("LCH-R3 with no restore at work it says %q", said)
	}
	if _, err := os.Stat(s.given); err == nil {
		t.Error("LCH-R3 it is still there after the next copy")
	}
}

// TestTwoCopiesAtOnceRemoveTheOldOnesTogether: neither fails for what the other took away.
func TestTwoCopiesAtOnceRemoveTheOldOnesTogether(t *testing.T) { // LCH-R3
	o := newOffices(t)
	var old []string
	for n := range 4 {
		old = append(old, o.madeOn(then.Add(time.Duration(n)*time.Hour)))
	}
	o.at(then.Add(100 * aDay))
	one := begins(t, "backup", "create")
	o.at(then.Add(100*aDay + time.Minute))
	two := begins(t, "backup", "create")
	for _, p := range []*process{one, two} {
		if out, errOut, code := p.ends(); code != 0 || errOut != "" {
			t.Errorf("LCH-R3 beside the other it ends with %d, %q and %q", code, out, errOut)
		}
	}
	o.isLeft("after both, with the newest one from before their day", old[3], wholeName+then.Add(100*aDay).Format(stamp), wholeName+then.Add(100*aDay+time.Minute).Format(stamp))
}

// TestTheSecondCopyThatStaysIsOfAnEarlierDay: after a pause somebody runs it a few times in a row, and whatever is wrong with
// the data by then is in each of those. One that a timer makes each day comes a little early or late.
func TestTheSecondCopyThatStaysIsOfAnEarlierDay(t *testing.T) { // LCH-R3
	o := newOffices(t)
	first, second := o.madeOn(then), o.madeOn(then.Add(aDay))
	pause := then.Add(61 * aDay)
	third, fourth, fifth := o.madeOn(pause), o.madeOn(pause.Add(time.Minute)), o.madeOn(pause.Add(2*time.Minute))
	o.isLeft("after a pause and three in a row", second, third, fourth, fifth)
	if slices.Contains(o.whole(), first) {
		t.Errorf("LCH-R3 %s is still there, with one of another day after it", first)
	}
	sixth := o.madeOn(pause.Add(22*time.Hour - time.Second))
	o.isLeft("less than 22 hours after the first of them", second, third, fourth, fifth, sixth)
	seventh := o.madeOn(pause.Add(22 * time.Hour))
	o.isLeft("22 hours after it", third, fourth, fifth, sixth, seventh)
}

// TestACopyFromAfterNowIsNamed: the clock was ahead when it was made, or is behind now. It is there longer than the page
// about privacy says, so whoever runs it hears of it, and it is none of the two that stay. Within a day it may be the time of
// another place.
func TestACopyFromAfterNowIsNamed(t *testing.T) { // LCH-R3
	o := newOffices(t)
	o.madeOn(then)
	second := o.madeOn(then.Add(aDay))
	little, ahead := o.madeOn(then.Add(101*aDay)), wholeName+then.Add(101*aDay+time.Minute).Format(stamp)
	partly := "not-whole-" + ahead
	for _, name := range []string{ahead, partly} {
		o.must(os.CopyFS(filepath.Join(o.backups, name), os.DirFS(filepath.Join(o.backups, second))))
	}
	o.at(then.Add(100 * aDay))
	out, errOut, code := run("backup", "create")
	now := wholeName + then.Add(100*aDay).Format(stamp)
	o.isLeft("with two from after now", second, now, little, ahead, partly)
	if code != 1 || !strings.Contains(out, "Backup created: ") || !strings.HasPrefix(errOut, "Error") || !strings.Contains(errOut, " "+ahead+" ") || !strings.Contains(errOut, partly) || strings.Contains(errOut, little) {
		t.Errorf("LCH-R3 it ends with %d, %q and %q; want 1, the new copy, and that %s and %s are from after now, and nothing of %s", code, out, errOut, ahead, partly, little)
	}
}

// TestWithACopyEachDayNoneIsKeptMuchLongerThanItsDays: that is what the page about privacy says of them. A day and an hour is what may
// come on top, until the next one is made.
func TestWithACopyEachDayNoneIsKeptMuchLongerThanItsDays(t *testing.T) { // LCH-R3
	o := newOffices(t)
	t.Setenv("KEEP_BACKUPS_DAYS", "7")
	for n := range 16 {
		now := then.Add(time.Duration(n)*aDay + time.Duration(n%2)*time.Hour) // not at the same minute each day
		o.madeOn(now)
		all := o.inBackups()
		if len(all) < min(n+1, 7) {
			t.Fatalf("LCH-R3 on day %d there are %q, want one of each of the last 7 days", n, all)
		}
		for _, name := range all {
			made, err := time.Parse(stamp, strings.TrimPrefix(name, wholeName))
			if err != nil {
				t.Fatal(err)
			}
			if age := now.Sub(made); age > 7*aDay+2*time.Hour {
				t.Errorf("LCH-R3 on day %d there is still a copy that is %s old: %q", n, age, all)
			}
		}
	}
}

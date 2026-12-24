package cli

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
)

// TestAnOrganizationWhoseDatabaseIsGoneIsPutBack: a lost file is what a copy is for. A copy
// that is refused then leaves no file behind, which would read as an organization with nothing.
func TestAnOrganizationWhoseDatabaseIsGoneIsPutBack(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	was := o.kept(o.file(o.box))
	given := o.copies()
	o.at(later)
	newer := inside(t, o.copies(), o.acme+".db")
	o.must(os.Remove(o.file(o.box)))
	o.does(newer, "UPDATE formward_copy SET organization_id = '"+o.box+"'", "CREATE TABLE zz_next (id TEXT PRIMARY KEY)")
	_, errOut, code := run("org", "restore", o.box, newer)
	if code != 1 || !strings.Contains(errOut, "newer version") {
		t.Fatalf("it ended with %d and %q, want a refusal", code, errOut)
	}
	if _, err := os.Stat(o.file(o.box)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after the refusal there is a database: %v", err)
	}
	o.putsBack(given)
	if diff := differs(content(was), content(o.kept(o.file(o.box))), "forms", "waitlists", "filter_rules"); diff != "" {
		t.Errorf("Boxworks is not what the copy has:\n%s", diff)
	}
}

// TestARestoreStopsWhereItCanNotTell: a note of an earlier one that can't be read, and a
// file that is a database in use, which has a part of itself in its log.
func TestARestoreStopsWhereItCanNotTell(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	given := o.copies()
	o.goesOn()
	o.must(os.WriteFile(cutPath(o.dir, o.box), []byte("{"), 0o600))
	o.failsToPutBack(given, "the note of an earlier restore")
	o.must(os.Remove(cutPath(o.dir, o.box)))

	inUse := inside(t, given, o.box+".db")
	o.must(os.WriteFile(inUse+"-wal", []byte("more"), 0o600))
	o.failsToPutBack(given, "is not a copy: it is a database in use")
	o.failsToPutBack(inUse, "is not a copy: it is a database in use")
}

package sqlfile

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

// SQLite is the judge here: what it opens for an address, and where, is what this
// package must say.

// awkward are names whose characters mean something in an address, or look as if
// they were escaped already.
var awkward = []string{
	"plain.db", "my shop.db", "what?.db", "what?mode=memory", "a#b.db", "100%.db", "a%20b.db", "a%3Fb.db", "a+b&c=d;e.db",
	"\u00e9t\u00e9.db", "a'b\"c.db", "a:b.db", "a\\b.db", "[a]*.db", "file:a.db", ":memory:.db", " a ", "-a", "a\nb.db",
}

// opened lets SQLite open an address and returns the one file it made below dir,
// with all of its folders; none when it made none.
func opened(t *testing.T, dir, address string) string {
	t.Helper()
	db, err := sql.Open("sqlite", address)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS made (x)"); err != nil {
		t.Fatalf("SQLite does not open %q: %v", address, err)
	}
	var found []string
	err = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			found = append(found, path)
		}
		return err
	})
	if err != nil || len(found) > 1 {
		t.Fatalf("SQLite made %q for %q, %v; want one file at most", found, address, err)
	}
	return strings.Join(found, "")
}

// folder is one of the test's own, with a plain name and no link above it, in
// which the test stands.
func folder(t *testing.T, above string) string {
	t.Helper()
	dir, err := os.MkdirTemp(above, "in-")
	if err != nil {
		t.Fatal(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return dir
}

// TestAnAddressIsOfTheFileWithExactlyThisName is GRD-R5, there and back.
func TestAnAddressIsOfTheFileWithExactlyThisName(t *testing.T) {
	above := t.TempDir()
	for _, name := range awkward {
		for _, in := range []string{"", "a folder ?#%25/"} {
			t.Run("GRD-R5 "+in+name, func(t *testing.T) {
				dir := folder(t, above)
				if in != "" {
					if err := os.Mkdir(filepath.Join(dir, in), 0o700); err != nil {
						t.Fatal(err)
					}
				}
				for _, full := range []string{dir + "/" + in + name, in + name} {
					address := Address(full, "mode=rwc&_pragma=user_version(77)")
					if got := opened(t, dir, address); got != dir+"/"+in+name {
						t.Errorf("SQLite opens %q for the address %q of %q", got, address, full)
					}
					got, query, memory := Parse(address)
					if got != full || query != "mode=rwc&_pragma=user_version(77)" || memory {
						t.Errorf("Parse(%q) = %q, %q, %v; want the name %q and the options back", address, got, query, memory, full)
					}
				}
			})
		}
	}
	t.Run("GRD-R5 slashes at the start are no computer's name", func(t *testing.T) {
		dir := folder(t, above)
		for _, slashes := range []string{"/", "//", "///"} { // and the one dir starts with
			if got := opened(t, dir, Address(slashes+dir+"/x.db", "mode=rwc")); got != dir+"/x.db" {
				t.Errorf("with %q in front SQLite opens %q", slashes, got)
			}
		}
	})
}

// TestParseReadsAnAddressAsSQLiteDoes is GRD-R5: whichever file SQLite opens for
// an address, or none, is the one Parse names.
func TestParseReadsAnAddressAsSQLiteDoes(t *testing.T) {
	above := t.TempDir()
	for _, tc := range []struct{ address, query string }{
		{"file:x.db", ""},
		{"file:DIR/x.db", ""},
		{"file://DIR/x.db", ""},
		{"file://localhostDIR/x.db", ""},
		{"file:///DIR/x.db", ""},
		{"file:DIR/x.db?", ""},
		{"file:DIR/x.db?cache=private", "cache=private"},
		{"file:DIR/x.db?cache=private&mode=rwc", "cache=private&mode=rwc"},
		{"file:DIR/x.db#part", ""},
		{"file:DIR/x.db?cache=private#part", "cache=private"},
		{"file:DIR/x.db#part?mode=memory", ""},
		{"file:DIR/x%2Edb", ""},
		{"file:DIR/a%20b%3f%23%25.db", ""},
		{"file:DIR/a+b.db", ""},
		{"file:DIR/%C3%A9.db", ""},
		{"file:DIR/100%.db", ""},
		{"file:DIR/a%20b%.db", ""}, // one that is escaped, and one that only looks so
		{"file:DIR/a%2.db", ""},
		{"file:DIR/x.db?note=:memory:", "note=:memory:"},
		{"file:DIR/:memory:.db", ""},
		{"file::memory:", ""},
		{"file::memory:?cache=private", "cache=private"},
		{"file:%3Amemory:", ""},
		{"file:DIR/x.db?mode=memory", "mode=memory"},
		{"file:DIR/x.db?cache=private&mode=memory", "cache=private&mode=memory"},
		{"file:DIR/x.db?mode=%6Demory", "mode=%6Demory"},
		{"file:DIR/x.db?mode=memory&mode=rwc", "mode=memory&mode=rwc"}, // the last one counts
		{"file:DIR/x.db?mode=rwc&mode=memory", "mode=rwc&mode=memory"},
	} {
		t.Run("GRD-R5 "+tc.address, func(t *testing.T) {
			dir := folder(t, above)
			address := strings.Replace(tc.address, "DIR", dir, 1)
			name, query, memory := Parse(address)
			if query != tc.query {
				t.Errorf("Parse(%q) gives the options %q, want %q", address, query, tc.query)
			}
			made := opened(t, dir, address)
			if memory != (made == "") {
				t.Fatalf("Parse(%q) says in memory: %v, and SQLite made %q", address, memory, made)
			}
			if memory {
				return
			}
			if !filepath.IsAbs(name) {
				name = dir + "/" + name
			}
			if filepath.Clean(name) != made {
				t.Errorf("Parse(%q) names %q, and SQLite made %q", address, name, made)
			}
		})
	}
	t.Run("GRD-R5 what is not an address comes back as it is", func(t *testing.T) {
		for _, name := range slices.Concat(awkward, []string{"/data/x.db", "x.db?mode=memory", "FILE:x.db", "./file:x.db", "/data//x.db/"}) {
			if strings.HasPrefix(name, "file:") {
				continue
			}
			if got, query, memory := Parse(name); got != name || query != "" || memory {
				t.Errorf("Parse(%q) = %q, %q, %v; want it back", name, got, query, memory)
			}
		}
		if _, _, memory := Parse(":memory:"); !memory {
			t.Error(":memory: is not in memory")
		}
	})
}

// TestAnOptionMoreIsForTheSameDatabase is GRD-R5: whatever names a database names the same one
// with an option more, which comes after those it has.
func TestAnOptionMoreIsForTheSameDatabase(t *testing.T) {
	t.Parallel()
	const more = "_pragma=cache_size(10)"
	for _, tc := range []struct {
		setting, name, had string
		memory             bool
	}{
		{setting: "/a/x.db", name: "/a/x.db"},
		{setting: "x.db", name: "x.db"},
		{setting: "/a/what?mode=memory", name: "/a/what?mode=memory"}, // a name, and no option
		{setting: "/a/b#c.db", name: "/a/b#c.db"},
		{setting: "/a/b%20c.db", name: "/a/b%20c.db"},
		{setting: "/a/my shop.db", name: "/a/my shop.db"},
		{setting: "//a/x.db", name: "/a/x.db"}, // the same file, and "a" is no computer
		{setting: ":memory:", name: ":memory:", memory: true},
		{setting: "file:/a/x.db", name: "/a/x.db"},
		{setting: "file:/a/x.db?", name: "/a/x.db"},
		{setting: "file:/a/x.db?cache=private&mode=rw", name: "/a/x.db", had: "cache=private&mode=rw"},
		{setting: "file:/a/b%20c%3F%23%2520.db?cache=private", name: "/a/b c?#%20.db", had: "cache=private"},
		{setting: "file:/a/my shop.db?note=a%26b", name: "/a/my shop.db", had: "note=a%26b"},
		{setting: "file:////a/x.db?cache=private", name: "/a/x.db", had: "cache=private"},
		{setting: "file://localhost/a/x.db", name: "/a/x.db"},
		{setting: "file://localhost/a/x.db?cache=private", name: "/a/x.db", had: "cache=private"},
		{setting: "file:/a/x.db#part", name: "/a/x.db"},
		{setting: "file:/a/x.db?cache=private#part", name: "/a/x.db", had: "cache=private"},
		{setting: "file::memory:", name: ":memory:", memory: true},
		{setting: "file::memory:?cache=private", name: ":memory:", had: "cache=private", memory: true},
		{setting: "file:/a/x.db?mode=memory", name: "/a/x.db", had: "mode=memory", memory: true},
	} {
		want := more
		if tc.had != "" {
			want = tc.had + "&" + more
		}
		address := With(tc.setting, more)
		if name, query, memory := Parse(address); name != tc.name || query != want || memory != tc.memory {
			t.Errorf("GRD-R5 %q with an option more is %q: the name %q, the options %q, in memory %v; want %q, %q, %v",
				tc.setting, address, name, query, memory, tc.name, want, tc.memory)
		}
	}
}

// TestCleanIsTheSameFile is GRD-R5: the shortest name is of the file SQLite opens
// for the long one, and it is short.
func TestCleanIsTheSameFile(t *testing.T) {
	above := t.TempDir()
	for _, tc := range []struct{ name, want string }{
		{"DIR/x.db", "DIR/x.db"},
		{"DIR/x.db/", "DIR/x.db"},
		{"DIR//x.db//", "DIR/x.db"},
		{"DIR/./x.db/.", "DIR/x.db"},
		{"//DIR/x.db", "DIR/x.db"},
		{"DIR/sub/../x.db", "DIR/x.db"},
		{"DIR/sub/../sub/./../x.db", "DIR/x.db"},
		{"DIR/link/../x.db", "DIR/other/x.db"},
		// A folder that is not there has no link in it, so ".." only takes it away.
		{"DIR/gone/../x.db", "DIR/x.db"},
		{"DIR/gone/deeper/../../x.db", "DIR/x.db"},
		{"DIR/gone/../sub/../x.db", "DIR/x.db"},
		{"DIR/gone/../link/../x.db", "DIR/other/x.db"},
		{"DIR/sub/gone/../../x.db", "DIR/x.db"},
		{"DIR/link/gone/../../x.db", "DIR/other/x.db"},
		{"DIR/nowhere/../x.db", "DIR/other/x.db"}, // a link to a folder that is not there
		{"gone/../x.db", "x.db"},
		{"gone/../../in/x.db", "../in/x.db"},
		{"DIR/link/x.db", "DIR/link/x.db"}, // a link that is not left is no reason to change the name
		{"DIR/link/../../x.db", "DIR/x.db"},
		{"DIR/sub/up/../x.db", "TOP/x.db"},
		{"x.db", "x.db"},
		{"./x.db", "x.db"},
		{"sub/../x.db", "x.db"},
		{"sub//x.db/", "sub/x.db"},
		{"link/../x.db", "other/x.db"},
		{"../in/x.db", "../in/x.db"},
		{"../in/../in/x.db", "../in/x.db"},
		{"up/in/x.db", "up/in/x.db"},
		{"up/../x.db", "../../x.db"}, // a link to the folder above, from inside
		{" /x.db", " /x.db"},
		{"what?#%.db", "what?#%.db"},
	} {
		t.Run("GRD-R5 "+tc.name, func(t *testing.T) {
			top := folder(t, above)
			dir := filepath.Join(top, "mid", "in")
			for _, sub := range []string{"sub", "other/deep", " "} {
				if err := os.MkdirAll(filepath.Join(dir, sub), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			for link, to := range map[string]string{"link": "other/deep", "up": "..", "sub/up": "../..", "nowhere": "other/gone"} {
				if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
					t.Fatal(err)
				}
			}
			t.Chdir(dir)
			name, want := strings.Replace(tc.name, "DIR", dir, 1), strings.NewReplacer("DIR", dir, "TOP", top).Replace(tc.want)
			got, err := Clean(name)
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("Clean(%q) = %q, want %q", name, got, want)
			}
			made, err := os.Stat(opened(t, top, Address(name, "mode=rwc")))
			if err != nil {
				t.Fatal(err)
			}
			if short, err := os.Stat(got); err != nil || !os.SameFile(made, short) {
				t.Errorf("Clean(%q) = %q is not the file SQLite opens: %v", name, got, err)
			}
		})
	}
}

// TestWhoDoesNotSayHowLongItIsTakesWhatIsLeft, by one reading of the free room: between two,
// somebody else could have taken some, and it would be refused with room to spare.
func TestWhoDoesNotSayHowLongItIsTakesWhatIsLeft(t *testing.T) {
	t.Parallel()
	var rooms Rooms
	asked := 0
	free := func(string) (uint64, error) {
		asked++
		return uint64(RoomToSpare + 1000/asked), nil // less at each reading
	}
	release, most, short, err := rooms.TakeRest(free, filepath.Join(t.TempDir(), "a"))
	if err != nil || short != 0 || most != 1000 || asked != 1 {
		t.Fatalf("most %d, short %d, %v, read %d times", most, short, err, asked)
	}
	// Nobody else has any while it is written, and all of it again after.
	if _, most, short, err := rooms.TakeRest(func(string) (uint64, error) { return uint64(RoomToSpare + 1000), nil }, filepath.Join(t.TempDir(), "b")); err != nil || short <= 0 {
		t.Errorf("another takes %d, short %d, %v", most, short, err)
	}
	release()
	if _, most, short, err := rooms.TakeRest(func(string) (uint64, error) { return uint64(RoomToSpare + 1000), nil }, filepath.Join(t.TempDir(), "c")); err != nil || short != 0 || most != 1000 {
		t.Errorf("after it, %d, short %d, %v", most, short, err)
	}
}

// TestWhatIsWrittenOnOneDiskTakesNoRoomOnAnother: a copy that comes in beside the data refuses none in the temporary
// folder, where that is on a disk of its own. Two folders of one disk share its room.
func TestWhatIsWrittenOnOneDiskTakesNoRoomOnAnother(t *testing.T) { // P4-end N6, ACT-AC39
	t.Parallel()
	const giga = 1 << 30
	base := t.TempDir()
	in := func(dir string) string {
		dir = filepath.Join(base, dir)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	data, uploads, temp := in("data"), in("uploads"), in("temp") // the first two are on one disk
	free := func(dir string) (uint64, error) {
		if dir == temp {
			return RoomToSpare + 5*giga, nil
		}
		return RoomToSpare + 100*giga, nil
	}
	const tera = 1 << 40
	mine := Volume{Device: 7, Size: 2 * tera, Free: 100 * giga}
	// on has the first two folders on mine, and the temporary one on this.
	on := func(theirs Volume) func(string) (Volume, error) {
		return func(dir string) (Volume, error) {
			if dir == temp {
				return theirs, nil
			}
			return mine, nil
		}
	}
	// Two folders are on two disks where everything says so, and on one otherwise: what is counted for nothing refuses
	// a copy that can be tried again, and what is missed fills the disk that the messages come to.
	for name, tc := range map[string]struct {
		disk  func(dir string) (Volume, error)
		apart bool // the temporary folder has its room to itself
	}{
		"the device, the size and the free room differ": {on(Volume{8, tera, 5 * giga}), true},
		"one device": {on(mine), false},
		"another device of the same size, as an overlay on a volume":                 {on(Volume{8, 2 * tera, 5 * giga}), false},
		"another device of the same size and free room":                              {on(Volume{8, 2 * tera, 100 * giga}), false},
		"another device and size with the same free room, as two datasets of a pool": {on(Volume{8, tera, 100 * giga}), false},
		// The two are read one after the other, on a disk that may be written to meanwhile.
		"the free room is a little less at the second reading":   {on(Volume{8, tera, mine.Free - RoomToSpare + 1}), false},
		"the free room is a little more at the second reading":   {on(Volume{8, tera, mine.Free + RoomToSpare - 1}), false},
		"the free room is 100 MB less, and all else differs too": {on(Volume{8, tera, mine.Free - RoomToSpare}), true},
		"the free room is 100 MB more, and all else differs too": {on(Volume{8, tera, mine.Free + RoomToSpare}), true},
		"one device, of which two sizes are told":                {on(Volume{7, tera, 5 * giga}), false},
		"the disk of the system, which has all three":            {nil, false},
		"nobody can say which":                                   {func(string) (Volume, error) { return Volume{}, errors.New("zz-not-known") }, false},
		"nobody can say it of the temporary folder": {func(dir string) (Volume, error) {
			if dir == temp {
				return Volume{8, tera, 5 * giga}, errors.New("zz-not-known")
			}
			return mine, nil
		}, false},
		"nobody can say it of the other one": {func(dir string) (Volume, error) {
			if dir == temp {
				return mine, nil
			}
			return Volume{8, tera, 5 * giga}, errors.New("zz-not-known")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			rooms := Rooms{Disk: tc.disk}
			release, short, err := rooms.Take(free, filepath.Join(data, "upload"), 60*giga)
			if err != nil || short != 0 {
				t.Fatalf("N6 the first is refused: %d are missing, %v", short, err)
			}
			if _, short, err := rooms.Take(free, filepath.Join(uploads, "another"), 60*giga); err != nil || short != 20*giga {
				t.Errorf("N6 for a second on the disk of the first %d are missing, %v; want %d", short, err, int64(20*giga))
			}
			done, short, err := rooms.Take(free, filepath.Join(temp, "copy"), 3*giga)
			if err != nil || (short == 0) != tc.apart {
				t.Fatalf("N6 for one in the temporary folder %d are missing, %v; want that it is taken: %v", short, err, tc.apart)
			}
			if !tc.apart {
				return
			}
			if _, short, err := rooms.Take(free, filepath.Join(temp, "copy 2"), 3*giga); err != nil || short != giga {
				t.Errorf("N6 for a second there %d are missing, %v; want %d", short, err, int64(giga))
			}
			if end, most, short, err := rooms.TakeRest(free, filepath.Join(temp, "rest")); err != nil || short != 0 || most != 2*giga {
				t.Errorf("N6 for one there that does not say how long it is there are %d, with %d missing, %v; want %d", most, short, err, int64(2*giga))
			} else {
				end()
			}
			release()
			if _, short, err := rooms.Take(free, filepath.Join(temp, "copy 3"), 3*giga); err != nil || short != giga {
				t.Errorf("N6 what ends on the one disk gives room on the other: %d are missing, %v; want %d", short, err, int64(giga))
			}
			done()
			if _, short, err := rooms.Take(free, filepath.Join(temp, "copy 4"), 5*giga); err != nil || short != 0 {
				t.Errorf("N6 with all of it over %d are missing, %v", short, err)
			}
		})
	}
}

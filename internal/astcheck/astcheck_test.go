package astcheck

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const storePkg = "github.com/barancezayirli/formward/internal/store"

// TestImportedAsReturnsEveryLocalName is the regression test for the bug that
// caused this package to exist.
//
// Two guards had their own copy of "what is this package imported as". One
// returned every local name; the other returned the first and stopped. Go lets a
// file import one package twice under different names, so the second version was
// defeated by adding a plain import beside an aliased one — and the guard built
// on it reported success while `Store *st.Store` put the whole store back.
//
// The single-name shape is the trap: it is the obvious implementation, it is
// correct for every file anyone writes by hand, and it is wrong for exactly the
// file an attacker on the code review writes.
func TestImportedAsReturnsEveryLocalName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "plain import uses the last path segment",
			src:  "package p\nimport \"" + storePkg + "\"",
			want: []string{"store"},
		},
		{
			name: "aliased import uses the alias",
			src:  "package p\nimport st \"" + storePkg + "\"",
			want: []string{"st"},
		},
		{
			name: "both at once — the shape that defeated the single-name version",
			src:  "package p\nimport (\n\t\"" + storePkg + "\"\n\tst \"" + storePkg + "\"\n)",
			want: []string{"store", "st"},
		},
		{
			name: "not imported at all",
			src:  "package p\nimport \"database/sql\"",
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ImportedAs(File(t, tc.src), storePkg)
			if len(got) != len(tc.want) {
				t.Fatalf("ImportedAs returned %v, want %v.\nA matcher that resolves "+
					"fewer names than the file declares is blind to the rest.", keys(got), tc.want)
			}
			for _, w := range tc.want {
				if !got[w] {
					t.Errorf("ImportedAs did not return %q; got %v", w, keys(got))
				}
			}
		})
	}
}

// Verify itself has no dedicated test, deliberately.
//
// Testing it needs a fake testing.T — a sub-test does not work, because a failing
// sub-test marks its parent failed — and a fake whose Fatalf does not actually
// stop execution tests something other than the real thing. The machinery would
// be larger and less trustworthy than what it checks.
//
// It is exercised on every run instead: TestConcreteStoreDetectorFires,
// TestUploadIsStagedBesideTheDatabase and their siblings all route through it,
// and each was seen to fail with its detector deliberately broken. A helper this
// small, called from that many places, is covered by its callers.

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestFoldersAndStrings(t *testing.T) {
	folders := Folders(t, "../..")
	for folder, want := range map[string]bool{"../..": true, "../../internal/screen/internal/addr": true, "../../internal": false, "../../testdata/upgrade": false} {
		if got := slices.Contains(folders, folder); got != want {
			t.Errorf("%s is among the folders: %v, want %v", folder, got, want)
		}
	}
	got := Strings(File(t, "package x; import \"fmt\"; var a, b = \"one\", fmt.Sprint(`two`, '3', 4)"))
	if !slices.Equal(got, []string{"one", "two"}) {
		t.Errorf("the strings are %q", got)
	}
}

func TestANameThatThePackageHasNoMoreIsFound(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, src := range map[string]string{
		"in/a.go": `package in
type Kept struct{ field int }
type Asks interface{ Asked(given int) (answer int) }
func Alone() { inside := 1; _ = inside }
func (k Kept) method() {}
const One, Two = 1, 2
var held func(told string)
`,
		"in/a_test.go": "package in\nfunc OfATest() {}\n",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const in = module + "in."
	there := []string{in + "Kept", in + "field", in + "Asks", in + "Asked", in + "Alone", in + "method", in + "Two", in + "held"}
	gone := []string{in + "alone", in + "Gone", in + "inside", in + "given", in + "answer", in + "told", in + "OfATest", module + "moved.Kept"}
	if got := undeclared(t, root, append(there, gone...)); !slices.Equal(got, gone) {
		t.Errorf("these are called gone: %q, want %q", got, gone)
	}
}

func TestConstantsAreThoseOfOneType(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, src := range map[string]string{
		"a.go": `package p
import "example.com/unknown"
type Kind string
type Other string
const Alone Kind = "alone"
const (
	First Kind = "first"
	Second, Third Kind = "second", "third"
	Turned = Kind("turned")
	Plain = "plain"
	Else Other = "else"
)
var All = []Kind{Alone}
var _ = unknown.Thing
`,
		"b.go":      "package p\nconst There Kind = `there`\n",
		"a_test.go": "package p\nconst Tested Kind = \"tested\"\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"Alone": "alone", "First": "first", "Second": "second", "Third": "third", "Turned": "turned", "There": "there"}
	if got := Constants(t, dir, "Kind"); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

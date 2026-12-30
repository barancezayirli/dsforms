package main

import (
	"go/ast"
	"path/filepath"
	"slices"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// opensItself is how a program opens a file without SQLite.
var opensItself = map[string][]string{
	"os":      {"Open", "OpenFile", "OpenRoot", "OpenInRoot", "Create", "CreateTemp", "ReadFile", "WriteFile", "Truncate", "CopyFS", "DirFS"},
	"syscall": {"Open"},
}

// openersIn are the functions of a file that do that, in calls or as values. What
// stands outside a function is "".
func openersIn(f *ast.File) (out []string) {
	names := map[string][]string{} // by what a package is called here
	for pkg, all := range opensItself {
		for name := range astcheck.ImportedAs(f, pkg) {
			names[name] = append(names[name], all...)
		}
	}
	for _, decl := range f.Decls {
		in := ""
		if fn, ok := decl.(*ast.FuncDecl); ok {
			in = fn.Name.Name
		}
		found := false
		ast.Inspect(decl, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := sel.X.(*ast.Ident); ok {
					found = found || slices.Contains(names[id.Name], sel.Sel.Name)
				}
			}
			return true
		})
		if found {
			out = append(out, in)
		}
	}
	return out
}

// TestNothingOpensTheDataFileBesideSQLite is F3. A program that closes a file loses
// every lock it has on it, whoever took them: that is how the system's own locks work
// on Linux and macOS. So one that opens the data file by itself, to read a few bytes,
// takes SQLite's locks away as it closes it, and a command then writes in the middle
// of a restore. Whoever opens a file stands here, with the reason why SQLite does not
// have that one open.
func TestNothingOpensTheDataFileBesideSQLite(t *testing.T) {
	t.Parallel()
	allowed := map[string]string{
		"internal/dbconn/open.go create":           "makes the file, and only where there is none",
		"internal/store/freebies.go putAside":      "a new file of its own beside the database, never the database",
		"internal/handler/backup.go Export":        "a finished snapshot, in the temporary folder",
		"internal/handler/backup.go Import":        "the upload as it arrives, closed before SQLite opens it",
		"internal/cli/backup.go copyWhole":         "a finished snapshot, and the copy made of it",
		"internal/backup/restore.go Stage":         "the file that a copy which is given to a command is copied into",
		"internal/cli/hosted_backup.go onDisk":     "a finished copy and its folder, which no connection has open",
		"internal/cli/restore.go lockService":      "the folder of the service, which is no database, to lock it",
		"internal/cli/tell.go toTell":              "the text that the operator gives, read before any database is opened",
		"internal/cli/restore.go openGiven":        "a copy that is given to a command, which no connection has open",
		"internal/cli/hosted_backup.go takesFiles": "an empty file of its own, made and removed",
		"internal/cli/restore_cut.go readCut":      "the note of a restore, which is no database",
		"internal/cli/restore_cut.go writeCut":     "the same",
		"internal/orgs/cut.go removeCut":           "the note of a restore, which is no database",
		"internal/hosted/export.go Open":           "a finished zip, in a folder with no database",
		"internal/hosted/export.go write":          "a zip that is being made there, and only where there is none of its name",
		"internal/hosted/export.go syncFolder":     "that folder, which is no database",
		"internal/astcheck/flow.go Whole":          "for tests: the source of the program, and its types as they were built",
		"internal/dirstate/dirstate.go Of":         "for tests",
		"internal/dirstate/halfwritten.go -":       "for tests",
	}
	shown := astcheck.Detector{
		Name:  "a function that opens a file by itself",
		Match: func(f *ast.File) bool { return len(openersIn(f)) > 0 },
		Positive: map[string]string{
			"a call":       `package p; import "os"; func f() { os.Open("x") }`,
			"another name": `package p; import system "os"; func f() { system.ReadFile("x") }`,
			"as a value":   `package p; import "os"; var read = os.ReadFile`,
			"in a method":  `package p; import "syscall"; func (t T) f() { syscall.Open("x", 0, 0) }`,
		},
		Negative: map[string]string{
			"it only looks":    `package p; import "os"; func f() { os.Stat("x"); os.Rename("x", "y") }`,
			"SQLite opens it":  `package p; import "database/sql"; func f() { sql.Open("sqlite", "x") }`,
			"a store opens it": `package p; import "example.com/store"; func f() { store.Open("x") }`,
		},
	}
	shown.Verify(t)
	found := map[string]bool{}
	for _, folder := range astcheck.Folders(t, ".") {
		_, files := astcheck.Package(t, folder)
		for name, f := range files {
			for _, in := range openersIn(f) {
				where := filepath.ToSlash(name) + " " + in
				if folder == filepath.Join("internal", "dirstate") && filepath.Base(name) == "halfwritten.go" {
					where = filepath.ToSlash(name) + " -"
				}
				found[where] = true
				if allowed[where] == "" {
					t.Errorf("F3 %s opens a file by itself. If it can be the data file, or its -shm, closing it takes SQLite's locks away", where)
				}
			}
		}
	}
	for where := range allowed {
		if !found[where] {
			t.Errorf("%s stands in the list and opens nothing any more", where)
		}
	}
}

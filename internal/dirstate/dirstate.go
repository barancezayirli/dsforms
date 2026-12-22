// Package dirstate writes down what a folder holds, so a test can say that
// nothing in it changed. It also makes the folder a killed write leaves, and does
// with a folder what a message to its owner says.
//
// It exists only for tests, like internal/astcheck: nothing outside a _test.go
// file imports it, so it is never linked into the binary.
package dirstate

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Of returns one line for everything below dir: its name, kind and rights, and
// a file's size and contents or a link's target. Two equal answers mean the same
// files, byte for byte.
func Of(t testing.TB, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		fmt.Fprintf(&b, "%s %s", name, info.Mode())
		switch {
		case info.Mode().IsRegular():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " %d bytes %x", len(content), sha256.Sum256(content))
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&b, " to %s", target)
		}
		b.WriteByte('\n')
		return nil
	})
	if err != nil {
		t.Fatalf("reading what %s holds: %v", dir, err)
	}
	return b.String()
}

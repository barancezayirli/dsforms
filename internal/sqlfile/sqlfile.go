// Package sqlfile knows the files of an SQLite database. It turns a file's name
// into the address SQLite opens, and back: a name is a name whatever characters
// are in it, and an address is where ?, # and % mean something. And it says what
// stands beside a database's name, and how to tell an owner what to do with it.
package sqlfile

import (
	"encoding/hex"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const scheme = "file:"

// Address is the file: address of the file with exactly this name, with the
// options of query after it.
func Address(name, query string) string {
	// Two slashes at the start would be read as the name of another computer.
	if strings.HasPrefix(name, "//") {
		name = "/" + strings.TrimLeft(name, "/")
	}
	return scheme + (&url.URL{Path: name}).EscapedPath() + "?" + query
}

// Parse takes a setting that names a database apart. One that starts with
// "file:" is an address, as SQLite reads it; anything else is a file's name and
// comes back as it is. memory is true when there is no file at all.
func Parse(setting string) (name, query string, memory bool) {
	rest, isAddress := strings.CutPrefix(setting, scheme)
	if !isAddress {
		return setting, "", setting == ":memory:"
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, query, _ = strings.Cut(rest, "?")
	// What follows two slashes, up to the next one, is a computer's name: none,
	// or "localhost".
	if host, ok := strings.CutPrefix(rest, "//"); ok {
		if i := strings.IndexByte(host, '/'); i >= 0 {
			rest = host[i:]
		}
	}
	name = unescape(rest)
	// An option that cannot be read is left out; the others still count. Of
	// several modes SQLite takes the last.
	options, _ := url.ParseQuery(query)
	modes := options["mode"]
	memory = name == ":memory:" || len(modes) > 0 && modes[len(modes)-1] == "memory"
	return name, query, memory
}

// unescape turns each %XX into its byte. A % that escapes nothing stays as it
// is, as SQLite leaves it.
func unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			if c, err := hex.DecodeString(s[i+1 : i+3]); err == nil {
				b.WriteByte(c[0])
				i += 2
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// Clean is the same file under its shortest name, as SQLite finds it: extra
// slashes and "." parts go, and ".." is followed from where the part before it
// leads, not from how it is spelled, since that part can be a link.
func Clean(name string) (string, error) {
	var done string
	if strings.HasPrefix(name, "/") {
		done = "/"
	}
	for _, part := range strings.Split(name, "/") {
		switch {
		case part == "" || part == ".":
			continue
		case part == ".." && done != "" && filepath.Base(done) != "..":
			real, err := resolve(done)
			if err != nil {
				return "", err
			}
			done = parent(real)
			continue
		}
		if done != "" && done != "/" {
			done += "/"
		}
		done += part
	}
	if done == "" {
		return ".", nil
	}
	return done, nil
}

// resolve is a folder's name with no link in it, also where the folder is not
// there: what a link leads to is followed, and the rest has no link to follow.
func resolve(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if !errors.Is(err, fs.ErrNotExist) {
		return real, err
	}
	if to, linkErr := os.Readlink(dir); linkErr == nil {
		if !filepath.IsAbs(to) {
			to = filepath.Dir(dir) + "/" + to
		}
		if to, err = Clean(to); err != nil {
			return "", err
		}
		return resolve(to)
	}
	above, err := resolve(filepath.Dir(dir))
	return filepath.Join(above, filepath.Base(dir)), err
}

// parent is the folder above real, a name with no link in it. Above "." or ".."
// there is one more "..".
func parent(real string) string {
	switch {
	case real == ".":
		return ".."
	case filepath.Base(real) == "..":
		return real + "/.."
	}
	if dir := filepath.Dir(real); dir != "." {
		return dir
	}
	return ""
}

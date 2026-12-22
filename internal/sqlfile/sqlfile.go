// Package sqlfile turns a database's file name into the address SQLite opens,
// and back. A name is a name whatever characters are in it; an address is where
// ?, # and % mean something.
package sqlfile

import (
	"net/url"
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
	name = rest
	if unescaped, err := url.PathUnescape(rest); err == nil {
		name = unescaped
	}
	options, err := url.ParseQuery(query)
	memory = name == ":memory:" || err == nil && options.Get("mode") == "memory"
	return name, query, memory
}

// Clean is the same file under its shortest name, as SQLite finds it: extra
// slashes and "." parts go, and ".." is followed from where the part before it
// leads, not from how it is spelled, since that part can be a link. It fails
// when that part is not there, as opening the file would.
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
			real, err := filepath.EvalSymlinks(done)
			if err != nil {
				return "", err
			}
			done = filepath.Dir(real)
			if done == "." {
				done = ""
			}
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

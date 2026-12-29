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
	"syscall"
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

// mostLinks is how many links are followed on the way to one file, to it and to
// the folders before it together, before they are taken for a loop.
const mostLinks = 40

// Clean is the same file under its shortest name, as SQLite finds it: extra
// slashes and "." parts go, and ".." is followed from where the part before it
// leads, not from how it is spelled, since that part can be a link.
func Clean(name string) (string, error) {
	return clean(name, new(int))
}

// clean is Clean, counting in links those it follows.
func clean(name string, links *int) (string, error) {
	var done string
	if strings.HasPrefix(name, "/") {
		done = "/"
	}
	for _, part := range strings.Split(name, "/") {
		switch {
		case part == "" || part == ".":
			continue
		case part == ".." && done != "" && filepath.Base(done) != "..":
			real, err := resolve(done, links)
			if err != nil {
				return "", err
			}
			done = parent(real)
			continue
		}
		done = join(done, part)
	}
	if done == "" {
		return ".", nil
	}
	return done, nil
}

// join puts one more part after a name.
func join(name, part string) string {
	if name != "" && name != "/" {
		name += "/"
	}
	return name + part
}

// resolve is a folder's name with no link in it, also where the folder is not
// there: every link is followed, and what is missing has none to follow.
func resolve(dir string, links *int) (string, error) {
	var done string
	if strings.HasPrefix(dir, "/") {
		done = "/"
	}
	rest := strings.Split(dir, "/")
	for len(rest) > 0 {
		part := rest[0]
		rest = rest[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if done == "" {
				done = "."
			}
			done = parent(done)
			continue
		}
		next := join(done, part)
		to, err := os.Readlink(next)
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.EINVAL): // nothing, or no link
			done = next
			continue
		case err != nil:
			return "", err
		}
		if err := oneMore(links, dir); err != nil {
			return "", err
		}
		if filepath.IsAbs(to) {
			done = "/"
		}
		rest = append(strings.Split(to, "/"), rest...)
	}
	if done == "" {
		return ".", nil
	}
	return done, nil
}

// oneMore counts a link on the way to name, and fails when there are too many.
func oneMore(links *int, name string) error {
	if *links++; *links > mostLinks {
		return &fs.PathError{Op: "follow", Path: name, Err: syscall.ELOOP}
	}
	return nil
}

// Follow says where name leads, through every link, and what is there as lstat
// tells it. info is nil when nothing is; target is then the name that is missing,
// name itself unless it is a link. Too many links are syscall.ELOOP.
func Follow(name string, lstat func(string) (fs.FileInfo, error)) (target string, info fs.FileInfo, err error) {
	target = name
	links := 0
	for {
		info, err = lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return target, nil, nil
		}
		if err != nil {
			return target, nil, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return target, info, nil
		}
		next, err := os.Readlink(target)
		if errors.Is(err, fs.ErrNotExist) {
			return target, nil, nil // gone since the look at it
		}
		if err != nil {
			return target, nil, err
		}
		if err := oneMore(&links, name); err != nil {
			return target, nil, err
		}
		if !filepath.IsAbs(next) {
			next = filepath.Dir(target) + "/" + next
		}
		if target, err = clean(next, &links); err != nil {
			return next, nil, err
		}
	}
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

// ErrNotMadeReady marks a failure to write into a database that is to be copied
// in, before the copy.
var ErrNotMadeReady = errors.New("the database to be copied could not be made ready")

// ErrOwnDatabase marks a failure of a database that the program makes for
// itself, to look at another file with: it says nothing about that file.
var ErrOwnDatabase = errors.New("the program's own database failed")

// ErrWrongValue says that a database has a value that is not one of its column's.
var ErrWrongValue = errors.New("it has a value that is none of its column")

// RoomToSpare is what stays free on a disk beside what a piece of work takes, so that the
// messages that come meanwhile still find room.
const RoomToSpare = 100 << 20

// FreeRoom is how many bytes are free for us on the disk that holds dir.
func FreeRoom(dir string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return uint64(s.Bavail) * uint64(s.Bsize), nil
}

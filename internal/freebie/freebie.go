// Package freebie has the rules for what a form can give to whoever fills it in: a file or a link
// (T41 of phase 4). It reads and writes nothing.
package freebie

import (
	"bytes"
	"math"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// Most is how many bytes the file may have: 10 MB.
const Most = 10 << 20

// What a name keeps: every computer takes so much, with a folder before it.
const mostBytes, mostUnits = 180, 100

// mostEnding is how long the ending of a name may be and still be kept when the name is cut.
const mostEnding = 20

// Name is the name that a file is kept and downloaded under, made of the one that it was sent with:
// the last part of its path, without what can't be seen, and short enough for every computer.
func Name(sent string) string {
	// A cut can leave a name that is read another way, so until nothing changes any more.
	for {
		once := shortened(sent)
		if once == sent {
			return once
		}
		sent = once
	}
}

// shortened is Name, done once.
func shortened(sent string) string {
	name := strings.TrimRight(seen(sent), " .")
	name = strings.TrimLeft(name, " ")
	if strings.HasPrefix(name, ".") { // nothing but an ending
		name = "freebie." + strings.TrimLeft(name, " .")
	}
	if name == "" {
		return "freebie"
	}
	ending := path.Ext(name)
	if len(ending) > mostEnding {
		ending = ""
	}
	start := strings.TrimSuffix(name, ending)
	start = sender.Fit(start, mostBytes-len(ending), mostUnits-len(ending))
	return strings.TrimRight(start, " .") + ending
}

// seen is the last part of a path, without what nobody sees.
func seen(sent string) string {
	name := strings.Map(func(r rune) rune {
		if sender.Unseen(r) || sender.Breaks(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(sent, ""))
	return name[strings.LastIndexAny(name, `/\`)+1:]
}

// The endings of what runs, installs, or opens as a disk or as a shortcut to something else when
// somebody presses it, on one computer or another.
var programs = []string{
	".apk", ".app", ".appx", ".bash", ".bat", ".bin", ".cmd", ".com", ".command", ".cpl", ".deb", ".dll",
	".dmg", ".exe", ".hta", ".ipa", ".jar", ".js", ".jse", ".lnk", ".msc", ".msi", ".msix", ".msp",
	".php", ".pif", ".pkg", ".pl", ".ps1", ".psm1", ".py", ".rb", ".reg", ".rpm", ".run", ".scpt",
	".scr", ".sh", ".vbe", ".vbs", ".wsf", ".wsh", ".zsh",
	".appimage", ".application", ".appref-ms", ".appxbundle", ".chm", ".gadget", ".jnlp", ".msixbundle",
	".mst", ".scf", ".url", ".ws", ".xll",
	".img", ".iso", ".vhd", ".vhdx",
	".csh", ".desktop", ".diagcab", ".fish", ".inf", ".ksh", ".library-ms", ".mpkg", ".msu", ".phar",
	".ps1xml", ".psd1", ".pyw", ".pyz", ".sct", ".settingcontent-ms", ".terminal", ".vb", ".workflow", ".wsc",
}

// How a program begins: of Linux, of a Mac.
var beginnings = [][]byte{
	[]byte("\x7fELF"),
	[]byte("\xfe\xed\xfa\xce"), []byte("\xfe\xed\xfa\xcf"), []byte("\xce\xfa\xed\xfe"), []byte("\xcf\xfa\xed\xfe"),
	[]byte("\xca\xfe\xba\xbe"),
}

// ofAProgram says whether a file begins as a program or a script does: one of the above; "#!",
// which says what runs it, also behind a byte order mark; or "MZ" of Windows with what no text
// has behind it.
func ofAProgram(first []byte) bool {
	if bytes.HasPrefix(bytes.TrimPrefix(first, []byte("\ufeff")), []byte("#!")) {
		return true
	}
	if rest, windows := bytes.CutPrefix(first, []byte("MZ")); windows {
		for range 2 {
			r, size := utf8.DecodeRune(rest)
			if size == 1 && r == utf8.RuneError || size > 0 && unicode.IsControl(r) && !unicode.IsSpace(r) {
				return true
			}
			rest = rest[size:]
		}
	}
	return slices.ContainsFunc(beginnings, func(b []byte) bool { return bytes.HasPrefix(first, b) })
}

// Program says whether a file is a program or a script, by the name it was sent with, by the name
// that would be given out for it, or by its first bytes.
func Program(sent string, first []byte) bool {
	runs := func(name string) bool {
		return slices.Contains(programs, strings.ToLower(path.Ext(strings.TrimRight(name, " ."))))
	}
	return runs(seen(sent)) || runs(Name(sent)) || ofAProgram(first)
}

// Link says whether this can be given as a link: a full http or https address without a password.
func Link(typed string) bool {
	// What nobody sees can have an address read as another one than it is.
	if strings.ContainsFunc(typed, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) || sender.Unseen(r) }) {
		return false
	}
	u, err := url.Parse(typed)
	if err != nil || !urlsafe.HTTPScheme(typed) || u.Hostname() == "" || u.User != nil {
		return false
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
	}
	return true
}

const mega = 1 << 20

// Size is how a page says how large a file is, as in "1.8 MB".
func Size(bytes int64) string {
	if bytes < mega/10 {
		return strconv.FormatInt((bytes+1023)/1024, 10) + " KB"
	}
	return megabytes(math.Round(float64(bytes) * 10 / mega))
}

// Over is Size for a file that is too large. It is rounded up, so that it never says "10 MB".
func Over(bytes int64) string { return megabytes(math.Ceil(float64(bytes) * 10 / mega)) }

// megabytes says so many tenths of a megabyte.
func megabytes(tenths float64) string {
	return strconv.FormatFloat(tenths/10, 'f', -1, 64) + " MB"
}

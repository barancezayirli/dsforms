package handler

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/sender"
)

// The limits of a visitor's post.
const (
	// maxText is all of a form sent as always, and of one sent in parts the
	// names of the fields, their values and the names of their files.
	maxText = 64 << 10
	// maxPost is all of a post in parts, what is in its files included.
	maxPost    = 10 << 20
	maxParts   = 1000
	maxHeaders = 8 << 10 // of one part
	// roomForHead is what may be taken off the body to find the next part and
	// read its headers, so that headers without an end are not held in memory.
	roomForHead = 2 * maxHeaders
)

// notKept stands behind the name of a chosen file.
const notKept = "(file not kept)"

// errNotInParts is all that is said of a post in parts that can't be read: what
// mime/multipart says quotes what was sent, which does not belong in the log.
var errNotInParts = errors.New("not a form in parts")

type (
	readAhead struct{} // the key of posted
	posted    struct {
		files sentFiles
		err   error
	}
)

// sentFiles are the fields of a post that stand for chosen files, and what else only the
// reading of it can tell.
type sentFiles struct {
	// unticked has each name of a post in JSON whose values are false, beside null or nothing.
	unticked map[string]bool
	// named has each whose first filled value is a file, with the names of all its files.
	named map[string]string
	// typedToo are those of them that have a typed value as well.
	typedToo map[string]bool
}

// ReadAhead reads a visitor's post before whoever answers it is asked, who then finds it
// read, or why it can't be.
func ReadAhead(w http.ResponseWriter, r *http.Request) *http.Request {
	files, err := readPost(w, r)
	return r.WithContext(context.WithValue(r.Context(), readAhead{}, posted{files, err}))
}

// tooLongToKeep says that values that are joined made a field longer than a field may be. A
// value that is kept as it was sent is judged by the limit of the post alone.
func tooLongToKeep(data map[string]string, sent url.Values) bool {
	for _, value := range data {
		if len(value) <= maxText {
			continue
		}
		asSent := false
		for _, values := range sent {
			asSent = asSent || slices.Contains(values, value)
		}
		if !asSent {
			return true
		}
	}
	return false
}

// sentAs are the values of a name: those of the body where it has the name, else those of the
// page's address.
func sentAs(r *http.Request, name string) []string {
	if values, inBody := r.PostForm[name]; inBody {
		return values
	}
	return r.Form[name]
}

// readPost reads the fields of a visitor's post, sent as always, as
// multipart/form-data or as JSON, into r.PostForm and r.Form as r.ParseForm does. files
// are the fields that stand for chosen files, with the files' names alone. Nothing of what
// is in a file is kept.
func readPost(w http.ResponseWriter, r *http.Request) (files sentFiles, err error) {
	if read, ok := r.Context().Value(readAhead{}).(posted); ok {
		return read.files, read.err
	}
	if SaysJSON(r) {
		files.unticked, err = readJSON(w, r)
		return files, err
	}
	kind, params, kindErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if kindErr != nil || kind != "multipart/form-data" {
		r.Body = http.MaxBytesReader(w, r.Body, maxText)
		return files, r.ParseForm()
	}
	// For this kind ParseForm reads the address only.
	if err := r.ParseForm(); err != nil {
		return files, err
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxPost)
	if params["boundary"] == "" {
		return files, errNotInParts
	}
	files, err = readParts(r, params["boundary"])
	if err != nil {
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return sentFiles{}, large
		}
		return sentFiles{}, errNotInParts
	}
	putFirst(r)
	return files, nil
}

func readParts(r *http.Request, boundary string) (sentFiles, error) {
	source := &partsSource{r: r.Body, end: "--" + boundary + "--"}
	parts := multipart.NewReader(source, boundary)
	files := sentFiles{named: map[string]string{}, typedToo: map[string]bool{}}
	typed, bares := map[string]bool{}, map[string][]string{}
	text := maxText
	for n := 0; ; n++ {
		source.room = roomForHead
		// Raw: a browser encodes no part, and a header that is decoded is gone.
		part, err := parts.NextRawPart()
		// Only the bare io.EOF is the end: a wrapped one is a failure.
		if err == io.EOF {
			break
		}
		if err != nil {
			return sentFiles{}, err
		}
		source.room = -1
		if n == maxParts || headerSize(part) > maxHeaders {
			return sentFiles{}, errNotInParts
		}
		name, filename, isFile, chosen, err := disposition(part.Header.Get("Content-Disposition"))
		if err != nil {
			return sentFiles{}, err
		}
		if text -= len(name) + len(filename); text < 0 {
			return sentFiles{}, &http.MaxBytesError{Limit: maxText}
		}

		var value, bare string
		if isFile {
			if _, err := io.Copy(io.Discard, part); err != nil {
				return sentFiles{}, err
			}
			// An address to go to is never the name of a file.
			if !chosen || name == "_redirect" {
				continue
			}
			bare = filename[strings.LastIndexAny(filename, `/\`)+1:]
			value = strings.TrimPrefix(bare+" "+notKept, " ")
		} else {
			read, err := io.ReadAll(io.LimitReader(part, int64(text)+1))
			if err != nil {
				return sentFiles{}, err
			}
			if text -= len(read); text < 0 {
				return sentFiles{}, &http.MaxBytesError{Limit: maxText}
			}
			value = string(read)
		}
		switch {
		case isFile:
			// A file behind a typed value is not marked: of an address the typed one counts.
			if !typed[name] {
				files.named[name] = ""
			}
			bares[name] = append(bares[name], bare)
		case !sender.Blank(value):
			typed[name] = true
		}
		r.PostForm.Add(name, value)
	}
	// What stands after the last part counts to the whole.
	_, err := io.Copy(io.Discard, r.Body)
	for name := range files.named {
		files.named[name] = fields.Joined(bares[name])
		files.typedToo[name] = typed[name]
	}
	return files, err
}

// headerSize is how long the headers of a part are, as they are written.
func headerSize(part *multipart.Part) (size int) {
	for name, values := range part.Header {
		for _, v := range values {
			size += len(name) + len(": ") + len(v) + len("\r\n")
		}
	}
	return size
}

var (
	// written reads back the three characters a browser writes otherwise in a
	// name (HTML, "multipart/form-data encoding algorithm"). A "%" stays.
	written = strings.NewReplacer("%22", `"`, "%0D", "\r", "%0A", "\n")
	// A browser leaves a "\" as it is, so one before the closing quote of a name
	// looks to mime as if it were for the quote.
	lastBackslashes = regexp.MustCompile(`\\+"(?:$|; filename)`)
	quoted          = regexp.MustCompile(`"(?:\\.|[^"\\])*"`)
	filenameParam   = regexp.MustCompile(`(?i);\s*filename\s*[*=]`)
)

// disposition reads what a part says it is. isFile says that it has a filename,
// also one that can't be read, and chosen that it is not the empty one a browser
// sends for a field with nothing chosen.
func disposition(header string) (name, filename string, isFile, chosen bool, err error) {
	header = lastBackslashes.ReplaceAllStringFunc(header, func(end string) string {
		if strings.Index(end, `"`)%2 == 1 {
			return `\` + end
		}
		return end
	})
	kind, params, err := mime.ParseMediaType(header)
	if err != nil || kind != "form-data" {
		return "", "", false, false, errNotInParts
	}
	filename, readable := params["filename"]
	filename = written.Replace(filename)
	isFile = readable || filenameParam.MatchString(quoted.ReplaceAllString(header, `""`))
	chosen = isFile && (!readable || filename != "")
	return written.Replace(params["name"]), filename, isFile, chosen, nil
}

// partsSource is the body as mime/multipart reads it.
type partsSource struct {
	r   io.Reader
	end string // the last boundary
	// tail is what was read last, as long as end at most.
	tail []byte
	// room is how much may still be taken, and negative for no limit.
	room int
}

// Read gives io.ErrUnexpectedEOF for a body that ends without the last boundary.
// mime/multipart says io.EOF for one cut off inside the headers of a part, the
// same as for its end.
//
// The end is known by the last bytes only, so a post made to look so is judged
// by them: one cut just after `name="--b--` is taken without that part, and one
// with a blank after the last boundary and no line end is refused.
func (s *partsSource) Read(p []byte) (int, error) {
	if s.room == 0 {
		return 0, errNotInParts
	}
	if s.room > 0 && len(p) > s.room {
		p = p[:s.room]
	}
	n, err := s.r.Read(p)
	if s.room > 0 {
		s.room -= n
	}
	s.tail = append(s.tail, p[max(n-len(s.end), 0):n]...)
	s.tail = append(s.tail[:0], s.tail[max(len(s.tail)-len(s.end), 0):]...)
	if err == io.EOF && string(s.tail) != s.end {
		err = io.ErrUnexpectedEOF
	}
	return n, err
}

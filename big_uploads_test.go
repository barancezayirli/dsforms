package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
)

func TestAPostWithFilesMayBeTenMegabytes(t *testing.T) { // GRD-AC51, T17-2, T17-5
	t.Parallel()
	const limit = 10 << 20
	r, s, places := public(t, nil)
	head, tail := around(chosen("cv", "cv.pdf", ""), text("email", "ada@example.org"), text("message", "hello"))
	around := int64(len(head) + len(tail))
	_, two := inParts(chosen("a", "a.pdf", strings.Repeat("a", 6<<20)), chosen("b", "b.pdf", strings.Repeat("b", 6<<20)))
	for i, p := range places {
		a := newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, everyByte(t, head, limit-around, tail))
		left, n := lastOf(t, s, p.path)
		if a.status != http.StatusFound || n != 1 || left.fields["message"] != "hello" || left.fields["cv"] != "cv.pdf (file not kept)" {
			t.Errorf("GRD-AC51 10 MB to %s: %d %q, %d are stored, %q; want it taken", p.what, a.status, a.words, n, left.fields)
		}
		noEnd := func(f *feed) *feed { f.length = -1; return f } // it does not say how long it is
		for what, body := range [2]map[string]*feed{{
			"one byte more":         everyByte(t, head, limit-around+1, tail),
			"a file without an end": noEnd(everyByte(t, head, 1<<40, "")),
		}, {
			"one byte more, by one who does not say how long it is": noEnd(everyByte(t, head, limit-around+1, tail)),
			"a file of 200 MB":                      everyByte(t, head, 200<<20, tail),
			"two files that are too large together": everyByte(t, two, 0, ""),
		}}[i] {
			where := fmt.Sprintf("GRD-AC51 to %s, %s", p.what, what)
			ownPage(t, where, newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, body), http.StatusBadRequest, notSent(p.noun), aLotTooLong)
			if _, n := lastOf(t, s, p.path); n != 1 {
				t.Errorf("%s: it is stored", where)
			}
			if body.read > limit+limit/10 {
				t.Errorf("%s: %d bytes are read, and 10 MB may be sent", where, body.read)
			}
		}
		// Words before the first part belong to nothing, so either page will do.
		words := &feed{t: t, fill: "nothing\r\n", n: 1 << 40, length: -1}
		if a := newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, words); a.status != http.StatusBadRequest || words.read > limit+limit/10 {
			t.Errorf("GRD-AC51 to %s, words without an end before the first part: %d after %d bytes, want 400 after 10 MB at most", p.what, a.status, words.read)
		}
		// The room is for files: a form sent as always has what it had.
		f := &feed{t: t, head: "email=ada%40example.org&cv=", fill: "a", n: 9 << 20, length: -1}
		p.refused(t, r, s, "GRD-AC51 to "+p.what+", 9 MB as always", aLotTooLong, urlencoded, func() io.Reader { f.read = 0; return f })
		if f.read > 1<<20 {
			t.Errorf("GRD-AC51 to %s: %d bytes are read of a form sent as always", p.what, f.read)
		}
	}
}

// heap is how much of the memory is in use.
func heap() int64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return int64(m.HeapAlloc)
}

// under is every file and folder below one, and that one.
func under(t *testing.T, folder string) (out []string) {
	t.Helper()
	if err := filepath.WalkDir(folder, func(path string, _ os.DirEntry, err error) error {
		out = append(out, path)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestNothingOfAPostStays looks at the memory and at the folders each time another
// megabyte was read. The memory is of the whole program, so nothing runs beside it.
func TestNothingOfAPostStays(t *testing.T) { // GRD-AC51, GRD-AC50, T17-2, T17-4
	apart := t.TempDir()
	temp := filepath.Join(apart, "temp")
	if err := os.Mkdir(temp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", temp)
	if os.TempDir() != temp {
		t.Fatal("the temporary folder is not named by TMPDIR here, so this tests nothing")
	}
	logged := ownprocess.LogOf(t)
	r, s, places := public(t, nil)
	var data string
	if err := s.DB().QueryRow("SELECT file FROM pragma_database_list WHERE name = 'main'").Scan(&data); err != nil {
		t.Fatal(err)
	}
	email := text("email", "ada@example.org")
	file, end := around(chosen("cv", "cv.pdf", ""), email, text("message", "hello"))
	typed, typedEnd := around(text("message", ""), email)
	header := strings.TrimSuffix(typed, "\r\n\r\n") + "\r\n"
	for _, p := range places { // what is made once is there before the first look
		kind, body := inParts(text("email", "first@example.org"), chosen("cv", "cv.pdf", "x"))
		must(t, newVisitor(t, r).sendsFrom("", p.path, chrome, kind, strings.NewReader(body)), http.StatusFound)
		must(t, newVisitor(t, r).sendsFrom("", p.path, chrome, kind, strings.NewReader("")), http.StatusBadRequest)
	}
	beside := under(t, filepath.Dir(data))
	for what, sent := range map[string]struct {
		head, fill, tail string
		status           int
	}{
		"a file":                       {file, content, end, http.StatusFound},
		"a file of lines":              {file, "\r\n", end, http.StatusFound},
		"a text":                       {typed, content, typedEnd, http.StatusBadRequest},
		"one header":                   {header + "X-More: ", "zz-typed ", "\r\n\r\nhello" + typedEnd, http.StatusBadRequest},
		"many headers":                 {header, "X-More: zz-typed\r\n", "\r\nhello" + typedEnd, http.StatusBadRequest},
		"a header in many lines":       {header + "X-More: a\r\n", " zz-typed\r\n", "\r\nhello" + typedEnd, http.StatusBadRequest},
		"a file's name":                {strings.TrimSuffix(file, "cv.pdf\"\r\nContent-Type: application/octet-stream\r\n\r\n"), "zz-typed ", "\"\r\n\r\nhello" + end, http.StatusBadRequest},
		"parts":                        {"", "--" + boundary + "\r\nContent-Disposition: form-data; name=\"zz-typed\"\r\n\r\nx\r\n", "--" + boundary + "--\r\n", http.StatusBadRequest},
		"files":                        {"", "--" + boundary + "\r\nContent-Disposition: form-data; name=\"zz-typed\"; filename=\"a\"\r\n\r\nx\r\n", "--" + boundary + "--\r\n", http.StatusBadRequest},
		"words before the first":       {"", "zz-typed\r\n", "\r\n" + file + end, 0},
		"one line before the first":    {"", "zz-typed ", "\r\n" + file + end, 0},
		"words after the last":         {file + end, "zz-typed\r\n", "", 0},
		"words where a part should be": {file + strings.TrimSuffix(end, "--\r\n") + "\r\n", "zz-typed\r\n", "", http.StatusBadRequest},
	} {
		for _, p := range places {
			where := fmt.Sprintf("GRD-AC51 9 MB of %s, to %s", what, p.what)
			body := &feed{t: t, head: sent.head, fill: sent.fill, n: 9 << 20, tail: sent.tail, length: -1}
			most, looked := int64(0), 0
			start := heap()
			body.each = func() {
				looked++
				most = max(most, heap()-start)
				if found := under(t, temp); len(found) != 1 {
					t.Errorf("%s: files appear in the temporary folder: %q", where, found[1:])
				}
				if now := under(t, filepath.Dir(data)); !slices.Equal(now, beside) {
					t.Errorf("%s: beside the database is %q, and before %q", where, now, beside)
				}
			}
			a := newVisitor(t, r).sendsFrom("", p.path, chrome, inPartsType, body)
			body.each()
			if sent.status != 0 && a.status != sent.status {
				t.Errorf("%s: %d %q, want %d", where, a.status, a.words, sent.status)
			}
			if sent.status == http.StatusFound && looked < 9 {
				t.Errorf("%s: only looked %d times, so this tests nothing", where, looked)
			}
			if most > 1<<20 {
				t.Errorf("%s: the memory in use grows by %d bytes, want at most 1 MB", where, most)
			}
		}
	}
	for _, path := range beside[1:] {
		if holds, err := os.ReadFile(path); err != nil || bytes.Contains(holds, []byte("zz-")) {
			t.Errorf("GRD-AC51 %s has something of a file, or can't be read: %v", filepath.Base(path), err)
		}
	}
	if m := regexp.MustCompile(`.{0,80}zz-.{0,40}`).FindString(logged.String()); m != "" {
		t.Errorf("GRD-AC51 the log has something of what was sent: %q", m)
	}
}

// TestSlowUploadsHoldUpNobody: forty visitors have sent a megabyte of a file each, and
// their computers have stopped. All else goes on, and their messages arrive in the end.
func TestSlowUploadsHoldUpNobody(t *testing.T) { // GRD-AC51, T17-6
	const uploads, sent = 40, 1 << 20
	r, s, places := public(t, nil)
	owner := admin(t, r)
	start := heap()
	type upload struct {
		answer chan answer
		half   chan error
		more   *io.PipeWriter
		end    string
		email  string
	}
	var all []upload
	for i := range uploads {
		p := places[i%2]
		out, in := io.Pipe()
		up := upload{make(chan answer, 1), make(chan error, 1), in, "", fmt.Sprintf("slow%02d@example.org", i)}
		var head string
		head, up.end = around(chosen("cv", "cv.pdf", ""), text("email", up.email))
		v := newVisitor(t, r)
		go func() {
			a := v.sendsFrom(fmt.Sprintf("2001:db8::%x", i), p.path, chrome, inPartsType, out)
			out.CloseWithError(fmt.Errorf("it was answered with %d before it had arrived", a.status))
			up.answer <- a
		}()
		go func() {
			_, err := io.Copy(in, everyByte(t, head, sent, ""))
			up.half <- err // nil once all of it was read
		}()
		all = append(all, up)
	}
	t.Cleanup(func() {
		for _, up := range all {
			up.more.Close()
		}
	})
	const wait = 60 * time.Second
	deadline := time.After(wait)
	for i, up := range all {
		select {
		case err := <-up.half:
			if err != nil {
				t.Fatalf("GRD-AC51 upload %d: %v", i, err)
			}
		case <-deadline:
			t.Fatalf("GRD-AC51 upload %d: its first megabyte was not read in %v", i, wait)
		}
	}
	if more := heap() - start; more > 10<<20 {
		t.Errorf("GRD-AC51 with a megabyte of each of %d files read, %d bytes more of the memory are in use", uploads, more)
	}

	others := make(chan string, 1)
	go func() {
		said := ""
		for i, p := range places {
			for how, put := range map[string]func(...entry) (string, string){"as always": asAlways, "in parts": inParts} {
				kind, body := put(text("email", fmt.Sprintf("quick%d%d@example.org", i, len(how))))
				if a := newVisitor(t, r).sends(p.path, chrome, kind, body); a.status != http.StatusFound {
					said += fmt.Sprintf("a post to %s %s answers %d; ", p.what, how, a.status)
				}
			}
		}
		if a := owner.get("/admin/forms/f1"); a.status != 200 || !strings.Contains(a.words, "quick0") {
			said += fmt.Sprintf("the owner's page answers %d %.200q", a.status, a.words)
		}
		others <- said
	}()
	select {
	case said := <-others:
		if said != "" {
			t.Errorf("GRD-AC51 while %d uploads wait, %s", uploads, said)
		}
	case <-time.After(wait):
		t.Fatalf("GRD-AC51 while %d uploads wait, others are not answered in %v", uploads, wait)
	}

	for i, up := range all { // every fifth is lost
		go func() {
			if i%5 == 0 {
				up.more.CloseWithError(io.ErrUnexpectedEOF)
				return
			}
			_, err := io.WriteString(up.more, up.end)
			up.more.CloseWithError(err) // nil is the end
		}()
	}
	deadline = time.After(wait)
	for i, up := range all {
		want := http.StatusFound
		if i%5 == 0 {
			want = http.StatusBadRequest
		}
		select {
		case a := <-up.answer:
			if a.status != want {
				t.Errorf("GRD-AC51 upload %d, at its end: %d %q, want %d", i, a.status, a.words, want)
			}
		case <-deadline:
			t.Fatalf("GRD-AC51 upload %d has ended, and is not answered in %v", i, wait)
		}
	}
	var messages, signups int
	if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM submissions WHERE data LIKE '%slow%'), (SELECT count(*) FROM waitlist_entries WHERE email LIKE 'slow%')").Scan(&messages, &signups); err != nil {
		t.Fatal(err)
	}
	if messages != 16 || signups != 16 {
		t.Errorf("GRD-AC51 of 20 messages and 20 sign-ups with 4 lost of each, %d and %d are stored", messages, signups)
	}
}

func TestWhoMayNotPostUploadsNothing(t *testing.T) { // GRD-AC50, T17-6
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		head, tail := around(chosen("cv", "cv.pdf", ""), text("email", "ada@example.org"))
		busy, _, places := public(t, func(d *serverDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 1, 1 })
		r, _, _ := public(t, nil)
		for _, p := range places {
			var last *feed
			v := newVisitor(t, busy)
			a := untilTooMany(v, func() answer {
				last = everyByte(t, head, 1<<20, tail)
				return v.sendsFrom("", p.path, chrome, inPartsType, last)
			})
			ownPage(t, "GRD-AC50 too many posts with a file to "+p.what, a, http.StatusTooManyRequests, notSent(p.noun), tryAgain)
			if last.read != 0 {
				t.Errorf("GRD-AC50 too many posts to %s: %d bytes of the last are read all the same", p.what, last.read)
			}
			gone := everyByte(t, head, 1<<20, tail)
			a = newVisitor(t, r).sendsFrom("", p.path+"-gone", chrome, inPartsType, gone)
			ownPage(t, "GRD-AC50 a file to "+p.what+" that is gone", a, http.StatusNotFound, notSent(p.noun), isGone)
			if gone.read != 0 {
				t.Errorf("GRD-AC50 to %s that is gone: %d bytes are read all the same", p.what, gone.read)
			}
		}
	})
}

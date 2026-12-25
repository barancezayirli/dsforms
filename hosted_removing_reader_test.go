package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Somebody who downloads something of an organization and reads no further, while its owner deletes
// it (T29 of phase 3). The deletion waits for whoever is in it, and they are in it until their
// answer is written: the time that the program gives for each piece of an answer has to end that.

// unlooked is a connection that keeps nothing, and on which no time passes by itself: a test has it
// pass, so that no computer is too slow for it.
type unlooked struct {
	net.Conn
	mu    sync.Mutex
	limit time.Duration // that the last piece was given, zero where none was
}

func (c *unlooked) SetWriteDeadline(at time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limit = 0; !at.IsZero() {
		c.limit = time.Until(at)
	}
	return nil
}

// passes has the time for the piece be over, and says how long that was.
func (c *unlooked) passes(t *testing.T) time.Duration {
	t.Helper()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limit > 0 {
		if err := c.Conn.SetWriteDeadline(time.Unix(1, 0)); err != nil {
			t.Fatal(err)
		}
	}
	return c.limit
}

// standsStill asks for a page, reads the first word of the answer and then nothing. left is closed
// once the program is done with the request.
func (v *visitor) standsStill(path string) (conn *unlooked, left <-chan struct{}) {
	v.t.Helper()
	done := make(chan struct{})
	srv := newServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		v.r.ServeHTTP(w, r)
	}))
	l := pipes{make(chan net.Conn), make(chan struct{})}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(paced{l, howLong(pieceWithin)}) }()
	mine, its := net.Pipe()
	conn = &unlooked{Conn: its}
	l.come <- conn
	v.t.Cleanup(func() {
		mine.Close()
		srv.Close()
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			v.t.Error(err)
		}
	})
	var cookies []string
	for _, c := range v.jar.Cookies(&url.URL{Scheme: "https", Host: "example.com", Path: "/"}) {
		cookies = append(cookies, c.Name+"="+c.Value)
	}
	if err := mine.SetDeadline(time.Now().Add(support.Hangs)); err != nil {
		v.t.Fatal(err)
	}
	if _, err := fmt.Fprintf(mine, "GET %s HTTP/1.1\r\nHost: example.com\r\nCookie: %s\r\n\r\n", path, strings.Join(cookies, "; ")); err != nil {
		v.t.Fatal(err)
	}
	first := make([]byte, len("HTTP/1.1 200"))
	if _, err := io.ReadFull(bufio.NewReaderSize(mine, 16), first); err != nil || string(first) != "HTTP/1.1 200" {
		v.t.Fatalf("%s is answered %q, %v", path, first, err)
	}
	return conn, done
}

// TestWhoeverReadsNoFurtherDoesNotHoldADeletionBack: the owner is told at once that it is deleted,
// and its files go when the reader's two minutes for a piece are over.
func TestWhoeverReadsNoFurtherDoesNotHoldADeletionBack(t *testing.T) { // PAY-AC37, F7, design E18
	t.Parallel()
	for what, path := range map[string]string{
		"the messages of a form": "/admin/forms/zz-acme-f/export", "the people on a waitlist": "/admin/waitlists/zz-acme-w/export",
		"a page": "/admin/forms/zz-acme-f/submissions/reads-1",
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withContact)
			long := fmt.Sprintf(`{"message":%q}`, strings.Repeat("reads no further ", 4000)) // more than the program keeps unsent
			h.in(h.acme, func(s *store.Store) {
				a := store.Allow(time.Now(), 1000, 1000, 14)
				if out, err := s.TakeSubmission(store.Submission{ID: "reads-1", FormID: "zz-acme-f", RawData: long, CreatedAt: time.Now()}, a); err != nil || out == store.Waits {
					t.Fatalf("the message is %q, %v", out, err)
				}
				if j, err := s.TakeEntry(store.WaitlistEntry{ID: "reads-2", WaitlistID: "zz-acme-w", Email: "reads@people.example", RawData: long}, a); err != nil || j.Waits {
					t.Fatalf("the sign-up is %+v, %v", j, err)
				}
			})
			h.settled()
			ada := h.as(h.ada, h.acme)
			conn, left := ada.twin().standsStill(ada.root + path)
			ada.removesIt(acmeName).saysAll(t, "PAY-AC36 with somebody who reads no further", acmeName+" is deleted")
			select {
			case <-left:
				t.Fatal("the answer was over before the deletion, so this tests nothing")
			default:
			}
			if limit := conn.passes(t); limit <= 0 || limit > 2*time.Minute {
				t.Fatalf("PAY-AC37 whoever reads no further has %v for the next piece, want two minutes at most", limit)
			}
			support.Within(t, support.Hangs, left, "the end of an answer that nobody reads")
			h.settled()
			if err := filepath.WalkDir(h.dir, func(path string, _ fs.DirEntry, err error) error {
				if strings.Contains(filepath.Base(path), h.acme) {
					t.Errorf("PAY-AC37 once the reader is gone there is still %s", path)
				}
				if errors.Is(err, fs.ErrNotExist) { // of the main database, which is in use
					return nil
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if all, err := h.main.BeingDeleted(); err != nil || len(all) != 0 {
				t.Errorf("PAY-AC37 once the reader is gone there is left to do %v, %v", all, err)
			}
			h.isLeft(t, "the other", h.box, true)
		})
	}
}

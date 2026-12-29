package main

import (
	"bufio"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// Who only asks about an address, as a program that looks whether a link works, or shows what is behind it, does
// with HEAD, is told what whoever opens it is told, and has used nothing up.

// aboutEach are addresses to ask about for every route of a visitor that can be opened. A new route has to be
// put here.
func aboutEach(w *aWorld) map[string][]string {
	gives, plain, over, removed, link := w.newForm(true), w.newForm(false), w.newForm(true), w.newForm(true), w.newForm(false)
	at := map[string]string{}
	for _, form := range []string{gives, over, removed} {
		at[form], _ = w.lands(form)
	}
	w.in(func(s *store.Store) {
		if err := s.SaveFreebie(store.Freebie{FormID: link, Link: "https://elsewhere.example/guide", Name: "the guide", Subject: "s", Text: "t"}, nil); err != nil {
			w.t.Fatal(err)
		}
		if _, err := s.DB().Exec("UPDATE gifts SET until = '2020-01-01 00:00:00' WHERE form_id = ?", over); err != nil {
			w.t.Fatal(err)
		}
		if err := s.RemoveFreebie(removed); err != nil {
			w.t.Fatal(err)
		}
	})
	at[link], _ = w.lands(link)
	nobodys := strings.Repeat("A", 22)
	toLeave := w.linkToLeave()
	thanks := []string{at[gives], at[over], at[removed], at[link], "/f/" + gives + "/thanks/" + nobodys, "/f/" + plain + "/thanks/" + nobodys, "/f/never/thanks/" + nobodys}
	var files []string
	for _, one := range thanks {
		files = append(files, one+"/file")
	}
	return map[string][]string{
		"/f/{formID}":                   {"/f/" + gives, "/f/never"},
		"/w/{waitlistID}":               {"/w/" + w.list, "/w/never"},
		"/f/{formID}/form":              {"/f/" + gives + "/form", "/f/never/form"},
		"/f/{formID}/thanks":            {"/f/" + gives + "/thanks", "/f/never/thanks"},
		"/f/{formID}/thanks/{key}":      thanks,
		"/f/{formID}/thanks/{key}/file": files,
		leaveAddress:                    {toLeave, toLeave + "x", "/w/never/leave/" + nobodys},
		"/success":                      {"/success", "/success?position=3"},
		"/embed.js":                     {"/embed.js"},
		"/static/*":                     {"/static/app.css", "/static/form.js", "/static/nothing.css"},
	}
}

func TestEveryAddressOfAVisitorCanBeAskedAbout(t *testing.T) { // T14-2, ACT-AC33, ACT-AC43
	t.Parallel()
	eachWorld(t, func(t *testing.T, w *aWorld) {
		about := aboutEach(w)
		routes, is := w.r.(chi.Routes)
		if h, on := w.r.(*gifts); on {
			routes, is = h.Handler.(chi.Routes)
		}
		if !is {
			t.Fatalf("the routes of a %T can't be read", w.r)
		}
		looked := map[string]bool{}
		if err := chi.Walk(routes, func(method, route string, h http.Handler, _ ...func(http.Handler) http.Handler) error {
			if _, none, _ := actionOf(h); method == http.MethodGet && (none == forVisitors || none == publicFile) {
				looked[route] = true
				if len(about[route]) == 0 {
					t.Errorf("GET %s is an address for visitors that aboutEach has not", route)
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		support.Comes(t, "the emails of the freebies to be sent", func() (left any, none bool) {
			w.in(func(s *store.Store) { left = value(t, s.DB(), "SELECT count(*) FROM runs WHERE state = 'waits'") })
			return left, left == "0"
		})
		stands := func() (is string) {
			w.in(func(s *store.Store) {
				is = value(t, s.DB(), `SELECT (SELECT group_concat(submission_id || key || on_page || until, ' ') FROM gifts) || ' | ' || (SELECT coalesce(group_concat(submission_id || key || until, ' '), '') FROM gift_keys)
					|| ' | ' || (SELECT group_concat(id || state || tries, ' ') FROM runs) || ' | ' || (SELECT group_concat(id || coalesce(left_at, ''), ' ') FROM waitlist_entries)`)
			})
			return is
		}
		server := httptest.NewServer(w.r) // a real one, since it is what leaves the body out for HEAD
		defer server.Close()
		client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		ask := func(method, path string) answer {
			t.Helper()
			req, err := http.NewRequest(method, server.URL+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Accept", chrome)
			resp, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Header.Del("Date")
			return answer{path: path, status: resp.StatusCode, header: resp.Header, body: bodyOf(t, resp)}
		}
		before := stands()
		for _, route := range slices.Sorted(maps.Keys(about)) {
			if !looked[route] {
				t.Errorf("GET %s is no address for visitors any more: take it out of aboutEach", route)
			}
			for n, path := range about[route] {
				where := fmt.Sprintf("HEAD %s, the %d. of its addresses", route, n+1)
				asked := ask(http.MethodHead, path) // before anybody opens it
				opened := ask(http.MethodGet, path)
				if asked.status != opened.status || asked.body != "" {
					t.Errorf("%s: it is answered %d with %d bytes, want %d as GET is, and no body", where, asked.status, len(asked.body), opened.status)
					continue
				}
				// How long the body is may be left out, but for a file, where it is what one wants to know.
				long, isLong := asked.header.Get("Content-Length"), opened.header.Get("Content-Length")
				if aFile := opened.header.Get("Content-Disposition") != ""; long != isLong && (long != "" || aFile) {
					t.Errorf("%s: it says %q bytes, and GET %q", where, long, isLong)
				}
				for _, a := range []answer{asked, opened} {
					a.header.Del("Content-Length")
				}
				if !maps.EqualFunc(asked.header, opened.header, slices.Equal) {
					t.Errorf("%s: it is told %v, and GET %v", where, asked.header, opened.header)
				}
			}
		}
		if after := stands(); after != before {
			t.Errorf("asked about and opened, the keys, the emails and the list are\n%s\nand were\n%s", after, before)
		}
	})
}

// TestAskingAboutAFileTakesNoPlaceOfADownload: as many as may be are under way from one place.
func TestAskingAboutAFileTakesNoPlaceOfADownload(t *testing.T) { // ACT-AC33
	t.Parallel()
	content := someBytes(300 << 10)
	aFolderOfTwo(t, t.TempDir())
	shippedTemplates(t)
	for where, made := range map[string]func(t *testing.T) (http.Handler, string){
		"the service": func(t *testing.T) (http.Handler, string) { return aServiceThatGives(t, content) },
		"an install": func(t *testing.T) (http.Handler, string) {
			r, s := testRouter(t)
			aForm(t, s, "f1", "Contact")
			givesFile(t, s, "f1", "list.pdf", content)
			_, path, _ := isGiven(t, r, 1, "f1", elif)
			return r, path + "/file"
		},
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				routes, path := made(t)
				connect := overPipes(t, routes)
				const from = "198.51.100.1"
				about := func(when string) {
					t.Helper()
					conn := connect()
					defer conn.Close()
					if _, err := fmt.Fprintf(conn, "HEAD %s HTTP/1.1\r\nHost: example.com\r\nX-Forwarded-For: %s\r\nAccept: text/html\r\nConnection: close\r\n\r\n", path, from); err != nil {
						t.Fatal(err)
					}
					resp, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodHead})
					if err != nil {
						t.Fatal(err)
					}
					defer resp.Body.Close()
					if resp.StatusCode != http.StatusOK || resp.ContentLength != int64(len(content)) || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "attachment") {
						t.Errorf("ACT-AC33 %s, asked about %s: %d, %d bytes, %q; want 200 and the %d of the file", where, when, resp.StatusCode, resp.ContentLength, resp.Header.Get("Content-Disposition"), len(content))
					}
				}
				for range 2 * downloadsOfOnePlace {
					about("before any download")
				}
				for n := range downloadsOfOnePlace {
					asksForFile(t, connect(), path, from).isUnderWay(fmt.Sprintf("download %d of one place", n+1))
				}
				about("beside six downloads of one place")
				asksForFile(t, connect(), path, from).isTooMany("the seventh download")
			})
		})
	}
}

// TestAskingAboutAFileReadsNoMoreOfALargeOne: whoever asks takes no place of a download, so it may cost no more than a
// page does.
func TestAskingAboutAFileReadsNoMoreOfALargeOne(t *testing.T) { // ACT-AC33, P4-end P7
	t.Parallel()
	asked := func(size int) (about, opened int) {
		r, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		givesFile(t, s, "f1", "list.pdf", someBytes(size))
		v, path, _ := isGiven(t, r, 1, "f1", elif)
		q := watchQueries(t, s)
		about = q.During(nil, func() {
			if a := v.send(asBrowser(http.MethodHead, path+"/file")); a.status != http.StatusOK || a.header.Get("Content-Length") != fmt.Sprint(size) {
				t.Errorf("ACT-AC33 a file of %d bytes, asked about: %d, %q bytes", size, a.status, a.header.Get("Content-Length"))
			}
		})
		return about, q.During(nil, func() { must(t, v.get(path+"/file"), http.StatusOK) })
	}
	small, _ := asked(100)
	large, opened := asked(3 << 20)
	if large != small || opened <= large {
		t.Errorf("ACT-AC33 asked about, a file of 3 MB asks the database %d questions, a small one %d, and a download of it %d; want as many as the small one, and more for the download", large, small, opened)
	}
}

// TestAskingAboutAPageCountsAsLookingAtIt, or who tries addresses would try them so.
func TestAskingAboutAPageCountsAsLookingAtIt(t *testing.T) { // ACT-AC28, E12
	t.Parallel()
	aFolderOfTwo(t, t.TempDir())
	shippedTemplates(t)
	onAClockThatStands(t, func(t *testing.T) {
		install, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		few := func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 5, 5 }
		for _, tc := range []struct {
			where, path string
			r           http.Handler
		}{
			{"a ready-made form of an install", "/f/f1/form", install},
			{"a ready-made form that never was, on the service", "/f/never/form", theService(t, few)},
			{"a page of thanks that never was, on the service", "/f/never/thanks/" + strings.Repeat("A", 22), theService(t, few)},
			{"a file that never was, on the service", "/f/never/thanks/" + strings.Repeat("A", 22) + "/file", theService(t, few)},
		} {
			v := newVisitor(t, tc.r)
			for range lookBurst + 1 {
				if a := v.send(asBrowser(http.MethodHead, tc.path)); a.status == http.StatusMethodNotAllowed {
					t.Fatalf("%s: it can't be asked about", tc.where)
				}
			}
			if a := v.get(tc.path); a.status != http.StatusTooManyRequests {
				t.Errorf("%s: asked about again and again, it can still be opened: %d", tc.where, a.status)
			}
		}
	})
}

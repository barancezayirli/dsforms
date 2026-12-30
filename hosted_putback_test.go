package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The service goes on while an organization of it is put back from a copy, by the program as it
// is built, beside it. What the command itself does is tested in internal/cli.

// beside is the program for the folder of a service that is open, and the folder of its copies.
func (h *hosted) beside() (p *program, backups string) {
	h.t.Helper()
	p = newProgram(h.t, forAnyFolder(h.t))
	p.last = []string{"HOSTED_DIR=" + h.dir, "KEEP_BACKUPS_DAYS=31"}
	return p, filepath.Join(p.dir, "backups")
}

// copies makes one of the service, and gives its folder.
func (h *hosted) copies(p *program, backups string) string {
	h.t.Helper()
	if said, err := p.run(nil, "backup", "create").CombinedOutput(); err != nil {
		h.t.Fatalf("ORG-AC31 a copy of the service: %v\n%s", err, said)
	}
	all, err := os.ReadDir(backups)
	if err != nil || len(all) != 1 {
		h.t.Fatalf("ORG-AC31 the folder of the copies has %v, %v; want one", all, err)
	}
	return filepath.Join(backups, all[0].Name())
}

// TestTheOpenServiceGoesOnWithWhatWasPutBack: with no start in between, a form that came back
// takes messages and tells of them, one made since is gone like any that never was, and nothing
// that was owed when the copy was made goes out.
func TestTheOpenServiceGoesOnWithWhatWasPutBack(t *testing.T) { // ORG-AC31, ORG-AC10
	t.Parallel()
	h, box, said := goesOut(t, 20)
	thanked(t, "a message", writes(t, h, 0, "/f/f1", chrome, "message=zz-old."))
	thanked(t, "a sign-up", writes(t, h, 1, "/w/w1", chrome, "email=zz-old@example.org"))
	mailTo(t, box, "one@people.example", 1)
	mailTo(t, box, "zz-old@example.org", 1)
	h.settled()
	p, backups := h.beside()
	given := h.copies(p, backups)

	// The copy is of a moment before any of it was told, and has an email to the list to send.
	var file string
	if err := filepath.WalkDir(given, func(path string, _ os.DirEntry, err error) error {
		if filepath.Base(path) == h.acme+".db" {
			file = path
		}
		return err
	}); err != nil || file == "" {
		t.Fatalf("ORG-AC31 the copy has no file of Acme, %v", err)
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []string{
		"UPDATE runs SET state = 'waits', tries = 0, ended_at = ''",
		"UPDATE waitlist_entries SET confirm_owed = 1",
		"INSERT INTO broadcasts (id, waitlist_id, subject, body) VALUES ('zz-b', 'w1', 'zz-owed', 'zz-owed')",
		"INSERT INTO deliveries (id, broadcast_id, email) SELECT 'zz-d' || id, 'zz-b', email FROM waitlist_entries WHERE waitlist_id = 'w1'",
	} {
		if _, err := db.Exec(one); err != nil {
			t.Fatal(one, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	h.addsForm(h.acme, store.Form{ID: "f2", Name: "Made since", EmailTo: "two@people.example"})
	thanked(t, "a message to the form made since", writes(t, h, 2, "/f/f2", chrome, "message=zz-since."))
	mailTo(t, box, "two@people.example", 1)
	h.in(h.acme, func(s *store.Store) {
		if err := s.DeleteForm("f1"); err != nil {
			t.Fatal(err)
		}
	})
	h.settled()
	h.counts("before it", h.acme, service.Tally{Accepted: 3})
	mails, told := emailed(box, ""), said()

	p.command(t, "org", "restore", h.acme, given)
	h.behind.LookAtChanges(context.Background())
	h.behind.Round(context.Background())
	h.behind.SendMail(context.Background())
	// Told after all that could be told of the copy: it is behind it in every line.
	thanked(t, "a message to the form that came back", writes(t, h, 3, "/f/f1", chrome, "message=zz-new."))
	thanked(t, "a sign-up to the list that came back", writes(t, h, 4, "/w/w1", chrome, "email=zz-new@example.org"))
	mailTo(t, box, "one@people.example", 2).Says(t, "zz-new.")
	mailTo(t, box, "zz-new@example.org", 1)
	h.settled()
	if n := emailed(box, ""); n != mails+2 {
		t.Errorf("ORG-AC31 %d emails went out after it, want the two of what is new", n-mails)
	}
	if more := strings.TrimPrefix(said(), told); strings.Contains(more, "zz-old") || strings.Count(more, "zz-new.") != 1 {
		t.Errorf("ORG-AC31 the chat was told %q after it, want what is new alone", more)
	}
	h.counts("after it", h.acme, service.Tally{Accepted: 5})

	gone, never := writes(t, h, 5, "/f/f2", chrome, "message=zz"), writes(t, h, 5, "/f/never-was", chrome, "message=zz")
	if gone.status != never.status || gone.body != never.body || gone.status != http.StatusNotFound {
		t.Errorf("ORG-AC31 the form made since answers %d, and one that never was %d; the same words: %v", gone.status, never.status, gone.body == never.body)
	}
	ada := h.as(h.ada, h.acme)
	forms := must(t, ada.get(ada.root+"/admin/forms"), http.StatusOK)
	found := must(t, ada.get(ada.root+"/admin/search?q="+url.QueryEscape("zz-old")), http.StatusOK)
	if !strings.Contains(forms.body, "/admin/forms/f1") || strings.Contains(forms.body, "Made since") || !strings.Contains(found.body, "/admin/forms/f1/submissions/") {
		t.Errorf("ORG-AC31 the pages have the form that came back: %v, the one made since: %v, the message that came back: %v",
			strings.Contains(forms.body, "/admin/forms/f1"), strings.Contains(forms.body, "Made since"), strings.Contains(found.body, "/admin/forms/f1/submissions/"))
	}
	if got := h.fate(h.acme, "zz-since"); got != (fate{}) {
		t.Errorf("ORG-AC31 the message to the form made since is %+v", got)
	}
}

// TestVisitorsWhileAnOrganizationIsPutBack: they are thanked, and their message is there or in
// the copy of what was replaced, or they are asked to try again. Those of another organization
// notice nothing.
func TestVisitorsWhileAnOrganizationIsPutBack(t *testing.T) { // ORG-AC31
	t.Parallel()
	visitorsMeanwhile(t, false)
}

// TestVisitorsWhileALostOrganizationIsPutBack: its file is gone. They are asked to try again
// until all of it is back, never told that there is no such form, and whoever is thanked has
// not written into a file that goes again.
func TestVisitorsWhileALostOrganizationIsPutBack(t *testing.T) { // ORG-AC31, ORG-AC19
	t.Parallel()
	visitorsMeanwhile(t, true)
}

func visitorsMeanwhile(t *testing.T, lost bool) {
	t.Helper()
	h := theService(t, nil)
	h.allows(plan.Change{Messages: number(1_000_000)})
	p, backups := h.beside()
	given := h.copies(p, backups)
	if lost {
		// It was opened before: one that never was is made at the first request, and this is lost.
		ada := h.as(h.ada, h.acme)
		must(t, ada.get(ada.root+"/admin"), http.StatusOK)
		h.settled()
		h.closesAll()
		if err := os.Remove(h.file(h.acme)); err != nil {
			t.Fatal(err)
		}
		if a := writes(t, h, 8000, "/f/zz-acme-f", chrome, "message=qv-before."); a.status != http.StatusServiceUnavailable {
			t.Fatalf("ORG-AC19 with its file gone a visitor is answered %d: %.200s", a.status, a.words)
		}
	}
	ended := make(chan struct{})
	var mu sync.Mutex
	var kept []string
	var all sync.WaitGroup
	for lane := range 3 {
		all.Add(1)
		go func() {
			defer all.Done()
			for n := 0; ; n++ {
				of, form := h.acme, "zz-acme-f"
				if lane == 2 {
					of, form = h.box, "zz-box-f"
				}
				word := fmt.Sprintf("qv-%d-%d.", lane, n)
				a := writes(t, h, 1000*(lane+1)+n, "/f/"+form, chrome, "message="+word)
				switch {
				case a.status == http.StatusFound:
					thanked(t, "a visitor", a)
					mu.Lock()
					kept = append(kept, of+" "+word)
					mu.Unlock()
				case of != h.acme || a.status != http.StatusServiceUnavailable:
					t.Errorf("ORG-AC31 a visitor of %s is answered %d: %.300s", form, a.status, a.words)
					return
				}
				select {
				case <-ended:
					return
				default:
				}
			}
		}()
	}
	ofAcme := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.ContainsFunc(kept, func(one string) bool { return strings.HasPrefix(one, h.acme) })
	}
	if !lost { // or the restore is over before a visitor of a busy computer is
		if err := support.Until("a visitor of Acme to be thanked", func() (bool, string, error) { return ofAcme(), "none was", nil }); err != nil {
			t.Error(err)
		}
	}
	said, err := p.run(nil, "org", "restore", h.acme, given).CombinedOutput()
	close(ended)
	all.Wait()
	h.settled()
	if err != nil {
		t.Fatalf("ORG-AC31 the restore: %v\n%s", err, said)
	}
	if lost {
		thanked(t, "ORG-AC31 a visitor once it is back", writes(t, h, 9000, "/f/zz-acme-f", chrome, "message=qv-after."))
		kept = append(kept, h.acme+" qv-after.")
		h.settled()
		for _, one := range kept {
			if of, word, _ := strings.Cut(one, " "); h.fate(of, word) == (fate{}) {
				t.Errorf("ORG-AC31 the visitor who wrote %s was thanked, and it is nowhere", word)
			}
		}
		if h.fate(h.acme, "About zz-acme") == (fate{}) {
			t.Error("ORG-AC31 what the copy had is not back")
		}
		return
	}
	was := regexp.MustCompile(regexp.QuoteMeta(backups) + `/\S+\.db`).FindString(string(said))
	db, err := sql.Open("sqlite", "file:"+was+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, one := range kept {
		of, word, _ := strings.Cut(one, " ")
		there := h.fate(of, word)
		var before int
		if err := db.QueryRow("SELECT count(*) FROM submissions WHERE instr(data, ?) > 0", word).Scan(&before); err != nil {
			t.Fatalf("ORG-AC31 the copy of what was replaced, %q: %v", was, err)
		}
		if there == (fate{}) && (of != h.acme || before == 0) {
			t.Errorf("ORG-AC31 the visitor who wrote %s was thanked, and it is nowhere", word)
		}
	}
}

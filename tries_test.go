package main

import (
	"net/http"
	"regexp"
	"strconv"
	"testing"
	"time"
)

// What the sign-in says of wrong passwords is what it does: how many there may be, and how long
// somebody waits then.

var (
	triesSaid = regexp.MustCompile(`\b(\d+) attempts, then a (\d+)-minute lockout\b`)
	waitsFor  = regexp.MustCompile(`\bTry again in (\d+) minutes\b`)
)

// numbersIn are those of a sentence that a page has.
func numbersIn(t *testing.T, a answer, sentence *regexp.Regexp) (all []int) {
	t.Helper()
	found := sentence.FindStringSubmatch(a.words)
	if found == nil {
		t.Fatalf("%s (%d) has not the sentence %s: %.300q", a.path, a.status, sentence, a.words)
	}
	for _, digits := range found[1:] {
		n, err := strconv.Atoi(digits)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, n)
	}
	return all
}

func TestAnInstallTakesAsManyTriesAsItSays(t *testing.T) { // GRD-AC17
	t.Parallel()
	r, _ := testRouter(t)
	v := newVisitor(t, r)
	page := must(t, v.get("/admin/login"), http.StatusOK)
	says := numbersIn(t, page, triesSaid)
	for n := range says[0] {
		if a := v.signIn(page, "admin", "a wrong one"); a.status == http.StatusTooManyRequests {
			t.Fatalf("GRD-AC17 it says that there are %d tries, and takes %d", says[0], n)
		}
	}
	a := must(t, v.signIn(page, "admin", "admin"), http.StatusTooManyRequests)
	if wait := numbersIn(t, a, waitsFor); wait[0] != says[1] {
		t.Errorf("GRD-AC17 the page says %d minutes, and once they are used up %d", says[1], wait[0])
	}
}

func TestTheServiceShutsOutForAsLongAsItSays(t *testing.T) { // ORG-AC5, ORG-AC7
	t.Parallel()
	h := theService(t, nil)
	v := h.browser()
	page := must(t, v.get("/admin/login"), http.StatusOK)
	shut := answer{}
	for n := 0; shut.status != http.StatusTooManyRequests; n++ {
		if n > 50 {
			t.Fatalf("ORG-AC7 after %d wrong ones there is no wait", n)
		}
		shut = v.signIn(page, h.ben.Username, "a wrong one")
	}
	wait := time.Duration(numbersIn(t, shut, waitsFor)[0]) * time.Minute
	h.later(wait - time.Minute)
	must(t, v.signIn(page, h.ben.Username, theirPassphrase), http.StatusTooManyRequests)
	h.later(time.Minute + time.Second)
	must(t, v.signIn(page, h.ben.Username, theirPassphrase), http.StatusFound)
}

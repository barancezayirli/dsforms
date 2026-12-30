package main

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"runtime/pprof"
	"testing"

	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestWhoLeftStaysOutAfterABackupIsRestored on the Backups page: who left since then, and the links
// in the emails since then.
func TestWhoLeftStaysOutAfterABackupIsRestored(t *testing.T) { // ACT-R21, E54
	t.Parallel()
	l := lettersAt(t, site, 3)
	before := leaveLink(t, l.s, "w1", "p2@example.com")
	content := backupOf(t, l.s)
	left := leaveLink(t, l.s, "w1", "p1@example.com")
	leavesByMail(t, "ACT-R21", l.r, left)
	since := leaveLink(t, l.s, "w1", "p3@example.com") // in an email that went out after the backup
	if to := must(t, admin(t, l.r).restore(content), http.StatusFound).to; to != "/admin/login" {
		t.Fatalf("the backup is not restored, and leads to %q", to)
	}
	isOut(t, "ACT-R21 after the restore", l.s, "w1", "p1@example.com", true)
	must(t, newVisitor(t, l.r).get(left), http.StatusOK).saysAll(t, "ACT-R21 after the restore", hasLeft)
	l.writesToAll("News")
	inARow(t, 2, l.worker(3).RunOnce)
	for who, want := range map[string]int{"p1@example.com": 0, "p2@example.com": 1, "p3@example.com": 1} {
		l.got("ACT-R21 after the restore", who, want)
	}
	for who, link := range map[string]string{"p2@example.com": before, "p3@example.com": since} {
		leavesByMail(t, "ACT-R21 the link of "+who, l.r, link)
		isOut(t, "ACT-R21 by a link from before the restore", l.s, "w1", who, true)
	}
}

// TestWhoLeavesWhileABackupIsRestoredIsOut: the restore waits for its turn to write as their mail program
// asks for it, so theirs is the next write after the first of the restore. They are told that it is done.
func TestWhoLeavesWhileABackupIsRestoredIsOut(t *testing.T) { // ACT-R21, ACT-R20, E54
	t.Parallel()
	l := lettersAt(t, site, 2)
	link := leaveLink(t, l.s, "w1", "p1@example.com")
	content := backupOf(t, l.s)
	v := admin(t, l.r)
	tx, err := l.s.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	inLine := func(what string, do func() answer) (over chan answer) {
		over = make(chan answer, 1)
		label := t.Name() + ": " + what
		go pprof.Do(context.Background(), pprof.Labels("write", label), func(context.Context) { over <- do() })
		support.Comes(t, what+" to stand in line", func() (any, bool) { return nil, support.StandsIn(label, ".(*turns).join") })
		return over
	}
	restored := inLine("the restore", func() answer { return v.restore(content) })
	left := inLine("who leaves", func() answer { return programSends(t, l.r, link, urlencoded, oneClick, nil) })
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if to := must(t, <-restored, http.StatusFound).to; to != "/admin/login" {
		t.Fatalf("the backup is not restored, and leads to %q", to)
	}
	didAsRFC8058(t, "ACT-R20", <-left)
	isOut(t, "ACT-R21 after the restore", l.s, "w1", "p1@example.com", true)
	l.writesToAll("News")
	inARow(t, 1, l.worker(3).RunOnce)
	for who, want := range map[string]int{"p1@example.com": 0, "p2@example.com": 1} {
		l.got("ACT-R21 after the restore", who, want)
	}
}

// TestTheGuideSaysThatANewInstallKnowsNobodyWhoLeft: a backup that is put into an empty one can bring
// people back who left after it was made.
func TestTheGuideSaysThatANewInstallKnowsNobodyWhoLeft(t *testing.T) { // ACT-R21, E54
	t.Parallel()
	raw, err := os.ReadFile("docs/operations.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range regexp.MustCompile(`\n\s*\n`).Split(string(raw), -1) {
		if regexp.MustCompile(`(?i)\b(empty|new|fresh)\s+install`).MatchString(part) && regexp.MustCompile(`(?i)\b(left|unsubscribed)\b`).MatchString(part) && regexp.MustCompile(`(?i)\bwaitlist`).MatchString(part) {
			return
		}
	}
	t.Error("ACT-R21 docs/operations.md doesn't say that a backup in an empty install brings back who left a waitlist since")
}

// TestTheGuideSaysWhoIsOutAfterARestoreThoughTheyJoinedAgain: they left before the backup was made, so
// it has them as somebody who left.
func TestTheGuideSaysWhoIsOutAfterARestoreThoughTheyJoinedAgain(t *testing.T) { // ACT-R21, E54
	t.Parallel()
	raw, err := os.ReadFile("docs/operations.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range regexp.MustCompile(`\n\s*\n`).Split(string(raw), -1) {
		if !regexp.MustCompile(`(?i)\bwaitlist`).MatchString(part) {
			continue
		}
		for _, sentence := range regexp.MustCompile(`[.:]\s`).Split(part, -1) {
			if regexp.MustCompile(`(?i)\bleft\b[\s\S]*\bbefore\b`).MatchString(sentence) && regexp.MustCompile(`(?i)\b(joined|signed\s+up)\s+again\b`).MatchString(sentence) {
				return
			}
		}
	}
	t.Error("ACT-R21 docs/operations.md doesn't say that who left a waitlist before the backup was made, and joined again since, is out after it is restored")
}

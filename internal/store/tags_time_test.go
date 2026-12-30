package store

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
)

// TestSlow_TagsMakeALongInboxAtMostHalfAsFast compares what the page of a form asks for, and what
// a message asks for, among 50,000 messages: without tags, as before there were any, and with three
// on each. One is measured after the other, so that a busy computer slows both, and the best of
// several counts.
func TestSlow_TagsMakeALongInboxAtMostHalfAsFast(t *testing.T) { // TAG-R1 (default)
	b, _ := inFile(t)
	fill := func(statement string) {
		t.Helper()
		if _, err := b.DB().Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	for _, form := range []string{"f1", "f2"} {
		fill(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 50000)
			INSERT INTO submissions (id, form_id, data, created_at, read)
			SELECT '` + form + `-' || n, '` + form + `', '{"name":"Ada","email":"ada@example.com","message":"What does a hundred of the boxes cost?"}', datetime('2027-01-01', n || ' minutes'), n % 3 > 0 FROM i`)
	}
	// Each of f1 has three, of thirty that there are. f2 is as it was before the tags.
	fill(`INSERT INTO tags (submission_id, form_id, key, name, tagged_at)
		SELECT s.id, 'f1', 'tag ' || (k.value * 10 + (s.rowid + k.value) % 10), 'Tag ' || (k.value * 10 + (s.rowid + k.value) % 10), s.created_at
		FROM submissions s, json_each('[0,1,2]') k WHERE s.form_id = 'f1'`)
	// But the oldest thirty, which a list of those without a tag has to look for behind all others.
	fill("DELETE FROM tags WHERE submission_id IN (SELECT id FROM submissions WHERE form_id = 'f1' ORDER BY created_at LIMIT 30)")
	if n := value(t, b.Store, "SELECT COUNT(*) FROM tags"); n != "149910" {
		t.Fatalf("there are %s tags, want 149,910", n)
	}
	took := func(do func() error) time.Duration {
		t.Helper()
		from := time.Now()
		b.must(do())
		return time.Since(from)
	}
	page := func(form string, tag TagFilter, tags bool) func() error {
		return func() error {
			list, err := b.ListSubmissionsFiltered(form, ReadAny, tag, access.AllForms(), 25, 0)
			if err != nil || len(list) != 25 {
				return fmt.Errorf("the list has %d, %w", len(list), err)
			}
			if _, err := b.CountSubmissions(form); err != nil {
				return err
			}
			if _, err := b.UnreadCount(form); err != nil || !tags {
				return err
			}
			on, err := b.TagsOf(subIDs(list))
			if err != nil || (len(on) == 25) == tag.None {
				return fmt.Errorf("%d of the list have tags, %w", len(on), err)
			}
			counts, err := tagCounts(b.Store, form)
			if err != nil || len(counts.Tags) != 30 || counts.Tags[0].Count != 4997 {
				return fmt.Errorf("the counts are %v, %w", counts, err)
			}
			return nil
		}
	}
	beside := func(form, id string, tag TagFilter) func() error {
		return func() error {
			_, _, at, _, err := b.Neighbours(form, id, tag)
			if err != nil || at == 0 {
				return fmt.Errorf("it is at %d, %w", at, err)
			}
			return nil
		}
	}
	one := value(t, b.Store, "SELECT submission_id FROM tags WHERE key = 'tag 7' ORDER BY rowid LIMIT 1 OFFSET 2500")
	for name, of := range map[string]struct{ now, before func() error }{
		"the inbox":               {page("f1", AnyTag(), true), page("f2", AnyTag(), false)},
		"the inbox by a tag":      {page("f1", TagFilter{Key: "tag 7"}, true), page("f2", AnyTag(), false)},
		"next and previous":       {beside("f1", one, AnyTag()), beside("f2", "f2-25000", AnyTag())},
		"next and previous by it": {beside("f1", one, TagFilter{Key: "tag 7"}), beside("f2", "f2-25000", AnyTag())},
		"the inbox without a tag": {page("f1", TagFilter{None: true}, true), page("f2", AnyTag(), false)},
		"next and previous there": {beside("f1", "f1-9", TagFilter{None: true}), beside("f2", "f2-25000", AnyTag())},
	} {
		now, before := time.Hour, time.Hour
		for range 15 {
			before, now = min(before, took(of.before)), min(now, took(of.now))
			if now <= 2*before {
				break
			}
		}
		if now > 2*before {
			t.Errorf("TAG-R1 %s takes %v with tags and %v as before, want no more than twice", name, now, before)
		}
		t.Logf("%s: %v with tags, %v as before", name, now, before)
	}
}

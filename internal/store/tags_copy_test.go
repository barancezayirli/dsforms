package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// Tags, steps for one and what waits are in a copy, and come back with it (T47; TAG-AC3).

// withTags has something in everything that is new.
func (b *box) withTags() {
	b.t.Helper()
	b.has("f1", chatTo)
	b.hasFor(forLead, "f1", mailTo, "-webhook https://crm.example/off")
	b.waitsFor("big order", "f1", hookTo)
	b.waitsFor("", "f2", "email waits@example.com")
	b.must(b.SaveFreebie(Freebie{FormID: "f1", Link: "https://boxworks.example/guide", Name: "The guide", Since: b.now}, nil))
	b.must(second(b.DB().Exec("UPDATE freebies SET link_waits = 'https://boxworks.example/new', link_by = ?", anAgent)))
	b.comes("m1", 99)
	b.comes("m2", 99)
	b.comes("spam", 99)
	b.tags("m1", "Sales Lead")
	b.must(second(b.Tag("m1", "big order", true, b.later())))
	b.tags("spam", "sales lead")
	b.marked("spam")
	b.must(b.RunDone(b.claims("m1", StepEmail).ID, "Sent", b.now))
}

// all that is new, as the store says it.
func (b *box) taggedAll() string {
	b.t.Helper()
	var out []string
	for _, form := range []string{"f1", "f2"} {
		all, err := b.Steps(form)
		b.must(err)
		for _, one := range all {
			out = append(out, fmt.Sprintf("%s %s on %v for %q waits %v by %q at %v", one.Kind, one.Target, one.On, one.OnlyTag, one.Waits, one.AddedBy, one.AddedAt.Unix()))
		}
	}
	all, err := b.TagsOf([]string{"m1", "m2", "spam"})
	b.must(err)
	for _, id := range []string{"m1", "m2", "spam"} {
		for _, one := range all[id] {
			out = append(out, fmt.Sprintf("%s has %s (%s) by an agent %v at %v", id, one.Name, one.Key, one.ByAgent, one.At.Unix()))
		}
	}
	given, err := b.Freebie("f1")
	b.must(err)
	return strings.Join(append(out, given.Link+" and "+given.LinkWaits+" by "+given.LinkBy), "\n")
}

func TestTagsAndWhatWaitsComeBackWithACopy(t *testing.T) { // TAG-AC3
	t.Parallel()
	eachPutBack(t, func(t *testing.T, b *box, back func(string)) {
		b.withTags()
		was := b.taggedAll()
		copied := b.copied()

		b.untags("m1", "sales lead", "big order")
		b.tags("m2", "since then")
		for _, id := range b.stepIDs("f1") {
			b.must(b.RemoveStep(id))
		}
		b.must(b.RemoveFreebie("f1"))
		back(copied)

		if now := b.taggedAll(); now != was {
			t.Errorf("TAG-AC3 after the copy was put back:\n%s\nwant\n%s", now, was)
		}
		b.want("TAG-AC3 what its steps did", b.runOf("m1", StepEmail).State, RunIsDone)
		b.want("TAG-AC3 what goes out by itself", b.due(), "")
		// All goes on as before: the tag that was there makes nothing run again, and a new one does.
		if added, err := b.Tag("m1", "SALES LEAD", false, b.later()); added || err != nil {
			t.Errorf("TAG-AC3 the tag that came back, once more: %v, %v", added, err)
		}
		b.comes("m3", 99)
		b.want("TAG-AC3 a message without the tag", b.runOf("m3", StepSlack).State, RunWaits)
		b.tags("m3", forLead)
		b.want("TAG-AC3 a message with the tag", b.runOf("m3", StepEmail).State, RunWaits)
		if strings.Contains(b.ran("m3"), "webhook") {
			t.Errorf("TAG-AC3 what waited, or was off, runs after the copy: %s", b.ran("m3"))
		}
	})
}

// TestACopyFromBeforeTheTagsIsTaken: every step of it is for every message.
func TestACopyFromBeforeTheTagsIsTaken(t *testing.T) { // TAG-AC3, TAG-R13
	t.Parallel()
	for kind, open := range kindsOfFile {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			b := opened(t, open, filepath.Join(t.TempDir(), "data.db"))
			b.must(b.CreateForm(Form{ID: "f1", Name: "f1"}))
			b.has("f1", mailTo, chatTo)
			b.comes("m1", 99)
			steps, copied := b.listedNow("f1"), b.copied()
			asItWas(t, copied, withoutTags...)
			b.hasFor(forLead, "f1", hookTo)
			b.tags("m1", forLead)
			if kind == "an install" {
				b.must(b.BringUpToDate(copied))
				b.must(b.Usable(copied))
				b.must(b.CopyFrom(copied))
			} else {
				b.must(putsBack["on the hosted service"](b, copied))
			}
			b.want("TAG-AC3 the steps", b.listedNow("f1"), steps)
			b.want("TAG-AC3 the tags", b.tagged("m1"), "")
			b.comes("m2", 99)
			b.tags("m2", forLead)
			b.want("TAG-AC3 a new message with a tag", b.ran("m2"), "email waits 0, slack waits 0")
		})
	}
}

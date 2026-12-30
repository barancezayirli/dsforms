package takeout_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// The tags of the messages, and which step is for one or waits for a person, in the file with
// everything (T47 of phase 5; TAG-AC3).
//
//	tags.csv      a row for each tag of each message whose text the file has, form by form as the messages
//	              stand in their files, held ones after the others, and the tags in the order they were put there
//	steps.csv     for which tag alone, whether it waits, which agent set it up, and when it was made
//	freebies.csv  the link that waits, and which agent set it

func TestTheFileHasTagsAndTheStepsForThem(t *testing.T) { // TAG-AC3, TAG-R1
	t.Parallel()
	o := newOffice(t)
	s := o.own
	o.form(s, "f1", "Quote request")
	o.form(s, "f2", "=1+1")
	at := time.Date(2031, 3, 1, 8, 0, 0, 0, time.UTC)
	for _, one := range []store.Step{
		{Kind: store.StepEmail, On: true, Target: "hello@acme.example"},
		{Kind: store.StepEmail, On: true, Target: "zz-secret@acme.example", OnlyTag: "Sales  Lead"},
		{Kind: store.StepSlack, Target: "https://hooks.example/zz-secret", OnlyTag: "big order"},
		{Kind: store.StepWebhook, On: true, Target: "https://hooks.example/zz-secret", Waits: true, AddedBy: "=Form builder, an agent of ada"},
	} {
		one.FormID, one.AddedAt = "f1", at
		_, err := s.AddStep(one)
		o.must(err)
	}
	_, err := s.DB().Exec("UPDATE steps SET added_at = '' WHERE place = 1") // one from before there were tags
	o.must(err)
	for i, id := range []string{"m1", "m2", "m3"} {
		o.accepts(s, "f1", id, time.Duration(i+1)*time.Hour, map[string]string{"message": "x"})
	}
	o.accepts(s, "f2", "n1", time.Hour, map[string]string{"message": "x"})
	for i, one := range []struct {
		id, name string
		agent    bool
	}{{"m1", "Sales Lead", false}, {"m1", "-5 percent", true}, {"m3", "sales lead", false}, {"n1", "sales lead", true}} {
		added, err := s.Tag(one.id, one.name, one.agent, noon.Add(time.Duration(i)*time.Second))
		o.must(err)
		if !added {
			t.Fatalf("%s has no tag %q", one.id, one.name)
		}
	}
	_, err = s.HoldByHand("m3", "ada", store.NoLimit())
	o.must(err)
	// Of what waits for the plan, and of a held one over it, the file has the number alone.
	if out, err := s.TakeSubmission(o.message("f1", "qq-waits", time.Minute, map[string]string{"message": "x"}), store.Allow(noon, 0, 0, 14)); err != nil || out != store.Waits {
		t.Fatalf("the message is %q, %v", out, err)
	}
	o.holds(s, "f1", "qq-hidden", time.Minute, map[string]string{"message": "x"}, store.Allow(noon, 0, 0, 14))
	_, err = s.DB().Exec("INSERT INTO tags (submission_id, form_id, key, name, tagged_at) VALUES ('qq-waits', 'f1', 'qq-tag', 'qq-tag', '2031-03-10 12:00:00'), ('qq-hidden', 'f1', 'qq-tag', 'qq-tag', '2031-03-10 12:00:00')")
	o.must(err)
	o.form(o.others, "zz-theirs", "Theirs")
	o.accepts(o.others, "zz-theirs", "zz-of-theirs", time.Hour, map[string]string{"message": "x"})
	_, err = o.others.Tag("zz-of-theirs", "zz-tag-of-theirs", false, noon)
	o.must(err)

	f := o.takes()
	f.hasNone("TAG-AC3", "qq-", "zz-theirs", "zz-tag-of-theirs", "zz-secret", "hooks.example")
	tags := f.sheet("tags.csv")
	var got []string
	for _, row := range tags.rows {
		got = append(got, strings.Join(row, "|"))
	}
	if want := []string{
		"f1|Quote request|m1|Sales Lead|false|2031-03-10T12:00:00Z",
		"f1|Quote request|m1|'-5 percent|true|2031-03-10T12:00:01Z",
		"f1|Quote request|m3|Sales Lead|false|2031-03-10T12:00:02Z",
		"f2|'=1+1|n1|sales lead|true|2031-03-10T12:00:03Z",
	}; !slices.Equal(got, want) {
		t.Errorf("TAG-AC3 the tags in the file are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	steps := f.sheet("steps.csv")
	got = nil
	for _, row := range steps.rows {
		var one []string
		for _, column := range []string{"kind", "on", "address", "tag", "waits", "added_by", "added_at"} {
			one = append(one, steps.cell(row, column))
		}
		got = append(got, strings.Join(one, "|"))
	}
	if want := []string{
		"email|true|set||false||",
		"email|true|set|sales lead|false||2031-03-01T08:00:00Z",
		"slack|false|set|big order|false||2031-03-01T08:00:00Z",
		"webhook|false|set||true|'=Form builder, an agent of ada|2031-03-01T08:00:00Z",
	}; !slices.Equal(got, want) {
		t.Errorf("TAG-AC3 the steps in the file are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestTheFileOfAFormWithOnlyAStepForATag: forms.csv has no address, as there is none for every message.
func TestTheFileOfAFormWithOnlyAStepForATag(t *testing.T) { // TAG-R3, TAG-AC3, E7
	t.Parallel()
	o := newOffice(t)
	for i, one := range []store.Step{
		{Kind: store.StepEmail, On: true, Target: "zz@acme.example", OnlyTag: "sales lead"},
		{Kind: store.StepEmail, On: true, Target: "zz@acme.example", Waits: true},
	} {
		one.FormID = fmt.Sprint("f", i)
		o.form(o.own, one.FormID, "Quotes")
		_, err := o.own.AddStep(one)
		o.must(err)
	}
	forms := o.takes().sheet("forms.csv")
	for i := range 2 {
		if got := forms.cell(forms.row("id", fmt.Sprint("f", i)), "notifies"); got != "" {
			t.Errorf("TAG-R3 the file says that form f%d writes to %q for every message, want nobody", i, got)
		}
	}
}

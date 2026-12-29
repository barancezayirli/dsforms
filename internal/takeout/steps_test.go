package takeout_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// What each form does after a submit, and what came of it, in the file with everything (design §3 of phase 4).
//
//	steps.csv     a row for each step: where its message goes only as "set", the waitlist by its name, and what
//	              is chosen for Twenty, "name to Name; sum to Budget", as the page has it
//	happened.csv  a row for each step of each message that was let in, as far as it is. sent.csv, which was there
//	              first, are the emails to a waitlist.

// step gives a form of Acme one more step.
func (o *office) step(form string, kind store.StepKind, on bool, target string, rows ...store.Mapped) {
	o.t.Helper()
	_, err := o.own.AddStep(store.Step{FormID: form, Kind: kind, On: on, Target: target, Fields: store.MapTo(rows)})
	o.must(err)
}

func TestTheFileHasWhatEachFormDoesAfterASubmit(t *testing.T) { // ACT-R3, ACT-R9, PAY-AC34, design §3
	t.Parallel()
	o := newOffice(t)
	s := o.own
	o.must(s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "=Launch\nof \"May\""}))
	o.must(s.CreateWaitlist(store.Waitlist{ID: "w2", Name: "zz-gone"}))
	o.form(s, "f1", "Quote request")
	o.form(s, "f2", "=1+1")
	o.form(s, "f3", "Nothing after it")
	o.must(s.Connect(store.Connection{Kind: store.StepTwenty, Address: "https://zz-secret-crm.example", Key: "zz-secret-key", Since: noon}))
	o.step("f1", store.StepEmail, true, "zz-secret-hello@acme.example")
	o.step("f1", store.StepTwenty, true, "",
		store.Mapped{From: "name", To: store.ToName}, store.Mapped{From: "email", To: store.ToEmail}, store.Mapped{From: "firm", To: store.ToCompany},
		store.Mapped{From: "sum", To: "budget", Type: "TEXT", Label: "Budget"}, store.Mapped{From: "call me", To: "phones", Type: "PHONES", Label: "Phones"},
		store.Mapped{From: "message", To: store.ToNote}, store.Mapped{From: "sum", To: store.ToNote})
	o.step("f1", store.StepSlack, false, "https://hooks.example/zz-secret-slack")
	o.step("f1", store.StepDiscord, true, "https://hooks.example/zz-secret-discord")
	o.step("f1", store.StepWebhook, true, "https://hooks.example/zz-secret-hook")
	o.step("f1", store.StepWaitlist, true, "w1")
	o.step("f1", store.StepPage, true, "https://acme.example/zz-secret-thanks")
	o.step("f2", store.StepTwenty, true, "", store.Mapped{From: "=2+2", To: store.ToNote}, store.Mapped{From: "a\nb", To: "x", Type: "TEXT", Label: "@SUM(A1)"})
	o.step("f2", store.StepWaitlist, true, "w2")
	_, err := s.DB().Exec("DELETE FROM waitlists WHERE id = 'w2'")
	o.must(err)
	o.form(o.others, "zz-theirs", "Theirs")
	_, err = o.others.AddStep(store.Step{FormID: "zz-theirs", Kind: store.StepWebhook, On: true, Target: "https://hooks.example/zz-theirs"})
	o.must(err)

	f := o.takes()
	f.hasNone("ACT-R5", "zz-secret-hook", "zz-secret-slack", "zz-secret-discord", "zz-secret-crm", "zz-secret-key", "zz-theirs", "hooks.example")
	steps := f.sheet("steps.csv")
	of := func(form string) (rows [][]string) {
		for _, row := range steps.rows {
			if steps.cell(row, "form_id") == form {
				rows = append(rows, row)
			}
		}
		return rows
	}
	var got []string
	for i, row := range of("f1") {
		if place := steps.cell(row, "place"); place != fmt.Sprint(i+1) || steps.cell(row, "form") != "Quote request" {
			t.Errorf("ACT-R3 row %d is step %s of %q", i+1, place, steps.cell(row, "form"))
		}
		got = append(got, fmt.Sprintf("%s %s %q", steps.cell(row, "kind"), steps.cell(row, "on"), steps.cell(row, "address")))
	}
	if want := []string{`email true "set"`, `twenty true ""`, `slack false "set"`, `discord true "set"`, `webhook true "set"`, `waitlist true ""`, `page true "set"`}; !slices.Equal(got, want) {
		t.Errorf("ACT-R3 the steps of a form are\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, row := range of("f1") {
		kind, list, chosen := steps.cell(row, "kind"), steps.cell(row, "waitlist"), steps.cell(row, "fields")
		wantList, wantFields := "", ""
		switch kind {
		case "waitlist":
			wantList = "=Launch\nof \"May\""
		case "twenty":
			wantFields = "name to Name; email to Email; firm to Company; sum to Budget; call me to Phones; message to Note; sum to Note"
		}
		if !asText(list, wantList) || chosen != wantFields {
			t.Errorf("ACT-R9 of the step %s the waitlist is %q and the fields %q, want %q and %q", kind, list, chosen, wantList, wantFields)
		}
	}
	two := of("f2")
	if len(two) != 2 || len(of("f3")) != 0 || len(steps.rows) != 9 {
		t.Fatalf("ACT-R3 the forms have %d, %d and %d steps, want 7, 2 and none", len(of("f1")), len(two), len(of("f3")))
	}
	if got := steps.cell(two[0], "fields"); !asText(got, "=2+2 to Note; a\nb to @SUM(A1)") || !asText(steps.cell(two[0], "form"), "=1+1") {
		t.Errorf("PAY-AC34 fields that look like a formula are %q, of the form %q", got, steps.cell(two[0], "form"))
	}
	if got := steps.cell(two[1], "waitlist"); got != "" {
		t.Errorf("ACT-R3 a waitlist that is gone is %q", got)
	}
	for _, row := range steps.rows {
		for _, cell := range row {
			if strings.HasPrefix(cell, "=") || strings.HasPrefix(cell, "@") {
				t.Errorf("PAY-AC34 a spreadsheet calculates %q", cell)
			}
		}
	}
}

func TestTheFileHasWhatCameOfEachStep(t *testing.T) { // ACT-R10, ACT-AC18, PAY-AC34, design §3
	t.Parallel()
	o := newOffice(t)
	s := o.own
	o.form(s, "f1", "Quote request")
	for _, kind := range []store.StepKind{store.StepEmail, store.StepSlack, store.StepWebhook} {
		target := "https://hooks.example/zz-secret-" + string(kind)
		if kind == store.StepEmail {
			target = "hello@acme.example"
		}
		o.step("f1", kind, true, target)
	}
	o.must(s.SaveFreebie(store.Freebie{FormID: "f1", Name: "list.pdf", Subject: "Yours", Since: noon}, strings.NewReader("a list")))
	o.accepts(s, "f1", "m1", 2*time.Hour, map[string]string{"email": "elif@example.com"})
	o.accepts(s, "f1", "m2", time.Hour, map[string]string{"message": "x"})
	o.accepts(s, "f1", "m3", time.Hour, map[string]string{"message": "spam later"})
	for _, does := range []string{
		"UPDATE runs SET state = 'done', said = 'Sent', tries = 1, ended_at = '2031-03-10 10:00:01' WHERE submission_id = 'm1' AND kind = 'email'",
		"UPDATE runs SET state = 'failed', why = 'tries', said = '=1+1 answered 500,\n\"later\"', tries = 5, ended_at = '2031-03-10 11:00:01' WHERE submission_id = 'm1' AND kind = 'slack'",
		"UPDATE runs SET tries = 2, said = 'It answered 503', not_before = '2031-03-10 12:30:00' WHERE submission_id = 'm1' AND kind = 'webhook'",
		"UPDATE runs SET state = 'left_out', why = 'no_server' WHERE submission_id = 'm1' AND kind = 'freebie'",
		"DELETE FROM runs WHERE submission_id = 'm2' AND kind <> 'webhook'",
		// It was asked for a pause, and since when stands where the end of another one does.
		"UPDATE runs SET why = 'put_off', ended_at = '2031-03-10 11:30:00' WHERE submission_id = 'm2'",
		"DELETE FROM steps WHERE kind = 'webhook'", // what came of it stays
	} {
		_, err := s.DB().Exec(does)
		o.must(err)
	}
	_, err := s.HoldByHand("m3", "ada", store.NoLimit())
	o.must(err)
	// Of what waits for the plan the file has the number alone.
	if out, err := s.TakeSubmission(o.message("f1", "qq-waits", time.Minute, map[string]string{"message": "x"}), store.Allow(noon, 0, 0, 14)); err != nil || out != store.Waits {
		t.Fatalf("the message is %q, %v", out, err)
	}
	_, err = s.DB().Exec("INSERT OR IGNORE INTO runs (id, submission_id, step_id, kind, place, said) VALUES ('qq-run', 'qq-waits', 'qq-step', 'slack', 1, 'qq-said')")
	o.must(err)

	f := o.takes()
	f.hasNone("ACT-R5", "zz-secret", "hooks.example", "qq-")
	all := f.sheet("happened.csv")
	of := func(message string) (rows []string) {
		for _, row := range all.rows {
			if all.cell(row, "message_id") != message {
				continue
			}
			if all.cell(row, "form_id") != "f1" || all.cell(row, "form") != "Quote request" {
				t.Errorf("ACT-R10 a step of %s is of the form %q, %q", message, all.cell(row, "form_id"), all.cell(row, "form"))
			}
			var one []string
			for _, column := range []string{"place", "kind", "state", "why", "said", "tries", "at"} {
				one = append(one, strings.ReplaceAll(all.cell(row, column), "\r\n", "\n"))
			}
			rows = append(rows, fmt.Sprintf("%q", one))
		}
		return rows
	}
	for message, want := range map[string][][]string{
		"m1": {
			{"1", "email", "done", "", "Sent", "1", "2031-03-10T10:00:01Z"},
			{"2", "slack", "failed", "tries", "'=1+1 answered 500,\n\"later\"", "5", "2031-03-10T11:00:01Z"},
			{"3", "webhook", "waits", "", "It answered 503", "2", ""},
			{"4", "freebie", "left_out", "no_server", "", "0", ""},
		},
		"m2": {{"3", "webhook", "waits", "put_off", "", "0", ""}},
	} {
		var rows []string
		for _, one := range want {
			rows = append(rows, fmt.Sprintf("%q", one))
		}
		if got := of(message); !slices.Equal(got, rows) {
			t.Errorf("ACT-R10 what came of %s is\n%s\nwant\n%s", message, strings.Join(got, "\n"), strings.Join(rows, "\n"))
		}
	}
	// One that was marked as spam is in the file of the held ones, and so is what became of it.
	if got := of("m3"); len(got) == 0 || slices.ContainsFunc(got, func(row string) bool { return !strings.Contains(row, `"left_out" "spam"`) }) {
		t.Errorf("ACT-R10 what came of a message that was marked as spam is %q", got)
	}
}

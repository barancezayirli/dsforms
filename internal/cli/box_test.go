package cli

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What Boxworks has when it is copied, what becomes of it until it is put back, and what it
// has then. Each is written out here.

// boxHas is every row of Boxworks at the copy. Every column of every table has a value in one
// of them that is not what the column has by itself (TestEveryColumnOfACopyIsKnown).
var boxHas = []struct {
	table string
	rows  []record
}{
	{"forms", []record{
		{"id": "f-stays", "name": "zz-stays", "email_to": "eve@people.example", "redirect": "https://zz.example/thanks", "webhook_url": "https://hook.example/zz",
			"webhook_format": "slack", "created_at": "2027-01-02 03:04:05", "spam_threshold": "7", "came_in": `{"in":2}`, "chosen_fields": "1", "trap": "zz_trap",
			"had_messages": "1", "made_by": "zz-token", "made_at": "2027-01-02 03:04:05", "ready_title": "zz-title", "ready_button": "zz-button", "ready_thanks": "zz-thanks", "ready_colours": "dark"},
		{"id": "f-back", "name": "zz-back", "email_to": "ada@people.example", "created_at": "2027-01-03 03:04:05"},
		{"id": "f-lost", "name": "zz-lost", "email_to": "shop@elsewhere.example", "created_at": "2027-01-04 03:04:05"},
		{"id": "f-half", "name": "zz-half", "created_at": "2027-01-05 03:04:05"},
	}},
	{"form_fields", []record{
		{"form_id": "f-stays", "place": "1", "name": "zz-message", "kind": "long", "required": "1"},
		{"form_id": "f-stays", "place": "2", "name": "zz-email", "kind": "email"},
		{"form_id": "f-back", "place": "1", "name": "zz-message", "kind": "number"}, // chosen once, and any field is accepted again
	}},
	// A file, whose bytes are no text, and a link.
	{"freebies", []record{
		{"form_id": "f-stays", "id": "g-file", "name": "zz-list.pdf", "size": "8", "file": "g-file-2", "subject": "zz-yours", "body": "zz-here", "since": "2027-02-02 03:04:05"},
		{"form_id": "f-back", "id": "g-link", "link": "https://zz.example/guide", "name": "zz-guide", "since": "2027-02-03 03:04:05",
			"link_waits": "https://zz.example/new-guide", "link_name": "zz-new-guide", "link_by": "zz-agent", "link_at": "2027-02-04 03:04:05"},
	}},
	{"freebie_files", []record{
		{"freebie_id": "g-file", "file": "g-file-2", "piece": "1", "bytes": "%PDF\x00\xff"},
		{"freebie_id": "g-file", "file": "g-file-2", "piece": "2", "bytes": "\r\n"},
	}},
	{"settings", []record{{"name": "zz-setting", "value": "zz-set"}}},
	{"connections", []record{{"kind": "twenty", "address": "https://zz-crm.example", "api_key": "zz-key", "key_until": "2028-01-02 03:04:05",
		"since": "2027-01-02 03:04:05", "lost_at": "2027-03-01 03:04:05", "lost_why": "zz-ended"}}},
	// Beside those that the forms were given, one that is off, one for a tag and one that waits.
	{"steps", []record{{"id": "st-off", "form_id": "f-stays", "place": "9", "kind": "webhook", "is_on": "0",
		"target": "https://hook.example/zz-off", "fields": `{"zz":1}`},
		{"id": "st-tag", "form_id": "f-stays", "place": "10", "kind": "webhook", "is_on": "0", "target": "https://hook.example/zz-tag",
			"only_tag": "zz lead", "on_for_tag": "1", "added_at": "2027-02-04 03:04:05"},
		{"id": "st-waits", "form_id": "f-stays", "place": "11", "kind": "webhook", "is_on": "0", "target": "https://hook.example/zz-waits",
			"waits": "1", "added_by": "zz-agent", "added_at": "2027-02-05 03:04:05", "added_token": "zz-token"}}},
	{"submissions", []record{
		{"id": "m-in", "form_id": "f-stays", "data": `{"message":"zz-lamp"}`, "ip": "203.0.113.9", "read": "1", "created_at": "2027-03-02 03:04:05", "sent_key": "zz-key-of-a-form"},
		{"id": "m-back", "form_id": "f-back", "data": `{"message":"zz-chair"}`, "created_at": "2027-03-03 03:04:05", "chat_notice": "2"},
		{"id": "m-held", "form_id": "f-stays", "data": `{"message":"zz-casino"}`, "created_at": "2027-03-04 03:04:05", "is_held": "1", "spam_score": "9",
			"held_threshold": "5", "held_at": "2027-03-04 03:04:05", "notified": "0", "held_until": "2027-04-04 03:04:05", "unread_text": "1"},
		{"id": "m-waits", "form_id": "f-stays", "data": `{"message":"zz-table"}`, "created_at": "2027-03-10 03:04:05", "is_held": "2", "notified": "0",
			"waits_until": "2027-04-10 03:04:05"},
		// Owed both ways, tried once each, and with a sender when the copy was made.
		{"id": "m-owed", "form_id": "f-stays", "data": `{"message":"zz-desk"}`, "created_at": "2027-03-11 03:04:05", "notified": "0", "chat_notice": "1",
			"send_tries": "1", "sending_until": "2027-03-15 03:35:00", "chat_tries": "2", "chat_until": "2027-03-15 03:36:00"},
	}},
	{"tags", []record{
		{"submission_id": "m-in", "form_id": "f-stays", "key": "zz lead", "name": "zz Lead", "tagged_at": "2027-03-02 04:04:05"},
		{"submission_id": "m-in", "form_id": "f-stays", "key": "zz-other", "name": "zz-Other", "by_agent": "1", "tagged_at": "2027-03-02 04:04:06"},
		{"submission_id": "m-held", "form_id": "f-stays", "key": "zz lead", "name": "zz Lead", "tagged_at": "2027-03-04 04:04:05"},
	}},
	// Of one the key still works, and the freebie of the other was removed.
	{"gifts", []record{
		{"submission_id": "m-in", "form_id": "f-stays", "freebie_id": "g-file", "name": "zz-ann", "email": "zz-Ann+x@example.org", "person": "zz-ann@example.org", "key": "zz-key-1", "on_page": "1", "until": "2027-04-02 03:04:05"},
		{"submission_id": "m-back", "form_id": "f-back", "freebie_id": "g-gone", "email": "zz-ben@example.org", "person": "zz-ben@example.org", "key": "zz-key-2", "until": "2027-03-01 03:04:05"},
	}},
	// Of the emails: two to one message, since it was sent again, and one that works no more.
	{"gift_keys", []record{
		{"key": "zz-key-3", "submission_id": "m-in", "until": "2027-04-02 03:04:05"},
		{"key": "zz-key-4", "submission_id": "m-in", "until": "2027-04-09 03:04:05"},
		{"key": "zz-key-5", "submission_id": "m-back", "until": "2027-03-01 03:04:05"},
	}},
	// One of each state, and one that waits for what is held.
	{"runs", []record{
		{"id": "n-waits", "submission_id": "m-in", "step_id": "st-off", "kind": "webhook", "place": "9", "tries": "2",
			"not_before": "2027-03-15 04:00:00", "claimed_until": "2027-03-15 03:35:00", "said": "zz-not-taken"},
		{"id": "n-done", "submission_id": "m-back", "step_id": "st-one", "kind": "email", "place": "1", "state": "done", "tries": "1",
			"said": "zz-sent", "ended_at": "2027-03-03 03:05:05"},
		{"id": "n-failed", "submission_id": "m-in", "step_id": "st-two", "kind": "slack", "place": "2", "state": "failed", "why": "tries",
			"tries": "5", "said": "zz-refused", "ended_at": "2027-03-03 03:06:05", "for_tag": "1"},
		{"id": "n-held", "submission_id": "m-held", "step_id": "st-one", "kind": "email", "place": "1"},
		{"id": "n-gift", "submission_id": "m-in", "step_id": "freebie", "kind": "freebie", "place": "10", "tries": "1", "claimed_until": "2027-03-15 03:35:00"},
	}},
	{"runs_taken_off", []record{{"run_id": "n-done", "waitlist_id": "w-zz"}}},
	{"spam_signals", []record{{"id": "41", "submission_id": "m-held", "rule": "keyword", "field": "message", "match_text": "zz-casino", "weight": "9"}}},
	{"filter_rules", []record{{"id": "r1", "kind": "block", "type": "keyword", "value": "zz-casino", "note": "zz-note", "hits": "3", "created_at": "2027-01-06 03:04:05"}}},
	{"waitlists", []record{
		{"id": "w-stays", "name": "zz-list", "redirect": "https://zz.example/in", "confirm_subject": "zz-hello", "confirm_body": "zz-body", "created_at": "2027-01-07 03:04:05", "came_in": `{"in":2}`},
		{"id": "w-back", "name": "zz-list-back", "created_at": "2027-01-08 03:04:05"},
	}},
	{"waitlist_entries", []record{
		{"id": "s-in", "waitlist_id": "w-stays", "email": "zz-in@example.org", "data": `{"name":"zz-ann"}`, "ip": "203.0.113.8", "created_at": "2027-03-01 03:04:05"},
		{"id": "s-owed", "waitlist_id": "w-stays", "email": "zz-owed@example.org", "created_at": "2027-03-02 03:04:05", "confirm_owed": "1", "send_tries": "1",
			"sending_until": "2027-03-15 03:35:00"},
		{"id": "s-left", "waitlist_id": "w-stays", "email": "zz-left@example.org", "created_at": "2027-03-03 03:04:05", "left_at": "2027-03-05 03:04:05", "leave_key": "zz-key-of-who-left-000"},
		{"id": "s-waits", "waitlist_id": "w-back", "email": "zz-waits@example.org", "created_at": "2027-03-11 03:04:05", "waits_until": "2027-04-11 03:04:05"},
	}},
	// Of somebody else, who left and was removed.
	{"waitlist_left", []record{{"waitlist_id": "w-stays", "person": "zz-hash", "left_at": "2027-03-06 03:04:05"}}},
	{"broadcasts", []record{
		{"id": "b-going", "waitlist_id": "w-stays", "subject": "zz-news", "body": "zz-soon", "status": "sending", "created_at": "2027-03-14 03:04:05"},
		{"id": "b-done", "waitlist_id": "w-back", "subject": "zz-old", "body": "zz-old", "status": "done", "created_at": "2027-02-14 03:04:05"},
	}},
	{"deliveries", []record{
		{"id": "d-sent", "broadcast_id": "b-going", "email": "zz-in@example.org", "status": "sent", "updated_at": "2027-03-14 03:05:05"},
		{"id": "d-waits", "broadcast_id": "b-going", "email": "zz-owed@example.org", "status": "pending", "attempts": "1", "error": "zz-later", "updated_at": "2027-03-14 03:06:05", "waits_until": "2027-03-14 03:16:05"},
		{"id": "d-failed", "broadcast_id": "b-done", "email": "zz-in@example.org", "status": "failed", "attempts": "3", "error": "zz-refused", "updated_at": "2027-02-14 03:05:05"},
	}},
	{"tally", []record{{"month": "2027-02", "accepted": "12", "held": "4"}, {"month": "2027-03", "accepted": "3", "held": "1"}}},
}

// What a command says of it: the messages that are in or held, as everywhere.
const (
	boxForms    = 4
	boxMessages = 4
)

func (o *offices) fillsTheBox() {
	o.t.Helper()
	for _, of := range boxHas {
		o.puts(o.file(o.box), of.table, of.rows...)
	}
	o.adds(o.box, service.AForm, "f-stays", "f-back", "f-lost", "f-half")
	o.adds(o.box, service.AWaitlist, "w-stays", "w-back")
	o.saidYes(o.box, "eve@people.example", "shop@elsewhere.example") // neither is a member
	for month, t := range map[string]service.Tally{"2027-02": {Accepted: 12, Held: 4}, "2027-03": {Accepted: 3, Held: 1}} {
		o.must(o.CopyTally(o.box, month, t))
	}
}

// saidYes has addresses outside of an organization, which said yes to its messages long ago.
func (h *hosted) saidYes(organization string, emails ...string) {
	h.t.Helper()
	for _, email := range emails {
		h.does(h.main(), "INSERT INTO notice_addresses (organization_id, email, said_yes) VALUES ('"+organization+"', '"+email+"', '2020-01-01 00:00:00')")
	}
}

// monthsNow is the counts of Boxworks when it is put back.
var monthsNow = []record{{"month": "2027-02", "accepted": "12", "held": "4"}, {"month": "2027-03", "accepted": "8", "held": "2"}, {"month": "2027-04", "accepted": "0", "held": "0"}}

// goesOn is what happens at Boxworks after the copy. A form and a waitlist are deleted, and
// others made; the address of a waitlist and of another form is not known any more; a program ended between deleting
// f-half and noting it; and f-making is one that somebody makes right now.
func (o *offices) goesOn() {
	o.t.Helper()
	o.at(later)
	box := o.file(o.box)
	o.does(box, "DELETE FROM forms WHERE id IN ('f-back', 'f-lost', 'f-half')", "DELETE FROM waitlists WHERE id = 'w-back'",
		"DELETE FROM submissions WHERE id = 'm-in'", "UPDATE submissions SET is_held = 0, waits_until = '' WHERE id = 'm-waits'",
		"UPDATE submissions SET notified = 1, chat_notice = 2, sending_until = '', chat_until = ''",
		"UPDATE waitlist_entries SET confirm_owed = 0, sending_until = ''",
		"UPDATE deliveries SET status = 'sent', error = ''", "UPDATE broadcasts SET status = 'done'",
		"DELETE FROM freebies WHERE form_id = 'f-stays'",
		"DELETE FROM form_fields WHERE place = 2", "UPDATE form_fields SET name = 'zz-since', required = 0",
		"UPDATE forms SET name = 'zz-renamed', trap = 'zz_since', chosen_fields = 0, email_to = 'ada@people.example' WHERE id = 'f-stays'", "DELETE FROM filter_rules", "DELETE FROM tally")
	o.puts(box, "forms", record{"id": "f-new", "name": "zz-new", "email_to": "ada@people.example"})
	o.puts(box, "waitlists", record{"id": "w-new", "name": "zz-list-new"})
	o.puts(box, "submissions", record{"id": "m-new", "form_id": "f-new", "data": `{"message":"zz-since"}`, "created_at": "2027-03-19 03:04:05"})
	o.puts(box, "filter_rules", record{"id": "r2", "kind": "allow", "type": "email", "value": "zz-friend@example.org"})
	o.puts(box, "tally", monthsNow...)
	o.must(o.CopyTally(o.box, "2027-03", service.Tally{Accepted: 8, Held: 2}))
	o.adds(o.box, service.AForm, "f-new", "f-making")
	o.adds(o.box, service.AWaitlist, "w-new")
	o.must(o.AddressLost(o.box, "f-back", support.SurelyLost))
	_, err := o.DB().Exec("DELETE FROM addresses WHERE id IN ('f-lost', 'w-back')")
	o.must(err)
}

// addressesThen is every address of Boxworks after it was put back: whether it is gone.
const addressesThen = "f-back:0 f-half:0 f-lost:0 f-making:0 f-new:1 f-stays:0 w-back:0 w-new:1 w-stays:0"

// addresses fails too when one of a waitlist is noted as a form's, or the other way round: the
// round finds no such form then, and takes the address back.
func (o *offices) addresses() string {
	o.t.Helper()
	if wrong := o.says(o.main(), "SELECT id FROM addresses WHERE organization_id = ? AND (id LIKE 'w-%') <> (kind = 'waitlist')", o.box); wrong != "" {
		o.t.Errorf("ORG-AC31 what %s lead to is noted wrong", wrong)
	}
	return o.says(o.main(), "SELECT id || ':' || gone FROM addresses WHERE organization_id = ? ORDER BY id", o.box)
}

func (h *hosted) main() string { return h.dir + "/service.db" }

// comesBack is every column whose value is that of the copy. Every other one is in settled,
// or its table is ofNow. A new column that is in none fails TestEveryColumnOfACopyIsKnown:
// may something go out because of it, or does it name somebody? Then it is settled.
var comesBack = map[string]string{
	"forms":            "id name redirect webhook_url webhook_format created_at spam_threshold steps_made chosen_fields trap ready_title ready_button ready_thanks ready_colours had_messages made_by made_at",
	"form_fields":      "form_id place name kind required",
	"freebies":         "form_id id link name size file subject body since link_waits link_name link_by link_at",
	"freebie_files":    "freebie_id file piece bytes",
	"gifts":            "submission_id form_id freebie_id name email person key on_page until",                              // keys from before still work (ACT-AC39)
	"gift_keys":        "key submission_id until",                                                                           // as those do
	"steps":            "id form_id place kind is_on target fields only_tag on_for_tag waits added_by added_at added_token", // what waits still waits (TAG-AC3)
	"tags":             "submission_id form_id key name by_agent tagged_at",
	"settings":         "name value", // the switch of the name before visitors is as in the copy (ACT-R19)
	"connections":      "kind address api_key key_until since lost_at lost_why",
	"runs":             "id submission_id step_id kind place tries for_tag",
	"runs_taken_off":   "run_id waitlist_id",
	"submissions":      "id form_id data ip read created_at is_held spam_score held_threshold held_at waits_until held_until unread_text sent_key",
	"spam_signals":     "id submission_id rule field match_text weight",
	"filter_rules":     "id kind type value note hits created_at",
	"waitlists":        "id name redirect confirm_subject confirm_body created_at",
	"waitlist_entries": "id waitlist_id email data ip created_at waits_until left_at leave_key",
	"waitlist_left":    "waitlist_id person left_at", // of which there is one
	"broadcasts":       "id waitlist_id subject body created_at",
	"deliveries":       "id broadcast_id email attempts waits_until",
}

// ofNow is a table that a copy never changes: what was counted stays counted.
const ofNow = "tally"

func same(was, is string) bool { return was == is }

// ofARun is what a run that waited in the copy has of a column: what went out since is not
// known, so it waits no more. Every other run has it as it was.
func ofARun(column string, then func(was record, is string) bool) func(was record, is string) bool {
	return func(was record, is string) bool {
		if was["state"] != "waits" {
			return is == was[column]
		}
		return then(was, is)
	}
}

// settled is what each other column is allowed to be, where it was so in the copy.
var settled = map[string]map[string]func(was record, is string) bool{
	// Whoever is out of the organization is told nothing any more.
	// What came in before the copy is news to nobody.
	"forms": {
		"email_to": func(was record, is string) bool { return same(was["email_to"], is) },
		"came_in":  func(_ record, is string) bool { return is == "" },
	},
	"waitlists": {"came_in": func(_ record, is string) bool { return is == "" }},
	"submissions": {
		// What waits or is held is told of when somebody lets it in, as ever.
		"notified": func(was record, is string) bool {
			return was["is_held"] == "0" && is == "1" || was["is_held"] != "0" && is == was["notified"]
		},
		"chat_notice": func(was record, is string) bool {
			return is != "1" && (was["chat_notice"] == "1" || is == was["chat_notice"])
		},
		"send_tries":    func(_ record, is string) bool { return is == "0" },
		"sending_until": func(_ record, is string) bool { return is == "" },
		"chat_tries":    func(_ record, is string) bool { return is == "0" },
		"chat_until":    func(_ record, is string) bool { return is == "" },
	},
	"waitlist_entries": {
		"confirm_owed":  func(_ record, is string) bool { return is == "0" },
		"send_tries":    func(_ record, is string) bool { return is == "0" },
		"sending_until": func(_ record, is string) bool { return is == "" },
	},
	"runs": {
		// One of a held message is taken up when somebody says that it is no spam; every other
		// is tried only when somebody asks.
		"state": ofARun("state", func(was record, is string) bool {
			return is == map[bool]string{true: "left_out", false: "failed"}[was["submission_id"] == "m-held"]
		}),
		"why": ofARun("why", func(was record, is string) bool {
			return is == map[bool]string{true: "spam", false: "copy"}[was["submission_id"] == "m-held"]
		}),
		"not_before":    ofARun("not_before", func(_ record, is string) bool { return is == "" }),
		"claimed_until": ofARun("claimed_until", func(_ record, is string) bool { return is == "" }),
		"said":          ofARun("said", func(_ record, is string) bool { return is == "" }),
		"ended_at":      ofARun("ended_at", func(_ record, is string) bool { return is != "" }),
	},
	"broadcasts": {"status": func(_ record, is string) bool { return is == "done" }},
	"deliveries": {
		"status": func(was record, is string) bool {
			return is == was["status"] && is != "pending" || was["status"] == "pending" && is == "failed"
		},
		"error": func(was record, is string) bool {
			return was["status"] == "pending" && is == "Restored from a backup, so it may have been sent already." || is == was["error"]
		},
		"updated_at": func(was record, is string) bool { return was["status"] == "pending" || is == was["updated_at"] },
	},
}

// isBack says what of a file is not as in the copy, "" when all is, with these counts.
func isBack(was, is kept, months []record) string {
	var out strings.Builder
	for table, columns := range comesBack {
		names := strings.Fields(columns)
		find := func(k kept) map[string]record {
			by := map[string]record{}
			for _, r := range k[table] {
				by[cmp.Or(r["id"], r["submission_id"]+r["key"], r["freebie_id"]+r["form_id"]+", "+r["piece"]+r["place"])] = r
			}
			return by
		}
		had, has := find(was), find(is)
		for id := range has {
			if _, ok := had[id]; !ok {
				fmt.Fprintf(&out, "%s %s is there, and not of the copy\n", table, id)
			}
		}
		for id, r := range had {
			now, ok := has[id]
			if !ok {
				fmt.Fprintf(&out, "%s %s is not back\n", table, id)
				continue
			}
			for _, c := range names {
				if now[c] != r[c] {
					fmt.Fprintf(&out, "%s %s: %s is %q, and was %q\n", table, id, c, now[c], r[c])
				}
			}
			for c, may := range settled[table] {
				if !may(r, now[c]) {
					fmt.Fprintf(&out, "%s %s: %s may not be %q, where it was %q in the copy\n", table, id, c, now[c], r[c])
				}
			}
		}
	}
	return out.String() + differs(kept{ofNow: months}, is, ofNow)
}

// content is what somebody sees of an organization in its file: the tables of comesBack and
// the counts, without what a program may keep beside them.
func content(k kept) kept {
	out := kept{ofNow: k[ofNow]}
	for table := range comesBack {
		out[table] = k[table]
	}
	return out
}

// TestEveryColumnOfACopyIsKnown: each comes back or is settled, and none that nobody has
// thought of is copied, lost, or left owing somebody an email.
func TestEveryColumnOfACopyIsKnown(t *testing.T) { // ORG-AC31
	o := newOffices(t)
	has := o.kept(o.file(o.box))
	empty := o.says(o.file(o.box), tables)
	for _, table := range strings.Fields(empty) {
		if table == ofNow {
			continue
		}
		back := strings.Fields(comesBack[table])
		if back == nil {
			t.Errorf("ORG-AC31 the table %s is not known here: does it come back?", table)
			continue
		}
		for _, c := range strings.Fields(o.says(o.file(o.box), "SELECT name FROM pragma_table_info(?)", table)) {
			_, settles := settled[table][c]
			if slices.Contains(back, c) == settles {
				t.Errorf("ORG-AC31 the column %s.%s is not known here: does it come back, or is it settled?", table, c)
			}
			byItself := strings.Trim(o.says(o.file(o.box), "SELECT dflt_value FROM pragma_table_info(?) WHERE name = ?", table, c), "'")
			if !slices.ContainsFunc(has[table], func(r record) bool { return r[c] != byItself }) {
				t.Errorf("no row has a value of its own in %s.%s, so this tests nothing of it", table, c)
			}
		}
	}
}

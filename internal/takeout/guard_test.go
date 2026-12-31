package takeout_test

import (
	"cmp"
	"database/sql"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/savedform"
)

// What of an organization is in its file, and what is not. A new table or column has to be put
// into one of these lists before the tests pass again: is it something that somebody of the
// organization typed, was sent, or decided? Then it goes into the file.

// inTheFile says for a column of an organization's database where it stands: the sheet and the
// column there. stored is put into the column first, where it is not empty, and says is what the
// file then has.
var inTheFile = map[string]struct{ sheet, column, stored, says string }{
	"forms.id":             {"forms.csv", "id", "", "zz-form"},
	"forms.name":           {"forms.csv", "name", "zz name", "zz name"},
	"forms.email_to":       {"forms.csv", "notifies", "", "zz@notify.example"},
	"forms.redirect":       {"forms.csv", "redirect", "", "https://zz.example"},
	"forms.webhook_url":    {"forms.csv", "webhook", "", "set"}, // that there is one, and never which
	"forms.webhook_format": {"forms.csv", "webhook_format", "", "discord"},
	"forms.created_at":     {"forms.csv", "created_at", "2031-01-02 03:04:05", "2031-01-02T03:04:05Z"},
	"forms.spam_threshold": {"forms.csv", "spam_threshold", "8", "8"},

	"forms.chosen_fields": {"forms.csv", "accepts", "1", "chosen fields"},
	"forms.trap":          {"forms.csv", "trap", "zz_trap", "zz_trap"},
	"forms.ready_title":   {"forms.csv", "ready_title", "zz title", "zz title"},
	"forms.ready_button":  {"forms.csv", "ready_button", "zz button", "zz button"},
	"forms.ready_thanks":  {"forms.csv", "ready_thanks", "zz thanks", "zz thanks"},
	"forms.ready_colours": {"forms.csv", "ready_colours", "dark", "dark"},

	"form_fields.form_id":  {"fields.csv", "form_id", "", "zz-form"},
	"form_fields.place":    {"fields.csv", "place", "1", "1"},
	"form_fields.name":     {"fields.csv", "name", "zz asked", "zz asked"},
	"form_fields.kind":     {"fields.csv", "kind", "number", "number"},
	"form_fields.required": {"fields.csv", "required", "1", "true"},

	// Of the steps and what came of them it is the row of the chat, and for the fields that of Twenty (ofKind).
	"steps.form_id": {"steps.csv", "form_id", "", "zz-form"},
	"steps.place":   {"steps.csv", "place", "71", "71"},
	"steps.kind":    {"steps.csv", "kind", "", "discord"},
	"steps.is_on":   {"steps.csv", "on", "", "true"},     // one that is off is in TestTheFileHasWhatEachFormDoesAfterASubmit
	"steps.target":  {"steps.csv", "address", "", "set"}, // that there is one, and never which
	"steps.fields":  {"steps.csv", "fields", `{"rows":[{"from":"zz sum","to":"budget","type":"TEXT","label":"zz Budget"}]}`, "zz sum to zz Budget"},

	"steps.only_tag": {"steps.csv", "tag", "", "zz step tag"},
	"steps.waits":    {"steps.csv", "waits", "", "true"}, // one that doesn't is in TestTheFileHasTagsAndTheStepsForThem
	"steps.added_by": {"steps.csv", "added_by", "", "zz agent"},
	"steps.added_at": {"steps.csv", "added_at", "", "2031-01-13T03:04:05Z"},

	"tags.submission_id": {"tags.csv", "message_id", "", "zz-message"},
	"tags.form_id":       {"tags.csv", "form_id", "", "zz-form"},
	"tags.name":          {"tags.csv", "tag", "zz Tag", "zz Tag"},
	"tags.by_agent":      {"tags.csv", "by_agent", "1", "true"},
	"tags.tagged_at":     {"tags.csv", "at", "2031-01-14 03:04:05", "2031-01-14T03:04:05Z"},

	"runs.submission_id": {"happened.csv", "message_id", "", "zz-message"},
	"runs.place":         {"happened.csv", "place", "72", "72"},
	"runs.kind":          {"happened.csv", "kind", "", "discord"},
	"runs.state":         {"happened.csv", "state", "failed", "failed"},
	"runs.why":           {"happened.csv", "why", "refused", "refused"},
	"runs.said":          {"happened.csv", "said", "zz It answered 404", "zz It answered 404"},
	"runs.tries":         {"happened.csv", "tries", "4", "4"},
	"runs.ended_at":      {"happened.csv", "at", "2031-01-12 03:04:05", "2031-01-12T03:04:05Z"},

	"freebies.form_id": {"freebies.csv", "form_id", "", "zz-form"},
	"freebies.name":    {"freebies.csv", "name", "zz list.pdf", "zz list.pdf"},
	"freebies.size":    {"freebies.csv", "size", "", "6"},
	"freebies.link":    {"freebies.csv", "link", "", ""}, // a file has none (TestTheFileHasWhatEachFormGives)
	"freebies.subject": {"freebies.csv", "subject", "zz yours", "zz yours"},
	"freebies.body":    {"freebies.csv", "body", "zz here it is", "zz here it is"},
	"freebies.since":   {"freebies.csv", "since", "2031-01-02 03:04:06", "2031-01-02T03:04:06Z"},

	"freebies.link_waits": {"freebies.csv", "link_waits", "https://zz-waits.example/a", "https://zz-waits.example/a"},
	"freebies.link_name":  {"freebies.csv", "link_name", "zz name of it", "zz name of it"},
	"freebies.link_by":    {"freebies.csv", "link_by", "zz agent of ada", "zz agent of ada"},
	"freebies.link_at":    {"freebies.csv", "link_at", "2031-01-15 03:04:05", "2031-01-15T03:04:05Z"},

	"gifts.submission_id": {"gifts.csv", "message_id", "", "zz-message"},
	"gifts.form_id":       {"gifts.csv", "form_id", "", "zz-form"},
	"gifts.name":          {"gifts.csv", "name", "zz Ada", "zz Ada"},
	"gifts.email":         {"gifts.csv", "email", "zz@got.example", "zz@got.example"},
	"connections.kind":    {"connections.csv", "kind", "", "twenty"},
	"connections.address": {"connections.csv", "address", "https://zz-crm.example", "set"}, // that there is one, and never which
	"connections.api_key": {"connections.csv", "key", "zz-crm-key", "set"},
	"connections.since":   {"connections.csv", "connected_at", "2031-01-11 03:04:05", "2031-01-11T03:04:05Z"},

	"submissions.id":             {"messages", "id", "", "zz-message"},
	"submissions.form_id":        {"messages", "form", "", "zz name"},
	"submissions.data":           {"messages", "zz-field", `{"zz-field":"zz value"}`, "zz value"},
	"submissions.ip":             {"messages", "ip", "203.0.113.77", "203.0.113.77"},
	"submissions.read":           {"messages", "read", "1", "true"},
	"submissions.created_at":     {"messages", "submitted_at", "2031-01-03 03:04:05", "2031-01-03T03:04:05Z"},
	"submissions.spam_score":     {"messages", "score", "3", "3"},
	"submissions.held_threshold": {"held", "threshold", "11", "11"},
	"submissions.held_at":        {"held", "held_since", "2031-01-04 03:04:05", "2031-01-04T03:04:05Z"},

	"spam_signals.submission_id": {"held", "id", "", "zz-held"},
	"spam_signals.rule":          {"held", "reasons", "", ""}, // in the words of the page (TestTheFileHasEverythingOfAnOrganization)
	"spam_signals.field":         {"held", "reasons", "zz-why-field", "zz-why-field"},
	"spam_signals.match_text":    {"held", "reasons", "zz-why-match", "zz-why-match"},
	"spam_signals.weight":        {"held", "reasons", "17", "17"},

	"filter_rules.kind":       {"rules.csv", "kind", "", "block"},
	"filter_rules.type":       {"rules.csv", "type", "", "keyword"},
	"filter_rules.value":      {"rules.csv", "value", "zz-rule", "zz-rule"},
	"filter_rules.note":       {"rules.csv", "note", "zz-note", "zz-note"},
	"filter_rules.hits":       {"rules.csv", "hits", "23", "23"},
	"filter_rules.created_at": {"rules.csv", "created_at", "2031-01-05 03:04:05", "2031-01-05T03:04:05Z"},

	"waitlists.id":              {"waitlists.csv", "id", "", "zz-list"},
	"waitlists.name":            {"waitlists.csv", "name", "zz list name", "zz list name"},
	"waitlists.redirect":        {"waitlists.csv", "redirect", "https://zz-list.example", "https://zz-list.example"},
	"waitlists.confirm_subject": {"waitlists.csv", "confirm_subject", "zz subject", "zz subject"},
	"waitlists.confirm_body":    {"waitlists.csv", "confirm_body", "zz body", "zz body"},
	"waitlists.created_at":      {"waitlists.csv", "created_at", "2031-01-06 03:04:05", "2031-01-06T03:04:05Z"},

	"waitlist_entries.waitlist_id": {"people", "waitlist", "", "zz list name"},
	"waitlist_entries.email":       {"people", "email", "zz@person.example", "zz@person.example"},
	"waitlist_entries.data":        {"people", "zz-more", `{"zz-more":"zz other"}`, "zz other"},
	"waitlist_entries.ip":          {"people", "ip", "203.0.113.78", "203.0.113.78"},
	"waitlist_entries.created_at":  {"people", "joined_at", "2031-01-07 03:04:05", "2031-01-07T03:04:05Z"},
	"waitlist_entries.left_at":     {"people", "left_at", "2031-01-10 03:04:05", "2031-01-10T03:04:05Z"},

	"broadcasts.id":          {"sent.csv", "id", "", "zz-letter"},
	"broadcasts.waitlist_id": {"sent.csv", "waitlist", "", "zz list name"},
	"broadcasts.subject":     {"sent.csv", "subject", "zz news", "zz news"},
	"broadcasts.body":        {"sent.csv", "body", "zz words", "zz words"},
	"broadcasts.status":      {"sent.csv", "status", "done", "done"},
	"broadcasts.created_at":  {"sent.csv", "created_at", "2031-01-08 03:04:05", "2031-01-08T03:04:05Z"},

	"deliveries.broadcast_id": {"sent-to.csv", "sent_id", "", "zz-letter"},
	"deliveries.email":        {"sent-to.csv", "email", "zz@sent.example", "zz@sent.example"},
	"deliveries.status":       {"sent-to.csv", "status", "failed", "failed"},
	"deliveries.error":        {"sent-to.csv", "error", "zz refused", "zz refused"},
	"deliveries.attempts":     {"sent-to.csv", "attempts", "5", "5"},
	"deliveries.updated_at":   {"sent-to.csv", "updated_at", "2031-01-09 03:04:05", "2031-01-09T03:04:05Z"},
}

// ofKind is the kind of step whose row says where a column stands, where a sheet has one for each. For a column
// that is not here it is the chat.
var ofKind = map[string]store.StepKind{
	"steps.fields":   store.StepTwenty,
	"steps.only_tag": store.StepSlack, "steps.waits": store.StepSlack, "steps.added_by": store.StepSlack, "steps.added_at": store.StepSlack,
}

// notInTheFile are the other columns, and why each is left out.
const (
	onItsWay  = "how far the program is with a notice that is to be sent"
	forWaits  = "of what waits the file has the number alone"
	ofRemoved = "the owner removed them from the list, and what stays is a hash that names nobody"
	ofTheKey  = "how it stands with a key that the file does not have"
	itsStep   = "nobody ever sees it: the place and the kind say which step it is"
	ofThePage = "how the service shows itself to visitors, a switch on the organization's page"
	itsBytes  = "the file itself is in the folder freebies"
)

var notInTheFile = map[string]string{
	"steps.on_for_tag": "whether a step for a tag is on, which stands in the column on", "tags.key": "the name in small letters, to compare by",
	"forms.came_in": onItsWay, "waitlists.came_in": onItsWay,
	"connections.key_until": ofTheKey, "connections.lost_at": ofTheKey, "connections.lost_why": ofTheKey,
	"forms.steps_made":   "whether the program made steps of the settings",
	"forms.made_by":      "the token by which create_form knows its own form for a while",
	"forms.made_at":      "when, for that",
	"steps.added_token":  "the token by which an agent knows its own action",
	"forms.had_messages": "that a message of it was deleted once, which only keeps an agent from changing it",
	"steps.id":           itsStep, "runs.step_id": itsStep, "runs.id": "nobody ever sees it",
	"runs.not_before": onItsWay, "runs.claimed_until": onItsWay, "runs.for_tag": "whether a tag had it done, which says when it is tried again",
	"freebies.id": "nobody ever sees it", "freebies.file": itsBytes, "freebie_files.freebie_id": itsBytes, "freebie_files.file": itsBytes, "freebie_files.piece": itsBytes, "freebie_files.bytes": itsBytes,
	"gifts.key": "it opens the page with the freebie", "gifts.person": "the email address in one spelling, to compare by",
	"gift_keys.key": "it opens the page with the freebie", "gift_keys.submission_id": "whose key it is, and a key is in no file", "gift_keys.until": "until when that opens it",
	"gifts.until": "until when that opens it", "gifts.on_page": onItsWay, "gifts.freebie_id": "nobody ever sees it",
	"runs_taken_off.run_id": onItsWay, "runs_taken_off.waitlist_id": onItsWay, // that a step is not to put them back (T37)
	"submissions.is_held":     "which of the files a message stands in",
	"submissions.unread_text": "of a held one over the plan the file has the number alone",
	"submissions.waits_until": forWaits, "waitlist_entries.waits_until": forWaits,
	"submissions.held_until": "until when a held one is kept follows from the plan",
	"submissions.notified":   onItsWay, "submissions.chat_notice": onItsWay, "submissions.send_tries": onItsWay, "submissions.sending_until": onItsWay,
	"submissions.sent_key":   "whether a message is a second try, and it says nothing of who sent it",
	"submissions.chat_tries": onItsWay, "submissions.chat_until": onItsWay,
	"waitlist_entries.confirm_owed": onItsWay, "waitlist_entries.send_tries": onItsWay, "waitlist_entries.sending_until": onItsWay,
	"waitlist_entries.leave_key": "whoever has it takes that person off the list",
	"waitlist_left.waitlist_id":  ofRemoved, "waitlist_left.person": ofRemoved, "waitlist_left.left_at": ofRemoved,
	"deliveries.waits_until": "when a sender next tries an email, which it needs only while one waits", "waitlist_entries.id": "nobody ever sees it", "deliveries.id": "nobody ever sees it", "filter_rules.id": "nobody ever sees it", "spam_signals.id": "nobody ever sees it",
	"settings.name": ofThePage, "settings.value": ofThePage,
	"tally.month": "what the plan counted, on the plan's page", "tally.accepted": "as the month", "tally.held": "as the month",
}

// ofTheMain are the tables of the main database that say something of an organization: where it
// stands in the file, or why it doesn't.
var ofTheMain = map[string]string{
	"daily":                 "numbers of days, by which misuse of the service is looked for; they go after 62",
	"counted_organizations": "whether its first form and message were counted; both are in the file themselves",
	"paid_checks":           "what the service has to do: it compares each night what was paid",
	"organizations":         "in the file: about.txt", "members": "in the file: members.csv",
	"invites": "whoever is invited is no member yet, and a link of an invite lets somebody in", "leavers": "an address of who is no member any more",
	"former_emails": "an address that somebody has no more, which is theirs", "notice_addresses": "which address said yes; the address itself is in forms.csv",
	"addresses": "the ids of forms and waitlists, which are in their files", "exceptions": "of the plan", "subscription_extras": "of the plan", "usage": "of the plan",
	"subscriptions": "of the plan, and how Stripe knows it", "changes": "of the plan, while a change is unfinished", "stopped_extras": "of the plan", "watched_purchases": "of the plan, while it isn't known if a purchase went through", "checkouts": "what Stripe is asked with, while a payment page is open",
	"missing_payments": "what the service has to do", "payment_emails": "what the service has to do",
	"second_subscriptions": "a payment too many that is paid back, which Stripe has among its payments", "stripe_news": "what the service has to do",
	"emails_used": "of the plan", "limit_emails": "of the plan", "to_look_at": "what the service has to do", "mail_due": "what the service has to do", "steps_due": "what the service has to do",
	"api_tokens": "it lets an agent in", "oauth_auth_codes": "it lets an app in", "oauth_grants": "it lets an app in", "exports": "of these files themselves",
}

func names(t *testing.T, db *sql.DB, query string) (all []string) {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			t.Fatal(err)
		}
		all = append(all, one)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return all
}

// TestEveryTableIsInTheFileOrLeftOutForAReason: whoever adds one decides it here.
func TestEveryTableIsInTheFileOrLeftOutForAReason(t *testing.T) { // PAY-AC34, PAY-R20
	t.Parallel()
	o := newOffice(t)
	// The index of the search has the words of the messages once more.
	there := names(t, o.own.DB(), `SELECT m.name || '.' || c.name FROM sqlite_master m, pragma_table_info(m.name) c
		WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite!_%' ESCAPE '!' AND m.name <> 'submissions_fts' AND m.name NOT LIKE 'submissions!_fts!_%' ESCAPE '!'`)
	for _, column := range there {
		_, in := inTheFile[column]
		if why, out := notInTheFile[column]; in == out || out && why == "" {
			t.Errorf("PAY-AC34 is %s of an organization's database in its file? Put it into inTheFile, or into notInTheFile with the reason", column)
		}
	}
	for _, column := range slices.Concat(slices.Collect(maps.Keys(inTheFile)), slices.Collect(maps.Keys(notInTheFile))) {
		if !slices.Contains(there, column) {
			t.Errorf("%s is in a list, and there is no such column", column)
		}
	}
	main := names(t, o.DB(), `SELECT DISTINCT m.name FROM sqlite_master m, pragma_table_info(m.name) c WHERE m.type = 'table' AND (c.name LIKE 'organization%' OR m.name = 'organizations')`)
	for _, table := range main {
		if ofTheMain[table] == "" {
			t.Errorf("PAY-AC34 is %s of the main database in the file of its organization? Put it into ofTheMain, with where or why not", table)
		}
	}
	for table := range ofTheMain {
		if !slices.Contains(main, table) {
			t.Errorf("%s is in the list, and there is no such table of organizations", table)
		}
	}
	if len(there) < 60 || len(main) < 15 {
		t.Errorf("there are %d columns and %d tables, so this looks at too little", len(there), len(main))
	}
}

// TestEachColumnStandsWhereTheListSays.
func TestEachColumnStandsWhereTheListSays(t *testing.T) { // PAY-AC34
	t.Parallel()
	o := newOffice(t)
	o.form(o.own, "zz-form", "Contact")
	o.must(o.own.SaveFields("zz-form", fields.Rules{List: []fields.Field{{Name: "x", Kind: fields.Text}}}, store.UsualTrap))
	o.must(o.own.SaveBasics("zz-form", "Contact", "zz@notify.example"))
	o.must(savedform.After(o.own, store.Form{ID: "zz-form", Redirect: "https://zz.example", WebhookURL: "https://zz-left-out.example", WebhookFormat: "discord"}))
	_, err := o.own.AddStep(store.Step{FormID: "zz-form", Kind: store.StepTwenty, On: true, Fields: store.MapTo([]store.Mapped{{From: "x", To: store.ToNote}})})
	o.must(err)
	_, err = o.own.AddStep(store.Step{FormID: "zz-form", Kind: store.StepSlack, Target: "https://zz-left-out.example/slack", OnlyTag: "zz step tag", Waits: true, AddedBy: "zz agent", AddedAt: time.Date(2031, 1, 13, 3, 4, 5, 0, time.UTC)})
	o.must(err)
	o.must(o.own.SaveFreebie(store.Freebie{FormID: "zz-form", Name: "x.pdf", Since: noon}, strings.NewReader("a list")))
	o.accepts(o.own, "zz-form", "zz-message", time.Hour, map[string]string{"zz-field": "x"})
	_, err = o.own.Tag("zz-message", "zz tag", false, noon)
	o.must(err)
	o.holds(o.own, "zz-form", "zz-held", time.Hour, map[string]string{"zz-field": "x"}, store.NoLimit())
	_, err = o.own.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino", "")
	o.must(err)
	o.must(o.own.Connect(store.Connection{Kind: store.StepTwenty, Address: "https://zz-crm.example", Key: "zz-crm-key", Since: time.Now()}))
	o.must(o.own.CreateWaitlist(store.Waitlist{ID: "zz-list", Name: "Launch"}))
	o.joins(o.own, "zz-list", "zz-entry", "one@visitors.example", time.Hour, nil)
	_, err = o.own.BroadcastToWaitlist(store.Broadcast{ID: "zz-letter", WaitlistID: "zz-list", Subject: "x", Body: "x"}, nil)
	o.must(err)
	for name, one := range inTheFile {
		if one.stored != "" {
			table, column, _ := strings.Cut(name, ".")
			_, err := o.own.DB().Exec("UPDATE "+table+" SET "+column+" = ?", one.stored)
			o.must(err)
		}
	}
	f := o.takes()
	at := map[string]sheet{"messages": f.messages("zz-form"), "held": f.held("zz-form"), "people": f.people("zz-list")}
	for name, one := range inTheFile {
		s, found := at[one.sheet]
		if !found {
			s = f.sheet(one.sheet)
		}
		if one.sheet == "steps.csv" || one.sheet == "happened.csv" {
			s.rows = [][]string{s.row("kind", string(cmp.Or(ofKind[name], store.StepDiscord)))}
		}
		if len(s.rows) != 1 {
			t.Fatalf("PAY-AC34 %s has %d rows, want one", s.name, len(s.rows))
		}
		i := slices.Index(s.header, one.column)
		if i < 0 {
			t.Errorf("PAY-AC34 %s: %s has no column %q", name, s.name, one.column)
			continue
		}
		if got := s.rows[0][i]; got != one.says && !(one.column == "reasons" && strings.Contains(got, one.says)) {
			t.Errorf("PAY-AC34 %s: %s has %q as its %s, want %q", name, s.name, got, one.column, one.says)
		}
	}
	f.hasNone("PAY-AC34", "zz-left-out")
	f.hasNone("ACT-AC15", "zz-crm") // neither the address nor the key
}

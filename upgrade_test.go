package main

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
	"github.com/go-chi/chi/v5"
)

// Whoever runs 1.3.0 loses nothing by the upgrade. These tests start the new
// version on a database that 1.3.0 filled, and compare with what 1.3.0 itself
// answered on the same one: testdata/upgrade/make.go made both, and says how.
//
// upgraded does the upgrade once for all of them, with the built program. A test
// then has a copy of the result.

const (
	oldFolder  = "testdata/upgrade"
	oldAddress = "https://forms.example.com" // BASE_URL of the old install

	last  = "v1.3.0" // the last version before this one
	image = "v1.1.0" // the newest one published as an image, so what most owners have
)

// oldInstall is what the old install knows, and its data.
type oldInstall struct {
	support.MadeUp
	support.Record
	by time.Duration // how much later its dates are than in the files
}

// readOld reads what stands beside the database of a version.
func readOld(t *testing.T, version string) *oldInstall {
	t.Helper()
	old := &oldInstall{}
	for file, into := range map[string]any{"made-up.json": &old.MadeUp, version + ".json": &old.Record} {
		if err := support.Load(filepath.Join(oldFolder, file), into); err != nil {
			t.Fatal(err)
		}
	}
	if version == image {
		old.MadeUp = *old.Image
	}
	old.by = time.Since(old.MadeAt).Truncate(time.Second)
	return old
}

// copyTo puts a copy of a stored file at path, with its dates moved to today: a
// message held for 29 days then is held for 29 days now.
func (old *oldInstall) copyTo(t *testing.T, file, path string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(oldFolder, file))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	moveDates(t, path, old.by)
}

func moveDates(t *testing.T, path string, by time.Duration) {
	t.Helper()
	db := openOld(t, path)
	if err := support.MoveDates(db, by); err != nil {
		t.Fatal(err)
	}
	inOneFile(t, db)
}

// openOld opens a data file with none of the app's own changes.
func openOld(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := support.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// inOneFile closes a database so that nothing is left in a log beside it.
func inOneFile(t *testing.T, db *sql.DB) {
	t.Helper()
	var busy, inLog, moved int
	if err := db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &inLog, &moved); err != nil || busy != 0 {
		t.Fatalf("writing the log into the file: busy %d, %v", busy, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// value reads one value of a database, as text.
func value(t *testing.T, db *sql.DB, query string, args ...any) string {
	t.Helper()
	var out string
	if err := db.QueryRow(query, args...).Scan(&out); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return out
}

// asOwned is the program in the folder of an install of 1.3.0: its data file and
// its settings, all of them and unchanged. Only three belong to this computer:
// the port, the port of the mail server, and where /data is.
func asOwned(t *testing.T, box *postbox.Box) *program {
	t.Helper()
	p := newProgram(t, forAnyFolder(t))
	p.env = settingsOf(t, oldFolder+"/v1.3.0.env")
	p.last = []string{"SMTP_PORT=" + strconv.Itoa(box.Port)}
	for _, setting := range p.env { // the driver has its own for a server
		if strings.HasPrefix(setting, "BASE_URL=") || strings.HasPrefix(setting, "SECRET_KEY=") {
			p.last = append(p.last, setting)
		}
	}
	return p
}

// bodyOf reads what an answer says.
func bodyOf(t *testing.T, resp *http.Response) string {
	t.Helper()
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// startOld starts it and waits until it has done what a start does by itself:
// deleted what was held too long, and sent the email that was cut off.
func (p *program) startOld(t *testing.T, old *oldInstall) (addr string) {
	t.Helper()
	addr = strings.TrimPrefix(p.start(t), "http://")
	db := openRead(t, p.data(oldData))
	if err := support.Until("the oldest held message to be deleted and the email that was cut off to be sent", func() (bool, string, error) {
		var held, sending int
		err := db.QueryRow("SELECT (SELECT count(*) FROM submissions WHERE id = ?), (SELECT count(*) FROM broadcasts WHERE status = 'sending')", old.ID["held 31 days"]).Scan(&held, &sending)
		return held+sending == 0, fmt.Sprintf("%d to delete, %d to send", held, sending), err
	}); err != nil {
		p.stop()
		t.Fatalf("%v\nThe program said:\n%s", err, p.logged())
	}
	return addr
}

// browserAt is a browser that reaches an install at its own address, through the
// proxy in front of it.
func browserAt(t *testing.T, addr string) *session {
	t.Helper()
	b := newBrowser(t, oldAddress)
	b.client.Transport = support.Through(addr)
	return b
}

// upgrades has the one upgrade of each version that every test looks at.
var upgrades = map[string]*upgrade{last: {}, image: {}}

type upgrade struct {
	once          sync.Once
	done          bool
	before, after []byte // the data file, just before the first start and just after it
	old           *oldInstall
	mails         []postbox.Mail
	files         []string // what the data folder held afterwards
	said          string
}

// upgraded returns what the old install knew and a data file of the test's own,
// as the new version's first start left it. before is the file as it was.
func upgraded(t *testing.T) (old *oldInstall, before, after string) {
	t.Helper()
	return upgradedFrom(t, last)
}

// eachOld runs a test on the upgrade of each version.
func eachOld(t *testing.T, test func(t *testing.T, version string, old *oldInstall, before, after string)) {
	t.Helper()
	for version := range upgrades {
		t.Run("from "+version, func(t *testing.T) {
			t.Parallel()
			old, before, after := upgradedFrom(t, version)
			test(t, version, old, before, after)
		})
	}
}

func upgradedFrom(t *testing.T, version string) (old *oldInstall, before, after string) {
	t.Helper()
	u := upgrades[version]
	u.once.Do(func() {
		u.old = readOld(t, version)
		box := postbox.Open(t)
		p := asOwned(t, box)
		u.old.copyTo(t, version+".db", p.data(oldData))
		u.before = []byte(contentOf(t, p.data(oldData)))
		p.startOld(t, u.old)
		u.said = p.logged()
		inOneFile(t, openOld(t, p.data(oldData)))
		u.after, u.mails = []byte(contentOf(t, p.data(oldData))), box.Got()
		entries, err := os.ReadDir(p.data())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if name := e.Name(); !strings.HasSuffix(name, "-wal") && !strings.HasSuffix(name, "-shm") { // SQLite's, while it is open
				u.files = append(u.files, name)
			}
		}
		u.done = true
	})
	if !u.done {
		t.Fatal("the upgrade failed; the first test that needed it says why")
	}
	dir := t.TempDir()
	before, after = filepath.Join(dir, "before.db"), filepath.Join(dir, oldData)
	for path, content := range map[string][]byte{before: u.before, after: u.after} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return u.old, before, after
}

// serve is the new version's own routes on a data file, with the settings of the
// old install and nobody to send anything to.
func serve(t *testing.T, path string) (*chi.Mux, *store.Store) {
	t.Helper()
	return routerWith(t, serverDeps{cfg: config.Config{
		DBPath: path, BaseURL: oldAddress, SpamThreshold: 7, RateBurst: 4, RatePerMinute: 7,
		MCPEnabled: true, MCPOAuth: true, MCPIncludeIPs: true, MCPTokenTTLDays: 90}})
}

// as is a browser in which somebody of the old install is signed in.
func as(t *testing.T, r http.Handler, s *store.Store, name string) *visitor {
	t.Helper()
	person, err := s.GetUserByUsername(name)
	if err != nil {
		t.Fatal(err)
	}
	session, err := s.CreateSession(person, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	v := newVisitor(t, r)
	v.hold(auth.CookieName, session)
	return v
}

// through sends a request into the routes and returns the answer.
func through(r http.Handler) func(*http.Request) (*http.Response, error) {
	return func(req *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Result(), nil
	}
}

// ask has an agent use a tool, and fails unless it is answered.
func ask(t *testing.T, do func(*http.Request) (*http.Response, error), token, tool string, args map[string]any) map[string]any {
	t.Helper()
	status, answer, err := support.Ask(do, oldAddress, token, tool, args)
	if err != nil {
		t.Fatal(err)
	}
	if status != http.StatusOK || answer["refused"] != nil {
		t.Fatalf("%s %v: answered %d, refused: %v", tool, args, status, answer["refused"])
	}
	return answer
}

// moved is something the old version wrote, with its dates moved as the data's.
func (old *oldInstall) moved(t *testing.T, what map[string]any) map[string]any {
	t.Helper()
	text, err := json.Marshal(what)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(support.MoveText(string(text), old.by)), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// lost says where a new answer misses something the old one had, or has another
// value for it. A new answer may say more.
func lost(where string, was, now any) []string {
	var out []string
	switch was := was.(type) {
	case map[string]any:
		now, ok := now.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s is %v, was %v", where, now, was)}
		}
		for key, value := range was {
			if _, there := now[key]; !there {
				out = append(out, fmt.Sprintf("%s.%s is gone, was %v", where, key, value))
				continue
			}
			out = append(out, lost(where+"."+key, value, now[key])...)
		}
	case []any:
		now, ok := now.([]any)
		if !ok || len(now) != len(was) {
			return []string{fmt.Sprintf("%s has %d entries, had %d", where, len(now), len(was))}
		}
		for i := range was {
			out = append(out, lost(fmt.Sprintf("%s[%d]", where, i), was[i], now[i])...)
		}
	default:
		if !reflect.DeepEqual(was, now) {
			out = append(out, fmt.Sprintf("%s is %v, was %v", where, now, was))
		}
	}
	return out
}

// lostInSearch is lost for an answer of search_submissions. The old versions gave
// the best match first; now the newest is first, on purpose. That is all that may
// differ, so the order is checked for itself and the messages are compared by id.
func lostInSearch(where string, was, now any) []string {
	var out []string
	byID := func(answer any, ordered bool) any {
		all, _ := answer.(map[string]any)
		messages, ok := all["submissions"].([]any)
		if !ok {
			return answer // lost says what it is instead
		}
		text := func(m any, key string) string {
			fields, _ := m.(map[string]any)
			return fmt.Sprint(fields[key])
		}
		for i := 1; ordered && i < len(messages); i++ {
			before, err := time.Parse(time.RFC3339, text(messages[i-1], "created_at"))
			at, err2 := time.Parse(time.RFC3339, text(messages[i], "created_at"))
			if err != nil || err2 != nil || at.After(before) {
				out = append(out, fmt.Sprintf("%s is not newest first: number %d is of %v, the one before of %v", where, i, at, before))
				break
			}
		}
		all = maps.Clone(all)
		all["submissions"] = slices.SortedStableFunc(slices.Values(messages), func(a, b any) int { return strings.Compare(text(a, "id"), text(b, "id")) })
		return all
	}
	was, now = byID(was, false), byID(now, true)
	return append(out, lost(where+", by id", was, now)...)
}

// TestTheSearchComparisonSeesALoss gives lostInSearch the answers it must refuse.
func TestTheSearchComparisonSeesALoss(t *testing.T) { // GRD-AC3
	t.Parallel()
	message := func(id, day, text string) any {
		return map[string]any{"id": id, "created_at": "2026-11-" + day + "T10:00:00Z", "fields": map[string]any{"message": text}}
	}
	answer := func(messages ...any) any {
		return map[string]any{"count": float64(3), "status": "all", "submissions": messages}
	}
	a, b, c := message("a", "02", "best"), message("b", "03", "newest"), message("c", "01", "oldest")
	was := answer(a, b, c) // the best match first
	for _, tc := range []struct {
		name string
		now  any
		want string // a part of what it says; "" is nothing
	}{
		{"the same, newest first", answer(b, a, c), ""},
		{"best match first", was, "not newest first"},
		{"oldest first", answer(c, a, b), "not newest first"},
		{"one missing", answer(b, a), "has 2 entries, had 3"},
		{"one twice", answer(b, b, a, c), "has 4 entries, had 3"},
		{"one twice in place of another", answer(b, a, a), ".id is a, was b"},
		{"one changed", answer(b, message("a", "02", "other"), c), ".fields.message is other, was best"},
		{"another date, in order still", answer(b, message("a", "01", "best"), c), ".created_at is 2026-11-01"},
		{"another count", map[string]any{"count": float64(2), "status": "all", "submissions": []any{b, a, c}}, ".count is 2, was 3"},
		{"no messages at all", map[string]any{"count": float64(3), "status": "all"}, ".submissions is gone"},
	} {
		got := strings.Join(lostInSearch("the answer", was, tc.now), "; ")
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("GRD-AC3 %s: it says %q, want %q", tc.name, got, tc.want)
		}
	}
}

// lostInForms is lost for an answer of list_forms. The old versions gave the address of a
// webhook; now an agent is told only that there is one, on purpose (L1).
func lostInForms(where string, was, now any) []string {
	var out []string
	forms := func(answer any) []any {
		all, _ := answer.(map[string]any)
		list, _ := all["forms"].([]any)
		return list
	}
	for _, f := range forms(was) { // a copy of the test's own
		form := f.(map[string]any)
		form["webhook_set"] = form["webhook_url"] != nil
		delete(form, "webhook_url")
	}
	for i, f := range forms(now) {
		if form, ok := f.(map[string]any); !ok || form["webhook_url"] != nil {
			out = append(out, fmt.Sprintf("%s.forms[%d] has the address of its webhook: %v", where, i, f))
		}
	}
	return append(out, lost(where, was, now)...)
}

// answersAsBefore asks an install everything an agent asked the old version.
func (old *oldInstall) answersAsBefore(t *testing.T, do func(*http.Request) (*http.Response, error), token string) {
	t.Helper()
	if len(old.Told) < 5 {
		t.Fatalf("the old version was asked only %d questions", len(old.Told))
	}
	for _, q := range old.Told {
		where := fmt.Sprintf("%s %v", q.Tool, q.Args)
		compare := lost
		switch q.Tool {
		case "list_forms":
			compare = lostInForms
		case "search_submissions":
			compare = lostInSearch
			if n, limit := q.Answer["count"].(float64), q.Args["limit"].(float64); n >= limit {
				t.Fatalf("%s: the old version's answer was cut at %v, so which messages it left out is not known", where, limit)
			}
		}
		for _, problem := range compare("the answer", old.moved(t, q.Answer), ask(t, do, token, q.Tool, q.Args)) {
			t.Errorf("GRD-AC3 %s: %s", where, problem)
		}
	}
}

func TestAnUpgradeAsksForNothing(t *testing.T) {
	t.Parallel()
	upgraded(t)
	theUpgrade := upgrades[last]
	if got := theUpgrade.files; !slices.Equal(got, []string{oldData}) {
		t.Errorf("GRD-R3 the data folder holds %q, want the old data file and nothing else", got)
	}
	for _, word := range []string{"panic", "error", "Error", "failed", "can never match"} {
		if strings.Contains(theUpgrade.said, word) {
			t.Errorf("GRD-R3 the first start says %q:\n%s", word, theUpgrade.said)
		}
	}
	if !strings.Contains(theUpgrade.said, "purged 1 submission") {
		t.Errorf("GRD-AC3 the first start does not say that it deleted the one message held for 31 days:\n%s", theUpgrade.said)
	}
}

// TestOneRunOnTheOldData is GRD-D3: the program with the settings of 1.3.0, and
// what an owner, a visitor, an agent and an app do on the first day.
func TestOneRunOnTheOldData(t *testing.T) {
	t.Parallel()
	old, box := readOld(t, "v1.3.0"), postbox.Open(t)
	p := asOwned(t, box)
	old.copyTo(t, "v1.3.0.db", p.data(oldData))
	addr := p.startOld(t, old)
	agent := browserAt(t, addr).client.Do

	for name, password := range old.Password {
		browserAt(t, addr).signedInAs(t, name, password)
	}
	wrong, err := browserAt(t, addr).client.PostForm(oldAddress+"/admin/login", url.Values{"username": {"jonas"}, "password": {"before the change"}})
	if err != nil {
		t.Fatal(err)
	}
	wrong.Body.Close()
	if to := wrong.Header.Get("Location"); !strings.HasPrefix(to, "/admin/login") {
		t.Errorf("GRD-R3 the password jonas had before he changed it leads to %q", to)
	}

	post := support.Post{To: "/f/" + old.ID["first form"], IP: "192.0.2.200", ContentType: "application/x-www-form-urlencoded",
		Body: url.Values{"email": {"new@example.com"}, "message": {"The first one after the upgrade"}}.Encode()}
	req, err := post.Request(oldAddress)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := agent(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusFound || to != post.To+"/thanks" {
		t.Errorf("GRD-AC4 a post was answered %s to %q, want 302 to the form's own page", resp.Status, to)
	}

	got := ask(t, agent, old.Token["reads"], "list_submissions", map[string]any{"form_id": old.ID["first form"], "status": "all"})
	var texts []string
	for _, s := range got["submissions"].([]any) {
		texts = append(texts, s.(map[string]any)["fields"].(map[string]any)["message"].(string))
	}
	slices.Sort(texts)
	const early = "Written before there was a spam score, no. "
	if want := []string{"The first one after the upgrade", early + "0", early + "1", early + "2"}; !slices.Equal(texts, want) {
		t.Errorf("GRD-AC5 the old token reads %q, want %q", texts, want)
	}

	status, keys := renew(t, agent, old.App["helper"].ClientID, old.App["helper"].Refresh)
	if status != http.StatusOK {
		t.Fatalf("GRD-AC6 the app's renewal was answered %d", status)
	}
	ask(t, agent, keys.Access, "list_forms", nil)

	// The mail settings still count: the form's owner hears of the message.
	var told []postbox.Mail
	if err := support.Until("an email about the new message", func() (bool, string, error) {
		told = slices.DeleteFunc(box.Got(), func(m postbox.Mail) bool { return !strings.Contains(m.Open(t).Text, "The first one after the upgrade") })
		return len(told) > 0, fmt.Sprintf("%d emails, none about it", len(box.Got())), nil
	}); err != nil {
		t.Fatalf("GRD-R3 %v", err)
	}
	login := base64.StdEncoding.EncodeToString([]byte("\x00post@example.com\x00test-data-not-a-password"))
	if told[0].To[0] != "first@example.com" || told[0].Login != login {
		t.Errorf("GRD-R3 the email went to %q, signed in with %q; want first@example.com, with the user and password of the settings", told[0].To, told[0].Login)
	}
	p.holds(t, oldData)
}

// signedInAs signs a browser in and fails unless it then sees the forms.
func (s *session) signedInAs(t *testing.T, name, password string) {
	t.Helper()
	s.post(t, "/admin/login", "/admin/forms", url.Values{"username": {name}, "password": {password}})
	if _, words := readHTML(s.page(t, "/admin/forms")); !strings.Contains(words, "From the first version") {
		t.Errorf("GRD-R3 %s signs in and does not see the forms: %.200q", name, words)
	}
}

// TestAnEmailCutOffIsFinishedOnce: the old version was killed when a part of a
// waitlist had its email.
func TestAnEmailCutOffIsFinishedOnce(t *testing.T) { // GRD-R3
	t.Parallel()
	old, _, after := upgraded(t)
	if len(old.Mail["sent"]) < 2 || len(old.Mail["pending"]) < 2 {
		t.Fatalf("the old install left %v: nothing was cut off", old.Mail)
	}
	var to []string
	names := map[string]string{"ana": "Ana", "ben": "Bén O'Brien", "cleo": "Cleo 🎈", "dora": "<b>Dora</b>", "emil": "Emil"}
	for _, m := range upgrades[last].mails {
		to = append(to, m.To...)
		e := m.Open(t)
		if e.Subject != "Doors open on Friday" {
			t.Errorf("an email nobody asked for went to %s:\n%s", m.To, m.Raw)
		}
		// GRD-AC36: the rest get it in the new look, each with their own name, and one
		// without a name has no blank for it (T10-S5).
		who, _, _ := strings.Cut(m.To[0], "@")
		e.Says(t, `Früher Zugang – "Launch" & more 🎈`, "Doors open on Friday", strings.TrimSpace("Dear "+names[who])+",", "we open on Friday.")
	}
	if want := slices.Clone(old.Mail["pending"]); !slices.Equal(slices.Sorted(slices.Values(to)), slices.Sorted(slices.Values(want))) {
		t.Errorf("the email went to %q, want each of %q once, and none of %q again", to, want, old.Mail["sent"])
	}

	var rows [][]string
	if err := support.Each(openRead(t, after), "SELECT email, status, attempts, error FROM deliveries ORDER BY broadcast_id = '"+old.ID["email cut off"]+"', rowid", func(row []string) error {
		rows = append(rows, row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(rows, old.Deliveries) {
		t.Errorf("who got what is\n%q\nwant what 1.3.0 had after it had gone on:\n%q", rows, old.Deliveries)
	}
}

// TestASecondStartChangesNothing: nothing is done twice. And a held message is
// counted from the day it was held, not from the upgrade.
func TestASecondStartChangesNothing(t *testing.T) { // GRD-R3, GRD-AC3
	t.Parallel()
	old, _, after := upgraded(t)
	box := postbox.Open(t)
	p := asOwned(t, box)
	content := contentOf(t, after)
	if err := os.WriteFile(p.data(oldData), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	was := allRows(t, p.data(oldData))
	addr := p.startOld(t, old)
	ended := p.printedAfter(t, addr, "starting server on")
	inOneFile(t, openOld(t, p.data(oldData)))
	for table, rows := range allRows(t, p.data(oldData)) {
		if !slices.Equal(rows, was[table]) {
			t.Errorf("GRD-R3 a second start changed %s, %d rows before and %d after", table, len(was[table]), len(rows))
		}
	}
	if strings.Contains(ended, "purged") {
		t.Errorf("GRD-AC3 a second start deleted held messages:\n%s", ended)
	}

	// A day and an hour later the message held for 29 days is held for 30.
	moveDates(t, p.data(oldData), -25*time.Hour)
	p.start(t)
	db := openRead(t, p.data(oldData))
	if err := support.Until("the message held for 30 days to be deleted", func() (bool, string, error) {
		n := value(t, db, "SELECT count(*) FROM submissions WHERE id = ?", old.ID["held 29 days"])
		return n == "0", n + " left", nil
	}); err != nil {
		t.Errorf("GRD-AC3 its count began again: %v", err)
	}
	if got, want := value(t, db, "SELECT count(*) FROM submissions"), fmt.Sprint(len(was["submissions"])-1); got != want {
		t.Errorf("GRD-AC3 %s messages are left, want %s: only the one held for 30 days goes", got, want)
	}
	if got := box.Got(); len(got) != 0 {
		t.Errorf("GRD-R3 two more starts sent %d emails again, the first to %s", len(got), got[0].To)
	}
}

// printedAfter ends a server that has answered, and returns what it said, which
// must hold what it says when it is ready.
func (p *program) printedAfter(t *testing.T, addr, ready string) string {
	t.Helper()
	said := p.logged()
	if !strings.Contains(said, ready) {
		t.Fatalf("the server at %s never said %q:\n%s", addr, ready, said)
	}
	return said
}

// TestThePublishedImagesDataOpens starts the program on the data of the image and
// uses what its owner has from then: passwords and tokens.
func TestThePublishedImagesDataOpens(t *testing.T) { // GRD-R3, GRD-AC5, GRD-R4
	t.Parallel()
	old, box := readOld(t, image), postbox.Open(t)
	p := asOwned(t, box)
	old.copyTo(t, image+".db", p.data(oldData))
	addr := strings.TrimPrefix(p.start(t), "http://")
	browserAt(t, addr).post(t, "/admin/login", "/admin/forms", url.Values{"username": {"mia"}, "password": {old.Password["mia"]}})
	owner := browserAt(t, addr)
	owner.post(t, "/admin/login", "/admin/forms", url.Values{"username": {"admin"}, "password": {old.Password["admin"]}})

	do, agent, limited := owner.client.Do, old.Token["agent"], old.Token["contact alone"]
	old.answersAsBefore(t, do, agent)
	if got := old.reach(t, do, limited); !slices.Equal(got, []string{"contact"}) {
		t.Errorf("GRD-AC5 a token for one form reaches %q", got)
	}
	messages := slices.Sorted(maps.Keys(messagesOf(t, do, agent, old.ID["contact"])))
	if len(messages) < 2 {
		t.Fatalf("GRD-AC5 the token that may do everything sees the messages %q", messages)
	}
	message := map[string]any{"submission_id": messages[0]}
	refusesTool(t, do, limited, "mark_read", message)
	refusesTool(t, do, limited, "delete_submission", message)
	ask(t, do, agent, "mark_read", map[string]any{"submission_id": messages[0], "read": true})
	ask(t, do, agent, "delete_submission", message)
	if messagesOf(t, do, agent, old.ID["contact"])[messages[0]] {
		t.Error("GRD-AC5 a token that may delete was told so, and the message is there")
	}

	id := value(t, openRead(t, p.data(oldData)), "SELECT id FROM api_tokens WHERE name = 'agent'")
	page := owner.page(t, "/admin/tokens")
	_, words := readHTML(page)
	for _, want := range []string{"agent", "contact alone", "Contact 1.1.0"} {
		if !strings.Contains(words, want) {
			t.Errorf("GRD-R4 /admin/tokens does not show %q: %.1500s", want, words)
		}
	}
	revoke := "/admin/tokens/" + id + "/delete"
	if !strings.Contains(page, `action="`+revoke+`"`) {
		t.Errorf("GRD-R4 /admin/tokens has no button for %s", revoke)
	}
	resp, err := owner.client.PostForm(oldAddress+revoke, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if to := resp.Header.Get("Location"); resp.StatusCode != http.StatusSeeOther || to != "/admin/tokens" {
		t.Errorf("GRD-R4 revoking is answered %s to %q", resp.Status, to)
	}
	if works(t, do, agent) {
		t.Error("GRD-R4 a token of 1.1.0 works after it was revoked")
	}
	if !works(t, do, limited) {
		t.Error("GRD-R4 the other token stopped working too")
	}
}

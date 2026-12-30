package main

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An install of a version before that is updated, all of it at once (T46; ACT-AC50, ACT-R4). That each of its
// settings counts as before is tested one by one in upgrade_*_test.go.

// aFormBefore is what a version before 1.4 kept of a form, and what of it are steps now.
type aFormBefore struct {
	id, name, email, chat, hook, page string
}

func formsBefore(t *testing.T, db *sql.DB) (all []aFormBefore) {
	t.Helper()
	if err := support.Each(db, "SELECT id, name, email_to, CASE WHEN webhook_url = '' THEN '' WHEN webhook_format IN ('slack', 'discord') THEN webhook_format ELSE 'webhook' END, webhook_url, redirect FROM forms ORDER BY id", func(row []string) error {
		all = append(all, aFormBefore{row[0], row[1], row[2], row[3], row[4], row[5]})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("the old install has no form, so this tests nothing")
	}
	return all
}

func (f aFormBefore) steps() (all []string) {
	for _, one := range [][2]string{{"email", f.email}, {f.chat, f.hook}, {"page", f.page}} {
		if one[1] != "" {
			all = append(all, "1 "+one[0]+" "+one[1])
		}
	}
	return all
}

// areStepsOnce fails unless each form of before has its settings as steps, each once and switched on.
func areStepsOnce(t *testing.T, when string, forms []aFormBefore, db *sql.DB) {
	t.Helper()
	n := 0
	for _, form := range forms {
		var got []string
		if err := support.Each(db, "SELECT is_on || ' ' || kind || ' ' || target FROM steps WHERE form_id = '"+form.id+"' ORDER BY place", func(row []string) error {
			got = append(got, row[0])
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if n += len(got); !slices.Equal(got, form.steps()) {
			t.Errorf("ACT-AC50 %s the form %q has the steps %q, want %q", when, form.name, got, form.steps())
		}
	}
	if all := value(t, db, "SELECT count(*) FROM steps"); all != fmt.Sprint(n) {
		t.Errorf("ACT-AC50 %s there are %s steps, want the %d of the old forms", when, all, n)
	}
}

// TestAnUpdatedInstallTellsAndAnswersAsBefore: one message to each form and one name on each waitlist, with a
// mail server and a chat that are there. Nobody touched a setting, and no visitor reads our name.
func TestAnUpdatedInstallTellsAndAnswersAsBefore(t *testing.T) { // ACT-AC50, ACT-R4, ACT-AC41
	t.Parallel()
	eachOld(t, func(t *testing.T, _ string, _ *oldInstall, before, after string) {
		o, work := newBeyond(t), new(underway.Work)
		o.Net.Name("hooks.example.com", "93.184.215.30")
		chat := func(w http.ResponseWriter, r *http.Request) {
			way := map[string]string{"/discord": "discord", "/json": "webhook"}[r.URL.Path]
			o.takes(cmp.Or(way, "slack"))(w, r)
		}
		o.Net.ServeWith(certOfTwenty, "93.184.215.30:443", chat)
		o.Net.Serve("93.184.215.30:80", chat)
		m := &mail.Mailer{Host: o.box.Host, Port: o.box.Port, From: "forms@example.com", BaseURL: oldAddress}
		r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: after, BaseURL: oldAddress, SpamThreshold: 1000, RateBurst: 1000, RatePerMinute: 1000},
			mailer: m, sendMailer: m, work: work, guard: o.Guard(), webhook: webhook.NewGuardedSender(o.Guard())})
		forms := formsBefore(t, openRead(t, before))
		namesNobody := func(what, text string) {
			t.Helper()
			if strings.Contains(strings.ToLower(text), "formward") {
				t.Errorf("ACT-AC41 %s has our name: %.600q", what, text)
			}
		}
		told, chatted := 0, 0
		for n, form := range forms {
			who := fmt.Sprintf("visitor%d@example.net", n)
			v := newVisitor(t, from{fmt.Sprintf("2001:db8:47::%x", n+1), r})
			a := must(t, v.sends("/f/"+form.id, chrome, urlencoded, typedBy("Elif Demir", who).Encode()), http.StatusFound)
			if form.page != "" && a.to != form.page {
				t.Errorf("ACT-AC50 whoever fills in %q lands on %q, want %q as before", form.name, a.to, form.page)
			}
			if form.page == "" {
				namesNobody("the page after "+form.name, must(t, v.get(a.to), http.StatusOK).body)
			}
			endsAll(t, work)
			var emails, chats []string
			for _, m := range o.box.Got() {
				if e := m.Open(t); strings.Contains(e.Text, who) {
					emails = append(emails, strings.Join(m.To, ", "))
					e.Says(t, "the price list, please")
				}
			}
			got := o.reached(who)
			for _, way := range []string{"slack", "discord", "webhook"} {
				for range got[way] {
					chats = append(chats, way)
				}
				if text := strings.Join(got[way], ""); text != "" && !strings.Contains(text, "the price list, please") {
					t.Errorf("ACT-AC50 the chat of %q is told %q, which has nothing of the message", form.name, text)
				}
			}
			want := []string{form.email}
			if form.email == "" {
				want = nil
			}
			told += len(want)
			if !slices.Equal(emails, want) {
				t.Errorf("ACT-AC50 a message to %q is told to %q by email, want %q as before", form.name, emails, want)
			}
			if want := form.chat; strings.Join(chats, ", ") != want {
				t.Errorf("ACT-AC50 a message to %q is told to %q, want %q as before", form.name, chats, want)
			}
			chatted += len(chats)
		}
		if told == 0 || chatted == 0 {
			t.Errorf("%d emails and %d notices, so this tests little", told, chatted)
		}

		lists, err := s.ListWaitlists()
		if err != nil || len(lists) == 0 {
			t.Fatalf("the old install has %d waitlists: %v", len(lists), err)
		}
		for n, list := range lists {
			who := fmt.Sprintf("joins%d@example.net", n)
			v := newVisitor(t, from{fmt.Sprintf("2001:db8:48::%x", n+1), r})
			a := must(t, v.sends("/w/"+list.ID, chrome, urlencoded, url.Values{"name": {"Elif"}, "email": {who}}.Encode()), http.StatusFound)
			if strings.HasPrefix(a.to, "/") {
				namesNobody("the page after "+list.Name, must(t, v.get(a.to), http.StatusOK).body)
			}
			endsAll(t, work)
			want := 0
			if list.ConfirmSubject != "" {
				want = 1
			}
			for _, e := range gotBy(t, o.box, "ACT-AC50", who, want) {
				namesNobody("the confirmation of "+list.Name, allOf(e))
			}
		}
	})
}

// TestAnUpdateThatIsKilledIsDoneOnce: the program itself is ended by force while it makes the settings of one
// form after another into steps, and is started again.
func TestAnUpdateThatIsKilledIsDoneOnce(t *testing.T) { // ACT-AC50, ACT-AC8, design §2
	t.Parallel()
	for _, version := range []string{last, image} {
		old := readOld(t, version)
		path := filepath.Join(t.TempDir(), oldData)
		old.copyTo(t, version+".db", path)
		forms := formsBefore(t, openRead(t, path))
		for n, form := range forms {
			t.Run(fmt.Sprintf("%s, at form %d", version, n+1), func(t *testing.T) {
				t.Parallel()
				p := asOwned(t, postbox.Open(t))
				old.copyTo(t, version+".db", p.data(oldData))
				// Whoever changes this form is at it until the program is ended.
				p.on(t, "CREATE TRIGGER zz BEFORE UPDATE ON forms WHEN NEW.id = '"+form.id+"' BEGIN SELECT count(*) FROM (WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i) SELECT n FROM i); END")
				p.runs(t)
				if err := support.Until("the update to be under way", func() (bool, string, error) {
					is, says := p.isMakingSteps(t)
					return is, says, nil
				}); err != nil {
					t.Fatalf("%v\n%s", err, p.logged())
				}
				p.stop()
				p.on(t, "DROP TRIGGER zz")
				p.startOld(t, old)
				areStepsOnce(t, "after it was killed", forms, openRead(t, p.data(oldData)))
				p.stop()
				p.startOld(t, old)
				areStepsOnce(t, "after one more start", forms, openRead(t, p.data(oldData)))
			})
		}
	}
}

// isMakingSteps says whether the program has made the column for it and holds the file since.
func (p *program) isMakingSteps(t *testing.T) (bool, string) {
	t.Helper()
	db, err := sql.Open("sqlite", sqlfile.Address(p.data(oldData), "mode=rw&_pragma=busy_timeout(250)"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var there int
	if err := db.QueryRow("SELECT count(*) FROM pragma_table_info('forms') WHERE name = 'steps_made'").Scan(&there); err != nil || there == 0 {
		return false, fmt.Sprintf("no column for it yet (%v)", err)
	}
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
		return strings.Contains(err.Error(), "locked"), err.Error()
	}
	_, err = conn.ExecContext(context.Background(), "ROLLBACK")
	return false, fmt.Sprintf("nobody holds the file (%v)", err)
}

// on does this to the old data file, while no program has it open.
func (p *program) on(t *testing.T, statement string) {
	t.Helper()
	db := openOld(t, p.data(oldData))
	defer db.Close()
	if _, err := db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

// TestAnOldBackupPutBackHasEachSettingOnce: what the new install had by then is gone with its steps, and what
// comes is looked at once more by the next start.
func TestAnOldBackupPutBackHasEachSettingOnce(t *testing.T) { // ACT-AC50, ACT-AC8, design §2
	t.Parallel()
	for _, file := range []string{"v1.3.0-backup-page.db", "v1.3.0-backup-command.db"} {
		t.Run(file, func(t *testing.T) {
			t.Parallel()
			backup, own := filepath.Join(t.TempDir(), "backup.db"), filepath.Join(t.TempDir(), "own.db")
			readOld(t, "v1.3.0").copyTo(t, file, backup)
			forms := formsBefore(t, openRead(t, backup))
			content, err := os.ReadFile(backup)
			if err != nil {
				t.Fatal(err)
			}
			r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: own}})
			aForm(t, s, "zz-new", "A new one")
			ofSteps(t, s, "zz-new", "email "+theOwner, "slack https://hooks.example.com/zz")
			owner := admin(t, r)
			_, body := inParts(chosen("file", "backup.db", string(content)))
			if a := owner.saves(putBackAt, inPartsType, strings.NewReader(body)); a.status != http.StatusFound || !strings.HasPrefix(a.to, "/admin/login") {
				t.Fatalf("ACT-AC50 a backup of 1.3.0 is answered %d to %q", a.status, a.to)
			}
			areStepsOnce(t, "put back,", forms, s.DB())
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			_, again := routerWith(t, serverDeps{cfg: config.Config{DBPath: own}})
			areStepsOnce(t, "put back and started again,", forms, again.DB())
		})
	}
}

package main

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// restoreThatCannotBeUndone uploads a backup. When its file has the data's name and is
// opened, that fails, and where its journal would be is a folder with something in it,
// which nobody can remove, not even root. then is called once at that step.
func (v *visitor) restoreThatCannotBeUndone(path string, content []byte, then func()) {
	v.t.Helper()
	once := sync.OnceFunc(then)
	watched.Store(path, &queries{fail: func(int) bool {
		if _, err := os.Lstat(path + ".rollback"); err != nil {
			return false
		}
		if err := os.MkdirAll(filepath.Join(path+"-journal", "full"), 0o700); err != nil {
			v.t.Error(err)
		}
		once()
		return true
	}})
	defer watched.Delete(path)
	if a := v.restore(content); a.status != http.StatusFound || a.to != "/admin/backups" {
		v.t.Fatalf("the restore was answered %d, to %q", a.status, a.to)
	}
	if _, err := os.Lstat(path + ".rollback"); err != nil {
		v.t.Fatalf("the restore was undone, so this tests nothing: %v", err)
	}
}

// TestAfterARestoreThatCouldNotBeUndoneAWriteSaysToRestart is F3: the restored file
// could not be opened and the one from before could not come back, so nothing is
// written until the service is started again. To wait, which is what a write says
// while a restore is running, helps nobody then.
func TestAfterARestoreThatCouldNotBeUndoneAWriteSaysToRestart(t *testing.T) {
	t.Parallel()
	const toDo = "restart the service"
	folder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "own.db")
	r, s := routerWith(t, serverDeps{cfg: config.Config{DBPath: path, MCPEnabled: true, MCPTokenTTLDays: 90}})
	content := backupOf(t, s)
	all := posts(t, s)
	person, err := s.GetUserByUsername("admin")
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := s.CreateAPIToken(person.ID, "laptop", []string{"read", "write"}, nil, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	command, err := store.Open(path) // it has the data open since before
	if err != nil {
		t.Fatal(err)
	}
	defer command.Close()
	v := admin(t, r)
	if a := v.post("/admin/forms/new", url.Values{"name": {"Before the restore"}}); a.status != http.StatusFound || !strings.HasSuffix(a.to, "/edit") {
		t.Fatalf("an owner can't write to begin with: %d, to %q", a.status, a.to)
	}

	v.restoreThatCannotBeUndone(path, content, func() {})

	says := func(who, text string) {
		t.Helper()
		if !strings.Contains(strings.ToLower(text), toDo) {
			t.Errorf("F3 %s is refused, and nothing says to %s: %.500q", who, toDo, text)
		}
	}
	a := v.post("/admin/forms/new", url.Values{"name": {"After the restore"}})
	if a.status == http.StatusFound { // what the owner then sees
		a = v.get(a.to)
	}
	says("an owner's write", a.body)

	var said bytes.Buffer
	do := func(req *http.Request) (*http.Response, error) {
		resp, err := through(r)(req)
		if err == nil {
			resp.Body = io.NopCloser(io.TeeReader(resp.Body, &said))
			_, err = io.ReadAll(resp.Body)
			resp.Body = io.NopCloser(bytes.NewReader(said.Bytes()))
		}
		return resp, err
	}
	if _, _, err := support.Ask(do, site, token, "mark_all_read", map[string]any{"form_id": "f"}); err != nil {
		t.Logf("the agent's answer: %v", err)
	}
	says("an agent's write", said.String())

	err = command.CreateForm(store.Form{ID: "late", Name: "late"})
	if err == nil {
		t.Error("F3 a command wrote into the file that was set aside, and was told that this is done")
	} else {
		says("a command's write", err.Error())
	}
	if a := all[0].send(newVisitor(t, r), 1); saysStored(a) {
		t.Errorf("F3 a visitor's message is answered %d, and is nowhere", a.status)
	}
}

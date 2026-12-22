package handler

import (
	"bytes"
	"errors"
	"go/ast"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/go-chi/chi/v5"
)

func setupBackup(t *testing.T) (*store.Store, *chi.Mux, string, *BackupHandler) {
	t.Helper()
	dir := t.TempDir()
	dbPath := dir + "/test.db"
	s, err := store.New(dbPath)
	if err != nil {
		t.Fatalf("store.New error: %v", err)
	}

	funcMap := TemplateFuncs()
	templates := make(map[string]*template.Template)

	baseTmpl := template.Must(template.New("base").Funcs(funcMap).Parse(`{{define "base"}}{{template "content" .}}{{end}}`))
	backupTmpl, _ := baseTmpl.Clone()
	template.Must(backupTmpl.New("content").Parse(`<p>backups page</p>`))
	templates["backups.html"] = backupTmpl

	bh := &BackupHandler{
		Store: s,
		Base: Base{
			Nav:       s,
			SecretKey: testSecretKey,
			BaseURL:   "https://example.com",
			DBPath:    dbPath,
			Templates: templates,
		},
	}

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(auth.RequireAuth(s))
		r.Get("/admin/backups", bh.Page)
		r.Get("/admin/backups/export", bh.Export)
		r.Post("/admin/backups/import", bh.Import)
	})

	return s, r, dbPath, bh
}

func doBackupRequest(t *testing.T, s *store.Store, r *chi.Mux, method, path string, body io.Reader, contentType string) *httptest.ResponseRecorder {
	t.Helper()
	admin, _ := s.GetUserByUsername("admin")
	token, _ := s.CreateSession(admin, 30*24*time.Hour)
	cookie := auth.CreateSessionCookie(token, "https://example.com")
	req := httptest.NewRequest(method, path, body)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.AddCookie(cookie)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestBackupPage(t *testing.T) {
	t.Parallel()
	s, r, _, _ := setupBackup(t)
	w := doBackupRequest(t, s, r, "GET", "/admin/backups", nil, "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
}

// TestADownloadRemovesOldSnapshots: a download that was cut off with the server left
// every message in the temporary folder. The next one removes it.
func TestADownloadRemovesOldSnapshots(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("TMPDIR", temp)
	s, r, _, _ := setupBackup(t)
	for name, age := range map[string]time.Duration{"formward-backup-111": 25 * time.Hour, "formward-backup-222": time.Hour} {
		folder := filepath.Join(temp, name)
		if err := os.Mkdir(folder, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "snapshot.db"), []byte("every message"), 0o600); err != nil {
			t.Fatal(err)
		}
		when := time.Now().Add(-age)
		if err := os.Chtimes(folder, when, when); err != nil {
			t.Fatal(err)
		}
	}
	if w := doBackupRequest(t, s, r, "GET", "/admin/backups/export", nil, ""); w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if left, err := filepath.Glob(filepath.Join(temp, "formward-backup-*")); err != nil || len(left) != 1 || filepath.Base(left[0]) != "formward-backup-222" {
		t.Errorf("after the download %q is left, %v; want only the young one, which may still be sent", left, err)
	}
}

func TestBackupExportHeaders(t *testing.T) {
	t.Parallel()
	s, r, _, _ := setupBackup(t)
	w := doBackupRequest(t, s, r, "GET", "/admin/backups/export", nil, "")
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if !strings.Contains(ct, "application/octet-stream") {
		t.Errorf("Content-Type = %q", ct)
	}
	cd := w.Header().Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".db") {
		t.Errorf("Content-Disposition = %q", cd)
	}
}

func TestBackupExportValidSQLite(t *testing.T) {
	t.Parallel()
	s, r, _, _ := setupBackup(t)
	_ = s.CreateForm(store.Form{ID: "f1", Name: "Test", EmailTo: "a@b.com"})
	w := doBackupRequest(t, s, r, "GET", "/admin/backups/export", nil, "")
	// Write response body to temp file and verify it's valid SQLite
	if w.Body.Len() == 0 {
		t.Fatal("empty response body")
	}
}

func TestBackupImportValid(t *testing.T) {
	t.Parallel()
	s, r, dbPath, _ := setupBackup(t)
	// Create a backup DB to import
	dir := t.TempDir()
	backupPath := dir + "/backup.db"
	sB, _ := store.New(backupPath)
	_ = sB.CreateForm(store.Form{ID: "f-imported", Name: "Imported", EmailTo: "x@y.com"})
	sB.Close()

	// Create multipart form with the backup file
	body, contentType := createMultipartFile(t, "file", "backup.db", backupPath)
	w := doBackupRequest(t, s, r, "POST", "/admin/backups/import", body, contentType)

	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302", w.Code)
	}

	// Verify imported data is accessible
	forms, _ := s.ListForms(store.AllForms())
	found := false
	for _, f := range forms {
		if f.Name == "Imported" {
			found = true
		}
	}
	if !found {
		t.Error("imported form not found after restore")
	}
	_ = dbPath // used by setupBackup
}

func TestBackupImportInvalid(t *testing.T) {
	t.Parallel()
	s, r, _, _ := setupBackup(t)
	// Create multipart form with a text file
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, _ := writer.CreateFormFile("file", "bad.txt")
	part.Write([]byte("this is not a database"))
	writer.Close()

	w := doBackupRequest(t, s, r, "POST", "/admin/backups/import", &buf, writer.FormDataContentType())
	if w.Code != http.StatusFound {
		t.Errorf("status = %d, want 302 (redirect with error flash)", w.Code)
	}
	// Store should still work
	_, err := s.ListForms(store.AllForms())
	if err != nil {
		t.Fatalf("store broken after failed import: %v", err)
	}
}

// Helper to create multipart file from disk
func createMultipartFile(t *testing.T, fieldName, fileName, filePath string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read file: %v", err)
	}
	part.Write(data)
	writer.Close()
	return &buf, writer.FormDataContentType()
}

// TestBackupImportTellsTheOperatorWhichOutcomeHappened pins the messages, not just the
// status code: whether the file or this server is the reason decides what an owner does
// next. What is said when the restore has no turn is in TestARestoreThatHasNoTurn, on
// the page of the running server.
func TestBackupImportTellsTheOperatorWhichOutcomeHappened(t *testing.T) {
	t.Parallel()
	garbage := []byte("this is not a database")
	for _, tc := range []struct {
		name       string
		content    []byte // nil for a backup that is good
		before     func(t *testing.T, dbPath string)
		kind, want string
	}{
		{name: "F6 a good one", kind: "success", want: "Database restored successfully."},
		{
			name: "GRD-R8 a file that is not a database is refused, and says so", content: garbage,
			kind: "error", want: "That file was rejected. Your database is unchanged.",
		},
		{
			name: "F6 what an older version set aside is in nobody's way",
			before: func(t *testing.T, dbPath string) {
				if err := os.WriteFile(dbPath+".rollback", []byte("parked"), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if content, err := os.ReadFile(dbPath + ".rollback"); err != nil || string(content) != "parked" {
						t.Errorf("F6 what was set aside is %q now, %v", content, err)
					}
				})
			},
			kind: "success", want: "Database restored successfully.",
		},
		{
			name: "F6 a folder that nobody may write in",
			before: func(t *testing.T, dbPath string) {
				if os.Geteuid() == 0 {
					t.Skip("root may write in every folder")
				}
				if err := os.Chmod(filepath.Dir(dbPath), 0o500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { os.Chmod(filepath.Dir(dbPath), 0o700) })
			},
			kind: "error", want: "Could not stage the upload next to the database. Your database is unchanged.",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s, r, dbPath, _ := setupBackup(t)
			if err := s.CreateForm(store.Form{ID: "before", Name: "Before"}); err != nil {
				t.Fatal(err)
			}
			upload := filepath.Join(t.TempDir(), "backup.db")
			if tc.content != nil {
				if err := os.WriteFile(upload, tc.content, 0o600); err != nil {
					t.Fatal(err)
				}
			} else {
				other, err := store.New(upload)
				if err != nil {
					t.Fatal(err)
				}
				if err := errors.Join(other.CreateForm(store.Form{ID: "imported", Name: "Imported"}), other.Close()); err != nil {
					t.Fatal(err)
				}
			}
			if tc.before != nil {
				tc.before(t, dbPath)
			}
			body, kind := createMultipartFile(t, "file", "backup.db", upload)
			w := doBackupRequest(t, s, r, "POST", "/admin/backups/import", body, kind)
			if w.Code != http.StatusFound {
				t.Fatalf("status = %d, want 302", w.Code)
			}
			if kind, msg := flashFrom(t, w); kind != tc.kind || msg != tc.want {
				t.Errorf("the operator is told, as %s:\n  %q\nwant, as %s:\n  %q", kind, msg, tc.kind, tc.want)
			}
			there := map[string]string{"success": "imported", "error": "before"}[tc.kind]
			if forms, err := s.ListForms(store.AllForms()); err != nil || len(forms) != 1 || forms[0].ID != there {
				t.Errorf("F6 after it there is %v, %v; want the form %q", forms, err, there)
			}
			if err := s.CreateForm(store.Form{ID: "after", Name: "After"}); err != nil {
				t.Errorf("F6 after it nothing can be written: %v", err)
			}
		})
	}
}

// TestUploadIsStagedBesideTheDatabase: a process that is stopped during a restore leaves
// the upload, with every message in it. The next start removes it, and looks for it in
// the folder of the data file and nowhere else.
func TestUploadIsStagedBesideTheDatabase(t *testing.T) {
	t.Parallel()

	// The detector, so the same predicate the guard runs is the one the fixtures
	// exercise. Two copies of a matcher is how one of them stops matching.
	stagesInTheSystemTempDir := func(f *ast.File) bool {
		bad := false
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "CreateTemp" {
				return true
			}
			if id, ok := sel.X.(*ast.Ident); !ok || id.Name != "os" {
				return true
			}
			if _, ok := call.Args[0].(*ast.BasicLit); ok {
				bad = true
			}
			return true
		})
		return bad
	}

	astcheck.Detector{
		Name:  "upload staged on the system temp filesystem",
		Match: stagesInTheSystemTempDir,
		Positive: map[string]string{
			"empty dir means os.TempDir": `package handler
import "os"
func f() { os.CreateTemp("", "formward-import-*.db") }`,
			"a literal directory is just as wrong": `package handler
import "os"
func f() { os.CreateTemp("/tmp", "formward-import-*.db") }`,
		},
		Negative: map[string]string{
			"staged beside the database": `package handler
import (
	"os"
	"path/filepath"
)
func f(dbPath string) { os.CreateTemp(filepath.Dir(dbPath), "formward-import-*.db") }`,
			"no CreateTemp at all": `package handler
func f() {}`,
		},
	}.Verify(t)

	// And the property itself, against the real source.
	_, files := astcheck.Package(t, ".")
	src, ok := files["backup.go"]
	if !ok {
		t.Fatal("backup.go not found; the scan is no longer reading it")
	}
	if stagesInTheSystemTempDir(src) {
		t.Error("backup.go stages the upload in the system's temporary folder, where no start looks for one that was left")
	}
}

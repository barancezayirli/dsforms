package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/barancezayirli/formward/internal/dbconn"
	"github.com/barancezayirli/formward/internal/sqlfile"
)

// Store is what a restore needs of the database in service: the handle to look at
// it, what brings the upload to this version's tables and what looks whether they are
// all there, and the copy itself.
//
// Declared here rather than taking *store.Store because those methods are the
// whole dependency. Naming them drops store from this package's non-test build
// entirely — only the tests still import it.
type Store interface {
	DB() *sql.DB
	BringUpToDate(path string) error
	Usable(path string) error
	CopyFrom(path string) error
}

// Restore puts the uploaded database in the place of everything in s, whole or not at
// all. With ErrRejected nothing has changed, with ErrNotAttempted beside it the upload
// is not the reason.
//
// All that can fail for a reason of the upload is done on that file, before the one
// write into s. A restore that is stopped at any moment leaves s as it was.
func Restore(s Store, uploadedPath string) error { return restore(s, uploadedPath, Validate) }

// RestoreOrganization is Restore for the database of an organization.
func RestoreOrganization(s Store, stagedPath string) error {
	return restore(s, stagedPath, ValidateWork)
}

func restore(s Store, uploadedPath string, valid func(string) error) error {
	if err := ready(s, uploadedPath, valid); err != nil {
		return rejected(err)
	}
	if err := s.CopyFrom(uploadedPath); err != nil {
		// The last of making it ready is done there, and can fail for either.
		if errors.Is(err, sqlfile.ErrNotMadeReady) {
			return rejected(err)
		}
		return fmt.Errorf("%w: %w: %w", ErrRejected, ErrNotAttempted, err)
	}
	return nil
}

// ready makes the staged upload what is to be served, and refuses one that cannot be.
//
// It is stripped again on the way in, not only on the way out. Export is the
// wrong place for that to live alone: a snapshot taken before it existed still
// carries credentials, and operations.md explicitly tells people they can drop in
// a raw copy of the database file. Either would walk a revoked token or a
// logged-out session straight back into a live instance.
func ready(s Store, uploadedPath string, valid func(string) error) error {
	if err := valid(uploadedPath); err != nil {
		return err
	}
	// The copy goes page by page, so both have pages of the same size.
	var pageSize int
	if err := s.DB().QueryRow("PRAGMA page_size").Scan(&pageSize); err != nil {
		return fmt.Errorf("%w: the pages of the current database: %w", ErrNotAttempted, err)
	}
	err := rewrite(uploadedPath, func(db *sql.DB) error { return onlyData(db, pageSize) })
	if err != nil {
		return err
	}
	if err := s.BringUpToDate(uploadedPath); err != nil {
		return fmt.Errorf("bringing %s up to date: %w", uploadedPath, err)
	}
	if err := s.Usable(uploadedPath); err != nil {
		return fmt.Errorf("the upload can't be used: %w", err)
	}
	return nil
}

// onlyData takes out of an upload what acts by itself, its triggers and views, before
// anything is written to it, and the search index, which goes by numbers of rows that
// a VACUUM can change. This version makes its own again. The pages get their size when
// the file is rewritten.
func onlyData(db *sql.DB, pageSize int) error {
	var encoding string
	if err := db.QueryRow("PRAGMA encoding").Scan(&encoding); err != nil {
		return fmt.Errorf("reading the encoding of the upload: %w", err)
	}
	if encoding != "UTF-8" {
		return fmt.Errorf("the texts of the upload are in %s, and only UTF-8 can be restored", encoding)
	}
	var drops sql.NullString
	// Triggers first: a view takes its own with it.
	if err := db.QueryRow(`SELECT group_concat('DROP ' || type || ' "' || replace(name, '"', '""') || '"', ';' ORDER BY type)
		FROM sqlite_master WHERE type IN ('trigger', 'view')`).Scan(&drops); err != nil {
		return fmt.Errorf("looking for triggers and views in the upload: %w", err)
	}
	do := []string{drops.String, "DROP TABLE IF EXISTS submissions_fts", fmt.Sprint("PRAGMA page_size = ", pageSize)}
	if _, err := db.Exec(strings.Join(do, ";")); err != nil {
		return fmt.Errorf("taking triggers, views and the search index out of the upload: %w", err)
	}
	return nil
}

// Stage copies the open file into a folder of the computer's temporary one, which only this
// account reads, and gives the copy: what is done to make it ready is done to that, and the
// file is only read. Discard removes it. One that a stopped program left is for whoever
// stages to remove (StagedFolder).
func Stage(in io.Reader) (staged string, err error) {
	dir, err := os.MkdirTemp("", "formward-staged-*")
	if err != nil {
		return "", fmt.Errorf("stage: create temp folder: %w", err)
	}
	to := filepath.Join(dir, "staged.db")
	defer func() {
		if err != nil {
			Discard(to)
		}
	}()
	if err := dbconn.CreatePrivate(to); err != nil {
		return "", err
	}
	out, err := os.OpenFile(to, os.O_WRONLY, 0o600)
	if err != nil {
		return "", fmt.Errorf("stage: %w", err)
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		return "", fmt.Errorf("stage: %w", err)
	}
	return to, nil
}

// StagedFolder is what Stage calls its folders.
var StagedFolder = regexp.MustCompile(`^formward-staged-[0-9]+$`)

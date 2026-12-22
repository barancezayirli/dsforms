package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/store"
)

// Backup runs the backup command.
func Backup(args []string) {
	if len(args) == 0 || args[0] != "create" {
		fmt.Fprintln(os.Stderr, "Usage: formward backup create")
		os.Exit(1)
	}

	backupDir := os.Getenv("BACKUP_LOCAL_DIR")
	if backupDir == "" {
		fmt.Fprintln(os.Stderr, "Error: BACKUP_LOCAL_DIR is not set")
		os.Exit(1)
	}

	dbPath := os.Getenv("DB_PATH")
	if dbPath == "" {
		dbPath = "/data/dsforms.db"
	}

	s, err := store.New(dbPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error opening database: %v\n", err)
		os.Exit(1)
	}
	defer s.Close()

	exportPath, err := backup.Export(s.DB())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error creating backup: %v\n", err)
		os.Exit(1)
	}

	// Move to backup dir with timestamp filename
	timestamp := time.Now().Format("2006-01-02-150405")
	destPath := filepath.Join(backupDir, fmt.Sprintf("dsforms-backup-%s.db", timestamp))

	// Ensure backup dir exists
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		os.Remove(exportPath)
		fmt.Fprintf(os.Stderr, "Error creating backup directory: %v\n", err)
		os.Exit(1)
	}

	if err := os.Rename(exportPath, destPath); err != nil {
		// If rename fails (cross-device), try copy
		data, readErr := os.ReadFile(exportPath)
		if readErr != nil {
			fmt.Fprintf(os.Stderr, "Error reading backup: %v\n", readErr)
			os.Exit(1)
		}
		if writeErr := os.WriteFile(destPath, data, 0644); writeErr != nil {
			fmt.Fprintf(os.Stderr, "Error writing backup to %s: %v\nTemp file preserved at: %s\n", destPath, writeErr, exportPath)
			os.Exit(1)
		}
		os.Remove(exportPath) // Only delete after successful write
	}

	fmt.Printf("Backup created: %s\n", destPath)
}

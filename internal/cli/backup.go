package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
)

// rename is a variable only for the tests, which make it refuse to cross from one
// folder to another, as it does when they are on two filesystems.
var rename = os.Rename

func (c command) backup(args []string) int {
	if len(args) == 0 || args[0] != "create" {
		return c.fail("Usage: formward backup create")
	}

	backupDir := os.Getenv("BACKUP_LOCAL_DIR")
	if backupDir == "" {
		return c.fail("Error: BACKUP_LOCAL_DIR is not set")
	}

	s, ok := c.open()
	if !ok {
		return 1
	}
	defer s.Close()

	exportPath, err := backup.Export(s.DB())
	if err != nil {
		return c.fail("Error creating backup: %v", err)
	}

	// Move to backup dir with timestamp filename
	timestamp := time.Now().Format("2006-01-02-150405")
	destPath := filepath.Join(backupDir, fmt.Sprintf("dsforms-backup-%s.db", timestamp))

	// Ensure backup dir exists
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		os.Remove(exportPath)
		return c.fail("Error creating backup directory: %v", err)
	}

	if err := rename(exportPath, destPath); err != nil {
		// If rename fails (cross-device), try copy
		data, readErr := os.ReadFile(exportPath)
		if readErr != nil {
			return c.fail("Error reading backup: %v", readErr)
		}
		if writeErr := os.WriteFile(destPath, data, 0644); writeErr != nil {
			return c.fail("Error writing backup to %s: %v\nTemp file preserved at: %s", destPath, writeErr, exportPath)
		}
		os.Remove(exportPath) // Only delete after successful write
	}

	fmt.Fprintf(c.out, "Backup created: %s\n", destPath)
	return 0
}

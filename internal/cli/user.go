package cli

import (
	"fmt"
	"os"

	"github.com/barancezayirli/formward/internal/store"
)

// User runs the user command.
func User(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: formward user <list|add|set-password|delete> [args...]")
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

	switch args[0] {
	case "list":
		users, err := s.ListUsers()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("%-20s %s\n", "USERNAME", "CREATED")
		for _, u := range users {
			fmt.Printf("%-20s %s\n", u.Username, u.CreatedAt.Format("2006-01-02 15:04:05"))
		}

	case "add":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: formward user add <username> <password>")
			os.Exit(1)
		}
		if err := s.CreateUser(args[1], args[2]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("User %q created.\n", args[1])

	case "set-password":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: formward user set-password <username> <password>")
			os.Exit(1)
		}
		u, err := s.GetUserByUsername(args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if err := s.UpdatePassword(u.ID, args[2]); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("Password updated for user %q.\n", args[1])

	case "delete":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: formward user delete <username>")
			os.Exit(1)
		}
		u, err := s.GetUserByUsername(args[1])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if err := s.DeleteUser(u.ID); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("User %q deleted.\n", args[1])

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: user %s\n", args[0])
		os.Exit(1)
	}
}

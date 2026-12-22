package cli

import (
	"fmt"
)

func (c command) user(args []string) int {
	if len(args) == 0 {
		return c.fail("Usage: formward user <list|add|set-password|delete> [args...]")
	}

	s, ok := c.open()
	if !ok {
		return 1
	}
	defer s.Close()

	switch args[0] {
	case "list":
		users, err := s.ListUsers()
		if err != nil {
			return c.fail("Error: %v", err)
		}
		fmt.Fprintf(c.out, "%-20s %s\n", "USERNAME", "CREATED")
		for _, u := range users {
			fmt.Fprintf(c.out, "%-20s %s\n", u.Username, u.CreatedAt.Format("2006-01-02 15:04:05"))
		}

	case "add":
		if len(args) < 3 {
			return c.fail("Usage: formward user add <username> <password>")
		}
		if err := s.CreateUser(args[1], args[2]); err != nil {
			return c.fail("Error: %v", err)
		}
		fmt.Fprintf(c.out, "User %q created.\n", args[1])

	case "set-password":
		if len(args) < 3 {
			return c.fail("Usage: formward user set-password <username> <password>")
		}
		u, err := s.GetUserByUsername(args[1])
		if err != nil {
			return c.fail("Error: %v", err)
		}
		if err := s.UpdatePassword(u.ID, args[2]); err != nil {
			return c.fail("Error: %v", err)
		}
		fmt.Fprintf(c.out, "Password updated for user %q.\n", args[1])

	case "delete":
		if len(args) < 2 {
			return c.fail("Usage: formward user delete <username>")
		}
		u, err := s.GetUserByUsername(args[1])
		if err != nil {
			return c.fail("Error: %v", err)
		}
		if err := s.DeleteUser(u.ID); err != nil {
			return c.fail("Error: %v", err)
		}
		fmt.Fprintf(c.out, "User %q deleted.\n", args[1])

	default:
		return c.fail("Unknown command: user %s", args[0])
	}
	return 0
}

package cli

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/mcpserver"
	"github.com/barancezayirli/formward/internal/store"
)

// Token manages the API tokens MCP clients present.
//
// It exists alongside the admin page because this is the safer way to mint one:
// the value is printed to a terminal the operator already trusts, rather than
// crossing a network and landing in a browser. On a fresh install it is also the
// only way, since the endpoint may be wanted before anyone has signed in.
//
// It opens the database directly rather than going through config.Load, matching
// the user and backup commands — a CLI that refused to run without SECRET_KEY
// set would be useless in exactly the recovery situations it is for.
func Token(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: formward token <list|create|revoke> [args...]")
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
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "Usage: formward token list <username>")
			os.Exit(1)
		}
		u := mustUser(s, args[1])
		tokens, err := s.ListAPITokens(u.ID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if len(tokens) == 0 {
			fmt.Printf("No API tokens for %q.\n", args[1])
			return
		}
		fmt.Printf("%-38s %-20s %-18s %-22s %s\n", "ID", "NAME", "SCOPES", "REACH", "LAST USED")
		for _, t := range tokens {
			lastUsed := "never"
			if !t.LastUsedAt.IsZero() {
				lastUsed = t.LastUsedAt.Format("2006-01-02 15:04")
			}
			fmt.Printf("%-38s %-20s %-18s %-22s %s\n",
				t.ID, t.Name, strings.Join(t.Scopes, ","), t.Scope(), lastUsed)
		}

	case "create":
		if len(args) < 4 {
			fmt.Fprintf(os.Stderr, "Usage: formward token create <username> <name> <scopes> [days] [form-ids]\n"+
				"  scopes is a comma-separated list: %s\n"+
				"  days is optional; omit it, or pass 0, for a token that never expires\n"+
				"  form-ids is a comma-separated list of form ids; omit it to reach every form.\n"+
				"    It comes after days because both are positional, so pass 0 for days if you\n"+
				"    want a token that never expires but does name its forms.\n",
				mcpserver.Scopes(mcpserver.AllScopes))
			os.Exit(1)
		}
		u := mustUser(s, args[1])

		// The expiry is an argument rather than MCP_TOKEN_TTL_DAYS, because that
		// is read by the *server* from the environment and honouring it here
		// would mean loading config — which demands SECRET_KEY and makes this
		// command useless on a fresh install, the one moment it matters most.
		var days string
		if len(args) > 4 {
			days = args[4]
		}
		expiry, err := parseTokenExpiry(days)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		// ValidateScopes, not ParseScopes: a typo here is a person's mistake to
		// report, not a value to silently drop. Creating a token with fewer
		// powers than asked for is a refusal discovered much later.
		scopes, err := mcpserver.ValidateScopes(strings.Split(args[3], ","))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		// Checked against the forms that exist, for the reason ValidateScopes is
		// used above: a mistyped id would otherwise mint a token that silently
		// reaches nothing, which reads as a broken endpoint rather than a typo.
		var formIDs []string
		if len(args) > 5 {
			formIDs, err = validateFormIDs(s, args[5])
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		}

		raw, tok, err := s.CreateAPIToken(u.ID, args[2], scopes.Strings(), formIDs, expiry)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}

		expires := "never expires"
		if !tok.ExpiresAt.IsZero() {
			expires = "expires " + tok.ExpiresAt.Format("2006-01-02 15:04") + " UTC"
		}
		fmt.Printf("Token %q created for %s with scopes %s, reaching %s, %s.\n\n",
			tok.Name, u.Username, scopes, tok.Scope(), expires)
		fmt.Printf("  %s\n\n", raw)
		fmt.Println("This is the only time it is shown — only a hash is stored.")
		fmt.Println("Send it as an Authorization: Bearer header to the /mcp endpoint.")
		fmt.Println("The endpoint serves requests only when MCP_ENABLED=true.")

	case "revoke":
		if len(args) < 3 {
			fmt.Fprintln(os.Stderr, "Usage: formward token revoke <username> <token-id>")
			os.Exit(1)
		}
		u := mustUser(s, args[1])
		removed, err := s.DeleteAPIToken(u.ID, args[2])
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if !removed {
			// Not an error exit: the end state the operator wanted is the end
			// state they have. Saying nothing happened is the honest part.
			fmt.Printf("No token %s belongs to %q — nothing was revoked.\n", args[2], args[1])
			return
		}
		fmt.Printf("Token %s revoked. Any client using it is refused from now on.\n", args[2])

	default:
		fmt.Fprintf(os.Stderr, "Unknown command: token %s\n", args[0])
		os.Exit(1)
	}
}

// validateFormIDs turns a comma-separated list into the ids of forms that
// exist, refusing anything else.
//
// The same reasoning as ValidateScopes and the admin form's own check: an id
// typed at a terminal is a person stating an intent, and silently dropping one
// produces a token narrower than they asked for — or, if every id goes, one
// that reaches nothing, which reads as a broken endpoint rather than a typo.
func validateFormIDs(s *store.Store, raw string) ([]string, error) {
	forms, err := s.ListForms(store.AllForms())
	if err != nil {
		return nil, fmt.Errorf("reading forms: %w", err)
	}
	known := make(map[string]bool, len(forms))
	for _, f := range forms {
		known[f.ID] = true
	}

	var out, unknown []string
	for _, id := range strings.Split(raw, ",") {
		switch id = strings.TrimSpace(id); {
		case id == "":
		case known[id]:
			if !slices.Contains(out, id) {
				out = append(out, id)
			}
		default:
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		return nil, fmt.Errorf("no form with id %s", strings.Join(unknown, ", "))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no form ids given; omit the argument for a token that reaches every form")
	}
	return out, nil
}

// parseTokenExpiry turns the CLI's optional days argument into a duration.
//
// An empty argument and an explicit 0 both mean "never expires", which is the
// documented default. Anything else that is not a plain non-negative integer is
// refused rather than clamped: a negative value would mint a token that is
// already dead, and quietly reading it as "never expires" would grant more than
// was asked for — the same direction every other value-set decision here takes.
func parseTokenExpiry(days string) (time.Duration, error) {
	if days == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(days)
	if err != nil {
		return 0, fmt.Errorf("days must be a whole number of days, got %q", days)
	}
	if n < 0 {
		return 0, fmt.Errorf("days must not be negative, got %d", n)
	}
	return time.Duration(n) * 24 * time.Hour, nil
}

// mustUser resolves a username or exits. Every token command is scoped to a
// user, so this is the same three lines four times over otherwise.
func mustUser(s *store.Store, username string) store.User {
	u, err := s.GetUserByUsername(username)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: no user %q\n", username)
		os.Exit(1)
	}
	return u
}

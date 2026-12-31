package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/auth"
	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/cli"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/screen"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/webhook"
)

// Compile-time checks that the concrete types satisfy the interfaces their
// consumers declare. Wiring below would catch a mismatch anyway, but only at the
// point of use and with a worse message; pinning it here also documents which
// interfaces each type is expected to serve.
//
// A new consumer interface belongs here, unless its consumer pins it itself —
// broadcaster.Store is asserted in broadcaster.go, next to the interface.
var (
	_ handler.Notifier           = (*mail.Mailer)(nil)
	_ handler.ConfirmationMailer = (*mail.Mailer)(nil)
	_ handler.DigestMailer       = (*mail.Mailer)(nil)
	_ broadcaster.Mailer         = (*mail.Mailer)(nil)

	_ handler.WebhookSender     = (*webhook.Sender)(nil)
	_ runs.Data                 = (*store.Store)(nil)
	_ runs.Doer                 = (*mail.Mailer)(nil)
	_ runs.Doer                 = (*webhook.Sender)(nil)
	_ runs.Doer                 = (*twenty.Doer)(nil)
	_ twenty.Connections        = (*store.Store)(nil)
	_ handler.Limits            = handler.NoLimits{}
	_ handler.BroadcastNotifier = (*broadcaster.Worker)(nil)
	_ auth.SessionStore         = (*store.Store)(nil)

	// One store, one narrow view per handler. Each declares only the methods it
	// calls, so what a handler *can* reach is what it does reach; before this,
	// every handler held *store.Store and could reach all of it.
	//
	// Asserted here rather than left to the wiring because a store method
	// renamed out from under an interface should fail with "does not implement",
	// naming the method, not with a struct-literal error forty lines further on.
	_ handler.NavCounter          = (*store.Store)(nil)
	_ handler.AdminStore          = (*store.Store)(nil)
	_ handler.QuarantineStore     = (*store.Store)(nil)
	_ handler.WaitlistStore       = (*store.Store)(nil)
	_ handler.UsersStore          = (*store.Store)(nil)
	_ handler.SubmitStore         = (*store.Store)(nil)
	_ handler.OverviewStore       = (*store.Store)(nil)
	_ handler.AuthStore           = (*store.Store)(nil)
	_ handler.BackupStore         = (*store.Store)(nil)
	_ handler.WaitlistSubmitStore = (*store.Store)(nil)
	_ handler.SearchStore         = (*store.Store)(nil)
	_ handler.DigestStore         = (*store.Store)(nil)
	_ handler.TokensStore         = (*store.Store)(nil)
	_ handler.OAuthStore          = (*store.Store)(nil)
	_ handler.UsageDataStore      = (*store.Store)(nil)

	// backup.Restore copies an upload into the database in service; it names the
	// methods that takes rather than importing store at all.
	//
	// handler.BackupStore is an alias for this type, so the assertion above is
	// redundant to the compiler. It is kept deliberately: this block is the list
	// TestEveryStorageFieldIsWired reads to decide which fields a handler literal
	// must set, and dropping the alias from it silently stopped BackupHandler's
	// own Store field being required — verified by removing the wiring and
	// watching the test pass.
	_ backup.Store = (*store.Store)(nil)
)

// journalMode reports the database's actual journal mode for the sidebar card.
//
// The card used to render the literal "WAL". SQLite silently falls back to
// `delete` journaling on filesystems without shared-memory support, so the claim
// could be false on exactly the deployments where it matters — and it is shown
// on the page an operator reads while deciding whether a restore is safe.
//
// Read once: it is a property of the file, and the sidebar renders on every
// page. An unreadable answer returns empty, which renders as nothing rather than
// as a guess.
func journalMode(db *sql.DB) string {
	var mode string
	if err := db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil {
		log.Printf("journal mode: %v", err)
		return ""
	}
	return strings.ToUpper(mode)
}

// quarantineRetention is how long a held submission stays reviewable before it
// is deleted. It is passed to the handlers as RetentionDays, so the figure the
// UI states tracks this constant automatically.
const quarantineRetention = store.HeldWithoutDays

// version is stamped at build time with -ldflags "-X main.version=…" and shown
// in the sidebar. It stays "dev" for a plain `go build`.
var version = "dev"

// loadConfig is config.Load for a person: a setting that stops the start is
// said as it is, without the program's insides.
func loadConfig() config.Config {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, r)
			os.Exit(1)
		}
	}()
	return config.Load()
}

func main() {
	// Any word after the program's name is a command, and never starts the server.
	if len(os.Args) > 1 {
		os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
	}

	cfg := loadConfig()
	if cfg.Hosted.Dir != "" {
		// What a program that was killed had put aside beside an organization's database.
		if _, err := backup.SweepStagedUploads(filepath.Join(cfg.Hosted.Dir, "orgs")); err != nil {
			log.Printf("startup: %v", err)
		}
		serveHosted(cfg)
		return
	}

	s, err := cli.OpenData(cfg.Data)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer func() {
		// Closing writes the log into the data file.
		if err := s.Close(); err != nil {
			log.Printf("closing the database: %v", err)
		}
	}()

	for _, parked := range cfg.Data.ParkedCopies() {
		log.Printf("warning: %s is beside the data file. It may hold earlier data; check it before deleting it.", parked)
	}
	for _, beside := range cfg.Data.DataBeside() {
		log.Printf("warning: the data file %s is new and empty, and %s beside it holds data. It is left as it is.", cfg.Data.Name(), beside)
	}
	for _, unused := range cfg.Data.UnusedLogs() {
		log.Printf("warning: %s", unused)
	}

	// What goes on in the background, so that a stop can wait for it.
	work := new(underway.Work)
	s.Work = work
	// Before anything goes on in the background: asked to end while it starts, the
	// program finishes that too.
	stopping := listenForStop(work)

	sweepSignIns(work, s.Accounts)

	// Quarantine retention. Held submissions are reviewable for 30 days and then
	// deleted — the promise the UI makes, and the reason holding spam does not
	// grow the database without bound. Sweeps once at startup so an instance
	// that is restarted more often than daily still expires things.
	work.Whenever("sweep", 24*time.Hour, nil, func() {
		n, err := s.PurgeHeldOlderThan(time.Now().UTC().Add(-quarantineRetention))
		if err != nil {
			log.Printf("quarantine purge error: %v", err)
			return
		}
		if n > 0 {
			log.Printf("quarantine: purged %d submission(s) held longer than %s", n, quarantineRetention)
		}
	})

	templates, err := parseTemplates()
	if err != nil {
		log.Fatalf("failed to parse templates: %v", err)
	}

	// Ends the emails that a stop cannot wait for.
	sending, cutSending := context.WithCancel(context.Background())
	defer cutSending()

	// root stands before /admin in the links of the pages and of the emails: an
	// install has none.
	var root string
	var mailer handler.Notifier
	sendMailer := newMailer(cfg, sending, root)
	if sendMailer != nil {
		mailer = sendMailer
		log.Printf("email notifications enabled (SMTP: %s)", cfg.SMTPHost)
	} else {
		log.Println("email notifications disabled (SMTP_HOST or SMTP_FROM not set)")
	}

	// Clear any restore uploads left behind by a process that died during a restore.
	// Startup is the one moment nothing can be in flight, so every match here is
	// certainly stale — see backup.SweepStagedUploads.
	if n, err := backup.SweepStagedUploads(filepath.Dir(cfg.DBPath)); err != nil {
		log.Printf("startup: %v", err)
	} else if n > 0 {
		log.Printf("startup: removed %d leftover restore upload(s) from a previous run", n)
	}

	webhookSender := webhook.NewSender()

	worker := startWorker(cfg, s, work, sendMailer)
	if sendMailer == nil {
		log.Println("broadcast worker started without SMTP — broadcasts will be marked failed until SMTP_HOST/SMTP_FROM are configured")
	}

	// A rule stored under an older normalisation can be permanently unmatchable,
	// and a block rule in that state fails open while still appearing on the
	// rules screen. Said once at boot so it is visible without anyone visiting
	// that page; the page itself names the individual rules.
	if rules, err := s.ListFilterRules(); err != nil {
		log.Printf("startup: could not check filter rules: %v", err)
	} else if problems := screen.CheckRules(rules); len(problems) > 0 {
		log.Printf("⚠  %d filter rule(s) can never match or catch no sender — see /admin/rules", len(problems))
		for _, p := range problems {
			log.Printf("   rule %s (%q): %s", p.RuleID, p.Value, p.Reason)
		}
	}

	// Sends nothing unless its owner turned it on.
	sendsUsageData(s, cfg, work, reach.Guard{Open: true})

	r := routes(serverDeps{
		store:      s,
		cfg:        cfg,
		templates:  templates,
		mailer:     mailer,
		sendMailer: sendMailer,
		webhook:    webhookSender,
		// Twenty of an install may be on its own network (design E14).
		guard:    reach.Guard{Open: true},
		worker:   worker,
		sending:  sending,
		work:     work,
		root:     root,
		everyone: roles.Everything(),
		limits:   handler.NoLimits{},
	})

	listenAndServe(cfg.ListenAddr, r, work, stopping, cutSending)
}

// listenAndServe answers until the program is asked to end, and finishes what is under way.
func listenAndServe(addr string, h http.Handler, work *underway.Work, stopping <-chan time.Time, cutSending func()) {
	server := newServer(countRequests(work, h))
	server.Addr = addr
	if work.Hides() {
		server.ErrorLog = log.New(panicsUnsaid{}, "", 0)
	}
	log.Printf("starting server on %s", addr)
	if err := listenUntilAsked(server, work, stopping, cutSending); err != nil {
		log.Fatalf("server error: %v", err)
	}
}

// sweepSignIns cleans expired sessions, and what OAuth left, from time to time. Guarded
// apart, so that one bad sweep does not cost the other.
func sweepSignIns(work *underway.Work, people *access.Accounts) {
	work.Every("sweep", time.Hour, func() {
		work.Do("session cleanup", func() {
			if err := people.CleanExpiredSessions(); err != nil {
				log.Printf("session cleanup error: %v", err)
			}
		})
		// Run whether or not OAuth is on now: rows written while it was
		// on are still credentials until they expire.
		work.Do("oauth cleanup", func() {
			if err := people.CleanExpiredOAuth(); err != nil {
				log.Printf("oauth cleanup error: %v", err)
			}
		})
	})
}

// newMailer sends the emails of the pages at root, and is nil where no mail server is set.
// until ends those that a stop can't wait for.
func newMailer(cfg config.Config, until context.Context, root string) *mail.Mailer {
	if cfg.SMTPHost == "" || cfg.SMTPFrom == "" {
		return nil
	}
	return &mail.Mailer{
		Host:    cfg.SMTPHost,
		Port:    cfg.SMTPPort,
		User:    cfg.SMTPUser,
		Pass:    cfg.SMTPPass,
		From:    cfg.SMTPFrom,
		BaseURL: cfg.BaseURL,
		Root:    root,
		Until:   until,
	}
}

// An install's emails are sent by the mail server's sender, which the time limit of a send
// must reach.
var _ handler.SendEnder = (*mail.Mailer)(nil)

// The store keeps what was chosen about our name, which newWorker goes by.
var _ handler.NameKept = (*store.Store)(nil)

// startWorker is newWorker, started.
func startWorker(cfg config.Config, s broadcaster.Store, work *underway.Work, mailer *mail.Mailer) *broadcaster.Worker {
	worker := newWorker(cfg, s, work, mailer)
	worker.Start()
	return worker
}

// newWorker sends the emails to the waitlists of one database. Without a mailer it
// marks them failed.
func newWorker(cfg config.Config, s broadcaster.Store, work *underway.Work, mailer *mail.Mailer) *broadcaster.Worker {
	worker := &broadcaster.Worker{
		Site:        cfg.BaseURL,
		Store:       s,
		Work:        work,
		BatchSize:   50,
		MaxAttempts: cfg.BroadcastMaxAttempts,
		Throttle:    time.Duration(cfg.BroadcastThrottleMs) * time.Millisecond,
	}
	if mailer != nil {
		worker.Mailer = mailer
		// What goes to a waitlist goes to visitors, and names us as the switch stands when it
		// is sent. An organization's goes by its plan too: hosted.Background.StartSender.
		if kept, ok := s.(handler.NameKept); ok {
			worker.Mailer = handler.Signed(mailer, handler.MadeWith{Kept: kept}.Sign)
		}
	}
	return worker
}

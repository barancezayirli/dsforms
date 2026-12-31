package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/barancezayirli/formward/e2e/support/agentruns"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The hosted service with the thirty customers of agentruns/customers.go: a mail server that keeps what it is sent, the
// Stripe of the browser tests, and an agent that whoever runs the service has let in on the page for it.

// buildsService builds the service, and starts the Stripe of all its runs, whose address it is built with, as
// e2e/support/build.ts does.
func buildsService(folder string) (stripe string, ends func(), err error) {
	if err := builds(folder, map[string]string{"stripe": "./e2e/support/stripe"}); err != nil {
		return "", nil, err
	}
	cmd := exec.Command(filepath.Join(folder, "stripe"))
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", nil, err
	}
	over, err := ownprocess.Start(cmd)
	if err != nil {
		return "", nil, err
	}
	ends = func() { _ = in.Close(); _ = cmd.Wait(); over() } // it ends with its input
	failed := func(err error) (string, func(), error) { ends(); return "", nil, err }
	if stripe, err = bufio.NewReader(out).ReadString('\n'); err != nil {
		return failed(fmt.Errorf("the Stripe of the tests says no address: %w", err))
	}
	stripe = strings.TrimSpace(stripe)
	here, err := os.Getwd()
	if err != nil {
		return failed(err)
	}
	source, err := os.ReadFile("e2e/support/stripe/asks.txt")
	if err != nil {
		return failed(err)
	}
	asks, over1 := filepath.Join(folder, "asks.go"), filepath.Join(folder, "overlay.json")
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(here, "stripe_of_the_browser_tests.go"): asks}})
	if err != nil {
		return failed(err)
	}
	if err := errors.Join(os.WriteFile(asks, bytes.Replace(source, []byte(`"THE STRIPE OF THE TESTS"`), []byte(strconv.Quote(stripe)), 1), 0o600),
		os.WriteFile(over1, overlay, 0o600), builds(folder, map[string]string{"service": "."}, "-overlay", over1)); err != nil {
		return failed(err)
	}
	return stripe, ends, nil
}

// serviceRun is one service with whoever stands beside it.
type serviceRun struct {
	stand
	place   agentruns.ServicePlace
	stripe  string // where all accounts of Stripe are
	account string // the one of this run
}

func (r *serviceRun) at() *agentruns.ServicePlace { return &r.place }

// tells has the Stripe do something: see e2e/support/stripe/main.go.
func (r *serviceRun) tells(account string, want map[string]any, into any) error {
	body, err := json.Marshal(want)
	if err != nil {
		return err
	}
	got, err := http.Post(r.stripe+"/tests/"+account, "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer got.Body.Close()
	said, err := io.ReadAll(got.Body)
	if err != nil || got.StatusCode != http.StatusOK {
		return fmt.Errorf("the Stripe of the tests is told %s and answers %s: %.300s %w", body, got.Status, said, err)
	}
	if into == nil {
		return nil
	}
	return json.Unmarshal(said, into)
}

var theVersion = regexp.MustCompile(`(?m)^version: (\S+)$`)

func (r *serviceRun) starts(job agentruns.ServiceJob) (err error) {
	if r.folder, err = os.MkdirTemp(r.programs, "run-"); err != nil {
		return err
	}
	box, err := agentruns.PostOffice()
	if err != nil {
		return err
	}
	r.ends = append(r.ends, func() { _ = box.Close() })
	terms, err := os.ReadFile("internal/legal/texts/terms.txt")
	if err != nil {
		return err
	}
	version := theVersion.FindSubmatch(terms)
	if version == nil {
		return errors.New("internal/legal/texts/terms.txt has no version")
	}
	r.place = agentruns.ServicePlace{Dir: filepath.Join(r.folder, "hosted"), Terms: string(version[1]), Charges: r.charges,
		Came: func() ([]agentruns.Mail, error) { return agentruns.Letters(box) }}
	if err := os.Mkdir(r.place.Dir, 0o700); err != nil {
		return err
	}
	if err := job.Seeds(&r.place); err != nil {
		return err
	}
	r.ends = append(r.ends, func() { _ = r.place.Main.Close() })
	var stripe struct{ Name, Key, Secret string }
	if err := r.tells("new", map[string]any{"ahead": 0}, &stripe); err != nil {
		return err
	}
	r.account, r.secrets = stripe.Name, map[string]string{stripe.Key: "a key", stripe.Secret: "a key", r.place.Session: "a session", agentruns.Passphrase: "a password"}
	prices := map[string]string{}
	for _, one := range agentruns.Plans() {
		var made struct{ Price string }
		if err := r.tells(r.account, map[string]any{"do": "sells", "name": one.Name, "cents": one.Cents, "settings": one.Settings}, &made); err != nil {
			return err
		}
		prices[one.Name] = made.Price
	}
	if err := r.startsProgram("service", []string{"HOSTED_DIR=" + r.place.Dir, "SERVICE_OWNER=" + agentruns.Runs, "STRIPE_KEY=" + stripe.Key, "STRIPE_WEBHOOK_SECRET=" + stripe.Secret,
		"SMTP_HOST=" + box.Host, "SMTP_PORT=" + strconv.Itoa(box.Port), "SMTP_FROM=forms@service.example", "CONTACT_EMAIL=hello@service.example", "OWN_ADDRESSES=203.0.113.7",
		"SERVICE_NAME=Olga Example", "SERVICE_KIND=person", "SERVICE_ADDRESS=1 Sample Street, 00000 Exampletown", "SERVICE_LAW=Nowhereland", "SERVICE_CURRENCY=XTS",
		"HELPER_SERVER=Sample Servers | Farland | the computer it all runs on | messages", "HELPER_EMAIL=Example Mail | Otherland | sending our emails | messages",
		"HELPER_OTHERS=Made-up Payments | Thirdland | taking payments | no messages", "KEEP_BACKUPS_DAYS=30", "KEEP_LOGS_DAYS=14", "KEEP_VISITS_DAYS=400"}); err != nil {
		return err
	}
	r.place.Site = r.site
	if err := r.sells(prices); err != nil {
		return err
	}
	if r.token, err = agentruns.LetIn(&r.place, job.Scopes); err != nil {
		return err
	}
	return support.Until("the email about the agent that was let in", func() (bool, string, error) {
		came, err := r.place.Came()
		last := "none"
		for _, one := range came {
			if last = one.To; one.To == agentruns.Runs {
				return true, "", err
			}
		}
		return false, "the last is to " + last, err
	})
}

// sells puts everybody on a plan that is sold there, and has those pay who do. The service hears of it as of a real one.
func (r *serviceRun) sells(prices map[string]string) error {
	db := r.place.Main.DB()
	plans := map[string]string{}
	if err := support.Until("the service to read what is sold", func() (bool, string, error) {
		for _, one := range agentruns.Plans() {
			var id string
			if err := db.QueryRow("SELECT COALESCE(MAX(id), '') FROM plans WHERE name = ? AND product <> '' AND on_sale = 1", one.Name).Scan(&id); err != nil || id == "" {
				return false, one.Name + " is not there", err
			}
			plans[one.Name] = id
		}
		return true, "", nil
	}); err != nil {
		return err
	}
	if _, err := db.Exec("UPDATE organizations SET plan = ?", plans[agentruns.Plans()[0].Name]); err != nil {
		return err
	}
	for name, given := range agentruns.Given() {
		if err := r.place.Main.PutOnPlan(r.place.IDs[name], plans[given]); err != nil {
			return err
		}
	}
	for _, one := range agentruns.Payers() {
		card := "4242"
		if one.Disputed {
			card = "0259"
		}
		if err := r.tells(r.account, map[string]any{"do": "bought", "name": r.place.IDs[one.Organization], "how": card, "form": []string{prices[one.Plan]}}, nil); err != nil {
			return err
		}
	}
	if err := r.tells(r.account, map[string]any{"do": "tells", "to": r.site + "/stripe/news"}, nil); err != nil {
		return err
	}
	return support.Until("the service to hear who pays, and to tell whose payment is missing", func() (bool, string, error) {
		is, err := agentruns.LookAtService(&r.place)
		if err != nil {
			return false, "", err
		}
		for _, one := range agentruns.Payers() {
			if has := is.Organizations[one.Organization].Plan; has != one.Plan {
				return false, one.Organization + " is on " + has, nil
			}
			missing, err := r.place.Main.Missing(r.place.IDs[one.Organization])
			if err != nil || one.Disputed == missing.Since.IsZero() {
				return false, fmt.Sprintf("the payment of %s is missing since %v", one.Organization, missing.Since), err
			}
		}
		return true, "", nil
	})
}

// charges is how each subscription stands at Stripe, by the organization that it is of.
func (r *serviceRun) charges() (map[string]string, error) {
	var got struct {
		Data []struct {
			Status   string
			Metadata struct{ Organization string }
			Pause    *struct{ Behavior string } `json:"pause_collection"`
			Ends     bool                       `json:"cancel_at_period_end"`
		}
		More bool `json:"has_more"`
	}
	if err := r.tells(r.account, map[string]any{"do": "does", "method": "GET", "path": "subscriptions", "form": []string{"limit", "100", "status", "all"}}, &got); err != nil {
		return nil, err
	}
	if got.More || len(got.Data) != len(agentruns.Payers()) {
		return nil, fmt.Errorf("Stripe has %d subscriptions, want %d", len(got.Data), len(agentruns.Payers()))
	}
	all := map[string]string{}
	for _, one := range got.Data {
		how := one.Status
		if one.Pause != nil {
			how += ", paused"
		}
		if one.Ends {
			how += ", to end"
		}
		all[one.Metadata.Organization] = how
	}
	return all, nil
}

// looks is how all is once what follows from a deed is done and everybody was told.
func (r *serviceRun) looks() (is agentruns.ServiceState, err error) {
	if err := support.Until("what follows from a deed", func() (bool, string, error) { return agentruns.Told(&r.place) }); err != nil {
		return is, err
	}
	return agentruns.LookAtService(&r.place)
}

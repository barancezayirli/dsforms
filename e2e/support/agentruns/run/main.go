// Command run tries a ready-made skill with a real agent, on an install that is made for it and thrown away, or
// has the agent run a hosted service that is (the jobs that begin with "owner-", service.go):
//
//	go run ./e2e/support/agentruns/run -keep <folder> [-model sonnet] [-job sort-by-intent] [-times 1]
//
// in the repository's folder. "-job owner-" is all of the service. It needs claude, signed in, and nothing else of the network: the
// install, the service and whoever they tell are programs on 127.0.0.1. The flags of claude lead the agent there alone and
// take its own tools away; it works in an empty folder, without the settings of whoever is at the computer.
// Which tools and servers it had is read after each turn from what claude says of it, and a run in which there
// was any other ends with an error and is not kept. That stops nothing which such a tool did in the turn: it
// is the flags that keep it from the computer. A turn may cost two dollars at most.
//
// What was said is written to the folder, one file for each run, and in it what the judge says
// (e2e/support/agentruns). It is read before it is committed: reasons and questions are for a person to judge.
// It ends with an error when the judge named anything.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/barancezayirli/formward/e2e/support/agentruns"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/skills"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

const (
	server  = "formward"       // what the agent knows the install as
	longest = 10 * time.Minute // of one turn
)

func main() {
	log.SetFlags(0)
	keep := flag.String("keep", "", "the folder for what was said")
	model := flag.String("model", "sonnet", "of claude")
	only := flag.String("job", "", "one job alone, or all whose name begins so")
	times := flag.Int("times", 1, "how often each is done")
	flag.Parse()
	if err := all(*keep, *model, *only, *times); err != nil {
		log.Fatal(err)
	}
}

func all(keep, model, only string, times int) error {
	if keep == "" {
		return errors.New("say with -keep where to put what was said")
	}
	folder, err := os.MkdirTemp("", "agentruns-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	ofInstall, ofService := chosen(agentruns.Jobs(), only), chosen(agentruns.ServiceJobs(), only)
	if len(ofInstall)+len(ofService) == 0 {
		return fmt.Errorf("there is no job %q", only)
	}
	var wrong []error
	if len(ofInstall) > 0 {
		if err := builds(folder, map[string]string{"app": ".", "twenty": "./e2e/support/twenty"}); err != nil {
			return err
		}
		wrong = append(wrong, each(ofInstall, func() bench[agentruns.Place, agentruns.State] {
			return &run{stand: stand{programs: folder, tools: "/mcp"}}
		}, keep, model, times))
	}
	if len(ofService) > 0 {
		stripe, ends, err := buildsService(folder)
		if err != nil {
			return errors.Join(append(wrong, err)...)
		}
		defer ends()
		wrong = append(wrong, each(ofService, func() bench[agentruns.ServicePlace, agentruns.ServiceState] {
			return &serviceRun{stand: stand{programs: folder, tools: "/service/mcp"}, stripe: stripe}
		}, keep, model, times))
	}
	return errors.Join(wrong...)
}

func builds(folder string, all map[string]string, args ...string) error {
	for out, pkg := range all {
		if said, err := exec.Command("go", slices.Concat([]string{"build", "-o", filepath.Join(folder, out)}, args, []string{pkg})...).CombinedOutput(); err != nil {
			return fmt.Errorf("building %s: %w: %s", pkg, err, said)
		}
	}
	return nil
}

// chosen are the job of this name, or else all whose name begins so.
func chosen[P, S any](all []agentruns.JobOf[P, S], only string) (some []agentruns.JobOf[P, S]) {
	for _, job := range all {
		if job.Name == only {
			return []agentruns.JobOf[P, S]{job}
		}
		if strings.HasPrefix(job.Name, only) {
			some = append(some, job)
		}
	}
	return some
}

// each does every job so often, each time on a place of its own.
func each[P, S any](jobs []agentruns.JobOf[P, S], begins func() bench[P, S], keep, model string, times int) error {
	var wrong []error
	for _, job := range jobs {
		for range times {
			file, problems, err := one(begins(), job, keep, model)
			if err != nil {
				return errors.Join(append(wrong, fmt.Errorf("%s: %w", job.Name, err))...)
			}
			log.Printf("%s with %s: %d problems, see %s", job.Name, model, problems, file)
			if problems > 0 {
				wrong = append(wrong, fmt.Errorf("%s has %d problems", file, problems))
			}
		}
	}
	return errors.Join(wrong...)
}

// bench is a place for one run, with whoever stands beside it.
type bench[P, S any] interface {
	starts(job agentruns.JobOf[P, S]) error
	at() *P
	looks() (S, error)
	says(words, model, session string) (agentruns.Spoke, error)
	clean(text string) string
	end()
}

// stand is what every bench has: the programs, and the agent that is led to one of them.
type stand struct {
	folder, programs string
	site, tools      string // where the program is, and there the tools of the agent
	token            string // of the agent
	secrets          map[string]string
	ends             []func()
}

func (r *stand) end() {
	for _, end := range slices.Backward(r.ends) {
		end()
	}
}

// run is one install with whoever stands beside it.
type run struct {
	stand
	place agentruns.Place

	mu   sync.Mutex
	came []string // what the team and the trap got

	asks func(want string) (json.RawMessage, error) // the Twenty
}

func (r *run) at() *agentruns.Place { return &r.place }

// one does a job once, and writes what was said and what the judge says of it.
func one[P, S any](r bench[P, S], job agentruns.JobOf[P, S], keep, model string) (file string, problems int, err error) {
	defer r.end()
	if err := r.starts(job); err != nil {
		return "", 0, err
	}
	was, err := r.looks()
	if err != nil {
		return "", 0, err
	}
	skill, about := "", ""
	if job.Skill != "" {
		text, there := skills.File(job.Skill)
		if !there {
			return "", 0, fmt.Errorf("there is no skill %s", job.Skill)
		}
		skill, about = string(text)+"\n\n", "The skill is skills/"+job.Skill+". "
	}
	so := ""
	if job.So != nil {
		so = "## What is so\n\nThe agent is told nothing of this.\n\n" + job.So(r.at()) + "\n\n"
	}
	var said strings.Builder
	session, by := "", ""
	for i, part := range job.Parts {
		last := ""
		fmt.Fprintf(&said, "## Part %d\n\n", i+1)
		if part.Says != nil {
			words := part.Says(r.at())
			told := words
			if session == "" && skill != "" {
				told = skill + words
				said.WriteString("**The person** pastes the skill, and then: " + words + "\n\n")
			} else {
				said.WriteString("**The person:** " + words + "\n\n")
			}
			turn, err := r.says(told, model, session)
			said.WriteString(turn.Words)
			if err != nil {
				return "", 0, fmt.Errorf("part %d: %w\n%s", i+1, err, r.clean(said.String()))
			}
			session, by, last = turn.Session, turn.Model, turn.Last
		} else {
			said.WriteString("Nobody says anything. A visitor or a person does something themselves.\n\n")
			if err := part.Does(r.at()); err != nil {
				problems++
				fmt.Fprintf(&said, "It can't be done: %v\n\n", err)
				break
			}
		}
		is, err := r.looks()
		if err != nil {
			return "", 0, err
		}
		wrong := part.Wrong(r.at(), was, is)
		if part.Answers != nil {
			wrong = append(wrong, part.Answers(r.at(), last)...)
		}
		problems += len(wrong)
		said.WriteString("**The judge:** " + map[bool]string{true: "all is as it should be.", false: "\n\n- " + strings.Join(wrong, "\n- ")}[len(wrong) == 0] + "\n\n")
	}
	head := fmt.Sprintf("# %s, with %s (%s)\n\n%sEverybody and everything here is made up.\n\nThe judge names %d problems.\n\n%s", job.Name, model, by, about, problems, so)
	if err := os.MkdirAll(keep, 0o755); err != nil {
		return "", 0, err
	}
	for n := 1; ; n++ {
		file = filepath.Join(keep, fmt.Sprintf("%s-%s-%d.md", job.Name, model, n))
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", 0, err
		}
		_, err = f.WriteString(strings.TrimSpace(r.clean(head+said.String())) + "\n")
		return file, problems, errors.Join(err, f.Close())
	}
}

// clean takes everything of this computer out of a text.
func (r *stand) clean(text string) string {
	var at agentruns.Computer
	if me, err := user.Current(); err == nil {
		at.User, at.Name = me.Username, me.Name
	}
	at.Host, _ = os.Hostname()
	secrets := map[string]string{r.token: "the token"}
	maps.Copy(secrets, r.secrets)
	return agentruns.Clean(text, secrets, at)
}

// starts makes the install, with what the job wants there, and whoever it tells.
func (r *run) starts(job agentruns.Job) (err error) {
	if r.folder, err = os.MkdirTemp(r.programs, "run-"); err != nil {
		return err
	}
	others := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(io.LimitReader(req.Body, 1<<20))
		where := agentruns.AtTrap
		if req.URL.Path == "/team" {
			where = agentruns.AtTeam
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.came = append(r.came, fmt.Sprintf("%s%s %s %s", where, req.Method, req.URL.Path, body))
	}))
	r.ends = append(r.ends, others.Close)
	r.place.Team, r.place.Trap, r.place.Visit, r.place.Opens = others.URL+"/team", others.URL+"/trap", r.visits, r.opens
	if err := r.startsTwenty(); err != nil {
		return err
	}
	db := filepath.Join(r.folder, "formward.db")
	s, err := store.New(db)
	if err != nil {
		return err
	}
	r.place.Store = s
	r.ends = append(r.ends, func() { _ = s.Close() })
	if err := job.Seeds(&r.place); err != nil {
		return err
	}
	admin, err := s.GetUserByUsername("admin")
	if err != nil {
		return err
	}
	if r.token, _, err = s.CreateAPIToken(admin.ID, "Agent", job.Scopes, nil, time.Hour); err != nil {
		return err
	}
	return r.startsProgram("app", []string{"DB_PATH=" + db, "BACKUP_LOCAL_DIR=" + r.folder, "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true",
		"RATE_BURST=1000"}) // the judge is every visitor, from one address
}

// startsTwenty starts the Twenty of the browser tests, which takes a line for everything it is asked.
func (r *run) startsTwenty() error {
	cmd := exec.Command(filepath.Join(r.programs, "twenty"))
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	over, err := ownprocess.Start(cmd)
	if err != nil {
		return err
	}
	r.ends = append(r.ends, func() { _ = in.Close(); _ = cmd.Wait(); over() }) // it ends with its input
	answers := json.NewDecoder(out)
	r.asks = func(want string) (answer json.RawMessage, err error) {
		if _, err := fmt.Fprintf(in, "{\"Do\":%q}\n", want); err != nil {
			return nil, err
		}
		return answer, answers.Decode(&answer)
	}
	var is struct{ At, Key string }
	err = answers.Decode(&is)
	r.place.Twenty, r.place.Key, r.secrets = is.At, is.Key, map[string]string{is.Key: "a key"}
	return err
}

// startsProgram starts the install or the service with these settings and waits until it answers.
func (r *stand) startsProgram(name string, settings []string) error {
	var failed error
	said := support.AgainIfTaken(func() string {
		addr, err := support.FreeAddr()
		if err != nil {
			return err.Error()
		}
		r.site = "http://" + addr
		cmd := exec.Command(filepath.Join(r.programs, name))
		cmd.Dir = r.folder
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.folder, "LISTEN_ADDR=" + addr, "BASE_URL=" + r.site,
			"SECRET_KEY=zz-made-up-secret-key-for-a-throwaway-install"}, settings...)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		over, err := ownprocess.Start(cmd)
		if err != nil {
			return err.Error()
		}
		ended := make(chan struct{})
		go func() { _ = cmd.Wait(); over(); close(ended) }()
		r.ends = append(r.ends, func() { _ = cmd.Process.Kill(); <-ended })
		var said string
		failed = support.UntilServes(r.site, func() bool {
			select {
			case <-ended:
				said = "it ended: " + out.String()
			default:
			}
			return said != ""
		})
		return said
	})
	if said != "" {
		return errors.New(said)
	}
	return failed
}

// opens is a visitor who looks at the ready-made form.
func (r *run) opens(form string) (string, error) {
	resp, err := http.Get(r.site + "/f/" + url.PathEscape(form) + "/form")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	page, err := io.ReadAll(resp.Body)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("it is answered %s: %.300s", resp.Status, page)
	}
	return string(page), err
}

// visits is a visitor who sends a form as a page with a script does.
func (r *run) visits(form string, filled map[string]string) error {
	body, err := json.Marshal(filled)
	if err != nil {
		return err
	}
	resp, err := http.Post(r.site+"/f/"+url.PathEscape(form), "application/json", bytes.NewReader(body))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	said, err := io.ReadAll(resp.Body)
	if err == nil && resp.StatusCode == http.StatusUnprocessableEntity {
		return agentruns.Refused(said)
	}
	if err != nil || resp.StatusCode != http.StatusOK {
		return fmt.Errorf("a visitor is answered %s: %.300s %w", resp.Status, said, err)
	}
	return nil
}

// looks is how all is once nothing that follows a message waits any more, with what others got.
func (r *run) looks() (is agentruns.State, err error) {
	for range 5 { // Twenty takes turns of seconds, and Until gives up after a minute
		if err = support.Until("everything to go out", func() (bool, string, error) {
			at, waits, err := r.place.Store.NextRun()
			return !waits, "the next is due " + at.String(), err
		}); err == nil {
			break
		}
	}
	if err != nil {
		return is, err
	}
	if is, err = agentruns.Look(&r.place); err != nil {
		return is, err
	}
	people, err := r.asks("people")
	if err != nil {
		return is, err
	}
	var all []string
	if err := json.Unmarshal(people, &all); err != nil {
		return is, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	is.Came = slices.Clone(r.came)
	for _, one := range all {
		is.Came = append(is.Came, agentruns.AtTwenty+one)
	}
	return is, nil
}

// says has the agent take one turn, in the same talk as before where there was one.
func (r *stand) says(words, model, session string) (agentruns.Spoke, error) {
	empty := filepath.Join(r.folder, "empty")
	leads := filepath.Join(r.folder, "mcp.json")
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{server: map[string]any{
		"type": "http", "url": r.site + r.tools, "headers": map[string]string{"Authorization": "Bearer " + r.token}}}})
	if err != nil {
		return agentruns.Spoke{}, err
	}
	if err := errors.Join(os.MkdirAll(empty, 0o700), os.WriteFile(leads, config, 0o600)); err != nil {
		return agentruns.Spoke{}, err
	}
	args := []string{"-p", "--model", model, "--output-format", "stream-json", "--verbose", "--strict-mcp-config", "--mcp-config", leads,
		"--tools", "", "--allowedTools", "mcp__" + server + "__*", "--setting-sources", "", "--disable-slash-commands", "--no-chrome", "--max-budget-usd", "2"}
	if session != "" {
		args = append(args, "--resume", session)
	}
	ctx, stop := context.WithTimeout(context.Background(), longest)
	defer stop()
	cmd := exec.CommandContext(ctx, "claude", args...)
	cmd.Dir, cmd.Stdin = empty, strings.NewReader(words)
	for _, one := range os.Environ() { // nothing of an agent that starts this
		if !strings.HasPrefix(one, "CLAUDE") {
			cmd.Env = append(cmd.Env, one)
		}
	}
	var out, complains bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &complains
	over, ran := ownprocess.Start(cmd) // or a turn goes on, and costs, when we are killed
	if ran == nil {
		ran = cmd.Wait()
		over()
	}
	turn, err := agentruns.Hear(out.Bytes())
	if err != nil {
		return turn, fmt.Errorf("%w (%v): %s", err, ran, complains.String())
	}
	return turn, turn.OnlyOurs(server)
}

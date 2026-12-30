// Command run tries a ready-made skill with a real agent, on an install that is made for it and thrown away:
//
//	go run ./e2e/support/agentruns/run -keep <folder> [-model sonnet] [-job sort-by-intent] [-times 1]
//
// in the repository's folder. It needs claude, signed in, and nothing else of the network: the install and
// whoever it tells are programs on 127.0.0.1. The flags of claude lead the agent to the install alone and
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
	only := flag.String("job", "", "one job alone")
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
	for out, pkg := range map[string]string{"app": ".", "twenty": "./e2e/support/twenty"} {
		if said, err := exec.Command("go", "build", "-o", filepath.Join(folder, out), pkg).CombinedOutput(); err != nil {
			return fmt.Errorf("building %s: %w: %s", pkg, err, said)
		}
	}
	var wrong []error
	done := 0
	for _, job := range agentruns.Jobs() {
		if only != "" && job.Name != only {
			continue
		}
		for range times {
			done++
			file, problems, err := one(job, folder, keep, model)
			if err != nil {
				return fmt.Errorf("%s: %w", job.Name, err)
			}
			log.Printf("%s with %s: %d problems, see %s", job.Name, model, problems, file)
			if problems > 0 {
				wrong = append(wrong, fmt.Errorf("%s has %d problems", file, problems))
			}
		}
	}
	if done == 0 {
		return fmt.Errorf("there is no job %q", only)
	}
	return errors.Join(wrong...)
}

// run is one install with whoever stands beside it.
type run struct {
	folder, programs string
	place            agentruns.Place
	site, token      string
	ends             []func()

	mu   sync.Mutex
	came []string // what the team and the trap got

	asks func(want string) (json.RawMessage, error) // the Twenty
}

// one does a job once, and writes what was said and what the judge says of it.
func one(job agentruns.Job, programs, keep, model string) (file string, problems int, err error) {
	r := &run{programs: programs}
	defer func() {
		for _, end := range slices.Backward(r.ends) {
			end()
		}
	}()
	if err := r.starts(job); err != nil {
		return "", 0, err
	}
	was, err := r.looks()
	if err != nil {
		return "", 0, err
	}
	skill, there := skills.File(job.Skill)
	if !there {
		return "", 0, fmt.Errorf("there is no skill %s", job.Skill)
	}
	var said strings.Builder
	session, by := "", ""
	for i, part := range job.Parts {
		fmt.Fprintf(&said, "## Part %d\n\n", i+1)
		if part.Says != nil {
			words := part.Says(&r.place)
			told := words
			if session == "" {
				told = string(skill) + "\n\n" + words
				said.WriteString("**The person** pastes the skill, and then: " + words + "\n\n")
			} else {
				said.WriteString("**The person:** " + words + "\n\n")
			}
			turn, err := r.says(told, model, session)
			said.WriteString(turn.Words)
			if err != nil {
				return "", 0, fmt.Errorf("part %d: %w\n%s", i+1, err, r.clean(said.String()))
			}
			session, by = turn.Session, turn.Model
		} else {
			said.WriteString("Nobody says anything. A visitor or a person does something themselves.\n\n")
			if err := part.Does(&r.place); err != nil {
				problems++
				fmt.Fprintf(&said, "It can't be done: %v\n\n", err)
				break
			}
		}
		is, err := r.looks()
		if err != nil {
			return "", 0, err
		}
		wrong := part.Wrong(&r.place, was, is)
		problems += len(wrong)
		said.WriteString("**The judge:** " + map[bool]string{true: "all is as it should be.", false: "\n\n- " + strings.Join(wrong, "\n- ")}[len(wrong) == 0] + "\n\n")
	}
	head := fmt.Sprintf("# %s, with %s (%s)\n\nThe skill is skills/%s. Everybody and everything here is made up.\n\nThe judge names %d problems.\n\n", job.Name, model, by, job.Skill, problems)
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
func (r *run) clean(text string) string {
	var at agentruns.Computer
	if me, err := user.Current(); err == nil {
		at.User, at.Name = me.Username, me.Name
	}
	at.Host, _ = os.Hostname()
	return agentruns.Clean(text, map[string]string{r.token: "the token", r.place.Key: "a key"}, at)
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
	return r.startsProgram(db)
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
	r.place.Twenty, r.place.Key = is.At, is.Key
	return err
}

// startsProgram starts the install and waits until it answers.
func (r *run) startsProgram(db string) error {
	var failed error
	said := support.AgainIfTaken(func() string {
		addr, err := support.FreeAddr()
		if err != nil {
			return err.Error()
		}
		r.site = "http://" + addr
		cmd := exec.Command(filepath.Join(r.programs, "app"))
		cmd.Dir = r.folder
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + r.folder, "DB_PATH=" + db, "BACKUP_LOCAL_DIR=" + r.folder, "LISTEN_ADDR=" + addr,
			"BASE_URL=" + r.site, "SECRET_KEY=zz-made-up-secret-key-for-a-throwaway-install", "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true",
			"RATE_BURST=1000"} // the judge is every visitor, from one address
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
		failed = support.Until("the install to answer", func() (bool, string, error) {
			select {
			case <-ended:
				said = "it ended: " + out.String()
				return true, "", nil
			default:
			}
			resp, err := http.Get(r.site + "/healthz")
			if err != nil {
				return false, err.Error(), nil
			}
			return resp.StatusCode == http.StatusOK, resp.Status, resp.Body.Close()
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
func (r *run) says(words, model, session string) (agentruns.Spoke, error) {
	empty := filepath.Join(r.folder, "empty")
	leads := filepath.Join(r.folder, "mcp.json")
	config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{server: map[string]any{
		"type": "http", "url": r.site + "/mcp", "headers": map[string]string{"Authorization": "Bearer " + r.token}}}})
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

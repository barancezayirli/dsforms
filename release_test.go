package main

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/weekly"
)

// What a release publishes. The workflow is read, never run: its steps are
// followed as GitHub and the two Docker actions follow them, for the words the
// workflow uses today. A word that is new here fails the test and says so.

const publishing = ".github/workflows/docker-publish.yml"

// Both names of the image, for as long as the owner says (GRD-D11).
const (
	newImage = "ghcr.io/barancezayirli/formward"
	oldImage = "ghcr.io/barancezayirli/dsforms"
)

// workflowRun is one start of a workflow.
type workflowRun struct{ event, ref, repository string }

// publication is what one run would publish.
type publication struct {
	names   []string
	version string // stamped into the program
}

// followRelease says what a run of the publishing workflow publishes, and what is wrong
// with how it does it. others are the texts of the other workflows.
func followRelease(workflow string, others []string, start workflowRun) (made publication, problems []string) {
	wrong := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	file, err := readYAML(workflow)
	if err != nil {
		wrong("it can't be read: %v", err)
		return
	}

	switch start.event {
	case "push":
		if tags, _ := yamlAt(file, "on", "push", "tags").([]any); !slices.Contains(tags, any("v*")) {
			wrong("a version tag does not start it")
		}
	default:
		if on, _ := yamlAt(file, "on").(map[string]any); on != nil {
			if _, there := on[start.event]; !there {
				wrong("%s does not start it", start.event)
			}
		}
	}

	jobs, _ := yamlAt(file, "jobs").(map[string]any)
	builds := 0
	for _, text := range others {
		builds += buildsIn(text)
	}
	if builds += buildsIn(workflow); builds != 1 {
		wrong("the workflows build an image %d times, want once", builds)
	}

	for _, name := range slices.Sorted(maps.Keys(jobs)) {
		job := jobs[name]
		steps, _ := yamlAt(job, "steps").([]any)
		at := slices.IndexFunc(steps, func(step any) bool { return uses(step, "docker/build-push-action") })
		if at < 0 {
			continue
		}
		// A refused name must end the run as failed, whoever started it.
		if yamlAt(job, "strategy") != nil {
			wrong("the job runs more than once")
		}
		if yamlAt(job, "if") != nil {
			wrong("the job runs only if %s", yamlText(job, "if"))
		}
		if yamlAt(job, "continue-on-error") != nil {
			wrong("the job may fail and the run still succeeds")
		}
		if yamlAt(job, "permissions", "packages") != "write" {
			wrong("the job may not write an image")
		}
		loggedIn := false
		values := map[string]string{
			"github.repository": start.repository, "github.repository_owner": strings.Split(start.repository, "/")[0],
			"github.actor": "someone", "secrets.GITHUB_TOKEN": "token",
			"github.ref": start.ref, "github.ref_name": start.ref[strings.LastIndex(start.ref, "/")+1:],
		}
		for _, settings := range []any{yamlAt(file, "env"), yamlAt(job, "env")} {
			env, _ := settings.(map[string]any)
			for _, key := range slices.Sorted(maps.Keys(env)) {
				values["env."+key] = withValues(yamlText(env, key), values, wrong)
			}
		}
		for i, step := range steps {
			if yamlAt(step, "continue-on-error") != nil {
				wrong("step %d may fail and the run still succeeds", i+1)
			}
			if yamlAt(step, "if") != nil {
				wrong("step %d runs only if %s", i+1, yamlText(step, "if"))
			}
			with := func(input string) string { return withValues(yamlText(step, "with", input), values, wrong) }
			switch {
			case uses(step, "docker/login-action"):
				loggedIn = loggedIn || with("registry") == "ghcr.io"
			case uses(step, "docker/metadata-action") && i < at:
				named := namesFor(with("images"), yamlText(step, "with", "tags"), start.ref, wrong)
				for _, input := range []string{"flavor", "bake-target"} {
					if yamlAt(step, "with", input) != nil {
						wrong("this test does not know the metadata action's %q", input)
					}
				}
				id := "steps." + yamlText(step, "id") + ".outputs."
				values[id+"tags"], values[id+"version"], values[id+"labels"] = strings.Join(named.names, "\n"), named.version, ""
			}
		}
		step := steps[at]
		if !loggedIn {
			wrong("the job never signs in to ghcr.io")
		}
		if yamlText(step, "with", "push") != "true" || yamlAt(step, "with", "outputs") != nil {
			wrong("the build does not push what it built")
		}
		for _, tag := range strings.FieldsFunc(withValues(yamlText(step, "with", "tags"), values, wrong), func(r rune) bool { return r == '\n' || r == ',' }) {
			made.names = append(made.names, strings.TrimSpace(tag))
		}
		for _, line := range strings.Split(withValues(yamlText(step, "with", "build-args"), values, wrong), "\n") {
			if version, ok := strings.CutPrefix(strings.TrimSpace(line), "VERSION="); ok {
				made.version = version
			}
		}
	}
	made.names = slices.Compact(slices.Sorted(slices.Values(made.names)))
	return
}

func uses(step any, action string) bool {
	return strings.HasPrefix(yamlText(step, "uses"), action+"@")
}

var buildWords = regexp.MustCompile(`uses: *docker/(?:build-push|bake)-action@|\bdocker +(?:build|buildx +build|buildx +bake|image +build|compose +build)\b`)

func buildsIn(workflow string) int { return len(buildWords.FindAllString(workflow, -1)) }

var expression = regexp.MustCompile(`\$\{\{\s*(.*?)\s*\}\}`)

// withValues puts the values in for the ${{ … }} of a text.
func withValues(text string, values map[string]string, wrong func(string, ...any)) string {
	return expression.ReplaceAllStringFunc(text, func(found string) string {
		name := expression.FindStringSubmatch(found)[1]
		value, known := values[name]
		if !known {
			wrong("this test does not know what ${{ %s }} is there", name)
		}
		return value
	})
}

var versionTag = regexp.MustCompile(`^refs/tags/v((\d+)\.(\d+)\.\d+(-[\w.]+)?)$`)

// namesFor is what docker/metadata-action makes of its images and tags: each
// image with each tag. A semver tag comes only from a version tag; the version
// is the first of those, and "latest" without one.
func namesFor(images, tags, ref string, wrong func(string, ...any)) (made publication) {
	var endings []string
	made.version = "latest" // when there is no version tag
	for _, line := range strings.Split(tags, "\n") {
		line = strings.TrimSpace(line)
		version := versionTag.FindStringSubmatch(ref)
		switch {
		case line == "":
		case strings.HasPrefix(line, "type=semver,pattern="):
			if version != nil {
				pattern := strings.TrimPrefix(line, "type=semver,pattern=")
				ending := strings.NewReplacer("{{version}}", version[1], "{{major}}", version[2], "{{minor}}", version[3]).Replace(pattern)
				if version[4] != "" {
					ending = version[1] // a version before the release has only its whole name
				}
				if strings.ContainsAny(ending, "{},=") {
					wrong("this test does not know the tag %q", line)
				}
				if len(endings) == 0 || endings[0] == "latest" {
					made.version = ending
				}
				endings = append(endings, ending)
				if version[4] == "" {
					endings = append(endings, "latest") // the action adds it itself for a version
				}
			}
		case line == "type=raw,value=latest":
			endings = append(endings, "latest")
		default:
			wrong("this test does not know the tag %q", line)
		}
	}
	for _, image := range strings.Split(images, "\n") {
		image = strings.TrimSpace(image)
		if image == "" {
			continue
		}
		if strings.ContainsAny(image, ",= ") {
			wrong("this test does not know the image %q", image)
		}
		for _, ending := range endings {
			made.names = append(made.names, strings.ToLower(image)+":"+ending)
		}
	}
	return
}

// TestAReleaseHasBothNames is GRD-R7, GRD-AC13 and GRD-D11: one build, named
// with the version, its short form and "latest" under the new image name and
// under the old one, before and after the repository is renamed, and also when
// a version is published by hand.
func TestAReleaseHasBothNames(t *testing.T) {
	t.Parallel()
	workflow := contentOf(t, publishing)
	others := otherWorkflows(t)

	for _, event := range []string{"push", "workflow_dispatch"} {
		for _, repository := range []string{"barancezayirli/dsforms", "barancezayirli/formward"} {
			for tag, endings := range map[string][]string{
				"v2.0.0":   {"2.0.0", "2.0", "latest"},
				"v2.10.13": {"2.10.13", "2.10", "latest"},
				// Whoever follows "latest" gets no version that is still tried out.
				"v3.0.0-rc.1": {"3.0.0-rc.1"},
			} {
				t.Run(fmt.Sprintf("GRD-R7 GRD-AC13 %s of %s in %s", event, tag, repository), func(t *testing.T) {
					t.Parallel()
					made, problems := followRelease(workflow, others, workflowRun{event, "refs/tags/" + tag, repository})
					for _, problem := range problems {
						t.Error("GRD-R7 " + problem)
					}
					var want []string
					for _, ending := range endings {
						want = append(want, oldImage+":"+ending, newImage+":"+ending)
					}
					if slices.Sort(want); !slices.Equal(made.names, want) {
						t.Errorf("GRD-R7 it publishes\n%s\nwant\n%s", strings.Join(made.names, "\n"), strings.Join(want, "\n"))
					}
					if made.version != endings[0] {
						t.Errorf("GRD-AC13 the program says it is %q, want %q", made.version, endings[0])
					}
				})
			}
		}
	}

	t.Run("GRD-R7 neither name is ahead of the other, wherever it is started from", func(t *testing.T) {
		t.Parallel()
		made, _ := followRelease(workflow, others, workflowRun{"workflow_dispatch", "refs/heads/main", "barancezayirli/formward"})
		under := func(image string) (endings []string) {
			for _, name := range made.names {
				if ending, ok := strings.CutPrefix(name, image+":"); ok {
					endings = append(endings, ending)
				}
			}
			return
		}
		if a, b := under(newImage), under(oldImage); !slices.Equal(a, b) {
			t.Errorf("started by hand on main, the new name has %q and the old one %q", a, b)
		}
	})
}

// otherWorkflows are the texts of the workflows beside the publishing one.
func otherWorkflows(t *testing.T) (texts []string) {
	t.Helper()
	files, err := filepath.Glob(".github/workflows/*.y*ml")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if file != filepath.FromSlash(publishing) {
			texts = append(texts, contentOf(t, file))
		}
	}
	if len(texts) == 0 {
		t.Fatal("found no other workflow, and there are at least the tests")
	}
	return texts
}

// goodRelease is one way to do it right, for the test of the test.
const goodRelease = `
on:
  push:
    tags: ["v*"]
  workflow_dispatch:
env:
  OWNER: ghcr.io/${{ github.repository_owner }}
jobs:
  publish:
    runs-on: ubuntu-latest
    permissions:
      packages: write
    steps:
      - uses: actions/checkout@v4
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          password: ${{ secrets.GITHUB_TOKEN }}
      - uses: docker/metadata-action@v5
        id: names
        with:
          images: |
            ${{ env.OWNER }}/formward
            ${{ env.OWNER }}/dsforms
          tags: |
            type=semver,pattern={{version}}
            type=semver,pattern={{major}}.{{minor}}
            type=raw,value=latest
      - uses: docker/build-push-action@v6
        with:
          push: true
          tags: ${{ steps.names.outputs.tags }}
          build-args: |
            VERSION=${{ steps.names.outputs.version }}
`

// TestAReleaseThatIsWrongIsSeen breaks a good workflow in each way that matters.
func TestAReleaseThatIsWrongIsSeen(t *testing.T) {
	t.Parallel()
	start := workflowRun{"workflow_dispatch", "refs/tags/v2.0.0", "barancezayirli/formward"}
	good, problems := followRelease(goodRelease, nil, start)
	if len(good.names) != 6 || good.version != "2.0.0" || len(problems) > 0 {
		t.Fatalf("a good workflow is read as %+v, with %q", good, problems)
	}
	for what, change := range map[string][2]string{
		"one name only":                     {"            ${{ env.OWNER }}/dsforms\n", ""},
		"a name of the repository":          {"${{ env.OWNER }}/dsforms", "ghcr.io/${{ github.repository }}"},
		"a misspelled name":                 {"/dsforms", "/dsform"},
		"another registry":                  {"ghcr.io/${{", "docker.io/${{"},
		"no short form":                     {"            type=semver,pattern={{major}}.{{minor}}\n", ""},
		"no version":                        {"            type=semver,pattern={{version}}\n", ""},
		"a failed build that is let pass":   {"      - uses: docker/build-push-action@v6\n", "      - uses: docker/build-push-action@v6\n        continue-on-error: true\n"},
		"a failed job that is let pass":     {"    runs-on: ubuntu-latest\n", "    runs-on: ubuntu-latest\n    continue-on-error: true\n"},
		"a build that runs for one event":   {"      - uses: docker/build-push-action@v6\n", "      - uses: docker/build-push-action@v6\n        if: github.event_name == 'push'\n"},
		"a job that runs for one event":     {"    runs-on: ubuntu-latest\n", "    runs-on: ubuntu-latest\n    if: github.event_name == 'push'\n"},
		"a second build":                    {"      - uses: actions/checkout@v4\n", "      - uses: actions/checkout@v4\n      - run: docker build -t x .\n"},
		"a build for each name":             {"    runs-on: ubuntu-latest\n", "    runs-on: ubuntu-latest\n    strategy:\n      matrix:\n        name: [formward, dsforms]\n"},
		"nothing pushed":                    {"push: true", "push: false"},
		"no right to write":                 {"packages: write", "packages: read"},
		"nobody signed in":                  {"registry: ghcr.io", "registry: docker.io"},
		"not to be started by hand":         {"  workflow_dispatch:\n", ""},
		"the version left out":              {"VERSION=${{ steps.names.outputs.version }}", "OTHER=1"},
		"names from a step that is not one": {"steps.names.outputs.tags", "steps.name.outputs.tags"},
		"a rule nobody has read":            {"type=raw,value=latest", "type=raw,value=latest,enable=false"},
	} {
		text := strings.Replace(goodRelease, change[0], change[1], 1)
		if text == goodRelease {
			t.Fatalf("%s: nothing was changed", what)
		}
		if made, problems := followRelease(text, nil, start); len(problems) == 0 && slices.Equal(made.names, good.names) && made.version == good.version {
			t.Errorf("%s: not seen", what)
		}
	}
	if _, problems := followRelease(goodRelease, []string{"      - run: docker buildx build ."}, start); len(problems) == 0 {
		t.Error("a build in another workflow: not seen")
	}
	if _, problems := followRelease(strings.Replace(goodRelease, `["v*"]`, "[stable]", 1), nil, workflowRun{"push", start.ref, start.repository}); len(problems) == 0 {
		t.Error("a version tag that starts nothing: not seen")
	}
}

// TestNoReleaseSendsToAnAddressThatNobodyHas: until the owner has said what the domain is, the address in internal/weekly ends in
// .invalid, which is fine for the tests and for no release. The check reads the source, as it stands at the tag.
func TestNoReleaseSendsToAnAddressThatNobodyHas(t *testing.T) { // LCH-R8, T70
	t.Parallel()
	const check = "scripts/release-address.sh"
	run := func(t *testing.T, args ...string) (string, bool) {
		t.Helper()
		out, err := exec.Command("bash", append([]string{check}, args...)...).CombinedOutput()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return string(out), err == nil
	}
	source := contentOf(t, "internal/weekly/weekly.go")
	line := regexp.MustCompile(`(?m)^const Address = .*$`)
	if n := len(line.FindAllString(source, -1)); n != 1 {
		t.Fatalf("internal/weekly/weekly.go says %d times what the address is, so this tests nothing", n)
	}
	for says, good := range map[string]bool{
		`const Address = "https://formward.example.com" + Path`:           true,
		`const Address = "https://invalid.example.com" + Path`:            true,
		`const Address = "https://formward.invalid" + Path`:               false,
		`const Address = "https://forms.formward.invalid" + Path`:         false,
		`const Address = "https://Formward.INVALID" + Path`:               false,
		`const Address = "https://formward.invalid." + Path`:              false,
		`const Address = "https://formward.invalid:443" + Path`:           false,
		`const Address = "https://formward.invalid/usage/weekly"`:         false,
		`const Address = "" + Path`:                                       false,
		`var address = "https://formward.example.com" + Path // moved on`: false, // it is not found, so nothing is known
	} {
		file := filepath.Join(t.TempDir(), "weekly.go")
		if err := os.WriteFile(file, []byte(line.ReplaceAllLiteralString(source, says)), 0o600); err != nil {
			t.Fatal(err)
		}
		said, passes := run(t, file)
		if passes != good {
			t.Errorf("T70 with %s a release goes on: %v, want %v: %s", says, passes, good, said)
		}
		if !good && !strings.Contains(said, "::error::") {
			t.Errorf("T70 with %s GitHub is shown no reason: %q", says, said)
		}
	}
	if said, passes := run(t); passes == strings.Contains(weekly.Address, ".invalid/") {
		t.Errorf("T70 with %s a release goes on: %v: %s", weekly.Address, passes, said)
	}

	file, err := readYAML(contentOf(t, publishing))
	if err != nil {
		t.Fatal(err)
	}
	for name, job := range yamlAt(file, "jobs").(map[string]any) {
		steps, _ := yamlAt(job, "steps").([]any)
		at := func(is func(step any) bool) int { return slices.IndexFunc(steps, is) }
		checks := at(func(step any) bool {
			return regexp.MustCompile(`(?m)^\s*(?:bash )?(?:\./)?` + regexp.QuoteMeta(check) + `\s*$`).MatchString(yamlText(step, "run"))
		})
		has, signs := at(func(step any) bool { return uses(step, "actions/checkout") }), at(func(step any) bool { return uses(step, "docker/login-action") })
		if checks < 0 || checks < has || checks > signs || yamlAt(steps[max(checks, 0)], "continue-on-error") != nil || yamlAt(steps[max(checks, 0)], "if") != nil {
			t.Errorf("T70 the job %s of %s checks the address in step %d, has the source from step %d and signs in in step %d, want it between them, always", name, publishing, checks, has, signs)
		}
	}
}

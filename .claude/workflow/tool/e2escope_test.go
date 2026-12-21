package main

import "testing"

const scopeConf = "e2e_reach=^(templates|static|internal/(handler|auth))/|^main\\.go$\n" +
	"e2e_all=^e2e/(support/|playwright\\.config\\.ts$)\n" +
	"tooling=^(\\.claude/workflow/|internal/astcheck/|internal/handler/testkit/)\n"

// scopeOf: a repository with the conf and the files, then a branch that changes the given ones; the scope's lines.
func scopeOf(t *testing.T, change map[string]string, remove ...string) string {
	t.Helper()
	r := newRepo(t)
	r.write(".claude/workflow.conf", scopeConf)
	r.write("e2e/table.spec.ts", "one\n")
	r.write("e2e/import.spec.ts", "one\n")
	base := r.commit("base")
	for p, text := range change {
		r.write(p, text)
	}
	for _, p := range remove {
		r.remove(p)
	}
	r.commit("change")
	out, code := r.wf("e2e-scope", "--base", base)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	return out
}

func TestE2EScope(t *testing.T) {
	for name, c := range map[string]struct {
		change map[string]string
		remove []string
		want   string
	}{
		"no page's source":           {map[string]string{"internal/store/a.go": "x", "planning/a.md": "x"}, nil, "none\n"},
		"a unit test":                {map[string]string{"internal/handler/a_test.go": "x"}, nil, "none\n"},
		"a tooling path":             {map[string]string{"internal/handler/testkit/a.go": "x"}, nil, "none\n"},
		"a template":                 {map[string]string{"templates/base.html": "x"}, nil, "all\n"},
		"a handler":                  {map[string]string{"internal/handler/a.go": "x"}, nil, "all\n"},
		"CSS":                        {map[string]string{"static/app.css": "x"}, nil, "all\n"},
		"changed specs alone":        {map[string]string{"e2e/table.spec.ts": "two", "e2e/new.spec.ts": "x"}, nil, "specs\nnew.spec.ts\ntable.spec.ts\n"},
		"a spec and a page's source": {map[string]string{"e2e/table.spec.ts": "two", "static/app.css": "x"}, nil, "all\n"},
		"a removed spec is not run":  {nil, []string{"e2e/import.spec.ts"}, "none\n"},
		"the specs' support":         {map[string]string{"e2e/support/admin.ts": "x", "e2e/table.spec.ts": "two"}, nil, "all\n"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := scopeOf(t, c.change, c.remove...); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestE2EScopeNeedsItsSetting(t *testing.T) {
	r := newRepo(t)
	base := r.git("rev-parse", "HEAD")
	r.want(2, "no e2e_reach=", "e2e-scope", "--base", base)
}

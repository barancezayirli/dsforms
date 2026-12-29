package main

import (
	"go/ast"
	"go/constant"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/astcheck"
)

// nginx refuses a body over 1 MB by itself, with 413 and a page of its own, unless
// client_max_body_size says otherwise. Then a backup can't be restored behind it, and
// a form's post with files is lost before the app sees it.

// largestBody is the most that the program reads of any request, by its own limits.
func largestBody(t *testing.T) (most int64) {
	t.Helper()
	for _, folder := range astcheck.Folders(t, ".") {
		fset, files := astcheck.Package(t, folder)
		var all []*ast.File
		limits := map[ast.Expr]bool{}
		for _, f := range files {
			all = append(all, f)
			ast.Inspect(f, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && len(call.Args) == 3 {
					if to, ok := call.Fun.(*ast.SelectorExpr); ok && to.Sel.Name == "MaxBytesReader" {
						limits[call.Args[2]] = true
					}
				}
				return true
			})
		}
		if len(limits) == 0 {
			continue
		}
		found := astcheck.Types(fset, all...)
		for limit := range limits {
			value := found.Types[limit].Value
			if value == nil {
				t.Fatalf("S4 %s: the limit is no constant, so this can't read it", fset.Position(limit.Pos()))
			}
			size, exact := constant.Int64Val(constant.ToInt(value))
			if !exact {
				t.Fatalf("S4 %s: the limit is %s", fset.Position(limit.Pos()), value)
			}
			most = max(most, size)
		}
	}
	return most
}

var nginxSize = regexp.MustCompile(`(?m)(?:^|[\s;{])client_max_body_size\s+(\d+)([kKmMgG]?)\s*;`)

// takenByNginx is the most that nginx takes for a path, -1 for no limit: what the
// location says, or else the server around it, or else 1 MB.
func takenByNginx(settings, path string) int64 {
	settings = regexp.MustCompile(`(?m)#.*$`).ReplaceAllString(settings, "")
	for _, where := range []string{nginxFor(settings, path), nginxLocation.ReplaceAllString(settings, "")} {
		if m := nginxSize.FindStringSubmatch(where); m != nil {
			size, _ := strconv.ParseInt(m[1], 10, 64)
			if size == 0 {
				return -1
			}
			return size << map[string]int{"": 0, "k": 10, "m": 20, "g": 30}[strings.ToLower(m[2])]
		}
	}
	return 1 << 20
}

func TestNginxLetsThroughWhatTheAppTakes(t *testing.T) { // S4, GRD-R9, ACT-AC39
	t.Parallel()
	needed := largestBody(t)
	if needed < 10<<20 { // what a form's post may have (GRD-AC51)
		t.Fatalf("S4 the largest limit found in the program is %d bytes, so it is not looked for in the right way", needed)
	}
	found := 0
	for _, page := range docPages {
		for _, m := range fence.FindAllStringSubmatch(contentOf(t, page), -1) {
			if !strings.Contains(m[2], "proxy_pass") {
				continue
			}
			found++
			// A copy may have any size for which there is room (ACT-AC39, design §2).
			if taken := takenByNginx(m[2], "/admin/backups/import"); taken != -1 {
				t.Errorf("ACT-AC39 %s: behind this nginx a copy of more than %d MB can't be put back: it needs client_max_body_size 0 there\n%s", page, taken>>20, m[2])
			}
			for _, path := range []string{"/admin/forms/contact/freebie", "/f/contact"} {
				if taken := takenByNginx(m[2], path); taken >= 0 && taken < needed {
					t.Errorf("S4 %s: behind this nginx %s gets %d MB at most, and the app takes %d MB: it needs client_max_body_size\n%s", page, path, taken>>20, needed>>20, m[2])
				}
			}
		}
	}
	if found == 0 {
		t.Error("S4 no settings of nginx are in the guides")
	}
}

func TestTheSizeThatNginxTakes(t *testing.T) { // S4
	t.Parallel()
	const pass = " proxy_pass http://127.0.0.1:8080; "
	for settings, want := range map[string]int64{
		"location / {" + pass + "}":                                                                1 << 20,
		"client_max_body_size 100m; location / {" + pass + "}":                                     100 << 20,
		"location / {" + pass + "client_max_body_size 1G; }":                                       1 << 30,
		"client_max_body_size 1g; location / { client_max_body_size 2048k;" + pass + "}":           2 << 20,
		"location / {" + pass + "} location /mcp { client_max_body_size 100m;" + pass + "}":        1 << 20,
		"location / {" + pass + "} location /admin/backups { client_max_body_size 0;" + pass + "}": -1,
		"# client_max_body_size 100m;\nlocation / {" + pass + "}":                                  1 << 20,
		"client_max_body_size 5000;\n    location / {" + pass + "}":                                5000,
	} {
		if got := takenByNginx(settings, "/admin/backups/import"); got != want {
			t.Errorf("%s\nlets through %d, want %d", settings, got, want)
		}
	}
}

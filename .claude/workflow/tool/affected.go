package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// everything: a change here can reach any package.
var everything = regexp.MustCompile(`^(go\.mod|go\.sum|Makefile)$`)

// The binary embeds the templates and static files from the root package, and internal/handler's tests execute the real
// templates, so a change to one reaches both. Neither shows in an import.
var (
	rootGo   = regexp.MustCompile(`^[^/]+\.go$`)
	pageFile = regexp.MustCompile(`^(templates|static)/`)
)

const pageTests = "internal/handler"

// affected lists the Go packages a branch's change reaches: the changed files' packages and every package that imports
// them, its tests included. A file that isn't Go (a template, a query, a migration, test data) belongs to the nearest
// folder above it with Go files. No package is "./...": a deleted package, or a change that can reach any.
func affected(root, base string) ([]string, error) {
	files, err := changed(root, base)
	if err != nil {
		return nil, err
	}
	var inSource []string
	for _, f := range files {
		if everything.MatchString(f) {
			return []string{"./..."}, nil
		}
		if strings.HasPrefix(f, "internal/") || pageFile.MatchString(f) || rootGo.MatchString(f) {
			inSource = append(inSource, f)
		}
	}
	if len(inSource) == 0 {
		return nil, nil
	}
	pkgs, err := listPackages(root)
	if err != nil {
		return nil, err
	}
	byDir := map[string]string{}
	for _, p := range pkgs {
		rel, err := filepath.Rel(root, p.Dir)
		if err != nil {
			return nil, err
		}
		byDir[filepath.ToSlash(rel)] = p.ImportPath
	}
	hit := map[string]bool{}
	for _, f := range inSource {
		if pageFile.MatchString(f) {
			for _, d := range []string{".", pageTests} {
				if byDir[d] == "" {
					return []string{"./..."}, nil
				}
				hit[byDir[d]] = true
			}
			continue
		}
		dir := filepath.ToSlash(filepath.Dir(f))
		inRoot := dir == "."
		for byDir[dir] == "" && dir != "." {
			dir = filepath.ToSlash(filepath.Dir(dir))
		}
		if byDir[dir] == "" || dir == "." && !inRoot {
			return []string{"./..."}, nil // a folder with no package left above it
		}
		hit[byDir[dir]] = true
		// A deleted Go file's package may be gone: its importers no longer name it, so check everything.
		if _, err := os.Stat(filepath.Join(root, f)); err != nil && strings.HasSuffix(f, ".go") && byDir[filepath.ToSlash(filepath.Dir(f))] == "" {
			return []string{"./..."}, nil
		}
	}
	for grew := true; grew; {
		grew = false
		for _, p := range pkgs {
			if hit[p.ImportPath] {
				continue
			}
			for _, i := range p.imports() {
				if hit[i] {
					hit[p.ImportPath], grew = true, true
					break
				}
			}
		}
	}
	var out []string
	for p := range hit {
		out = append(out, p)
	}
	sort.Strings(out)
	return out, nil
}

type goPackage struct {
	Dir, ImportPath                    string
	Imports, TestImports, XTestImports []string
}

func (p goPackage) imports() []string {
	return append(append(append([]string{}, p.Imports...), p.TestImports...), p.XTestImports...)
}

func listPackages(root string) ([]goPackage, error) {
	cmd := exec.Command("go", "list", "-e", "-json=Dir,ImportPath,Imports,TestImports,XTestImports", "./...")
	cmd.Dir = root
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %s", strings.TrimSpace(stderr.String()))
	}
	var pkgs []goPackage
	dec := json.NewDecoder(bytes.NewReader(out))
	for {
		var p goPackage
		if err := dec.Decode(&p); errors.Is(err, io.EOF) {
			return pkgs, nil
		} else if err != nil {
			return nil, err
		}
		pkgs = append(pkgs, p)
	}
}

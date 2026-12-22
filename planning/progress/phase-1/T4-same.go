//go:build ignore

// Shows that T4 moved code and changed none. From the repository's root:
//
//	go run planning/progress/phase-1/T4-same.go <base> <head>
//
// For internal/store and internal/handler, tests aside, it cuts every file of
// both commits into its top-level declarations (each with its comments, a
// group in brackets as one), its comments between them, and its imports, and
// compares the two lists without the file names. Exit 0: the same. 1: it
// prints what only one side has. 2: it could not tell.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strings"
)

func main() {
	if len(os.Args) != 3 {
		stop("usage: go run T4-same.go <base> <head>")
	}
	differ := false
	for _, dir := range []string{"internal/store", "internal/handler"} {
		before, after := pieces(os.Args[1], dir), pieces(os.Args[2], dir)
		var keys []string
		for k := range before {
			keys = append(keys, k)
		}
		for k := range after {
			if before[k] == nil {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		n, bad := 0, 0
		for _, k := range keys {
			b, a := before[k], after[k]
			n += len(b)
			// Every file has its own imports, so only the set of them counts.
			if len(a) == len(b) || strings.HasPrefix(k, "import ") && a != nil && b != nil {
				continue
			}
			bad++
			fmt.Printf("%s: %d before %v, %d after %v:\n%s\n\n", dir, len(b), b, len(a), a, k)
		}
		if n == 0 {
			stop("nothing found in " + dir)
		}
		fmt.Printf("%s: %d pieces before, %d differ\n", dir, n, bad)
		differ = differ || bad > 0
	}
	if differ {
		os.Exit(1)
	}
}

// pieces maps the text of each piece of the package to the files that hold it.
func pieces(rev, dir string) map[string][]string {
	out := map[string][]string{}
	pathOf := map[string]string{}
	for _, name := range strings.Fields(git("ls-tree", "--name-only", rev, dir+"/")) {
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		src := []byte(git("show", rev+":"+name))
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
		if err != nil {
			stop(err.Error())
		}
		at := func(p token.Pos) int { return fset.Position(p).Offset }
		rest := bytes.Clone(src)
		take := func(from, to int) string {
			for i := from; i < to; i++ {
				rest[i] = ' '
			}
			return string(src[from:to])
		}
		add := func(text string) { out[text] = append(out[text], path.Base(name)) }

		take(at(f.Package), at(f.Name.End()))
		type span struct{ from, to int }
		var decls []span
		for _, d := range f.Decls {
			var doc *ast.CommentGroup
			switch d := d.(type) {
			case *ast.FuncDecl:
				doc = d.Doc
			case *ast.GenDecl:
				if d.Tok == token.IMPORT {
					for _, s := range d.Specs {
						i := s.(*ast.ImportSpec)
						text := take(at(i.Pos()), at(i.End()))
						add("import " + text)
						local := localName(i)
						if was, ok := pathOf[local]; ok && was != i.Path.Value && local != "_" {
							stop(fmt.Sprintf("%s at %s: %s is both %s and %s, so the same text can mean two things",
								dir, rev, local, was, i.Path.Value))
						}
						pathOf[local] = i.Path.Value
					}
					take(at(d.Pos()), at(d.Pos())+len("import"))
					if d.Lparen.IsValid() {
						take(at(d.Lparen), at(d.Lparen)+1)
						take(at(d.Rparen), at(d.Rparen)+1)
					}
					continue
				}
				doc = d.Doc
			}
			s := span{at(d.Pos()), at(d.End())}
			if doc != nil {
				s.from = at(doc.Pos())
			}
			for _, c := range f.Comments { // one that ends the declaration's last line
				if at(c.Pos()) >= s.to && fset.Position(c.Pos()).Line == fset.Position(d.End()).Line {
					s.to = at(c.End())
				}
			}
			decls = append(decls, s)
			add(take(s.from, s.to))
		}
	comments:
		for _, c := range f.Comments {
			for _, s := range decls {
				if at(c.Pos()) >= s.from && at(c.End()) <= s.to {
					continue comments
				}
			}
			kind := ""
			if c == f.Doc {
				kind = "package comment\n"
			}
			add(kind + take(at(c.Pos()), at(c.End())))
		}
		if left := bytes.TrimSpace(rest); len(left) > 0 {
			stop(fmt.Sprintf("%s at %s holds text that is in no piece: %q", name, rev, left))
		}
	}
	return out
}

func localName(i *ast.ImportSpec) string {
	if i.Name != nil {
		return i.Name.Name
	}
	p := strings.Trim(i.Path.Value, `"`)
	if regexp.MustCompile(`^v[0-9]+$`).MatchString(path.Base(p)) {
		p = path.Dir(p)
	}
	return path.Base(p)
}

func git(args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		stop("git " + strings.Join(args, " ") + ": " + err.Error())
	}
	return string(out)
}

func stop(why string) {
	fmt.Fprintln(os.Stderr, why)
	os.Exit(2)
}

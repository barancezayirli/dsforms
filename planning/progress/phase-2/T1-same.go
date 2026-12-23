//go:build ignore

// Shows that T1 moved code and tests and changed neither. From the repository's root:
//
//	go run planning/progress/phase-2/T1-same.go [-but name]... <base> <head> [new=old]...
//
// It cuts every Go file of both commits into its top-level declarations (each with its
// comments, a group in brackets as one, a text of SQL at its empty lines), the comments
// between them, and its imports, and compares the two lists. internal/store, dbconn and
// access count as one place, their tests as another; every other folder is held to itself.
//
// No difference: spaces and line ends between words; "store.", "dbconn." or "access." in
// front of a word, in code, in comments and in what a test says; an import of one of
// the three.
//
// A word that has another name now is said, and used up, or it is refused:
//
//	access.People=Store   People in access, and access.People elsewhere, was Store
//	.CopyFrom=copyFrom    a field or method, everywhere; the new word was nowhere before
//
// -but names a declaration that is meant to differ. It is still printed: the lines that
// only one side has. One that does not differ is refused.
//
// Exit 0: the same. 1: it prints what is not. 2: it could not tell.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"maps"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const ours = "github.com/barancezayirli/formward/internal/"

var three = []string{"store", "dbconn", "access"}

// rename is one new=old: in is the package, or "" for a field or method.
type rename struct {
	in, now, was string
	used         int
}

// piece is one cut of a file. words is its text without the line ends between words.
type piece struct{ name, text, words, file string }

// side is what one commit holds, by place.
type side struct {
	pieces   map[string][]piece
	words    map[string]bool     // every identifier in the three packages
	declared map[string][]string // each top-level name of their code, and the packages that have it
}

func main() {
	var but, args []string
	for rest := os.Args[1:]; len(rest) > 0; rest = rest[1:] {
		if rest[0] == "-but" && len(rest) > 1 {
			rest = rest[1:]
			but = append(but, rest[0])
			continue
		}
		args = append(args, rest[0])
	}
	if len(args) < 2 {
		stop("usage: go run T1-same.go [-but name]... <base> <head> [new=old]...")
	}
	var renames []*rename
	for _, arg := range args[2:] {
		now, was, ok := strings.Cut(arg, "=")
		in, name, dot := strings.Cut(now, ".")
		if !ok || !dot || name == "" || was == "" || in != "" && !slices.Contains(three, in) {
			stop(arg + " is no package.New=old and no .New=old")
		}
		for _, r := range renames {
			if r.in == in && (r.was == was || r.now == name) {
				stop(arg + ": one word for two, or two for one")
			}
		}
		renames = append(renames, &rename{in: in, now: name, was: was})
	}

	before, after := read(args[0], nil), read(args[1], renames)
	for _, r := range renames {
		switch {
		case !before.words[r.was]:
			stop(r.was + " was no word before")
		case r.used == 0:
			stop(r.now + " is nowhere, so it is no new name for " + r.was)
		case r.in == "" && before.words[r.now]:
			stop(r.now + " was a word before too, so this could hide a change: name the declarations with -but")
		}
		fmt.Printf("%s.%s was %s: %d times\n", r.in, r.now, r.was, r.used)
	}

	bad := 0
	for name, in := range after.declared {
		if len(in) > 1 && len(before.declared[name]) < 2 && !slices.Contains(but, name) {
			bad++
			fmt.Printf("%s is in %v, so without the package's name it can mean two things\n", name, in)
		}
	}
	meant := map[string]bool{}
	places := map[string]bool{}
	for place := range before.pieces {
		places[place] = true
	}
	for place := range after.pieces {
		places[place] = true
	}
	for _, place := range slices.Sorted(maps.Keys(places)) {
		lost, added := compare(before.pieces[place], after.pieces[place])
		var names []string
		for _, p := range slices.Concat(lost, added) {
			names = append(names, p.name)
		}
		slices.Sort(names)
		differ := 0
		for _, name := range slices.Compact(names) {
			say := "NOT THE SAME"
			if slices.Contains(but, name) {
				say, meant[name] = "meant to differ", true
			} else {
				differ++
			}
			was, now := named(lost, name), named(added, name)
			fmt.Printf("\n%s: %s, %s (before %s, after %s)\n", place, name, say, filesOf(was), filesOf(now))
			show("-", linesBut(was, now))
			show("+", linesBut(now, was))
		}
		bad += differ
		if strings.HasPrefix(place, "the three") || differ > 0 {
			fmt.Printf("\n%s: %d pieces before, %d after, %d differ\n", place, len(before.pieces[place]), len(after.pieces[place]), differ)
		}
	}
	for _, name := range but {
		if !meant[name] && len(after.declared[name]) < 2 {
			stop(name + " was to differ and does not")
		}
	}
	fmt.Printf("%d places compared\n", len(places))
	if bad > 0 {
		os.Exit(1)
	}
}

// compare takes out what both have, and returns what is left of each.
func compare(before, after []piece) (lost, added []piece) {
	count := map[string]int{}
	for _, p := range after {
		count[p.words]++
	}
	for _, p := range before {
		if count[p.words] > 0 {
			// Every file has its own imports, so only the set of them counts.
			if !strings.HasPrefix(p.name, "import ") {
				count[p.words]--
			}
			continue
		}
		lost = append(lost, p)
	}
	clear(count)
	for _, p := range before {
		count[p.words]++
	}
	for _, p := range after {
		if count[p.words] > 0 {
			if !strings.HasPrefix(p.name, "import ") {
				count[p.words]--
			}
			continue
		}
		added = append(added, p)
	}
	return lost, added
}

func named(all []piece, name string) (out []piece) {
	for _, p := range all {
		if p.name == name {
			out = append(out, p)
		}
	}
	return out
}

func filesOf(all []piece) []string {
	var out []string
	for _, p := range all {
		out = append(out, p.file)
	}
	return out
}

// linesBut are the lines of some pieces that the others don't have.
func linesBut(all, but []piece) (out []string) {
	count := map[string]int{}
	for _, p := range but {
		for line := range strings.Lines(p.text) {
			count[strings.TrimSpace(line)]++
		}
	}
	for _, p := range all {
		for line := range strings.Lines(p.text) {
			line = strings.TrimSpace(line)
			if count[line]--; count[line] < 0 && line != "" {
				out = append(out, line)
			}
		}
	}
	return out
}

func show(sign string, lines []string) {
	for _, line := range lines {
		fmt.Println("   ", sign, line)
	}
}

// read cuts every Go file of a commit.
func read(rev string, renames []*rename) side {
	out := side{pieces: map[string][]piece{}, words: map[string]bool{}, declared: map[string][]string{}}
	pathOf := map[string]string{}
	for _, name := range strings.Split(git("ls-tree", "-r", "-z", "--name-only", rev), "\x00") {
		if !strings.HasSuffix(name, ".go") || strings.HasPrefix(name, "planning/") || strings.HasPrefix(name, ".") {
			continue
		}
		dir := path.Dir(name)
		pkg := strings.TrimPrefix(dir, "internal/")
		if !slices.Contains(three, pkg) || pkg == dir {
			pkg = ""
		}
		place := dir
		if pkg != "" {
			place = "the three packages"
		}
		if strings.HasSuffix(name, "_test.go") {
			place += ", tests"
		}
		cut(rev, name, pkg, place, renames, &out, pathOf)
	}
	if len(out.pieces["the three packages"]) == 0 {
		stop("nothing found in internal/store at " + rev)
	}
	return out
}

// cut adds the pieces of one file. pkg is which of the three it is in, or "".
func cut(rev, name, pkg, place string, renames []*rename, out *side, pathOf map[string]string) {
	src := []byte(git("show", rev+":"+name))
	isTest := strings.HasSuffix(name, "_test.go")
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, name, src, parser.ParseComments)
	if err != nil {
		stop(err.Error())
	}
	at := func(p token.Pos) int { return fset.Position(p).Offset }

	// Where a word stands behind the name of one of the three, by the word's offset.
	imported := map[string]string{}
	for _, i := range f.Imports {
		p, err := strconv.Unquote(i.Path.Value)
		if err != nil {
			stop(err.Error())
		}
		if of, ok := strings.CutPrefix(p, ours); ok && slices.Contains(three, of) {
			imported[localName(i)] = of
		}
	}
	behind, skip := map[int]string{}, map[int]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok {
			// One that is declared in the file is a variable of the same name.
			if id, ok := sel.X.(*ast.Ident); ok && id.Obj == nil && imported[id.Name] != "" {
				behind[at(sel.Sel.Pos())] = imported[id.Name]
				skip[at(id.Pos())] = true
			}
		}
		return true
	})

	rest := bytes.Clone(src)
	take := func(from, to int) string {
		text := canonical(src, from, to, pkg, behind, skip, renames, out, isTest)
		for i := from; i < to; i++ {
			rest[i] = ' '
		}
		return text
	}
	add := func(called, text string) {
		words := strings.ReplaceAll(strings.ReplaceAll(text, lineEnd, " "), "\x00", "")
		text = strings.ReplaceAll(strings.ReplaceAll(text, lineEnd, "\n"), "\x00", "")
		called = strings.ReplaceAll(called, "\x00", "")
		out.pieces[place] = append(out.pieces[place], piece{called, text, words, name})
	}

	take(at(f.Package), at(f.Name.End()))
	type span struct{ from, to int }
	var decls []span
	for _, d := range f.Decls {
		called, doc := "", (*ast.CommentGroup)(nil)
		switch d := d.(type) {
		case *ast.FuncDecl:
			doc, called = d.Doc, d.Name.Name
			called = wasCalled(called, pkg, renames)
			if d.Recv == nil && called != "init" && called != "_" && pkg != "" && !isTest {
				out.declare(called, pkg)
			}
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				for _, s := range d.Specs {
					i := s.(*ast.ImportSpec)
					text := string(src[at(i.Pos()):at(i.End())])
					local := localName(i)
					if was, ok := pathOf[place+" "+local]; ok && was != i.Path.Value && local != "_" && pkg != "" {
						stop(fmt.Sprintf("at %s: %s is both %s and %s, so the same text can mean two things", rev, local, was, i.Path.Value))
					}
					pathOf[place+" "+local] = i.Path.Value
					if imported[local] == "" {
						add("import "+text, text)
					}
					for j := at(i.Pos()); j < at(i.End()); j++ {
						rest[j] = ' '
					}
				}
				for j := at(d.Pos()); j < at(d.Pos())+len("import"); j++ {
					rest[j] = ' '
				}
				if d.Lparen.IsValid() {
					rest[at(d.Lparen)], rest[at(d.Rparen)] = ' ', ' '
				}
				continue
			}
			doc = d.Doc
			for _, s := range d.Specs {
				var ids []*ast.Ident
				switch s := s.(type) {
				case *ast.TypeSpec:
					ids = []*ast.Ident{s.Name}
				case *ast.ValueSpec:
					ids = s.Names
				}
				for _, id := range ids {
					if called == "" {
						called = wasCalled(id.Name, pkg, renames)
					}
					if id.Name != "_" && pkg != "" && !isTest {
						out.declare(id.Name, pkg)
					}
				}
			}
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
		text := take(s.from, s.to)
		if _, gen := d.(*ast.GenDecl); gen && strings.Contains(text, "`") && strings.Contains(text, "CREATE TABLE") {
			for part := range strings.SplitSeq(text, "\n\n") {
				if part = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(part), "`")); part != "" {
					// The first table stands behind the name of the text.
					if head, first, ok := strings.Cut(part, "`\n"); ok && head != "" {
						add(called, head+"`")
						part = first
					}
					first, _, _ := strings.Cut(part, "\n")
					add("SQL "+first, part)
				}
			}
			continue
		}
		add(called, text)
	}
comments:
	for _, c := range f.Comments {
		for _, s := range decls {
			if at(c.Pos()) >= s.from && at(c.End()) <= s.to {
				continue comments
			}
		}
		text := take(at(c.Pos()), at(c.End()))
		first, _, _ := strings.Cut(text, "\n")
		if c == f.Doc {
			first = "package comment " + first
		}
		add(first, text)
	}
	if left := bytes.TrimSpace(rest); len(left) > 0 {
		stop(fmt.Sprintf("%s at %s holds text that is in no piece: %q", name, rev, left))
	}
}

func (s *side) declare(name, pkg string) {
	if !slices.Contains(s.declared[name], pkg) {
		s.declared[name] = append(s.declared[name], pkg)
	}
}

// lineEnd stands between two words where a line ends, so that it is told from the end
// of a line inside a text or a comment.
const lineEnd = "\x00\n"

// canonical is a part of a file, word by word, with one space between two of them.
func canonical(src []byte, from, to int, pkg string, behind map[int]string, skip map[int]bool, renames []*rename, out *side, isTest bool) string {
	var s scanner.Scanner
	fset := token.NewFileSet()
	file := fset.AddFile("part", -1, to-from)
	s.Init(file, src[from:to], nil, scanner.ScanComments)
	var b strings.Builder
	last, dot, dropped := from, false, false
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			return b.String()
		}
		if tok == token.SEMICOLON && lit != ";" { // the end of a line
			continue
		}
		where := from + file.Offset(pos)
		if skip[where] { // the package's name, and the dot behind it
			dropped = true
			continue
		}
		if dropped && tok == token.PERIOD {
			dropped = false
			continue
		}
		word := lit
		switch {
		case tok == token.IDENT:
			if pkg != "" || behind[where] != "" {
				out.words[lit] = true
			}
			word = renamed(lit, pkg, behind[where], dot, renames)
		case tok == token.COMMENT:
			word = comment(strings.TrimRight(lit, "\r\n"), pkg, renames)
		case tok == token.STRING && isTest: // what a test says when it fails
			word = qualified.ReplaceAllString(lit, "$2")
		case !tok.IsLiteral() && !tok.IsKeyword():
			word = tok.String()
		}
		if b.Len() > 0 {
			if bytes.Contains(src[last:where], []byte("\n")) {
				b.WriteString(lineEnd)
			} else {
				b.WriteString(" ")
			}
		}
		b.WriteString(word)
		dot = tok == token.PERIOD
		length := len(lit)
		if length == 0 {
			length = len(tok.String())
		}
		last = where + length
	}
}

// wasCalled is renamed for the name of a declaration, which is not counted twice.
func wasCalled(name, pkg string, renames []*rename) string {
	for _, r := range renames {
		if pkg != "" && r.now == name && (r.in == "" || r.in == pkg) {
			return r.was
		}
	}
	return name
}

// renamed is what a word was called before.
func renamed(word, pkg, behind string, dot bool, renames []*rename) string {
	for _, r := range renames {
		if r.now == word && (r.in == "" && (pkg != "" || dot) || r.in != "" && (behind == r.in || behind == "" && !dot && pkg == r.in)) {
			r.used++
			return r.was
		}
	}
	return word
}

var qualified = regexp.MustCompile(`\b(store|dbconn|access)\.([A-Za-z])`)

// comment is a comment with the words of before.
func comment(text, pkg string, renames []*rename) string {
	for _, r := range renames {
		word := `\b` + regexp.QuoteMeta(r.now) + `\b`
		switch {
		case r.in != "" && r.in != pkg:
			word = `\b` + r.in + `\.` + regexp.QuoteMeta(r.now) + `\b`
		case r.in == "" && pkg == "":
			continue
		}
		text = regexp.MustCompile(word).ReplaceAllLiteralString(text, r.was)
	}
	return qualified.ReplaceAllString(text, "$2")
}

func localName(i *ast.ImportSpec) string {
	if i.Name != nil {
		return i.Name.Name
	}
	p := strings.Trim(i.Path.Value, "`\"")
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

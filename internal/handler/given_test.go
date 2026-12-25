package handler

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestAPageIsGivenNothingThatItDoesNotShow: a field that no template and no code reads is a
// sentence that somebody meant to say.
func TestAPageIsGivenNothingThatItDoesNotShow(t *testing.T) { // M5
	t.Parallel()
	var reads strings.Builder
	for _, pattern := range []string{"../../templates/*.html", "*.go", "../hosted/*.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatalf("no file is %s: %v", pattern, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			text, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			reads.Write(text)
		}
	}
	read := map[string]bool{}
	for _, m := range regexp.MustCompile(`\.(\w+)\b`).FindAllStringSubmatch(reads.String(), -1) {
		read[m[1]] = true
	}
	fields := 0
	for _, name := range []string{"admin_people.go", "auth_pages.go"} {
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			one, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			if of, ok := one.Type.(*ast.StructType); ok {
				for _, field := range of.Fields.List {
					for _, is := range field.Names {
						if fields++; !read[is.Name] {
							t.Errorf("M5 %s.%s is read by no template and by no page", one.Name, is.Name)
						}
					}
				}
			}
			return true
		})
	}
	if fields < 40 {
		t.Errorf("%d fields were looked at: this test looks past them", fields)
	}
}

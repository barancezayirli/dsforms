package main

import "testing"

func TestSensitiveDirs(t *testing.T) {
	r := newRepo(t)
	r.want(2, "no sensitive= line", "sensitive-dirs")
	r.write(".claude/workflow.conf", "# c\nsensitive=(^|/)internal/guard/|/migrations/\n")
	r.write("internal/people/a.go", "x")
	r.write("internal/guard/g.go", "x")
	r.write("internal/guard/internal/h.go", "x")
	r.write("internal/people/migrations/1.sql", "x")
	r.commit("files")
	r.want(0, "internal/guard\ninternal/guard/internal\ninternal/people/migrations", "sensitive-dirs")
}

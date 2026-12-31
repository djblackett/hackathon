// Package puretest helps tests that keep a package free of files, processes
// and network.
package puretest

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Imports calls f with everything that the package in this folder imports
// outside its tests.
func Imports(t *testing.T, f func(file, path string)) {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		n++
		x, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range x.Imports {
			f(name, strings.Trim(i.Path.Value, `"`))
		}
	}
	if n == 0 {
		t.Fatal("no source was checked")
	}
}

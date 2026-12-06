// Build a static declaration dependency closure of Builder's deterministic public API.
package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/build"
	"go/format"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func main() {
	if len(os.Args) != 3 {
		panic("usage: extractor input output")
	}
	src, out := os.Args[1], os.Args[2]
	fs := token.NewFileSet()
	entries, e := os.ReadDir(src)
	must(e)
	files := map[string]*ast.File{}
	var list []*ast.File
	for _, ent := range entries {
		n := ent.Name()
		if ent.IsDir() || !strings.HasSuffix(n, ".go") {
			continue
		}
		ok, e := build.Default.MatchFile(src, n)
		must(e)
		if !ok {
			continue
		}
		f, e := parser.ParseFile(fs, filepath.Join(src, n), nil, parser.ParseComments)
		must(e)
		files[n] = f
		list = append(list, f)
	}
	info := &types.Info{Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	cfg := types.Config{Importer: importer.Default()}
	pkg, e := cfg.Check("builder", fs, list, info)
	must(e)
	owner := map[types.Object]ast.Decl{}
	declared := map[ast.Decl]string{}
	for n, f := range files {
		for _, d := range f.Decls {
			declared[d] = n
			switch q := d.(type) {
			case *ast.FuncDecl:
				owner[info.Defs[q.Name]] = d
			case *ast.GenDecl:
				if q.Tok == token.IMPORT {
					continue
				}
				for _, s := range q.Specs {
					switch z := s.(type) {
					case *ast.TypeSpec:
						owner[info.Defs[z.Name]] = d
					case *ast.ValueSpec:
						for _, id := range z.Names {
							owner[info.Defs[id]] = d
						}
					}
				}
			}
		}
	}
	// Replace only the UI/session state. Keep classifier and package replay algorithms unchanged.
	roots := []string{"App", "Health", "Progress", "NewApp", "ParseGGUF", "AnalyzeDeterministic", "analyzeDeterministicProfile", "ReplayOModel", "ReplayOModelWithExpectedSHA"}
	want := map[string]bool{}
	for _, r := range roots {
		want[r] = true
	}
	selected := map[ast.Decl]bool{}
	var visit func(ast.Decl)
	visit = func(d ast.Decl) {
		if d == nil || selected[d] {
			return
		}
		selected[d] = true
		ast.Inspect(d, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				obj := info.Uses[id]
				if obj != nil && obj.Pkg() == pkg {
					visit(owner[obj])
				}
			}
			return true
		})
	}
	// Drop the App.Advisor field before traversing; no advisor is used by these APIs.
	for d := range declared {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.TYPE {
			continue
		}
		for _, s := range g.Specs {
			t := s.(*ast.TypeSpec)
			if t.Name.Name == "App" {
				st := t.Type.(*ast.StructType)
				var fields []*ast.Field
				for _, f := range st.Fields.List {
					if len(f.Names) > 0 && f.Names[0].Name == "Advisor" {
						continue
					}
					fields = append(fields, f)
				}
				st.Fields.List = fields
			}
		}
	}
	for obj, d := range owner {
		if obj != nil && want[obj.Name()] && !strings.HasSuffix(declared[d], "_test.go") {
			visit(d)
		}
	}
	// Retain original unit tests whose declaration dependencies are all in the
	// read-only closure, along with their fixture helpers. Never pull production
	// writer/advisor code into the inspection package to satisfy tests.
	prod := map[ast.Decl]bool{}
	for d := range selected {
		prod[d] = true
	}
	var count int
	for obj, d := range owner {
		if obj == nil || !strings.HasPrefix(obj.Name(), "Test") || !strings.HasSuffix(declared[d], "_test.go") {
			continue
		}
		if _, ok := d.(*ast.FuncDecl); !ok {
			continue
		}
		deps := map[ast.Decl]bool{}
		valid := true
		var check func(ast.Decl)
		check = func(d ast.Decl) {
			if d == nil || deps[d] || !valid {
				return
			}
			if prod[d] {
				return
			}
			if !strings.HasSuffix(declared[d], "_test.go") {
				valid = false
				return
			}
			deps[d] = true
			ast.Inspect(d, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					obj := info.Uses[id]
					if obj != nil && obj.Pkg() == pkg {
						check(owner[obj])
					}
				}
				return valid
			})
		}
		check(d)
		if valid {
			for dep := range deps {
				selected[dep] = true
			}
			count++
		}
	}
	fmt.Printf("retained %d upstream test functions\n", count)
	// progress.go is replaced by a quiet real-counter implementation below the extracted layer.
	must(os.MkdirAll(out, 0755))
	var names []string
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f := files[n]
		if n == "progress.go" {
			continue
		}
		var ds []ast.Decl
		uses := map[string]bool{}
		for _, d := range f.Decls {
			if !selected[d] {
				continue
			}
			ds = append(ds, d)
			ast.Inspect(d, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok {
					if p, ok := info.Uses[id].(*types.PkgName); ok {
						uses[p.Imported().Path()] = true
					}
				}
				return true
			})
		}
		if len(ds) == 0 {
			continue
		}
		var b bytes.Buffer
		fmt.Fprintln(&b, "// Extracted from OmniLoom OModel Builder 9.3.6 AI; see UPSTREAM.md.")
		if n == "open_pinned_other.go" || n == "reparse_other.go" || strings.HasSuffix(n, "_other.go") {
			fmt.Fprint(&b, "//go:build !windows\n\n")
		}
		fmt.Fprintln(&b, "package modelinspect")
		if len(uses) > 0 {
			fmt.Fprintln(&b, "import (")
			for _, im := range f.Imports {
				p, _ := strconv.Unquote(im.Path.Value)
				if uses[p] {
					if im.Name != nil {
						fmt.Fprint(&b, im.Name.Name, " ")
					}
					fmt.Fprintln(&b, im.Path.Value)
				}
			}
			fmt.Fprintln(&b, ")")
		}
		for _, d := range ds {
			fmt.Fprintln(&b)
			must(format.Node(&b, fs, d))
			fmt.Fprintln(&b)
		}
		formatted, e := format.Source(b.Bytes())
		must(e)
		must(os.WriteFile(filepath.Join(out, n), formatted, 0644))
		fmt.Printf("%s %d declarations\n", n, len(ds))
	}
	// Windows counterparts use identical entry points selected on Linux.
	for _, n := range []string{"open_pinned_windows.go", "reparse_windows.go"} {
		if _, e := os.Stat(filepath.Join(out, strings.Replace(n, "_windows", "_other", 1))); e != nil {
			continue
		}
		data, e := os.ReadFile(filepath.Join(src, n))
		must(e)
		data = bytes.Replace(data, []byte("package builder"), []byte("package modelinspect"), 1)
		must(os.WriteFile(filepath.Join(out, n), data, 0644))
	}
}

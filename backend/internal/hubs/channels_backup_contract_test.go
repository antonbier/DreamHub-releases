package hubs

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// Some handlers assign Execute after constructing the draft. Inspect the
// containing function and require its single draft to name the shared lock.
// If a future handler builds multiple drafts, require explicit review.
func TestDraftsUsingWholeListBackupShareTheChannelLock(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			usesBackup := false
			var drafts []*ast.CompositeLit
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.SelectorExpr:
					if x.Sel.Name == "withBackup" {
						usesBackup = true
					}
				case *ast.CompositeLit:
					if typ, ok := x.Type.(*ast.SelectorExpr); ok && typ.Sel.Name == "Draft" {
						drafts = append(drafts, x)
					}
				}
				return true
			})
			if !usesBackup {
				continue
			}
			count++
			t.Run(fn.Name.Name, func(t *testing.T) {
				if len(drafts) != 1 {
					t.Fatalf("%s: expected one plan draft, found %d", fset.Position(fn.Pos()), len(drafts))
				}
				for _, field := range drafts[0].Elts {
					if kv, ok := field.(*ast.KeyValueExpr); ok {
						key, _ := kv.Key.(*ast.Ident)
						value, _ := kv.Value.(*ast.Ident)
						if key != nil && key.Name == "Serialize" && value != nil && value.Name == "channelListLock" {
							return
						}
					}
				}
				t.Errorf("%s: whole-list backup without Serialize: channelListLock", fset.Position(drafts[0].Pos()))
			})
		}
	}
	if count == 0 {
		t.Fatal("no whole-list backup callers inspected")
	}
}

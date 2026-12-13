package app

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

// TestIconRules holds the package to the rules at the top of icons.go: one
// file of glyphs, every icon at a named size, every badge through brandBadge.
func TestIconRules(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	// sizeArg is which argument of each helper is an icon's size.
	sizeArg := map[string]int{"iconButton": 2, "iconButtonWith": 2, "refreshIconButton": 1, "fqReaderIconBtn": 3, "railAction": 3}
	logo := regexp.MustCompile(`(?i)logo|badge`)
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := func(e ast.Node) string {
			return string(src[fset.Position(e.Pos()).Offset:fset.Position(e.End()).Offset])
		}
		literal := func(e ast.Expr) bool { _, ok := e.(*ast.BasicLit); return ok }
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			at := fset.Position(call.Pos())
			switch fun := call.Fun.(type) {
			case *ast.Ident:
				switch {
				case (fun.Name == "strokeIcon" || fun.Name == "fillIcon") && name != "icons.go":
					t.Errorf("%s: %s outside icons.go; add the glyph there", at, fun.Name)
				case sizeArg[fun.Name] > 0 && len(call.Args) > sizeArg[fun.Name] && literal(call.Args[sizeArg[fun.Name]]):
					t.Errorf("%s: %s at %s; use an icon size of icons.go", at, fun.Name, text(call.Args[sizeArg[fun.Name]]))
				}
			case *ast.SelectorExpr:
				recv, _ := fun.X.(*ast.Ident)
				switch {
				case recv != nil && recv.Name == "ui" && (fun.Sel.Name == "MustParseSVG" || fun.Sel.Name == "ParseSVG") && name != "icons.go":
					t.Errorf("%s: an SVG parsed outside icons.go", at)
				case recv != nil && recv.Name == "ui" && fun.Sel.Name == "Image" && len(call.Args) == 2 && logo.MatchString(text(call.Args[1])) && name != "icons.go":
					t.Errorf("%s: %s drawn with ui.Image; use brandBadge", at, text(call.Args[1]))
				case fun.Sel.Name == "Size" && len(call.Args) == 2 && callsUIIcon(fun.X) && (literal(call.Args[0]) || literal(call.Args[1])):
					t.Errorf("%s: ui.Icon at %s; use an icon size of icons.go", at, text(call))
				}
			}
			return true
		})
	}

	// The catalog TestIconShot draws has every glyph.
	f, err := parser.ParseFile(fset, "icons.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, ic := range iconCatalog {
		listed[ic.name] = true
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.VAR {
			continue
		}
		for _, s := range g.Specs {
			for _, id := range s.(*ast.ValueSpec).Names {
				if !listed[id.Name] {
					t.Errorf("%s is not in iconCatalog", id.Name)
				}
			}
		}
	}
}

// callsUIIcon reports whether a chain of calls starts with ui.Icon.
func callsUIIcon(e ast.Expr) bool {
	for {
		call, ok := e.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == "ui" && sel.Sel.Name == "Icon" {
			return true
		}
		e = sel.X
	}
}

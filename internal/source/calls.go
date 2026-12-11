package source

import (
	"go/ast"
	"go/parser"
	"go/token"
)

type CallSite struct {
	Function string `json:"function"`
	Callee   string `json:"callee"`
	Line     int    `json:"line"`
	Parser   string `json:"parser"`
}

// GoCalls exposes call-shaped syntax. Type conversions can look identical; it
// does not resolve interfaces, types, or reachability.
func GoCalls(file File, body []byte) []CallSite {
	result := []CallSite{}
	if file.Language != "go" {
		return result
	}
	fset := token.NewFileSet()
	parsed, parseErr := parser.ParseFile(fset, file.Path, body, parser.AllErrors)
	if parsed == nil {
		return result
	}
	parserName := "go/ast"
	if parseErr != nil {
		parserName = "go/ast-partial"
	}
	for _, decl := range parsed.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		owner := fn.Name.Name
		if fn.Recv != nil && len(fn.Recv.List) > 0 {
			owner = receiverName(fn.Recv.List[0].Type) + "." + owner
		}
		ast.Inspect(fn.Body, func(node ast.Node) bool {
			call, ok := node.(*ast.CallExpr)
			if !ok {
				return true
			}
			callee := callName(call.Fun)
			if callee == "" {
				return true
			}
			if len(result) < 300 {
				result = append(result, CallSite{Function: owner, Callee: callee, Line: fset.Position(call.Pos()).Line, Parser: parserName})
			}
			return true
		})
	}
	return result
}

func callName(expr ast.Expr) string {
	switch value := expr.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.SelectorExpr:
		base := callName(value.X)
		if base == "" {
			return value.Sel.Name
		}
		return base + "." + value.Sel.Name
	case *ast.IndexExpr:
		return callName(value.X)
	case *ast.IndexListExpr:
		return callName(value.X)
	case *ast.ParenExpr:
		return callName(value.X)
	}
	return ""
}

package source

import (
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strings"
)

type Declaration struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	StartLine int    `json:"start_line"`
	EndLine   int    `json:"end_line"`
	Parser    string `json:"parser"`
}

var pythonDeclaration = regexp.MustCompile(`^\s*(?:async\s+)?(def|class)\s+([A-Za-z_][A-Za-z_0-9]*)\b`)
var typeScriptDeclaration = regexp.MustCompile(`^\s*(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:async\s+)?(function|class|interface|type|enum|const|let|var)\s+([A-Za-z_$][A-Za-z_$0-9]*)\b`)
var javaTypeDeclaration = regexp.MustCompile(`^\s*(?:(?:public|private|protected|static|final|abstract|sealed|non-sealed)\s+)*(class|interface|enum|record)\s+([A-Za-z_$][A-Za-z_$0-9]*)\b`)
var javaMethodDeclaration = regexp.MustCompile(`^\s*(?:(?:public|private|protected|static|final|abstract|synchronized|native)\s+)+[A-Za-z_$][A-Za-z_$0-9<>,.?\[\] ]*\s+([A-Za-z_$][A-Za-z_$0-9]*)\s*\(`)

// Outline records declarations, not inferred data flow or vulnerability evidence.
func Outline(file File, body []byte) []Declaration {
	result := make([]Declaration, 0)
	add := func(name, kind string, start, end int, parserName string) {
		if len(result) < 200 {
			result = append(result, Declaration{Name: name, Kind: kind, StartLine: start, EndLine: end, Parser: parserName})
		}
	}
	if file.Language == "go" {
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
			switch node := decl.(type) {
			case *ast.FuncDecl:
				kind := "function"
				name := node.Name.Name
				if node.Recv != nil {
					kind = "method"
					if len(node.Recv.List) > 0 {
						name = receiverName(node.Recv.List[0].Type) + "." + name
					}
				}
				add(name, kind, fset.Position(node.Pos()).Line, fset.Position(node.End()).Line, parserName)
			case *ast.GenDecl:
				for _, spec := range node.Specs {
					if typeSpec, ok := spec.(*ast.TypeSpec); ok {
						add(typeSpec.Name.Name, "type", fset.Position(typeSpec.Pos()).Line, fset.Position(typeSpec.End()).Line, parserName)
					}
				}
			}
		}
		return result
	}
	for i, line := range strings.Split(string(body), "\n") {
		number := i + 1
		switch file.Language {
		case "python":
			if match := pythonDeclaration.FindStringSubmatch(line); match != nil {
				kind := "function"
				if match[1] == "class" {
					kind = "class"
				}
				add(match[2], kind, number, number, "line-heuristic")
			}
		case "typescript":
			if match := typeScriptDeclaration.FindStringSubmatch(line); match != nil {
				add(match[2], match[1], number, number, "line-heuristic")
			}
		case "java":
			if match := javaTypeDeclaration.FindStringSubmatch(line); match != nil {
				add(match[2], match[1], number, number, "line-heuristic")
				continue
			}
			if match := javaMethodDeclaration.FindStringSubmatch(line); match != nil {
				add(match[1], "method", number, number, "line-heuristic")
			}
		}
	}
	return result
}

func receiverName(expr ast.Expr) string {
	switch value := expr.(type) {
	case *ast.Ident:
		return value.Name
	case *ast.StarExpr:
		return receiverName(value.X)
	case *ast.IndexExpr:
		return receiverName(value.X)
	case *ast.IndexListExpr:
		return receiverName(value.X)
	}
	return "unknown"
}

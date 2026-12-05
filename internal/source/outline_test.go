package source

import "testing"

func TestOutlineGoAST(t *testing.T) {
	body := []byte("package sample\ntype Service struct{}\nfunc (s *Service) Handle(x string) string {\n return x\n}\nfunc Help() {}\n")
	declarations := Outline(File{Path: "src/main.go", Language: "go"}, body)
	if len(declarations) != 3 {
		t.Fatalf("declarations=%v", declarations)
	}
	if declarations[0].Name != "Service" || declarations[0].Kind != "type" || declarations[1].Name != "Service.Handle" || declarations[1].StartLine != 3 || declarations[1].EndLine != 5 || declarations[1].Parser != "go/ast" || declarations[2].Name != "Help" {
		t.Fatalf("declarations=%v", declarations)
	}
}
func TestOutlineOtherLanguagesMarkHeuristic(t *testing.T) {
	cases := []struct{ language, body, want string }{
		{"python", "class Controller:\n    async def handle(self):\n        pass\n", "handle"},
		{"typescript", "export async function handle(req: Request) {}\nexport class Controller {}\n", "handle"},
		{"java", "public class Controller {\n public String handle(String input) { return input; }\n}\n", "handle"},
	}
	for _, item := range cases {
		t.Run(item.language, func(t *testing.T) {
			got := Outline(File{Path: "file", Language: item.language}, []byte(item.body))
			found := false
			for _, declaration := range got {
				if declaration.Name == item.want && declaration.Parser == "line-heuristic" {
					found = true
				}
			}
			if len(got) < 2 || !found {
				t.Fatalf("got=%v", got)
			}
		})
	}
}

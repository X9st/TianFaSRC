package source

import "testing"

func TestGoCallsKeepsOwnerAndLine(t *testing.T) {
	body := []byte("package sample\ntype Service struct{}\nfunc (s *Service) Handle() {\n validate()\n s.Save()\n}\nfunc validate() {}\n")
	calls := GoCalls(File{Path: "src/service.go", Language: "go"}, body)
	if len(calls) != 2 {
		t.Fatalf("calls=%v", calls)
	}
	if calls[0].Function != "Service.Handle" || calls[0].Callee != "validate" || calls[0].Line != 4 || calls[0].Parser != "go/ast" {
		t.Fatalf("call=%+v", calls[0])
	}
	if calls[1].Callee != "s.Save" || calls[1].Line != 5 {
		t.Fatalf("call=%+v", calls[1])
	}
}
func TestGoCallsDoesNotPretendOtherLanguageParsing(t *testing.T) {
	if calls := GoCalls(File{Path: "src/app.ts", Language: "typescript"}, []byte("f()")); len(calls) != 0 {
		t.Fatalf("calls=%v", calls)
	}
}

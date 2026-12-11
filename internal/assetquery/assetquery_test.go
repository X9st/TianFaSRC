package assetquery

import (
	"strings"
	"testing"
)

func TestEmptyQueryMatchesEverything(t *testing.T) {
	q, err := Parse("   ")
	if err != nil {
		t.Fatal(err)
	}
	if !q.Empty() {
		t.Fatal("expected an empty query")
	}
	where, args := q.Where("a")
	if where != "true" || len(args) != 0 {
		t.Fatalf("where=%q args=%v", where, args)
	}
}

func TestSingleTerm(t *testing.T) {
	q, err := Parse("kind=endpoint")
	if err != nil {
		t.Fatal(err)
	}
	where, args := q.Where("a")
	if where != "a.kind = $1" {
		t.Fatalf("where=%q", where)
	}
	if len(args) != 1 || args[0] != "endpoint" {
		t.Fatalf("args=%v", args)
	}
}

func TestAndBindsTighterThanOr(t *testing.T) {
	q, err := Parse("kind=endpoint OR kind=service AND tech~nginx")
	if err != nil {
		t.Fatal(err)
	}
	where, _ := q.Where("a")
	// OR( endpoint, AND(service, nginx) )
	if !strings.HasPrefix(where, "(a.kind = $1 OR (a.kind = $2 AND EXISTS") {
		t.Fatalf("precedence wrong: %s", where)
	}
}

func TestParentheses(t *testing.T) {
	q, err := Parse("(kind=endpoint OR kind=service) AND tech~nginx")
	if err != nil {
		t.Fatal(err)
	}
	where, _ := q.Where("a")
	if !strings.HasPrefix(where, "((a.kind = $1 OR a.kind = $2) AND EXISTS") {
		t.Fatalf("parentheses lost: %s", where)
	}
}

func TestNumericComparison(t *testing.T) {
	q, err := Parse("status>=400")
	if err != nil {
		t.Fatal(err)
	}
	where, args := q.Where("a")
	if !strings.Contains(where, "http_status") || !strings.Contains(where, ">= $1") {
		t.Fatalf("where=%q", where)
	}
	if args[0] != "400" {
		t.Fatalf("args=%v", args)
	}
}

func TestQuotedValueWithSpace(t *testing.T) {
	q, err := Parse(`title~"管理 后台"`)
	if err != nil {
		t.Fatal(err)
	}
	_, args := q.Where("a")
	if len(args) != 1 || args[0] != "管理 后台" {
		t.Fatalf("args=%v", args)
	}
}

// A value that looks like SQL must stay a parameter: the only text that reaches
// the statement is the field name, and that comes from a whitelist switch.
func TestValueIsNeverInterpolated(t *testing.T) {
	payload := `x'; DROP TABLE assets;--`
	q, err := Parse(`kind="` + payload + `"`)
	if err != nil {
		t.Fatal(err)
	}
	where, args := q.Where("a")
	if strings.Contains(where, "DROP") {
		t.Fatalf("payload leaked into SQL: %s", where)
	}
	if len(args) != 1 || args[0] != payload {
		t.Fatalf("args=%v", args)
	}
}

// An unquoted payload stops at the first space and the rest is rejected, so the
// statement is never assembled from raw input either way.
func TestUnquotedPayloadIsRejected(t *testing.T) {
	if _, err := Parse("kind=" + `x'; DROP TABLE assets;--`); err == nil {
		t.Fatal("expected an error for trailing input after the value")
	}
}

func TestRejectsUnknownField(t *testing.T) {
	if _, err := Parse("hostname=x"); err == nil {
		t.Fatal("expected an error for an unknown field")
	}
}

func TestRejectsNumericComparisonOnText(t *testing.T) {
	if _, err := Parse("value>10"); err == nil {
		t.Fatal("expected an error for > on a text field")
	}
}

func TestRejectsUnbalancedParentheses(t *testing.T) {
	if _, err := Parse("(kind=endpoint"); err == nil {
		t.Fatal("expected an error for a missing )")
	}
}

func TestRejectsUnterminatedQuote(t *testing.T) {
	if _, err := Parse(`title~"login`); err == nil {
		t.Fatal("expected an error for an unterminated quote")
	}
}

func TestRejectsTrailingGarbage(t *testing.T) {
	if _, err := Parse("kind=endpoint extra"); err == nil {
		t.Fatal("expected an error for trailing input")
	}
}

// ANDROID must not be read as the AND keyword followed by "ROID".
func TestKeywordBoundary(t *testing.T) {
	if _, err := Parse("kind=ANDROID"); err != nil {
		t.Fatalf("value with keyword prefix should parse: %v", err)
	}
}

func TestPortComparison(t *testing.T) {
	q, err := Parse("port=8080")
	if err != nil {
		t.Fatal(err)
	}
	where, args := q.Where("a")
	if !strings.Contains(where, "->>'port'") || !strings.Contains(where, "= $1") {
		t.Fatalf("where=%q", where)
	}
	if args[0] != "8080" {
		t.Fatalf("args=%v", args)
	}
	if _, err := Parse("port>=8000"); err != nil {
		t.Fatalf("port should allow numeric comparison: %v", err)
	}
}

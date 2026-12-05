// Package assetquery turns a small read-only filter language into a parameterized
// SQL predicate over the assets table.
//
// The planner used to call asset.list and filter in its head: that costs tokens on
// every round and still misses assets it never paged to. A compact query lets it
// ask "endpoints under example.com that run nginx" in one call.
//
// The language is deliberately tiny and read-only:
//
//	kind=endpoint AND value~parcels
//	(kind=endpoint OR kind=service) AND tech~nginx
//	title~"登录" AND status>=400
//
// Grammar (AND binds tighter than OR, parentheses allowed):
//
//	query := or
//	or    := and (OR and)*
//	and   := term (AND term)*
//	term  := '(' or ')' | field op value
//	op    := = == != ~ !~ > >= < <=
//	value := "quoted" | 'quoted' | bare
//
// `~` is a case-insensitive contains. Only whitelisted fields are accepted, and
// every value is passed as a query parameter — the field name is the only thing
// that reaches the SQL text, and it comes from a switch, never from input.
package assetquery

import (
	"fmt"
	"strconv"
	"strings"
)

// Query is a parsed filter. The zero value matches everything.
type Query struct {
	root node
}

// Empty reports whether the query has no terms.
func (q Query) Empty() bool { return q.root == nil }

// Where renders the predicate for the given table alias. It always returns a
// usable expression: an empty query renders "true".
func (q Query) Where(alias string) (string, []any) {
	return q.WhereFrom(alias, 1)
}

// WhereFrom renders the predicate starting at the given parameter index, so the
// caller can prepend its own scope arguments without renumbering by hand.
func (q Query) WhereFrom(alias string, start int) (string, []any) {
	if q.root == nil {
		return "true", nil
	}
	args := []any{}
	if start < 1 {
		start = 1
	}
	// Reserve the slots the caller already used; render() numbers by len(args),
	// so seed the slice with placeholders.
	for i := 1; i < start; i++ {
		args = append(args, nil)
	}
	where := q.root.render(alias, &args)
	return where, args[start-1:]
}

type node interface {
	render(alias string, args *[]any) string
}

type binary struct {
	op          string
	left, right node
}

func (b binary) render(alias string, args *[]any) string {
	return "(" + b.left.render(alias, args) + " " + b.op + " " + b.right.render(alias, args) + ")"
}

type term struct {
	field, op, value string
}

func (t term) render(alias string, args *[]any) string {
	*args = append(*args, t.value)
	placeholder := "$" + strconv.Itoa(len(*args))
	contains := "'%'||" + placeholder + "||'%'"
	switch t.field {
	case "kind":
		switch t.op {
		case "=", "==":
			return alias + ".kind = " + placeholder
		case "!=":
			return alias + ".kind <> " + placeholder
		default:
			return alias + ".kind ILIKE " + contains
		}
	case "value", "host":
		switch t.op {
		case "=", "==":
			return alias + ".display_value = " + placeholder
		case "!=":
			return alias + ".display_value <> " + placeholder
		default:
			return alias + ".display_value ILIKE " + contains
		}
	case "url":
		switch t.op {
		case "=", "==":
			return alias + ".raw_value = " + placeholder
		case "!=":
			return alias + ".raw_value <> " + placeholder
		default:
			return alias + ".raw_value ILIKE " + contains
		}
	case "tech", "technology":
		return "EXISTS (SELECT 1 FROM jsonb_array_elements_text(COALESCE(" + alias + ".attributes_json->'enrichment'->'tech','[]'::jsonb)) AS t(v) WHERE t.v ILIKE " + contains + ")"
	case "ip":
		return "EXISTS (SELECT 1 FROM jsonb_array_elements_text(COALESCE(" + alias + ".attributes_json->'enrichment'->'resolved_ips','[]'::jsonb)) AS t(v) WHERE t.v ILIKE " + contains + ")"
	case "server", "title", "generator", "powered_by":
		column := "COALESCE(" + alias + ".attributes_json->'enrichment'->>'" + t.field + "','')"
		if t.op == "=" || t.op == "==" {
			return "lower(" + column + ") = lower(" + placeholder + ")"
		}
		if t.op == "!=" {
			return "lower(" + column + ") <> lower(" + placeholder + ")"
		}
		return column + " ILIKE " + contains
	case "status":
		// http_status is stored as a JSON number; a missing probe reads as 0 so
		// "status>=400" never matches an asset that was never fetched.
		column := "COALESCE((" + alias + ".attributes_json->'enrichment'->>'http_status')::int,0)"
		return column + " " + t.op + " " + placeholder
	case "port":
		// Port is written at asset.upsert from the canonical key, so it exists
		// even when enrichment never ran. Missing means "unknown", rendered as 0
		// so an equality test never matches an asset we know nothing about.
		column := "COALESCE((" + alias + ".attributes_json->>'port')::int,0)"
		return column + " " + t.op + " " + placeholder
	case "confidence":
		return alias + ".confidence " + t.op + " " + placeholder
	}
	// Unreachable: fields are validated during parsing.
	return "false"
}

var allowedFields = map[string]bool{
	"kind": true, "value": true, "host": true, "url": true,
	"tech": true, "technology": true, "ip": true,
	"server": true, "title": true, "generator": true, "powered_by": true,
	"status": true, "confidence": true, "port": true,
}

var allowedOperators = []string{"!=", ">=", "<=", "==", "=", "~", ">", "<", "!~"}

// Parse reads the filter language. Every error names the offset so the model can
// correct itself from the message alone.
func Parse(input string) (Query, error) {
	text := strings.TrimSpace(input)
	if text == "" {
		return Query{}, nil
	}
	p := &parser{input: text}
	root, err := p.parseOr()
	if err != nil {
		return Query{}, err
	}
	p.skipSpace()
	if p.pos != len(p.input) {
		return Query{}, p.errorf("unexpected %q", p.input[p.pos:])
	}
	return Query{root: root}, nil
}

type parser struct {
	input string
	pos   int
}

func (p *parser) errorf(format string, args ...any) error {
	return fmt.Errorf("asset query at offset %d: %s", p.pos, fmt.Sprintf(format, args...))
}

func (p *parser) skipSpace() {
	for p.pos < len(p.input) && (p.input[p.pos] == ' ' || p.input[p.pos] == '\t' || p.input[p.pos] == '\n' || p.input[p.pos] == '\r') {
		p.pos++
	}
}

func (p *parser) hasKeyword(word string) bool {
	if p.pos+len(word) > len(p.input) {
		return false
	}
	if !strings.EqualFold(p.input[p.pos:p.pos+len(word)], word) {
		return false
	}
	// Keyword must end at a boundary, otherwise "ANDROID" would parse as AND.
	if p.pos+len(word) < len(p.input) {
		next := p.input[p.pos+len(word)]
		if isIdentByte(next) {
			return false
		}
	}
	return true
}

func isIdentByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

func (p *parser) parseOr() (node, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for {
		p.skipSpace()
		if !p.hasKeyword("OR") {
			return left, nil
		}
		p.pos += 2
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = binary{op: "OR", left: left, right: right}
	}
}

func (p *parser) parseAnd() (node, error) {
	left, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	for {
		p.skipSpace()
		if !p.hasKeyword("AND") {
			return left, nil
		}
		p.pos += 3
		right, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		left = binary{op: "AND", left: left, right: right}
	}
}

func (p *parser) parseTerm() (node, error) {
	p.skipSpace()
	if p.pos >= len(p.input) {
		return nil, p.errorf("expected a condition")
	}
	if p.input[p.pos] == '(' {
		p.pos++
		inner, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		p.skipSpace()
		if p.pos >= len(p.input) || p.input[p.pos] != ')' {
			return nil, p.errorf("missing )")
		}
		p.pos++
		return inner, nil
	}
	field := p.readIdent()
	if field == "" {
		return nil, p.errorf("expected a field name")
	}
	if !allowedFields[field] {
		return nil, p.errorf("unknown field %q (allowed: kind, value, host, url, tech, ip, server, title, generator, powered_by, status, port, confidence)", field)
	}
	p.skipSpace()
	op := p.readOperator()
	if op == "" {
		return nil, p.errorf("expected an operator after %q", field)
	}
	p.skipSpace()
	value, err := p.readValue()
	if err != nil {
		return nil, err
	}
	switch op {
	case ">", ">=", "<", "<=":
		if field != "status" && field != "confidence" && field != "port" {
			return nil, p.errorf("%q does not support numeric comparison", field)
		}
	}
	return term{field: field, op: op, value: value}, nil
}

func (p *parser) readIdent() string {
	start := p.pos
	for p.pos < len(p.input) && isIdentByte(p.input[p.pos]) {
		p.pos++
	}
	return p.input[start:p.pos]
}

func (p *parser) readOperator() string {
	for _, candidate := range allowedOperators {
		if strings.HasPrefix(p.input[p.pos:], candidate) {
			p.pos += len(candidate)
			return candidate
		}
	}
	return ""
}

func (p *parser) readValue() (string, error) {
	if p.pos >= len(p.input) {
		return "", p.errorf("expected a value")
	}
	if quote := p.input[p.pos]; quote == '"' || quote == '\'' {
		p.pos++
		var b strings.Builder
		for p.pos < len(p.input) {
			ch := p.input[p.pos]
			if ch == '\\' && p.pos+1 < len(p.input) {
				b.WriteByte(p.input[p.pos+1])
				p.pos += 2
				continue
			}
			if ch == quote {
				p.pos++
				return b.String(), nil
			}
			b.WriteByte(ch)
			p.pos++
		}
		return "", p.errorf("unterminated quoted value")
	}
	start := p.pos
	for p.pos < len(p.input) {
		ch := p.input[p.pos]
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == ')' {
			break
		}
		p.pos++
	}
	if p.pos == start {
		return "", p.errorf("expected a value")
	}
	return p.input[start:p.pos], nil
}

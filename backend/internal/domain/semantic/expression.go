package semantic

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

// ExprNode is the AST for the derived-measure DSL: arithmetic over measure
// names and numeric literals, with parentheses. Anything else is rejected —
// the DSL cannot express identifiers other than known measures, strings,
// function calls or raw values (spec §6.1: no raw SQL fragments).
type ExprNode interface{}

// ExprIdent references another measure by name.
type ExprIdent struct {
	Name string
}

// ExprNumber is a numeric literal.
type ExprNumber struct {
	Value float64
}

// ExprBinary is a binary operation.
type ExprBinary struct {
	Op    byte // '+', '-', '*', '/'
	Left  ExprNode
	Right ExprNode
}

// ExprUnary is a negation.
type ExprUnary struct {
	Operand ExprNode
}

// ParseExpression parses the derived-measure DSL into an AST.
//
// Grammar (precedence low → high):
//
//	expr    := term (('+' | '-') term)*
//	term    := unary (('*' | '/') unary)*
//	unary   := '-' unary | primary
//	primary := NUMBER | IDENT | '(' expr ')'
//	IDENT   := [a-zA-Z_][a-zA-Z0-9_]*
//	NUMBER  := digits [. digits]
func ParseExpression(input string) (ExprNode, error) {
	// Defense in depth: sequences that could ever read as SQL comments or
	// concatenation are rejected before parsing, even though the grammar
	// itself cannot produce them.
	banned := []string{"--", "/*", "*/", ";", "||", "`", "\\", "'", "\""}
	for _, b := range banned {
		if strings.Contains(input, b) {
			return nil, fmt.Errorf("expression contains forbidden sequence %q", b)
		}
	}
	p := &exprParser{src: []rune(strings.TrimSpace(input))}
	if len(p.src) == 0 {
		return nil, fmt.Errorf("expression is empty")
	}
	node, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	p.skipSpaces()
	if p.pos < len(p.src) {
		return nil, fmt.Errorf("unexpected character %q at position %d", string(p.src[p.pos]), p.pos)
	}
	return node, nil
}

// CollectIdents returns referenced measure names in the expression.
func CollectIdents(n ExprNode) []string {
	seen := map[string]bool{}
	var walk func(node ExprNode)
	walk = func(node ExprNode) {
		switch t := node.(type) {
		case ExprIdent:
			seen[t.Name] = true
		case ExprUnary:
			walk(t.Operand)
		case ExprBinary:
			walk(t.Left)
			walk(t.Right)
		}
	}
	walk(n)
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	return out
}

type exprParser struct {
	src []rune
	pos int
}

func (p *exprParser) skipSpaces() {
	for p.pos < len(p.src) && unicode.IsSpace(p.src[p.pos]) {
		p.pos++
	}
}

func (p *exprParser) peek() (rune, bool) {
	p.skipSpaces()
	if p.pos >= len(p.src) {
		return 0, false
	}
	return p.src[p.pos], true
}

func (p *exprParser) take() rune {
	c := p.src[p.pos]
	p.pos++
	return c
}

func (p *exprParser) parseExpr() (ExprNode, error) {
	left, err := p.parseTerm()
	if err != nil {
		return nil, err
	}
	for {
		c, ok := p.peek()
		if !ok || (c != '+' && c != '-') {
			return left, nil
		}
		p.take()
		right, err := p.parseTerm()
		if err != nil {
			return nil, err
		}
		left = ExprBinary{Op: byte(c), Left: left, Right: right}
	}
}

func (p *exprParser) parseTerm() (ExprNode, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		c, ok := p.peek()
		if !ok || (c != '*' && c != '/') {
			return left, nil
		}
		p.take()
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = ExprBinary{Op: byte(c), Left: left, Right: right}
	}
}

func (p *exprParser) parseUnary() (ExprNode, error) {
	c, ok := p.peek()
	if !ok {
		return nil, fmt.Errorf("expression ends unexpectedly")
	}
	if c == '-' {
		p.take()
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return ExprUnary{Operand: operand}, nil
	}
	if c == '+' {
		p.take()
		return p.parseUnary()
	}
	return p.parsePrimary()
}

func (p *exprParser) parsePrimary() (ExprNode, error) {
	c, ok := p.peek()
	if !ok {
		return nil, fmt.Errorf("expression ends unexpectedly")
	}
	switch {
	case c == '(':
		p.take()
		node, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		closing, ok := p.peek()
		if !ok || closing != ')' {
			return nil, fmt.Errorf("missing closing parenthesis")
		}
		p.take()
		return node, nil
	case isASCIIDigit(c) || c == '.':
		return p.parseNumber()
	case isASCIILetter(c) || c == '_':
		return p.parseIdent()
	default:
		return nil, fmt.Errorf("unexpected character %q at position %d", string(c), p.pos)
	}
}

func (p *exprParser) parseNumber() (ExprNode, error) {
	start := p.pos
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if isASCIIDigit(c) || c == '.' {
			p.pos++
			continue
		}
		break
	}
	text := string(p.src[start:p.pos])
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid number %q", text)
	}
	return ExprNumber{Value: value}, nil
}

func (p *exprParser) parseIdent() (ExprNode, error) {
	start := p.pos
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if isASCIILetter(c) || isASCIIDigit(c) || c == '_' {
			p.pos++
			continue
		}
		break
	}
	return ExprIdent{Name: string(p.src[start:p.pos])}, nil
}

// IDENT is ASCII only, as the grammar above states: identifiers are measure
// names, and a measure name is validated the same way. A look-alike letter
// from another script can never name one.
func isASCIILetter(c rune) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func isASCIIDigit(c rune) bool { return c >= '0' && c <= '9' }

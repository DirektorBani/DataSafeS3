package s3select

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type query struct {
	proj  []proj
	where expr
	limit int
	aggs  bool
}

type proj struct {
	expr expr
	agg  string
	col  string
	star bool
	as   string
}

type expr interface{ isExpr() }

type colExpr struct{ name string }
type litExpr struct {
	val string
	num bool
}
type binExpr struct {
	op          string
	left, right expr
}
type notExpr struct{ inner expr }
type likeExpr struct {
	left    expr
	pattern string
	not     bool
}
type nullExpr struct {
	inner expr
	not   bool
}
type inExpr struct {
	left expr
	vals []expr
	not  bool
}

func (colExpr) isExpr()  {}
func (litExpr) isExpr()  {}
func (binExpr) isExpr()  {}
func (notExpr) isExpr()  {}
func (likeExpr) isExpr() {}
func (nullExpr) isExpr() {}
func (inExpr) isExpr()   {}

func parseSQL(sql string) (*query, error) {
	p := &parser{toks: tokenize(sql)}
	if !p.eat("SELECT") {
		return nil, fmt.Errorf("expected SELECT")
	}
	q := &query{limit: -1}
	for {
		pr, err := p.parseProj()
		if err != nil {
			return nil, err
		}
		if pr.agg != "" {
			q.aggs = true
		}
		q.proj = append(q.proj, pr)
		if p.eat(",") {
			continue
		}
		break
	}
	if !p.eat("FROM") {
		return nil, fmt.Errorf("expected FROM")
	}
	from := p.next()
	if from == "" {
		return nil, fmt.Errorf("expected FROM target")
	}
	name := strings.ToLower(strings.Trim(from, `"'`))
	if name != "s3object" && !strings.HasPrefix(name, "s3object") {
		// Allow alias: FROM s3object s  or FROM s3object AS s
		if p.peek() != "" && !isKeyword(p.peek()) {
			// already consumed alias as from? handle below
		}
	}
	if strings.EqualFold(p.peek(), "AS") {
		p.next()
		p.next()
	} else if p.peek() != "" && !isKeyword(p.peek()) && p.peek() != "," {
		p.next() // alias
	}
	if p.eat("WHERE") {
		w, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		q.where = w
	}
	if p.eat("LIMIT") {
		n, err := strconv.Atoi(p.next())
		if err != nil || n < 0 {
			return nil, fmt.Errorf("invalid LIMIT")
		}
		q.limit = n
	}
	if p.peek() != "" {
		return nil, fmt.Errorf("unexpected token %s", p.peek())
	}
	if len(q.proj) == 0 {
		return nil, fmt.Errorf("empty select list")
	}
	return q, nil
}

func isKeyword(s string) bool {
	switch strings.ToUpper(s) {
	case "WHERE", "LIMIT", "FROM", "SELECT", "AND", "OR", "AS":
		return true
	}
	return false
}

type parser struct {
	toks []string
	i    int
}

func (p *parser) peek() string {
	if p.i >= len(p.toks) {
		return ""
	}
	return p.toks[p.i]
}

func (p *parser) next() string {
	if p.i >= len(p.toks) {
		return ""
	}
	t := p.toks[p.i]
	p.i++
	return t
}

func (p *parser) eat(kw string) bool {
	if strings.EqualFold(p.peek(), kw) {
		p.i++
		return true
	}
	return false
}

func (p *parser) parseProj() (proj, error) {
	if p.eat("*") {
		pr := proj{star: true}
		if p.eat("AS") {
			pr.as = p.next()
		}
		return pr, nil
	}
	fn := strings.ToUpper(p.peek())
	switch fn {
	case "COUNT", "SUM", "MIN", "MAX", "AVG":
		p.next()
		if !p.eat("(") {
			return proj{}, fmt.Errorf("expected (")
		}
		col := "*"
		if !p.eat("*") {
			col = p.parseIdent()
		}
		if !p.eat(")") {
			return proj{}, fmt.Errorf("expected )")
		}
		pr := proj{agg: fn, col: col}
		if p.eat("AS") {
			pr.as = p.next()
		}
		return pr, nil
	}
	name := p.parseIdent()
	if name == "" {
		return proj{}, fmt.Errorf("expected column")
	}
	pr := proj{col: name, expr: colExpr{name: name}}
	if p.eat("AS") {
		pr.as = p.next()
	}
	return pr, nil
}

func (p *parser) parseIdent() string {
	t := p.next()
	if t == "" {
		return ""
	}
	// s3object.col or alias.col
	for p.peek() == "." {
		p.next()
		t = t + "." + p.next()
	}
	return strings.Trim(t, `"'`)
}

func (p *parser) parseOr() (expr, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.eat("OR") {
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = binExpr{op: "OR", left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseAnd() (expr, error) {
	left, err := p.parseNot()
	if err != nil {
		return nil, err
	}
	for p.eat("AND") {
		right, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		left = binExpr{op: "AND", left: left, right: right}
	}
	return left, nil
}

func (p *parser) parseNot() (expr, error) {
	if p.eat("NOT") {
		inner, err := p.parseNot()
		if err != nil {
			return nil, err
		}
		return notExpr{inner: inner}, nil
	}
	return p.parsePred()
}

func (p *parser) parsePred() (expr, error) {
	if p.eat("(") {
		e, err := p.parseOr()
		if err != nil {
			return nil, err
		}
		if !p.eat(")") {
			return nil, fmt.Errorf("expected )")
		}
		return e, nil
	}
	left, err := p.parseValue()
	if err != nil {
		return nil, err
	}
	if p.eat("IS") {
		not := p.eat("NOT")
		if !p.eat("NULL") {
			return nil, fmt.Errorf("expected NULL")
		}
		return nullExpr{inner: left, not: not}, nil
	}
	not := false
	if p.eat("NOT") {
		not = true
	}
	if p.eat("LIKE") {
		pat, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		lit, ok := pat.(litExpr)
		if !ok {
			return nil, fmt.Errorf("LIKE needs a string")
		}
		return likeExpr{left: left, pattern: lit.val, not: not}, nil
	}
	if p.eat("IN") {
		if !p.eat("(") {
			return nil, fmt.Errorf("expected (")
		}
		var vals []expr
		for {
			v, err := p.parseValue()
			if err != nil {
				return nil, err
			}
			vals = append(vals, v)
			if p.eat(",") {
				continue
			}
			break
		}
		if !p.eat(")") {
			return nil, fmt.Errorf("expected )")
		}
		return inExpr{left: left, vals: vals, not: not}, nil
	}
	if not {
		return nil, fmt.Errorf("unexpected NOT")
	}
	op := p.peek()
	switch op {
	case "=", "!=", "<>", "<", ">", "<=", ">=":
		p.next()
		right, err := p.parseValue()
		if err != nil {
			return nil, err
		}
		if op == "<>" {
			op = "!="
		}
		return binExpr{op: op, left: left, right: right}, nil
	}
	return left, nil
}

func (p *parser) parseValue() (expr, error) {
	t := p.peek()
	if t == "" {
		return nil, fmt.Errorf("expected value")
	}
	if t[0] == '\'' || t[0] == '"' {
		p.next()
		return litExpr{val: unquote(t)}, nil
	}
	if t[0] == '-' || unicode.IsDigit(rune(t[0])) {
		p.next()
		return litExpr{val: t, num: true}, nil
	}
	name := p.parseIdent()
	return colExpr{name: name}, nil
}

func unquote(t string) string {
	if len(t) >= 2 {
		return t[1 : len(t)-1]
	}
	return t
}

func tokenize(s string) []string {
	var toks []string
	i := 0
	for i < len(s) {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
			continue
		}
		if c == '\'' || c == '"' {
			q := c
			j := i + 1
			for j < len(s) && s[j] != q {
				j++
			}
			if j < len(s) {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
			continue
		}
		if strings.ContainsRune("(),*=.", rune(c)) && !(c == '.' && i+1 < len(s) && unicode.IsDigit(rune(s[i+1]))) {
			if (c == '<' || c == '>') && i+1 < len(s) && s[i+1] == '=' {
				toks = append(toks, s[i:i+2])
				i += 2
				continue
			}
			toks = append(toks, string(c))
			i++
			continue
		}
		if c == '<' || c == '>' || c == '!' {
			if i+1 < len(s) && s[i+1] == '=' {
				toks = append(toks, s[i:i+2])
				i += 2
				continue
			}
			if c == '<' && i+1 < len(s) && s[i+1] == '>' {
				toks = append(toks, "<>")
				i += 2
				continue
			}
			toks = append(toks, string(c))
			i++
			continue
		}
		j := i + 1
		for j < len(s) {
			d := s[j]
			if d == ' ' || d == '\t' || d == '\n' || d == '\r' || strings.ContainsRune("(),*=<>!", rune(d)) {
				break
			}
			if d == '.' {
				break
			}
			j++
		}
		toks = append(toks, s[i:j])
		i = j
	}
	return toks
}

package formatter

import (
	"strings"

	pg_query "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// astBinaryArithmetic collects the byte offsets of the operators of the binary arithmetic
// expressions (+ - * / % ^) of a parse tree: the operator of an A_Expr that has both operands. The
// token scan (binaryArithmetic) cannot tell `a -1` from `FETCH ABSOLUTE -1` or `SET STATISTICS -1`
// (a sign), nor `t*` after a table (inheritance) from a product; the tree can.
func astBinaryArithmetic(m protoreflect.Message, out map[int]bool) {
	if ae, ok := m.Interface().(*pg_query.A_Expr); ok {
		if ae.Kind == pg_query.A_Expr_Kind_AEXPR_OP && len(ae.Name) == 1 && ae.Lexpr != nil && ae.Rexpr != nil && ae.Location >= 0 {
			switch ae.Name[0].GetString_().GetSval() {
			case "+", "-", "*", "/", "%", "^":
				out[int(ae.Location)] = true
			}
		}
	}
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.IsMap():
		case fd.IsList():
			if fd.Message() != nil {
				l := v.List()
				for i := 0; i < l.Len(); i++ {
					astBinaryArithmetic(l.Get(i).Message(), out)
				}
			}
		case fd.Message() != nil:
			astBinaryArithmetic(v.Message(), out)
		}
		return true
	})
}

// binaryArithmetic scans tokens and returns the byte offsets at which a binary
// arithmetic operator (+ - * / % ^) starts and ends. An operator is binary only
// when the token before it can end an operand and the token after it can start
// one. Unary signs (x = -1), wildcards (SELECT *, count(*), t.*), %TYPE and
// anything uncertain are left out so spacing rules never touch them.
func binaryArithmetic(tokens []rawToken) (starts, ends map[int]bool) {
	starts = map[int]bool{}
	ends = map[int]bool{}
	for i := 1; i+1 < len(tokens); i++ {
		switch tokens[i].text {
		case "+", "-", "*", "/", "%", "^":
		default:
			continue
		}
		if !canEndOperand(tokens[i-1]) || !canStartOperand(tokens[i+1]) {
			continue
		}
		if isFetchCount(tokens, i) {
			continue
		}
		if tokens[i].text == "%" {
			switch strings.ToLower(tokens[i+1].text) {
			case "type", "rowtype":
				continue
			}
		}
		starts[tokens[i].start] = true
		ends[tokens[i].end] = true
	}
	return starts, ends
}

// isFetchCount reports whether the sign at tokens[i] belongs to the count of FETCH / MOVE [direction] -1
// (PL/pgSQL has its own form of these statements, which no parse tree covers).
func isFetchCount(tokens []rawToken, i int) bool {
	k := i - 1
	switch strings.ToLower(tokens[k].text) {
	case "absolute", "relative", "forward", "backward":
		k--
	}
	if k < 0 {
		return false
	}
	switch strings.ToLower(tokens[k].text) {
	case "fetch", "move":
		if k == 0 {
			return true
		}
		switch strings.ToLower(tokens[k-1].text) {
		case ";", "begin", "then", "else", "loop", ">>":
			return true // (where a statement starts)
		}
	}
	return false
}

// reservedValueWords are reserved keywords that nevertheless form a complete operand.
var reservedValueWords = map[string]bool{
	"end": true, "null": true, "true": true, "false": true,
	"current_date": true, "current_time": true, "current_timestamp": true,
	"current_user": true, "session_user": true, "user": true,
	"localtime": true, "localtimestamp": true, "current_role": true,
	"current_catalog": true, "current_schema": true,
}

// reservedOperandStarters are reserved keywords that can begin an operand.
var reservedOperandStarters = map[string]bool{
	"case": true, "array": true, "null": true, "true": true, "false": true,
	"cast":         true, // (CAST(x AS t), which cast_style: operator turns into x::t after this decision)
	"current_date": true, "current_time": true, "current_timestamp": true,
	"current_user": true, "session_user": true, "user": true,
	"localtime": true, "localtimestamp": true, "current_role": true,
	"current_catalog": true, "current_schema": true,
}

// notOperandWords are non-reserved words that act as syntax, not as a value.
var notOperandWords = map[string]bool{
	"between": true, "like": true, "ilike": true, "similar": true, "is": true,
	"isnull": true, "notnull": true, "overlaps": true, "join": true, "inner": true,
	"outer": true, "left": true, "right": true, "full": true, "cross": true,
	"natural": true, "by": true, "set": true, "values": true, "filter": true,
	"over": true, "rows": true, "range": true, "groups": true, "returning": true,
	"return": true, "nulls": true, "within": true, "using": true,
}

func isWordTok(t rawToken) bool {
	c := t.text[0]
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}

func isLiteralTok(t rawToken) bool {
	c := t.text[0]
	return (c >= '0' && c <= '9') || c == '\'' || c == '"' || c == '$' || (c == '.' && len(t.text) > 1)
}

// wordIsValue reports whether a word token acts as a value (identifier, type name,
// value keyword) rather than as clause/operator syntax.
func wordIsValue(t rawToken, reservedOK map[string]bool) bool {
	lower := strings.ToLower(t.text)
	if operatorKeywords[lower] || plpgsqlKeywordNames[lower] || notOperandWords[lower] {
		return false
	}
	switch t.kind {
	case pg_query.KeywordKind_RESERVED_KEYWORD:
		return reservedOK[lower]
	default:
		return true
	}
}

func canEndOperand(t rawToken) bool {
	if t.text == "" {
		return false
	}
	if t.text == ")" || t.text == "]" {
		return true
	}
	if isLiteralTok(t) {
		return true
	}
	if isWordTok(t) {
		return wordIsValue(t, reservedValueWords)
	}
	return false
}

func canStartOperand(t rawToken) bool {
	if t.text == "" {
		return false
	}
	switch t.text {
	case "(", "[", "-", "+", "~":
		return true
	}
	if isLiteralTok(t) {
		return true
	}
	if isWordTok(t) {
		return wordIsValue(t, reservedOperandStarters)
	}
	return false
}

// arithKnows reports whether a tree was read for the text around offset k, so that pos.arithOps says
// whether the operator there is a binary one.
func (p *astPositions) arithKnows(k int) bool {
	for _, r := range p.arithCovered {
		if k >= r[0] && k < r[1] {
			return true
		}
	}
	return false
}

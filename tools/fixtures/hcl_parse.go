package main

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// startPos gives the position of the start of a source. Every fourth source is
// a part of a larger one.
func startPos(i int) hcl.Pos {
	if i%4 == 3 {
		return hcl.Pos{Line: 7, Column: 5, Byte: 100}
	}
	return hcl.InitialPos
}

func span(r hcl.Range) string {
	return position(r.Start.Line, r.Start.Column, r.Start.Byte) + "-" + position(r.End.Line, r.End.Column, r.End.Byte)
}

func diagnostics(diags hcl.Diagnostics) string {
	list := []string{}
	for _, d := range diags {
		subject, context := "none", "none"
		if d.Subject != nil {
			subject = span(*d.Subject)
		}
		if d.Context != nil {
			context = span(*d.Context)
		}
		list = append(list, fmt.Sprintf("%s@%s@%s", d.Summary, subject, context))
	}
	return joined(list)
}

// constant gives the source of an expression and its value without variables,
// or false if blood-hcl does not have all the kinds of expressions in it.
func constant(e hclsyntax.Expression) (string, bool) {
	ok := true
	_ = hclsyntax.VisitAll(e, func(node hclsyntax.Node) hcl.Diagnostics {
		switch node.(type) {
		case *hclsyntax.ParenthesesExpr, *hclsyntax.LiteralValueExpr, *hclsyntax.UnaryOpExpr, *hclsyntax.BinaryOpExpr, *hclsyntax.ConditionalExpr,
			*hclsyntax.ScopeTraversalExpr, *hclsyntax.RelativeTraversalExpr, *hclsyntax.IndexExpr, *hclsyntax.ExprSyntaxError,
			*hclsyntax.TupleConsExpr, *hclsyntax.ObjectConsExpr, *hclsyntax.ObjectConsKeyExpr, *hclsyntax.ForExpr, *hclsyntax.SplatExpr, *hclsyntax.AnonSymbolExpr, hclsyntax.ChildScope:
		default:
			ok = false
		}
		return nil
	})
	if !ok {
		return "", false
	}
	v, _ := e.Value(nil)
	text := "null"
	switch {
	case v.IsNull():
	case !v.IsKnown():
		text = "unknown " + v.Type().FriendlyName()
	case v.Type() == cty.Bool:
		text = fmt.Sprint(v.True())
	case v.Type() != cty.Number:
		text = programFor(v)
	default:
		text = v.AsBigFloat().Text('f', -1)
	}
	return span(e.Range()) + " " + text, true
}

// hclAttributes writes sources that contain only attributes, and
// what Go parses from them.
func hclAttributes(w *bufio.Writer) error {
	configs := []string{
		"", "\n", "a = 1", "a = 1\n", "a = 1\r\nb = true # c\n/* d */ c = null", "\ufeffa = 1\n", "a = 0.1\nb = 1e3\nc = 1.2.3\nd = 1e99999999999\n",
		"a = 123456789012345678901234567890.5", "a = (1)", "a = ((\n1\n))\n", "a = ( # c\n 1 // d\n)\n", "a = (1", "a = ((1)\nb = 2\n", "a = (1 2)\nb = 3\n", "a = ()\nb = 1\n",
		"a =", "a =\nb = 1\n", "a = = 1\nb = 1", "a 1\nb = 1", "a\nb = 1", "a", "= 1\nb = 1", "\"a\" = 1\nb = 1\n", "}\na = 1", "a = 1 b = 2\nc = 3\n", "a = 1, b = 2\nc = 3\n", "a = 1,\nb = 2\n",
		"a = 1\na = 2\na = 3\n", "a = 1 }\nb = 2\n", "a = )\nb = 1\n", "a = [\n]\n}\nb = 1", "a = 'b'\nc = 1\n", "a = 1;\nb = 2;\n", "a = 1 # x", "a = \xff\nb = 1\n",
		"é = 1\ne\u0301 = 2\n", "a = 1 /* x\ny */\nb = 2\n", "a = 1 /* x\ny */ b = 2\n", "a-b_c = 1\n", "# only\n", "a = 1 (2\n3) 4\nb = 5\n", "true = false\n", "a = 1 \u0301\nb = 1", "a = -\nb = 1",
		"a = 1 + 2 * 3\nb = a.b[0].c\n", "a = b ? c : d\ne = 1\n", "a = 1 +\nb = 2\nc = 3\n", "a = b.\nc = 1\n", "a = b[\n1\n]\n", "a = b[1\nc = 1\n]\nd = 1\n", "a = b ?\nc = 1\n", "a = (b\n+ 1)\n", "a = b.1.2\n", "a = -(1)\n",
	}
	expressions := []string{"", "1", " true ", "(1)", "(\n1\n)", "1\n", "1\n2", "1 2", "(1", "1)", ")", "((null))", "# c\n1", "((1)", "1.5.5", "1 # c", "\ufeff1", "= 1"}
	pieces := []string{
		"a", "b", "c", "true", "null", "1", "2.5", "1.2.3", "=", "=", "=", " = ", "(", "(", ")", ")", ",", "}", ";", "\n", "\n", "\n", "\r\n", " ", "# x\n", "// y", "/* z */", "/*\n*/", "a = 1\n", "b = (2)\n", "c = ((", "))\n", "é",
		"+", " - ", "!", " && ", "||", " ? ", " : ", ".", "a.b", "[", "]", "a[0]", "*", "==", "<", "\nb = ", "\nc = ",
	}
	rnd := rand.New(rand.NewSource(1))
	random := func() string {
		var b strings.Builder
		for range 2 + rnd.Intn(16) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		return b.String()
	}
	for range 4000 {
		configs = append(configs, random())
	}
	for range 1500 {
		expressions = append(expressions, random())
	}
	for i, source := range configs {
		start := startPos(i)
		file, diags := hclsyntax.ParseConfig([]byte(source), "f", start)
		body := file.Body.(*hclsyntax.Body)
		if len(body.Blocks) > 0 {
			continue
		}
		attributes := slices.SortedFunc(maps.Values(body.Attributes), func(a, b *hclsyntax.Attribute) int {
			return cmp.Compare(a.SrcRange.Start.Byte, b.SrcRange.Start.Byte)
		})
		list, all := []string{}, true
		for _, a := range attributes {
			value, ok := constant(a.Expr)
			all = all && ok
			list = append(list, strings.Join([]string{a.Name, span(a.SrcRange), span(a.NameRange), span(a.EqualsRange), value}, " "))
		}
		if !all || !supported([]byte(source)) {
			continue
		}
		_, _ = fmt.Fprintf(w, "config\t%s\t%x\t%s\t%s\t%s\n", position(start.Line, start.Column, start.Byte), source,
			diagnostics(diags), span(body.SrcRange)+" "+span(body.EndRange), joined(list))
	}
	for i, source := range expressions {
		start := startPos(i)
		e, diags := hclsyntax.ParseExpression([]byte(source), "f", start)
		value, ok := constant(e)
		if !ok || !supported([]byte(source)) {
			continue
		}
		_, _ = fmt.Fprintf(w, "expression\t%s\t%x\t%s\t%s\n", position(start.Line, start.Column, start.Byte), source, diagnostics(diags), value)
	}
	return nil
}

// supported reports whether the parser of blood-hcl can read all parts of the
// source. It cannot read a template or a call yet.
func supported(source []byte) bool {
	tokens, _ := hclsyntax.LexConfig(source, "", hcl.InitialPos)
	tokens = slices.DeleteFunc(tokens, func(t hclsyntax.Token) bool {
		return t.Type == hclsyntax.TokenComment && !strings.HasSuffix(string(t.Bytes), "\n")
	})
	// A quote or a brace after one of these is not a part of a block.
	starts := []hclsyntax.TokenType{
		hclsyntax.TokenEqual, hclsyntax.TokenOParen, hclsyntax.TokenOBrack, hclsyntax.TokenQuestion, hclsyntax.TokenColon, hclsyntax.TokenBang, hclsyntax.TokenMinus,
		hclsyntax.TokenPlus, hclsyntax.TokenStar, hclsyntax.TokenSlash, hclsyntax.TokenPercent, hclsyntax.TokenAnd, hclsyntax.TokenOr, hclsyntax.TokenEqualOp,
		hclsyntax.TokenNotEqual, hclsyntax.TokenLessThan, hclsyntax.TokenLessThanEq, hclsyntax.TokenGreaterThan, hclsyntax.TokenGreaterThanEq, hclsyntax.TokenFatArrow,
	}
	// The brackets around the token that belong to an expression, and the
	// braces of blocks.
	var open []hclsyntax.TokenType
	inExpression := false
	for i, t := range tokens {
		// Newlines and comments do not matter in parentheses, so look back
		// over all of them.
		at := i - 1
		for at >= 0 && (tokens[at].Type == hclsyntax.TokenNewline || tokens[at].Type == hclsyntax.TokenComment) {
			at--
		}
		before := hclsyntax.TokenNil
		if at >= 0 {
			before = tokens[at].Type
		}
		switch t.Type {
		case hclsyntax.TokenOBrack, hclsyntax.TokenOParen:
			open, inExpression = append(open, t.Type), true
		case hclsyntax.TokenOBrace:
			if inExpression || slices.Contains(starts, before) {
				open, inExpression = append(open, t.Type), true
			}
		case hclsyntax.TokenCBrack, hclsyntax.TokenCParen, hclsyntax.TokenCBrace:
			opposite := map[hclsyntax.TokenType]hclsyntax.TokenType{
				hclsyntax.TokenCBrack: hclsyntax.TokenOBrack, hclsyntax.TokenCParen: hclsyntax.TokenOParen, hclsyntax.TokenCBrace: hclsyntax.TokenOBrace,
			}
			if len(open) > 0 && open[len(open)-1] == opposite[t.Type] {
				open = open[:len(open)-1]
				inExpression = len(open) > 0
			}
		}
		switch t.Type {
		case hclsyntax.TokenOQuote, hclsyntax.TokenOHeredoc:
			// A quote in an object can be a key.
			inObject := len(open) > 0 && open[len(open)-1] == hclsyntax.TokenOBrace
			afterWord := at >= 0 && slices.Contains([]string{"in", "if"}, string(tokens[at].Bytes))
			if inObject || inExpression && (afterWord || before == hclsyntax.TokenComma) || slices.Contains(starts, before) {
				return false
			}
		case hclsyntax.TokenOParen, hclsyntax.TokenDoubleColon:
			if before == hclsyntax.TokenIdent {
				return false
			}
		}
	}
	return true
}

// hclRanges writes the results of the operations on pairs of ranges.
func hclRanges(w *bufio.Writer) error {
	pos := func(n int) hcl.Pos { return hcl.Pos{Line: 1, Column: n + 1, Byte: n} }
	var ranges []hcl.Range
	for from := range 5 {
		for to := from; to < 5; to++ {
			ranges = append(ranges, hcl.Range{Filename: "f", Start: pos(from), End: pos(to)})
		}
	}
	ranges = append(ranges, hcl.Range{Filename: "f", Start: pos(1), End: hcl.Pos{Line: 2, Column: 1, Byte: 9}})
	for _, a := range ranges {
		_, _ = fmt.Fprintf(w, "one\t%s\t%s\t%t\t%t\n", span(a), a, a.Empty(), a.ContainsPos(pos(2)))
		for _, b := range ranges {
			before, overlap, after := a.PartitionAround(b)
			_, _ = fmt.Fprintf(w, "two\t%s\t%s\t%t\t%s\n", span(a), span(b), a.Overlaps(b), strings.Join([]string{
				span(hcl.RangeBetween(a, b)), span(hcl.RangeOver(a, b)), span(a.Overlap(b)), span(before), span(overlap), span(after),
			}, " "))
		}
	}
	return nil
}

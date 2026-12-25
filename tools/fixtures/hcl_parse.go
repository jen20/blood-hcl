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

// literal gives the value of an expression, or false if the expression has
// parts other than literals and parentheses.
func literal(e hclsyntax.Expression) (string, bool) {
	inner := e
	for {
		p, ok := inner.(*hclsyntax.ParenthesesExpr)
		if !ok {
			break
		}
		inner = p.Expression
	}
	if _, ok := inner.(*hclsyntax.LiteralValueExpr); !ok {
		return "", false
	}
	v, diags := e.Value(nil)
	text := "null"
	switch {
	case diags.HasErrors():
		return "", false
	case v.IsNull():
	case !v.IsKnown():
		text = "unknown " + v.Type().FriendlyName()
	case v.Type() == cty.Bool:
		text = fmt.Sprint(v.True())
	default:
		text = v.AsBigFloat().Text('f', -1)
	}
	return span(e.Range()) + " " + text, true
}

// hclAttributes writes sources that contain only attributes with literals,
// and what Go parses from them.
func hclAttributes(w *bufio.Writer) error {
	configs := []string{
		"", "\n", "a = 1", "a = 1\n", "a = 1\r\nb = true # c\n/* d */ c = null", "\ufeffa = 1\n", "a = 0.1\nb = 1e3\nc = 1.2.3\nd = 1e99999999999\n",
		"a = 123456789012345678901234567890.5", "a = (1)", "a = ((\n1\n))\n", "a = ( # c\n 1 // d\n)\n", "a = (1", "a = ((1)\nb = 2\n", "a = (1 2)\nb = 3\n", "a = ()\nb = 1\n",
		"a =", "a =\nb = 1\n", "a = = 1\nb = 1", "a 1\nb = 1", "a\nb = 1", "a", "= 1\nb = 1", "\"a\" = 1\nb = 1\n", "}\na = 1", "a = 1 b = 2\nc = 3\n", "a = 1, b = 2\nc = 3\n", "a = 1,\nb = 2\n",
		"a = 1\na = 2\na = 3\n", "a = 1 }\nb = 2\n", "a = )\nb = 1\n", "a = [\n]\n}\nb = 1", "a = 'b'\nc = 1\n", "a = 1;\nb = 2;\n", "a = 1 # x", "a = \xff\nb = 1\n",
		"é = 1\ne\u0301 = 2\n", "a = 1 /* x\ny */\nb = 2\n", "a = 1 /* x\ny */ b = 2\n", "a-b_c = 1\n", "# only\n", "a = 1 (2\n3) 4\nb = 5\n", "true = false\n", "a = 1 \u0301\nb = 1", "a = -\nb = 1",
	}
	expressions := []string{"", "1", " true ", "(1)", "(\n1\n)", "1\n", "1\n2", "1 2", "(1", "1)", ")", "((null))", "# c\n1", "((1)", "1.5.5", "1 # c", "\ufeff1", "= 1"}
	pieces := []string{
		"a", "b", "c", "true", "null", "1", "2.5", "1.2.3", "=", "=", "=", " = ", "(", "(", ")", ")", ",", "}", ";", "\n", "\n", "\n", "\r\n", " ", "# x\n", "// y", "/* z */", "/*\n*/", "a = 1\n", "b = (2)\n", "c = ((", "))\n", "é",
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
			value, ok := literal(a.Expr)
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
		value, ok := literal(e)
		if !ok || !supported([]byte(source)) {
			continue
		}
		_, _ = fmt.Fprintf(w, "expression\t%s\t%x\t%s\t%s\n", position(start.Line, start.Column, start.Byte), source, diagnostics(diags), value)
	}
	return nil
}

// supported reports whether the parser of blood-hcl can read all parts of the
// source. It cannot read an operator, a variable or a call yet.
func supported(source []byte) bool {
	tokens, _ := hclsyntax.LexConfig(source, "", hcl.InitialPos)
	tokens = slices.DeleteFunc(tokens, func(t hclsyntax.Token) bool {
		return t.Type == hclsyntax.TokenComment && !strings.HasSuffix(string(t.Bytes), "\n")
	})
	keyword := func(t hclsyntax.Token) bool {
		return t.Type == hclsyntax.TokenIdent && slices.Contains([]string{"true", "false", "null"}, string(t.Bytes))
	}
	for i, t := range tokens[1:] {
		// Newlines and comments do not matter in parentheses, so look back
		// over all of them.
		at := i
		for at > 0 && (tokens[at].Type == hclsyntax.TokenNewline || tokens[at].Type == hclsyntax.TokenComment) {
			at--
		}
		before := tokens[at]
		switch {
		case slices.Contains([]hclsyntax.TokenType{hclsyntax.TokenEqualOp, hclsyntax.TokenStar, hclsyntax.TokenSlash}, t.Type):
			return false
		case t.Type == hclsyntax.TokenIdent && !keyword(t) && (before.Type == hclsyntax.TokenEqual || before.Type == hclsyntax.TokenOParen):
			return false
		case before.Type == hclsyntax.TokenIdent && t.Type == hclsyntax.TokenOParen:
			return false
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

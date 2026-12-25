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

// expressionVariables are the variables of the outermost context in
// expressions.tsv, as the programs that containers.go describes.
var expressionVariables = map[string]string{
	"n": "n:2", "neg": "n:-1", "half": "n:1.5", "zero": "n:0", "s": "s:hi", "two": "s:2", "yes": "s:true", "t": "true", "f": "false",
	"nul": "dynamic null", "nuln": "number null", "nulb": "bool null", "nuls": "string null", "null_list": "number list null",
	"u": "dynamic unknown", "un": "number unknown", "low": "number notnull >=1 <=5", "high": "number unknown >3 <9", "far": "number notnull >=7",
	"us": "string unknown", "ub": "bool unknown", "ubn": "bool notnull", "ul": "number list unknown", "um": "number map unknown",
	"uo": "number string object/a,b unknown", "ut": "number string tuple/2 unknown", "short": "string list notnull len>=1 len<=3", "long": "string list unknown len>=2 len<=9",
	"l": "n:1 n:2 n:3 [3]", "le": "number emptylist", "ls": "s:a s:b [2]", "lo": "n:1 s:x <a,b> n:2 s:y <a,b> [2]", "so": "n:1 <a> #1", "ss": "s:a s:b #2", "set_u": "s:a string unknown #2",
	"m": "n:1 n:2 {a,b}", "me": "string emptymap", "mm": "s:p {a} s:q {b} {a,b}", "tu": "n:1 s:x true (3)", "te": "(0)", "tn": "s:1 s:2 (2)",
	"o": "n:1 n:5 n:6 [2] s:v <a> s:zero <a,list,o,zero>", "oe": "<>", "o1": "n:1 <0>", "o2": "n:1 s:x <a,b>", "o3": "n:1 true (1) <a,b>", "o4": "s:x s:y <a,b>",
	"mn": "n:2 mark/x", "mt": "true mark/y", "mf": "false mark/z", "mnul": "bool null mark/x", "mu": "bool unknown mark/w", "mun": "number unknown mark/w >=0", "mi": "n:0 mark/k", "mka": "s:a mark/k",
	"ml": "n:1 mark/x n:2 [2] mark/y", "mo": "n:1 mark/x s:v <a,b> mark/y", "mm1": "s:v mark/x {a} mark/y", "deep": "n:1 mark/x n:2 [2]", "mul": "number list unknown mark/w", "md": "dynamic unknown mark/w",
	"é": "s:accent", "door": "c:door:7", "doors": "c:door:7 c:door:8 [2]", "und": "capsule/door unknown", "opt": "string number object/a,b? unknown", "optl": "string number object/a,b? list unknown", "dyn": "dynamic list unknown", "nested": "s:end <c> <b> <a>",
}

// evaluationContext gives a context with a parent and a grandparent. It hides
// one variable of the grandparent, and adds one.
func evaluationContext() *hcl.EvalContext {
	root := &hcl.EvalContext{Variables: map[string]cty.Value{}}
	for name, program := range expressionVariables {
		root.Variables[name] = valueOf(program)
	}
	child := root.NewChild().NewChild()
	child.Variables = map[string]cty.Value{"half": cty.NumberFloatVal(0.5), "inner": cty.StringVal("in")}
	return child
}

func traversalText(t hcl.Traversal) string {
	var b strings.Builder
	for i, step := range t {
		if i > 0 {
			b.WriteByte(' ')
		}
		switch step := step.(type) {
		case hcl.TraverseRoot:
			b.WriteString(step.Name)
		case hcl.TraverseAttr:
			b.WriteString("." + step.Name)
		case hcl.TraverseIndex:
			b.WriteString("[" + programFor(step.Key) + "]")
		case hcl.TraverseSplat:
			b.WriteString("[*]")
		}
		b.WriteString("@" + span(step.SourceRange()))
	}
	return cmp.Or(b.String(), "none")
}

func traversalTexts(all []hcl.Traversal) string {
	list := []string{}
	for _, t := range all {
		list = append(list, traversalText(t))
	}
	return joined(list)
}

// valueSummary describes a value as a diagnostic keeps it.
func valueSummary(v cty.Value) string {
	switch t := v.Type(); {
	case v.IsMarked():
		return "marked"
	case v.IsNull():
		return "null " + t.FriendlyName()
	case !v.IsKnown():
		return "unknown " + t.FriendlyName()
	case t.IsPrimitiveType():
		return programFor(v)
	case t.IsCapsuleType():
		return "capsule " + t.FriendlyName()
	case t.IsObjectType():
		return fmt.Sprintf("object %d", len(t.AttributeTypes()))
	default:
		return fmt.Sprintf("%s %d", t.FriendlyName(), v.LengthInt())
	}
}

// evaluationDiagnostics also describes the expression of each diagnostic, and
// the variables in it.
func evaluationDiagnostics(diags hcl.Diagnostics) string {
	list := []string{}
	for _, d := range diags {
		text := diagnostics(hcl.Diagnostics{d})
		if d.Expression != nil {
			text += "@" + span(d.Expression.Range())
			for _, t := range d.Expression.Variables() {
				if v, problems := t.TraverseAbs(d.EvalContext); !problems.HasErrors() {
					text += "@" + traversalText(t) + "=" + valueSummary(v)
				}
			}
		}
		list = append(list, text+callDetails(d))
	}
	return joined(list)
}

// evaluationText gives the value and the diagnostics of an expression. The result
// is false if go-cty panics, or gives different results each time.
func evaluationText(e hclsyntax.Expression, ctx *hcl.EvalContext) (string, bool) {
	evaluate := func() string {
		return attempt(func() string {
			v, diags := e.Value(ctx)
			return programFor(v) + "\t" + evaluationDiagnostics(diags)
		})
	}
	text := evaluate()
	for range 12 {
		if text == failed || evaluate() != text {
			return "", false
		}
	}
	return text, true
}

// expressionText gives the results of the operations on an expression. The
// result is false if there is no [evaluationText].
func expressionText(e hclsyntax.Expression, ctx *hcl.EvalContext) (string, bool) {
	text, ok := evaluationText(e, ctx)
	if !ok {
		return "", false
	}
	t, _ := hcl.AbsTraversalForExpr(e)
	return strings.Join([]string{
		span(e.Range()) + " " + span(e.StartRange()), text, traversalTexts(e.Variables()), traversalText(t), cmp.Or(hcl.ExprAsKeyword(e), "none"),
	}, "\t"), true
}

// hasInfinity reports whether the remainder in the expression can have an
// infinite operand. The README describes the difference.
func hasInfinity(source string) bool {
	return strings.Contains(source, "%") && (strings.Contains(source, "/") || strings.Contains(source, "%zero") || strings.Contains(source, "% zero"))
}

func randomOperand(rnd *rand.Rand, names []string) string {
	switch rnd.Intn(12) {
	case 0:
		return []string{"true", "false", "null"}[rnd.Intn(3)]
	case 1, 2:
		return []string{"0", "1", "2", "3.5", "1e2", "4"}[rnd.Intn(6)]
	default:
		return names[rnd.Intn(len(names))]
	}
}

func randomExpression(rnd *rand.Rand, names []string, depth int) string {
	if depth == 0 {
		return randomOperand(rnd, names)
	}
	inner := func() string { return randomExpression(rnd, names, rnd.Intn(depth)) }
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	switch rnd.Intn(14) {
	case 0:
		return "(" + inner() + ")"
	case 1:
		return pick("-", "!") + inner()
	case 2, 3:
		return inner() + " ? " + inner() + " : " + inner()
	case 4:
		return pick(names...) + "." + pick("a", "b", "o.a", "zero", "0", "1", "a.b.c", "list.1")
	case 5:
		return pick(names...) + "[" + inner() + "]"
	case 6:
		return "(" + inner() + ")" + pick(".a", "[0]", "[n]", ".b", "[mi]", ".0")
	case 7, 8:
		return inner() + pick(" && ", " || ") + inner()
	default:
		return inner() + pick(" + ", " - ", " * ", " / ", " % ", " < ", " <= ", " > ", " >= ", " == ", " != ", "==", "-", "*") + inner()
	}
}

// hclExpressions writes the results of the operations on expressions and
// traversals. The kinds of rows are "variable", "value", "alone" for an
// evaluation without a context, "traversal", "pattern", "path" and
// "suggestion".
func hclExpressions(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	names := slices.Sorted(maps.Keys(expressionVariables))
	for _, name := range names {
		line("variable", name, expressionVariables[name])
	}
	sources := []string{
		"nope", "nope.a.b", "neg2", "inner", "half", "innr", "(n)", "((n)).a", "a.b.c", "nested.a.b.c", "nested.a.b.c.d", "nested.x.b.c", "(nested.a).b.c", "((nested).a).b", "true.a", "null.a", "null[0]", "null[0].b", "(null)", "1.a", "1 .a", "1[0]", "true[1]",
		"n + 1 * 2", "1 + 2 + 3 * 4 - 5", "2 * 3 + 4", "1 - 2 - 3", "8 / 2 / 2", "1 < 2 == true", "1 == 1 && 2 == 2 || false", "true || false && false", "1 + 2 < 4 && 3 >= 2 != false", "!t == f", "-n + 1", "- -n", "--n", "!!t", "-l[0]", "!o.a", "-o.list[1]",
		"t ? 1 : 2", "f ? 1 : 2", "t ? f ? 1 : 2 : 3", "f ? 1 : t ? 2 : 3", "t ? 1 : t ? 2 : 3", "t || f ? 1 + 1 : 2 * 2", "(t ? n : s).a", "t ? 1", "t ? 1 :", "t ?", "t ? : 1", "t ? 1 2", "t ? (1 : 2", "1 + ", "1 + * 2", "1 * 2 + ", "1 + 2 * ", "a || b + ", "1 +\n2", "(1 +\n2)", "a.", "a..b", "a...", "a.b.", "a.b. + 1",
		"(a.).b", "a.b..c.d", "a[", "a[]", "a[1", "a[1 2]", "a[1].", "a[1.2.3].", "a[b.].c", "a[b.", "a[)]", "a[(]", "a.1.2", "a.1.b", "l.0", "l.0.1", "lo.0.a", "lo.0.1.a", "l.5", "a.1.2.", "a[b][c].d", "l[n-1]", "l[l[0]]", "l[l[l[0]]]", "lo[l[0]].b", "o[mka]", "l[mi]", "ml[mi]", "ml[0]", "ml[1]", "mo.a", "mo.b", "mo[mka]", "mm1.a", "mm1[mka]", "deep[0]", "deep[un]", "mul[0]", "mul[mi]", "md.a", "md[0]", "md[mi]", "ml[un]", "m[mka]",
		"l[half]", "l[neg]", "l[3]", "le[0]", "l[s]", "l[two]", "l[t]", "m[s]", "m[n]", "m[t]", "m[nul]", "m[u]", "l[u]", "u[u]", "nul[u]", "u[nul]", "tu[1]", "tu[3]", "tu[un]", "te[0]", "tu[half]", "o[0]", "o1[0]", "o[us]", "o[u]", "uo[s]", "uo.a", "uo.z", "um.a", "um[us]", "ul[0]", "ul[9]", "ut[0]", "ut[1]", "ut[2]", "ut[un]", "ss[0]", "ss.a", "so.a", "so[0]", "lo.a", "lo.z", "l.a", "s.a", "s[0]", "n[0]", "null_list[0]", "null_list.a", "me.a", "é", "o.o.a", "o.o[mka]", "l[1e99]", "l[-1]", "set_u == ss",
		"t ? null : 1", "t ? 1 : null", "f ? 1 : null", "f ? null : null", "t ? nul : l", "ub ? 1 : 2", "ub ? 1 : 1", "ub ? low : 9", "ub ? low : high", "ub ? high : low", "ub ? low : far", "ub ? un : low", "ub ? nuln : 1", "ub ? nuln : nuln", "ub ? null : null", "ub ? null : 1", "ub ? l : le", "ub ? ls : short", "ub ? short : long", "ub ? long : ls", "ub ? null_list : l", "ub ? m : um", "ub ? ss : ss", "ub ? set_u : ss", "ub ? s : us", "ub ? s : n", "u ? 1 : 2", "u ? s : s", "un ? 1 : 2", "mu ? 1 : 2", "mt ? mn : 3", "mf ? mn : 3", "mt ? 3 : mn", "mu ? mn : ml", "mu ? ml : ml",
		"nul ? 1 : 2", "nulb ? 1 : 2", "mnul ? 1 : 2", "s ? 1 : 2", "yes ? 1 : 2", "n ? 1 : 2", "l ? 1 : 2", "ul ? 1 : 2", "t ? 1 : s", "t ? s : 1", "t ? two : 1", "t ? 1 : t", "t ? l : 1", "t ? o : l", "t ? o : 1", "t ? o1 : o", "t ? o2 : o3", "t ? o3 : o2", "t ? tu : te", "t ? tu : tn", "t ? tn : tu", "t ? lo : l", "t ? l : m", "t ? m : o2", "t ? o4 : m", "f ? ls : l", "t ? ls : l", "f ? tn : l", "t ? ss : ls", "t ? mm : m", "t ? nope : 1", "f ? nope : 1", "nope ? 1 : 2", "nope ? nope : l", "t ? s.a : 1", "f ? s.a : 1", "s.a ? n.b : s.c", "t ? l : s.a", "t ? u : 1", "f ? u : 1", "ub ? u : 1",
		"nope && nope2", "nope || t", "t || nope", "f && nope", "nope && f", "t && nope", "nope && t", "f || nope", "nope || f", "ub && nope", "nope && ub", "ub || nope", "ub && ub", "ub || ub", "ub && f", "ub && t", "ub || t", "ub || f", "nulb && t", "t && nulb", "nulb || t", "f || nulb", "nulb && nulb", "nulb || nulb", "ub && nulb", "nulb || ub", "nul && nul", "s && t", "t && s", "yes && t", "s && nope", "n && l", "nope && l", "mt && mf", "mt || mf", "mu && mf", "mu || mt", "mu && mu", "mt && ub", "mf && nope", "mt && nope", "u && t", "u || u",
		"n + s", "s + n", "s + s", "two + two", "n + nul", "nul + nul", "n + nuln", "un + nuln", "nuln + un", "n + un", "low + 1", "low + low", "mn + 1", "mn + mun", "n + l", "l + nope", "nope + l", "nope + nope", "mn + nope", "1 / 0", "0 / 0", "1 / 0 - 1 / 0", "1 / 0 * 0", "-1 / 0", "5 % 3", "-5 % 3", "5.5 % 2", "un % 2", "u + 1", "-u", "-s", "-two", "-nul", "-nuln", "-un", "-mn", "-low", "-nope", "-l", "!s", "!yes", "!nul", "!nulb", "!ub", "!mt", "!mu", "-mun", "-(mun)", "!n", "!nope", "!u",
		"low < 6", "low < 5", "low < 1", "low <= 5", "low > 0", "low >= 1", "far > low", "high < low", "un < 1", "u < 1", "nuln < 1", "1 < nuln", "un < nuln", "s < 1", "two < 3", "mn < 3", "mun < 0", "l < 1",
		"n == 2", "n == two", "n != two", "nul == nul", "nul == nuln", "nul == 1", "l == l", "l == le", "l != ls", "u == 1", "u == u", "u == nul", "un == 1", "low == 9", "low == nuln", "us == nul", "deep == deep", "deep == l", "mn == mn", "ml != l", "o == o", "o2 == o4", "nope == nope", "nope == 1", "null == null", "true == true", "tu == te",
		"door[0]", "door[s]", "door.a", "door[us]", "door[nul]", "door[u]", "und[0]", "und.a", "doors[0]", "doors[1] == door", "doors[0] == door", "door + 1", "!door", "t ? door : 1", "t ? door : und", "ub ? door : und", "ub ? door : door", "door ? 1 : 2", "l[door]", "m[door]", "o[door]", "door == n", "deep == null", "nul != deep", "deep == u",
		"t ? opt : opt", "ub ? opt : opt", "t ? opt : null", "f ? opt : null", "f ? null : opt", "t ? null : optl", "f ? optl : null", "t ? null : opt", "ub ? null : opt", "ub ? optl : optl", "f ? optl : optl", "t ? dyn : dyn", "ub ? dyn : dyn", "nul ? opt : null", "l ? null : opt", "t ? null : mo", "ub ? mo : null", "f ? mo : null", "nul ? tu : null",
	}
	rnd := rand.New(rand.NewSource(10))
	for range 1300 {
		sources = append(sources, randomExpression(rnd, names, 1+rnd.Intn(4)))
	}
	pieces := []string{
		"n", "l", "o", "a", "t", "true", "null", "1", "0", "2.5", "1.2.3", ".", ".", ".a", ".0", "[", "[", "]", "]", "(", "(", ")", ")", "?", "?", ":", ":", "+", "-", "!", "*", "/", "%", "&&", "||", "==", "<", ">=", " ", "\n", "=", ",", "# x\n", "/* z */", "$", "|", "é",
	}
	for range 5000 {
		var b strings.Builder
		for range 2 + rnd.Intn(12) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		sources = append(sources, b.String())
	}
	// A chain that owns the value at its start.
	for _, name := range names {
		for _, steps := range []string{".a", ".a.a", ".b", "[0]", "[0].a", "[1][0]", "[s]", "[mka].b", "[mi]", "[un]", "[us]", "[us].a", "[u].a", "[2]"} {
			sources = append(sources, "(t ? "+name+" : null)"+steps)
		}
		sources = append(sources, "(mt ? "+name+" : null).a[mi]", "((t ? "+name+" : null).a).b[0]")
	}
	ctx := evaluationContext()
	seen := map[string]bool{}
	for i, source := range sources {
		if seen[source] || hasInfinity(source) {
			continue
		}
		seen[source] = true
		start := startPos(i)
		e, diags := hclsyntax.ParseExpression([]byte(source), "f", start)
		kind, scope := "value", ctx
		if i%9 == 8 {
			kind, scope = "alone", nil
		}
		if hasLostCall(e) {
			continue
		}
		if text, ok := expressionText(e, scope); ok {
			line(kind, position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source), diagnostics(diags), text)
		}
	}
	hclTraversals(line, rnd)
	hclPaths(line, rnd, ctx.Parent().Parent())
	hclSuggestions(line, rnd)
	return nil
}

// hclSuggestions writes whether the error for an unknown variable suggests the
// name of the only variable that there is.
func hclSuggestions(line func(fields ...string), rnd *rand.Rand) {
	letters := []rune("abcé")
	word := func() []rune {
		text := []rune{}
		for range 1 + rnd.Intn(6) {
			text = append(text, letters[rnd.Intn(len(letters))])
		}
		return text
	}
	for range 400 {
		name := word()
		other := slices.Clone(name)
		for range rnd.Intn(5) {
			at := rnd.Intn(len(other) + 1)
			switch {
			case rnd.Intn(2) == 0:
				other = slices.Insert(other, at, letters[rnd.Intn(len(letters))])
			case at < len(other) && len(other) > 1:
				other = slices.Delete(other, at, at+1)
			}
		}
		if slices.Equal(name, other) {
			other = word()
		}
		e, _ := hclsyntax.ParseExpression([]byte(string(name)), "f", hcl.InitialPos)
		_, diags := e.Value(&hcl.EvalContext{Variables: map[string]cty.Value{string(other): cty.True}})
		suggests := len(diags) > 0 && strings.Contains(diags[0].Detail, "Did you mean")
		line("suggestion", string(name), string(other), fmt.Sprint(suggests))
	}
}

func hclTraversals(line func(fields ...string), rnd *rand.Rand) {
	sources := []string{
		"", "a", "1", "a.b", "a.b.c", "a[0]", "a[1.5]", "a[1.2.3]", "a[1.2.3].b", `a["b"]`, `a["b"].c[0]`, `a["\n${x}"]`, `a["b`, `a["b"`, `a["b" c]`, "a[0", "a[0 1]", "a[b]", "a[]", "a[*]", "a[*].b", "a[*", "a[* 1].b", "a.*", "a.*.b", "a.1", "a.", "a b", "a\n.b", "a[\n0\n]", " a . b ", "true", "a.true", "null[0]", "é.é", "a # c\n.b", "a+b", "a[-1]", "*", "a.b[", "a[0]]", "\ufeffa.b",
	}
	pieces := []string{"a", "b", ".", ".", ".b", "[0]", "[", "]", "1", "*", "[*]", `"x"`, `["y"]`, `"`, " ", "\n", "1.2.3", "+", "é"}
	for range 700 {
		text := "a"
		for range rnd.Intn(9) {
			text += pieces[rnd.Intn(len(pieces))]
		}
		sources = append(sources, text)
	}
	for i, source := range sources {
		start := startPos(i)
		at, hex := position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source)
		t, diags := hclsyntax.ParseTraversalAbs([]byte(source), "f", start)
		line("traversal", at, hex, diagnostics(diags), traversalText(t))
		t, diags = hclsyntax.ParseTraversalAbsPattern([]byte(source), "f", start)
		line("pattern", at, hex, diagnostics(diags), traversalText(t))
	}
}

// hclPaths applies paths of cty to the variables.
func hclPaths(line func(fields ...string), rnd *rand.Rand, ctx *hcl.EvalContext) {
	steps := []string{".a", ".b", ".o", ".list", "n:0", "n:1", "n:9", "s:a", "s:zero", "s:1", "number unknown", "dynamic null", "s:a mark/k", "n:0 mark/k", "dynamic unknown", "true"}
	for _, name := range slices.Sorted(maps.Keys(ctx.Variables)) {
		for n := range 9 {
			parts := []string{}
			for range n / 3 {
				parts = append(parts, steps[rnd.Intn(len(steps))])
			}
			parts = append(parts, steps[rnd.Intn(len(steps))])
			path := strings.Join(parts, ";")
			subject := hcl.Range{Filename: "f", Start: hcl.InitialPos, End: hcl.InitialPos}
			v, diags := hcl.ApplyPath(ctx.Variables[name], pathOf(path), &subject)
			line("path", name, path, programFor(v), diagnostics(diags))
		}
	}
}

package main

import (
	"bufio"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// collectionVariables are the variables of collections.tsv, with those of
// expressionVariables.
var collectionVariables = map[string]string{
	"ll": "n:1 n:2 [2] n:3 [1] [2]", "lle": "number list emptylist", "loo": "n:1 <b> [1] <a> n:2 <b> [1] <a> [2]", "tt": "n:1 (1) s:x s:y (2) (2)", "ult": "number string tuple/2 list unknown",
	"uoo": "number object/b list object/a unknown", "uno": "number object/a notnull", "nulo": "number object/a null", "null_set": "number set null", "null_tuple": "number tuple/1 null", "null_map": "number map null",
	"uset": "string set unknown len>=1 len<=4", "one_long": "string list notnull len>=2 len<=2", "mset": "s:a s:b #2 mark/x", "mtu": "n:1 mark/x n:2 (2) mark/y", "mmap": "n:1 n:2 {a,b} mark/y", "mnull": "number object/a null mark/x",
	"mone": "n:1 <a> mark/y", "bools": "true false true [3]", "bu": "true bool unknown false (3)", "bn": "true bool null (2)", "bm": "true mark/x false mark/w (2)", "keys": "s:a s:b s:a (3)", "ku": "s:a string unknown (2)", "kn": "s:a string null (2)", "km": "s:a mark/x s:b (2)",
	"dyn": "dynamic unknown n:1 (2)", "ule": "number list emptylist", "lnull": "number list null [1]", "lu": "number unknown [1]", "uel": "dynamic list unknown",
}

func collectionContext() *hcl.EvalContext {
	root := evaluationContext()
	for name, program := range collectionVariables {
		root.Parent().Parent().Variables[name] = valueOf(program)
	}
	return root
}

// staticText gives what static analysis reads from an expression: a traversal
// pattern, the elements of a tuple, and the pairs of an object.
func staticText(e hcl.Expression) string {
	t, _ := hcl.AbsTraversalPatternForExpr(e)
	elements, pairs := "none", "none"
	if list, diags := hcl.ExprList(e); !diags.HasErrors() {
		elements = "list"
		for _, x := range list {
			elements += ";" + span(x.Range())
		}
	}
	if list, diags := hcl.ExprMap(e); !diags.HasErrors() {
		pairs = "map"
		for _, x := range list {
			name, _ := hcl.AbsTraversalForExpr(x.Key)
			pairs += ";" + span(x.Key.Range()) + " " + traversalText(name) + "=" + span(x.Value.Range())
		}
	}
	return traversalText(t) + "\t" + elements + "\t" + pairs
}

func randomCollection(rnd *rand.Rand, names []string, depth int) string {
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	if depth == 0 {
		return pick("x", "k", "y", "x.a", "x[0]", "1", "true", "null", "[]", "{}", "x[*]", pick(names...), pick(names...), pick(names...))
	}
	inner := func() string { return randomCollection(rnd, names, rnd.Intn(depth)) }
	loop := func(tuple bool) string {
		s := "for " + pick("x", "k, x", "x, y", "x, x", "y") + " in " + pick(inner(), pick(names...)) + " : "
		if !tuple {
			s += pick("k", "x", "y", "x.a", inner(), "\"\" == x") + " => "
			s = strings.ReplaceAll(s, "\"\" == x", "x == x")
		}
		s += inner()
		if !tuple && rnd.Intn(3) == 0 || rnd.Intn(30) == 0 {
			s += "..."
		}
		return s + pick("", "", " if true", " if x == k", " if "+inner(), " if x", " if x != 1", " if k == 0")
	}
	key := func() string {
		return pick("a", "b", "c", "true", "null", "1", "a.b", "(a)", "(s)", "(us)", "(nul)", "(mka)", "(l)", "(nope)", "(x)", "(n + 1)", inner())
	}
	switch rnd.Intn(12) {
	case 0, 1:
		return "[" + inner() + pick("", ",", ", "+inner(), ",\n"+inner()) + "]"
	case 2, 3:
		return "{" + key() + pick(" = ", ":", " : ") + inner() + pick("", ",", "\n", ", "+key()+" = "+inner(), "\n"+key()+" = "+inner()+"\n") + "}"
	case 4, 5:
		return "[" + loop(true) + "]"
	case 6, 7:
		return "{" + loop(false) + "}"
	case 8, 9, 10:
		steps := []string{"[*]", "[*]", ".*", ".a", ".b", "[0]", ".0", "[*].a", ".*.a", "[n]", "[x]", ".*.0"}
		s := pick(pick(names...), pick(names...), "("+inner()+")", inner()) + pick("[*]", ".*")
		for range rnd.Intn(4) {
			s += pick(steps...)
		}
		return s
	default:
		return inner() + pick(" == ", " != ", " && ", " ? 1 : ", " + ") + inner()
	}
}

// randomLoops gives `for` expressions in the conditions of others, and splats in
// the keys of others. Go evaluates these parts more than once.
func randomLoops(rnd *rand.Rand, depth int) string {
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	name := func() string { return pick("x", "y", "z", "w") }
	if depth == 0 {
		return pick("true", "false", "[1]", "[1]", "x", "y", "z", name()+" == "+name(), name()+" == 1", "nope", "null", "mt", "ub", "us", "[x, y]")
	}
	inner := randomLoops(rnd, depth-1)
	collection := func() string {
		return pick("[1]", "[1]", "[1, 2]", "l", "["+name()+"]", "["+name()+", 1]", "[true]", "[mka]", "ul", "mset", "bu", "{a = 1}", "mul", name(), "[u]", "[[1]]")
	}
	switch rnd.Intn(10) {
	case 0:
		return pick("ll", "l", "[[1]]", "[[1, 2], [3]]", "ul", "mtu", "un", "mone", "tt") + pick("[*]", ".*") + "[" + inner + "]" + pick("", "[0]", "[*]")
	case 1:
		return "[for " + pick("", "k, ") + name() + " in " + pick(collection(), inner) + ": " + pick(name(), inner) + "]"
	case 2:
		return "(" + inner + pick(" ? ", " == [1] ? ") + pick(name(), "1", "nope") + " : " + pick(name(), "1") + ")"
	default:
		condition := pick("", name()+" == 1 && ", name()+" == "+name()+" && ", "true || ", name()+" || ", "k == 0 && ", "[x, y] != ") + inner + pick("", " == [1]", " != []", " == [1, 2]", "[0]")
		if rnd.Intn(4) == 0 {
			return "{for k, " + name() + " in " + collection() + ": k => " + pick(name(), inner) + " if " + condition + "}"
		}
		return "[for " + pick("", "", "k, ") + name() + " in " + collection() + ": " + pick("1", "1", name(), "nope") + " if " + condition + "]"
	}
}

// hclCollections writes the results of the operations on tuples, objects,
// `for` expressions and splats, as hclExpressions does. Each row also has the
// result of staticText.
func hclCollections(w *bufio.Writer) error {
	all := maps.Clone(expressionVariables)
	maps.Copy(all, collectionVariables)
	names := slices.Sorted(maps.Keys(all))
	sources := []string{
		"[]", "[1]", "[1,]", "[,]", "[1,,2]", "[1 2]", "[1", "[1,", "[", "[1, 2, 3]", "[\n1,\n2\n]", "[1\n2]", "[1\n,2]", "([1])", "[1][0]", "[1, 2].1", "[[1], [2, 3]]", "[a.]", "[a., 2]", "[nope, 1, nope2]", "[(1, 2)]", "[1}", "[1)]", "[mn]", "[[]]", "a[[1]]", "l[[0][0]]", "[# c\n1 # d\n]",
		"{}", "{a = 1}", "{a: 1}", "{a = 1, b = 2}", "{a = 1\nb = 2}", "{\na = 1\n\n\nb = 2\n}", "{a = 1,\nb = 2,}", "{a = 1,,}", "{a = 1 b = 2}", "{a}", "{a,}", "{a\n}", "{a b}", "{a 1}", "{a =", "{a = 1", "{a", "{", "{a = }", "{= 1}", "{a = 1, a = 2}", "{a = nope, a = 2}", "{a = 1}.a", "{a = 1}[mka]", "{a.b = 1}", "{(o.s) = 1}", "{o.s = 1, nope = nope}", "{(nope) = 1, (nope) = nope2}",
		"{true = 1, null = 2, false = 3}", "{(null) = 1}", "{(nuls) = nope}", "{1 = 2}", "{1.5 = 2}", "{-1 = 2}", "{(n) = 1}", "{n = 1}", "{(t) = 1}", "{(l) = 1}", "{(us) = 1}", "{(u) = 1}", "{(mu) = 1}", "{(mka) = 1}", "{(mka) = 1, (mn) = 2}", "{(mka) = 1, (us) = 2}", "{(mnul) = 1}", "{(s): 1}", "{s ? a : b = 1}", "{t ? s : two = 1}", "{l[0] = 1}", "{(l)[0] = 1}", "{(l[0]) = 1}", "{l[n-1] = 1}", "{a = 1 = 2}", "{a = 1; b = 2}", "{a.0 = 1}", "{foo1.2_bar = 1}", "{a[*] = 1}", "{a[*].b = 1}", "{a.*.b = 1}", "{(a)[*] = 1}", "{true.a = 1}", "{é = 1}", "{a = {b = {c = 1}}}", "{a = [\n1\n]\n}", "{a = 1 +\n2}", "{a = (1 +\n2)}", "{a = 1 # c\nb = 2}", "{a = b.}", "{a. = 1}", "{a = 1]", "{for = 1}", "{\nfor = 1}", "{(for) = 1}", "{in = 1, if = 2}",
		"[for x in l : x]", "[for x in l: x]", "[for i, x in l: i]", "[for i, x in l: [i, x]]", "[\nfor x in l :\nx\n]", "[for x in l : x if x != 2]", "[for x in l : x if x > 1 && x < 3]", "[for x in []: x]", "[for x in {}: x]", "[for k, v in {b = 1, a = 2}: [k, v]]", "[for k, v in m: k]", "[for k, v in ss: [k, v]]", "[for k, v in tu: v]", "[for k, v in o: v]", "[for x in ls : nope]", "[for x in ls : xx]", "[for abc in ls : abd]", "[for k, abc in ls : [for abd in ls: abe]]", "[for hi in ls : [for x in ls: hj]]", "[for x in nope: x]", "[for x in nope: x if nope]", "[for x in nul: x]", "[for x in null_list: x]", "[for x in s: x]", "[for x in n: x]", "[for x in door: x]", "[for x in us: x]", "[for x in mn: x]", "[for x in mnul: x]", "[for x in u: x]", "[for x in md: x]", "[for x in ul: x]", "[for x in ul: x if t]", "[for x in ul: x if nope]", "[for x in ul: x if mt]", "[for x in ul: x if nul]", "[for x in ul: x if l]", "[for x in mul: x]", "[for x in mul: x if mt]", "[for x in mul: x if x == mt]", "[for x in uo: x]", "[for x in ut: x]",
		"[for x in ml: x]", "[for x in mset: x]", "[for k, x in mmap: [k, x]]", "[for x in mtu: x]", "[for x in deep: x]", "[for x in l: x if mt]", "[for x in l: x if mf]", "[for x in l: x if mu]", "[for x in bm: x if x]", "[for x in bools: 1 if x]", "[for x in bu: 1 if x]", "[for x in bn: 1 if x]", "[for x in bn: nope if x]", "[for x in keys: x if x]", "[for x in keys: x if nope]", "[for x in l: x if null]", "[for x in l: x if l]", "[for x in l: x if x]", "[for x in l: x if [x]]", "[for x in l: x if ub]", "[for x in l: nope if ub]", "[for x in ls: x if yes]", "[for x in lnull: 1 if x]", "[for x in dyn: 1 if x == 1]", "[for x in tu: 1 if x]", "[for x in [true, ul, 1]: 1 if x]", "{for k, x in [true, ul, 1]: k => 1 if x}",
		"{for x in ls: x => 1}", "{for i, x in l: i => x}", "{for k, v in m: k => v}", "{for k, v in m: v => k}", "{for k, v in o: k => v}", "{for x in keys: x => 1}", "{for i, x in keys: x => i}", "{for i, x in keys: x => i...}", "{for x in keys: x => nope...}", "{for x in ku: x => 1}", "{for x in ku: x => nope}", "{for x in kn: x => 1}", "{for x in kn: x => nope}", "{for x in km: x => 1}", "{for x in km: x => 1...}", "{for x in l: [x] => 1}", "{for x in l: nope => 1}", "{for x in l: null => 1}", "{for x in l: ul => 1}", "{for x in l: us => 1}", "{for x in l: mu => 1}", "{for x in l: t => x...}", "{for x in l: x => 1 if ub}", "{for x in l: x => 1 if null}", "{for x in l: x => 1 if l}", "{for x in l: x => 1 if mt}", "{for x in bn: x => 1 if x}", "{for x in keys: x => 1 if x}", "{for x in []: x => 1}", "{for x in ul: x => 1}", "{for x in []: x => 1...}", "{for x in ku: x => 1...}", "{\nfor x in ls:\nx\n=>\n1\n}", "{for x in ls: x => x if x == ls[0]}", "{for k, v in lo: v.b => v.a}", "{for x in kn: x => 1 if x == nope}",
		"[for x, x in m: x]", "[for x in l: [for x in ls: x]]", "[for x in l: [for y in ls: [x, y]]]", "[for x in ll: [for y in x: y + 1]]", "[for x in [for y in l: y * 2]: x + 1]", "[for n in l: n]", "[for n in l: n + half]", "[for x in l: x][1]", "[for x in l: x].0", "[for x in l: x][*]", "[for x in lo: x.a]", "[for x in lo: x.z]", "[for x in lo: x[mka]]", "[for x in lo: x.a + nope]", "[for true in l: true]", "[for x in l: x.y.z]", "([for x in l: x])", "[for x in x: x]", "[for x in l: y]", "[for a in l: a[*]]", "[for x in lo: x.*.a]",
		"[for]", "[for x]", "[for x in]", "[for x in l]", "[for x in l:]", "[for x in l: ]", "[for x in l: x", "[for x in l: x if]", "[for x in l: x if t", "[for x in l: x y]", "[for x in l: x if t y]", "[for x, in l: x]", "[for x, 1 in l: x]", "[for 1 in l: x]", "[for x, y, z in l: x]", "[for x on l: x]", "[for x in l x]", "[for x in l => x]", "[for x in l: x => x]", "[for x in l: x...]", "[for x in l: x => x...]", "{for x in l: x}", "{for x in l: x => }", "{for x in l: x. => 1}", "{for x in l: x. => 1.}", "{for x in l: x => 1....}", "{for x in l: x => 1}}", "{for x in l: x => 1]", "[for x in l: x}", "[for x in a.: x]", "[for x in l: x.]", "[for x in l: x if x.]", "{for x in l: x...}", "a[for x in l: x]", "l[[for x in l: x][0]]", "[for x in l: [for y in l: ] ]", "{for x in {for y in l: }: x => 1}", "[forx in l]", "[for x in l: x, 2]", "[1, for x in l: x]", "{a = 1, for x in l: x => 1}", "[for x inl: x]", "[for in in l: in]", "[for if in l: if if if != 1]", "[for for in l: for]",
		"l[*]", "l.*", "le[*]", "le.*", "te[*]", "ss[*]", "tu[*]", "s[*]", "n.*", "m[*]", "o[*]", "door[*]", "nul[*]", "nul.*", "nuls[*]", "nulo[*]", "nulo[*].a", "mnull[*]", "mnull[*].a", "null_list[*]", "null_set[*]", "null_tuple[*]", "null_tuple.*", "null_map[*]", "null_list[*].a", "nope[*]", "nope[*].a", "nope.*.a", "nope[*][nope]", "(l + 1)[*].a", "u[*]", "md[*]", "u[*].a", "un[*]", "un[*].a", "un.*.a", "low[*]", "low[*].a", "uo[*]", "uo[*].a", "uo[*].z", "uno[*]", "uno[*].a", "uno[*].z", "und[*]", "um[*]", "ub[*]", "mu[*]", "mu[*].a",
		"ul[*]", "ul[*].a", "ul.*", "ut[*]", "ut[*].a", "short[*]", "long[*]", "one_long[*]", "uset[*]", "mul[*]", "uoo[*].a", "uoo[*].a[*].b", "uoo[*].a.b", "ult[*][0]", "ult[*][*]", "ult[*][1]", "uel[*]", "uel[*].a", "ml[*]", "mset[*]", "mtu[*]", "mmap[*]", "mone[*]", "mone[*].a", "mo[*].a", "deep[*]",
		"lo[*].a", "lo.*.a", "lo[*].z", "lo.*.z", "lo[*][mka]", "lo.*[0]", "lo.*.a[0]", "lo[*].a[0]", "lo[0][*]", "lo[*].b[*]", "so[*].a", "so.*.a", "loo[*].a[*].b", "loo[*].a[0].b", "loo[*].a.0.b", "loo.*.a.0.b", "loo.*.a.0.0.b", "loo.*.a.b.c", "ll[*][0]", "ll[*][*]", "ll[*][1]", "ll[*][5]", "ll.*.0", "ll.*[0]", "lle[*][*]", "lle[*][0]", "ule[*][*].a", "le[*].a", "le.*.a", "le[*][*].a", "tt[*][0]", "tt[*][1]", "tt[*][*]", "te[*].a", "lnull[*]", "lnull[*][*]", "[1, nuln][*][*]", "[nul, 1][*][*]", "lnull[*].a", "lu[*][*]", "[[1, null]][*][*][*]", "[1, null][*]", "[l, null_list][*][*]", "l[*][*]", "l[*][*][*]", "l[*][*][*].a", "[[l]][*][*][*].a",
		"a[*].b", "a[*][*]", "a[*][*].b", "a[*].b[*].c", "a[*].b.c[0][*]", "a.b[*]", "a.b[0][*].c", "a.*.b", "a.*[*]", "a[*].*", "a[*].b.*", "a.*.b[*]", "(a)[*]", "(a[*])", "(a[*]).b", "a[*][b]", "a[*][n + 1]", "a[*].b[c].d", "true[*]", "true[*].a", "[1][*]", "[1][*].a", "1[*]", "a[b[*]]", "l[l[*][0]]", "-l[*]", "!t[*]", "l[*] == l", "l[*][0] + 1",
		"a[*", "a[*.b", "a[* 1]", "a[* 1].b", "a[*]]", "a[\n*]", "a[*\n]", "(a[\n*\n])", "a.*.", "a.*.b.", "a.*.*", "a.*.*.b", "a.*.1.2", "a.*.1.2.b", "a.* .b", "a.**", "a.*b", "a[*].", "a[*].b..c", "a[*].b. + 1", "a[**]", "a[*a]", "a[*].b[", "a[*].b[c.].d", "a[*].*.", "(a.*.).b", "[a.*., 1]", "a[*][*].", "a[*].1.2", "a.*.(1)", "a[[*]]", "a[*][",
	}
	rnd := rand.New(rand.NewSource(12))
	for range 2600 {
		sources = append(sources, randomCollection(rnd, names, 1+rnd.Intn(4)))
	}
	pieces := []string{
		"[", "[", "]", "]", "{", "{", "}", "}", "for ", "for x in ", "[for x in l: ", "{for x in l: ", " in ", " if ", ":", ": ", "=>", "=> ", "...", "x", "x", "l", "a", "a = ", "b = 1", "=", ",", ", ", "\n", "\n", "1", "0", "[*]", ".*", "*", ".", ".a", ".0", "(", ")", "+", "-", "?", "t", "null", "# c\n", "1.2.3",
	}
	for range 4500 {
		var b strings.Builder
		b.WriteString([]string{"", "[", "{", "[for ", "{for ", "l"}[rnd.Intn(6)])
		for range 2 + rnd.Intn(11) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		sources = append(sources, b.String())
	}
	return writeCollections(w, sources)
}

// hclLoops writes the results of randomLoops, as hclCollections does.
func hclLoops(w *bufio.Writer) error {
	rnd := rand.New(rand.NewSource(13))
	sources := make([]string, 2000)
	for i := range sources {
		sources[i] = randomLoops(rnd, 1+rnd.Intn(5))
	}
	return writeCollections(w, sources)
}

// writeCollections writes the variables, and a row for each source.
func writeCollections(w *bufio.Writer, sources []string) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	all := maps.Clone(expressionVariables)
	maps.Copy(all, collectionVariables)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		line("variable", name, all[name])
	}
	ctx := collectionContext()
	seen := map[string]bool{}
	for i, source := range sources {
		if seen[source] || !supported([]byte(source)) || hasInfinity(source) {
			continue
		}
		seen[source] = true
		start := startPos(i)
		e, diags := hclsyntax.ParseExpression([]byte(source), "f", start)
		if hasLostCall(e) {
			continue
		}
		kind, scope := "value", ctx
		if i%9 == 8 {
			kind, scope = "alone", nil
		}
		text, ok := expressionText(e, scope)
		// Many errors about the elements of a collection would make the file
		// too large.
		if ok && len(text) < 3000 {
			line(kind, position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source), diagnostics(diags), text, staticText(e))
		}
	}
	return nil
}

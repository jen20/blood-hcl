package main

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/customdecode"
	"github.com/hashicorp/hcl/v2/ext/tryfunc"
	"github.com/hashicorp/hcl/v2/ext/userfunc"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

// valueFunctions are the functions of calls.tsv that take and give values.
// hcl/calls_tests.blood has the same ones.
func valueFunctions() map[string]function.Function {
	number := func(name string) function.Parameter { return function.Parameter{Name: name, Type: cty.Number} }
	text := func(name string) function.Parameter { return function.Parameter{Name: name, Type: cty.String} }
	first := func(args []cty.Value) (cty.Type, error) { return args[0].Type(), nil }
	echo := func(args []cty.Value, _ cty.Type) (cty.Value, error) { return args[0], nil }
	add := function.New(&function.Spec{
		Params: []function.Parameter{number("a"), number("b")},
		Type:   function.StaticReturnType(cty.Number),
		Impl:   func(args []cty.Value, _ cty.Type) (cty.Value, error) { return args[0].Add(args[1]), nil },
	})
	bad := func(rest *function.Parameter) function.Function {
		return function.New(&function.Spec{
			Params:   []function.Parameter{number("n")},
			VarParam: rest,
			Type:     function.StaticReturnType(cty.Number),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				n, accuracy := args[0].AsBigFloat().Int64()
				if accuracy != big.Exact {
					n = 0
				}
				return cty.NilVal, function.NewArgErrorf(int(n), "bad")
			},
		})
	}
	rest := text("rest")
	return map[string]function.Function{
		"add": add, "ns::add": add, "ns::deep::add": add, "bad": bad(nil), "badv": bad(&rest),
		"none": function.New(&function.Spec{
			Type: function.StaticReturnType(cty.Bool),
			Impl: func([]cty.Value, cty.Type) (cty.Value, error) { return cty.True, nil },
		}),
		"fail": function.New(&function.Spec{
			Type: function.StaticReturnType(cty.Bool),
			Impl: func([]cty.Value, cty.Type) (cty.Value, error) { return cty.NilVal, errors.New("failed") },
		}),
		"join": function.New(&function.Spec{
			Params:   []function.Parameter{text("first")},
			VarParam: &rest,
			Type:     function.StaticReturnType(cty.String),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				var b strings.Builder
				for _, arg := range args {
					b.WriteString(arg.AsString())
				}
				return cty.StringVal(b.String()), nil
			},
		}),
		"same": function.New(&function.Spec{
			Params: []function.Parameter{{Name: "v", Type: cty.DynamicPseudoType, AllowNull: true, AllowUnknown: true, AllowDynamicType: true, AllowMarked: true}},
			Type:   first, Impl: echo,
		}),
		"strict": function.New(&function.Spec{Params: []function.Parameter{{Name: "v", Type: cty.DynamicPseudoType}}, Type: first, Impl: echo}),
		"pack": function.New(&function.Spec{
			VarParam: &function.Parameter{Name: "items", Type: cty.DynamicPseudoType, AllowNull: true, AllowUnknown: true},
			Type:     func(args []cty.Value) (cty.Type, error) { return cty.TupleVal(args).Type(), nil },
			Impl:     func(args []cty.Value, _ cty.Type) (cty.Value, error) { return cty.TupleVal(args), nil },
		}),
	}
}

// expressionFunctions are the functions that take an expression and not its
// value:
//
//   - try and can are those of the package tryfunc.
//   - word gives the name if the expression is only a name, and otherwise an
//     empty string.
//   - with gives the value of the expression with the variable "it".
func expressionFunctions() map[string]function.Function {
	with := func(args []cty.Value) (cty.Value, error) {
		closure := customdecode.ExpressionClosureFromVal(args[1])
		ctx := closure.EvalContext.NewChild()
		ctx.Variables = map[string]cty.Value{"it": args[0]}
		v, diags := closure.Expression.Value(ctx)
		if diags.HasErrors() {
			return cty.DynamicVal, diags
		}
		return v, nil
	}
	return map[string]function.Function{
		"try": tryfunc.TryFunc, "can": tryfunc.CanFunc,
		"word": function.New(&function.Spec{
			Params: []function.Parameter{{Name: "e", Type: customdecode.ExpressionType}},
			Type:   function.StaticReturnType(cty.String),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				return cty.StringVal(hcl.ExprAsKeyword(customdecode.ExpressionFromVal(args[0]))), nil
			},
		}),
		"with": function.New(&function.Spec{
			Params: []function.Parameter{{Name: "it", Type: cty.DynamicPseudoType, AllowUnknown: true}, {Name: "e", Type: customdecode.ExpressionClosureType}},
			Type: func(args []cty.Value) (cty.Type, error) {
				v, err := with(args)
				return v.Type(), err
			},
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) { return with(args) },
		}),
	}
}

// functionBlocks define the other functions of calls.tsv.
const functionBlocks = `
function "double" {
  params = [x]
  result = x + x
}
function "quad" {
  params = [x]
  result = double(double(x))
}
function "pick" {
  params = [c, a, b]
  result = c ? a : b
}
function "more" {
  params         = [first]
  variadic_param = rest
  result         = rest
}
function "spread" {
  params         = []
  variadic_param = all
  result         = join(all...)
}
function "broken" {
  params = [x]
  result = x + nope
}
function "outer" {
  params = [x]
  result = broken(x) + broken(1)
}
function "global" {
  params = [x]
  result = base + x
}
function "hidden" {
  params = [x]
  result = pack(x, secret)
}
function "caller" {
  params = []
  result = n
}
function "late" {
  params = [x]
  result = try(x.a, broken(x), x)
}
function "text" {
  params = [s, list]
  result = "%{ for x in list }${s}${x},%{ endfor }"
}
function "greeting" {
  params = []
  variadic_param = names
  result = "hi %{ for n in names }${n}%{ if n == s }${nope}%{ endif } %{ endfor }"
}
function "keep" {
  params = [list, n]
  result = [for x in list : x if [for y in list : y if y == n] != []]
}
function "chosen" {
  params = [list, n]
  result = [list, list][*][[for y in [0, 1] : y if y == n][0]]
}
function "ns::one" {
  params = []
  result = 1
}
`

// callContext is the context of the expressions in expressions.tsv, with
// functions. It also writes the functions that are defined in HCL.
func callContext(line func(fields ...string)) *hcl.EvalContext {
	all := valueFunctions()
	maps.Copy(all, expressionFunctions())
	base := &hcl.EvalContext{Functions: all, Variables: map[string]cty.Value{"base": cty.NumberIntVal(10), "secret": cty.True.Mark("s")}}
	file, diags := hclsyntax.ParseConfig([]byte(functionBlocks), "f", hcl.InitialPos)
	if diags.HasErrors() {
		panic(diags)
	}
	defined, _, diags := userfunc.DecodeUserFunctions(file.Body, "function", func() *hcl.EvalContext { return base })
	if diags.HasErrors() {
		panic(diags)
	}
	maps.Copy(all, defined)
	for _, block := range file.Body.(*hclsyntax.Body).Blocks {
		attributes := block.Body.Attributes
		variadic := "none"
		if a := attributes["variadic_param"]; a != nil {
			variadic = hcl.ExprAsKeyword(a.Expr)
		}
		parameters := []string{}
		list, _ := hcl.ExprList(attributes["params"].Expr)
		for _, e := range list {
			parameters = append(parameters, hcl.ExprAsKeyword(e))
		}
		r := attributes["result"].Expr.Range()
		line("function", block.Labels[0], strings.Join(parameters, ","), variadic, position(r.Start.Line, r.Start.Column, r.Start.Byte), functionBlocks[r.Start.Byte:r.End.Byte])
	}
	ctx := evaluationContext()
	ctx.Parent().Functions = all
	return ctx
}

// callDetails describes what a diagnostic says about a function call: the
// name, and "!" if the function has an error. For the error of a body, the
// diagnostics in it follow.
func callDetails(d *hcl.Diagnostic) string {
	if extra, ok := hcl.DiagnosticExtra[hclsyntax.FunctionCallUnknownDiagExtra](d); ok {
		return "@unknown " + extra.CalledFunctionNamespace() + "|" + extra.CalledFunctionName()
	}
	extra, ok := hcl.DiagnosticExtra[hclsyntax.FunctionCallDiagExtra](d)
	if !ok {
		return ""
	}
	text := "@call " + extra.CalledFunctionName()
	err := extra.FunctionCallError()
	if err == nil {
		return text
	}
	var causes hcl.Diagnostics
	if errors.As(err, &causes) {
		return text + "!{" + evaluationDiagnostics(causes) + "}"
	}
	return text + "!"
}

func callText(e hcl.Expression) string {
	call, diags := hcl.ExprCall(e)
	if diags.HasErrors() {
		return diagnostics(diags)
	}
	list := []string{call.Name + "@" + span(call.NameRange), span(call.ArgsRange)}
	for _, arg := range call.Arguments {
		list = append(list, span(arg.Range()))
	}
	return strings.Join(list, " ")
}

// hasLostCall reports whether the expression has a call without a closing
// parenthesis whose range is therefore not valid. The README describes the
// difference.
func hasLostCall(e hclsyntax.Expression) bool {
	lost := false
	_ = hclsyntax.VisitAll(e, func(node hclsyntax.Node) hcl.Diagnostics {
		if call, ok := node.(*hclsyntax.FunctionCallExpr); ok && call.CloseParenRange.End.Line == 0 {
			lost = true
		}
		return nil
	})
	return lost
}

func randomCall(rnd *rand.Rand, functions, names []string, depth int) string {
	inner := func() string {
		if depth > 0 && rnd.Intn(3) > 0 {
			return randomCall(rnd, functions, names, depth-1)
		}
		if rnd.Intn(4) == 0 {
			return randomCollection(rnd, names, 1)
		}
		return randomExpression(rnd, names, rnd.Intn(2))
	}
	if depth > 0 && rnd.Intn(6) == 0 {
		return []string{"[for x in l : ", "[for k, x in o : ", "[", "[for it in ls : "}[rnd.Intn(4)] + inner() + "]" + []string{"", "", "[*]"}[rnd.Intn(3)]
	}
	args := []string{}
	for range rnd.Intn(4) {
		args = append(args, inner())
	}
	text := functions[rnd.Intn(len(functions))] + "(" + strings.Join(args, ", ")
	if len(args) > 0 && rnd.Intn(5) == 0 {
		text += []string{"...", ",", " ..."}[rnd.Intn(3)]
	}
	return text + ")" + []string{"", "", "", "", ".a", "[0]", " + 1"}[rnd.Intn(7)]
}

// hclCalls writes the results of the operations on function calls. The kinds of
// rows are "variable" and "value" as in expressions.tsv, and "function" for a
// function that is defined in HCL.
func hclCalls(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	names := slices.Sorted(maps.Keys(expressionVariables))
	for _, name := range names {
		line("variable", name, expressionVariables[name])
	}
	ctx := callContext(line)
	functions := slices.Sorted(maps.Keys(ctx.Parent().Functions))
	sources := []string{
		"none()", "none( )", "none(\n)", "none(1)", "none(nope)", "add(1, 2)", "add(1,\n2,\n)", "add(1, 2,)", "add(1)", "add()", "add(1, 2, 3)", "add(1, 2, 3, 4)", "add(1, -2, -3)", "(add)(1, 2)", "add (1, 2)", "add(two, 1)", "add(s, 1)", "add(1, s)", "add(s, l)", "add(nope, s)", "add(nope, nope)", "add(1, nul)", "add(nuln, 1)", "add(null, null)",
		"add(1, un)", "add(u, 1)", "add(mn, mun)", "add(mn, 1)", "add(-s.a, l[9])", "add(1, 2).a", "add(1, 2)[0]", "add(1, 2) + add(3, 4)", "add(add(1, 2), add(3, 4))", "add(add(1), add(3, s))", "-add(1, 2)", "add(1, 2) == 3 ? none() : 1",
		"join()", "join(s)", "join(s, 1, true)", "join(s, nul)", "join(null, s)", "join(s, s, null)", "join(s, l)", "join(s, s, l + 1)", "join(ls...)", "join(s, ls...)", "join(tn...)", "join(tu...)", "join(te...)", "join(s, te...)", "join(l...)", "join(le...)", "join(ss...)", "join(set_u...)", "join(ml...)", "join(s, ml...)", "join(ul...)", "join(us, l...)", "join(null_list...)", "join(nul...)", "join(u...)", "join(o...)", "join(m...)", "join(s...)", "join(nuls...)", "join(us...)", "join(nope...)", "join(nope, ls...)", "join(nope, nul...)", "join(lo...)", "join(s, lo...)", "join(md...)", "join(mul...)", "join(deep...)", "join(um...)", "join((ls)...)", "join(t ? ls : ls...)",
		"add(l...)", "add(ls...)", "add(tn...)", "add(1, tn...)", "add(1, 2, te...)", "add(1, 2, tn...)", "add(1, le...)", "strict(nul)", "strict(u)", "strict(un)", "strict(mo)", "strict(ml)", "same(nul)", "same(u)", "same(md)", "same(mo)", "same(mo).a", "same(o).list[1]", "same(nope)", "pack()", "pack(1, s, null)", "pack(mo, un)", "pack(lo...)", "pack(ss...)", "pack(1, tu...)", "pack(door)",
		"bad(0)", "bad(1)", "bad(5)", "bad(-1)", "bad(-(1))", "badv(0)", "badv(1)", "badv(1, s)", "badv(2, s, s)", "badv(3, s, s)", "badv(1, ls...)", "badv(3, s, ls...)", "badv(4, s, ls...)", "fail()", "add(fail(), 1)", "add(fail(), fail())", "fail().a", "same(fail()).b",
		"ns::add(1, 2)", "ns :: add(1, 2)", "ns::\nadd(1, 2)", "(ns::\nadd(1, 2))", "ns::deep::add(1, 2)", "ns::nope(1)", "ns::ad(1)", "nope::add(1, 2)", "ns::deep(1)", "ns::", "ns::(1)", "ns::1(1)", "ns::add", "ns::add.a", "ns::add + 1", "ns::add{} (1)", "ns::nope::(1) + 1", "ns:add(1)", "::add(1)", "ns::one()", "ns::one(1)", "nope()", "nope(1, nope)", "ad(1, 2)", "true(1)", "null()", "double(ns::)", "(ns::\n)", "add(ns::, 1)",
		"add(1", "add(", "add(1,", "add(1 2)", "add(1 2) + 3", "add(1; 2)", "add(, 1)", "add(1,, 2)", "add(1...", "add(l... 1)", "add(l..., 1)", "add(l...,)", "add(...)", "add(1 + , 2)", "add((1, 2)", "add(1)) + 2", "add(a.)", "add(a., 1) + n", "add(1, 2) 3", "add[1](2)", "add(1)(2)", "add(add(1, 2)", "add(add(1 2), 3)", "add(add(1 2, 3)", "add(1\n2)", "add(/* c */ 1, # d\n 2)", "add(1, 2", "add(l[1, 2)", "add(l[0, 2]), n", "add(1 = 2)", "same(1.2.3)",
		"try()", "try(1)", "try(nope)", "try(nope, 1)", "try(nope, s.a, l[9])", "try(nope, u, 1)", "try(un, 1)", "try(ml, 1)", "try(lo, 1)", "try(pack(un), 1)", "try(try(nope), 2)", "try(try(try(nope)))", "try(nope, fail(), n)", "try(ls...)", "try(nope, ls...)", "try(te...)", "try(o...)", "try(nope...)", "try(s.a, tu...)", "try(ml...)", "try(nul, 1)", "try(add(1, s), add(1, 2))", "try(mn, 1)", "try(md, 1)", "try(o.nope, o.a)",
		"can(1)", "can(nope)", "can(un)", "can()", "can(1, 2)", "can(can(nope))", "can(try(nope))", "can(pack(un))", "can(l...)", "can(te...)", "can(o1.b)", "can(mn)", "can(fail()) ? 1 : 2", "can(tu...)",
		"word(n)", "word(true)", "word(null)", "word(a.b)", "word((n))", "word(nope)", "word(1)", "word(add(1))", "word(o1...)", "word()", "word(n, n)", "word(lo[0].b)", "word(ns::x)",
		"with(1, it + 1)", "with(1, it + n)", "with(1, half + it)", "with(1, nope)", "with(1, with(2, it) + it)", "with(add(1, 1), with(it, it + it))", "with(nope, it)", "with(1, itt)", "with(mn, it + 1)", "with(1, word(it))", "with(1, double(it))", "with(2, try(it.a, it))", "with(nul, 1)", "with(tn...)",
		"double(2)", "double(s)", "double(two)", "double(nul)", "double(un)", "double(u)", "double(mn)", "double()", "double(1, 2)", "double(nope)", "quad(2)", "quad(s)", "quad(un)", "quad(mn)", "pick(t, 1, s)", "pick(f, l, l)", "pick(ub, 1, 2)", "pick(t, nul, 1)", "pick(t, mo, mo)", "pick(t, lo, 1)", "more(1)", "more(1, 2, s)", "more(1, null)", "more()", "more(l...)", "more(1, ml...)", "more(1, un)", "more(1, u)", "spread(ls...)", "spread()", "spread(s, 1)", "spread(l)", "broken(1)", "broken(un)", "broken(u)", "outer(1)", "global(1)", "global(s)", "hidden(1)", "hidden(un)", "hidden(mn)", "caller()", "late(1)", "late(o1)", "late(un)", "late(o)", "try(outer(1), 1)", "can(caller())", "outer(1) + outer(2)", "with(1, outer(it))", "double(1).a", "global(global(global(1)))",
		"nope(1) && f", "f && nope(1)", "f ? nope() : 1", "f ? fail() : 1", "l[add(0, 1)]", "l[add(0, s)]", "l[fail()]", "o[word(a)]", "n(1)", "add(n, n).a.b + s",
		"pack([1, s], {a = 1})", "add([1, 2]...)", "add([]...)", "join({a = 1}...)", "[add(1, 2), nope(1), fail()]", "{a = add(1, 2), (join(s)) = 1}", "{join(s) = 1}", "{word(a) = word(b)}", "{(nope()) = 1}", "word([a])", "word({a = 1})", "[add(1, 2)", "add([1, 2)", "add({a = 1)", "add([1 2], 3)", "{a = add(1\n, 2)\nb = 1}", "[for x in l : x](1)",
		"[for x in l : add(x, 1)]", "[for x in l : double(x)]", "[for x in l : broken(x)]", "[for x in l : try(nope, x)]", "[for x in l : try(x.a, nope)]", "[for x in l : with(x, it + x)]", "[for it in l : with(1, it)]", "[for it in l : with(1, [for it in ls : it])]", "with(1, [for x in l : it + x])", "with(1, [for it in l : it])", "with(1, [for x in l : itt])", "[for n in l : caller()]", "[for base in l : global(base)]", "[for x in l : pack(x, [for y in ls : pack(x, y)])]", "[for x in l : word(x)]", "[for x in pack(1, 2) : x if can(x + 1)]", "{for x in ls : join(x, x) => double(1)}", "{for x in ls : fail() => x}", "[for x in l : add(x...)]", "add([for x in l : x + 1]...)", "[for x in fail() : x]", "[for x in l : nope(x)]", "[for x in l : caller() + y]", "[for x in l : late(x)]", "try([for x in l : x.a], 1)", "can([for x in l : add(x, s)])",
		"pack(1, 2)[*]", "pack(lo...)[*].a", "same(lo)[*].a", "same(lo).*.a", "same(lo)[*].z", "lo[*][word(a)]", "lo[*][join(s)]", "l[*][fail()]", "try(lo[*].z, lo[*].a)", "try(nope[*], l[*])", "can(lo[*].z)", "with(lo, it[*].a)", "late(lo)[*]", "pack(l[*]...)", "add(l[*]...)", "fail()[*]", "fail()[*].a", "word(a[*])", "with(1, l[*] == [it])", "lo[*][with(1, it)]", "[for x in lo : same(x)[*].a]",
		"[keep(l, 1), keep(l, 9), keep(l, 2)]", "[for i in [1, 9, 2, 9, 1] : keep(l, i)]", "[for i in [1, 9, 2] : i if keep(l, i) != []]", "[for i in [9, 1] : [for j in l : keep(l, i) if keep(l, j) != []]]", "[keep(l, 1), keep(ls, 1), keep(ls, s)]", "keep(keep(l, 1), 9)", "keep(l, keep(l, 9) == [] ? 1 : 9)", "keep(l, u)", "[keep(l, 1), keep(nope, 1), keep(l, s.a)]", "[for i in [0, 1, 0, 2] : chosen(l, i)]", "[l][*][chosen(l, 0) == chosen(l, 1) ? 0 : 1]", "[for i in [0, 1] : i if chosen(l, i)[0] == 1]", "[chosen(l, 5), chosen(l, 0)]", "try(chosen(l, 5), chosen(l, 1))",
		"[for x in [1, 2, 3] : x if with(x, [for y in l : y if y == it] != [])]", "[for x in [1, 9, 2, 9] : x if with(x, [for y in l : y if y == it] != [])]", "[for x in [9, 1] : x if with(x, [for y in l : y if [for z in l : z if z == it] != []]) != []]", "[for x in [1, 9] : x if with(x, [for y in [it] : y if true]) == [1]]", "[for x in [1, 9] : x if with(x, with(3, [for y in l : y if y == it])) != []]", "[[1, 9]][*][with(1, [for y in l : 0 if y == it])[0]]", "[for x in [1, 2] : x if with(1, [for y in [1] : y if y == it]) != with(2, [for y in [1] : y if y == it])]", "[for x in l : with(x, [for y in l : y if [for z in l : z if z == it] != []])]", "[for x in [1, 2] : x if [with(1, [for y in [1, 2] : y if y == it]), with(2, [for y in [1, 2] : y if y == it])] == [[1], [2]]]", "[for x in [1] : x if with(1, with(2, [for y in [1, 2] : y if y == it])) == [2]]", "[for x in [1, 2] : x if [with(1, [for y in [it] : y if true]), with(2, [for y in [it] : y if true])] == [[1], [2]]]",
		"[for x in [1, 2] : x if can([for y in [1] : y if nope])]", "[for x in [1, 2] : x if !can([for y in [1] : y if nope])]", "[for x in [1, 2] : x if try([for y in [1] : y if nope], [x]) == [x]]", "[for x in [1, 2] : try([for y in [1] : y if nope]) if true]", "[for x in [1, 2] : x if try([for y in [1] : nope if true])]", "[[0], [0]][*][try([[0]][*][nope], 0)]", "[[0], [0]][*][try([[0]][*][nope])]", "[for x in [1] : x if can([for y in [1] : y if can([for z in [1] : z if nope])])]", "u[*][add(1, s)]", "ul[*][double(s)]",
	}
	rnd := rand.New(rand.NewSource(13))
	for range 2500 {
		sources = append(sources, randomCall(rnd, functions, names, rnd.Intn(4)))
	}
	pieces := []string{"add", "ns", "try", "join", "n", "s", "l", "1", "1", "(", "(", "(", ")", ")", ")", ",", ",", "...", "::", ".", ".a", "[", "]", " ", "\n", "+", "?", ":", "=", "# x\n", "é", ";"}
	for range 4000 {
		var b strings.Builder
		b.WriteString([]string{"add(", "ns::", "try(", "", "join("}[rnd.Intn(5)])
		for range 1 + rnd.Intn(10) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		sources = append(sources, b.String())
	}
	writeCalls(line, ctx, sources)
	return nil
}

// eachExpression parses each source once, and leaves out those with a result that
// the tests cannot compare. i is the index of the source.
func eachExpression(sources []string, visit func(i int, source string, start hcl.Pos, e hclsyntax.Expression, diags hcl.Diagnostics)) {
	seen := map[string]bool{}
	for i, source := range sources {
		if seen[source] || hasInfinity(source) {
			continue
		}
		seen[source] = true
		start := startPos(i)
		e, diags := hclsyntax.ParseExpression([]byte(source), "f", start)
		if hasLostCall(e) {
			continue
		}
		visit(i, source, start, e, diags)
	}
}

// writeCalls writes a "value" row for each source.
func writeCalls(line func(fields ...string), ctx *hcl.EvalContext, sources []string) {
	eachExpression(sources, func(_ int, source string, start hcl.Pos, e hclsyntax.Expression, diags hcl.Diagnostics) {
		if text, ok := expressionText(e, ctx); ok {
			line("value", position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source), diagnostics(diags), text, callText(e))
		}
	})
}

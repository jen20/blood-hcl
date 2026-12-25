package main

import (
	"bufio"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/userfunc"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

// declarations are sources with functions. Many of them have errors.
var declarations = []string{
	"", "a = 1\n", "function {\n}\n", "function \"f\" {\n}\n", "function \"f\" \"g\" {\n params = []\n result = 1\n}\n", "function \"a\" {\n params = []\n result = 1\n}\nfunction {\n params = []\n result = 1\n}\n",
	"function \"f\" {\n params = []\n result = 1\n}\n", "function f {\n params = [a, b]\n result = a\n}\nx = 1\nother \"y\" {\n}\n", "function \"\" {\n params = []\n result = 1\n}\n", "function \"a b\" {\n params = []\n result = 1\n}\n",
	"function \"f\" {\n params = [a]\n}\n", "function \"f\" {\n result = 1\n}\n", "function \"f\" {\n parrams = [a]\n result = a\n}\n", "function \"f\" {\n params = [a]\n result = a\n more = 1\n}\n", "function \"f\" {\n params = [a]\n result = a\n b {\n }\n}\n",
	"function \"f\" {\n params = [\"a\"]\n result = 1\n}\n", "function \"f\" {\n params = [a, 1, \"b\"]\n result = 1\n}\n", "function \"f\" {\n params = [a.b]\n result = 1\n}\n", "function \"f\" {\n params = [(a)]\n result = 1\n}\n", "function \"f\" {\n params = ([a])\n result = 1\n}\n",
	"function \"f\" {\n params = 1\n result = 1\n}\n", "function \"f\" {\n params = a\n result = 1\n}\n", "function \"f\" {\n params = {a = 1}\n result = 1\n}\n", "function \"f\" {\n params = [for a in b : a]\n result = 1\n}\n", "function \"f\" {\n params = null\n result = 1\n}\n",
	"function \"f\" {\n params = [true, false, null]\n result = 1\n}\n", "function \"f\" {\n params = [a, a]\n result = a\n}\n", "function \"f\" {\n params = [a]\n variadic_param = a\n result = a\n}\n", "function \"f\" {\n params = []\n variadic_param = b\n result = b\n}\n",
	"function \"f\" {\n params = []\n variadic_param = \"b\"\n result = b\n}\n", "function \"f\" {\n params = []\n variadic_param = [b]\n result = b\n}\n", "function \"f\" {\n params = []\n variadic_param = b.c\n result = b\n}\n", "function \"f\" {\n params = [\"a\"]\n variadic_param = 1\n result = b\n}\n", "function \"f\" {\n params = []\n variadic_param = null\n result = 1\n}\n",
	"function \"f\" {\n params = []\n result = 1\n}\nfunction \"f\" {\n params = [a]\n result = a\n}\n", "function \"f\" {\n params = []\n result = 1\n}\nfunction \"f\" {\n params = [1]\n result = 2\n}\n", "function \"f\" {\n params = [1]\n result = 2\n}\nfunction \"g\" {\n params = []\n result = 1\n}\n",
	"function \"f\" {\n params = []\n result = nope + \n}\n", "function \"f\" {\n params = [a\n result = 1\n}\n", "function = 1\n", "function \"f\" { params = [] }\n", "function \"é\" {\n params = [é]\n result = é\n}\n", "function \"ns::f\" {\n params = []\n result = 1\n}\n",
	"fn \"f\" {\n params = [a]\n result = a\n}\nfunction \"g\" {\n params = []\n result = 1\n}\n",
}

func randomDeclarations(rnd *rand.Rand) string {
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	var b strings.Builder
	for range 1 + rnd.Intn(4) {
		if rnd.Intn(5) == 0 {
			b.WriteString(pick("x = 1\n", "y = nope\n", "other {\n}\n", "function = 1\n", "fn \"f\" {\n params = []\n result = 1\n}\n"))
			continue
		}
		b.WriteString("function " + pick(`"f"`, `"g"`, `"h"`, "f", `"ns::f"`, `"f"`, `"g"`, `"h"`, "", `"f" "g"`) + " {\n")
		if rnd.Intn(8) > 0 {
			names := []string{}
			for range rnd.Intn(4) {
				names = append(names, pick("a", "b", "c", "d", "é", "true", "a", "b", `"a"`, "a.b", "1", "(a)", "a[0]"))
			}
			b.WriteString(" params = " + pick("["+strings.Join(names, ", ")+"]", "["+strings.Join(names, ", ")+"]", "["+strings.Join(names, ", ")+"]", pick("a", "1", "{}", "f()", "[]...")) + "\n")
		}
		if rnd.Intn(3) == 0 {
			b.WriteString(" variadic_param = " + pick("a", "rest", "rest", "rest", `"rest"`, "[a]", "1", "false", "a.b") + "\n")
		}
		if rnd.Intn(8) > 0 {
			b.WriteString(" result = " + pick("a", "1", "f(a)", "[", "a +") + "\n")
		}
		if rnd.Intn(8) == 0 {
			b.WriteString(pick(" results = 1\n", " params {\n }\n", " more {\n }\n"))
		}
		b.WriteString("}\n")
	}
	return b.String()
}

// inTextOrder gives the diagnostics in the order of their text, because Go
// reads the attributes of a body in a random order.
func inTextOrder(diags hcl.Diagnostics) string {
	list := []string{}
	for _, d := range diags {
		list = append(list, diagnostics(hcl.Diagnostics{d}))
	}
	slices.Sort(list)
	return joined(list)
}

func signatures(functions map[string]function.Function) string {
	list := []string{}
	for _, name := range slices.Sorted(maps.Keys(functions)) {
		f := functions[name]
		names := []string{}
		for _, p := range f.Params() {
			names = append(names, p.Name)
		}
		text := name + "(" + strings.Join(names, ",")
		if p := f.VarParam(); p != nil {
			text += ";" + p.Name
		}
		list = append(list, text+")")
	}
	return joined(list)
}

// withCauses describes the diagnostics, and those from the bodies of functions
// after the diagnostic of each call.
func withCauses(diags hcl.Diagnostics) string {
	list := []string{}
	for _, d := range diags {
		text := diagnostics(hcl.Diagnostics{d})
		var causes hcl.Diagnostics
		if extra, ok := hcl.DiagnosticExtra[hclsyntax.FunctionCallDiagExtra](d); ok && errors.As(extra.FunctionCallError(), &causes) {
			text += "{" + withCauses(causes) + "}"
		}
		list = append(list, text)
	}
	return joined(list)
}

// callable is a function that a random call can use. If it is variadic, it can
// have more arguments.
type callable struct {
	name     string
	fixed    int
	variadic bool
}

// userFunctionSources gives functions f0, f1 and so on. Each one can call only
// those before it, because Go cannot stop a function that calls itself.
func userFunctionSources(rnd *rand.Rand) (string, []callable) {
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	functions := []callable{{"add", 2, false}, {"pack", 0, true}, {"same", 1, false}, {"fail", 0, false}, {"nope", 0, true}}
	var b strings.Builder
	for i := range 1 + rnd.Intn(5) {
		parameters := []string{}
		for range rnd.Intn(4) {
			parameters = append(parameters, pick("a", "b", "c", "n", "base"))
		}
		names := append([]string{"base", "secret", "n", "x"}, parameters...)
		names = append(names, parameters...)
		fmt.Fprintf(&b, "function \"f%d\" {\n  params = [%s]\n", i, strings.Join(parameters, ", "))
		variadic := rnd.Intn(3) == 0
		if variadic {
			names = append(names, "rest", "rest")
			b.WriteString("  variadic_param = rest\n")
		}
		fmt.Fprintf(&b, "  result = %s\n}\n", userCall(rnd, functions, names, 1+rnd.Intn(3)))
		f := callable{fmt.Sprintf("f%d", i), len(parameters), variadic}
		functions = append(functions, f, f, f)
	}
	return b.String(), functions
}

func userCall(rnd *rand.Rand, functions []callable, names []string, depth int) string {
	if depth == 0 || rnd.Intn(6) == 0 {
		return append(names, "1", `"t"`, "true", "null")[rnd.Intn(len(names)+4)]
	}
	inner := func() string { return userCall(rnd, functions, names, depth-1) }
	switch rnd.Intn(12) {
	case 0:
		return "[" + inner() + ", " + inner() + "]"
	case 1:
		return "[for x in " + inner() + " : " + inner() + "]"
	case 2:
		return inner() + " == " + inner() + " ? " + inner() + " : " + inner()
	case 3:
		return `"${` + inner() + `}-${` + inner() + `}"`
	case 4:
		return inner() + " + " + inner()
	default:
		args := []string{}
		f := functions[rnd.Intn(len(functions))]
		count := f.fixed
		if f.variadic {
			count += rnd.Intn(3)
		}
		if rnd.Intn(12) == 0 {
			count = rnd.Intn(4)
		}
		for range count {
			args = append(args, inner())
		}
		text := f.name + "(" + strings.Join(args, ", ")
		if len(args) > 0 && rnd.Intn(8) == 0 {
			text += "..."
		}
		return text + ")"
	}
}

// hclUserFunctions writes the results of the package userfunc. The kinds of rows
// are:
//
//   - "variable": a variable of the expressions, and "base" for the bodies.
//   - "declare": the sources of the bodies to merge, the type of the blocks,
//     the diagnostics, the functions, and the rest as attributes.
//   - "call": an expression that uses the functions of the last "declare" row,
//     its value, and its diagnostics.
func hclUserFunctions(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	variables := map[string]string{
		"n": "n:2", "s": "s:hi", "l": "n:1 n:2 n:3 [3]", "t": "n:1 s:x true (3)", "mn": "n:2 mark/x", "ml": "n:1 mark/x n:2 [2] mark/y", "nul": "dynamic null", "un": "number unknown", "u": "dynamic unknown", "md": "dynamic unknown mark/w", "lu": "n:1 number unknown [2]",
	}
	caller := &hcl.EvalContext{Variables: map[string]cty.Value{}}
	for _, name := range slices.Sorted(maps.Keys(variables)) {
		line("variable", name, variables[name])
		caller.Variables[name] = valueOf(variables[name])
	}
	declare := func(blockType string, context userfunc.ContextFunc, sources ...string) map[string]function.Function {
		var (
			bodies []hcl.Body
			hex    []string
		)
		for i, source := range sources {
			file, _ := hclsyntax.ParseConfig([]byte(source), "f", hcl.Pos{Line: 1, Column: 1, Byte: 1000 * i})
			bodies = append(bodies, file.Body)
			hex = append(hex, fmt.Sprintf("%x", source))
		}
		body := bodies[0]
		if len(bodies) > 1 {
			body = hcl.MergeBodies(bodies)
		}
		functions, rest, diags := userfunc.DecodeUserFunctions(body, blockType, context)
		attributes, more := rest.JustAttributes()
		line("declare", strings.Join(hex, ","), blockType, inTextOrder(diags), signatures(functions), inTextOrder(more), contentAttributes(attributes))
		return functions
	}
	rnd := rand.New(rand.NewSource(28))
	sources := slices.Clone(declarations)
	for range 700 {
		sources = append(sources, randomDeclarations(rnd))
	}
	for i, source := range sources {
		declare("function", nil, source)
		if i%8 == 0 {
			declare("fn", nil, source)
			declare("function", nil, source, sources[rnd.Intn(len(sources))])
		}
	}
	for i := range 260 {
		source, functions := userFunctionSources(rnd)
		calls := []string{}
		if i == 0 {
			source, calls = fixedFunctions, fixedCalls
		}
		for range 14 {
			calls = append(calls, userCall(rnd, functions, slices.Sorted(maps.Keys(variables)), 1+rnd.Intn(3)))
		}
		all := map[string]function.Function{}
		base := &hcl.EvalContext{Functions: all, Variables: map[string]cty.Value{"base": cty.NumberIntVal(10), "secret": cty.True.Mark("s")}}
		declared := declare("function", func() *hcl.EvalContext { return base }, source)
		values := valueFunctions()
		for _, name := range []string{"add", "pack", "same", "fail"} {
			all[name] = values[name]
		}
		maps.Copy(all, declared)
		caller.Functions = all
		for _, call := range calls {
			e, diags := hclsyntax.ParseExpression([]byte(call), "e", hcl.InitialPos)
			if diags.HasErrors() {
				panic(diags)
			}
			evaluate := func() string {
				return attempt(func() string {
					v, diags := e.Value(caller)
					return programFor(v) + "\t" + withCauses(diags)
				})
			}
			text := evaluate()
			if text == failed || len(text) > 20000 || evaluate() != text {
				continue
			}
			line("call", fmt.Sprintf("%x", call), text)
		}
	}
	return nil
}

const fixedFunctions = `
function "greet" {
  params = [name]
  result = "Hello, ${name}."
}
function "sum" {
  params = [a, b]
  result = a + b
}
function "all" {
  params         = []
  variadic_param = args
  result         = args
}
function "more" {
  params         = [first, second]
  variadic_param = rest
  result         = [first, second, rest]
}
function "missing" {
  params = []
  result = nonexist
}
function "deeper" {
  params = [x]
  result = [missing(), x, missing()]
}
function "closure" {
  params = [x]
  result = [base, x, secret]
}
function "caller" {
  params = []
  result = n
}
function "neg" {
  params = [val]
  result = -val
}
function "twice" {
  params = [a, a]
  result = a
}
function "hides" {
  params         = [a]
  variadic_param = a
  result         = a
}
function "words" {
  params = [true, null]
  result = [true, null]
}
function "add" {
  params = [a, b]
  result = [a, b]
}
function "later" {
  params = [x]
  result = last(x)
}
function "last" {
  params = [x]
  result = pack(x, add(x, 1))
}
`

var fixedCalls = []string{
	`greet("Ermintrude")`, "greet()", `greet("a", "b")`, "greet(l)", "greet(nul)", "greet(un)", "greet(u)", "greet(mn)", "greet(md)", "sum(1, 5)", "sum(1, s)", "sum(1)", "sum(l...)", "sum(1, 2, 3)", "sum(null, null)", "sum(null, un)", "sum(un, null)", "sum(mn, un)", "sum(s, un)", "sum(un, s)",
	"all()", `all("a", true, 1)`, "all(l...)", "all(t...)", "all(1, null)", "all(1, un)", "all(1, u)", "all(ml...)", "all(ml)", "all(lu)", "all(lu...)", "all(all(all()))", "more(1)", "more(1, 2)", "more(1, 2, 3, s)", "more(l...)", "more(1, l...)", "more(1, 2, nul)", "more(mn, 2, md)",
	"missing()", "missing(1)", "deeper(1)", "[deeper(1), missing()]", "closure(1)", "closure(mn)", "closure(un)", "caller()", "neg(sum(1, 3))", "neg(neg(mn))", "twice(1, 2)", "hides(1)", "hides(1, 2)", "words(1, 2)", "add(1, 2)", "add(s, 2)", "later(1)", "later(ml)", "later(nope)", "nope(1)", "gret(1)",
	"[for x in l : neg(x)]", "[for x in ml : neg(x)]", "[for x in l : deeper(x)]", `"${greet(greet("a"))}"`, "l[*][neg(-1)]", "un == neg(1) ? 1 : 2",
}

package main

import (
	"bufio"
	"fmt"
	"hash/fnv"
	"maps"
	"math/rand"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/tryfunc"
	"github.com/hashicorp/hcl/v2/ext/typeexpr"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	"github.com/zclconf/go-cty/cty/function"
)

// defaultsText gives the path and the program of each default value. In a path,
// "*" stands for the elements of a list, map or set.
func defaultsText(root *typeexpr.Defaults) string {
	list := []string{}
	var add func(d *typeexpr.Defaults, path string)
	add = func(d *typeexpr.Defaults, path string) {
		for name, v := range d.DefaultValues {
			list = append(list, path+name+"="+programFor(v))
		}
		for key, child := range d.Children {
			if key == "" {
				key = "*"
			}
			add(child, path+key+".")
		}
	}
	if root != nil {
		add(root, "")
	}
	slices.Sort(list)
	return joined(list)
}

// randomTypeSource gives the source of a type expression. If wrong is not
// zero, one in so many parts has an error.
func randomTypeSource(rnd *rand.Rand, depth, wrong int) string {
	if wrong > 0 && rnd.Intn(wrong) == 0 {
		return pick(rnd, []string{
			"list", "map", "set", "object", "tuple", "optional", "nope", "nope(string)", "string()", "any(1)", "bool(string)", "number(nope, 1)", "list()", "set(string, number)", "map(1, 2, 3)",
			"object()", "object({}, {})", "object(string)", "object([])", "tuple()", "tuple([], [])", "tuple({})", "tuple(string)", "optional(string)", "optional()", "1", "\"string\"", "[string]", "{a = string}", "a.b", "list[0]", "string[0]",
			"true", "null", "-1", "(string)", "(list(string))", "list((string))", "ns::list(string)", "list(string...)", "list(string).a", "object({[for x in y : x]...})", "tuple([for x in y : x])", "object({for k, v in y : k => v})", "string + 1", "object({(a) = string, \"b\" = string, 1 = string, a.b = string})", "object({\"${a}\" = string})", "é",
		})
	}
	if depth == 0 {
		return pick(rnd, []string{"string", "string", "number", "bool", "any"})
	}
	inner := func() string { return randomTypeSource(rnd, rnd.Intn(depth), wrong) }
	switch rnd.Intn(8) {
	case 0:
		return "list(" + inner() + ")"
	case 1:
		return "map(" + inner() + ")"
	case 2:
		return "set(" + inner() + ")"
	case 3:
		list := []string{}
		for range rnd.Intn(4) {
			list = append(list, inner())
		}
		return "tuple([" + strings.Join(list, ", ") + "])"
	default:
		return randomObjectSource(rnd, inner, wrong)
	}
}

func randomObjectSource(rnd *rand.Rand, inner func() string, wrong int) string {
	list := []string{}
	for _, name := range []string{"a", "b", "c", "d"}[:rnd.Intn(5)] {
		if wrong > 0 && rnd.Intn(wrong) == 0 {
			name = pick(rnd, []string{"a", "(a)", "\"a\"", "1", "a.b", "true", "null", "nope()", "\"${a}\""})
		}
		text := inner()
		switch rnd.Intn(8) {
		case 0, 1:
			text = "optional(" + text + ")"
		case 2, 3, 4, 5:
			text = "optional(" + text + ", " + randomDefault(rnd, text, wrong) + ")"
		}
		if wrong > 0 && rnd.Intn(2*wrong) == 0 {
			text = pick(rnd, []string{"optional()", "optional(string, 1, 2)", "optional(string, nope)", "optional(string, nope, 1)", "optional(nope, 1)", "optional(list(string), \"x\")", "optional(string, f())", "optional(optional(string))", "optional(string, 1, nope())", "(optional(string))", "optional(string, 1 + \"a\")"})
		}
		list = append(list, name+" = "+text)
	}
	return "object({ " + strings.Join(list, ", ") + " })"
}

// randomDefault gives the source of a default value for a type.
func randomDefault(rnd *rand.Rand, source string, wrong int) string {
	e, diags := hclsyntax.ParseExpression([]byte(source), "f", hcl.InitialPos)
	if diags.HasErrors() {
		return "null"
	}
	t, diags := typeexpr.TypeConstraint(e)
	if diags.HasErrors() || wrong > 0 && rnd.Intn(wrong) == 0 {
		return pick(rnd, []string{"null", "[]", "{}", "\"x\"", "[1, \"a\"]", "{ a = {} }", "nope"})
	}
	return literal(rnd, t)
}

// literal gives the source of a value that converts to the type.
func literal(rnd *rand.Rand, t cty.Type) string {
	if rnd.Intn(9) == 0 {
		return "null"
	}
	switch {
	case t == cty.String:
		return pick(rnd, []string{"\"x\"", "\"\"", "1", "true"})
	case t == cty.Number:
		return pick(rnd, []string{"1", "2.5", "\"3\""})
	case t == cty.Bool:
		return pick(rnd, []string{"true", "false", "\"true\""})
	case t == cty.DynamicPseudoType:
		return pick(rnd, []string{"\"x\"", "1", "[]", "{}", "[true]", "{ a = 1 }"})
	case t.IsMapType():
		return "{" + pick(rnd, []string{"", " a = " + literal(rnd, t.ElementType()) + " ", " x = " + literal(rnd, t.ElementType()) + ", a = " + literal(rnd, t.ElementType()) + " "}) + "}"
	case t.IsCollectionType():
		list := []string{}
		for range rnd.Intn(3) {
			list = append(list, literal(rnd, t.ElementType()))
		}
		return "[" + strings.Join(list, ", ") + "]"
	case t.IsTupleType():
		list := []string{}
		for _, e := range t.TupleElementTypes() {
			list = append(list, literal(rnd, e))
		}
		return "[" + strings.Join(list, ", ") + "]"
	}
	list := []string{}
	for _, name := range slices.Sorted(maps.Keys(t.AttributeTypes())) {
		if t.AttributeOptional(name) && rnd.Intn(2) == 0 {
			continue
		}
		list = append(list, name+" = "+literal(rnd, t.AttributeType(name)))
	}
	return "{" + strings.Join(list, ", ") + "}"
}

// guarded gives the value of f, or the other one if f makes go-cty panic.
func guarded(f func() cty.Value, other cty.Value) (v cty.Value) {
	defer func() {
		if recover() != nil {
			v = other
		}
	}()
	return f()
}

// givenValue gives a value to which the defaults of the type can apply. Now and
// then, it does not fit the type.
func givenValue(rnd *rand.Rand, t cty.Type) cty.Value {
	plain := t.WithoutOptionalAttributesDeep()
	switch rnd.Intn(28) {
	case 0:
		return cty.NullVal(plain)
	case 1:
		return cty.UnknownVal(plain)
	case 2:
		return cty.DynamicVal
	case 3:
		return givenValue(rnd, t).Mark(pick(rnd, []string{"x", "y"}))
	case 4:
		return pick(rnd, []cty.Value{cty.StringVal("w"), cty.EmptyObjectVal, cty.EmptyTupleVal, cty.NullVal(cty.DynamicPseudoType), cty.TupleVal([]cty.Value{cty.EmptyObjectVal}), cty.ObjectVal(map[string]cty.Value{"a": cty.EmptyObjectVal}), cty.ListValEmpty(cty.String), cty.MapValEmpty(cty.String)})
	case 5:
		return guarded(func() cty.Value { return cty.UnknownVal(plain).RefineNotNull() }, cty.DynamicVal)
	}
	many := func(ty func(i int) cty.Type, n int) []cty.Value {
		list := make([]cty.Value, n)
		alike := t.IsCollectionType() && rnd.Intn(2) == 0
		for i := range list {
			if alike && i > 0 {
				list[i] = variant(rnd, list[0])
				continue
			}
			list[i] = givenValue(rnd, ty(i))
		}
		return list
	}
	sequence := func(list []cty.Value) cty.Value {
		tuple := cty.TupleVal(list)
		switch rnd.Intn(3) {
		case 0:
			return guarded(func() cty.Value { return cty.ListVal(list) }, tuple)
		case 1:
			return guarded(func() cty.Value { return cty.SetVal(list) }, tuple)
		default:
			return tuple
		}
	}
	mapping := func(all map[string]cty.Value) cty.Value {
		object := cty.ObjectVal(all)
		if rnd.Intn(3) == 0 {
			return guarded(func() cty.Value { return cty.MapVal(all) }, object)
		}
		return object
	}
	switch {
	case t == cty.String:
		return pick(rnd, []cty.Value{cty.StringVal("s"), cty.StringVal(""), cty.NumberIntVal(7)})
	case t == cty.Number:
		return pick(rnd, []cty.Value{cty.NumberIntVal(5), cty.StringVal("6")})
	case t == cty.Bool:
		return pick(rnd, []cty.Value{cty.True, cty.False, cty.StringVal("false")})
	case t == cty.DynamicPseudoType:
		return pick(rnd, []cty.Value{cty.StringVal("d"), cty.EmptyObjectVal, cty.TupleVal([]cty.Value{cty.True})})
	case t.IsMapType():
		all := map[string]cty.Value{}
		for i, v := range many(func(int) cty.Type { return t.ElementType() }, rnd.Intn(4)) {
			all[[]string{"a", "k", "z"}[i]] = v
		}
		if len(all) == 0 && rnd.Intn(2) == 0 {
			return cty.MapValEmpty(plain.ElementType())
		}
		return mapping(all)
	case t.IsCollectionType():
		n := rnd.Intn(4)
		if n == 0 && rnd.Intn(2) == 0 {
			return pick(rnd, []cty.Value{cty.ListValEmpty(plain.ElementType()), cty.SetValEmpty(plain.ElementType())})
		}
		return sequence(many(func(int) cty.Type { return t.ElementType() }, n))
	case t.IsTupleType():
		return sequence(many(t.TupleElementType, t.Length()))
	}
	all := map[string]cty.Value{}
	for name, attribute := range sortedAttributeTypes(t) {
		switch {
		case t.AttributeOptional(name) && rnd.Intn(2) == 0, rnd.Intn(20) == 0:
		case rnd.Intn(8) == 0:
			all[name] = cty.NullVal(pick(rnd, []cty.Type{attribute.WithoutOptionalAttributesDeep(), cty.DynamicPseudoType}))
		default:
			all[name] = givenValue(rnd, attribute)
		}
	}
	return mapping(all)
}

// variant gives a value of the same type, with other values in some places. So the
// elements of a list or a map can have one type before the defaults, and several
// types after them.
//
// cty.Transform visits the attributes of an object in the random order of a Go
// map. So the choice for a part comes from its path, and not from its turn.
func variant(rnd *rand.Rand, v cty.Value) cty.Value {
	seed := rnd.Int63()
	return guarded(func() cty.Value {
		changed, err := cty.Transform(v, func(path cty.Path, part cty.Value) (cty.Value, error) {
			choice := fnv.New64a()
			_, _ = fmt.Fprintf(choice, "%d %#v", seed, path)
			switch choice.Sum64() >> 32 % 8 {
			case 0, 1:
				return cty.NullVal(part.Type()), nil
			case 2:
				return cty.UnknownVal(part.Type()), nil
			case 3:
				return part.Mark("v"), nil
			}
			return part, nil
		})
		if err != nil {
			return v
		}
		return changed
	}, v)
}

// sortedAttributeTypes gives the attributes of an object type in the order of
// their names, so that each run makes the same random values.
func sortedAttributeTypes(t cty.Type) func(yield func(string, cty.Type) bool) {
	return func(yield func(string, cty.Type) bool) {
		for _, name := range slices.Sorted(maps.Keys(t.AttributeTypes())) {
			if !yield(name, t.AttributeType(name)) {
				return
			}
		}
	}
}

// hclTypeExpressions writes the results of the package typeexpr. The kinds of
// rows are:
//
//   - "type", "constraint" and "defaults" for the three functions that read a
//     type, with the errors, the type, the default values and the type as text.
//   - "apply" for a value with the default values of a type, before and after the
//     conversion to the type.
func hclTypeExpressions(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	rnd := rand.New(rand.NewSource(27))
	sources := []string{
		"string", "number", "bool", "any", "list(string)", "list(any)", "set(number)", "map(bool)", "object({})", "tuple([])", "object({ a = string, b = list(object({ c = any })) })", "tuple([string, tuple([number])])",
		"object({ a = optional(string) })", "object({ a = optional(string, \"x\") })", "object({ a = optional(string, null) })", "object({ a = optional(list(string), [1, true]) })", "object({ a = optional(object({ b = optional(string, \"x\") }), {}) })",
		"object({ a = string, a = number })", "object({ b = optional(string, 1), b = optional(string, 2) })", "object({ a = optional(any, 1), b = optional(any, []), c = optional(any) })", "object({ \"a-b\" = string, \"c d\" = number })", "object({ true = string, null = number, \"\" = bool })",
		"map(object({ a = optional(string, \"x\") }))", "set(object({ a = optional(string, \"x\") }))", "tuple([object({ a = optional(string, \"x\") }), string])", "object({ é = optional(string, \"x\"), z = string })", "object({ list = list(string), optional = optional(string) })", "", "list(", "object({ a = })", "list(string", "object({ a = optional(string, 1 })", "object({ a = optional(string, 1, })",
	}
	for i := range 1500 {
		sources = append(sources, randomTypeSource(rnd, 1+rnd.Intn(4), []int{0, 25, 8}[i%3]))
	}
	seen := map[string]bool{}
	for i, source := range sources {
		if seen[source] {
			continue
		}
		seen[source] = true
		start := startPos(i)
		e, _ := hclsyntax.ParseExpression([]byte(source), "f", start)
		at := position(start.Line, start.Column, start.Byte)
		result := func(kind string, t cty.Type, d *typeexpr.Defaults, diags hcl.Diagnostics) {
			line(kind, at, fmt.Sprintf("%x", source), diagnostics(diags), programForType(t), defaultsText(d), typeexpr.TypeString(t))
		}
		t, diags := typeexpr.Type(e)
		result("type", t, nil, diags)
		t, diags = typeexpr.TypeConstraint(e)
		result("constraint", t, nil, diags)
		t, d, diags := typeexpr.TypeConstraintWithDefaults(e)
		result("defaults", t, d, diags)
		if diags.HasErrors() || d == nil {
			continue
		}
		for range 6 {
			writeApplied(line, source, t, d, givenValue(rnd, t))
		}
	}
	return nil
}

func writeApplied(line func(fields ...string), source string, t cty.Type, d *typeexpr.Defaults, v cty.Value) {
	result := func() string {
		return attempt(func() string {
			applied := d.Apply(v)
			after, err := convert.Convert(applied, t)
			text := failed
			if err == nil {
				text = programFor(after)
			}
			return programFor(applied) + "\t" + text
		})
	}
	// go-cty visits attributes in a random order, so leave out what can have
	// more than one result, and what makes it panic.
	first := result()
	for range 30 {
		if first == failed || result() != first {
			return
		}
	}
	line("apply", fmt.Sprintf("%x", source), programFor(v), first)
}

// hclExpressionFunctions writes the results of try, can and convert. The rows
// are those of expressions.tsv without the details of the errors.
func hclExpressionFunctions(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	names := slices.Sorted(maps.Keys(expressionVariables))
	for _, name := range names {
		line("variable", name, expressionVariables[name])
	}
	ctx := evaluationContext()
	ctx.Parent().Functions = valueFunctions()
	maps.Copy(ctx.Parent().Functions, map[string]function.Function{"try": tryfunc.TryFunc, "can": tryfunc.CanFunc, "convert": typeexpr.ConvertFunc})
	types := []string{"string", "number", "bool", "any", "list(string)", "list(any)", "set(string)", "set(any)", "map(string)", "map(any)", "object({})", "object({ a = string })", "object({ a = number, b = optional(string) })", "tuple([string, string])", "tuple([any])", "list(object({ a = any }))", "object({ a = optional(string, \"x\") })", "nope", "list", "list()", "string(1)", "1", "true", "l"}
	sources := []string{
		"convert()", "convert(1)", "convert(1, string, 2)", "convert(nope, string)", "convert(1, string).a", "convert(l, list(string))[0]", "convert(1, convert(1, string))", "convert(convert(1, string), number)", "convert([1, \"string\"]...)", "convert(1, [\"string\"]...)", "convert(1, []...)", "convert(1, u...)", "convert(1, ml...)", "convert(l...)", "convert(1, string...)", "convert(1, [string]...)", "convert(ls...)",
		"try(convert(\"a\", number), 1)", "try(convert(1, nope), 2)", "can(convert(\"a\", number))", "can(convert(1, nope))", "can(convert(un, string))", "try(convert(s, list(string)), [s])", "[for x in l : convert(x, string)]", "convert({ a = 1 }, map(string)).a",
		"try()", "try(1)", "try(nope)", "try(nope, 1)", "try(nope, s.a, l[9])", "try(nope, u, 1)", "try(un, 1)", "try(low, 1)", "try(ml, 1)", "try(lo, 1)", "try([un], 1)", "try({ a = [u] }, 1)", "try(set_u, 1)", "try(try(nope), 2)", "try(try(try(nope)))", "try(ls...)", "try(nope, ls...)", "try(te...)", "try(o...)", "try(nope...)", "try(s.a, tu...)", "try(ml...)", "try(nul, 1)", "try(mn, 1)", "try(md, 1)", "try(mun, 1)", "try(o.nope, o.a)", "try(1, nope)", "try(1 + , 2)",
		"can(1)", "can(nope)", "can(un)", "can(low)", "can([un])", "can()", "can(1, 2)", "can(can(nope))", "can(try(nope))", "can(l...)", "can(te...)", "can(mn)", "can(mun)", "can(md)", "can(ml)", "can(nul)", "can(tu...)", "can(set_u)", "can(fail()) ? 1 : 2", "can(l[*].a)", "try(lo[*].z, lo[*].a)", "[for x in l : try(x.a, x)]", "[for x in l : x if can(x.a)]",
	}
	for _, name := range names {
		for _, t := range types {
			sources = append(sources, "convert("+name+", "+t+")")
		}
	}
	rnd := rand.New(rand.NewSource(28))
	functions := []string{"try", "try", "can", "convert", "add", "fail", "same", "strict"}
	for range 2500 {
		source := randomCall(rnd, functions, names, rnd.Intn(4))
		if rnd.Intn(2) == 0 {
			source = pick(rnd, []string{"try", "can", "same"}) + "(convert(" + source + ", " + pick(rnd, types) + "))"
		}
		sources = append(sources, source)
	}
	seen := map[string]bool{}
	for i, source := range sources {
		if seen[source] || hasInfinity(source) {
			continue
		}
		seen[source] = true
		start := startPos(i)
		e, diags := hclsyntax.ParseExpression([]byte(source), "f", start)
		if hasLostCall(e) || diags.HasErrors() {
			continue
		}
		v, diags := e.Value(ctx)
		// Go gives the errors of all the arguments of a call. The README
		// describes the difference.
		if len(diags) > 1 && slices.ContainsFunc(diags, func(d *hcl.Diagnostic) bool { return d.Summary == "Invalid type specification" }) {
			continue
		}
		line("value", position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source), strconv.FormatBool(diags.HasErrors()), diagnostics(diags), programFor(v))
	}
	return nil
}

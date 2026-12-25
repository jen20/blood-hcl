package main

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/customdecode"
	"github.com/hashicorp/hcl/v2/hcldec"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

// The rows of specs.tsv hold a specification as a program for a stack. Its words
// are these, and those of containers.go for the types and values that they take:
//
//	attr/NAME attr!/NAME           an attribute with the type on top
//	const                          the value on top
//	expr/I                         specExpressions[I]
//	block/T block!/T               one block with the content on top
//	list/T/MIN/MAX                 also tuple/ and set/; 0 is no maximum
//	map/T/a,b object/T/a,b         blocks by their labels
//	attrs/T attrs!/T               the attributes of a block
//	label/I/NAME
//	default                        takes the primary and the other one
//	eval/I call/F validate/F       a function around the one on top
//	refine/WORDS                   with the words of operations.go and commas
//	object:a,b tuple:N             take the parts
//
// These words have an "=" before them.

// specExpressions are the expressions of the words "expr" and "eval".
var specExpressions = []string{
	"1 + 2", "n", "missing", "v", "[v, v]", "v.a", "\"x-${v}\"", "{ k = v }", "v == null ? \"none\" : \"some\"", "[for x in v : x]", "nul", "secret",
}

// specVariables are the variables for the expressions in the sources and in
// the specifications.
var specVariables = map[string]string{
	"n": "n:7", "s": "s:text", "yes": "true", "nul": "dynamic null", "nuls": "string null", "u": "dynamic unknown", "un": "number unknown", "us": "string unknown ^ab",
	"l": "n:1 n:2 [2]", "o": "s:x n:1 <a,b>", "secret": "s:hidden mark/m", "ms": "s:z mark/m [1]", "lu": "number list unknown", "tup": "n:1 s:b (2)",
}

func specContext() *hcl.EvalContext {
	ctx := &hcl.EvalContext{Variables: map[string]cty.Value{}}
	for name, program := range specVariables {
		ctx.Variables[name] = valueOf(program)
	}
	return ctx
}

// The values of the capsule type "keep" have the first byte of an expression,
// which is not evaluated.
var keepType = cty.CapsuleWithOps("keep", reflect.TypeFor[uint64](), &cty.CapsuleOps{
	ExtensionData: func(key any) any {
		if key != customdecode.CustomExpressionDecoder {
			return nil
		}
		return customdecode.CustomExpressionDecoderFunc(func(e hcl.Expression, _ *hcl.EvalContext) (cty.Value, hcl.Diagnostics) {
			at := e.Range().Start.Byte
			var diags hcl.Diagnostics
			if at%5 == 0 {
				diags = append(diags, &hcl.Diagnostic{Severity: hcl.DiagError, Summary: "Not kept", Subject: e.Range().Ptr()})
				return cty.UnknownVal(capsuleType("keep")), diags
			}
			return capsuleOf(fmt.Sprintf("keep:%d", at)), diags
		})
	},
})

func init() { capsuleTypes["keep"] = keepType }

// specFunctions are the functions of the word "call".
var specFunctions = map[string]function.Function{
	"wrap": specFunction(func(t cty.Type) cty.Type { return cty.Tuple([]cty.Type{t}) }, func(v cty.Value) (cty.Value, error) {
		return cty.TupleVal([]cty.Value{v}), nil
	}),
	"fail": specFunction(func(cty.Type) cty.Type { return cty.String }, func(cty.Value) (cty.Value, error) {
		return cty.NilVal, fmt.Errorf("it always fails")
	}),
}

func specFunction(typeFor func(cty.Type) cty.Type, call func(cty.Value) (cty.Value, error)) function.Function {
	return function.New(&function.Spec{
		Params: []function.Parameter{{Name: "v", Type: cty.DynamicPseudoType, AllowNull: true, AllowUnknown: true, AllowDynamicType: true, AllowMarked: true}},
		Type:   func(args []cty.Value) (cty.Type, error) { return typeFor(args[0].Type()), nil },
		Impl:   func(args []cty.Value, _ cty.Type) (cty.Value, error) { return call(args[0]) },
	})
}

// specRule gives the function of the word "validate".
func specRule(name string) func(cty.Value) hcl.Diagnostics {
	return func(v cty.Value) hcl.Diagnostics {
		d := &hcl.Diagnostic{Severity: hcl.DiagWarning, Summary: "Rule " + name}
		switch {
		case name == "error":
			d.Severity = hcl.DiagError
		case name == "known" && v.IsWhollyKnown():
			return nil
		case name == "place":
			d.Subject = &hcl.Range{Filename: "f", Start: hcl.Pos{Line: 9, Column: 9, Byte: 99}, End: hcl.Pos{Line: 9, Column: 9, Byte: 99}}
		}
		return hcl.Diagnostics{d}
	}
}

// specOf builds the specification of a program.
func specOf(program string) hcldec.Spec {
	var (
		m     machine
		specs []hcldec.Spec
	)
	for word := range strings.FieldsSeq(program) {
		text, ok := strings.CutPrefix(word, "=")
		if !ok {
			m.step(word)
			continue
		}
		specs = append(specs, nextSpec(text, &m, &specs))
	}
	return specs[0]
}

func nextSpec(word string, m *machine, specs *[]hcldec.Spec) hcldec.Spec {
	one := func() hcldec.Spec { return pop(specs, 1)[0] }
	number := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			panic(err)
		}
		return n
	}
	if list, ok := strings.CutPrefix(word, "object:"); ok {
		all := hcldec.ObjectSpec{}
		keys := names(list)
		for i, spec := range pop(specs, len(keys)) {
			all[keys[i]] = spec
		}
		return all
	}
	if n, ok := strings.CutPrefix(word, "tuple:"); ok {
		return hcldec.TupleSpec(slices.Clone(pop(specs, number(n))))
	}
	parts := strings.Split(word, "/")
	kind, required := strings.CutSuffix(parts[0], "!")
	switch kind {
	case "attr":
		return &hcldec.AttrSpec{Name: parts[1], Type: pop(&m.types, 1)[0], Required: required}
	case "const":
		return &hcldec.LiteralSpec{Value: pop(&m.values, 1)[0]}
	case "expr":
		return &hcldec.ExprSpec{Expr: specExpression(number(parts[1]))}
	case "block":
		return &hcldec.BlockSpec{TypeName: parts[1], Nested: one(), Required: required}
	case "list":
		return &hcldec.BlockListSpec{TypeName: parts[1], Nested: one(), MinItems: number(parts[2]), MaxItems: number(parts[3])}
	case "tuple":
		return &hcldec.BlockTupleSpec{TypeName: parts[1], Nested: one(), MinItems: number(parts[2]), MaxItems: number(parts[3])}
	case "set":
		return &hcldec.BlockSetSpec{TypeName: parts[1], Nested: one(), MinItems: number(parts[2]), MaxItems: number(parts[3])}
	case "map":
		return &hcldec.BlockMapSpec{TypeName: parts[1], Nested: one(), LabelNames: names(parts[2])}
	case "object":
		return &hcldec.BlockObjectSpec{TypeName: parts[1], Nested: one(), LabelNames: names(parts[2])}
	case "attrs":
		return &hcldec.BlockAttrsSpec{TypeName: parts[1], ElementType: pop(&m.types, 1)[0], Required: required}
	case "label":
		return &hcldec.BlockLabelSpec{Index: number(parts[1]), Name: parts[2]}
	case "default":
		both := pop(specs, 2)
		return &hcldec.DefaultSpec{Primary: both[0], Default: both[1]}
	case "eval":
		return &hcldec.TransformExprSpec{Wrapped: one(), Expr: specExpression(number(parts[1])), TransformCtx: specContext(), VarName: "v"}
	case "call":
		return &hcldec.TransformFuncSpec{Wrapped: one(), Func: specFunctions[parts[1]]}
	case "validate":
		return &hcldec.ValidateSpec{Wrapped: one(), Func: specRule(parts[1])}
	case "refine":
		return &hcldec.RefineValueSpec{Wrapped: one(), Refine: func(b *cty.RefinementBuilder) *cty.RefinementBuilder {
			for word := range strings.SplitSeq(parts[1], ",") {
				if word == "set" {
					b = b.NotNull()
					continue
				}
				b, _ = refineWord(b, word)
			}
			return b
		}}
	default:
		panic("unknown word " + word)
	}
}

func specExpression(i int) hcl.Expression {
	e, diags := hclsyntax.ParseExpression([]byte(specExpressions[i]), "spec", hcl.InitialPos)
	if diags.HasErrors() {
		panic(diags)
	}
	return e
}

// specBody is a body that is unknown or has marks if it has an attribute with
// the name "unknown" or "marked".
type specBody struct{ hcl.Body }

func (b specBody) has(name string) bool {
	_, ok := b.Body.(*hclsyntax.Body).Attributes[name]
	return ok
}

func (b specBody) Unknown() bool { return b.has("unknown") }

func (b specBody) BodyValueMarks() cty.ValueMarks {
	if b.has("marked") {
		return cty.NewValueMarks("body")
	}
	return nil
}

func wrappedContent(content *hcl.BodyContent) *hcl.BodyContent {
	for _, block := range content.Blocks {
		block.Body = specBody{block.Body}
	}
	return content
}

func (b specBody) Content(schema *hcl.BodySchema) (*hcl.BodyContent, hcl.Diagnostics) {
	content, diags := b.Body.Content(schema)
	return wrappedContent(content), diags
}

func (b specBody) PartialContent(schema *hcl.BodySchema) (*hcl.BodyContent, hcl.Body, hcl.Diagnostics) {
	content, rest, diags := b.Body.PartialContent(schema)
	return wrappedContent(content), rest, diags
}

// usesNameTwice tells whether bodies for the specification can have results in Go
// that depend on the order of a map, or that are the bug of a required attribute
// that two parts name. blood-hcl also refuses different numbers of labels.
func usesNameTwice(spec hcldec.Spec) bool {
	schema := hcldec.ImpliedSchema(spec)
	required := map[string]bool{}
	for _, a := range schema.Attributes {
		if before, ok := required[a.Name]; ok && (before || a.Required) {
			return true
		}
		required[a.Name] = a.Required
	}
	labels := map[string]int{}
	for _, b := range schema.Blocks {
		if n, ok := labels[b.Type]; ok && n != len(b.LabelNames) {
			return true
		}
		labels[b.Type] = len(b.LabelNames)
	}
	return false
}

func schemaText(schema *hcl.BodySchema) string {
	attributes, blocks := map[string]bool{}, map[string]string{}
	for _, a := range schema.Attributes {
		attributes[a.Name] = attributes[a.Name] || a.Required
	}
	for _, b := range schema.Blocks {
		blocks[b.Type] = strings.Join(b.LabelNames, ",")
	}
	list := []string{}
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		if attributes[name] {
			name += "!"
		}
		list = append(list, name)
	}
	for _, name := range slices.Sorted(maps.Keys(blocks)) {
		list = append(list, name+":"+blocks[name])
	}
	return joined(list)
}

// unknownFile is the name of the file in the range of a constant. In blood-hcl, a
// constant has no range.
const unknownFile = "<unknown>"

// sortedDiagnostics gives the diagnostics in the order of their texts, because
// the order in Go is that of a map.
func sortedDiagnostics(diags hcl.Diagnostics) string {
	list := []string{}
	for _, d := range diags {
		one := *d
		if d.Subject != nil && d.Subject.Filename == unknownFile {
			one.Subject = nil
		}
		list = append(list, diagnostics(hcl.Diagnostics{&one}))
	}
	slices.Sort(list)
	return joined(list)
}

// plainProgram leaves out the "?" of an optional attribute. In Go, the type of an
// empty collection keeps it, but blood-hcl removes it from the types of all
// values.
func plainProgram(v cty.Value) string { return strings.ReplaceAll(programFor(v), "?", "") }

// specParts gives the specifications directly in another one.
func specParts(spec hcldec.Spec) []hcldec.Spec {
	switch s := spec.(type) {
	case hcldec.ObjectSpec:
		return slices.Collect(maps.Values(s))
	case hcldec.TupleSpec:
		return s
	case *hcldec.BlockMapSpec:
		return []hcldec.Spec{s.Nested}
	case *hcldec.BlockObjectSpec:
		return []hcldec.Spec{s.Nested}
	case *hcldec.BlockSpec:
		return []hcldec.Spec{s.Nested}
	case *hcldec.BlockListSpec:
		return []hcldec.Spec{s.Nested}
	case *hcldec.BlockTupleSpec:
		return []hcldec.Spec{s.Nested}
	case *hcldec.BlockSetSpec:
		return []hcldec.Spec{s.Nested}
	case *hcldec.DefaultSpec:
		return []hcldec.Spec{s.Primary, s.Default}
	case *hcldec.TransformExprSpec:
		return []hcldec.Spec{s.Wrapped}
	case *hcldec.TransformFuncSpec:
		return []hcldec.Spec{s.Wrapped}
	case *hcldec.RefineValueSpec:
		return []hcldec.Spec{s.Wrapped}
	case *hcldec.ValidateSpec:
		return []hcldec.Spec{s.Wrapped}
	default:
		return nil
	}
}

// hasDynamicMap tells whether the specification has a map of blocks whose
// content has a part of the dynamic type. Go panics only if it decodes that part,
// but blood-hcl always refuses the specification.
func hasDynamicMap(spec hcldec.Spec) bool {
	if s, ok := spec.(*hcldec.BlockMapSpec); ok && hcldec.ImpliedType(s).HasDynamicTypes() {
		return true
	}
	return slices.ContainsFunc(specParts(spec), hasDynamicMap)
}

// hasKeyedLabel tells whether the source of the value is a label in a map or
// object of blocks. Go gives the source of another label then.
func hasKeyedLabel(spec hcldec.Spec) bool {
	inKeyed := false
	for {
		switch s := spec.(type) {
		case hcldec.ObjectSpec, hcldec.TupleSpec:
			return false
		case *hcldec.BlockLabelSpec:
			return inKeyed
		case *hcldec.BlockMapSpec, *hcldec.BlockObjectSpec:
			inKeyed = true
		case *hcldec.BlockSpec, *hcldec.BlockListSpec, *hcldec.BlockTupleSpec, *hcldec.BlockSetSpec:
			inKeyed = false
		default:
			if len(specParts(s)) == 0 {
				return false
			}
		}
		// For a DefaultSpec, this is the primary one, as in Go.
		spec = specParts(spec)[0]
	}
}

// showsKeyedLabel tells whether a diagnostic can have the place from
// [hasKeyedLabel] as its subject.
func showsKeyedLabel(spec hcldec.Spec) bool {
	switch spec.(type) {
	case *hcldec.BlockListSpec, *hcldec.BlockTupleSpec, *hcldec.BlockSetSpec, *hcldec.TransformFuncSpec, *hcldec.ValidateSpec:
		if hasKeyedLabel(spec) {
			return true
		}
	}
	return slices.ContainsFunc(specParts(spec), showsKeyedLabel)
}

// specText gives the results of all operations.
func specText(program, source string) string {
	file, _ := hclsyntax.ParseConfig([]byte(source), "f", hcl.InitialPos)
	return specBodyText(program, specBody{file.Body})
}

func specBodyText(program string, body hcl.Body) string {
	spec, ctx := specOf(program), specContext()
	value, diags := hcldec.Decode(body, spec, ctx)
	// If a map of blocks has several labels but no blocks, its value in Go has
	// only one level, which is not the implied type. Then it can also be different
	// from the type of other elements.
	if strings.Contains(program, "=map/") && strings.Contains(program, "/k,l") &&
		(strings.Contains(programFor(value), "emptymap") || strings.Contains(diagnostics(diags), "Unconsistent")) {
		return failed
	}
	impliedText := programForType(hcldec.ImpliedType(spec))
	if strings.Contains(program, "=eval/") || strings.Contains(program, "=call/") {
		impliedText = strings.ReplaceAll(impliedText, "?", "")
	}
	cells := []string{impliedText, schemaText(hcldec.ImpliedSchema(spec)), plainProgram(value), sortedDiagnostics(diags)}

	value, rest, diags := hcldec.PartialDecode(body, spec, ctx)
	left, _ := rest.JustAttributes()
	cells = append(cells, plainProgram(value), sortedDiagnostics(diags), joined(slices.Sorted(maps.Keys(left))))

	place := hcldec.SourceRange(body, spec)
	switch {
	case place.Filename == unknownFile:
		cells = append(cells, "none")
	case hasKeyedLabel(spec):
		cells = append(cells, "?")
	default:
		cells = append(cells, place.Filename+" "+span(place))
	}
	variables := []string{}
	for _, t := range hcldec.Variables(body, spec) {
		variables = append(variables, traversalText(t))
	}
	slices.Sort(variables)
	cells = append(cells, joined(variables))

	types := hcldec.ChildBlockTypes(spec)
	inner := []string{}
	for _, name := range slices.Sorted(maps.Keys(types)) {
		inner = append(inner, name+"="+schemaText(hcldec.ImpliedSchema(types[name])))
	}
	return strings.Join(append(cells, joined(inner)), "\t")
}

// specCases are the tests of hcldec, and more for special cases. A "|" in a
// source is the end of a line.
var specCases = [][2]string{
	{"=object:", ""},
	{"=object:", "a = 1|"},
	{"number =attr/a =object:a", "a = 1|"},
	{"number =attr/a", "a = 1|"},
	{"number =attr/a n:10 =const =default", "a = 1|"},
	{"number =attr/a n:10 =const =default", ""},
	{"number =attr/a n:10 =const =default =object:foo", "a = 1|"},
	{"number =attr/a", "a = \"1\"|"},
	{"number =attr/a", "a = true|"},
	{"number =attr!/a", ""},
	{"string object/attr? =attr/a", ""},
	{"string object/attr? =attr/a", "a = {}|"},
	{"string object/attr? =attr/a", "a = 1|"},
	{"=object: =block/b", "b {|}|"},
	{"=label/0/name =block/b", "b \"baz\" {|}|"},
	{"=label/0/name =block/b", "b \"baz\" {}|b \"foo\" {}|"},
	{"=label/0/name =block/b", "b {|}|"},
	{"=object: =block/b", ""},
	{"=object: =block/b", "a {}|"},
	{"=object: =block!/b", ""},
	{"=object: =block!/b", "b {}|b {}|"},
	{"=object: =block!/b", "b {}|b {}|b {}|"},
	{"string =attrs/b", "b {|}|"},
	{"string =attrs/b", "b {|  hello = \"world\"|}|"},
	{"string =attrs/b", "b {|  hello = true|}|"},
	{"string =attrs/b", "b {|  hello = true|  goodbye = 5|}|"},
	{"string =attrs/b", ""},
	{"string =attrs!/b", ""},
	{"string object/attr? =attrs/b", ""},
	{"string object/attr? =attrs/b", "b {|}|"},
	{"string object/attr? =attrs/b", "b {| a = {}| b = 1|}|"},
	{"string =attrs/b", "b {|}|b {|}|"},
	{"string =attrs!/b", "b {|}|b {|}|"},
	{"string =attrs/b", "b \"x\" {|}|"},
	{"string =attrs/b", "b {| c {}| d = 1|}|"},
	{"dynamic =attrs/b", "b {| c = 1| d = 2|}|"},
	{"dynamic =attrs/b", "b {| c = 1| d = u|}|"},
	{"number =attrs/b", "b {| c = [n]| d = missing| e = un|}|"},
	{"capsule/keep =attrs/b", "b {| c = missing| d = 1| e = 22|}|"},
	{"capsule/keep =attr/a", "a = missing|"},
	{"capsule/keep =attr/a", "a =  missing|"},
	{"capsule/keep =attr/a", ""},
	{"=object: =list/b/0/0", "b {}|b {}|"},
	{"=object: =list/b/0/0", ""},
	{"=label/0/name =list/b/0/0", "b \"foo\" {}|b \"bar\" {}|"},
	{"=object: =list/b/0/2", "b {}|b {}|b {}|"},
	{"=object: =list/b/10/0", "b {}|b {}|"},
	{"dynamic =attr/a =list/b/0/0", "b {| a = true|}|b {| a = 1|}|"},
	{"dynamic =attr/a =list/b/0/0", "b {| a = true|}|b {| a = \"not a bool\"|}|"},
	{"=object: =set/b/0/2", "b {}|b {}|"},
	{"=label/1/name =label/0/type =tuple:2 =set/b/0/0", "b \"foo\" \"bar\" {}|b \"bar\" \"baz\" {}|"},
	{"dynamic =attr/a =set/b/0/0", "b {| a = true|}|b {| a = 1|}|"},
	{"dynamic =attr/a =set/b/0/0", "b {| a = true|}|b {| a = \"not a bool\"|}|"},
	{"=object: =map/b/key", "b \"foo\" {}|b \"bar\" {}|"},
	{"=object: =map/b/k,l", "b \"foo\" \"bar\" {}|b \"bar\" \"baz\" {}|"},
	{"=object: =map/b/k,l", "b \"foo\" \"bar\" {}|b \"bar\" \"bar\" {}|"},
	{"=object: =map/b/k,l", "b \"foo\" \"bar\" {}|b \"foo\" \"baz\" {}|"},
	{"=object: =map/b/key", "b \"foo\" \"bar\" {}|"},
	{"=object: =map/b/k,l", "b \"bar\" {}|"},
	{"=object: =map/b/key", "b \"foo\" {}|b \"foo\" {}|"},
	{"=object: =map/b/k,l", "b \"foo\" \"bar\" {}|b \"foo\" \"bar\" {}|"},
	{"=label/0/name =map/b/type", "b \"foo\" \"bar\" {}|b \"bar\" \"baz\" {}|"},
	{"=label/0/name =map/b/type", "b \"foo\" {}|"},
	{"=object: =tuple/b/0/0", "b {}|b {}|"},
	{"=object: =tuple/b/0/0", ""},
	{"=label/0/name =tuple/b/0/0", "b \"foo\" {}|b \"bar\" {}|"},
	{"=object: =tuple/b/0/2", "b {}|b {}|b {}|"},
	{"=object: =tuple/b/10/0", "b {}|b {}|"},
	{"dynamic =attr/a =tuple/b/0/0", "b {| a = true|}|b {| a = 1|}|"},
	{"dynamic =attr/a =tuple/b/0/0", "b {| a = true|}|b {| a = \"not a bool\"|}|"},
	{"=object: =object/b/key", "b \"foo\" {}|b \"bar\" {}|"},
	{"=object: =object/b/key1,key2", "b \"foo\" \"bar\" {}|b \"bar\" \"baz\" {}|"},
	{"=object: =object/b/key1,key2", "b \"foo\" \"bar\" {}|b \"bar\" \"bar\" {}|"},
	{"=object: =object/b/key1,key2", "b \"foo\" \"bar\" {}|b \"foo\" \"baz\" {}|"},
	{"=object: =object/b/key", "b \"foo\" \"bar\" {}|"},
	{"=object: =object/b/key1,key2", "b \"bar\" {}|"},
	{"=object: =object/b/key", "b \"foo\" {}|b \"foo\" {}|"},
	{"=object: =object/b/key1,key2", "b \"foo\" \"bar\" {}|b \"foo\" \"bar\" {}|"},
	{"=label/0/name =object/b/type", "b \"foo\" \"bar\" {}|b \"bar\" \"baz\" {}|"},
	{"=label/0/name =object/b/type", "b \"foo\" {}|"},
	{"dynamic =attr/arg =object/b/type", "b \"foo\" {| arg = true|}|b \"bar\" {| arg = 1|}|"},
	{"number =attr/a =block/c =block/b", "b {|  c {|    a = 1|  }|}|"},
	{"=label/2/name =block/b", "b \"x\" \"y\" \"z\" {}|"},
	{"=label/12/name =block/b", ""},
	// Diagnostics from the functions of the caller.
	{"string =attr/a =validate/error", "a = 1|"},
	{"string =attr/a =validate/warning", "a = 1|"},
	{"string =attr/a =validate/place", "a = 1|"},
	{"string =attr/a =validate/warning =call/wrap", "a = 1|"},
	{"string =attr/a =validate/error =call/wrap", "a = 1|"},
	{"string =attr/a =call/fail", "a = 1|"},
	{"string =attr/a =call/fail =call/wrap =eval/4", "a = 1|"},
	{"s:x =const =call/fail", ""},
	{"string =attr/a =eval/6", "a = 1|"},
	{"string =attr/a =eval/2", "a = 1|"},
	{"string =attr/a =eval/6 =refine/^x-", "a = us|"},
	{"number =attr/a =refine/set,>=1", "a = un|"},
	{"number list =attr/a =refine/len>=1,len<=4", "a = lu|"},
	{"string =attr/a =refine/set =validate/known", "a = us|"},
	// Unknown bodies and marks.
	{"dynamic =attr/unknown =list/b/0/0", "b {| unknown = 1|}|b {| unknown = 2| c = 1|}|"},
	{"dynamic =attr/unknown =map/b/k", "b \"x\" {| c = 1|}|"},
	{"number =attr/unknown =map/b/k", "b \"x\" {| c = 1|}|b \"y\" {| unknown = 1|}|b \"z\" {| c = 1|}|"},
	{"number =attr/marked =list/b/0/0", "b {| marked = 1|}|b {}|"},
	{"number =attr/marked =set/b/0/0", "b {| marked = 1|}|b {}|"},
	{"number =attr/marked =map/b/k", "b \"x\" {| marked = 1|}|b \"y\" {}|"},
	{"number =attr/marked =block/b", "b {| marked = 1|}|"},
}

// randomSpec gives the program of a specification. Labels can only be in the
// content of blocks.
func randomSpec(rnd *rand.Rand, depth int, inBlock bool) string {
	name := func() string { return []string{"a", "b", "c", "d"}[rnd.Intn(4)] }
	mark := func() string { return []string{"", "", "!"}[rnd.Intn(3)] }
	if depth == 0 {
		switch n := rnd.Intn(12); {
		case n == 0:
			return "s:lit =const"
		case n == 1:
			return "number object/a list null =const"
		case n == 2:
			return fmt.Sprintf("=expr/%d", rnd.Intn(3))
		case n < 5 && inBlock:
			return fmt.Sprintf("=label/%d/name", rnd.Intn(2))
		case n == 5:
			return "=object:"
		case n == 6:
			return randomSpecType(rnd) + " =attrs" + mark() + "/" + name()
		case n == 7:
			return randomSpecType(rnd) + " =attr/" + []string{"unknown", "marked"}[rnd.Intn(2)]
		default:
			return randomSpecType(rnd) + " =attr" + mark() + "/" + name()
		}
	}
	same := func() string { return randomSpec(rnd, depth-1, inBlock) }
	content := func() string { return randomSpec(rnd, depth-1, true) }
	switch rnd.Intn(17) {
	case 0, 1, 2:
		return same() + " " + same() + " " + same() + " =object:x,y,z"
	case 3:
		return same() + " " + same() + " =tuple:2"
	case 4, 5:
		return content() + " =block" + mark() + "/" + name()
	case 6, 7:
		return fmt.Sprintf("%s =list/%s/%d/%d", content(), name(), rnd.Intn(2), rnd.Intn(3))
	case 8:
		return fmt.Sprintf("%s =tuple/%s/%d/%d", content(), name(), rnd.Intn(2), rnd.Intn(3))
	case 9:
		return fmt.Sprintf("%s =set/%s/%d/%d", content(), name(), rnd.Intn(2), rnd.Intn(3))
	case 10, 11:
		return content() + " =map/" + name() + "/" + []string{"k", "k,l"}[rnd.Intn(2)]
	case 12:
		return content() + " =object/" + name() + "/" + []string{"k", "k,l"}[rnd.Intn(2)]
	case 13:
		return same() + " " + same() + " =default"
	case 14:
		return fmt.Sprintf("%s =eval/%d", same(), rnd.Intn(len(specExpressions)))
	case 15:
		return same() + " =" + []string{"call/wrap", "call/fail", "validate/error", "validate/warning", "validate/known", "validate/place"}[rnd.Intn(6)]
	default:
		return same() + " =refine/set"
	}
}

func randomSpecType(rnd *rand.Rand) string {
	return []string{"string", "string", "number", "number", "bool", "dynamic", "dynamic", "number list", "string map", "string set", "string number object/a,b?", "dynamic object/a list", "capsule/keep"}[rnd.Intn(13)]
}

// randomSpecSource gives a source that often fits the specification.
func randomSpecSource(rnd *rand.Rand, spec hcldec.Spec) string {
	values := []string{
		"1", "2", "\"t\"", "\"5\"", "true", "null", "n", "s", "yes", "nul", "nuls", "u", "un", "us", "l", "o", "secret", "ms", "lu", "tup", "o.a", "l[0]", "missing", "[1, s]", "{ a = 1 }", "{ a = s, b = un }", "[{ a = 1 }, { a = s }]", "{ a = secret }", "1 + s", "[]",
	}
	// The order of the parts of an object is that of a map.
	schema := hcldec.ImpliedSchema(spec)
	slices.SortFunc(schema.Attributes, func(a, b hcl.AttributeSchema) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortStableFunc(schema.Blocks, func(a, b hcl.BlockHeaderSchema) int { return cmp.Compare(a.Type, b.Type) })
	var b strings.Builder
	seen := map[string]bool{}
	for _, a := range schema.Attributes {
		rare := a.Name == "unknown" || a.Name == "marked"
		if !seen[a.Name] && (rare && rnd.Intn(5) == 0 || !rare && rnd.Intn(4) != 0) {
			seen[a.Name] = true
			_, _ = fmt.Fprintf(&b, "%s = %s|", a.Name, values[rnd.Intn(len(values))])
		}
	}
	types := hcldec.ChildBlockTypes(spec)
	for _, block := range schema.Blocks {
		for range []int{0, 1, 1, 2, 3}[rnd.Intn(5)] {
			b.WriteString(block.Type)
			n := len(block.LabelNames)
			if rnd.Intn(12) == 0 {
				n = rnd.Intn(3)
			}
			for range n {
				b.WriteString([]string{" \"p\"", " \"q\"", " r"}[rnd.Intn(3)])
			}
			inner := randomSpecSource(rnd, types[block.Type])
			if inner == "" && rnd.Intn(3) != 0 {
				inner = "a = " + values[rnd.Intn(len(values))] + "|"
			}
			b.WriteString(" {|" + inner + "}|")
		}
	}
	if rnd.Intn(8) == 0 {
		b.WriteString([]string{"e = 1|", "f {}|", "a {}|", "b = 2|"}[rnd.Intn(4)])
	}
	return b.String()
}

// allUsesNameTwice applies [usesNameTwice] to a specification and to each one in
// it. Two parts of an object that read the same blocks also give results in the
// order of a map.
func allUsesNameTwice(spec hcldec.Spec) bool {
	return usesNameTwice(spec) || hasObject(spec) && readsBlocksTwice(spec) || slices.ContainsFunc(specParts(spec), allUsesNameTwice)
}

func readsBlocksTwice(spec hcldec.Spec) bool {
	seen := map[string]bool{}
	for _, b := range hcldec.ImpliedSchema(spec).Blocks {
		if seen[b.Type] {
			return true
		}
		seen[b.Type] = true
	}
	return false
}

func hasObject(spec hcldec.Spec) bool {
	_, ok := spec.(hcldec.ObjectSpec)
	return ok || slices.ContainsFunc(specParts(spec), hasObject)
}

// hclSpecs writes the results of the operations on specifications.
func hclSpecs(w *bufio.Writer) error {
	for _, name := range slices.Sorted(maps.Keys(specVariables)) {
		_, _ = fmt.Fprintf(w, "variable\t%s\t%s\n", name, specVariables[name])
	}
	for _, source := range specExpressions {
		_, _ = fmt.Fprintf(w, "expression\t%s\n", source)
	}
	emit := func(program, source string) {
		run := func() string {
			return attempt(func() string { return specText(program, strings.ReplaceAll(source, "|", "\n")) })
		}
		text := run()
		for range 8 {
			if text == failed || run() != text {
				return
			}
		}
		_, _ = fmt.Fprintf(w, "spec\t%s\t%s\t%s\n", program, source, text)
	}
	for _, c := range specCases {
		emit(c[0], c[1])
	}
	for _, seed := range specSeeds {
		rnd := rand.New(rand.NewSource(seed))
		for range specRows {
			program := randomSpec(rnd, 1+rnd.Intn(4), false)
			spec := specOf(program)
			if len(program) > 300 || allUsesNameTwice(spec) || hasDynamicMap(spec) || showsKeyedLabel(spec) {
				continue
			}
			for range 2 {
				if source := randomSpecSource(rnd, spec); len(source) < 400 {
					emit(program, source)
				}
			}
		}
	}
	return nil
}

var (
	specSeeds = []int64{16, 17, 18}
	specRows  = 700
)

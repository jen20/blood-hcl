package main

import (
	"bufio"
	"fmt"
	"maps"
	"math/big"
	"math/rand"
	"reflect"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

// The rows of values.tsv are
//
//	KIND VALUE SOURCE            the source for a value, which is in JSON with its type
//	tuple ITEMS... SOURCE        an expression from the sources of its parts
//	object NAMES AND VALUES... SOURCE
//	call NAME ARGUMENTS... SOURCE
//	expand NAME ARGUMENTS... SOURCE    a call with "..." after the last argument
//	traversal TRAVERSAL SOURCE
//	steps TRAVERSAL SOURCE       only the steps after the variable
//
// The KIND is "sound", or "wrong" if the source does not give the value again. All
// of the sources are in hexadecimal.
//
// The rows of encodings.tsv are
//
//	TARGET SOURCE FILE BLOCK
//
// Go decodes SOURCE to one of the encodeTargets, and then writes the struct as a
// file and as a block with the type "b". hcl/write/encode_tests.blood has the
// same structs.

// writtenTexts are the strings and the keys of random values.
var writtenTexts = []string{
	"", "a", "b", "for", "in", "if", "null", "true", "a-b", "-a", "1", "a.b", "a b", "é", "e\u0301", "日本", "\u0301", "\u200d", "👨‍👩‍👧", "\U000e0001", "\u00a0", "\u2028", "\ufeff", "\ufeffa", "\ufffd",
	"\x00", "\x7f", "\n", "a\nb\n", "\r\n", "\t", "\"", "\\", "\\n", "#", "//", "/*", "$", "%", "$$", "%%", "${", "%{", "$${", "%%{", "$$${", "%%%{", "$%{", "%${", "${a}", "%{ if a }", "$${a}", "a$", "a$$", "{", "}", "~}", "<<E\nx\nE\n", "'",
	"\u1fff", "\u0378", "\U0010ffff",
}

var writtenNumbers = []string{
	"0", "-0", "1", "-1", "0.1", "-2.5", "1e3", "1e-3", "1e40", "-1e-40", "123456789012345678901234567890.5", "9007199254740993", "18446744073709551616",
	"3.14159265358979323846264338327950288419716939937510582097494459230781640628620899862803482534211706798214808651", "1e400", "1e-400",
}

// literalText joins some of the writtenTexts.
func literalText(rnd *rand.Rand) string {
	var b strings.Builder
	for range pick(rnd, []int{1, 1, 1, 2, 3, 6}) {
		b.WriteString(pick(rnd, writtenTexts))
	}
	return b.String()
}

func literalNumber(rnd *rand.Rand) cty.Value {
	switch rnd.Intn(6) {
	case 0:
		return cty.NumberIntVal(rnd.Int63() - rnd.Int63())
	case 1:
		return cty.NumberFloatVal(rnd.NormFloat64())
	case 2:
		// All 512 bits.
		digits := new(big.Int).Rand(rnd, new(big.Int).Lsh(big.NewInt(1), 600))
		return cty.MustParseNumberVal(fmt.Sprintf("%de%d", digits, rnd.Intn(200)-200))
	default:
		return cty.MustParseNumberVal(pick(rnd, writtenNumbers))
	}
}

// literalType gives a random type for literalOf.
func literalType(rnd *rand.Rand, depth int) cty.Type {
	if depth == 0 || rnd.Intn(4) == 0 {
		return pick(rnd, []cty.Type{cty.String, cty.String, cty.Number, cty.Bool})
	}
	switch rnd.Intn(5) {
	case 0:
		return cty.List(literalType(rnd, depth-1))
	case 1:
		return cty.Map(literalType(rnd, depth-1))
	case 2:
		return cty.Set(literalType(rnd, depth-1))
	case 3:
		types := make([]cty.Type, rnd.Intn(4))
		for i := range types {
			types[i] = literalType(rnd, depth-1)
		}
		return cty.Tuple(types)
	default:
		attrs := map[string]cty.Type{}
		for range rnd.Intn(4) {
			attrs[cty.NormalizeString(literalText(rnd))] = literalType(rnd, depth-1)
		}
		return cty.Object(attrs)
	}
}

// literalOf gives a random value of the type that HCL can write.
func literalOf(rnd *rand.Rand, t cty.Type) cty.Value {
	if rnd.Intn(12) == 0 {
		return cty.NullVal(t)
	}
	switch {
	case t == cty.String:
		return cty.StringVal(literalText(rnd))
	case t == cty.Number:
		return literalNumber(rnd)
	case t == cty.Bool:
		return cty.BoolVal(rnd.Intn(2) == 0)
	case t.IsTupleType():
		var all []cty.Value
		for _, e := range t.TupleElementTypes() {
			all = append(all, literalOf(rnd, e))
		}
		return cty.TupleVal(all)
	case t.IsObjectType():
		all := map[string]cty.Value{}
		for _, name := range slices.Sorted(maps.Keys(t.AttributeTypes())) {
			all[name] = literalOf(rnd, t.AttributeType(name))
		}
		return cty.ObjectVal(all)
	}
	count := rnd.Intn(4)
	if t.IsMapType() {
		all := map[string]cty.Value{}
		for range count {
			all[cty.NormalizeString(literalText(rnd))] = literalOf(rnd, t.ElementType())
		}
		if len(all) == 0 {
			return cty.MapValEmpty(t.ElementType())
		}
		return cty.MapVal(all)
	}
	var all []cty.Value
	for range count {
		all = append(all, literalOf(rnd, t.ElementType()))
	}
	switch {
	case count == 0 && t.IsSetType():
		return cty.SetValEmpty(t.ElementType())
	case count == 0:
		return cty.ListValEmpty(t.ElementType())
	case t.IsSetType():
		return cty.SetVal(all)
	default:
		return cty.ListVal(all)
	}
}

// isLiteral says whether the source gives the value again.
func isLiteral(source []byte, v cty.Value) bool {
	expr, diags := hclsyntax.ParseExpression(source, "", hcl.InitialPos)
	if diags.HasErrors() {
		return false
	}
	found, diags := expr.Value(nil)
	if diags.HasErrors() {
		return false
	}
	again, err := convert.Convert(found, v.Type())
	return err == nil && again.RawEquals(v)
}

var writtenParts = []string{
	"1", "-1", "\"x\"", "\"$${a}\"", "x", "x.y[0]", "(x)", "a + b", "a - 1", "- a", "!a", "[1, 2]", "[]", "{}", "{ a = 1 }", "{\n  a = 1\n  bc = 2\n}", "[\n  1,\n  2\n]", "f(x)", "f({\n  a = 1\n})", "[for x in y : x]", "a ? b : c", "\"${x}\"",
}

func hclValues(seed int64, count int) func(w *bufio.Writer) error {
	return func(w *bufio.Writer) error {
		rnd := rand.New(rand.NewSource(seed))
		write := func(v cty.Value) error {
			text, err := ctyjson.Marshal(v, cty.DynamicPseudoType)
			if err != nil {
				return err
			}
			source := hclwrite.TokensForValue(v).Bytes()
			kind := "wrong"
			if isLiteral(source, v) {
				kind = "sound"
			}
			_, err = fmt.Fprintf(w, "%s\t%s\t%x\n", kind, text, source)
			return err
		}
		for _, text := range writtenTexts {
			for _, v := range []cty.Value{cty.StringVal(text), cty.ObjectVal(map[string]cty.Value{text: cty.True}), cty.MapVal(map[string]cty.Value{"a": cty.Zero, text: cty.Zero})} {
				if err := write(v); err != nil {
					return err
				}
			}
		}
		for _, text := range writtenNumbers {
			if err := write(cty.TupleVal([]cty.Value{cty.MustParseNumberVal(text)})); err != nil {
				return err
			}
		}
		for range count {
			if err := write(literalOf(rnd, literalType(rnd, 4))); err != nil {
				return err
			}
		}
		for range count / 4 {
			parts := make([]string, rnd.Intn(5))
			tokens := make([]hclwrite.Tokens, len(parts))
			for i := range parts {
				parts[i] = pick(rnd, writtenParts)
				tokens[i] = sourceTokens(parts[i])
			}
			kind := pick(rnd, []string{"tuple", "object", "call", "expand"})
			if kind == "expand" && len(parts) == 0 {
				kind = "call"
			}
			var result hclwrite.Tokens
			fields := []string{kind}
			switch kind {
			case "tuple":
				result = hclwrite.TokensForTuple(tokens)
			case "object":
				var items []hclwrite.ObjectAttrTokens
				for i := range len(tokens) / 2 {
					items = append(items, hclwrite.ObjectAttrTokens{Name: tokens[2*i], Value: tokens[2*i+1]})
				}
				parts = parts[:len(items)*2]
				result = hclwrite.TokensForObject(items)
			default:
				name := pick(rnd, []string{"f", "long_name", "a::b"})
				fields = append(fields, fmt.Sprintf("%x", name))
				if kind == "expand" {
					last := len(tokens) - 1
					tokens[last] = append(tokens[last], &hclwrite.Token{Type: hclsyntax.TokenEllipsis, Bytes: []byte("...")})
				}
				result = hclwrite.TokensForFunctionCall(name, tokens...)
			}
			for _, p := range parts {
				fields = append(fields, fmt.Sprintf("%x", p))
			}
			_, _ = fmt.Fprintf(w, "%s\t%x\n", strings.Join(fields, "\t"), result.Bytes())
		}
		for _, source := range []string{"a", "a.b", "a.b.c", "a[0]", "a[1.5].b", "a[\"b c\"]", "a[\"$${b}\"][\"\\n\"].c[12345678901234567890]", "é.e\u0301"} {
			traversal, diags := hclsyntax.ParseTraversalAbs([]byte(source), "", hcl.InitialPos)
			if diags.HasErrors() {
				return diags
			}
			_, _ = fmt.Fprintf(w, "traversal\t%x\t%x\n", source, hclwrite.TokensForTraversal(traversal).Bytes())
			// No row can end with a tab.
			if len(traversal) > 1 {
				_, _ = fmt.Fprintf(w, "steps\t%x\t%x\n", source, hclwrite.TokensForTraversal(traversal[1:]).Bytes())
			}
		}
		return nil
	}
}

type goValues struct {
	Name  string             `hcl:"name,label"`
	Kind  string             `hcl:"kind,label"`
	On    bool               `hcl:"on,optional"`
	Port  uint16             `hcl:"port,optional"`
	Ratio float64            `hcl:"ratio,optional"`
	Note  *string            `hcl:"note"`
	Tags  []string           `hcl:"tags,optional"`
	Any   cty.Value          `hcl:"any"`
	Inner *goInner           `hcl:"inner"`
	Check []goCheck          `hcl:"check,block"`
	Main  *goCheck           `hcl:"main,block"`
	Table map[string]int64   `hcl:"table,optional"`
	Lists map[string][]int64 `hcl:"lists,optional"`
	Tree  goTree             `hcl:"tree,block"`
	More  *bool              `hcl:"more"`
	Last  []goCheck          `hcl:"last,block"`
}

type goList struct {
	Item []goValues `hcl:"item,block"`
	End  *string    `hcl:"end"`
}

var encodeTargets = map[string]reflect.Type{
	"list":    reflect.TypeFor[goList](),
	"service": reflect.TypeFor[goService](),
	"tree":    reflect.TypeFor[goTree](),
	"values":  reflect.TypeFor[goValues](),
}

// randomFields writes a body that the struct type accepts.
func randomFields(rnd *rand.Rand, ty reflect.Type, depth int, body *hclwrite.Body) {
	for _, field := range reflect.VisibleFields(ty) {
		name, kind, _ := strings.Cut(field.Tag.Get("hcl"), ",")
		inner, isPointer := field.Type, field.Type.Kind() == reflect.Pointer
		switch kind {
		case "", "optional":
			if (isPointer || kind == "optional") && rnd.Intn(3) == 0 {
				continue
			}
			if isPointer {
				inner = inner.Elem()
			}
			body.SetAttributeValue(name, valueForField(rnd, inner))
		case "block":
			count := 1
			if inner.Kind() == reflect.Slice {
				count = rnd.Intn(3)
			} else if isPointer {
				count = rnd.Intn(2)
			}
			for inner.Kind() != reflect.Struct {
				inner = inner.Elem()
			}
			if inner == ty && depth == 0 {
				continue
			}
			for range count {
				var labels []string
				for _, label := range reflect.VisibleFields(inner) {
					if strings.HasSuffix(label.Tag.Get("hcl"), ",label") {
						labels = append(labels, randomLiteral(rnd))
					}
				}
				randomFields(rnd, inner, depth-1, body.AppendNewBlock(name, labels).Body())
			}
		}
	}
}

// randomLiteral gives a text that Go writes and reads without a change, also as
// the key of an object.
func randomLiteral(rnd *rand.Rand) string {
	for {
		text := cty.NormalizeString(literalText(rnd))
		v := cty.ObjectVal(map[string]cty.Value{text: cty.StringVal(text)})
		if isLiteral(hclwrite.TokensForValue(v).Bytes(), v) {
			return text
		}
	}
}

func valueForField(rnd *rand.Rand, ty reflect.Type) cty.Value {
	switch ty.Kind() {
	case reflect.Bool:
		return cty.BoolVal(rnd.Intn(2) == 0)
	case reflect.Uint16, reflect.Int64:
		return cty.NumberIntVal(int64(rnd.Intn(65536)))
	case reflect.Float64:
		return cty.NumberFloatVal(rnd.NormFloat64())
	case reflect.String:
		return cty.StringVal(randomLiteral(rnd))
	case reflect.Slice:
		var all []cty.Value
		for range rnd.Intn(3) {
			all = append(all, valueForField(rnd, ty.Elem()))
		}
		return cty.TupleVal(all)
	case reflect.Map:
		all := map[string]cty.Value{}
		for range rnd.Intn(3) {
			all[randomLiteral(rnd)] = valueForField(rnd, ty.Elem())
		}
		return cty.ObjectVal(all)
	}
	if ty == reflect.TypeFor[goInner]() {
		return cty.ObjectVal(map[string]cty.Value{"a": cty.NumberIntVal(int64(rnd.Intn(9))), "b": pick(rnd, []cty.Value{cty.NullVal(cty.String), cty.StringVal("x")})})
	}
	for {
		v := literalOf(rnd, literalType(rnd, 2))
		if isLiteral(hclwrite.TokensForValue(v).Bytes(), v) {
			return v
		}
	}
}

func hclEncodings(seed int64, count int) func(w *bufio.Writer) error {
	return func(w *bufio.Writer) error {
		rnd := rand.New(rand.NewSource(seed))
		for range count {
			for _, name := range slices.Sorted(maps.Keys(encodeTargets)) {
				target := reflect.New(encodeTargets[name])
				file := hclwrite.NewEmptyFile()
				randomFields(rnd, target.Type().Elem(), 3, file.Body())
				source := file.Bytes()
				parsed, diags := hclsyntax.ParseConfig(source, "", hcl.InitialPos)
				if diags.HasErrors() {
					return fmt.Errorf("%w in %s", diags, source)
				}
				if diags := gohcl.DecodeBody(parsed.Body, nil, target.Interface()); diags.HasErrors() {
					return fmt.Errorf("%w in %s", diags, source)
				}
				withoutNil(target.Elem())
				body, block := hclwrite.NewEmptyFile(), hclwrite.NewEmptyFile()
				gohcl.EncodeIntoBody(target.Interface(), body.Body())
				block.Body().AppendBlock(gohcl.EncodeAsBlock(target.Interface(), "b"))
				_, _ = fmt.Fprintf(w, "%s\t%x\t%x\t%x\n", name, source, body.Bytes(), block.Bytes())
			}
		}
		return nil
	}
}

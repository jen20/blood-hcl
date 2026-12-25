package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"

	oldtextseg "github.com/apparentlymart/go-textseg/v15/textseg"
	"github.com/apparentlymart/go-textseg/v17/textseg"
	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hcldec"
	hcljson "github.com/hashicorp/hcl/v2/json"
)

// jsonStrings are the contents of strings in JSON documents: templates,
// traversals, calls and other text, also with errors.
var jsonStrings = []string{
	"", "a", "x y", "n", "true", "null", "1", "//", "é", `\u00e9`, `e\u0301x`, `\ud83d\ude00`, `\ud800`, `\udc00x`, `\u0000`, `\/\b\f\n\r\t\\\"`, "\U0001F468\u200D\U0001F469", "\xff", "\xe2\x82x", "\\u0060",
	"${n}", "${s}", "a${s}b", "${n}${two}", "$${n}", "%%{n}", "$${", "${", "%{", "$", "%", "$$", "a $ b", "${}", "${n", "${n} }", "}", "${ n }", "${~ n ~} x", " ${n}", "${nope}", "a ${nope} b", "${nope}${nope}", `\u00e9${nope}`, `\n${nope}`, `\n ${n + }`, "é${nope}", "${ub}", "${us}!", "${u}", "a${un}", "${nul}", "a${nul}", "${l}", "a${l}", "${o.a}", "${o.nope}", "${l[9]}",
	`${\"x\"}`, `${o[\"a\"]}`, `${\"a${n}\"}`, `${\"}`, `${{a = 1}}`, `${[1, 2]}`, `${[for x in l : x]}`, `${{for k, x in o : k => x}}`, "${l[*]}", "${1 + 2}", "${half}", "${inner}", "${t ? 1 : s}", "${1.2.3}", "${n}\ufeff", "\ufeff", "\ufeff${n}", "\ufeffx", "a\ufeff",
	"%{if t}x%{endif}", "%{if t}x%{else}y%{endif}", "%{if nope}x%{endif}", "%{for x in l}${x},%{endfor}", "%{ for x in l ~} ${x} %{ endfor ~}", "%{if t}", "%{endif}", "%{nope}", "%{ if t }${n}%{ endif }",
	"var.name", "a.b.c", "l[0]", `o[\"a\"]`, "a[*].b", "a.*.b", "a[*]", "a.0", "a.0.1", " a", "a ", "a.b c", "a.", "a[", "a[n]", "é.é", "a-b", "a.b[\\\"${n}\\\"]", `a\n.b`, `\na`, "a[-1]", "a[1.5]", "a # c", "/* c */ a.b", "a::b",
	"f()", "list(string)", "map(list(number))", "f(a, 1)", "f(a", "f(a) b", "f (a)", " f(a)", "ns::f(a...)", "f(a).b", "(f(a))", "f(1)[0]", "1(a)", "f(", "/* c */ f(a)", `f(\"x\")`, `f(\n1,\n2)`, "é(é)", "object({a=string})", "f)(",
	"\u0b95\u0bcd\u0bb7", "\U0001F1E9\U0001F1EA${nope}", "\u1100\u1161${nope}",
}

// jsonBad are strings with errors of JSON, with their quotes.
var jsonBad = []string{
	`"\q"`, `"a\u12g4"`, `"abc`, `"`, `"a\`, `"a\"`, `"\u12`, `"\u12"`, `"é\q"`, "\"a\nb\"", "\"a\tb\"", "\"\x00\"", `"\u"`, `"\x41"`, `"\'"`, "\"\\\n\"", "\"\\\t\"", "\"\xff\\q\"", `"\\\\`, `"\\\"`, `"\\\q"`, `"\é"`, "\"e\u0301\\q\"", "\"\x7f\"",
}

var jsonNumbers = []string{
	"0", "1", "-1", "-0", "1.5", "1e5", "1E+05", "1e-5", "01", "1-2", "-", "+1", "1.", ".5", "1e", "1e+", "--1", "1.2.3", "12345678901234567890123456789", "0.1", "1e100", "1e-100", "-1.25e+3", "1e", "1e5e5", "0x10", "1_000", "123456789012345678901234567890.123456789012345678901234567890",
	"1e9999", "1.0", "100", "0.0", "-0.0", "3.14159265358979323846264338327950288419716939937510582097494459",
}

var jsonWords = []string{
	"true", "false", "null", "true", "null", "True", "tru", "nul", "undefined", "NaN", "Infinity", "TRUE", "nil", "none", "a_b", "_a", "falsee", "flase", "x", "true1", "é", "tr ue",
}

// jsonPieces build documents that are often wrong.
var jsonPieces = []string{
	"{", "{", "{", "}", "}", "}", "[", "[", "]", "]", ",", ",", ",", ":", ":", ":", "=", ";", "'", "/", "// c\n", "#", " ", "\n", "\t", "\r\n", "\r", "\"a\"", "\"a\":", "\"b\":", "\"b\":", "\"a\": 1", "\"a\": 1,", "1", "1", "true", "null", "\"x\"", "\"", "\\", "\xff", "é", "\u00a0", "\ufeff", "\x00", "{}", "[]", "[{}]", "\"\\q\"", "-", "nul",
}

func jsonText(rnd *rand.Rand) string { return "\"" + pick(rnd, jsonStrings) + "\"" }

func jsonSpace(rnd *rand.Rand) string {
	return pick(rnd, []string{"", "", "", "", "", "", " ", " ", "\n", "\n  ", "\t", "\r\n", "\r"})
}

func jsonScalar(rnd *rand.Rand) string {
	switch rnd.Intn(24) {
	case 0:
		return pick(rnd, jsonBad)
	case 1, 2, 3:
		return pick(rnd, jsonNumbers[:8])
	case 4:
		return pick(rnd, jsonNumbers)
	case 5, 6, 7:
		return pick(rnd, jsonWords[:5])
	case 8:
		return pick(rnd, jsonWords)
	default:
		return jsonText(rnd)
	}
}

// randomJSON gives a document. The names are those of the properties.
func randomJSON(rnd *rand.Rand, names []string, depth int) string {
	s := func() string { return jsonSpace(rnd) }
	comma := func(last bool) string {
		if last != (rnd.Intn(60) == 0) {
			return ""
		}
		return ","
	}
	var b strings.Builder
	n := rnd.Intn(5)
	switch kind := rnd.Intn(5); {
	case depth == 0 || kind == 0:
		return jsonScalar(rnd)
	case kind < 3:
		b.WriteString("[" + s())
		for i := range n {
			b.WriteString(randomJSON(rnd, names, depth-1) + s() + comma(i == n-1) + s())
		}
		b.WriteString("]")
	default:
		b.WriteString("{" + s())
		for i := range n {
			name := "\"" + pick(rnd, names) + "\""
			if rnd.Intn(80) == 0 {
				name = randomJSON(rnd, names, 1)
			}
			b.WriteString(name + s() + ":" + s() + randomJSON(rnd, names, depth-1) + s() + comma(i == n-1) + s())
		}
		b.WriteString("}")
	}
	return b.String()
}

// hasOtherClusters reports whether the version of go-textseg that the JSON scanner
// uses divides the source into other characters than the one that this module
// uses. The README describes the difference.
func hasOtherClusters(source string) bool {
	for data := []byte(source); len(data) > 0; {
		before, _, _ := oldtextseg.ScanGraphemeClusters(data, true)
		now, _, _ := textseg.ScanGraphemeClusters(data, true)
		if before != now {
			return true
		}
		data = data[now:]
	}
	return false
}

// withFault changes a document in some places.
func withFault(rnd *rand.Rand, source string) string {
	for range rnd.Intn(4) {
		if source == "" {
			return source
		}
		from := rnd.Intn(len(source))
		to := min(len(source), from+rnd.Intn(4))
		switch rnd.Intn(5) {
		case 0:
			source = source[:from]
		case 1:
			source = source[:from] + source[to:]
		default:
			source = source[:from] + pick(rnd, jsonPieces) + source[from:]
		}
	}
	return source
}

// jsonValueText gives the results of the operations on an expression. The first
// value is the one without a context.
func jsonValueText(source string, start hcl.Pos, ctx *hcl.EvalContext) string {
	return attempt(func() string {
		e, diags := hcljson.ParseExpressionWithStartPos([]byte(source), "f", start)
		evaluate := func(ctx *hcl.EvalContext) string {
			v, diags := e.Value(ctx)
			return programFor(v) + "\t" + evaluationDiagnostics(diags)
		}
		t, _ := hcl.AbsTraversalForExpr(e)
		return strings.Join([]string{
			diagnostics(diags), evaluate(nil), span(e.Range()) + " " + span(e.StartRange()), evaluate(ctx), traversalTexts(e.Variables()), traversalText(t),
			cmp.Or(hcl.ExprAsKeyword(e), "none"), staticText(e), callText(e),
		}, "\t")
	})
}

// lineEnds shows the ends of lines in a value, because a row is one line.
var lineEnds = strings.NewReplacer("\n", "\u240a", "\r", "\u240d")

var (
	jsonSeeds = []int64{18, 19}
	jsonRows  = 800
)

// hclJSON writes the results of the operations on JSON expressions.
func hclJSON(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	for _, name := range slices.Sorted(maps.Keys(expressionVariables)) {
		line("variable", name, expressionVariables[name])
	}
	ctx := evaluationContext()
	seen := map[string]bool{}
	emit := func(source string) {
		if seen[source] || hasOtherClusters(source) || len(source) > 400 {
			return
		}
		start := startPos(len(seen))
		seen[source] = true
		if text := jsonValueText(source, start, ctx); text != failed {
			line("json", position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source), lineEnds.Replace(text))
		}
	}
	sources := []string{
		"", " ", "{}", "[]", "{ }", "[ ]", "{} x", "{}}", "[1,]", "[,]", "[1 2]", "[1:2]", "[1}", "[1", "[", "[[1 2], 3]", "[[1 2] 3], 4]", "{", "{\"a\"", "{\"a\":", "{\"a\":1", "{\"a\":1,", "{\"a\":1,}", "{\"a\" 1}", "{\"a\" = 1}", "{\"a\"}", "{\"a\",}", "{\"a\":}", "{\"a\":1]", "{\"a\":1 \"b\":2}", "{a:1}", "{1:1}", "{null:1}", "{{}:1}", "{[]:1}", "{,}", "{:}", "]", "}", ":", ",", "=",
		"{\"a\":1,\"a\":2}", "{\"${n}\":1,\"2\":2}", "{\"${nope}\":1}", "{\"${nul}\":1,\"b\":\"${nope}\"}", "{\"${u}\":1,\"${l}\":2}", "{\"${us}\":\"${nope}\"}", "{\"${o}\":{\"${l}\":1}}", "{\"\":1}", "{\"a\":1,\"a\":\"${nope}\",\"a\":3}", "{\"${s}\":1,\"hi\":2}",
		"[\"${mn}\", \"a${mn}\"]", "{\"a\":\"${mn}\"}", "{\"a\":[1 2],\"b\":2}", "{\"a\":{\"b\" 1},\"c\":2}", "{\"a\":{\"b\" {\"c\":1}},\"d\":2}", "[{\"a\":1 {} \"b\":2}, 1]", "\ufeff{}",
		strings.Repeat("[", 60) + "1" + strings.Repeat("]", 60), strings.Repeat("[", 60) + "1" + strings.Repeat("]", 59), strings.Repeat("[", 60), strings.Repeat("{\"a\":", 40) + "1" + strings.Repeat("}", 40), strings.Repeat("{\"a\":[", 30) + "1", strings.Repeat("{\"a\":[", 30) + "1" + strings.Repeat("]}", 29) + "}]", strings.Repeat("{", 60),
	}
	for _, group := range [][]string{jsonStrings, jsonBad, jsonNumbers, jsonWords} {
		for _, s := range group {
			if len(group) == len(jsonStrings) {
				s = "\"" + s + "\""
			}
			sources = append(sources, s, "{"+s+": "+s+"}", "["+s+", "+s+"]", " "+s+" x", "{\"b\": \n"+s)
		}
	}
	for _, source := range sources {
		emit(source)
	}
	names := append([]string{"a", "a", "b", "c", "//", "n"}, jsonStrings[:24]...)
	for _, seed := range jsonSeeds {
		rnd := rand.New(rand.NewSource(seed))
		for range jsonRows {
			emit(randomJSON(rnd, names, 1+rnd.Intn(3)))
			emit(withFault(rnd, randomJSON(rnd, names, 1+rnd.Intn(3))))
			emit(randomPieces(rnd, jsonPieces, 14))
		}
	}
	return nil
}

// jsonPlaces removes the ranges that are not set. Here they are none.
func jsonPlaces(text string) string { return strings.ReplaceAll(text, "0:0:0-0:0:0", "none") }

// jsonContexts gives the path to the property at each third byte of a source.
func jsonContexts(file *hcl.File, start hcl.Pos, size int) string {
	list := []string{}
	nav := file.Nav.(interface{ ContextString(offset int) string })
	for at := 0; at < size; at += 3 {
		list = append(list, fmt.Sprintf("%x", nav.ContextString(start.Byte+at)))
	}
	return strings.Join(list, ",")
}

// contentsWithValues also describes the values of the attributes, and reads the
// blocks as attributes.
func contentsWithValues(content *hcl.BodyContent) string {
	list := []string{contentText(content)}
	for _, a := range content.Attributes {
		list = append(list, a.Name+"="+span(a.NameRange)+" "+span(a.Expr.Range()))
	}
	slices.Sort(list[1:])
	for _, b := range content.Blocks {
		attributes, diags := b.Body.JustAttributes()
		list = append(list, contentAttributes(attributes)+"!"+diagnostics(diags))
	}
	return strings.Join(list, "|")
}

// commentSchema gives a schema as [testSchema] does. A "~" is the name "//".
func commentSchema(text string) *hcl.BodySchema {
	schema := testSchema(text)
	for i, a := range schema.Attributes {
		schema.Attributes[i].Name = strings.ReplaceAll(a.Name, "~", "//")
	}
	for i, b := range schema.Blocks {
		schema.Blocks[i].Type = strings.ReplaceAll(b.Type, "~", "//")
	}
	return schema
}

// hclJSONBodies writes the results of the operations on JSON bodies.
func hclJSONBodies(w *bufio.Writer) error {
	schemas := []string{
		"/", "a / b", "a! b! / b c", "a / b:name", "a / b:name,kind c:name", "x! a! a! / b b:name", "b c / a d", "a b c d e x / x b:p,q,r c:l", "a! / b", "/ b:n c:n x:n", "~ / b", "/ ~ b:n", "/ a:n,m b",
	}
	seen := map[string]bool{}
	emit := func(rnd *rand.Rand, source string) {
		if seen[source] || hasOtherClusters(source) || len(source) > 300 {
			return
		}
		start := startPos(len(seen))
		seen[source] = true
		first, second := pick(rnd, schemas), pick(rnd, schemas)
		text := attempt(func() string {
			file, diags := hcljson.ParseWithStartPos([]byte(source), "f", start)
			body := file.Body
			cells := []string{diagnostics(diags), jsonContexts(file, start, len(source)), span(body.MissingItemRange())}
			content, diags := body.Content(commentSchema(first))
			cells = append(cells, diagnostics(diags), contentsWithValues(content))
			content, rest, diags := body.PartialContent(commentSchema(first))
			cells = append(cells, diagnostics(diags), contentsWithValues(content))
			content, diags = rest.Content(commentSchema(second))
			cells = append(cells, diagnostics(diags), contentsWithValues(content))
			attributes, diags := rest.JustAttributes()
			return strings.Join(append(cells, diagnostics(diags), contentAttributes(attributes)), "\t")
		})
		if text != failed {
			_, _ = fmt.Fprintln(w, strings.Join([]string{position(start.Line, start.Column, start.Byte), fmt.Sprintf("%x", source), first, second, lineEnds.Replace(jsonPlaces(text))}, "\t"))
		}
	}
	sources := []string{
		"{\"\":{\"\":{\"a\":[1]}}}", "{\"a\":{\"\":[{}]}}", "", "{}", "[]", "1", "null", "\"a\"", "[1]", "[{}]", "[[]]", "[{},1,{}]", "{} {}", "{", "[{\"a\":1},{\"a\":2}]", "[{\"a\":1},{\"b\":[{},{}]}]", "{\"a\":1,\"a\":2}", "{\"//\":1,\"a\":1}", "{\"b\":null}", "{\"b\":1}", "{\"b\":[]}", "{\"b\":[null]}", "{\"b\":[[{}]]}", "{\"b\":[{},{}]}", "{\"b\":[1,\"x\"]}", "{\"b\":{\"x\":{},\"y\":[{},{}]}}", "{\"b\":[{\"x\":{}},{\"x\":{\"a\":1}}]}", "{\"b\":{}}", "{\"b\":{\"x\":null}}", "{\"b\":{\"x\":{\"y\":{\"z\":{}}}}}",
		"{\"b\":{\"x\":[{\"y\":{}},1]}}", "{\"b\":{\"//\":1,\"x\":{}}}", "{\"b\":{},\"b\":{}}", "{\"aa\":1,\"B\":1}", "{\"a\":{\"a\":{}}}", "{\n  \"a\": 1,\n  \"b\": {\n    \"x\": {\n      \"a\": \"${n}\"\n    }\n  }\n}\n",
	}
	names := []string{"a", "a", "b", "b", "b", "c", "x", "d", "e", "//", "é", "aa"}
	for _, seed := range jsonSeeds {
		rnd := rand.New(rand.NewSource(seed))
		for _, source := range sources {
			for range 3 {
				emit(rnd, source)
				seen[source] = false
			}
		}
		for i := range jsonRows {
			source := randomJSON(rnd, names, 2+rnd.Intn(4))
			if i%8 == 0 {
				source = withFault(rnd, source)
			}
			if !strings.HasPrefix(source, "{") && rnd.Intn(4) != 0 {
				source = "{\"b\":" + source + ",\"a\":1}"
			}
			emit(rnd, source)
		}
	}
	return nil
}

// hclJSONTexts writes the text of the diagnostics for JSON bodies.
func hclJSONTexts(w *bufio.Writer) error {
	rnd := rand.New(rand.NewSource(jsonSeeds[0]))
	names := []string{"a", "b", "b", "b", "x", "é", ""}
	for i := range jsonRows {
		source := "{\"b\":" + jsonSpace(rnd) + randomJSON(rnd, names, 2+rnd.Intn(3)) + "}"
		if i%4 == 0 {
			source = withFault(rnd, source)
		}
		file, diags := hcljson.Parse([]byte(source), "main.hcl")
		_, more := file.Body.Content(commentSchema("a! / b:name"))
		text, ok := diagnosticText(sameMessages(append(diags, more...)), map[string]*hcl.File{"main.hcl": file}, 0, i%3 == 0)
		text = strings.ReplaceAll(text, "\n\n  on  line 0:\n  (source code not available)", "")
		if len(diags)+len(more) > 0 && ok && !hasOtherClusters(source) && len(source) < 200 {
			_, _ = fmt.Fprintf(w, "0 %t\t%x\t%x\n", i%3 == 0, source, text)
		}
	}
	return nil
}

// jsonSpecValue gives the value of an attribute, as in [randomSpecSource].
func jsonSpecValue(rnd *rand.Rand) string {
	return pick(rnd, []string{
		"1", "2", `"t"`, `"5"`, "true", "null", `"${n}"`, `"${s}"`, `"${nul}"`, `"${u}"`, `"${un}"`, `"a${us}"`, `"${l}"`, `"${o}"`, `"${secret}"`, `"x${secret}"`, `"${missing}"`, `[1, "${s}"]`, `{"a": 1}`, `{"a": "${s}", "b": "${un}"}`, `[{"a": 1}, {"a": "${s}"}]`, `{"a": "${secret}"}`, `"${1 + s}"`, "[]", `{"${s}": 1}`,
	})
}

// randomJSONSpecSource gives a source that often fits the specification.
func randomJSONSpecSource(rnd *rand.Rand, spec hcldec.Spec) string {
	schema := hcldec.ImpliedSchema(spec)
	slices.SortFunc(schema.Attributes, func(a, b hcl.AttributeSchema) int { return cmp.Compare(a.Name, b.Name) })
	slices.SortStableFunc(schema.Blocks, func(a, b hcl.BlockHeaderSchema) int { return cmp.Compare(a.Type, b.Type) })
	parts := []string{}
	add := func(name, value string) { parts = append(parts, "\""+name+"\": "+value) }
	seen := map[string]bool{}
	for _, a := range schema.Attributes {
		if !seen[a.Name] && rnd.Intn(4) != 0 {
			seen[a.Name] = true
			add(a.Name, jsonSpecValue(rnd))
		}
	}
	types := hcldec.ChildBlockTypes(spec)
	for _, block := range schema.Blocks {
		for range []int{0, 1, 1, 2}[rnd.Intn(4)] {
			value := randomJSONSpecSource(rnd, types[block.Type])
			switch rnd.Intn(6) {
			case 0, 1:
				value = "[" + value + ", " + randomJSONSpecSource(rnd, types[block.Type]) + "]"
			case 2:
				value = pick(rnd, []string{"[]", "null", "1", "[1]", value})
			}
			for range block.LabelNames {
				label := pick(rnd, []string{"p", "q", "r"})
				value = "{\"" + label + "\": " + value + "}"
				if rnd.Intn(6) == 0 {
					value = "[" + value + ", {\"" + label + "\": {}}]"
				}
			}
			add(block.Type, value)
		}
	}
	if rnd.Intn(8) == 0 {
		add(pick(rnd, []string{"e", "f", "//", "a"}), "1")
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// hclJSONSpecs writes the results of specifications with JSON bodies.
func hclJSONSpecs(w *bufio.Writer) error {
	rnd := rand.New(rand.NewSource(jsonSeeds[0]))
	for range 2 * jsonRows {
		program := randomSpec(rnd, 1+rnd.Intn(4), false)
		spec := specOf(program)
		if len(program) > 200 || allUsesNameTwice(spec) || hasDynamicMap(spec) || showsKeyedLabel(spec) {
			continue
		}
		source := randomJSONSpecSource(rnd, spec)
		if len(source) > 300 || !json.Valid([]byte(source)) {
			continue
		}
		run := func() string {
			return attempt(func() string {
				file, _ := hcljson.Parse([]byte(source), "f")
				return specBodyText(program, file.Body)
			})
		}
		text := run()
		same := text != failed
		for range 8 {
			same = same && run() == text
		}
		if same {
			_, _ = fmt.Fprintf(w, "spec\t%s\t%s\t%s\n", program, source, jsonPlaces(text))
		}
	}
	return nil
}

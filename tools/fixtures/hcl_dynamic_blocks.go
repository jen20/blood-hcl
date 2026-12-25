package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/dynblock"
	"github.com/hashicorp/hcl/v2/ext/transform"
	"github.com/hashicorp/hcl/v2/hcldec"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	hcljson "github.com/hashicorp/hcl/v2/json"
	"github.com/zclconf/go-cty/cty"
)

// dynamicVariables are the variables for the sources with dynamic blocks.
var dynamicVariables = map[string]string{
	"n": "n:7", "s": "s:text", "nul": "dynamic null", "nulls": "string list null", "u": "dynamic unknown", "ul": "string list unknown", "um": "number map unknown", "us": "string unknown",
	"l": "s:a s:b [2]", "m": "n:1 n:2 {p,q}", "e": "string emptylist", "set": "s:x s:y #2", "o": "s:x n:1 true (1) <a,b,c>", "one": "s:only [1]", "deep": "n:1 n:2 [2] n:3 [1] [2]",
	"secret": "s:hide s:me [2] mark/m", "inner": "s:open s:hidden mark/m [2]", "su": "string list unknown mark/m", "so": "n:1 n:2 <a,b> mark/k mark/m", "sn": "string list null mark/m", "word": "s:w mark/m",
}

func dynamicContext() *hcl.EvalContext {
	ctx := &hcl.EvalContext{Variables: map[string]cty.Value{}}
	for name, program := range dynamicVariables {
		ctx.Variables[name] = valueOf(program)
	}
	return ctx
}

// dynamicSpec is the specification for all sources. dynamicSpec in blood-hcl is
// the same.
func dynamicSpec(depth int) hcldec.Spec {
	leaf := hcldec.ObjectSpec{
		"n": &hcldec.AttrSpec{Name: "n", Type: cty.Number},
		"s": &hcldec.AttrSpec{Name: "s", Type: cty.String},
	}
	all := hcldec.ObjectSpec{
		"x": &hcldec.AttrSpec{Name: "x", Type: cty.DynamicPseudoType},
		"n": &hcldec.AttrSpec{Name: "n", Type: cty.Number},
		"l": &hcldec.BlockListSpec{TypeName: "l", Nested: leaf},
		"m": &hcldec.BlockMapSpec{TypeName: "m", LabelNames: []string{"k"}, Nested: leaf},
		"w": &hcldec.BlockSetSpec{TypeName: "w", Nested: hcldec.ObjectSpec{"n": leaf["n"], "l": &hcldec.BlockListSpec{TypeName: "l", Nested: leaf}}},
	}
	all["v"] = &hcldec.BlockAttrsSpec{TypeName: "v", ElementType: cty.String}
	if depth > 0 {
		next := dynamicSpec(depth - 1)
		all["t"] = &hcldec.BlockTupleSpec{TypeName: "t", Nested: next}
		all["o"] = &hcldec.BlockObjectSpec{TypeName: "o", LabelNames: []string{"k", "l"}, Nested: next}
		all["b"] = &hcldec.BlockSpec{TypeName: "b", Nested: next}
	}
	return all
}

// labelCounts are the numbers of labels of the types of blocks in dynamicSpec.
var labelCounts = map[string]int{"l": 0, "m": 1, "w": 0, "t": 0, "o": 2, "b": 0, "v": 0}

// dynamicCases are sources for special cases. A "|" is the end of a line, and
// "||" is the end of a file.
var dynamicCases = []string{
	"",
	"dynamic \"t\" {| for_each = l| content {|  x = t.value| }|}|",
	"dynamic \"t\" {| for_each = l| iterator = it| content {|  x = [it.key, it.value]| }|}|",
	"dynamic \"t\" {| for_each = l| iterator = a.b| content {| }|}|",
	"dynamic \"t\" {| for_each = l| iterator = \"a\"| content {| }|}|",
	"dynamic \"t\" {| for_each = l| iterator = 1 + 1| content {| }|}|",
	"dynamic \"t\" {| content {| }|}|",
	"dynamic \"t\" {| for_each = l|}|",
	"dynamic \"t\" {| for_each = e|}|",
	"dynamic \"t\" {| for_each = l| content {| }| content {| }|}|",
	"dynamic \"t\" {| for_each = l| labels = [\"a\"]| content {| }|}|",
	"dynamic \"t\" {| for_each = l| other = 1| content {| }|}|",
	"dynamic \"t\" {| for_each = l| content \"a\" {| }|}|",
	"dynamic {| for_each = l| content {| }|}|",
	"dynamic \"t\" \"t\" {| for_each = l| content {| }|}|",
	"dynamic \"zz\" {| for_each = l| content {| }|}|",
	"dynamic \"tt\" {| for_each = missing| content {| }|}|",
	"dynamic t {| for_each = l| content {| }|}|",
	"dynamic = 1|",
	"dynamic \"m\" {| for_each = l| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = []| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [\"a\", \"b\"]| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = l| content {| }|}|",
	"b {| x = n| dynamic \"m\" {|  for_each = um|  labels = [l]|  content {|  }| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [m.value]| content {|  n = m.key| }|}|",
	"dynamic \"m\" {| for_each = m| labels = [m.key]| content {|  n = m.value| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [null]| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [us]| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [u]| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [word]| content {| }|}|",
	"dynamic \"m\" {| for_each = inner| labels = [m.value]| content {| }|}|",
	"dynamic \"m\" {| for_each = secret| labels = [m.value]| content {|  s = m.value| }|}|",
	"dynamic \"m\" {| for_each = ul| labels = [m.value]| content {| }|}|",
	"dynamic \"m\" {| for_each = ul| labels = [\"a\"]| content {|  n = \"no number\"| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [l]| content {| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [m.key]| content {|  n = m.key| }|}|",
	"dynamic \"m\" {| for_each = l| labels = [missing]| content {| }|}|",
	"dynamic \"o\" {| for_each = l| labels = [missing, nope]| content {| }|}|",
	"dynamic \"o\" {| for_each = o| labels = [o.key, \"${o.key}-${s}\"]| content {|  x = o.value| }|}|",
	"dynamic \"t\" {| for_each = nul| content {| }|}|",
	"dynamic \"t\" {| for_each = nulls| content {| }|}|",
	"dynamic \"t\" {| for_each = sn| content {| }|}|",
	"dynamic \"t\" {| for_each = 1| content {| }|}|",
	"dynamic \"t\" {| for_each = word| content {| }|}|",
	"dynamic \"t\" {| for_each = us| content {| }|}|",
	"dynamic \"t\" {| for_each = u| content {|  x = t.value|  n = 1|  b {|   x = 2|  }| }|}|",
	"dynamic \"t\" {| for_each = su| content {|  x = 1|  b {|   x = 2|  }| }|}|",
	"dynamic \"t\" {| for_each = su| content {|  dynamic \"t\" {|   for_each = u|   content {|    x = 2|   }|  }| }|}|",
	"dynamic \"t\" {| for_each = u| content {|  dynamic \"t\" {|   for_each = su|   content {|    x = 2|    b {|    }|   }|  }| }|}|",
	"dynamic \"t\" {| for_each = secret| content {|  x = t.value|  b {|   x = t.value|   n = 1|  }| }|}|",
	"dynamic \"t\" {| for_each = so| content {|  x = t.value|  dynamic \"b\" {|   for_each = [1]|   content {|    x = t.key|   }|  }| }|}|",
	"dynamic \"l\" {| for_each = secret| content {|  s = l.value| }|}|",
	"dynamic \"w\" {| for_each = secret| content {|  dynamic \"l\" {|   for_each = [w.value]|   content {|    s = l.value|   }|  }| }|}|",
	"dynamic \"b\" {| for_each = one| content {|  x = b.value| }|}|",
	"dynamic \"b\" {| for_each = l| content {|  x = b.value| }|}|",
	"dynamic \"t\" {| for_each = deep| content {|  dynamic \"t\" {|   for_each = t.value|   content {|    x = t.value|   }|  }| }|}|",
	"dynamic \"t\" {| for_each = deep| iterator = outer| content {|  dynamic \"t\" {|   for_each = outer.value|   content {|    x = [outer.key, t.value]|   }|  }| }|}|",
	"dynamic \"t\" {| for_each = l| iterator = l| content {|  x = [l.value, l]| }|}|",
	"dynamic \"t\" {| for_each = [t.value]| content {| }|}|",
	"dynamic \"t\" {| for_each = l| content {|  x = [for t in m : t]| }|}|",
	"dynamic \"t\" {| for_each = l| content {|  x = [for v in m : [v, t.value]]| }|}|",
	"dynamic \"t\" {| for_each = l| content {|  x = t.valeu| }|}|",
	"dynamic \"t\" {| for_each = l| content {|  x = tt.value| }|}|",
	"dynamic \"t\" {| for_each = l| content {|  more = 1|  zz {|  }| }|}|",
	"t {| x = 1|}|dynamic \"t\" {| for_each = l| content {|  x = t.value| }|}|t {| x = 2|}|",
	"dynamic \"t\" {| for_each = l| content {|  bad = 1|  x = 1| }|}|",
	"t {| bad = 1| x = missing|}|t {| x = missing|}|",
	"bad = 1|t {| x = missing|}|",
	"x = 1||dynamic \"t\" {| for_each = l| content {|  x = t.value| }|}|",
	"dynamic \"t\" {| for_each = l| content {|  x = t.value| }|}|x = 1||t {| x = 5|}|dynamic \"m\" {| for_each = one| labels = [m.value]| content {| }|}|x = 2|",
}

// randomDynamicBody gives a body that often fits the specification. The body is in
// a block of the type around.
func randomDynamicBody(rnd *rand.Rand, scope []string, depth int, around string) string {
	collections := []string{"l", "m", "set", "o", "one", "deep", "l", "m", "e", "ul", "u", "um", "secret", "inner", "su", "so", pick(rnd, []string{"nul", "nulls", "sn", "n", "missing"}), "[1, 2]", "[s]", "{ k = [1, 2] }", "[u, 1]", "[for v in l : v]", "[word]"}
	values := []string{"1", "\"t\"", "n", "s", pick(rnd, []string{"word", "u", "missing", "null"}), "l", "\"x-${s}\"", "secret"}
	for _, name := range scope {
		values = append(values, name+".key", name+".value", name+".value", "\"${"+name+".key}\"", "[for v in l : ["+name+".value, v]]", name)
		collections = append(collections, name+".value", name+".value", "["+name+".key, "+name+".value]", "[for v in l : "+name+".key]")
	}
	var b strings.Builder
	chances, kinds := map[string]int{"x": 2, "n": 4, "s": 60, "bad": 40}, []string{"l", "m", "w", "t", "o", "b", "t", "o", "m", "v"}
	switch around {
	case "l", "m":
		chances, kinds = map[string]int{"x": 60, "n": 4, "s": 2, "bad": 60}, []string{"zz"}
	case "v":
		chances, kinds = map[string]int{"x": 2, "n": 4, "s": 2, "bad": 60}, []string{"zz"}
	case "w":
		chances, kinds = map[string]int{"x": 60, "n": 2, "s": 60, "bad": 60}, []string{"l"}
	}
	for _, name := range []string{"x", "n", "s", "bad"} {
		if rnd.Intn(chances[name]) != 0 {
			continue
		}
		value := pick(rnd, values)
		if name == "n" && rnd.Intn(4) > 0 {
			value = pick(rnd, []string{"1", "2", "n", "n + 1"})
		}
		fmt.Fprintf(&b, "%s = %s|", name, value)
	}
	for range rnd.Intn(4) {
		if depth == 0 || (around == "l" || around == "m" || around == "v") && rnd.Intn(30) > 0 {
			break
		}
		kind := pick(rnd, kinds)
		if rnd.Intn(40) == 0 {
			kind = "zz"
		}
		if rnd.Intn(4) == 0 {
			b.WriteString(kind)
			for range labelCounts[kind] {
				b.WriteString(pick(rnd, []string{" \"p\"", " \"q\"", " r"}))
			}
			b.WriteString(" {|" + randomDynamicBody(rnd, scope, depth-1, kind) + "}|")
			continue
		}
		fmt.Fprintf(&b, "dynamic \"%s\" {|", kind)
		if rnd.Intn(30) > 0 {
			fmt.Fprintf(&b, "for_each = %s|", pick(rnd, collections))
		}
		iterator := kind
		if rnd.Intn(3) == 0 {
			iterator = pick(rnd, []string{"it", "each", "l", "s"})
			fmt.Fprintf(&b, "iterator = %s|", iterator)
		}
		inner := append(slices.Clone(scope), iterator, iterator)
		if n := labelCounts[kind]; n > 0 || rnd.Intn(30) == 0 {
			list := []string{}
			if rnd.Intn(25) == 0 {
				n = rnd.Intn(4)
			}
			for range n {
				list = append(list, pick(rnd, append([]string{"\"a\"", "s", iterator + ".key", iterator + ".key", iterator + ".key", iterator + ".value", "\"${" + iterator + ".key}-k\""}, values...)))
			}
			fmt.Fprintf(&b, "labels = [%s]|", strings.Join(list, ", "))
		}
		contents := 1
		if rnd.Intn(25) == 0 {
			contents = rnd.Intn(3)
		}
		for range contents {
			b.WriteString("content {|" + randomDynamicBody(rnd, inner, depth-1, kind) + "}|")
		}
		b.WriteString("}|")
	}
	return b.String()
}

// jsonForm gives a body of the native syntax in the JSON syntax. An expression
// becomes a template, but the text of some of them is JSON.
func jsonForm(rnd *rand.Rand, body *hclsyntax.Body, source string) string {
	text := func(e hclsyntax.Expression) string { return source[e.Range().Start.Byte:e.Range().End.Byte] }
	quote := func(s string) string {
		var b strings.Builder
		encoder := json.NewEncoder(&b)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(s); err != nil {
			panic(err)
		}
		return strings.TrimSpace(b.String())
	}
	value := func(e hclsyntax.Expression) string {
		if literal := text(e); literal == "1" || literal == "null" || literal == "[1, 2]" {
			return literal
		}
		return quote("${" + text(e) + "}")
	}
	members := []string{}
	for _, a := range sortedAttributes(body) {
		member := value(a.Expr)
		switch list, ok := a.Expr.(*hclsyntax.TupleConsExpr); {
		case a.Name == "iterator":
			member = quote(text(a.Expr))
		case a.Name == "labels" && ok:
			items := []string{}
			for _, e := range list.Exprs {
				items = append(items, value(e))
			}
			member = "[" + strings.Join(items, ", ") + "]"
		}
		members = append(members, quote(a.Name)+": "+member)
	}
	// Blocks of one type next to each other become an array.
	for i := 0; i < len(body.Blocks); {
		to := i + 1
		for to < len(body.Blocks) && body.Blocks[to].Type == body.Blocks[i].Type {
			to++
		}
		items := []string{}
		for _, block := range body.Blocks[i:to] {
			item := jsonForm(rnd, block.Body, source)
			for _, label := range slices.Backward(block.Labels) {
				item = "{" + quote(label) + ": " + item + "}"
			}
			items = append(items, item)
		}
		member := items[0]
		if len(items) > 1 || rnd.Intn(3) == 0 {
			member = "[" + strings.Join(items, ", ") + "]"
		}
		members = append(members, quote(body.Blocks[i].Type)+": "+member)
		i = to
	}
	return "{" + strings.Join(members, ", ") + "}"
}

// refuseSets is a check of the collections.
func refuseSets(v cty.Value, _ hcl.Expression, _ *hcl.EvalContext) hcl.Diagnostics {
	switch {
	case v.IsMarked():
		return hcl.Diagnostics{{Severity: hcl.DiagWarning, Summary: "Marked"}}
	case v.Type().IsSetType():
		return hcl.Diagnostics{{Severity: hcl.DiagError, Summary: "No sets"}}
	default:
		return nil
	}
}

// refuseBad gives an error for a body with the attribute "bad". It adds a
// warning to the others that have the attribute "s".
var refuseBad = transform.TransformerFunc(func(body hcl.Body) hcl.Body {
	content, _, _ := body.PartialContent(&hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "bad"}, {Name: "s"}}})
	if a, ok := content.Attributes["bad"]; ok {
		return transform.NewErrorBody(hcl.Diagnostics{{Severity: hcl.DiagError, Summary: "Bad", Subject: &a.NameRange}})
	}
	if a, ok := content.Attributes["s"]; ok {
		return transform.BodyWithDiagnostics(body, hcl.Diagnostics{{Severity: hcl.DiagWarning, Summary: "Has s", Subject: &a.NameRange}})
	}
	return body
})

// walkSchemas are for the two reads of each body. All blocks of the first one are
// also in the source of a caller, so the second read has those that are left.
var walkSchemas = [2]string{"x / t m:k", "n s / l w b o:k,l"}

// bodyWalk describes what two reads of a body give, and the bodies in it.
func bodyWalk(b *strings.Builder, body hcl.Body, ctx *hcl.EvalContext) {
	b.WriteString("{")
	first, rest, diags := body.PartialContent(testSchema(walkSchemas[0]))
	contentWalk(b, first, diags, ctx)
	b.WriteString("+")
	second, more := rest.Content(testSchema(walkSchemas[1]))
	// In Go, the second read repeats the errors of the first one.
	more = slices.DeleteFunc(more, func(d *hcl.Diagnostic) bool {
		text := diagnostics(hcl.Diagnostics{d})
		return slices.ContainsFunc(diags, func(other *hcl.Diagnostic) bool { return diagnostics(hcl.Diagnostics{other}) == text })
	})
	contentWalk(b, second, more, ctx)
	b.WriteString("}")
}

func contentWalk(b *strings.Builder, content *hcl.BodyContent, diags hcl.Diagnostics, ctx *hcl.EvalContext) {
	b.WriteString(sortedDiagnostics(diags))
	for _, name := range slices.Sorted(maps.Keys(content.Attributes)) {
		a := content.Attributes[name]
		v, problems := a.Expr.Value(ctx)
		fmt.Fprintf(b, " %s@%s=%s@%s", name, span(a.Expr.Range()), programFor(v), sortedDiagnostics(problems))
	}
	for _, block := range content.Blocks {
		fmt.Fprintf(b, " %s@%s@%s%s", block.Type, span(block.DefRange), span(block.TypeRange), labels(block.Labels, block.LabelRanges))
		bodyWalk(b, block.Body, ctx)
	}
}

func dynamicText(source string) string {
	files := []hcl.Body{}
	for text := range strings.SplitSeq(source, "||") {
		if strings.HasPrefix(text, "{") {
			file, diags := hcljson.Parse([]byte(text), "f")
			if diags.HasErrors() {
				return failed
			}
			files = append(files, file.Body)
			continue
		}
		// The end of the last line is part of the separator.
		if !strings.HasSuffix(text, "|") {
			text += "|"
		}
		file, diags := hclsyntax.ParseConfig([]byte(strings.ReplaceAll(text, "|", "\n")), "f", hcl.InitialPos)
		if diags.HasErrors() {
			return failed
		}
		files = append(files, file.Body)
	}
	spec, ctx := dynamicSpec(3), dynamicContext()
	raw := files[0]
	if len(files) > 1 {
		raw = hcl.MergeBodies(files)
	}
	decoded := func(body hcl.Body) string {
		v, diags := hcldec.Decode(body, spec, ctx)
		return plainProgram(v) + "\t" + sortedDiagnostics(diags)
	}
	body := dynblock.Expand(raw, ctx)
	base := decoded(body)
	cells := []string{base}
	// Most of these cells are the same as the first one.
	other := func(text string) {
		if text == base {
			text = "="
		}
		cells = append(cells, strings.ReplaceAll(text, "\t", "~"))
	}
	v, _, diags := hcldec.PartialDecode(body, spec, ctx)
	other(plainProgram(v) + "\t" + sortedDiagnostics(diags))
	other(decoded(dynblock.Expand(raw, ctx, dynblock.OptCheckForEach(refuseSets))))
	other(decoded(transform.Deep(raw, refuseBad)))
	// In Go, a transformed body does not tell that it is unknown or has marks.
	hides := false
	record := func(v cty.Value, _ hcl.Expression, _ *hcl.EvalContext) hcl.Diagnostics {
		hides = hides || !v.IsKnown() || v.IsMarked()
		return nil
	}
	decoded(dynblock.Expand(raw, ctx, dynblock.OptCheckForEach(record)))
	if hides {
		cells = append(cells, "?")
	} else {
		other(decoded(transform.Deep(body, refuseBad)))
	}
	expanded := []hcl.Body{}
	for _, file := range files {
		expanded = append(expanded, dynblock.Expand(file, ctx))
	}
	other(decoded(hcl.MergeBodies(expanded)))
	for _, all := range [][]hcl.Traversal{dynblock.VariablesHCLDec(raw, spec), dynblock.ExpandVariablesHCLDec(raw, spec)} {
		list := []string{}
		for _, t := range all {
			list = append(list, traversalText(t))
		}
		slices.Sort(list)
		// Go leaves out the variables of a block that has only attributes.
		if strings.Contains(source, "v {") || strings.Contains(source, `"v"`) {
			cells = append(cells, "?")
			continue
		}
		cells = append(cells, joined(list))
	}
	var walk strings.Builder
	// The order of the blocks of several files is that of Go only if each file is
	// expanded alone.
	bodyWalk(&walk, hcl.MergeBodies(expanded), ctx)
	cells = append(cells, walk.String())
	// Without a context, the strings of JSON are text.
	if len(files) == 1 && strings.HasPrefix(source, "{") {
		v, diags := hcldec.Decode(dynblock.Expand(raw, nil), spec, nil)
		other(plainProgram(v) + "\t" + sortedDiagnostics(diags))
	}
	return strings.Join(cells, "\t")
}

// hclDynamicBlocks writes the results of the operations on bodies with dynamic
// blocks. The cells after the source are the value and the diagnostics of a
// decode, five other decodes ("=" for the same result), the variables for all
// and for the expansion only, and the two reads of each body.
func hclDynamicBlocks(w *bufio.Writer) error {
	for _, name := range slices.Sorted(maps.Keys(dynamicVariables)) {
		_, _ = fmt.Fprintf(w, "variable\t%s\t%s\n", name, dynamicVariables[name])
	}
	emit := func(source string) bool {
		run := func() string { return attempt(func() string { return dynamicText(source) }) }
		text := run()
		for range 8 {
			if text == failed || run() != text {
				return false
			}
		}
		if len(text) > 3500 {
			return false
		}
		_, _ = fmt.Fprintf(w, "body\t%s\t%s\n", source, text)
		return true
	}
	fixed := rand.New(rand.NewSource(1))
	for _, source := range dynamicCases {
		if !emit(source) {
			_, _ = fmt.Fprintf(w, "skipped\t%s\n", source)
		}
		if form, ok := inJSON(fixed, source); ok {
			emit(form)
		}
	}
	for _, seed := range dynamicSeeds {
		rnd := rand.New(rand.NewSource(seed))
		for range dynamicRows {
			source := randomDynamicBody(rnd, nil, 1+rnd.Intn(3), "")
			if rnd.Intn(8) == 0 {
				source += "|" + randomDynamicBody(rnd, nil, 1, "")
			}
			if len(source) > 0 && len(source) < 700 && !strings.HasSuffix(source, "||") && !strings.HasPrefix(source, "|") {
				emit(source)
				if form, ok := inJSON(rnd, source); ok {
					emit(form)
				}
			}
		}
	}
	return nil
}

// inJSON gives a source with one file, or all but the first one, in the JSON
// syntax.
func inJSON(rnd *rand.Rand, source string) (string, bool) {
	files := strings.Split(source, "||")
	for i, text := range files {
		if i == 0 && len(files) > 1 {
			continue
		}
		native := strings.ReplaceAll(text, "|", "\n") + "\n"
		file, diags := hclsyntax.ParseConfig([]byte(native), "f", hcl.InitialPos)
		if diags.HasErrors() {
			return "", false
		}
		files[i] = jsonForm(rnd, file.Body.(*hclsyntax.Body), native)
	}
	return strings.Join(files, "||"), true
}

var (
	dynamicSeeds = []int64{29, 30, 31, 32}
	dynamicRows  = 160
)

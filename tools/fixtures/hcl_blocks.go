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
)

// blockSources are sources with blocks. Some of them have errors.
var blockSources = []string{
	"b {}", "b {\n}\n", "b {\n}\r\n", "b{}\n", "b \"x\" {\n}\n", "b x \"y\" z {\n a = 1\n}\nc = 2\n", "b \"x\"\"y\" {}\n",
	"b {\n c {\n  d \"e\" {\n   f = 1\n  }\n }\n g = 2\n}\n", "b { a = 1 }\n", "b { a = 1 }", "b \"l\" { a = (1) } # c\nc = 1\n",
	"b { a = 1, c = 2 }\nd = 3\n", "b { a = 1\n}\nd = 3\n", "b { a = 1\n c = 2\n}\nd = 3\n", "b { a = 1", "b { a = 1 c = 2 }\nd = 1\n",
	"b { c {} }\nd = 1\n", "b { c \"x\" {} }\nd = 1\n", "b { a }\nd = 1\n", "b { a\n}\nd = 1\n", "b { 1 }\nd = 1\n", "b { = 1 }\nd = 1\n",
	"b { a = }\nc = 1\n", "b { a = \n}\nc = 1\n", "b { a = 1.2.3 }\n", "b { a = 1.2.3, }\n", "b { a = 1.2.3\n}\n", "b { a = (1 }\nc = 1\n",
	"b { /* c */ }\n", "b { # c\n}\n", "b { # c\n a = 1 # d\n # e\n}\n", "b {\n\n\n}\n", "b {", "b {\n", "b {\n a = 1", "b {\n c {\n", "b {\n c {\n }\n",
	"b {\n a = 1 }\nc = 1\n", "b {\n} c = 1\nd = 1\n", "b {} b {}\nd = 1\n", "b {\n a = 1\n a = 2\n}\na = 3\n", "a = 1\na {}\na = 2\na {}\n",
	"b\n{\n}\nd = 1\n", "b \"x\"\n{\n}\nd = 1\n", "b = {\n", "b x = 1\nd = 1\n", "b \"x\" = 1\nd = 1\n", "b x", "b \"x\"", "b \"x\" 1 {\n a = 1\n}\nd = 1\n",
	"b ( {\n}\nd = 1\n", "b x, y {\n}\nd = 1\n", "b x.y {\n}\nd = 1\n", "b {\n x y\n z = 1\n}\n", "b {\n = 1\n}\nc = 1\n", "b {\n = 1\n c {\n }\n d = 1\n}\ne = 1\n",
	"b {\n \"a\" = 1\n}\nc = 1\n", "b {\n a = )\n c = 1\n}\nd = 1\n", "b {\n )\n c {\n", "b {\n a = 1, \n c = 1\n}\n", "}\nb {}\n", "b {}}\nc = 1\n",
	"\"b\" {\n}\nc = 1\n", "b \"x {\n}\nd = 1\n", "b \"x", "b \"x\ny\" {\n a = 1\n}\nd = 1\n", "b \"x\r\ny\" \"z\" {\n}\nd = 1\n",
	"b \"${x}\" {\n}\nd = 1\n", "b \"a${\"n\"}c${y}\" \"%{if}\" {\n}\nd = 1\n", "b \"${x\" {\n}\nd = 1\n", "b \"$${x} %%{y} $ % $$ %% $$$ $x %%\" {\n}\n",
	`b "\n\r\t\"\\" {}`, `b "\u00e9\U0001F600\u0041" {}`, `b "e\u0301" {}`, `b "\q" "a\ b" "\é" "\😀x" {}`, `b "\u12" "\u" "\u12g4" {}`, `b "\U0001F60" "\U" {}`,
	`b "\uD800" "\UFFFFFFFF" "\U00110000" "\u0000" {}`, `b "é\qé\q" "é\u1é" {}`, `b "\$" "\$${x}" "\%" "$\q$\q" {}`, `b "a` + "\t" + `b\` + "\n" + `" {}`,
	"b \"\xff\" {\n}\nd = 1\n", "b \"a\\\xc4 \" {\n}\nd = 1\n", "b \"\xc4 \" {\n}\n", "é \"é\" é {\n é = 1\n}\n", "\ufeffb {\n}\n", "b <<A {\n}\nA\nc = 1\n",
	"b \"\" {}\n", "b {\n a = (\n1\n)\n}\n", "b true null {\n true = false\n}\n", "b {\r\n a = 1\r\n c {\r\n }\r\n}\r\n", "b { a = 1 } c\nd = 1", "b {};\nc = 1\n", "b x {} // c\n",
}

// blockPieces build random sources.
var blockPieces = []string{
	"b", "c", "x y", "b {\n", "b {\n", "c \"x\" {\n", "b x \"y\" {\n", "}\n", "}\n", "}\n", "}", "b {}\n", "b { a = 1 }\n", "b { a = 1", "{", "{\n", "\"x\"", "\"", "\"\\q\"",
	"\"${", "\"a\\u00e9b\"", "a = 1\n", "a = 2\n", "d = (1)\n", "e = 1", " = ", "1", "(", ")", ",", "\n", "\n", "\r\n", " ", " ", "# c\n", "/* c */", "1.2.3", "true", "é", "\"$${y}\"",
}

func randomSource(rnd *rand.Rand, size int) string {
	var b strings.Builder
	for range 2 + rnd.Intn(size) {
		b.WriteString(blockPieces[rnd.Intn(len(blockPieces))])
	}
	return b.String()
}

// syntaxTree describes the bodies of a tree, each one before the bodies in it
// and after the bodies that have less nesting. The result is false if the tree
// has an expression that blood-hcl cannot read yet.
func syntaxTree(root *hclsyntax.Body) (string, bool) {
	var rows []string
	bodies := []*hclsyntax.Body{root}
	for i := 0; i < len(bodies); i++ {
		body := bodies[i]
		rows = append(rows, "body "+span(body.SrcRange)+" "+span(body.EndRange))
		for _, a := range sortedAttributes(body) {
			value, ok := constant(a.Expr)
			if !ok {
				return "", false
			}
			rows = append(rows, strings.Join([]string{"attribute", a.Name, span(a.SrcRange), span(a.NameRange), span(a.EqualsRange), value}, " "))
		}
		for _, b := range body.Blocks {
			row := strings.Join([]string{"block", b.Type, span(b.Range()), span(b.DefRange()), span(b.TypeRange), span(b.OpenBraceRange), span(b.CloseBraceRange)}, " ")
			rows = append(rows, row+labels(b.Labels, b.LabelRanges))
			bodies = append(bodies, b.Body)
		}
	}
	return joined(rows), true
}

func sortedAttributes(body *hclsyntax.Body) []*hclsyntax.Attribute {
	return slices.SortedFunc(maps.Values(body.Attributes), func(a, b *hclsyntax.Attribute) int {
		return cmp.Compare(a.SrcRange.Start.Byte, b.SrcRange.Start.Byte)
	})
}

func labels(texts []string, ranges []hcl.Range) string {
	var b strings.Builder
	for i, text := range texts {
		// A string of blood-hcl always holds valid UTF-8.
		fmt.Fprintf(&b, " \"%x\" %s", strings.ToValidUTF8(text, "\ufffd"), span(ranges[i]))
	}
	return b.String()
}

// hclBlocks writes sources with blocks, and what Go parses from them.
func hclBlocks(w *bufio.Writer) error {
	sources := slices.Clone(blockSources)
	rnd := rand.New(rand.NewSource(14))
	for range 6000 {
		sources = append(sources, randomSource(rnd, 14))
	}
	for i, source := range sources {
		start := startPos(i)
		file, diags := hclsyntax.ParseConfig([]byte(source), "f", start)
		body := file.Body.(*hclsyntax.Body)
		tree, ok := syntaxTree(body)
		if !ok || len(body.Blocks) == 0 || !supported([]byte(source)) {
			continue
		}
		_, _ = fmt.Fprintf(w, "%s\t%x\t%s\t%s\n", position(start.Line, start.Column, start.Byte), source, diagnostics(diags), tree)
		if i%5 == 0 {
			blockPositions(w, start, source, body)
		}
	}
	return nil
}

// blockPositions writes the blocks, the attribute and the expression at each
// byte of a source.
func blockPositions(w *bufio.Writer, start hcl.Pos, source string, body *hclsyntax.Body) {
	var rows []string
	for at := start.Byte; at <= start.Byte+len(source); at++ {
		pos := hcl.Pos{Byte: at}
		row := ""
		for _, b := range body.BlocksAtPos(pos) {
			row += position(b.TypeRange.Start.Line, b.TypeRange.Start.Column, b.TypeRange.Start.Byte) + " "
		}
		if a := body.AttributeAtPos(pos); a != nil {
			row += "attribute " + span(a.Range) + " "
		}
		if e := body.OutermostExprAtPos(pos); e != nil {
			row += "expression " + span(e.Range())
		}
		rows = append(rows, row)
	}
	_, _ = fmt.Fprintf(w, "at\t%s\t%x\t%s\n", position(start.Line, start.Column, start.Byte), source, joined(rows))
}

// testSchema gives a schema from text such as "a b! / b c:name,kind": the
// attributes with "!" for a required one, and the types of blocks with the
// names of their labels.
func testSchema(text string) *hcl.BodySchema {
	schema := &hcl.BodySchema{}
	attributes, blocks, _ := strings.Cut(text, "/")
	for name := range strings.FieldsSeq(attributes) {
		short, required := strings.CutSuffix(name, "!")
		schema.Attributes = append(schema.Attributes, hcl.AttributeSchema{Name: short, Required: required})
	}
	for block := range strings.FieldsSeq(blocks) {
		header := hcl.BlockHeaderSchema{}
		name, list, some := strings.Cut(block, ":")
		header.Type = name
		if some {
			header.LabelNames = strings.Split(list, ",")
		}
		schema.Blocks = append(schema.Blocks, header)
	}
	return schema
}

// inOrder sorts each group of diagnostics that Go makes in the random order of
// a map.
func inOrder(diags hcl.Diagnostics) hcl.Diagnostics {
	for from := 0; from < len(diags); {
		to := from + 1
		for to < len(diags) && diags[to].Summary == diags[from].Summary {
			to++
		}
		if diags[from].Summary == "Unsupported argument" || diags[from].Summary == "Duplicate argument" {
			slices.SortFunc(diags[from:to], func(a, b *hcl.Diagnostic) int {
				return cmp.Compare(a.Subject.Start.Byte, b.Subject.Start.Byte)
			})
		}
		from = to
	}
	return diags
}

func contentAttributes(attributes hcl.Attributes) string {
	list := []string{}
	for _, a := range slices.SortedFunc(maps.Values(attributes), func(a, b *hcl.Attribute) int {
		return cmp.Compare(a.Range.Start.Byte, b.Range.Start.Byte)
	}) {
		list = append(list, a.Name+" "+span(a.Range))
	}
	return joined(list)
}

func contentText(content *hcl.BodyContent) string {
	list := []string{contentAttributes(content.Attributes)}
	for _, b := range content.Blocks {
		list = append(list, b.Type+" "+span(b.DefRange)+" "+span(b.TypeRange)+" "+span(b.Body.MissingItemRange())+labels(b.Labels, b.LabelRanges))
	}
	return strings.Join(list, "|")
}

// hclSchemas writes the results of the operations on bodies with schemas. Each
// row has one source, or several sources for a merged body.
func hclSchemas(w *bufio.Writer) error {
	schemas := []string{
		"/", "a / b", "a! b! / b c", "a d / b:name", "a / b:name,kind c:name", "x! a! a! / b b:name", "b c / a d", "bb aaa / bbb cc:x", "a b c d e x / x b:p,q,r c:l",
		"a! / b", "d e! /", "/ b:n c:n x:n", "é a / é:n true:m,n",
	}
	sources := []string{
		"", "a = 1\n", "a = 1\nd = 2\ne = 3\nb {\n}\nc {\n}\n", "b {\n a = 1\n}\nb \"x\" {\n}\nb \"x\" \"y\" {\n}\nb x y z {\n}\na = 1\n", "c = 1\nb = 1\na {\n}\nd {\n}\n",
		"b \"x\" {\n a = 1\n b {\n }\n}\nc \"y\" {}\na = 1\n", "é = 1\né é {}\ntrue \"a\" b {}\n", "b { a = 1 }\nb \"x\" = 1\nb \"x\" y\n", "a = 1\na = 2\nb {} c\n", "bc = 1\nccc {}\nbb {}\n",
	}
	rnd := rand.New(rand.NewSource(15))
	for range 120 {
		sources = append(sources, randomSource(rnd, 14))
	}
	emit := func(parts []string) {
		var (
			bodies []hcl.Body
			hex    []string
		)
		for i, source := range parts {
			// The positions show the order of the sources.
			file, _ := hclsyntax.ParseConfig([]byte(source), "f", hcl.Pos{Line: 1, Column: 1, Byte: 1000 * i})
			if _, ok := syntaxTree(file.Body.(*hclsyntax.Body)); !ok || !supported([]byte(source)) {
				return
			}
			bodies = append(bodies, file.Body)
			hex = append(hex, fmt.Sprintf("%x", source))
		}
		body := bodies[0]
		if len(bodies) > 1 {
			body = hcl.MergeBodies(bodies)
		}
		for range 3 {
			first, second := schemas[rnd.Intn(len(schemas))], schemas[rnd.Intn(len(schemas))]
			cells := []string{strings.Join(hex, ","), first, second, span(body.MissingItemRange())}
			content, diags := body.Content(testSchema(first))
			cells = append(cells, diagnostics(inOrder(diags)), contentText(content))
			content, rest, diags := body.PartialContent(testSchema(first))
			cells = append(cells, diagnostics(inOrder(diags)), contentText(content))
			content, diags = rest.Content(testSchema(second))
			cells = append(cells, diagnostics(inOrder(diags)), contentText(content))
			attributes, diags := rest.JustAttributes()
			cells = append(cells, diagnostics(inOrder(diags)), contentAttributes(attributes))
			_, _ = fmt.Fprintln(w, strings.Join(cells, "\t"))
		}
	}
	for _, source := range sources {
		emit([]string{source})
	}
	for i := range 200 {
		// The first sources often have the same attributes.
		from := sources
		if i%2 == 0 {
			from = sources[:10]
		}
		parts := []string{}
		for range 2 + rnd.Intn(2) {
			parts = append(parts, from[rnd.Intn(len(from))])
		}
		emit(parts)
	}
	return nil
}

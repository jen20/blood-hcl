package main

import (
	"bufio"
	"bytes"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// shownVariables are the variables of diagnostics.tsv, as the programs that
// containers.go describes. Their values have many forms as text.
var shownVariables = map[string]string{
	"n": "n:2", "l": "n:1 n:2 n:3 [3]", "t": "true", "f": "false", "s": "s:hi", "se": "x:", "e": "x:c3a9", "esc": "x:" + fmt.Sprintf("%x", "a\"b\\\n\t\r\a\x00\x7f\u00a0\u200b\U000E0001\ufffd😀$${x}"),
	"n0": "n:0", "nn": "n:-1.5", "third": "n:0.3333333333333333333333333333333333333", "up": "n:9999999999.5", "ten": "n:1e10", "big": "n:12345678901234567890", "e9": "n:1234567890", "huge": "n:1e5000", "tiny": "n:1.5e-5000", "small": "n:0.0001", "less": "n:0.00001234", "tie": "n:0.12345678905",
	"nul": "dynamic null", "nuls": "string null", "null_list": "number list null", "u": "dynamic unknown", "un": "number unknown", "ul": "number list unknown",
	"le": "number emptylist", "l1": "n:1 [1]", "ls": "s:a s:b [2]", "ll": "n:1 [1] [1]", "so": "n:1 <a> #1", "ss": "s:a s:b #2", "sz": "string emptyset", "m": "n:1 n:2 {a,b}", "m1": "true {a}", "me": "string emptymap",
	"tu": "n:1 s:x true (3)", "te": "(0)", "t1": "n:1 (1)", "o": "n:1 n:5 n:6 [2] s:v <a> s:zero <a,list,o,zero>", "oe": "<>", "o1": "n:1 <only>", "oq": "n:1 <é>",
	"mn": "n:2 mark/x", "ms": "s:secret mark/x", "mu": "number unknown mark/x", "ml": "n:1 mark/x n:2 [2]", "mo": "n:1 s:secret mark/y <a,b>", "door": "c:door:7", "doors": "c:door:7 [1]",
}

// withoutInvalidBytes replaces each byte that is not a part of valid UTF-8, because the
// text of blood-hcl is always valid.
func withoutInvalidBytes(s string) string { return string([]rune(s)) }

// diagnosticText gives the text for diagnostics. The result is false if Go
// puts a color in the middle of a character. The README lists this difference.
func diagnosticText(diags hcl.Diagnostics, files map[string]*hcl.File, width uint, color bool) (string, bool) {
	var out bytes.Buffer
	// A write to a buffer does not fail.
	_ = hcl.NewDiagnosticTextWriter(&out, files, width, color).WriteDiagnostics(diags)
	text := out.String()
	plain := strings.NewReplacer("\x1b[1;4m", "", "\x1b[0m", "")
	return withoutInvalidBytes(text), withoutInvalidBytes(plain.Replace(text)) == plain.Replace(withoutInvalidBytes(text))
}

// sameMessages replaces the messages, because those of blood-hcl can differ.
func sameMessages(diags hcl.Diagnostics) hcl.Diagnostics {
	for _, d := range diags {
		d.Summary, d.Detail = "Summary", "Some detail."
	}
	return diags
}

func pick[T any](rnd *rand.Rand, list []T) T { return list[rnd.Intn(len(list))] }

func randomPieces(rnd *rand.Rand, pieces []string, size int) string {
	var b strings.Builder
	for range rnd.Intn(size) {
		b.WriteString(pick(rnd, pieces))
	}
	return b.String()
}

// hclDiagnostics writes the text of diagnostics, and the ranges of a
// RangeScanner. The kinds of rows are "variable", "scan", "text" for any
// diagnostic, "config" for the errors in a configuration and "value" for those
// of an evaluation.
func hclDiagnostics(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	hexOf := func(s string) string { return fmt.Sprintf("%x", s) }
	rnd := rand.New(rand.NewSource(15))
	widths := []uint{0, 0, 78, 20, 7, 1}
	options := func(width uint, color bool) string { return fmt.Sprintf("%d %t", width, color) }

	for _, name := range slices.Sorted(maps.Keys(shownVariables)) {
		line("variable", name, shownVariables[name])
	}

	pieces := []string{"a", "word", "é", "e\u0301", "😀", "\n", "\n", "\r\n", "\r", "\r\r\n", " ", "\t", ",", "=", "\xff", "\xe2\x82", "{", "}", "b {\n", "}\n", "b \"x\" \"é\\n\\u200b\" {\n"}
	for range 300 {
		source := randomPieces(rnd, pieces, 16)
		scan(line, "lines", source, bufio.ScanLines)
		scan(line, "fields", source, scanFields)
	}

	hclTexts(line, rnd, pieces)

	sources := slices.Clone(blockSources)
	for range 900 {
		sources = append(sources, randomSource(rnd, 14))
	}
	for i, source := range sources {
		if !supported([]byte(source)) {
			continue
		}
		file, diags := hclsyntax.ParseConfig([]byte(source), "main.hcl", hcl.InitialPos)
		width, color := pick(rnd, widths), i%3 == 0
		text, ok := diagnosticText(sameMessages(diags), map[string]*hcl.File{"main.hcl": file}, width, color)
		if len(diags) > 0 && ok {
			line("config", options(width, color), hexOf(source), hexOf(text))
		}
	}

	hclShownValues(line, rnd)
	return nil
}

// hclTexts writes the text of diagnostics with random ranges and messages.
func hclTexts(line func(fields ...string), rnd *rand.Rand, pieces []string) {
	words := []string{
		"a", "word", "é", "longer_word", "😀", " ", " ", " ", " ", "  ", "\n", "\n", "\n\n", "\t", "\r", "\v", "\f", "\u0085", "\u00a0", "\u1680", "\u2000", "\u2003", "\u200a", "\u200b", "\u2028", "\u2029", "\u202f", "\u205f", "\u3000", ".", "a_word_that_is_longer_than_most_of_the_widths",
	}
	severities := map[hcl.DiagnosticSeverity]string{hcl.DiagError: "error", hcl.DiagWarning: "warning"}
	for i := range 1400 {
		source := randomPieces(rnd, pieces, 30)
		if i == 50 || i == 100 {
			// The number of a line can need more than four digits.
			source = strings.Repeat("\n", 100*i-5) + source
		}
		file, _ := hclsyntax.ParseConfig([]byte(source), "main.hcl", hcl.InitialPos)
		files := map[string]*hcl.File{"main.hcl": file}
		shown := fmt.Sprintf("%x", source)
		if i%40 == 1 {
			files, shown = nil, "none"
		}
		at := func() hcl.Pos {
			n := max(0, len(source)-20)
			return hcl.Pos{Line: 1 + rnd.Intn(30), Column: 1 + rnd.Intn(9), Byte: n + rnd.Intn(len(source)-n+3)}
		}
		around := func(empty bool) *hcl.Range {
			r := hcl.Range{Filename: "main.hcl", Start: at(), End: at()}
			if r.End.Byte < r.Start.Byte {
				r.Start, r.End = r.End, r.Start
			}
			if empty {
				r.End = r.Start
			}
			return &r
		}
		d := &hcl.Diagnostic{Severity: hcl.DiagError, Summary: randomPieces(rnd, words, 6)}
		if i%3 == 0 {
			d.Severity = hcl.DiagWarning
		}
		if i%4 > 0 {
			d.Detail = randomPieces(rnd, words, 40)
		}
		subject, context := "none", "none"
		if i%6 > 0 {
			d.Subject = around(i%6 == 1)
			subject = span(*d.Subject)
		}
		if i%5 < 2 {
			d.Context = around(i%35 == 0)
			context = span(*d.Context)
		}
		width, color := pick(rnd, []uint{0, 1, 2, 5, 10, 20, 40, 78}), rnd.Intn(3) == 0
		if text, ok := diagnosticText(hcl.Diagnostics{d}, files, width, color); ok {
			line("text", fmt.Sprintf("%d %t", width, color), shown, severities[d.Severity], subject, context, fmt.Sprintf("%x", d.Summary), fmt.Sprintf("%x", d.Detail), fmt.Sprintf("%x", text))
		}
	}
}

// scanFields splits at commas.
func scanFields(data []byte, _ bool) (advance int, token []byte, err error) {
	if field, _, ok := bytes.Cut(data, []byte(",")); ok {
		return len(field) + 1, field, nil
	}
	return len(data), data, nil
}

func scan(line func(fields ...string), kind, source string, split bufio.SplitFunc) {
	list := []string{}
	scanner := hcl.NewRangeScanner([]byte(source), "main.hcl", split)
	for scanner.Scan() {
		list = append(list, span(scanner.Range())+fmt.Sprintf("=%x", scanner.Bytes()))
	}
	line("scan", kind, fmt.Sprintf("%x", source), joined(list))
}

// hclShownValues writes the text of the errors of evaluations. Go says that a
// null value with marks is null, so no variable here is one.
func hclShownValues(line func(fields ...string), rnd *rand.Rand) {
	ctx := &hcl.EvalContext{Variables: map[string]cty.Value{}}
	for name, program := range shownVariables {
		ctx.Variables[name] = valueOf(program)
	}
	names := slices.Sorted(maps.Keys(shownVariables))
	operands := slices.Concat(names, names, []string{"nope", "l[0]", "l[2]", "l[n]", "l.1", "m.a", "m.b", "o.a", "o.list", "o.list[1]", "o.list.0", "o.zero", "ll[0]", "ll[0][0]", "tu[1]", "ml[0]", "ml[1]", "mo.a", "mo.b", "o.x", "(o).a", "(l)[0]", "l[1.0]"})
	sources := []string{"nope", "l + 1", "-l", "s + 1", "!s", "s ? 1 : 2", "l[s]", "o[n]", "t ? l : s", "n +\n l", "(\nl\n)\n+ 1", "é + nope"}
	for _, name := range names {
		sources = append(sources, "l + ("+name+" == "+name+")")
	}
	for range 700 {
		list := []string{}
		for range 1 + rnd.Intn(6) {
			list = append(list, pick(rnd, operands)+" == "+pick(rnd, operands))
		}
		sources = append(sources, "l + ("+strings.Join(list, pick(rnd, []string{" && ", " ||\n "}))+")")
	}
	for i, source := range sources {
		e, diags := hclsyntax.ParseExpression([]byte(source), "main.hcl", hcl.InitialPos)
		if diags.HasErrors() {
			panic(source)
		}
		_, diags = e.Value(ctx)
		files := map[string]*hcl.File{"main.hcl": {Bytes: []byte(source)}}
		if text, ok := diagnosticText(sameMessages(diags), files, 0, i%5 == 0); ok {
			line("value", fmt.Sprintf("0 %t", i%5 == 0), fmt.Sprintf("%x", source), fmt.Sprintf("%x", text))
		}
	}
}

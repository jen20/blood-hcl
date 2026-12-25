package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// templateSources are bare templates. hclTemplates also puts each of them in
// quotes and in heredocs.
var templateSources = []string{
	"", "a", "a b", " ", "\n", "a\nb\n", "a\r\nb\r\n", "é", "e\u0301", "${s}", "${n}", "${t}", "${l}", "${o}", "${nul}", "${u}", "${mn}", " ${n}", "${n} ", "${n}${n}", "x${s}y${n}z${t}", "${ s }", "${\n s\n}", "${s # c\n}",
	"$${s}", "%%{s}", "$$${s}", "$$$${s}", "$$$$${s}", "%%%{ if t }a%{ endif }", "$", "%", "$$", "%%", "$ {", "$a", "a$", "a%", "$$a", "$${", "%%{", "$%{ if t }a%{ endif }", "%${n}", "$\n", "%\n$\n", "$${~s~}", "%%{~ if", "$%", "%$", "$$%%", "a$$b%%c",
	`\n`, `\t\r\n\\`, `a\"b`, `\u00e9`, `\U0001F600`, `\u12`, `\u12zz`, `\uD800`, `\U00110000`, `\UFFFFFFFF`, `\U0001`, `\x`, `\é`, `\e` + "\u0301", `\$`, `\${n}`, `\%{`, `\`, `a\`, `\u`, `\U`, `e\u0301`, `\u0301`, `${s}\u0301`, `$\u007b`, `\u0024{n}`, `\n${n}\n`, "\\\n", `"`, `a"b`, `\"${n}\"`,
	"${null}", "a${null}b", "a${nuln}b", "${l}a", "a${o}b${nope}c", "a${nope}", "${nope}a", "${nope}", "${nope}${nul}${l}", "a${mnul}", "a${door}",
	"a-${u}", "a-${us}-b", "${us}-b", "a ${un}", "a${un}", "ab${u}cd${n}", "ab${u}${nope}", "ab${nope}${u}", "ab${nul}${u}", "ab${l}${u}", "${u}${u}", "a-${mu}", "a-${mun}-${mn}", "x-${mka}-${mn}", "-${mn}-${u}", "a-${ul}", "a-${ubn}", "é${u}", "e${u}", "abc/${u}", "a\n${u}", "a\tb ${u}",
	strings.Repeat("a", 127) + "-${u}", strings.Repeat("a", 128) + "-${u}", strings.Repeat("a", 126) + "é${u}", strings.Repeat("a", 127) + "é${u}", strings.Repeat("a", 127) + "-é${u}", strings.Repeat("-", 200) + "${u}", strings.Repeat("a", 126) + "\u20ac${u}", strings.Repeat("a", 127) + "\U0001F600${u}", strings.Repeat("-", 127) + "é${u}", strings.Repeat("-", 126) + "\u20ac${u}", strings.Repeat("-", 125) + "a\U0001F600${u}", strings.Repeat("-", 125) + "e\u0301x${u}", strings.Repeat("-", 126) + "e\u0301x${u}", strings.Repeat("-", 127) + "e\u0301x${u}", strings.Repeat("-", 127) + "\r\n${u}",
	"${\"${n}\"}", "${\"a${n}\"}", "${\"${\"${n}\"}\"}", "a${\"b${\"c${n}d\"}e\"}f", "a${\"b${u}\"}c", "a-${\"b-${u}\"}", "a${\"b${nope}\"}c", "a${\"b${nul}\"}c${n}", "a${(\"b${n}\")}c", "a${\"${l}\"}c", "a${\"${mn}\"}${\"-${mka}\"}", "a${\"\"}b", "${\"\"}", "${\"a\"}", "e${\"\u0301\"}", "e${\"\u0301${n}\"}x",
	"a${t ? \"b\" : \"c\"}d", "a${f ? \"b${n}\" : \"c${s}\"}d", "a${ub ? \"b\" : \"c\"}d", "a-${mt ? \"b${mn}\" : \"c${mka}\"}d", "a${nulb ? \"b\" : \"c\"}d", "a${s ? \"b\" : \"c\"}d", "a${nope ? \"b\" : \"c\"}d", "a${t ? \"b${nope}\" : \"c\"}d", "a${f ? \"b${nope}\" : \"c\"}d", "a${t ? \"b\" : 1}d", "a${t ? \"b${u}\" : \"c\"}d", "a-${mu ? \"b${mn}\" : \"c\"}d", "${t ? \"b\" : \"c\"}", "${t ? \"b${n}\" : \"c\"}", "a${t ? (f ? \"x\" : \"y${n}\") : (\"z\")}b", "a${t ? \"${n}\" : \"b\"}",
	" ${~ n ~} ", " a ${~ n ~} b ", "a \n ${~ n ~} \n b", " ${~ n } ${ n ~} ", "${~ n ~}${~ n ~}", " ${~ n ~} ${~ n ~} ", "\u00a0${~ n ~}\u2003x", "\u200b${~ n ~}\u200b", "a $ ${~ n}", "$ ${~ n}", "a\n\n${~ n ~}\n\nb", "\n ${~ n}", " \\n${~ n ~}\\t ", "a %{~ if t ~} b %{~ endif ~} c", " %{~ if f ~} b %{~ else ~} c %{~ endif ~} ", "a %{~ zz ~} b", "a %{~ 1 ~} b", "a ${~ 1 1 ~} b",
	"%{ if t }a%{ endif }", "%{ if f }a%{ endif }", "%{ if t }a%{ else }b%{ endif }", "%{ if f }a%{ else }b%{ endif }", "%{if t}%{endif}", "%{if f}%{else}%{endif}", "x%{ if ub }a%{ else }b%{ endif }y", "x-%{ if mt }a%{ else }b%{ endif }y", "x-%{ if mu }a${mn}%{ else }b${mka}%{ endif }y", "x%{ if mt }a%{ else }${mka}%{ endif }y", "%{ if nulb }a%{ endif }", "%{ if s }a%{ endif }", "%{ if nope }a%{ endif }", "%{ if l }a%{ endif }b", "%{ if t }${nope}%{ endif }", "%{ if f }${nope}%{ endif }", "%{ if t }${nul}%{ endif }", "%{ if t }a${u}b%{ endif }c", "%{ if n == 2 }two%{ endif }",
	"%{ if t }%{ if f }a%{ else }b%{ endif }%{ else }c%{ endif }", "%{ if t }1%{ if t }2%{ if t }3%{ endif }4%{ endif }5%{ endif }", "%{ if t }${l}%{ endif }", "%{ if t }${n}%{ endif }", "%{ if yes }a%{ endif }",
	"%{ if t }", "%{ if t }a", "%{ if t }a%{ else }", "%{ if t }a%{ else }b%{ else }c%{ endif }", "%{ if t }a%{ endfor }b", "%{ endif }", "a%{ endif }b", "%{ else }", "%{ endfor }", "%{ for x in l }", "%{ for x in l }a%{ else }b%{ endfor }", "%{ for x in l }a%{ endif }b", "%{ if t }%{ if t }%{ for x in l }", "%{ if t }%{ for x in l }%{ endif }%{ endfor }",
	"%{ if }a%{ endif }", "%{ if t t }a%{ endif }", "%{ if t", "%{ if t }a%{ endif x }", "%{ else x }", "%{ endfor x }", "%{ }", "%{", "%{ 1 }", "%{ ${n} }", "%{ iff t }", "%{ endi }", "%{ xyzzy }a", "%{ for }", "%{ for 1 }", "%{ for x }a%{ endfor }", "%{ for x y }", "%{ for x, }", "%{ for x, 1 in l }", "%{ for x, y }", "%{ for x, y on l }", "%{ for x in }a%{ endfor }", "%{ for x in l l }a%{ endfor }", "%{ for x in l ~", "%{ in }", "%{ if\nt\n}a%{ endif }",
	"%{ for x in l }${x}%{ endfor }", "%{ for x in l }${x},%{ endfor }", "%{ for i, x in l }${i}=${x};%{ endfor }", "%{ for k, v in m }${k}=${v};%{ endfor }", "%{ for v in o2 }${v};%{ endfor }", "%{ for k, v in o2 }${k}${v};%{ endfor }", "%{ for k, v in ss }${k}=${v};%{ endfor }", "%{ for k, v in tu }${k}=${v};%{ endfor }", "%{ for x in le }${x}%{ endfor }", "%{ for x in te }a%{ endfor }b", "%{ for x in l }%{ endfor }", "a%{ for x in l ~} b %{~ endfor }c",
	"%{ for x in nul }a%{ endfor }", "%{ for x in null_list }a%{ endfor }", "%{ for x in u }a%{ endfor }b", "%{ for x in ul }a%{ endfor }b", "%{ for x in n }a%{ endfor }", "%{ for x in s }a%{ endfor }", "%{ for x in un }a%{ endfor }", "%{ for x in nope }a%{ endfor }", "%{ for x in door }a%{ endfor }", "%{ for x in lo }${x}%{ endfor }", "%{ for x in lo }${x.a}${x.b}%{ endfor }", "%{ for x in lo }${x.z}%{ endfor }", "%{ for x in l }${nope}%{ endfor }", "%{ for x in l }${y}%{ endfor }",
	"x-%{ for x in ml }${x}%{ endfor }", "x-%{ for x in mo }${x}%{ endfor }", "x-%{ for x in mul }${x}%{ endfor }", "x-%{ for x in deep }${x}%{ endfor }", "x-%{ for x in ml }${u}%{ endfor }", "x-%{ for x in deep }${x}${u}%{ endfor }", "x-%{ for x in md }${x}%{ endfor }", "x-%{ for x in set_u }${x}%{ endfor }y", "x-%{ for x in l }${mka}%{ endfor }", "x-%{ for k, x in mm1 }${k}${x}%{ endfor }", "x-%{ for x in ut }a%{ endfor }", "x-%{ for x in uo }a%{ endfor }",
	"%{ for x in l }%{ for y in l }${x}${y} %{ endfor }%{ endfor }", "%{ for x in l }%{ for x in ls }${x}%{ endfor }${x}%{ endfor }", "%{ for l in l }${l}%{ endfor }", "%{ for n in l }${n}%{ endfor }${n}", "%{ for x, x in ls }${x}%{ endfor }", "%{ for n, x in ls }${n}%{ endfor }", "%{ for x in l }%{ if x == 1 }one%{ else }${x}%{ endif } %{ endfor }", "%{ if t }%{ for x in l }${x}%{ endfor }%{ endif }", "%{ for x in l }${x.a.b[x]}%{ endfor }", "%{ for x in l }${\"${x}\"}%{ endfor }", "%{ for x in l }${\"a${x}\"}%{ endfor }", "${n}%{ for n in lo }${n.a}${\"%{ for a, n in n }${a}${n}%{ endfor }\"}%{ endfor }${n}", "%{ for x in l[0] }${x}%{ endfor }", "%{ for x in lo[n - 1] }${x}%{ endfor }", "%{ for true in l }${true}%{ endfor }", "%{ for if in l }${if}%{ endfor }",
	"${", "${n", "a${n", "a${", "${n n}", "${n : 1}", "a${s:a}", "${}", "a${}b", "${ + }", "${n.}", "a${n.}b", "${(n}", "a${(n}b${n}", "${n)}", "${~}", "${~~}", "a ${~", "${n}}", "${n}${", "${n ${n}}", "${\"}", "${\"${}\"}", "${\"a}", "${n \"a\"}", "${n;}", "${'n'}", "a\xffb", "\xff${n}", "\xc3", "${\xff}", "${n}\xff",
}

// heredocSources are the lines of heredocs, for which the rules about the space
// at the start of lines matter.
var heredocSources = []string{
	"", "  a\n", "  a\n  b\n", "  a\n    b\n", "    a\n  b\n", "\ta\n  b\n", "  a\n\n  b\n", "  a\n \n  b\n", "  a\n      \n  b\n", "\n", " \n", "  \n    \n", "  ${n}\n  b\n", "${n}\n  b\n", "  a\n${n}\n", "  a ${n}\n  b\n", "  a\n  ${n} b\n", "  a\n  ${n}\n  ${s}\n",
	"  %{ if t }\n    a\n  %{ endif }\n", "%{ if t }\n    a\n%{ endif }\n", "  %{ if t ~}\n    a\n  %{ endif ~}\n", "  %{~ if t ~}\n    a\n  %{~ endif ~}\n  b\n", "  %{ for x in l ~}\n  - ${x}\n  %{ endfor ~}\n", "  %{ for x in l }\n  - ${x}\n  %{ endfor }\n", "    a\n  ${~ n ~}\n  b\n", "  a ${~ n ~}\n  b\n", "  a\n  ${n ~}\n  b\n",
	"\u00a0\u00a0a\n\u00a0b\n", " \u2003a\n  b\n", " \u0301a\n  b\n", "  \u0301a\n  b\n", "  a\r\n  b\r\n", "  a\n\r\n  b\n", "  \r\n  a\n", "  $${n}\n  %%{n}\n", "  \\n\\\n  \"\n", "  a\n  EOTx\n  b\n", "  a\n b\n  EOT x\n", "  $\n  $a\n  %\n", "  a\n  $${\n b\n", "  a\rb\n  c\n", "  ${<<A\n    x\n   A\n}\n  b\n", "  ${<<-A\n    x\n   A\n}\n  b\n", "  ${nope}\n", "  a-${u}\n", "  ${n\n}\n  b\n", "  ${\n", "  %{ if t }\n", "  a\n\t\tb\n", "    ${\"\"}a\n   b\n", "   $${a}\n  b\n", "  a", "  a\n  \xff\n", "\xff\n  a\n", "é\n  é\n",
}

var expressionTemplates = []string{
	`"a" == "a"`, `"a" != s`, `"${n}" + 1`, `"2" + "3"`, `-"1"`, `!"true"`, `"a" ? 1 : 2`, `"true" ? 1 : 2`, `("a")`, `t ? "a" : "b"`, `t ? "a" : 1`, `t ? "${n}" : "b"`, `t ? "a" : null`, `ub ? "a" : "b"`, `mt ? "a${mn}" : "b"`,
	`o["a"]`, `o["zero"]`, `o["${mka}"]`, `o["${"a"}"]`, `o["a${""}"]`, `o["z"]`, `m["a"]`, `m["b"].c`, `l["0"]`, `l["a"]`, `a["b"]["c"]`, `lo[0]["a"]`, `lo["0"].a`, `lo[n - 1]["b"]`, `o["a`, `o["a]`, `o["a" "b"]`, `o["a${nope}"]`, `o["${nope}"]`, `nested["a"].b["c"]`, `nested["a"]["b"].c.d`, "o[<<A\na\nA\n]", `(o)["a"]`, `(o)["a"].b`,
	`"${o}".a`, `"${o}"["a"]`, `"${o}".list[0]`, `"${o.list}"[n - 1]`, `"${ml}"[0]`, `"a".b`, `"a"[0]`, `"${nested.a}".b["c"]`, `"${"${o}"}".a`, `"${nope}".a`, `"${o}".nope`, `"${(o)}".a`, `"${"${(nested)}".a}".b`,
	`"a`, `"`, `"a" "b"`, `"a"b`, "\"a\nb\"", "\"a\n", "\"${n\n}\"", "\"${\"\n\"}\"", `"${n`, `"${`, `"%{`, `"%{ if t }a"`, `("a`, `("${n)`, `("${n}"`, `(("a${n n}"))`, `"${"a"`, `"${n}" ? "a`, `1 + "a${"`,
	"<<EOT\nEOT\n", "<<EOT\na\nEOT", "<<EOT\na", "<<-EOT\n  a\n  EOT\n", "<<EOT\na\nEOT\n + 1", "(<<EOT\n1\nEOT\n + 1)", "<<A\na\nA\n == <<B\na\nB\n", "<<EOT\r\na\r\nEOT\r\n", "<<EOT\n${<<EOT\na\nEOT\n}\nEOT\n", "<<EOT\n${n}EOT\nEOT\n", "<<EOT\n${n}\nEOT\n", "<<EOT\n\n\nEOT\n", "<<EOT\na\nEOT\n[0]", "t ? <<A\na\nA\n : <<B\nb\nB\n",
}

// randomTemplate gives a template with balanced directives.
func randomTemplate(rnd *rand.Rand, names []string, depth int) string {
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	left, right := pick("", "", "~"), pick("", "", "~")
	inner := func() string {
		if depth == 0 {
			return pick("a", " ", "")
		}
		return randomTemplate(rnd, names, depth-1)
	}
	var b strings.Builder
	for range 1 + rnd.Intn(3) {
		switch rnd.Intn(9) {
		case 0, 1:
			b.WriteString(pick(" ", "a", "-", " b ", "\n", "  ", "\n  ", "é", "$", "$${", "/", "\t"))
		case 2, 3:
			b.WriteString("${" + left + " " + randomExpression(rnd, names, rnd.Intn(3)) + " " + right + "}")
		case 4:
			b.WriteString("${" + left + ` "` + strings.ReplaceAll(inner(), "\n", "") + `" ` + right + "}")
		case 5:
			b.WriteString("%{" + left + " if " + pick("t", "f", "ub", "mt", "mu", "x == 1", "nulb", "yes", pick(names...)) + " " + right + "}" + inner() + pick("", "%{ else }"+inner(), "%{~ else ~}"+inner()) + "%{" + right + " endif " + left + "}")
		case 6:
			b.WriteString("${" + pick("t", "f", "ub", "mf") + ` ? "` + strings.ReplaceAll(inner(), "\n", "") + `" : ` + pick(`"b"`, "s", "n", `("c${n}")`) + "}")
		default:
			collection := pick("l", "ls", "lo", "o2", "m", "tu", "ss", "deep", "le", "ul", "u", "set_u", "s", "nul", "lo[0]", "o", "x")
			b.WriteString("%{" + left + " for " + pick("x", "x", "n", "k, x", "x, n") + " in " + collection + " " + right + "}" + inner() + pick("${x}", "${n}", "") + "%{" + right + " endfor " + left + "}")
		}
	}
	return b.String()
}

// hclTemplates writes the results of the operations on templates. The kinds of
// rows are "template" for a bare template, "value" for an expression, and
// "attribute" for the attribute a of a configuration.
func hclTemplates(w *bufio.Writer) error {
	names := []string{"n", "neg", "half", "s", "two", "yes", "t", "f", "nul", "nuls", "u", "un", "us", "ub", "l", "ls", "lo", "ss", "m", "tu", "o", "o2", "mn", "mt", "mka", "mun", "deep", "door", "é", "nope", "x", "k", "x.a"}
	rnd := rand.New(rand.NewSource(11))
	templates := slices.Clone(templateSources)
	for range 1500 {
		templates = append(templates, randomTemplate(rnd, names, rnd.Intn(4)))
	}
	pieces := []string{
		"a", " ", "\n", "  ", "-", "$", "%", "$${", "%%{", "${", "${", "${~", "%{", "%{~", "}", "}", "}", "~}", "~}", "n", "s", "u", "nul", "\"", "\"", "\\", "\\n", "\\u0301", "\r\n", "é", "(", ")", "+", ".", ":", "=", ",", "'",
		" if t }", " if t ~}", "%{ if f }", "%{ else }", "%{ endif }", "%{~ endif ~}", "%{ endfor }", "%{ for x in l }", "%{ for x", " in ", "${x}", "${n}", " else", " endif", "<<A\n", "\nA\n", "<<-A\n  b\n",
	}
	random := func() string {
		var b strings.Builder
		for range 2 + rnd.Intn(11) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		return b.String()
	}
	for range 1330 {
		templates = append(templates, random())
	}
	heredocs := slices.Clone(heredocSources)
	for range 330 {
		var b strings.Builder
		for range 1 + rnd.Intn(4) {
			b.WriteString([]string{"", " ", "  ", "    ", "\t"}[rnd.Intn(5)] + randomTemplate(rnd, names, rnd.Intn(2)) + "\n")
		}
		heredocs = append(heredocs, b.String())
	}
	ctx := evaluationContext()
	seen := map[string]bool{}
	i := 0
	row := func(kind, source string, parse func(source []byte, start hcl.Pos) (hclsyntax.Expression, hcl.Diagnostics)) {
		lexed := source
		if kind == "template" {
			lexed = "<<EOT\n" + source + "\nEOT\n"
		}
		if seen[kind+source] || !supported([]byte(lexed)) || hasInfinity(source) {
			return
		}
		seen[kind+source] = true
		start := startPos(i)
		i++
		e, diags := parse([]byte(source), start)
		if e == nil {
			return
		}
		if text, ok := expressionText(e, ctx); ok {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%x\t%s\t%s\n", kind, position(start.Line, start.Column, start.Byte), source, diagnostics(diags), text)
		}
	}
	template := func(source []byte, start hcl.Pos) (hclsyntax.Expression, hcl.Diagnostics) {
		return hclsyntax.ParseTemplate(source, "f", start)
	}
	expression := func(source []byte, start hcl.Pos) (hclsyntax.Expression, hcl.Diagnostics) {
		return hclsyntax.ParseExpression(source, "f", start)
	}
	attribute := func(source []byte, start hcl.Pos) (hclsyntax.Expression, hcl.Diagnostics) {
		file, diags := hclsyntax.ParseConfig(source, "f", start)
		body := file.Body.(*hclsyntax.Body)
		if a := body.Attributes["a"]; a != nil && len(body.Attributes) == 1 && len(body.Blocks) == 0 {
			return a.Expr, diags
		}
		return nil, diags
	}
	// The text of each literal in the first templates.
	for _, source := range templateSources {
		quoted, _ := hclsyntax.LexExpression([]byte(`"`+source+`"`), "f", startPos(len(source)))
		bare, _ := hclsyntax.LexTemplate([]byte(source), "f", startPos(len(source)))
		for _, t := range slices.Concat(quoted, bare) {
			kind := map[hclsyntax.TokenType]string{hclsyntax.TokenQuotedLit: "quoted", hclsyntax.TokenStringLit: "bare"}[t.Type]
			if kind == "" || seen[kind+string(t.Bytes)] {
				continue
			}
			seen[kind+string(t.Bytes)] = true
			text, diags := hclsyntax.ParseStringLiteralToken(t)
			_, _ = fmt.Fprintf(w, "%s\t%s\t%x\t%s\t%x\n", kind, position(t.Range.Start.Line, t.Range.Start.Column, t.Range.Start.Byte), t.Bytes, diagnostics(diags), text)
		}
	}
	for n, source := range templates {
		curated := n < len(templateSources)
		if curated || n%3 != 0 {
			row("template", source, template)
		}
		if curated || n%3 != 1 {
			// Most newlines in quotes hide the other errors.
			if !curated && n%7 != 0 {
				source = strings.ReplaceAll(source, "\n", " ")
			}
			row("value", `"`+source+`"`, expression)
		}
		if curated || n%9 == 0 {
			row("attribute", "a = <<EOT\n"+source+"\nEOT\n", attribute)
			row("attribute", `a = "`+source+"\"\n", attribute)
		}
	}
	for n, source := range heredocs {
		if n < len(heredocSources) || n%2 == 0 {
			row("attribute", "a = <<EOT\n"+source+"  EOT\n", attribute)
		}
		row("attribute", "a = <<-EOT\n"+source+"  EOT\n", attribute)
	}
	for _, source := range expressionTemplates {
		row("value", source, expression)
	}
	return nil
}

// hclMixed writes the results of templates in collections and loops, and of
// collections and loops in templates, as hclCollections does.
func hclMixed(w *bufio.Writer) error {
	sources := []string{
		`["a", "b${n}"]`, `["a"][0]`, `{"a" = 1}`, `{"a b" = 1, "c${n}" = 2}`, `{"${s}" = 1}`, `{"${n}" = 1}`, `{"a": "b"}`, `{"a" = 1, "a" = 2}`, `{"${nul}" = 1}`, `{"${u}" = 1}`, `{"a${mka}" = 1}`, `{"a.b" = 1}["a.b"]`, `{a = 1}["a"]`, `{a = 1}["${s}"]`, `{"a" 1}`, `{"a"}`, `{"a" = <<A
b
A
}`,
		`[for x in ls : "v${x}"]`, `[for x in ls : x if x == "a"]`, `{for x in ls : "k-${x}" => x}`, `{for x in ls : "k" => x...}`, `[for x in "abc" : x]`, `[for x in l : "${x}"]`, `[for k, v in o2 : "${k}=${v}"]`, `[for x in ml : "a${x}"]`, `[for x in l : "%{ for y in l }${x}${y}%{ endfor }"]`, `[for x in l : x if "%{ for y in l }${y}%{ endfor }" != ""]`,
		`"${[1, 2]}"`, `"a${[1, 2]}"`, `"${[for x in l : x]}"`, `"${[for x in ls : "<${x}>"][0]}!"`, `"${{a = 1}.a}b"`, `"${{a = "}"}.a}b"`, `"%{ for x in [1, 2, 3] }${x},%{ endfor }"`, `"%{ for x in [for y in l : y * 2] }${x},%{ endfor }"`, `"%{ for x in lo }${x.a}%{ endfor }"`, `"%{ for x in lo[*].a }${x}%{ endfor }"`, `"%{ if [1] == [1] }a%{ endif }"`, `"%{ for k, v in {a = 1, b = "c"} }${k}${v}%{ endfor }"`,
		`["a", "b"][*]`, `"a"[*]`, `"a"[*].b`, `"${ls[*]}"`, `lo[*]["a"]`, `lo[*]["${"a"}"]`, `lo.*["a"]`, `l["0"]`, `l[*]["a"]`, `a["b"][*].c`, `a["b${c}"]`,
		`"%{ for x in l }%{ for y in l }.%{ endfor }%{ endfor }"`, `"%{ for x in l }%{ for y in l }${x}%{ endfor }%{ endfor }"`, `"%{ for x in l }%{ for y in l }${y}%{ endfor }%{ endfor }"`, `"%{ for x in l }%{ for y in l }${nul}%{ endfor }%{ endfor }"`, `"%{ for x in l }%{ for y in l }${u}%{ endfor }%{ endfor }"`, `"%{ for x in l }%{ for y in l }${mka}%{ endfor }%{ endfor }"`, `"%{ for x in l }%{ for y in ml }${mka}%{ endfor }%{ for y in nul }%{ endfor }%{ endfor }"`,
	}
	// A `for` expression with a condition in a `for` directive, and the other
	// way round. The inner loops use the variables of some of the outer ones.
	for _, outer := range []string{"[1, 2]", "[2, 1, 1]", "l", "{a = 1, b = 2}", "bu", "mset", "[mka, 1]"} {
		for _, inner := range []string{"[1, 2]", "[a]", "[a, 1]", "[b]", "[1]"} {
			for _, test := range []string{"a == b", "c == a", "c == b", "c != 1", "true"} {
				sources = append(sources,
					`"%{ for a in `+outer+` }${[for b in [1, 2] : "<${a}${b}>" if [for c in [1, 2] : "c" if `+test+`] != []][0]};%{ endfor }"`,
					`"%{ for k, a in `+outer+` }%{ for b in [2, 1] }${[for c in `+inner+` : 1 if [for d in [1] : d if `+test+`] == [1]] == [] ? "-" : "+"}%{ endfor };%{ endfor }"`,
					`[for a in `+outer+` : a if "%{ for b in `+inner+` }${[for c in [1, 2] : "c" if `+strings.ReplaceAll(test, "b", "a")+`] == [] ? "n" : "y"}%{ endfor }" != "n"]`,
					// The inner loop does not use a, so its result can be used again.
					`[for a in `+outer+` : a if "%{ for b in [1, 2] }${[for c in [1, 2] : "c" if `+strings.ReplaceAll(test, "a", "b")+`] == [] ? "n" : "y"}%{ endfor }" == "yn"]`,
					`[for a in `+outer+` : a if "%{ for b in `+strings.ReplaceAll(inner, "b", "a")+` }${[for c in [1, 2] : "c" if c == b][0]}%{ endfor }" == "cc"]`,
					`[for a in `+outer+` : "%{ for b in [1, 2] }${a}${b}%{ endfor }" if [for b in [1, 2] : b if "%{ for c in [1, 2] }%{ if `+test+` }x%{ endif }%{ endfor }" == "x"] != []]`,
				)
			}
		}
	}
	rnd := rand.New(rand.NewSource(11))
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	name := func() string { return pick("x", "y", "z") }
	collection := func() string {
		return pick("[1]", "[1, 2]", "l", "ls", "["+name()+"]", "[mka]", "ul", "mset", "{a = 1}", name(), "[u]", "[[1]]", "[nul]", "o2")
	}
	var text func(depth int) string
	value := func(depth int) string {
		if depth <= 0 {
			return pick("x", "y", "z", "k", "n", "s", "u", "nope", "nul", "mka", "true", "1", "\"a\"", "\"-\"")
		}
		inner := text(depth - 1)
		switch rnd.Intn(6) {
		case 0:
			return "[for " + pick("", "k, ") + name() + " in " + collection() + ": " + pick("1", name(), inner) + " if " + inner + pick(" == \"\"", " != \"\"", " == \"1\"") + "]"
		case 1:
			return "{for k, " + name() + " in " + collection() + ": " + pick("k", name(), inner) + " => " + pick("1", inner) + pick("", "...") + "}"
		case 2:
			return "{" + pick("a", inner, "(s)") + " = " + inner + ", " + pick("b", inner) + " = " + name() + "}"
		case 3:
			return "[" + inner + ", " + name() + "]" + pick("", "[0]", "[*]")
		case 4:
			return "(" + inner + " == \"\" ? " + inner + " : " + pick("1", "\"b\"", name()) + ")"
		default:
			return inner
		}
	}
	text = func(depth int) string {
		var b strings.Builder
		for range 1 + rnd.Intn(3) {
			switch rnd.Intn(5) {
			case 0:
				b.WriteString(pick("a", "-", " ", "b "))
			case 1:
				b.WriteString("${" + pick("", "~ ") + value(depth-1) + "}")
			case 2:
				b.WriteString("%{ if " + pick("true", "t", "f", "ub", "mt", name()+" == 1") + " }" + pick("", "a") + "${" + value(depth-1) + "}" + pick("", "%{ else }b") + "%{ endif }")
			default:
				body := pick("", "a", "${"+name()+"}", "${"+value(depth-1)+"}")
				if depth > 1 && rnd.Intn(2) == 0 {
					body += strings.Trim(text(depth-1), `"`)
				}
				b.WriteString("%{ for " + pick("", "k, ") + name() + " in " + collection() + " }" + body + "%{ endfor }")
			}
		}
		return `"` + b.String() + `"`
	}
	for range 2600 {
		sources = append(sources, value(1+rnd.Intn(4)))
	}
	return writeCollections(w, sources)
}

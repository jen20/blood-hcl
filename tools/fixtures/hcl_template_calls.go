package main

import (
	"bufio"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strings"
)

// hclTemplateCalls writes the results of function calls in templates and of
// templates in function calls, as hclCalls does.
func hclTemplateCalls(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	names := slices.Sorted(maps.Keys(expressionVariables))
	for _, name := range names {
		line("variable", name, expressionVariables[name])
	}
	ctx := callContext(line)
	functions := slices.Sorted(maps.Keys(ctx.Parent().Functions))
	sources := []string{
		`"${add(1, 2)}"`, `"a${add(1, 2)}b"`, `"a${join("x", "y")}b"`, `"a${ns::add(1, 2)}b"`, `"${~ add(1, 2) ~}"`, `" ${~ add(1, 2) ~} b"`, `"a${pack(1)}"`, `"${pack(1)}"`, `"a${same(null)}"`, `"a${nope(1)}b"`, `"a${fail()}b${nope}"`, `"a${add(1, "x")}b"`, `"a${same(un)}b"`, `"a${same(mn)}b"`, `"a-${join(us)}"`,
		`join("a", "b")`, `join("a${n}", "b")`, `join("${n}", "${s}")`, `add("1", "2")`, `add("1${n}", 1)`, `same("${l}")`, `same("a${l}")`, `same("a${nope}")`, `join("a", "${join("b", "${join("c")}")}")`, `ns::add("1", 2)`, `join("a"...)`, `join("${ls}"...)`, `join("${ls[*]}"...)`, `join(<<A
x${n}
A
)`, `join(<<-A
    x
      ${add(1, 2)}
    A
, "b")`, `join(")", "(")`, `join("${")"}", "}")`,
		`"%{ if can(nope) }a%{ else }b%{ endif }"`, `"%{ if can("${nope}") }a%{ else }b%{ endif }"`, `"%{ if fail() }a%{ endif }"`, `"%{ if add(1, 1) == 2 }${add(1, 2)}%{ else }${fail()}%{ endif }"`, `"%{ if ub }${add(1, 2)}%{ else }${same(mn)}%{ endif }"`, `"%{ for x in pack(1, "b") }${same(x)},%{ endfor }"`, `"%{ for x in l }${add(x, 1)},%{ endfor }"`, `"%{ for x in l }${double(x)},%{ endfor }"`, `"%{ for x in l }${broken(x)},%{ endfor }"`, `"%{ for x in fail() }a%{ endfor }"`, `"%{ for k, v in o2 }${join(k, v)}%{ endfor }"`, `"%{ for x in l }${with(x, "${it}${x}")}%{ endfor }"`, `with("a", "%{ for x in l }${it}${x}%{ endfor }")`, `with("a", "%{ for it in l }${it}%{ endfor }${it}")`, `"%{ for x in l }${caller()}%{ endfor }"`, `"%{ for base in l }${global(base)}%{ endfor }"`, `"%{ for x in ls }${word(x)}%{ endfor }"`,
		`try("${nope}", "a")`, `try("a${nope}", "b${n}")`, `try("a${nul}", "%{ for x in l }${x}%{ endfor }")`, `"a${try("b${nope}", "c")}d"`, `"a${try("b${nope}")}d"`, `"a${try("b${try("c${nope}", nope, "d")}")}e"`, `can("a${fail()}")`, `"x${try("%{ for x in l }${x}${x.a}%{ endfor }", "y")}z"`, `"x${try("%{ if t }a%{ else }${nope}%{ endif }", "y")}z"`, `try("a${u}", "b")`, `try("a${un}", 1)`, `word("a")`, `word("${a}")`,
		`text("a", l)`, `"<${text("a", l)}>"`, `"<${text("a", [])}|${text("b", ls)}>"`, `text(nope, l)`, `text("a", n)`, `"<${text(null, l)}>"`, `text(us, l)`, `text(mka, l)`, `"%{ for x in l }${text(x, l)};%{ endfor }"`, `text(text("a", l), l)`, `"a${text("b", lo)}c"`, `try(text("b", lo), "c")`, `[for x in l : text(x, [x]) if text("q", l) != ""]`, `greeting()`, `greeting("a")`, `"${greeting("${greeting("a")}")}!"`,
		`"${add(1, 2)`, `"${add(1, 2}"`, `"${add(1 2)}b"`, `"${add(}b"`, `"${add(1,}b" + 1`, `"a${add(1; 2)}b"`, `"${ns::}b"`, `"${ns::add}b"`, `"${ns::(1)}b"`, `join("a)`, `join("a" "b")`, `join("a${)`, `join("a${n)", 1)`, `join("a", "b${n n}")`, `join("%{ if t }a")`, `join("%{ endif }", 1)`, `"%{ if add(1 }a%{ endif }"`, `"%{ for x in join( }a%{ endfor }"`, `"%{ if ns:: }a%{ endif }b"`, `join('a')`, `add(1, 2) "a"`, `"a"(1)`, `"${n}(1)"`, `"add(1, 2)"`, `{"${join("a")}" = join("b")}`, `{join("a") = 1}["a"]`, `o[join("a")]`, `o["${join("a")}"]`, `[for x in ls : "${join(x)}" if can("${x.y}") == false]`,
	}
	rnd := rand.New(rand.NewSource(17))
	pick := func(list ...string) string { return list[rnd.Intn(len(list))] }
	var value, text func(depth int) string
	value = func(depth int) string {
		if depth <= 0 {
			return pick("x", "n", "s", "u", "un", "us", "nul", "nope", "mka", "mn", "l", "ls", "o", "1", "it", `"a"`, `"-"`, "f")
		}
		switch rnd.Intn(5) {
		case 0:
			return text(depth - 1)
		case 1:
			return "[for " + pick("x", "it", "k, x") + " in " + pick("l", "ls", "[1, 9]", "pack(1, "+value(depth-1)+")") + " : " + value(depth-1) + pick("", " if can("+value(depth-1)+")", " if "+value(depth-1)+" != 1") + "]"
		default:
			name := pick("try", "can", "with", "join", "same", "pack", "text", "greeting", functions[rnd.Intn(len(functions))])
			args := []string{}
			for range 1 + rnd.Intn(3) {
				args = append(args, value(depth-1))
			}
			return name + "(" + strings.Join(args, ", ") + pick("", "", "", "", "...") + ")"
		}
	}
	text = func(depth int) string {
		var b strings.Builder
		for range 1 + rnd.Intn(3) {
			switch rnd.Intn(5) {
			case 0, 1:
				b.WriteString(pick("a", " ", "-", "(", ")"))
			case 2:
				b.WriteString("%{ if " + pick("t", "ub", "can("+value(depth-1)+")", value(depth-1)) + " }${" + value(depth-1) + "}" + pick("", "%{ else }b") + "%{ endif }")
			case 3:
				b.WriteString("%{ for " + pick("x", "it", "k, x") + " in " + pick("l", "ls", "pack(1, 2)", value(depth-1)) + " }${" + value(depth-1) + "}%{ endfor }")
			default:
				b.WriteString("${" + pick("", "~") + value(depth-1) + "}")
			}
		}
		return `"` + b.String() + `"`
	}
	for i := range 2200 {
		if i%2 == 0 {
			sources = append(sources, text(1+rnd.Intn(3)))
		} else {
			sources = append(sources, value(1+rnd.Intn(4)))
		}
	}
	pieces := []string{`"`, `"`, "${", "${", "}", "}", "%{ if ", "%{ for x in ", "%{ endif }", "%{ endfor }", "join(", "add(", "try(", "ns::", ")", ")", ")", ",", ", ", "...", "n", "s", "1", "a", " ", "l", "~", "\n"}
	for range 1800 {
		var b strings.Builder
		b.WriteString(pick(`"${`, `"${join(`, `join("`, `join("${`, `"%{ if can(`))
		for range 1 + rnd.Intn(10) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
		}
		sources = append(sources, b.String())
	}
	writeCalls(line, ctx, sources)
	return nil
}

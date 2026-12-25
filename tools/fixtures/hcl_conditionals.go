package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// conditionalTypes are the types of the results. Each one has the programs for
// some known values of it. Many of them have an optional attribute: at the top,
// in each kind of collection, or in another structural type.
var conditionalTypes = []struct {
	program string
	known   []string
}{
	{"dynamic", nil},
	{"number", []string{"n:1"}},
	{"string", []string{"s:a", "s:1"}},
	{"bool", []string{"true"}},
	{"number string object/a,b?", nil},
	{"number string object/a?,b?", nil},
	{"number string object/a,b", []string{"n:1 s:x <a,b>", "n:1 mark/d s:x <a,b>", "number unknown string null <a,b>"}},
	{"number object/a", []string{"n:1 <a>"}},
	{"number string object/a?,c", nil},
	{"number string object/a,b? object/x", []string{"number string object/a,b? unknown <x>", "number string object/a,b? null <x>"}},
	{"number string object/a,b? object/x?", nil},
	{"number string object/a,b? list object/x", []string{"number string object/a,b? emptylist <x>"}},
	{"dynamic string object/a,b?", nil},
	{"number string object/a,b? tuple/1", []string{"number string object/a,b? unknown (1)", "number string object/a,b? unknown mark/d (1)"}},
	{"number string object/a,b tuple/1", []string{"n:1 s:x <a,b> (1)"}},
	{"number string tuple/2", []string{"n:1 s:x (2)"}},
	{"number list", []string{"number emptylist", "n:1 n:2 n:3 [3]", "n:1 mark/d [1]"}},
	{"string list", []string{"s:a [1]"}},
	{"dynamic list", []string{"dynamic emptylist"}},
	{"number string object/a,b? list", []string{"number string object/a,b? emptylist", "number string object/a,b? unknown number string object/a,b? null [2]", "number string object/a,b? unknown mark/d [1]"}},
	{"number string object/a,b list", []string{"n:1 s:x <a,b> [1]"}},
	{"number object/a list", []string{"n:1 <a> [1]"}},
	{"number string object/a,b? object/x tuple/1", nil},
	{"dynamic object/x list", nil},
	{"dynamic object/x map", nil},
	{"number string object/a,b? list tuple/1", []string{"number string object/a,b? list null (1)"}},
	{"number string object/a,b? number tuple/2", []string{"number string object/a,b? null n:1 (2)"}},
	{"dynamic list list", nil},
	{"dynamic map", []string{"dynamic emptymap"}},
	{"number string object/a,b? list list", []string{"number string object/a,b? emptylist [1]"}},
	{"dynamic string object/a,b? list", nil},
	{"number string object/a,b? map", []string{"number string object/a,b? emptymap", "number string object/a,b? unknown {k}"}},
	{"number string object/a,b map", []string{"n:1 s:x <a,b> {k}"}},
	{"number map", []string{"n:1 n:2 {a,b}"}},
	{"number string object/a,b? set", []string{"number string object/a,b? emptyset", "number string object/a,b? null #1", "number string object/a,b? unknown #1"}},
	{"number string object/a,b set", []string{"n:1 s:x <a,b> #1"}},
	{"number set", []string{"n:1 number unknown #2"}},
}

// conditionalValues gives the programs for null, unknown, refined, marked and
// known values of each type.
func conditionalValues() []string {
	all := []string{"number notnull >=1 <=5", "number unknown >3 <9", "number notnull >=1 <2 mark/m"}
	for _, t := range conditionalTypes {
		states := []string{t.program + " null", t.program + " unknown"}
		if t.program != "dynamic" {
			states = append(states, t.program+" notnull")
		}
		if words := strings.Fields(t.program); slices.Contains([]string{"list", "map", "set"}, words[len(words)-1]) {
			states = append(states, t.program+" notnull len>=1 len<=3", t.program+" unknown len<=2", t.program+" notnull len>=2")
		}
		states = append(states, t.known...)
		for i, state := range states {
			all = append(all, state)
			if i%2 == 0 || i == 1 {
				all = append(all, state+" mark/m")
			}
		}
	}
	return all
}

// randomConditional gives an expression that puts conditionals in each other
// and in other expressions, so that a result with a type that was not copied
// or cleaned is the result of another conditional.
func randomConditional(rnd *rand.Rand, values, conditions []string, depth int) string {
	if depth == 0 {
		if rnd.Intn(5) == 0 {
			return "null"
		}
		return values[rnd.Intn(len(values))]
	}
	inner := func() string { return randomConditional(rnd, values, conditions, rnd.Intn(depth)) }
	switch rnd.Intn(12) {
	case 0:
		return "[" + inner() + "]"
	case 1:
		return "{ a = " + inner() + " }"
	case 2:
		return "(" + inner() + ")[0]"
	case 3:
		return "(" + inner() + ")." + []string{"a", "b", "x"}[rnd.Intn(3)]
	case 4:
		return "(" + inner() + ")[*]"
	case 5:
		return "[for i in " + inner() + " : i]"
	default:
		// The same value on both sides, or null on one side, is a case of its own.
		yes, no := inner(), inner()
		switch rnd.Intn(6) {
		case 0:
			no = yes
		case 1:
			no = "null"
		case 2:
			yes = "null"
		}
		return "(" + conditions[rnd.Intn(len(conditions))] + " ? " + yes + " : " + no + ")"
	}
}

// hclConditionals writes the results of conditionals: a source, the value and
// the diagnostics. The file in the repository has a part of the pairs of values.
// With the variable ALL_CONDITIONALS, it has all of them for each condition, and
// is too large to keep.
func hclConditionals(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	ctx := &hcl.EvalContext{Variables: map[string]cty.Value{}}
	add := func(name, program string) {
		ctx.Variables[name] = valueOf(program)
		line("variable", name, program)
	}
	names := []string{}
	for i, program := range conditionalValues() {
		names = append(names, fmt.Sprintf("v%d", i))
		add(names[i], program)
	}
	conditions := []string{"t", "f", "u", "mt", "mf", "mu"}
	for i, program := range []string{"true", "false", "bool unknown", "true mark/c", "false mark/c", "bool unknown mark/c"} {
		add(conditions[i], program)
	}
	odd := []string{"nn", "mn", "s", "d", "un", "l"}
	for i, program := range []string{"bool null", "bool null mark/c", "s:x", "dynamic unknown", "bool notnull", "n:1 [1]"} {
		add(odd[i], program)
	}
	write := func(source string) error {
		e, diags := hclsyntax.ParseExpression([]byte(source), "f", hcl.InitialPos)
		if diags.HasErrors() {
			return fmt.Errorf("%s: %w", source, diags)
		}
		if text, ok := evaluationText(e, ctx); ok {
			line("value", source, text)
		}
		return nil
	}
	all := os.Getenv("ALL_CONDITIONALS") != ""
	rnd := rand.New(rand.NewSource(12))
	for i, yes := range append(slices.Clone(names), "null") {
		for j, no := range append(slices.Clone(names), "null") {
			for k, c := range append(slices.Clone(conditions), odd...) {
				// Equal values and a literal null have rules of their own.
				isSpecial := i == j || i == len(names) || j == len(names)
				isKept := isSpecial && k < 3 || rnd.Intn(400) == 0
				if all || isKept {
					if err := write(c + " ? " + yes + " : " + no); err != nil {
						return err
					}
				}
			}
		}
	}
	count := 3000
	if all {
		count = 300000
	}
	for range count {
		if err := write(randomConditional(rnd, names, append(slices.Clone(conditions), odd...), 1+rnd.Intn(4))); err != nil {
			return err
		}
	}
	return nil
}

package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
)

// The rows of walk.tsv hold the programs that containers.go describes, and the
// paths that marks.go describes. A visit is written PATH=PROGRAM, and a list of
// visits has "|" between them.

var errStop = errors.New("stop")

// visits walks a value. The rule is "all", "skip/N" for a walk that does not go
// into the values at depth N, or "stop/N" for a walk that fails at its Nth visit.
func visits(v cty.Value, rule string) string {
	action, number, _ := strings.Cut(rule, "/")
	n := 0
	if number != "" {
		n, _ = strconv.Atoi(number)
	}
	var all []string
	err := cty.Walk(v, func(p cty.Path, v cty.Value) (bool, error) {
		all = append(all, pathText(p)+"="+programFor(v))
		if action == "stop" && len(all) == n {
			return false, errStop
		}
		return action != "skip" || len(p) != n, nil
	})
	if err != nil {
		all = append(all, err.Error())
	}
	return strings.Join(all, "|")
}

// transformer changes values as two rules say, and records its calls.
type transformer struct {
	enter, exit string
	calls       []string
}

func (t *transformer) record(name string, p cty.Path, v cty.Value) {
	t.calls = append(t.calls, name+" "+pathText(p)+"="+programFor(v))
}

func (t *transformer) Enter(p cty.Path, v cty.Value) (cty.Value, error) {
	t.record("enter", p, v)
	return changeValue(t.enter, p, v), nil
}

func (t *transformer) Exit(p cty.Path, v cty.Value) (cty.Value, error) {
	t.record("exit", p, v)
	return changeValue(t.exit, p, v), nil
}

// changeValue does what a rule says with one value.
func changeValue(rule string, p cty.Path, v cty.Value) cty.Value {
	t := v.Type()
	plain := v.IsKnown() && !v.IsNull() && !v.IsMarked()
	switch rule {
	case "same":
	case "not":
		if t == cty.Bool && !v.IsNull() {
			return v.Not()
		}
	case "path":
		if t.IsPrimitiveType() {
			return cty.StringVal(pathText(p))
		}
	case "one":
		if t == cty.String {
			return cty.StringVal("one")
		}
	case "null":
		if t == cty.String {
			return cty.NullVal(t)
		}
	case "unknown":
		if t == cty.Bool {
			return cty.UnknownVal(t)
		}
	case "dynamic":
		if t == cty.Bool {
			return cty.DynamicVal
		}
	case "mark":
		return v.Mark("m" + strconv.Itoa(len(p)%3))
	case "unmark":
		v, _ = v.Unmark()
	case "number":
		// This gives some collections elements of different types.
		if t == cty.Bool && plain && v.True() {
			return cty.NumberIntVal(1)
		}
	case "tuple":
		if len(p) < 3 && t.IsPrimitiveType() {
			return cty.TupleVal([]cty.Value{v, cty.True})
		}
	case "set":
		if len(p) < 4 && t == cty.String {
			return cty.SetVal([]cty.Value{v, cty.StringVal("new")})
		}
	case "close":
		if len(p) > 0 && plain && (t.IsListType() || t.IsObjectType()) {
			return cty.StringVal("closed")
		}
	default:
		panic("unknown rule " + rule)
	}
	return v
}

// transformed gives the result and the calls. Go goes through the attributes of
// an object in a random order, so the calls are sorted.
func transformed(v cty.Value, enter, exit string) (result, calls string) {
	t := &transformer{enter: enter, exit: exit}
	result = attempt(func() string {
		got, err := cty.TransformWithTransformer(v, t)
		if err != nil {
			panic(err)
		}
		return programFor(got)
	})
	if result == failed {
		return result, "none"
	}
	slices.Sort(t.calls)
	return result, strings.Join(t.calls, "|")
}

// applied gives the result of a path, its error, or "panic".
func applied(p cty.Path, v cty.Value) string {
	result := attempt(func() string {
		got, err := p.Apply(v)
		if err != nil {
			return err.Error()
		}
		return programFor(got)
	})
	if result == failed {
		return "panic"
	}
	return result
}

func walks(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	apply := func(program, steps string) {
		p, v := pathOf(steps), valueOf(program)
		line("apply", program, steps, applied(p, v))
		last := attempt(func() string {
			before, step, err := p.LastStep(v)
			if err != nil {
				return err.Error()
			}
			if step == nil {
				return programFor(before) + "|none"
			}
			return programFor(before) + "|" + pathText(cty.Path{step})
		})
		if last == failed {
			last = "panic"
		}
		line("last", program, steps, last)
	}
	exits := []string{"same", "not", "path", "one", "null", "unknown", "dynamic", "mark", "unmark", "number", "tuple", "set", "close"}
	pairs := [][2]string{
		{"mark", "unmark"}, {"tuple", "same"}, {"set", "one"}, {"set", "same"}, {"close", "mark"}, {"unmark", "same"}, {"number", "same"}, {"tuple", "set"}, {"null", "path"},
	}
	single := func(p string, allPairs bool) {
		v := valueOf(p)
		line("walk", p, "all", visits(v, "all"))
		for _, rule := range []string{"skip/0", "skip/1", "skip/2", "stop/1", "stop/3"} {
			line("walk", p, rule, visits(v, rule))
		}
		for _, rule := range exits {
			line("exit", p, rule, attempt(func() string {
				got, err := cty.Transform(v, func(p cty.Path, v cty.Value) (cty.Value, error) { return changeValue(rule, p, v), nil })
				if err != nil {
					panic(err)
				}
				return programFor(got)
			}))
		}
		for i, pair := range pairs {
			if allPairs || i < 3 {
				result, calls := transformed(v, pair[0], pair[1])
				line("both", p, pair[0], pair[1], result, calls)
			}
		}
	}

	values := []string{
		"s:a", "s:a mark/a", "string null", "string unknown mark/a", "dynamic unknown", "dynamic null", "string list null", "string list unknown mark/a",
		"string emptylist", "string emptymap mark/a", "string emptyset", "(0)", "<>", "<> mark/a", "true false [2]", "true mark/a false [2] mark/b",
		"true false #2", "true false #2 mark/a", "true bool unknown #2", "s:a s:b s:c #3", "s:a s:b {x,y}", "s:a mark/a s:b {x,y} mark/b", "s:a true (2)", "s:a true mark/a (2) mark/b",
		"s:a true <x,y>", "s:a mark/a true <x,y> mark/b", "s:a [1] s:b [1] #2", "s:a #1 s:b #1 #2 #1", "s:a true <a,b> s:b false <a,b> #2 mark/a", "true false {x,y} {k}",
		"dynamic unknown s:a [2]", "dynamic unknown [1]", "string object/x unknown", "string number tuple/2 null", "s:a s:b [2] s:c [1] <x,y> n:1 {k} <m> mark/q (2)",
	}
	paths := []string{
		"", "n:0", "n:1", "n:2", "n:-1", "n:0.5", "n:0 mark/k", "s:x", "s:x mark/k", "s:z", ".x", ".y", ".z", "true", "s:a", "s:a mark/k", "s:c", "s:a [1]", "string unknown",
		"string unknown mark/k", "number unknown", "number unknown mark/k", "dynamic unknown", "bool unknown", "string null", "number null", "n:0;.x;n:1", "n:0;.x;n:5", "n:0;n:0",
		"n:1;.m;s:k", "s:k;s:x", "s:k;s:x;n:0", ".x;.x", "s:a #1 s:b #1 #2;s:a #1;s:a",
	}
	for _, p := range values {
		single(p, true)
		for _, steps := range paths {
			apply(p, steps)
		}
	}

	rnd := rand.New(rand.NewSource(3))
	for range 150 {
		p := withMarks(rnd, randomSetElement(rnd, typeOf(randomSetType(rnd, 3))))
		single(p, false)
		n := 0
		for at := range cty.DeepValues(valueOf(p)) {
			steps := pathText(at)
			// The text of a string can hold the character that divides the steps.
			if n++; n > 6 || strings.Count(steps, ";") != max(0, len(at)-1) {
				continue
			}
			apply(p, steps)
			apply(p, strings.Trim(steps+";"+cmp.Or([]string{"n:0", ".a", "s:b"}[rnd.Intn(3)]), ";"))
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

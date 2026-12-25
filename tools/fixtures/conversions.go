package main

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
)

// The rows of conversions.tsv hold the programs that containers.go describes.
// Go visits attributes and map elements in a random order, so an operation can
// have more than one result. Such a row lists all of them with " or " between
// them.

const (
	// leastSeen is how often settled expects to see the rarest result of an
	// operation. The chance that it misses that result is less than 1 in 10^17.
	leastSeen = 40
	// orderChance says how likely the rarest order is: 1 in 8. A small map of Go
	// has 8 slots, and a loop over it starts at a random one.
	orderChance = 8
)

// levels gives the number of objects and maps in each other whose order can
// make a difference. An object with one attribute has only one order.
func levels(t cty.Type) int {
	deepest := 0
	switch {
	case t.IsCollectionType():
		deepest = levels(t.ElementType())
	case t.IsTupleType():
		for _, e := range t.TupleElementTypes() {
			deepest = max(deepest, levels(e))
		}
	case t.IsObjectType():
		for _, e := range t.AttributeTypes() {
			deepest = max(deepest, levels(e))
		}
	}
	if t.IsMapType() || t.IsObjectType() && len(t.AttributeTypes()) > 1 {
		deepest++
	}
	return deepest
}

// settled gives all the results of an operation on these types. The order at
// each level can make a result less likely, so deep types need many more runs.
func settled(f func() string, types ...cty.Type) string {
	runs := leastSeen
	for range levels(cty.Tuple(types)) {
		runs *= orderChance
	}
	seen := map[string]int{}
	for range runs {
		seen[attempt(f)]++
	}
	for result, n := range seen {
		// Then a different result can be missing too.
		if n < leastSeen/4 {
			panic(fmt.Sprintf("%v: the result %s came only %d times in %d runs", types, result, n, runs))
		}
	}
	return strings.Join(slices.Sorted(maps.Keys(seen)), " or ")
}

// errorText gives the path and the text of an error.
func errorText(err error) string {
	path := ""
	var at cty.PathError
	if errors.As(err, &at) {
		path = pathText(at.Path)
	}
	return "at " + path + ": " + err.Error()
}

// conformText is errorText with "any" for the key of any element. The type of
// that key in a set is different in Blood.
func conformText(err error) string {
	var at cty.PathError
	if !errors.As(err, &at) {
		return errorText(err)
	}
	steps := make([]string, 0, len(at.Path))
	for _, step := range at.Path {
		if index, ok := step.(cty.IndexStep); ok && !index.Key.IsKnown() {
			steps = append(steps, "any")
			continue
		}
		steps = append(steps, pathText(cty.Path{step}))
	}
	return "at " + strings.Join(steps, ";") + ": " + err.Error()
}

func converted(v cty.Value, err error) string {
	if err != nil {
		return errorText(err)
	}
	return programFor(v)
}

func unified(tys []cty.Type, unify func([]cty.Type) (cty.Type, []convert.Conversion)) string {
	t, convs := unify(tys)
	if t == cty.NilType {
		return "none"
	}
	var b strings.Builder
	b.WriteString(programForType(t) + " ")
	for _, conv := range convs {
		if conv == nil {
			b.WriteString("-")
		} else {
			b.WriteString("+")
		}
	}
	return b.String()
}

// unifiedValues converts each value to the unified type of all of them.
func unifiedValues(values []cty.Value, unify func([]cty.Type) (cty.Type, []convert.Conversion)) string {
	tys := make([]cty.Type, 0, len(values))
	for _, v := range values {
		tys = append(tys, v.Type())
	}
	all := make([]string, 0, len(values))
	for i, v := range values {
		all = append(all, settled(func() string {
			_, convs := unify(tys)
			switch {
			case convs == nil:
				return "none"
			case convs[i] == nil:
				return "same"
			}
			return converted(convs[i](v))
		}, tys...))
	}
	if all[0] == "none" {
		return "none"
	}
	return strings.Join(all, " ; ")
}

// manyValues gives the programs of values that show each rule for a type.
func manyValues(rnd *rand.Rand, t cty.Type) []string {
	p := programForType(t)
	all := []string{p + " null", p + " unknown", p + " notnull", p + " null mark/a", p + " notnull mark/a"}
	if t.IsCollectionType() {
		empty := " emptylist"
		switch {
		case t.IsMapType():
			empty = " emptymap"
		case t.IsSetType():
			empty = " emptyset"
		}
		all = append(all, programForType(t.ElementType())+empty)
		all = append(all, p+" unknown len>=1", p+" notnull len>=2 len<=3", p+" notnull len>=2 len<=2 mark/b")
	}
	for range 3 {
		all = append(all, conversionValue(rnd, t))
	}
	return append(all, withMarks(rnd, conversionValue(rnd, t)))
}

// conversionValue gives a program for a random value of the type. Its strings
// are often the text of a number or a bool.
func conversionValue(rnd *rand.Rand, t cty.Type) string {
	switch rnd.Intn(14) {
	case 0:
		return programForType(t) + " null"
	case 1:
		return programForType(t) + " unknown"
	}
	some := func() (string, int) {
		n := 1 + rnd.Intn(3)
		var b strings.Builder
		for range n {
			b.WriteString(conversionValue(rnd, t.ElementType()) + " ")
		}
		return b.String(), n
	}
	switch {
	case t == cty.String:
		return []string{"s:1", "s:true", "s:0", "s:x", "s:1.50", "s:1"}[rnd.Intn(6)]
	case t == cty.Number:
		return []string{"n:0", "n:1", "n:1.5", "n:1e21"}[rnd.Intn(4)]
	case t == cty.Bool || t == cty.DynamicPseudoType:
		return randomValue(rnd, t)
	case t.IsListType():
		elems, n := some()
		return fmt.Sprintf("%s[%d]", elems, n)
	case t.IsSetType():
		elems, n := some()
		return fmt.Sprintf("%s#%d", elems, n)
	case t.IsMapType():
		elems, n := some()
		return elems + []string{"{a}", "{a,b}", "{a,b,c}"}[n-1]
	}
	var b strings.Builder
	if t.IsTupleType() {
		for _, e := range t.TupleElementTypes() {
			b.WriteString(conversionValue(rnd, e) + " ")
		}
		return fmt.Sprintf("%s(%d)", b.String(), t.Length())
	}
	keys := slices.Sorted(maps.Keys(t.AttributeTypes()))
	for _, name := range keys {
		b.WriteString(conversionValue(rnd, t.AttributeType(name)) + " ")
	}
	return b.String() + "<" + strings.Join(keys, ",") + ">"
}

// relatedType gives a program for a type that a value of the type can often
// convert to.
func relatedType(rnd *rand.Rand, t cty.Type) string {
	if rnd.Intn(12) == 0 {
		return "dynamic"
	}
	if t.IsPrimitiveType() || t == cty.DynamicPseudoType {
		return []string{"string", "string", programForType(t), "number", "bool"}[rnd.Intn(5)]
	}
	if t.IsCollectionType() {
		e := relatedType(rnd, t.ElementType())
		if t.IsMapType() {
			return e + []string{" map", " map", " " + relatedType(rnd, t.ElementType()) + " object/a,b?", " object/a?"}[rnd.Intn(4)]
		}
		return e + []string{" list", " set"}[rnd.Intn(2)]
	}
	if t.IsTupleType() {
		if t.Length() == 0 || rnd.Intn(2) == 0 {
			return []string{"dynamic", "string", "dynamic list", "string map"}[rnd.Intn(4)] + []string{" list", " set"}[rnd.Intn(2)]
		}
		var b strings.Builder
		for _, e := range t.TupleElementTypes() {
			b.WriteString(relatedType(rnd, e) + " ")
		}
		return fmt.Sprintf("%stuple/%d", b.String(), t.Length())
	}
	if rnd.Intn(3) == 0 {
		return []string{"dynamic", "string", "dynamic list", "string map"}[rnd.Intn(4)] + " map"
	}
	var b strings.Builder
	var keys []string
	for _, name := range []string{"a", "b", "c"} {
		switch {
		case t.HasAttribute(name) && rnd.Intn(5) != 0:
			b.WriteString(relatedType(rnd, t.AttributeType(name)) + " ")
			keys = append(keys, name+[]string{"", "?"}[rnd.Intn(2)])
		case name == "c" && rnd.Intn(2) == 0:
			b.WriteString([]string{"string", "string object/x?"}[rnd.Intn(2)] + " ")
			keys = append(keys, "c?")
		}
	}
	return b.String() + "object/" + strings.Join(keys, ",")
}

func conversions(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	types := []string{
		"string", "number", "bool", "dynamic", "string list", "number list", "bool list", "dynamic list", "string set", "number set", "dynamic set", "string map", "number map", "bool map", "dynamic map",
		"tuple/0", "string tuple/1", "number tuple/1", "dynamic tuple/1", "string number tuple/2", "number bool tuple/2", "number number tuple/2", "string dynamic tuple/2",
		"object/", "string object/a", "number object/a", "dynamic object/a", "string object/a?", "string number object/a,b", "number bool object/a,b", "string number object/a,b?", "bool object/b",
		"string string string object/x,y,z", "string string object/x,\"y",
		"string list list", "number list set", "number set list", "dynamic list list", "number map map", "string object/a list", "number object/a map", "number tuple/1 list", "number tuple/1 string tuple/1 tuple/2",
		"number object/a string object/a tuple/2", "string object/a? list", "string object/a? object/b?", "number tuple/1 object/a", "string list object/a", "dynamic list map", "string map string object/a,b? tuple/1",
	}

	rnd := rand.New(rand.NewSource(6))
	find := func(a, b string) {
		ta, tb := typeOf(a), typeOf(b)
		line("find", a, b,
			strconv.FormatBool(convert.GetConversion(ta, tb) != nil), strconv.FormatBool(convert.GetConversionUnsafe(ta, tb) != nil),
			settled(func() string { return convert.MismatchMessage(ta, tb) }, ta, tb))
		line("conform", a, b, settled(func() string {
			var all []string
			for _, err := range ta.TestConformance(tb) {
				all = append(all, conformText(err))
			}
			// The errors about one object come in a random order.
			slices.Sort(all)
			return cmp.Or(strings.Join(all, " ; "), "none")
		}, ta, tb))
	}
	rows := 0
	change := func(p, t string) {
		v, want := valueOf(p), typeOf(t)
		result := settled(func() string { return converted(convert.Convert(v, want)) }, v.Type(), want)
		// The safe conversion almost always gives the same result.
		safeResult := "none"
		if safe := convert.GetConversion(v.Type(), want); safe != nil {
			if safeResult = settled(func() string { return converted(safe(v)) }, v.Type(), want); safeResult == result {
				safeResult = "same"
			}
		}
		line("convert", p, t, result, safeResult)
		// A sample of the values also goes through a conversion that was made before
		// the type of the value was known.
		if rows++; rows%15 == 0 {
			late := convert.GetConversionUnsafe(cty.DynamicPseudoType, want)
			// Go panics for a null or unknown value that does not fit a tuple type.
			if result := settled(func() string { return converted(late(v)) }, v.Type(), want); result != failed {
				line("late", p, t, result)
			}
		}
	}
	unify := func(programs ...string) {
		tys := make([]cty.Type, 0, len(programs))
		for _, p := range programs {
			tys = append(tys, typeOf(p))
		}
		line("unify", strings.Join(programs, " ; "),
			settled(func() string { return unified(tys, convert.Unify) }, tys...), settled(func() string { return unified(tys, convert.UnifyUnsafe) }, tys...))
	}
	unifyValues := func(programs ...string) {
		values := make([]cty.Value, 0, len(programs))
		structures, collections, dynamic := false, false, false
		for _, p := range programs {
			v := valueOf(p)
			values = append(values, v)
			structures = structures || v.Type().IsTupleType() || v.Type().IsObjectType()
			collections = collections || v.Type().IsCollectionType()
			dynamic = dynamic || v.Type().HasDynamicTypes()
		}
		// If tuples become lists first, or objects maps, Go converts the original
		// value again and not the list or map. That can fail or panic, mostly with
		// dynamic types. The README describes this difference, so leave it out.
		if structures && collections && dynamic {
			return
		}
		safe := unifiedValues(values, convert.Unify)
		loose := unifiedValues(values, convert.UnifyUnsafe)
		if structures && collections && strings.Contains(safe+loose, failed) {
			return
		}
		line("apply", strings.Join(programs, " ; "), safe, loose)
	}

	var values []string
	for _, t := range types {
		// A value does not have a type with optional attributes.
		if !strings.Contains(t, "?") {
			values = append(values, manyValues(rnd, typeOf(t))...)
		}
	}
	for _, a := range types {
		for _, b := range types {
			find(a, b)
			unify(a, b)
		}
	}
	values = append(values, []string{
		"s:", "s:TRUE", "s:False", "s:1e3", "s:0x10", "s:-1.50", "n:1e40", "n:-0", "n:inf", "n:0.1", "s:abc s:12 [2]", "s:12 s:abc <a,b>", "s:x mark/a [1]", "string null mark/a <a>", "string null mark/a s:x [2]",
		"s:x mark/a s:x mark/b [2] mark/c", "s:1 s:1.0 s:1.00 [3]", "s:1 string unknown [2]", "n:1 number unknown #2", "string unknown #1", "string unknown string unknown #2", "n:1 s:x true (3)",
		"n:1 (1) s:x (1) (2)", "n:1 [1] s:x [1] (2)", "n:1 [1] true [1] <a,b>", "n:1 <a> s:x <b> (2)", "s:x number unknown (2)", "dynamic unknown s:x (2)", "dynamic unknown dynamic unknown (2)", "dynamic null n:1 (2)",
		"n:1 (1) string emptylist (2)", "number tuple/1 notnull (1)", "s:x n:1 {a} <a,b>", "n:1 {a} s:x {b} <a,b>", "s:x <a> s:y <a> [2]", "s:x s:y {b,c}", "string object/a list null", "s:x string null {a,b}",
	}...)
	for _, p := range values {
		for i, t := range types {
			// A sample of the pairs, to keep the file small, but each one that has a
			// conversion.
			if convert.GetConversionUnsafe(valueOf(p).Type(), typeOf(t)) != nil || (i+len(p))%13 == 0 {
				change(p, t)
			}
		}
	}
	for range 900 {
		t := typeOf(randomSetType(rnd, 3))
		to := relatedType(rnd, t)
		find(programForType(t), to)
		p := conversionValue(rnd, t)
		change(p, to)
		change(withMarks(rnd, conversionValue(rnd, t)), to)
		q := conversionValue(rnd, typeOf(strings.ReplaceAll(to, "?", "")))
		unifyValues(p, q)
		unify(programForType(t), to, programForType(valueOf(q).Type()))
	}

	// Null and unknown parts can have optional attributes in their types.
	for _, inner := range []string{"string object/a?", "string object/a? list", "string object/a? map", "string object/a? set", "string object/a? tuple/1", "string object/a? object/x"} {
		for _, state := range []string{" unknown", " null"} {
			for _, around := range []string{"", " [1]", " {x}", " (1)", " <x>", " #1", " n:1 (2)", " n:1 <x,y>", " " + inner + " null (2)", " " + inner + " null <x,y>"} {
				for _, t := range []string{
					"dynamic", "dynamic list", "dynamic map", "dynamic set", "dynamic tuple/1", "dynamic object/x", "dynamic object/x?", "dynamic list list", "dynamic map map", "dynamic list map", "dynamic map list",
					"dynamic set list", "dynamic list set", "dynamic object/a list", "dynamic object/a map", "dynamic object/x list", "dynamic object/x map", "dynamic object/a? list", inner + " list", inner + " map", inner + " tuple/1", inner + " object/x",
				} {
					if convert.GetConversionUnsafe(valueOf(inner+state+around).Type(), typeOf(t)) != nil {
						change(inner+state+around, t)
					}
				}
			}
		}
	}

	unify()
	for _, group := range [][]string{
		{"number", "string", "bool"},
		{"number", "bool", "dynamic"},
		{"dynamic", "dynamic"},
		{"string list", "number set", "bool tuple/1"},
		{"number tuple/1", "string list", "bool tuple/1"},
		{"number tuple/1", "bool list", "dynamic"},
		{"number object/a", "string map", "bool object/b"},
		{"number object/a", "string map", "tuple/0"},
		{"number object/a", "string object/a", "bool object/a"},
		{"number number object/a,b", "string object/a", "bool object/c"},
		{"string number tuple/2", "number string tuple/2", "bool tuple/1"},
		{"number list", "number set", "string set", "string list"},
		{"number list set", "string set list", "number tuple/1 tuple/1"},
		{"bool list", "string list", "number list", "bool list"},
		{"tuple/0", "string list"},
		{"object/", "string map"},
		{"tuple/0", "tuple/0"},
		{"tuple/0", "string tuple/1"},
	} {
		unify(group...)
	}
	for _, group := range [][]string{
		{"n:1 (1)", "s:x [1]"},
		{"n:1 s:x (2)", "true [1]"},
		{"n:1 <a>", "s:x {a}", "true <b>"},
		{"n:1 <a> n:2 <b> (2)", "s:x {a} [1]"},
		{"number tuple/1 notnull", "s:x [1]"},
		{"number number tuple/2 unknown", "s:x [1]"},
		{"number tuple/1 null", "s:x [1]"},
		{"n:1 (1) mark/a", "s:x [1]"},
		{"n:1 mark/a (1)", "s:x [1]"},
		{"number object/a notnull", "s:x {a}"},
		{"n:1", "s:x", "true", "number unknown", "bool null"},
		{"n:1", "dynamic unknown"},
		{"n:1 [1]", "dynamic unknown"},
		{"n:1 (1) true (1) (2)", "s:x [1] [1]"},
		{"n:1 s:x <a,b> n:2 <a> (2)", "true {a} [1]"},
	} {
		unifyValues(group...)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

package main

import (
	"math/rand"
	"slices"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// collections writes the calls of the functions for lists, maps, sequences and
// sets.
func collections(path string) error {
	rows, err := newStdlibRows(path)
	if err != nil {
		return err
	}
	rnd := rand.New(rand.NewSource(21))
	// Random arguments can come twice.
	seen := map[string]bool{}
	call := func(name string, f function.Function, programs ...string) {
		key := name + "\t" + strings.Join(programs, "\t")
		// The order that Go gives to tuples with 0 and with -0 in a set is not
		// consistent, so it depends on the algorithm of the sort.
		if name == "setproduct" && strings.Contains(key, "n:-0") {
			return
		}
		if !seen[key] {
			seen[key] = true
			rows.call(name, f, programs...)
		}
	}
	pick := func(all []string) string { return all[rnd.Intn(len(all))] }

	special := []string{
		"dynamic unknown", "dynamic null", "dynamic unknown mark/a", "s:x", "n:1", "string unknown", "string null",
	}
	lists := []string{
		"string emptylist", "dynamic emptylist", "s:a s:b s:a s: [4]", "s:a mark/a s:b mark/b s:a [3] mark/c", "n:1 n:2 n:3 n:2 n:1 [5]",
		"s:a string unknown s:b [3]", "s: string null s:a string null [4]", "string list null", "string list unknown", "string list notnull",
		"string list unknown mark/a", "string list notnull len>=1 len<=3", "dynamic unknown [1]", "s:1 s:2 s:01 [3]", "true false true [3]",
		"s:a n:1 (2) s:b n:1 (2) s:a n:1 (2) [3]", "s:x s:y [2] s:x [1] string emptylist s:x [1] [4]", "s:a string unknown mark/a [2] mark/b",
		"string emptylist mark/a", "s:x <a> string unknown <a> s:x <a> [3]", "s:x string unknown [2] s:x [1] [2]", "string null string null [2]",
		"n:0 n:-0 n:0 [3]", "n:0.1 n:0.10000000000000000000001 n:0.1 [3]",
	}
	sequences := slices.Concat(lists, []string{
		"(0)", "(0) mark/a", "s:a n:1 true (3)", "s:a s:b mark/a n:1 (3) mark/b", "s:a string unknown (2)", "s:a dynamic unknown (2)",
		"s:a dynamic null (2)", "string number tuple/2 unknown", "string number tuple/2 null", "string number tuple/2 notnull mark/a",
		"s:a s:b n:1 (2) s:c [1] (3)", "s:a s:b [1] mark/a (0) s:c mark/b [1] mark/c (4)", "s:a string list unknown mark/a (2) mark/b",
		"s:a string emptylist string list null (3)", "s:1 n:2 (2)", "true n:2 (2)", "s:x <a> s:y (2)", "s:a dynamic unknown mark/a (2)",
		"s:a n:1 #1 {k} (2)", "n:1 n:2 #2 s:x (2)", "string unknown s:y #2 s:x (2)", "string unknown #1 s:x (2)",
	})
	groups := []string{
		"string emptyset", "dynamic emptyset", "s:a s:b #2", "s:b s:c #2", "n:1 n:2 #2", "s:1 s:2 #2", "s:1 #1 mark/a", "s:a string unknown #2",
		"string unknown #1", "string set unknown", "string set null", "string set unknown mark/b", "string set notnull len>=1 len<=2", "dynamic unknown #1",
		"s:x <a> s:y <a> #2", "n:1 <a> #1", "s:a [1] s:a s:b [2] #2", "s:a s:b string null #3", "number set notnull len<=2", "n:1 true (2) #1", "n:0 n:-0 #2", "n:-0 n:1 #2",
	}
	keyed := []string{
		"string emptymap", "dynamic emptymap", "s:x s:y {a,b}", "s:x mark/a s:y {b,c} mark/b", "n:1 n:2 {a,c}", "s:x string unknown {a,b}",
		"string map unknown", "string map null", "string map unknown mark/a", "string map notnull len>=1", "s:x string null {b,a}", "s:x {a} s:y {b} {c,a}",
		"<>", "<> mark/a", "s:x n:1 <b,a>", "s:x mark/a n:1 <b,a> mark/b", "s:x number unknown <a,b>", "string number object/a,b unknown",
		"string number object/a,b null", "string number object/a,b unknown mark/a", "dynamic unknown <a>", "s:x dynamic null <a,b>", "s:x <a>", "s:y <a>",
	}
	all := slices.Concat(sequences, groups, keyed, special)
	indexes := []string{
		"n:0", "n:1", "n:2", "n:3", "n:-1", "n:-0", "n:-4", "n:7", "n:1.5", "n:9223372036854775807", "n:9223372036854775808", "n:-9223372036854775808", "n:1e400",
		"n:inf", "n:1 mark/k", "number unknown", "number unknown mark/k", "number null", "dynamic unknown", "dynamic null", "s:a", "s:1", "true",
	}
	names := []string{
		"s:a", "s:b", "s:z", "s:", "s:a mark/k", "string unknown", "string unknown mark/k", "string null", "dynamic unknown", "n:1", "s:1",
	}
	elements := slices.Concat(names, indexes, []string{
		"s:x <a>", "string unknown <a>", "s:a [1]", "s:a s:b [2]", "string emptylist", "s:x mark/a [1]", "s:a n:1 (2)", "number null", "n:1 <a>",
	})

	for name, f := range ordered(map[string]function.Function{
		"length": stdlib.LengthFunc, "flatten": stdlib.FlattenFunc, "keys": stdlib.KeysFunc, "values": stdlib.ValuesFunc,
		"reverse": stdlib.ReverseListFunc, "distinct": stdlib.DistinctFunc, "compact": stdlib.CompactFunc,
	}) {
		for _, v := range all {
			call(name, f, v)
		}
		call(name, f)
		call(name, f, "s:a [1]", "s:a [1]")
	}
	for name, f := range ordered(map[string]function.Function{
		"hasindex": stdlib.HasIndexFunc, "index": stdlib.IndexFunc,
	}) {
		for _, v := range all {
			for range 7 {
				call(name, f, v, pick(elements))
			}
		}
	}
	for _, v := range slices.Concat(sequences, groups[:3], keyed[:3], special) {
		for _, i := range indexes {
			if rnd.Intn(3) > 0 {
				call("element", stdlib.ElementFunc, v, i)
			}
			if rnd.Intn(3) > 0 {
				call("chunklist", stdlib.ChunklistFunc, v, i)
			}
		}
		for range 14 {
			call("slice", stdlib.SliceFunc, v, pick(indexes), pick(indexes))
			call("slice", stdlib.SliceFunc, v, pick(indexes[:4]), pick(indexes[:4]))
		}
	}
	for _, v := range all {
		for range 7 {
			call("contains", stdlib.ContainsFunc, v, pick(elements))
			call("sethaselement", stdlib.SetHasElementFunc, v, pick(elements))
		}
	}
	for _, v := range groups {
		for _, e := range elements {
			call("sethaselement", stdlib.SetHasElementFunc, v, e)
		}
	}
	for _, v := range slices.Concat(keyed, sequences[:4], groups[:2], special) {
		for _, k := range names {
			call("lookup", stdlib.LookupFunc, v, k, pick(elements))
			call("lookup", stdlib.LookupFunc, v, k, pick(all))
		}
	}
	keyLists := []string{
		"s:a s:b [2]", "s:b s:a s:b [3]", "s:a mark/x s:b [2] mark/y", "s:a string unknown [2]", "s:a string null [2]", "string emptylist", "s:a s:b s:c s:d [4]",
		"string list unknown", "string list null", "string list unknown mark/x", "n:1 [1]", "s:a s:b (2)", "s:a [1]", "s:c s:b s:a [3]", "dynamic unknown",
		"s:a string unknown mark/x [2]", "x:65cc81 x:c3a9 [2]", "string emptylist mark/x",
	}
	for _, k := range keyLists {
		for _, v := range slices.Concat(sequences, keyed[:3], groups[:1], special) {
			call("zipmap", stdlib.ZipmapFunc, k, v)
		}
	}

	// The variadic functions get random arguments, mostly of the right kind.
	some := func(good []string) []string {
		var programs []string
		for range 1 + rnd.Intn(4) {
			if rnd.Intn(12) == 0 {
				programs = append(programs, pick(all))
				continue
			}
			programs = append(programs, pick(good))
		}
		return programs
	}
	plain := func(good []string) []string {
		return slices.DeleteFunc(slices.Clone(good), func(p string) bool {
			return strings.Contains(p, "null") || strings.Contains(p, "unknown") || strings.Contains(p, "dynamic")
		})
	}
	for name, v := range ordered(map[string]struct {
		f    function.Function
		good []string
	}{
		"coalescelist":           {stdlib.CoalesceListFunc, slices.Concat(sequences, []string{"string emptylist", "(0)", "string list null", "string emptylist mark/a"})},
		"concat":                 {stdlib.ConcatFunc, sequences},
		"merge":                  {stdlib.MergeFunc, keyed},
		"setproduct":             {stdlib.SetProductFunc, slices.Concat(sequences, groups)},
		"setunion":               {stdlib.SetUnionFunc, groups},
		"setintersection":        {stdlib.SetIntersectionFunc, groups},
		"setsymmetricdifference": {stdlib.SetSymmetricDifferenceFunc, groups},
		"setsubtract":            {stdlib.SetSubtractFunc, groups},
	}) {
		call(name, v.f)
		for _, one := range v.good {
			call(name, v.f, one)
			call(name, v.f, one, one)
		}
		for range 300 {
			call(name, v.f, some(v.good)...)
			call(name, v.f, some(plain(v.good))...)
		}
	}

	// The element types of these arguments unify to the dynamic type.
	for _, programs := range [][]string{
		{"dynamic emptylist", "s:a n:1 (2) [1]", "string emptylist"},
		{"string emptylist mark/a", "dynamic unknown [1]", "s:a n:1 (2) [1]"},
		{"string emptylist", "dynamic emptylist", "s:a n:1 (2) [1] mark/a", "string emptylist mark/b"},
	} {
		call("concat", stdlib.ConcatFunc, programs...)
	}
	for name, f := range ordered(map[string]function.Function{
		"setunion": stdlib.SetUnionFunc, "setintersection": stdlib.SetIntersectionFunc, "setsymmetricdifference": stdlib.SetSymmetricDifferenceFunc,
	}) {
		for _, programs := range [][]string{
			{"s:a #1", "n:1 true (2) #1", "dynamic unknown #1"},
			{"s:a #1", "dynamic unknown #1", "n:1 true (2) #1"},
			{"dynamic unknown #1", "s:a #1", "n:1 true (2) #1"},
			{"s:a #1", "s:b #1", "n:1 true (2) #1", "dynamic unknown #1"},
			{"s:a #1", "s:b #1", "dynamic unknown #1"},
			{"string emptyset", "n:1 true (2) #1", "dynamic unknown #1"},
			{"dynamic emptyset", "n:1 true (2) #1", "dynamic unknown #1"},
		} {
			call(name, f, programs...)
		}
	}
	for _, programs := range [][]string{{"s:a #1", "dynamic unknown #1"}, {"dynamic unknown #1", "s:a #1"}} {
		call("setsubtract", stdlib.SetSubtractFunc, programs...)
	}

	numbers := []string{
		"n:0", "n:1", "n:5", "n:-3", "n:0.5", "n:-0.5", "n:0.1", "n:2", "n:-1", "n:1024", "n:1025", "n:inf", "n:-inf", "n:1e300", "n:1e-300", "n:5 mark/a",
	}
	call("range", stdlib.RangeFunc)
	for _, a := range slices.Concat(numbers, special, []string{"number unknown", "number null"}) {
		call("range", stdlib.RangeFunc, a)
	}
	for range 500 {
		var programs []string
		for range 2 + rnd.Intn(2) {
			programs = append(programs, pick(numbers))
		}
		if rnd.Intn(12) == 0 {
			programs[rnd.Intn(len(programs))] = pick(slices.Concat(special, []string{"number unknown", "number null"}))
		}
		call("range", stdlib.RangeFunc, programs...)
	}
	call("range", stdlib.RangeFunc, "n:1", "n:2", "n:3", "n:4")
	return rows.close()
}

// canBeEmpty says if one of the values is an unknown collection that can be empty.
func canBeEmpty(args []cty.Value) bool {
	return slices.ContainsFunc(args, func(v cty.Value) bool {
		v, _ = v.Unmark()
		return !v.IsKnown() && v.Type().IsCollectionType() && v.Range().LengthLowerBound() == 0
	})
}

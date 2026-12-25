package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/zclconf/go-cty/cty"
)

// Go visits the attributes of objects and the elements of maps in a random
// order, and that order can change the result of Equals. Some results are rare:
// each level of nesting can make one eight times less likely.

const (
	// leastEqualRuns is how often equalResults compares each pair of values.
	leastEqualRuns = 200
	// mostEqualRuns stops equalResults if a result that possibleEqual expects
	// never comes.
	mostEqualRuns = 50_000_000
)

// equalResults gives the programs of all the results that Equals can give for
// two values, with "|" between them. Each one comes from a run of Equals.
// possibleEqual only says when no other result is left.
func equalResults(a, b cty.Value) string {
	plainA, _ := a.UnmarkDeep()
	plainB, _ := b.UnmarkDeep()
	possible := possibleEqual(plainA, plainB)
	// The marks are the same for each order.
	seen := map[string]string{}
	for run := 0; run < leastEqualRuns || len(seen) < len(possible); run++ {
		if run == mostEqualRuns {
			panic(fmt.Sprintf("%s and %s: want the results %v, got %v", programFor(a), programFor(b), possible, seen))
		}
		got := a.Equals(b)
		plain, _ := got.Unmark()
		result := programFor(plain)
		if !possible[result] {
			panic(fmt.Sprintf("%s and %s: the result %s is not in %v", programFor(a), programFor(b), result, possible))
		}
		seen[result] = programFor(got)
	}
	return strings.Join(slices.Sorted(maps.Values(seen)), "|")
}

// possibleEqual gives the programs of the results that Equals can give for two
// values without marks, for each order of attributes and map elements.
func possibleEqual(a, b cty.Value) map[string]bool {
	yes, no := programFor(cty.True), programFor(cty.False)
	once := func() map[string]bool { return map[string]bool{programFor(a.Equals(b)): true} }
	if !a.IsKnown() || !b.IsKnown() || a.IsNull() || b.IsNull() || !a.Type().Equals(b.Type()) || !a.HasWhollyKnownType() || !b.HasWhollyKnownType() {
		return once()
	}
	t := a.Type()
	ordered := t.IsListType() || t.IsTupleType()
	if !ordered && !t.IsMapType() && !t.IsObjectType() || a.LengthInt() != b.LengthInt() {
		return once()
	}
	all := map[string]bool{}
	canBeEqual := true
	for key, x := range a.Elements() {
		pair := map[string]bool{no: true}
		switch {
		case t.IsObjectType():
			pair = possibleEqual(x, b.GetAttr(key.AsString()))
		case b.HasIndex(key).True():
			pair = possibleEqual(x, b.Index(key))
		}
		// The first pair that is not equal decides, and without a fixed order
		// each pair can be the first one.
		for result := range pair {
			if result != yes {
				all[result] = true
			}
		}
		if !pair[yes] {
			canBeEqual = false
			if ordered {
				break
			}
		}
	}
	if canBeEqual {
		all[yes] = true
	}
	return all
}

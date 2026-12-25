package main

import (
	"bufio"
	"cmp"
	"encoding/hex"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
)

// The rows of sets.tsv hold the programs that containers.go describes. The word
// "#N" takes N elements and pushes a set.

// randomSetElement gives a program for a random value of the type. It has more
// different numbers and strings than randomValue, because the order of a set
// depends on their text.
func randomSetElement(rnd *rand.Rand, t cty.Type) string {
	some := func() (string, int) {
		n := 1 + rnd.Intn(3)
		var b strings.Builder
		for range n {
			b.WriteString(randomSetElement(rnd, t.ElementType()) + " ")
		}
		return b.String(), n
	}
	switch rnd.Intn(14) {
	case 0:
		return programForType(t) + " null"
	case 1:
		return programForType(t) + " unknown"
	}
	switch {
	case t == cty.String:
		words := []string{"s:", "s:a", "s:B", "s:\"", "s:\\", "s:~", "s:\u00e9", "x:0a", "x:07", "x:c2a0", "x:e280a8", "x:f09f9880", "s:ab", "s:a;"}
		return words[rnd.Intn(len(words))]
	case t == cty.Number:
		words := []string{
			"n:0", "n:-0", "n:1", "n:-1", "n:10", "n:9", "n:1.5", "n:0.1", "n:1e10", "n:12345678901", "n:12345678902", "n:1e-7", "n:0.00012", "n:1e40",
			"n:inf", "n:-inf", "n:1.00000000001", "n:1.00000000002",
		}
		return words[rnd.Intn(len(words))]
	case t == cty.Bool || t == cty.DynamicPseudoType:
		return randomValue(rnd, t)
	case t.IsSetType():
		if rnd.Intn(6) == 0 {
			return programForType(t.ElementType()) + " emptyset"
		}
		elems, n := some()
		return fmt.Sprintf("%s#%d", elems, n)
	case t.IsListType():
		if rnd.Intn(6) == 0 {
			return programForType(t.ElementType()) + " emptylist"
		}
		elems, n := some()
		return fmt.Sprintf("%s[%d]", elems, n)
	case t.IsMapType():
		if rnd.Intn(6) == 0 {
			return programForType(t.ElementType()) + " emptymap"
		}
		elems, n := some()
		return elems + []string{"{b}", "{\",a}", "{b,\\,a}"}[n-1]
	case t.IsTupleType():
		return randomSetElement(rnd, t.TupleElementType(0)) + " " + randomSetElement(rnd, t.TupleElementType(1)) + " (2)"
	default:
		return randomSetElement(rnd, t.AttributeType("a")) + " " + randomSetElement(rnd, t.AttributeType("b")) + " <a,b>"
	}
}

// randomSetType gives a program that builds a type, often with a set in it.
func randomSetType(rnd *rand.Rand, depth int) string {
	if depth == 0 || rnd.Intn(6) == 0 {
		return []string{"string", "string", "number", "number", "bool", "dynamic"}[rnd.Intn(6)]
	}
	inner := func() string { return randomSetType(rnd, depth-1) }
	switch rnd.Intn(6) {
	case 0:
		return inner() + " list"
	case 1:
		return inner() + " map"
	case 2:
		return inner() + " " + inner() + " tuple/2"
	case 3:
		return inner() + " " + inner() + " object/a,b"
	default:
		return inner() + " set"
	}
}

func valueSetText(s cty.ValueSet) string { return programFor(cty.SetValFromValueSet(s)) }

func sets(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	types := []string{
		"string set", "number set", "dynamic set", "string set set", "string list set", "string set list", "string list", "string set map", "string set tuple/1",
		"string set object/a", "string object/a? set", "string object/a set",
	}
	for _, a := range types {
		ta := typeOf(a)
		line("type", a, programForType(ta), ta.FriendlyName(), ta.FriendlyNameForConstraint())
		for _, b := range types {
			line("sametype", a, b, strconv.FormatBool(ta.Equals(typeOf(b))))
		}
	}

	value := func(p string) { line("value", p, attempt(func() string { return programFor(valueOf(p)) })) }
	equal := func(a, b string) {
		va, vb := valueOf(a), valueOf(b)
		// As in containers.tsv, the row lists each result that Go gives.
		seen := map[string]bool{}
		for range 20 {
			seen[programFor(va.Equals(vb))] = true
		}
		line("equal", a, b, strings.Join(slices.Sorted(maps.Keys(seen)), "|"), strconv.FormatBool(va.RawEquals(vb)))
	}
	read := func(p string) {
		v := valueOf(p)
		line("length", p, attempt(func() string { return programFor(v.Length()) }), attempt(func() string { return strconv.Itoa(v.LengthInt()) }))
		line("elements", p, attempt(func() string {
			var all []string
			for key, e := range v.Elements() {
				all = append(all, programFor(key), programFor(e))
			}
			return cmp.Or(strings.Join(all, " "), "none")
		}))
		line("whole", p, strconv.FormatBool(v.IsWhollyKnown()))
	}
	marked := func(p string) {
		v := valueOf(p)
		unmarked, all := v.UnmarkDeep()
		_, paths := v.UnmarkDeepWithPaths()
		shallow, own := v.Unmark()
		line("unmark", p, programFor(shallow), strings.Join(sortedMarks(own), ","), programFor(unmarked), strings.Join(sortedMarks(all), ","), pathMarksText(paths))
		line("restore", p, strconv.FormatBool(unmarked.MarkWithPaths(paths).RawEquals(v)))
		line("marked", p, strconv.FormatBool(v.IsMarked()), strconv.FormatBool(v.ContainsMarked()))
		line("rewrite", p, "a-drop,b-expand", rewrite(v, "a-drop,b-expand"))
	}
	element := func(p, e string) {
		line("element", p, e, attempt(func() string { return programFor(valueOf(p).HasElement(valueOf(e))) }))
	}
	combine := func(a, b string) {
		va, _ := valueOf(a).UnmarkDeep()
		vb, _ := valueOf(b).UnmarkDeep()
		x, y := va.AsValueSet(), vb.AsValueSet()
		line("combine", programFor(va), programFor(vb), valueSetText(x.Union(y)), valueSetText(x.Intersection(y)), valueSetText(x.Subtract(y)), valueSetText(x.SymmetricDifference(y)))
		// The same with single changes of a set.
		added, removed := x.Copy(), x.Copy()
		found := 0
		for _, e := range y.Values() {
			if x.Has(e) {
				found++
			}
			added.Add(e)
			removed.Remove(e)
		}
		line("change", programFor(va), programFor(vb), valueSetText(added), valueSetText(removed), strconv.Itoa(found))
	}

	values := []string{
		"string emptyset", "number emptyset", "dynamic emptyset", "s:a #1", "s:b s:a s:b #3", "n:10 n:9 n:-1 n:9 #4", "true false true #3", "string null s:z #2",
		"string null string null #2", "string unknown #1", "string unknown string unknown #2", "string unknown string null s:b s:a #4", "s:a string unknown #2",
		"dynamic unknown #1", "dynamic null #1", "dynamic unknown dynamic null dynamic unknown #3", "dynamic unknown s:a #2", "s:a dynamic null #2",
		"bool notnull bool unknown true #3", "n:0 n:-0 #2", "n:-0 n:0 #2", "n:0 #1", "n:-0 #1", "n:1.0 n:1 #2",
		"s:a mark/a s:b #2", "s:a #1 mark/a", "s:a mark/a s:a mark/b #2", "s:a mark/a #1 mark/b", "s:a mark/a [1] s:b [1] mark/b #2",
		"string set null", "string set unknown", "string set null mark/a", "string set unknown mark/a", "number set unknown", "dynamic set unknown", "dynamic unknown", "dynamic null",
		"s:a #1 s:b s:a #2 #2", "s:a s:b #2 s:b s:a #2 #2", "string emptyset #1", "string unknown #1 s:a #1 #2", "string set unknown #1",
		"s:a #1 <a>", "string unknown #1 <a>", "s:a #1 (1)", "s:a #1 [1]", "s:a #1 {k}", "dynamic unknown (1) #1", "dynamic unknown (1) dynamic null (1) #2", "string unknown (1) #1",
		"s:a (1) s:b (1) #2", "s:a <a> string null <a> string unknown <a> string object/a unknown string object/a null #5",
		"n:1 {a} n:1 {b} n:0 {a} number emptymap #4", "n:1 n:2 [2] n:1 [1] number emptylist n:10 [1] #4", "n:1.00000000001 (1) n:1.00000000002 (1) n:1.00000000001 (1) #3",
		"n:1.00000000002 (1) n:1.00000000001 (1) #2", "s:a [1]", "s:a", "n:1", "s:a s:b [2]",
	}
	for _, p := range values {
		value(p)
		read(p)
		marked(p)
		for _, q := range values {
			equal(p, q)
		}
		for _, e := range []string{
			"s:a", "s:z", "n:9", "n:0", "n:-0", "true", "string null", "number null", "string unknown", "number unknown", "dynamic unknown", "dynamic null", "s:a mark/c", "string unknown mark/c",
			"n:1 mark/c", "s:a #1", "s:a s:b #2", "string unknown #1", "s:a [1]", "s:a (1)", "string null <a>", "dynamic unknown (1)", "n:1 {b}", "n:1.00000000002 (1)",
		} {
			element(p, e)
		}
		for _, k := range []string{"n:0", "s:a", "dynamic unknown"} {
			v, key := valueOf(p), valueOf(k)
			line("index", p, k, attempt(func() string { return programFor(v.Index(key)) }), attempt(func() string { return programFor(v.HasIndex(key)) }))
		}
		line("attribute", p, "a", attempt(func() string { return programFor(valueOf(p).GetAttr("a")) }))
	}
	for _, p := range []string{"n:1e3000 (1) n:1e-3000 (1) n:9e200 (1) #3", "#0", "s:a n:1 #2", "s:a mark/a n:1 #2", "s:a [1] n:1 [1] #2", "string null number null #2"} {
		value(p)
	}

	// All kinds of characters, because the order of tuples uses the quoted text.
	for first := rune(0); first < 0x20000; first += 61 {
		var b strings.Builder
		for i := range rune(7) {
			r := first + i*9
			if 0xd800 <= r && r < 0xe000 {
				r = i
			}
			b.WriteString("x:" + hex.EncodeToString([]byte(string(r))) + " (1) ")
		}
		value(b.String() + "#7")
	}
	// Numbers with many forms of text.
	rnd := rand.New(rand.NewSource(3))
	number := func() string {
		digits := strconv.FormatInt(rnd.Int63n(1<<uint(1+rnd.Intn(62))), 10)
		return []string{"n:", "n:-"}[rnd.Intn(2)] + digits + []string{"", ".5", "." + digits, "e-" + strconv.Itoa(rnd.Intn(30)), "e" + strconv.Itoa(rnd.Intn(30)), "e300", "e-300"}[rnd.Intn(7)]
	}
	for range 200 {
		var plain, inner strings.Builder
		for range 8 {
			n := number()
			plain.WriteString(n + " ")
			inner.WriteString(n + " (1) ")
		}
		value(inner.String() + "#8")
		element(plain.String()+"#8", number())
	}

	for _, row := range [][2]string{
		{"s:a s:b #2", "s:a=x"},
		{"s:a s:b #2", "s:z=x"},
		{"s:a s:b #2", "s:a mark/q=x"},
		{"s:a s:b #2", "n:0=x"},
		{"s:a s:b #2", "=x|s:b=y|s:b=z|s:a=w"},
		{"string unknown string null #2", "string unknown=x|string null=y"},
		{"string unknown string null #2", "number null=y"},
		{"n:0 #1", "n:-0=x"},
		{"s:a [1] s:b [1] #2", "s:a [1];n:0=x|s:b [1];n:1=y|s:b [1]=z"},
		{"s:a <k> #1 #1", "s:a <k> #1;s:a <k>;.k=x|s:a <k>=y|s:a <k> #1;.k=z"},
		{"s:a <k> #1 <m>", ".m;s:a <k>;.k=x|.m;s:b <k>;.k=y"},
		{"s:a {k} #1", "s:a {k};s:k=x|s:a {k};s:z=y"},
		{"s:a n:1 (2) #1", "s:a n:1 (2);n:1=x|s:a n:1 (2);n:1=y|s:a n:1 (2);n:1;n:0=z"},
		{"string set null", "string null=x|=y"},
	} {
		line("mark", row[0], row[1], programFor(valueOf(row[0]).MarkWithPaths(pathMarksOf(row[1]))))
	}

	for range 240 {
		t := cty.Set(typeOf(randomSetType(rnd, 3)))
		p, q := randomSetElement(rnd, t), randomSetElement(rnd, t)
		value(p)
		read(p)
		equal(p, p)
		equal(p, q)
		equal(p, changed(rnd, p))
		element(p, randomSetElement(rnd, t.ElementType()))
		if v := valueOf(p); v.IsKnown() && !v.IsNull() && v.LengthInt() > 0 {
			for _, e := range v.AsValueSlice() {
				element(p, programFor(e))
			}
			if o := valueOf(q); o.IsKnown() && !o.IsNull() {
				combine(p, q)
			}
		}
		m := withMarks(rnd, p)
		value(m)
		marked(m)
		equal(m, withMarks(rnd, p))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

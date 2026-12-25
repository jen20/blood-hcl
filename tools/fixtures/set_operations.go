package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
)

// setOperations writes the refinements, the ranges and the operations of sets.
// The rows of set_operations.tsv have the form of those in operations.tsv.
func setOperations(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	result := func(f func() cty.Value) string { return attempt(func() string { return programFor(f()) }) }
	single := func(p string) {
		v := valueOf(p)
		line("value", p, programFor(v))
		line("asnull", p, result(func() cty.Value { return cty.UnknownAsNull(v) }))
		line("wholly", p, programFor(cty.BoolVal(v.IsWhollyKnown())))
		line("length", p, result(v.Length))
		line("range", p, rangeText(v))
	}
	pair := func(a, b string) {
		va, vb := valueOf(a), valueOf(b)
		if len(possibleEqual(unmarked(va), unmarked(vb))) == 1 {
			line("eq", a, b, result(func() cty.Value { return va.Equals(vb) }))
			line("ne", a, b, result(func() cty.Value { return va.NotEqual(vb) }))
		}
		line("same", a, b, strconv.FormatBool(va.RawEquals(vb)))
		if !va.IsMarked() && !vb.ContainsMarked() {
			line("includes", a, b, result(func() cty.Value { return va.Range().Includes(vb) }))
		}
	}

	values := []string{
		"string emptyset", "s:a #1", "s:a s:b #2", "s:a s:b s:c #3", "string null #1", "string unknown #1", "string notnull ^a #1", "string unknown s:b #2", "string unknown string unknown #2",
		"string unknown string null s:b #3", "string notnull ^a s:b s:c #3", "string set null", "string set unknown", "string set notnull", "string set notnull len>=1", "string set unknown len<=1",
		"string set unknown len>=2 len<=2", "string set notnull len>=2 len<=2", "string set notnull len>=1 len<=1", "string set notnull len<=0", "string set notnull len>=1 len<=4", "string set notnull len>=4",
		"string set notnull len>=2 mark/a", "string unknown s:b #2 mark/b", "s:a #1 mark/a", "number set notnull len>=1", "dynamic set unknown", "dynamic set notnull len>=2", "dynamic unknown #1",
		"string list notnull len>=1", "s:a s:b [2]", "dynamic unknown", "dynamic null", "s:a", "s:a #1 string set unknown #2", "string set notnull len>=2 #1", "s:a s:b #2 #1", "s:a #1 #1",
		"string set notnull len>=2 [1]", "s:a #1 [1]", "string set notnull len>=2 {k}", "s:a #1 {k}", "string set notnull len>=2 <a>", "s:a #1 <a>", "string unknown <a> string null <a> s:a <a> #3",
		"string unknown (1) string null (1) #2", "string unknown s:b #2 string null s:b #2 string null #1 #3",
	}
	refinements := []string{
		"set", "null", "set null", "null set", "len>=0", "len>=1", "len>=2", "len>=3", "len>=4", "len<=0", "len<=1", "len<=2", "len<=3", "set len<=0", "set len>=1 len<=1", "set len>=2 len<=2",
		"len>=1 len<=1", "len>=2 len<=1", "len>=1 len>=2", "len<=2 len<=1", "null len>=1", ">=1", "^a",
	}
	for _, a := range values {
		single(a)
		for _, b := range values {
			pair(a, b)
		}
		for _, r := range refinements {
			line("refine", a, r, result(func() cty.Value { return refined(valueOf(a), r) }))
		}
	}

	rnd := rand.New(rand.NewSource(5))
	for range 300 {
		t := cty.Set(typeOf(randomSetType(rnd, 3)))
		p := withMarks(rnd, randomSetElement(rnd, t))
		single(p)
		pair(p, withMarks(rnd, randomSetElement(rnd, t)))
	}
	for range 80 {
		n := 1 + rnd.Intn(2)
		p, q := collidingSet(rnd, n), collidingSet(rnd, n)
		single(p)
		pair(p, p)
		pair(p, q)
		x, y := valueOf(p).AsValueSet(), valueOf(q).AsValueSet()
		combineSets(line, x, y)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

// collidingSet gives a program for a set in which many elements have the same
// hash, because Go makes the hash from ten digits of each number. Zero and
// negative zero have different hashes, but they are equal.
func collidingSet(rnd *rand.Rand, levels int) string {
	var b strings.Builder
	n := 2 + rnd.Intn(8)
	if levels > 1 {
		n = 2 + rnd.Intn(3)
	}
	for range n {
		switch {
		case levels > 1:
			b.WriteString(collidingSet(rnd, levels-1))
		case rnd.Intn(8) == 0:
			b.WriteString([]string{"number null", "number unknown", "n:0", "n:-0"}[rnd.Intn(4)])
		default:
			fmt.Fprintf(&b, "n:%s%d", []string{"100000000000000", "0.100000000000", "-100000000000000"}[rnd.Intn(3)], rnd.Intn(6))
		}
		if levels == 1 {
			b.WriteString(" (1)")
		}
		b.WriteString(" ")
	}
	return fmt.Sprintf("%s#%d", b.String(), n)
}

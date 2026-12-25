package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
)

// The rows of capsules.tsv have the kinds and the fields of containers.tsv and
// conversions.tsv, but their values contain capsules. A capsule in Blood is a
// number, and here it is a pointer to that number. Two words with the same
// number give the same pointer, because Go compares the pointers.

var (
	capsuleTypes  = map[string]cty.Type{}
	capsuleValues = map[string]cty.Value{}
)

func capsuleType(name string) cty.Type {
	if t, ok := capsuleTypes[name]; ok {
		return t
	}
	t := cty.Capsule(name, reflect.TypeFor[uint64]())
	capsuleTypes[name] = t
	return t
}

// capsuleOf gives the value for a text such as "door:7".
func capsuleOf(text string) cty.Value {
	if v, ok := capsuleValues[text]; ok {
		return v
	}
	name, digits, _ := strings.Cut(text, ":")
	n, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		panic(err)
	}
	v := cty.CapsuleVal(capsuleType(name), &n)
	capsuleValues[text] = v
	return v
}

func capsuleWord(v cty.Value) string {
	return fmt.Sprintf("c:%s:%d", v.Type().FriendlyName(), *v.EncapsulatedValue().(*uint64))
}

func capsules(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	types := []string{
		"capsule/door", "capsule/key", "capsule/door list", "capsule/door set", "capsule/door map", "capsule/key list", "capsule/door tuple/1",
		"capsule/door capsule/key tuple/2", "capsule/door object/a", "capsule/door object/a?", "capsule/key object/a", "capsule/door set list",
		"string", "number", "bool", "dynamic", "string list", "dynamic list", "dynamic set", "dynamic map", "string object/a", "string tuple/1", "tuple/0", "object/",
	}
	values := []string{
		"c:door:0", "c:door:7", "c:key:7", "c:door:18446744073709551615", "capsule/door null", "capsule/door unknown", "capsule/door notnull", "capsule/key null",
		"c:door:7 mark/a", "c:door:7 [1]", "c:door:7 c:door:0 [2]", "c:door:7 c:door:7 [2]", "c:door:7 mark/a [1]", "capsule/door emptylist", "capsule/door emptyset",
		"c:door:7 #1", "c:door:9 c:door:7 c:door:8 #3", "c:door:7 c:door:8 c:door:9 #3", "c:door:7 c:door:8 #2", "c:door:8 c:door:7 #2", "c:door:7 capsule/door unknown #2",
		"c:door:7 capsule/door null capsule/door unknown c:door:1 #4", "c:door:7 #1 c:door:8 #1 #2", "c:door:7 #1 c:door:7 #1 #2", "c:door:7 n:1 (2) c:door:8 n:1 (2) c:door:7 n:0 (2) #3",
		"c:door:7 c:door:8 {b,a}", "c:door:7 (1)", "c:door:7 c:key:7 (2)", "c:door:7 <a>", "c:key:7 <a>", "c:door:8 <a>", "c:door:7 c:door:8 <a,b>", "c:door:7 s:x (2)",
		"s:x", "n:1", "true", "dynamic unknown", "dynamic null", "string null", "s:x [1]", "s:x <a>", "(0)", "<>",
	}
	fixed := len(values)
	rnd := rand.New(rand.NewSource(8))
	for range 40 {
		var b strings.Builder
		n := 2 + rnd.Intn(8)
		for range n {
			fmt.Fprintf(&b, "c:door:%d ", rnd.Intn(12))
		}
		values = append(values, fmt.Sprintf("%s#%d", b.String(), n))
	}

	for _, a := range types {
		t := typeOf(a)
		line("type", a, programForType(t), t.FriendlyName(), t.FriendlyNameForConstraint())
		for _, b := range types {
			u := typeOf(b)
			line("sametype", a, b, strconv.FormatBool(t.Equals(u)))
			line("find", a, b,
				strconv.FormatBool(convert.GetConversion(t, u) != nil), strconv.FormatBool(convert.GetConversionUnsafe(t, u) != nil),
				settled(func() string { return convert.MismatchMessage(t, u) }))
			line("unify", a+" ; "+b,
				settled(func() string { return unified([]cty.Type{t, u}, convert.Unify) }), settled(func() string { return unified([]cty.Type{t, u}, convert.UnifyUnsafe) }))
		}
	}
	for i, a := range values {
		v := valueOf(a)
		line("value", a, programFor(v))
		for j, b := range values {
			// A sample of the pairs with a random set, to keep the file small.
			if (i >= fixed || j >= fixed) && (i*7+j)%6 != 0 {
				continue
			}
			u := valueOf(b)
			line("equal", a, b, equalResults(v, u), strconv.FormatBool(v.RawEquals(u)))
		}
		// The conversions of the random sets are all the same.
		if i >= fixed {
			continue
		}
		for _, b := range types {
			to := typeOf(b)
			safe := "none"
			result := settled(func() string { return converted(convert.Convert(v, to)) })
			if conv := convert.GetConversion(v.Type(), to); conv != nil {
				if safe = settled(func() string { return converted(conv(v)) }); safe == result {
					safe = "same"
				}
			}
			line("convert", a, b, result, safe)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

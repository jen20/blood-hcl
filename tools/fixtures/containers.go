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

// The rows of containers.tsv hold small programs that build a type or a value.
// A program is a list of words for two stacks, one of types and one of values,
// so that a reader in Blood needs no recursion:
//
//	string number bool dynamic   push a type
//	list map                     replace the type on top
//	tuple/N object/a,b?          take the types of the elements, "?" is optional
//	s:TEXT n:NUMBER true false   push a value
//	x:HEX                        push a string from its bytes, see stringWord
//	null unknown notnull         take a type and push a value
//	emptylist emptymap           take the element type and push a value
//	[N] (N) {a,b} <a,b>          take elements and push a list, tuple, map or object
//	set emptyset #N              the same words for a set, see sets.go
//	>=1 len<=2 ^a                refine the value on top, see operations.go
//	mark/a                       add a mark to the value on top, see marks.go

// failed is the result of an operation that makes go-cty panic.
const failed = "error"

// attempt gives failed for an operation that makes go-cty panic.
func attempt(f func() string) (s string) {
	defer func() {
		if recover() != nil {
			s = failed
		}
	}()
	return f()
}

// names splits the names in a word such as "{a,b}".
func names(list string) []string {
	if list == "" {
		return nil
	}
	return strings.Split(list, ",")
}

type machine struct {
	types  []cty.Type
	values []cty.Value
}

func pop[T any](stack *[]T, n int) []T {
	at := len(*stack) - n
	// The JSON of a tuple type without elements depends on whether the list is nil.
	top := append([]T{}, (*stack)[at:]...)
	*stack = (*stack)[:at]
	return top
}

func (m *machine) named(keys []string) map[string]cty.Value {
	all := map[string]cty.Value{}
	for i, v := range pop(&m.values, len(keys)) {
		all[keys[i]] = v
	}
	return all
}

func (m *machine) step(word string) {
	pushType := func(t cty.Type) { m.types = append(m.types, t) }
	push := func(v cty.Value) { m.values = append(m.values, v) }
	popType := func() cty.Type { return pop(&m.types, 1)[0] }
	count := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			panic(err)
		}
		return n
	}
	switch word {
	case "string":
		pushType(cty.String)
	case "number":
		pushType(cty.Number)
	case "bool":
		pushType(cty.Bool)
	case "dynamic":
		pushType(cty.DynamicPseudoType)
	case "list":
		pushType(cty.List(popType()))
	case "map":
		pushType(cty.Map(popType()))
	case "set":
		pushType(cty.Set(popType()))
	case "true", "false":
		push(cty.BoolVal(word == "true"))
	case "null":
		push(cty.NullVal(popType()))
	case "unknown":
		push(cty.UnknownVal(popType()))
	case "notnull":
		push(cty.UnknownVal(popType()).RefineNotNull())
	case "emptylist":
		push(cty.ListValEmpty(popType()))
	case "emptymap":
		push(cty.MapValEmpty(popType()))
	case "emptyset":
		push(cty.SetValEmpty(popType()))
	default:
		if n, ok := strings.CutPrefix(word, "tuple/"); ok {
			pushType(cty.Tuple(pop(&m.types, count(n))))
			return
		}
		if list, ok := strings.CutPrefix(word, "object/"); ok {
			attrs := names(list)
			all := map[string]cty.Type{}
			var optional []string
			for i, t := range pop(&m.types, len(attrs)) {
				name, isOptional := strings.CutSuffix(attrs[i], "?")
				if isOptional {
					optional = append(optional, name)
				}
				all[name] = t
			}
			pushType(cty.ObjectWithOptionalAttrs(all, optional))
			return
		}
		if name, ok := strings.CutPrefix(word, "capsule/"); ok {
			pushType(capsuleType(name))
			return
		}
		if text, ok := strings.CutPrefix(word, "c:"); ok {
			push(capsuleOf(text))
			return
		}
		if text, ok := strings.CutPrefix(word, "s:"); ok {
			push(cty.StringVal(text))
			return
		}
		if digits, ok := strings.CutPrefix(word, "x:"); ok {
			text, err := hex.DecodeString(digits)
			if err != nil {
				panic(err)
			}
			push(cty.StringVal(string(text)))
			return
		}
		if text, ok := strings.CutPrefix(word, "n:"); ok {
			push(own(cty.MustParseNumberVal(text)))
			return
		}
		if strings.ContainsAny(word[:1], "<>l^") && !strings.HasSuffix(word, ">") {
			v := pop(&m.values, 1)[0]
			if b, ok := refineWord(v.Refine(), word); ok {
				push(b.NewValue())
				return
			}
			panic("unknown word " + word)
		}
		if mark, ok := strings.CutPrefix(word, "mark/"); ok {
			push(pop(&m.values, 1)[0].Mark(mark))
			return
		}
		if n, ok := strings.CutPrefix(word, "#"); ok {
			push(cty.SetVal(pop(&m.values, count(n))))
			return
		}
		inner := word[1 : len(word)-1]
		switch word[0] {
		case '[':
			push(cty.ListVal(pop(&m.values, count(inner))))
		case '(':
			push(cty.TupleVal(pop(&m.values, count(inner))))
		case '{':
			push(cty.MapVal(m.named(names(inner))))
		case '<':
			push(cty.ObjectVal(m.named(names(inner))))
		default:
			panic("unknown word " + word)
		}
	}
}

func valueOf(program string) cty.Value {
	var m machine
	for word := range strings.FieldsSeq(program) {
		m.step(word)
	}
	return m.values[0]
}

func typeOf(program string) cty.Type {
	var m machine
	for word := range strings.FieldsSeq(program) {
		m.step(word)
	}
	return m.types[0]
}

// programForType gives a program that builds the type.
func programForType(t cty.Type) string {
	switch {
	case t.IsListType():
		return programForType(t.ElementType()) + " list"
	case t.IsMapType():
		return programForType(t.ElementType()) + " map"
	case t.IsSetType():
		return programForType(t.ElementType()) + " set"
	case t.IsTupleType():
		var b strings.Builder
		for _, e := range t.TupleElementTypes() {
			b.WriteString(programForType(e) + " ")
		}
		return fmt.Sprintf("%stuple/%d", b.String(), t.Length())
	case t.IsObjectType():
		var b strings.Builder
		attrs := slices.Sorted(maps.Keys(t.AttributeTypes()))
		for i, name := range attrs {
			b.WriteString(programForType(t.AttributeType(name)) + " ")
			if t.AttributeOptional(name) {
				attrs[i] += "?"
			}
		}
		return b.String() + "object/" + strings.Join(attrs, ",")
	case t.IsCapsuleType():
		return "capsule/" + t.FriendlyName()
	default:
		return t.FriendlyName()
	}
}

// stringWord gives the word for a string. It writes the bytes in hexadecimal if
// one of them can be a part of a control character or of a space.
func stringWord(s string) string {
	for _, b := range []byte(s) {
		if b <= ' ' || b == 0x7f || b == 0xc2 || b >= 0xc4 {
			return "x:" + hex.EncodeToString([]byte(s))
		}
	}
	return "s:" + s
}

// programFor gives a program that builds the value.
func programFor(v cty.Value) string {
	if v.IsMarked() {
		unmarked, all := v.Unmark()
		return programFor(unmarked) + markWords(all)
	}
	t := v.Type()
	switch {
	case v.IsNull():
		return programForType(t) + " null"
	case !v.IsKnown() && v.Range().DefinitelyNotNull():
		return programForType(t) + " notnull" + refinementWords(v)
	case !v.IsKnown():
		return programForType(t) + " unknown" + refinementWords(v)
	case t == cty.String:
		return stringWord(v.AsString())
	case t == cty.Number:
		return "n:" + v.AsBigFloat().Text('f', -1)
	case t == cty.Bool:
		return strconv.FormatBool(v.True())
	case t.IsCapsuleType():
		return capsuleWord(v)
	case t.IsListType() && v.LengthInt() == 0:
		return programForType(t.ElementType()) + " emptylist"
	case t.IsMapType() && v.LengthInt() == 0:
		return programForType(t.ElementType()) + " emptymap"
	case t.IsSetType() && v.LengthInt() == 0:
		return programForType(t.ElementType()) + " emptyset"
	}
	var b strings.Builder
	var keys []string
	for key, e := range v.Elements() {
		b.WriteString(programFor(e) + " ")
		if key.Type() == cty.String && (t.IsMapType() || t.IsObjectType()) {
			keys = append(keys, key.AsString())
		}
	}
	switch {
	case t.IsListType():
		return fmt.Sprintf("%s[%d]", b.String(), v.LengthInt())
	case t.IsSetType():
		return fmt.Sprintf("%s#%d", b.String(), v.LengthInt())
	case t.IsTupleType():
		return fmt.Sprintf("%s(%d)", b.String(), v.LengthInt())
	case t.IsMapType():
		return b.String() + "{" + strings.Join(keys, ",") + "}"
	default:
		return b.String() + "<" + strings.Join(keys, ",") + ">"
	}
}

// randomType gives a program that builds a type.
func randomType(rnd *rand.Rand, depth int) string {
	if depth == 0 || rnd.Intn(5) == 0 {
		return []string{"string", "number", "bool", "bool", "dynamic"}[rnd.Intn(5)]
	}
	switch rnd.Intn(4) {
	case 0:
		return randomType(rnd, depth-1) + " list"
	case 1:
		return randomType(rnd, depth-1) + " map"
	case 2:
		return randomType(rnd, depth-1) + " " + randomType(rnd, depth-1) + " tuple/2"
	default:
		return randomType(rnd, depth-1) + " " + randomType(rnd, depth-1) + " object/a,b"
	}
}

// randomValue gives a program that builds a value of the type.
func randomValue(rnd *rand.Rand, t cty.Type) string {
	switch rnd.Intn(16) {
	case 0:
		return programForType(t) + " null"
	case 1:
		return programForType(t) + " unknown"
	}
	some := func() (string, int) {
		n := 1 + rnd.Intn(3)
		var b strings.Builder
		for range n {
			b.WriteString(randomValue(rnd, t.ElementType()) + " ")
		}
		return b.String(), n
	}
	switch {
	case t == cty.DynamicPseudoType:
		return "dynamic unknown"
	case t == cty.String:
		return []string{"s:", "s:x"}[rnd.Intn(2)]
	case t == cty.Number:
		return []string{"n:0", "n:1.5"}[rnd.Intn(2)]
	case t == cty.Bool:
		return []string{"true", "false"}[rnd.Intn(2)]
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
		return elems + []string{"{b}", "{c,a}", "{b,c,a}"}[n-1]
	case t.IsTupleType():
		return randomValue(rnd, t.TupleElementType(0)) + " " + randomValue(rnd, t.TupleElementType(1)) + " (2)"
	default:
		return randomValue(rnd, t.AttributeType("a")) + " " + randomValue(rnd, t.AttributeType("b")) + " <a,b>"
	}
}

// changed gives the program with another value in the place of one primitive.
func changed(rnd *rand.Rand, program string) string {
	other := map[string]string{"s:": "s:x", "s:x": "string unknown", "n:0": "n:1.5", "n:1.5": "number null", "true": "false", "false": "bool unknown"}
	words := strings.Fields(program)
	var places []int
	for i, w := range words {
		if other[w] != "" {
			places = append(places, i)
		}
	}
	if len(places) > 0 {
		i := places[rnd.Intn(len(places))]
		words[i] = other[words[i]]
	}
	return strings.Join(words, " ")
}

func containers(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	types := []string{
		"string", "dynamic", "string list", "number list", "dynamic list", "dynamic map", "string map", "string list list", "dynamic list map list", "dynamic map list",
		"string list map", "tuple/0", "string tuple/1", "dynamic tuple/1", "string number tuple/2", "number string tuple/2", "object/", "string object/a", "number object/a",
		"dynamic object/a", "string object/b", "string number object/a,b", "number string object/b,a", "string number object/a,b?", "string object/a?", "string object/a list",
		"string object/a? list", "string object/e\u0301", "string object/\u00e9", "tuple/0 list map",
	}
	for _, a := range types {
		ta := typeOf(a)
		line("type", a, programForType(ta), ta.FriendlyName(), ta.FriendlyNameForConstraint())
		for _, b := range types {
			line("sametype", a, b, strconv.FormatBool(ta.Equals(typeOf(b))))
		}
	}

	equal := func(a, b string) {
		va, vb := valueOf(a), valueOf(b)
		line("equal", a, b, equalResults(va, vb), strconv.FormatBool(va.RawEquals(vb)))
	}

	values := []string{
		"s:", "s:a", "n:1", "true", "string null", "string unknown", "dynamic null", "dynamic unknown", "bool notnull",
		"string emptylist", "number emptylist", "dynamic emptylist", "s:a [1]", "s:b [1]", "s:a s:b [2]", "n:1 [1]", "n:1 n:2 n:3 [3]",
		"s:a string null string unknown [3]", "string unknown s:a [2]", "string unknown s:b [2]", "s:a string unknown [2]", "s:b string unknown [2]",
		"dynamic unknown s:a [2]", "s:a dynamic null [2]", "dynamic unknown [1]", "dynamic null [1]", "dynamic unknown dynamic null [2]",
		"string list null", "string list unknown", "number list unknown", "dynamic list unknown", "string emptylist [1]", "s:a [1] s:b [1] [2]", "dynamic list unknown [1]",
		"string emptymap", "s:a {a}", "s:a {b}", "s:b s:a {b,a}", "s:a s:b {a,b}", "string unknown {a}", "string unknown s:a {a,b}", "s:a string unknown {a,b}",
		"string unknown s:x {b,c}", "s:x s:x {a,b}", "s:a {\u00e9}", "s:a {e\u0301}", "n:1 {a}", "string null {a}", "dynamic unknown {a}", "string map null", "string map unknown", "dynamic map unknown",
		"(0)", "s:a (1)", "n:1 (1)", "s:a n:1 (2)", "string unknown n:1 (2)", "string unknown n:2 (2)", "s:b number unknown (2)", "dynamic unknown (1)", "string null (1)",
		"dynamic unknown n:1 (2)", "string tuple/1 null", "string tuple/1 unknown", "dynamic tuple/1 unknown", "string number tuple/2 unknown",
		"<>", "s:a <a>", "s:b <a>", "s:a <b>", "n:1 <a>", "s:a n:1 <a,b>", "n:1 s:a <b,a>", "string unknown n:1 <a,b>", "string unknown n:2 <a,b>", "s:b number unknown <a,b>",
		"s:a <e\u0301>", "dynamic unknown <a>", "string null <a>", "string object/a null", "string object/a unknown", "dynamic object/a unknown", "object/ unknown",
		"s:a <a> [1]", "string unknown <a> s:x <a> [2]", "string object/a unknown [1]", "s:a [1] (1)", "s:a [1] <a>",
	}
	for _, a := range values {
		line("value", a, programFor(valueOf(a)))
		for _, b := range values {
			equal(a, b)
		}
	}
	// No elements, or elements of different types.
	for _, p := range []string{
		"[0]", "{}", "s:a n:1 [2]", "s:a n:1 {a,b}", "dynamic unknown s:a n:1 [3]", "string null number null [2]", "s:a [1] n:1 [1] [2]",
		"string list unknown dynamic list unknown [2]", "s:a (1) (0) [2]", "s:a <a> s:a <b> [2]", "s:a <a> s:b <a> [2]", "s:a <a> n:1 <a> {a,b}",
	} {
		line("value", p, attempt(func() string { return programFor(valueOf(p)) }))
	}

	keys := []string{
		"n:0", "n:1", "n:2", "n:-1", "n:0.5", "n:1e30", "n:-0", "s:a", "s:b", "s:e\u0301", "s:", "true", "number null", "string null", "dynamic null",
		"number unknown", "string unknown", "dynamic unknown", "bool unknown", "n:0 [1]",
	}
	for _, p := range values {
		v := valueOf(p)
		line("length", p, attempt(func() string { return programFor(v.Length()) }), attempt(func() string { return strconv.Itoa(v.LengthInt()) }))
		line("elements", p, attempt(func() string {
			var all []string
			for key, e := range v.Elements() {
				all = append(all, programFor(key), programFor(e))
			}
			return cmp.Or(strings.Join(all, " "), "none")
		}))
		for _, k := range keys {
			key := valueOf(k)
			line("index", p, k, attempt(func() string { return programFor(v.Index(key)) }), attempt(func() string { return programFor(v.HasIndex(key)) }))
		}
		for _, name := range []string{"a", "b", "e\u0301", "\u00e9", ""} {
			line("attribute", p, name, attempt(func() string { return programFor(v.GetAttr(name)) }))
		}
	}

	rnd := rand.New(rand.NewSource(1))
	for range 600 {
		t := typeOf(randomType(rnd, 4))
		p := randomValue(rnd, t)
		if attempt(func() string { return programFor(valueOf(p)) }) == failed {
			panic("a random value is not valid: " + p)
		}
		line("value", p, programFor(valueOf(p)))
		q := changed(rnd, p)
		equal(p, p)
		equal(p, q)
		equal(changed(rnd, q), p)
		equal(changed(rnd, p), changed(rnd, p))
		equal(p, randomValue(rnd, t))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

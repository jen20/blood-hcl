package main

import (
	"bufio"
	"fmt"
	"maps"
	"math"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/ctystrings"
)

// The rows of operations.tsv hold the programs that containers.go describes.
// These words refine the value on top of the stack:
//
//	>=N >N <=N <N    bounds of a number
//	len>=N len<=N    bounds of the length of a collection
//	^TEXT            a prefix of a string
//
// The row "refine" also uses these words:
//
//	~TEXT            a prefix that can lose characters at its end
//	set null         the value is not null, or it is null

// refineWord adds what the word says about a value.
func refineWord(b *cty.RefinementBuilder, word string) (*cty.RefinementBuilder, bool) {
	number := func(s string) cty.Value { return own(cty.MustParseNumberVal(s)) }
	count := func(s string) int {
		n, err := strconv.Atoi(s)
		if err != nil {
			panic(err)
		}
		return n
	}
	for _, r := range []struct {
		prefix string
		refine func(text string) *cty.RefinementBuilder
	}{
		{"len>=", func(s string) *cty.RefinementBuilder { return b.CollectionLengthLowerBound(count(s)) }},
		{"len<=", func(s string) *cty.RefinementBuilder { return b.CollectionLengthUpperBound(count(s)) }},
		{">=", func(s string) *cty.RefinementBuilder { return b.NumberRangeLowerBound(number(s), true) }},
		{"<=", func(s string) *cty.RefinementBuilder { return b.NumberRangeUpperBound(number(s), true) }},
		{">", func(s string) *cty.RefinementBuilder { return b.NumberRangeLowerBound(number(s), false) }},
		{"<", func(s string) *cty.RefinementBuilder { return b.NumberRangeUpperBound(number(s), false) }},
		{"^", b.StringPrefixFull},
		{"~", b.StringPrefix},
	} {
		if text, ok := strings.CutPrefix(word, r.prefix); ok {
			return r.refine(text), true
		}
	}
	return b, false
}

// refinementWords gives the words for what is known about an unknown value,
// apart from whether it can be null.
func refinementWords(v cty.Value) string {
	var b strings.Builder
	rng := v.Range()
	switch t := v.Type(); {
	case t == cty.Number:
		b.WriteString(boundWord(rng.NumberLowerBound, " >"))
		b.WriteString(boundWord(rng.NumberUpperBound, " <"))
	case t == cty.String && rng.StringPrefix() != "":
		// A row of a data file is one line, with tabs between its fields.
		b.WriteString(" ^" + strings.NewReplacer("\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(rng.StringPrefix()))
	case t.IsCollectionType():
		if n := rng.LengthLowerBound(); n != 0 {
			fmt.Fprintf(&b, " len>=%d", n)
		}
		if n := rng.LengthUpperBound(); n != math.MaxInt {
			fmt.Fprintf(&b, " len<=%d", n)
		}
	}
	return b.String()
}

// boundWord gives nothing if there is no bound.
func boundWord(bound func() (cty.Value, bool), sign string) string {
	v, inclusive := bound()
	if !v.IsKnown() || v.AsBigFloat().IsInf() && !inclusive {
		return ""
	}
	if inclusive {
		sign += "="
	}
	return sign + v.AsBigFloat().Text('f', -1)
}

func refined(v cty.Value, words string) cty.Value {
	b := v.Refine()
	for word := range strings.FieldsSeq(words) {
		switch word {
		case "set":
			b = b.NotNull()
		case "null":
			b = b.Null()
		default:
			b, _ = refineWord(b, word)
		}
	}
	return b.NewValue()
}

func operations(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	result := func(f func() cty.Value) string { return attempt(func() string { return programFor(f()) }) }

	unary := map[string]func(cty.Value) cty.Value{
		"neg": cty.Value.Negate, "abs": cty.Value.Absolute, "not": cty.Value.Not, "asnull": cty.UnknownAsNull,
		"wholly": func(v cty.Value) cty.Value { return cty.BoolVal(v.IsWhollyKnown()) },
	}
	arithmetic := map[string]func(a, b cty.Value) cty.Value{
		"add": cty.Value.Add, "sub": cty.Value.Subtract, "mul": cty.Value.Multiply, "div": cty.Value.Divide, "rem": cty.Value.Modulo,
		"lt": cty.Value.LessThan, "gt": cty.Value.GreaterThan, "le": cty.Value.LessThanOrEqualTo, "ge": cty.Value.GreaterThanOrEqualTo,
	}
	logic := map[string]func(a, b cty.Value) cty.Value{"and": cty.Value.And, "or": cty.Value.Or}
	equality := map[string]func(a, b cty.Value) cty.Value{"eq": cty.Value.Equals}
	inequality := map[string]func(a, b cty.Value) cty.Value{"ne": cty.Value.NotEqual}
	pairs := func(ops map[string]func(a, b cty.Value) cty.Value, a, b string) {
		for _, name := range slices.Sorted(maps.Keys(ops)) {
			if differs(name, valueOf(a), valueOf(b)) {
				continue
			}
			line(name, a, b, result(func() cty.Value { return ops[name](valueOf(a), valueOf(b)) }))
		}
	}
	single := func(p string) {
		for _, name := range slices.Sorted(maps.Keys(unary)) {
			line(name, p, result(func() cty.Value { return unary[name](valueOf(p)) }))
		}
		line("length", p, result(func() cty.Value { return valueOf(p).Length() }))
		line("range", p, rangeText(valueOf(p)))
	}

	numbers := []string{
		"n:0", "n:1", "n:-1", "n:2.5", "n:5", "n:-7", "n:0.1", "n:1e30", "n:inf", "n:-inf", "number null", "number unknown", "number notnull",
		"number unknown >=1", "number unknown >1", "number unknown <=5", "number unknown <5", "number notnull >=1 <=5", "number notnull >1 <5", "number unknown >=2 <=2",
		"number notnull >=-3 <=2", "number notnull >=-7 <=-1", "number notnull >=0", "number notnull <=0", "number notnull >5 <=9.5", "number unknown >=0 <=0", "number notnull >=inf",
		"dynamic unknown", "dynamic null", "n:1 mark/a", "number unknown mark/b", "number notnull >=1 mark/a", "dynamic unknown mark/b", "number null mark/a", "n:0 mark/a mark/b",
	}
	bools := []string{
		"true", "false", "bool null", "bool unknown", "bool notnull", "dynamic unknown", "dynamic null", "true mark/a", "false mark/b", "bool unknown mark/a", "dynamic unknown mark/c",
	}
	texts := []string{
		"s:", "s:a", "s:ab", "s:b", "s:e\u0301", "string null", "string unknown", "string notnull", "string unknown ^a", "string notnull ^ab", "string notnull ^abc", "string unknown ^\u00e9", "s:ab mark/a",
	}
	collections := []string{
		"string emptylist", "s:a [1]", "s:a s:b [2]", "string unknown s:b [2]", "string list null", "string list unknown", "string list notnull", "string list notnull len>=1", "string list unknown len<=1",
		"string list unknown len>=2 len<=2", "string list notnull len>=1 len<=4", "string emptymap", "s:a {k}", "s:a s:b {k,l}", "string map unknown", "string map notnull len>=2", "string map notnull len>=1 len<=1",
		"string map unknown len<=0", "number list notnull len>=1", "string list notnull len>=2 mark/a", "dynamic list notnull len>=2", "s:a mark/a s:b [2]",
	}
	others := []string{
		"(0)", "s:a string unknown (2)", "string tuple/1 unknown", "string tuple/1 notnull", "<>", "string notnull ^a <a>", "s:b <a>", "string object/a unknown", "string object/a notnull", "bool unknown",
		"string notnull ^b s:a [2]", "s:a s:a [2]", "string list notnull len>=2 string list unknown (2)", "s:a [1] s:a [1] (2)", "string unknown mark/a <a> [1] mark/b", "number notnull >=3 {k}", "n:1 {k}", "n:4 {k}",
		"number notnull >=3 number notnull <=1 <a,b>", "n:3 n:1 <a,b>", "n:3 n:2 <a,b>", "dynamic unknown (1)",
	}
	everything := slices.Concat(numbers, bools, texts, collections, others)

	for _, a := range numbers {
		for _, b := range numbers {
			pairs(arithmetic, a, b)
		}
	}
	for _, a := range bools {
		for _, b := range bools {
			pairs(logic, a, b)
			pairs(inequality, a, b)
		}
	}
	for _, p := range []string{"n:1", "true", "s:a", "number unknown", "bool unknown", "string unknown", "s:a [1]", "dynamic unknown", "bool null"} {
		for _, q := range []string{"n:1", "true", "s:a", "number unknown", "bool unknown", "string unknown", "<>"} {
			pairs(arithmetic, p, q)
			pairs(logic, p, q)
		}
	}
	for i, a := range everything {
		single(a)
		line("value", a, programFor(valueOf(a)))
		for j, b := range everything {
			// All pairs of similar values, and a sample of the others.
			if max(i-j, j-i) > 20 && (i*7+j)%11 != 0 {
				continue
			}
			va, vb := valueOf(a), valueOf(b)
			// Leave out the few pairs where a random order decides.
			if len(possibleEqual(unmarked(va), unmarked(vb))) == 1 {
				pairs(equality, a, b)
			}
			line("same", a, b, strconv.FormatBool(va.RawEquals(vb)))
			if !va.IsMarked() && !vb.ContainsMarked() && !differs("includes", va, vb) {
				line("includes", a, b, result(func() cty.Value { return va.Range().Includes(vb) }))
			}
		}
	}

	refinements := []string{
		"set", "null", "set null", "null set", "set set", ">=1", ">1", "<=5", "<5", ">=5 <=5", "set >=5 <=5", "set >5 <=5", "set >=5 <5", "set >5 <5", "set >=5 <=4", ">=1 >=3", ">=3 >=1", ">=3 >3", ">3 >=3",
		"<=5 <5", "<5 <=5", "<=3 <=5", "<=5 <=3", ">=-inf", ">-inf", "<=inf", "<inf", "set >=inf", "set <=-inf", "set >=0.1 <=0.1", "^a", "^ab", "^abc ^ab", "^ab ^abc", "^ab ^b", "^", "set ^a", "~ab", "~a-", "~a",
		"^e\u0301", "~e\u0301-", "len>=0", "len>=1", "len>=2", "len<=0", "len<=1", "len<=2", "set len<=0", "set len>=1 len<=1", "set len>=3 len<=3", "len>=3 len<=3", "len>=2 len<=1", "len<=1 len>=2",
		"len>=1 len>=2", "len>=2 len>=1", "len<=2 len<=1", "len<=1 len<=2", "null len>=1", "null >=1", "null ^a",
	}
	for _, p := range everything {
		for _, r := range refinements {
			line("refine", p, r, result(func() cty.Value { return refined(valueOf(p), r) }))
		}
	}

	rnd := rand.New(rand.NewSource(3))
	for range 500 {
		a, b := randomNumber(rnd), randomNumber(rnd)
		single(a)
		pairs(arithmetic, a, b)
		pairs(equality, a, b)
		line("includes", a, b, result(func() cty.Value { return valueOf(a).Range().Includes(valueOf(b)) }))
	}
	for range 300 {
		t := typeOf(randomType(rnd, 4))
		p := withMarks(rnd, randomValue(rnd, t))
		line("asnull", p, programFor(cty.UnknownAsNull(valueOf(p))))
		line("wholly", p, programFor(cty.BoolVal(valueOf(p).IsWhollyKnown())))
	}

	prefixes(line)
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

// randomNumber gives a program that builds a known or an unknown number.
func randomNumber(rnd *rand.Rand) string {
	if rnd.Intn(3) == 0 {
		return fmt.Sprintf("n:%d", rnd.Intn(9)-4)
	}
	low := rnd.Intn(9) - 5
	high := low + 1 + rnd.Intn(4)
	words := []string{"number " + []string{"unknown", "notnull"}[rnd.Intn(2)]}
	if rnd.Intn(4) > 0 {
		words = append(words, fmt.Sprintf("%s%d", []string{">", ">="}[rnd.Intn(2)], low))
	}
	if rnd.Intn(4) > 0 {
		words = append(words, fmt.Sprintf("%s%d", []string{"<", "<="}[rnd.Intn(2)], high))
	}
	return strings.Join(words, " ")
}

// differs gives whether the Blood code gives a different result on purpose. The
// README lists these cases.
func differs(op string, a, b cty.Value) bool {
	a, b = unmarked(a), unmarked(b)
	switch op {
	case "rem":
		// The remainder of null and zero is null in Go.
		return a.Type() == cty.Number && a.IsNull() && b.RawEquals(cty.Zero)
	case "eq", "ne", "includes":
		// An unknown number with any refinement is never infinite in Go.
		return isInfinite(a) && !b.IsKnown() || isInfinite(b) && !a.IsKnown()
	default:
		return false
	}
}

func isInfinite(v cty.Value) bool {
	return v.Type() == cty.Number && v.IsKnown() && !v.IsNull() && v.AsBigFloat().IsInf()
}

func unmarked(v cty.Value) cty.Value {
	plain, _ := v.UnmarkDeep()
	return plain
}

// rangeText gives all that the range of a value says: whether the value can be
// null, the bounds of a number, the prefix of a string, and the bounds of the
// length of a collection.
func rangeText(v cty.Value) string {
	fields := []string{
		attempt(func() string { return strconv.FormatBool(v.Range().CouldBeNull()) }),
		attempt(func() string { return "n" + strings.TrimSpace(boundWord(v.Range().NumberLowerBound, "")) }),
		attempt(func() string { return "n" + strings.TrimSpace(boundWord(v.Range().NumberUpperBound, "")) }),
		attempt(func() string { return "^" + v.Range().StringPrefix() }),
		attempt(func() string { return strconv.Itoa(v.Range().LengthLowerBound()) }),
		attempt(func() string { return strconv.Itoa(v.Range().LengthUpperBound()) }),
	}
	return strings.Join(fields, "\t")
}

// prefixes writes texts and the part of each that later text cannot change.
func prefixes(line func(fields ...string)) {
	row := func(text string) {
		line("prefix", hexText(text), hexText(ctystrings.SafeKnownPrefix(text)))
	}
	for _, text := range []string{
		"", "a", "-", "a-", "ab", "a b", "a  ", "hello", "hello ", "hello-", "{\"a\":", "e\u0301", "e\u0301-", "-e\u0301", "\u00e9", "ab\u0301\u0302", "\u0301", "\u0301\u0302", "-\u0301", "\r", "\r\n", "a\r\n",
		"\U0001F468\u200D\U0001F469", "-\U0001F1E6", "-\U0001F1E6\U0001F1E7", "-\U0001F1E6\U0001F1E7\U0001F1E8", "\u1100", "\uac00", "\uac01", "-\u1100\u1161\u11a8", "\u0915\u094d", "\u0915\u094d\u0915",
		"a" + strings.Repeat("\u0301", 29), "a" + strings.Repeat("\u0301", 30), "a" + strings.Repeat("\u0301", 31), "a" + strings.Repeat("\u0301", 65), "-" + strings.Repeat("\u0301", 31), strings.Repeat("\u0301", 40),
	} {
		row(text)
	}
	for _, c := range "-_:;/\\,.(){}[]|?!~ \t@#$%^&*+\"'" {
		row("a" + string(c))
	}
	rnd := rand.New(rand.NewSource(4))
	pieces := []string{
		"-", " ", "a", "\r", "\n", "\u0301", "\u0327", "\u0344", "\u200d", "\U0001F600", "\u2764", "\U0001F1E6", "\u1100", "\u1161", "\u11A8", "\uAC00", "\uAC01", "\u0600", "\u0903", "\u0915", "\u094D",
		"\u093C", "\u0B47", "\u0B3E", "\U00011099", "\U000110BA", "\u1E0A", "\u0958",
	}
	for range 3000 {
		var b strings.Builder
		for range 1 + rnd.Intn(6) {
			if n := rnd.Intn(len(pieces) + 2); n < len(pieces) {
				b.WriteString(pieces[n])
			} else if r := rune(rnd.Intn(0x20000)); utf8.ValidRune(r) {
				b.WriteRune(r)
			}
		}
		row(b.String())
	}
	// Each character after "-": the runs of characters that leave as many bytes.
	first, last := rune(0), -1
	run := func(end rune) { line("char", strconv.Itoa(int(first)), strconv.Itoa(int(end)), strconv.Itoa(last)) }
	for r := range rune(utf8.MaxRune + 1) {
		n := last
		if utf8.ValidRune(r) {
			n = len(ctystrings.SafeKnownPrefix("-" + string(r)))
		}
		if n != last {
			if last >= 0 {
				run(r - 1)
			}
			first, last = r, n
		}
	}
	run(utf8.MaxRune)
}

// hexText gives the bytes of a text, or "-" if it has none, because a line of
// the data file must not end with a tab.
func hexText(s string) string {
	if s == "" {
		return "-"
	}
	return fmt.Sprintf("%x", s)
}

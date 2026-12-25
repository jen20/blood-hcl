package main

import (
	"bufio"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"unicode"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// Each row of scalar.tsv is one call of a function on strings, numbers or bools,
// or of a conversion: the kind of the row, the name of the function, the programs
// of the arguments with " ; " between them, the return type for these arguments,
// and the result. The kinds are "call" and "variadic", as in functions.go.
//
// The result of log and pow is a word "f:" with the bits of a float64, because the
// shortest text of a large float is not its exact value. The bits are those of the
// functions in float.go, because the last bit in go-cty depends on the processor.
//
// A name such as "to string list" is a conversion to the type of the program
// after "to".

// scalarFunction is a function and arguments that it accepts. The rows also have
// special arguments in the place of each of these.
type scalarFunction struct {
	name string
	f    function.Function
	// Programs of arguments, one list for each parameter.
	args [][]string
}

func wordsFor(texts ...string) []string {
	var words []string
	for _, s := range texts {
		words = append(words, stringWord(s))
	}
	return words
}

func numberWords(texts ...string) []string {
	var words []string
	for _, s := range texts {
		words = append(words, "n:"+s)
	}
	return words
}

// casedTexts gives texts with all characters that have a different case. Each
// character starts a word.
func casedTexts() []string {
	var texts []string
	var b strings.Builder
	n := 0
	for r := range rune(unicode.MaxRune + 1) {
		if unicode.ToUpper(r) == r && unicode.ToLower(r) == r && unicode.ToTitle(r) == r {
			continue
		}
		b.WriteString(string(r) + string(r) + " ")
		if n++; n%100 == 0 {
			texts = append(texts, b.String())
			b.Reset()
		}
	}
	return append(texts, b.String())
}

func scalarFunctions() []scalarFunction {
	texts := wordsFor(
		"", "a", "hello", "Hello World", "ß straße", "ǆ ǅ Ǆ ŉ", "İstanbul ı", "ΣΑΣ σας", "ᾳ ᾼ", "a_b-c.d 1st a1b",
		"é e\u0301\u0323 x", "👨‍👩‍👧‍👦🇬🇧🇫🇷🇩", "\r\n\n\r", "a\r\nb\r\n", "a\nb\n\nc", "\u0915\u094d\u0937 \u1100\u1161\u11a8",
		" \t\u00a0 mid dle \u3000\u2028\u0085", "\u200bzero\ufeff", "hello\u2003world\u180ex", "\u0301x", "日本語", "\x00\x7f\a", `q"u\o`, "a,b,,c", ",",
	)
	numbers := numberWords(
		"0", "-0", "1", "-1", "2", "0.5", "-0.5", "1.5", "-1.5", "2.999999999999999999999999", "1e30", "-1e30", "1e400", "1e-400", "inf", "-inf",
		"9223372036854775807", "9223372036854775808", "-9223372036854775808", "-9223372036854775809", "0.1", "123456789.987654321",
	)
	few := numberWords("0", "1", "-3", "2.5", "inf", "-inf")
	bools := []string{"true", "false"}
	lists := []string{
		"string emptylist", "s:b s:a s:c [3]", "s:a [1]", "s:b x: s:B s:a s:a x:c3a9 s:10 s:9 [8]", "string null s:a [2]", "s:a string null [2]", "s:a string unknown [2]",
		"string null string unknown [2]", "s:a mark/x s:b [2]", "string list notnull len>=2 len<=4", "string list unknown len<=3", "string list notnull len>=2 len<=2",
	}
	anything := []string{
		"s:a", "s:true", "s:1", "s:1.50", "s:x\"y", "n:1", "n:1.5", "true", "string null", "number null", "bool null", "dynamic null", "s:a [1]", "s:a s:b (2)", "(0)",
		"n:1 true (2)", "s:a <k>", "n:1 true <a,b>", "s:a {k}", "s:a #1", "s:b s:a s:b [3]", "string emptylist", "dynamic emptylist", "s:a mark/x [1] mark/y", "s:a string unknown [2]",
		"string list unknown", "string unknown ^ab", "number unknown >=1 <=5", "string notnull", "dynamic unknown", "s:a n:1 [1] (2)", "c:door:7", "<>",
	}
	offsets := numberWords("0", "1", "2", "4", "5", "6", "-1", "-2", "-5", "-9", "1.5", "1e30", "9223372036854775807", "-9223372036854775808")
	digits := wordsFor("0", "-0", "+12", "12", "ff", "FF", "-Zz", "aZ", "Az", "z", "Z", "", "-", "1_0", "0x10", " 1", "é", "1 2", "zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz", "111111111111111111111111111111111111111111111111111111111111111111", "8", "0000000000000000000000000000000000000000001")
	bases := numberWords("10", "2", "8", "16", "35", "36", "37", "61", "62", "1", "63", "0", "-10", "10.5")
	seps := wordsFor("", ",", "l", "lo", "é", "\u0301", ", ")
	cuts := wordsFor("", "h", "he", "oleh", "lo", "é", " \t", "日", "語", "hello world!")

	all := []scalarFunction{
		{"upper", stdlib.UpperFunc, [][]string{texts}},
		{"lower", stdlib.LowerFunc, [][]string{texts}},
		{"title", stdlib.TitleFunc, [][]string{texts}},
		{"strrev", stdlib.ReverseFunc, [][]string{texts}},
		{"strlen", stdlib.StrlenFunc, [][]string{append([]string{"string unknown ^e\u0301x", "string notnull ^ab"}, texts...)}},
		{"substr", stdlib.SubstrFunc, [][]string{texts, offsets, offsets}},
		{"join", stdlib.JoinFunc, [][]string{seps, lists, lists}},
		{"join", stdlib.JoinFunc, [][]string{seps, lists}},
		{"join", stdlib.JoinFunc, [][]string{seps}},
		{"sort", stdlib.SortFunc, [][]string{lists}},
		{"split", stdlib.SplitFunc, [][]string{seps, texts}},
		{"chomp", stdlib.ChompFunc, [][]string{texts}},
		{"indent", stdlib.IndentFunc, [][]string{numberWords("0", "1", "4", "-1", "1.5"), texts}},
		{"trimspace", stdlib.TrimSpaceFunc, [][]string{texts}},
		{"trim", stdlib.TrimFunc, [][]string{texts, cuts}},
		{"trimprefix", stdlib.TrimPrefixFunc, [][]string{texts, cuts}},
		{"trimsuffix", stdlib.TrimSuffixFunc, [][]string{texts, cuts}},

		{"abs", stdlib.AbsoluteFunc, [][]string{numbers}},
		{"negate", stdlib.NegateFunc, [][]string{numbers}},
		{"int", stdlib.IntFunc, [][]string{numbers}},
		{"ceil", stdlib.CeilFunc, [][]string{numbers}},
		{"floor", stdlib.FloorFunc, [][]string{numbers}},
		{"signum", stdlib.SignumFunc, [][]string{numbers}},
		{"add", stdlib.AddFunc, [][]string{numbers, few}},
		{"subtract", stdlib.SubtractFunc, [][]string{numbers, few}},
		{"multiply", stdlib.MultiplyFunc, [][]string{numbers, few}},
		{"divide", stdlib.DivideFunc, [][]string{numbers, few}},
		{"modulo", stdlib.ModuloFunc, [][]string{numbers, few}},
		{"greaterthan", stdlib.GreaterThanFunc, [][]string{numbers, few}},
		{"greaterthanorequalto", stdlib.GreaterThanOrEqualToFunc, [][]string{numbers, few}},
		{"lessthan", stdlib.LessThanFunc, [][]string{numbers, few}},
		{"lessthanorequalto", stdlib.LessThanOrEqualToFunc, [][]string{numbers, few}},
		{"min", stdlib.MinFunc, [][]string{few, numbers}},
		{"min", stdlib.MinFunc, nil},
		{"max", stdlib.MaxFunc, [][]string{few, numbers}},
		{"max", stdlib.MaxFunc, nil},
		{"parseint", stdlib.ParseIntFunc, [][]string{digits, bases}},

		{"not", stdlib.NotFunc, [][]string{bools}},
		{"and", stdlib.AndFunc, [][]string{bools, bools}},
		{"or", stdlib.OrFunc, [][]string{bools, bools}},
		{"equal", stdlib.EqualFunc, [][]string{anything, anything}},
		{"notequal", stdlib.NotEqualFunc, [][]string{anything, anything}},
		{"coalesce", stdlib.CoalesceFunc, [][]string{anything, anything}},
		{"coalesce", stdlib.CoalesceFunc, [][]string{{"string null", "number null", "dynamic null"}, {"string null", "string unknown", "s:a"}, {"n:1", "bool null", "s:b"}}},
		{"coalesce", stdlib.CoalesceFunc, nil},
		{"assertnotnull", stdlib.AssertNotNullFunc, [][]string{anything}},
	}
	for _, t := range []string{
		"string", "number", "bool", "dynamic", "dynamic list", "dynamic set", "dynamic map", "string list", "number set", "bool map", "string string tuple/2", "string tuple/1",
		"string object/k", "number bool object/a,b", "string string object/a,b?", "string list tuple/1", "capsule/door",
	} {
		all = append(all, scalarFunction{"to " + t, stdlib.MakeToFunc(typeOf(t)), [][]string{anything}})
	}
	return all
}

// specialArguments are the arguments that a function gets in the place of each
// of its other ones.
var specialArguments = []string{
	"string null", "number null", "bool null", "string list null", "dynamic null", "string unknown", "number unknown", "bool unknown", "string list unknown", "dynamic unknown",
	"string notnull", "string unknown ^ab", "number unknown >=1 <=5", "string null mark/n", "number unknown mark/u", "bool unknown mark/u", "string unknown mark/u", "dynamic unknown mark/d",
	"s:x mark/a", "n:1 mark/a", "true mark/a", "false mark/a", "s:x mark/a [1] mark/b", "s:x", "n:1", "true", "n:1 [1]", "s:x <a>",
}

// scalarCalls gives the lists of arguments for a function. The lists are all
// combinations, or a sample if there are too many.
func scalarCalls(rnd *rand.Rand, f scalarFunction) [][]string {
	const most = 420
	calls := [][]string{{}}
	for _, choices := range f.args {
		var next [][]string
		for _, call := range calls {
			for _, choice := range choices {
				next = append(next, append(call[:len(call):len(call)], choice))
			}
		}
		calls = next
	}
	if len(calls) > most {
		rnd.Shuffle(len(calls), func(i, j int) { calls[i], calls[j] = calls[j], calls[i] })
		calls = calls[:most]
	}
	for at := range f.args {
		for i, special := range specialArguments {
			call := make([]string, len(f.args))
			for j, choices := range f.args {
				call[j] = choices[(i+1)%len(choices)]
			}
			call[at] = special
			calls = append(calls, call)
			if at > 0 {
				pair := append([]string{}, call...)
				pair[at-1] = specialArguments[rnd.Intn(len(specialArguments))]
				calls = append(calls, pair)
			}
		}
	}
	return append(calls, append(strings.Fields(strings.Repeat("s:x ", len(f.args))), "s:y"))
}

// portableResult gives the word for a result of log or pow that is the same on
// every machine. It must be next to the result of go-cty.
func portableResult(name string, args []cty.Value, result cty.Value) string {
	operand := func(v cty.Value) float64 {
		plain, _ := v.Unmark()
		x, _ := plain.AsBigFloat().Float64()
		return x
	}
	x, y := operand(args[0]), operand(args[1])
	want := portablePow(x, y)
	if name == "log" {
		want = portableLog(x) / portableLog(y)
	}
	if got := operand(result); got != want && math.Abs(got-want) > 1e-15*math.Abs(want) {
		panic(fmt.Sprintf("%s of %v and %v is %v in go-cty, and not %v", name, x, y, got, want))
	}
	_, marks := result.Unmark()
	return "f:" + strconv.FormatUint(math.Float64bits(want), 10) + markWords(marks)
}

func stdlibScalar(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	call := func(name string, f function.Function, programs []string) {
		args := make([]cty.Value, 0, len(programs))
		for _, p := range programs {
			args = append(args, valueOf(p))
		}
		ty := settled(func() string {
			t, err := f.ReturnTypeForValues(args)
			if err != nil {
				return callError(err)
			}
			return programForType(t)
		})
		result := settled(func() string {
			v, err := f.Call(args)
			if err != nil {
				return callError(err)
			}
			if (name == "log" || name == "pow") && v.IsKnown() {
				return portableResult(name, args, v)
			}
			return programFor(v)
		})
		kind := "call"
		if variadicProblem(f, args) {
			kind = "variadic"
		}
		// The writer keeps the first error, and Flush returns it.
		_, _ = fmt.Fprintln(w, strings.Join([]string{kind, name, strings.Join(programs, " ; "), ty, result}, "\t"))
	}

	rnd := rand.New(rand.NewSource(20))
	for _, f := range scalarFunctions() {
		for _, programs := range scalarCalls(rnd, f) {
			call(f.name, f.f, programs)
		}
	}
	for _, s := range casedTexts() {
		word := stringWord(s)
		call("upper", stdlib.UpperFunc, []string{word})
		call("lower", stdlib.LowerFunc, []string{word})
		call("title", stdlib.TitleFunc, []string{word})
	}

	// Many operands for the functions that calculate with a float64.
	floats := []string{
		"0", "-0", "1", "-1", "2", "-2", "3", "10", "-10", "0.5", "-0.5", "1.1", "0.9", "1e-5", "1000", "1024", "-3.5", "63", "1e300", "-1e300", "1e-300", "5e-324", "1e-310",
		"1e400", "1e-400", "inf", "-inf", "9007199254740993", "1e19", "1e20", "-1e19", "1.0000000001", "2.718281828459045", "709.5", "-745", "0.3333333333333333333333",
	}
	for range 24 {
		floats = append(floats, strconv.FormatFloat(rnd.ExpFloat64()*float64(1+rnd.Intn(30)), 'f', 1+rnd.Intn(12), 64))
	}
	for _, x := range floats {
		for _, y := range floats {
			call("log", stdlib.LogFunc, []string{"n:" + x, "n:" + y})
			call("pow", stdlib.PowFunc, []string{"n:" + x, "n:" + y})
		}
	}
	for _, special := range specialArguments {
		call("log", stdlib.LogFunc, []string{special, "n:2"})
		call("log", stdlib.LogFunc, []string{"n:8", special})
		call("pow", stdlib.PowFunc, []string{special, "n:2"})
		call("pow", stdlib.PowFunc, []string{"n:8", special})
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

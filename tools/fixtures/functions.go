package main

import (
	"bufio"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

// Each row of functions.tsv is one call: a description of the function, the
// programs of the arguments with " ; " between them, the return type for these
// arguments, and the result.
//
// The description is a list of parameters with ", " between them, then " => "
// and what the function does. A parameter is a program for its type, and then
// "+" with a letter for each special argument that it allows: n for null, u for
// unknown, d for dynamic and m for marked. A variadic parameter starts with
// "...". newFunction describes the words after "=>".
//
// For a variadic argument that does not conform to its parameter, Go gives the
// index among the variadic arguments. These rows have the kind "variadic", and
// all others have the kind "call".

func parameterOf(text string) function.Parameter {
	program, flags, _ := strings.Cut(text, "+")
	return function.Parameter{
		Type:             typeOf(program),
		AllowNull:        strings.Contains(flags, "n"),
		AllowUnknown:     strings.Contains(flags, "u"),
		AllowDynamicType: strings.Contains(flags, "d"),
		AllowMarked:      strings.Contains(flags, "m"),
	}
}

// newFunction makes the function for a description. The first word after "=>"
// is one of these:
//
//   - echo: gives a tuple of the arguments.
//   - peek: gives the number 1 if the first argument is the string "x", true if
//     it is another string, and otherwise the first argument. So the return
//     type depends on the value.
//   - count: gives the number of arguments as a string, or a null string if one
//     of them is null.
//   - wrong: gives a value of a different type than the return type.
//   - fail-type, fail-type-arg, fail-run, fail-run-arg: gives an error, about the
//     last argument or not, from the type function or from the implementation.
//
// Then can follow "notnull" for a refinement of the result, and "unpredictable".
func newFunction(description string) function.Function {
	list, does, _ := strings.Cut(description, " => ")
	spec := &function.Spec{}
	if list != "" {
		for text := range strings.SplitSeq(list, ", ") {
			if rest, ok := strings.CutPrefix(text, "..."); ok {
				p := parameterOf(rest)
				spec.VarParam = &p
				continue
			}
			spec.Params = append(spec.Params, parameterOf(text))
		}
	}
	words := strings.Fields(does)
	spec.Type = func(args []cty.Value) (cty.Type, error) {
		switch words[0] {
		case "echo":
			return cty.TupleVal(args).Type(), nil
		case "peek":
			if v := args[0]; !v.IsMarked() && v.IsKnown() && !v.IsNull() && v.Type() == cty.String {
				if v.AsString() == "x" {
					return cty.Number, nil
				}
				return cty.Bool, nil
			}
			return cty.DynamicPseudoType, nil
		case "wrong":
			return cty.Bool, nil
		case "fail-type":
			return cty.NilType, errors.New("no type")
		case "fail-type-arg":
			return cty.NilType, function.NewArgErrorf(len(args)-1, "no type")
		}
		return cty.String, nil
	}
	spec.Impl = func(args []cty.Value, ty cty.Type) (cty.Value, error) {
		switch words[0] {
		case "echo":
			return cty.TupleVal(args), nil
		case "peek":
			switch ty {
			case cty.Number:
				return cty.NumberIntVal(1), nil
			case cty.Bool:
				return cty.True, nil
			}
			return args[0], nil
		case "fail-run":
			return cty.NilVal, errors.New("no value")
		case "fail-run-arg":
			return cty.NilVal, function.NewArgErrorf(len(args)-1, "no value")
		}
		if slices.ContainsFunc(args, cty.Value.IsNull) {
			return cty.NullVal(cty.String), nil
		}
		return cty.StringVal(strconv.Itoa(len(args))), nil
	}
	if strings.Contains(does, " notnull") {
		spec.RefineResult = func(b *cty.RefinementBuilder) *cty.RefinementBuilder { return b.NotNull() }
	}
	f := function.New(spec)
	if strings.Contains(does, " unpredictable") {
		return function.Unpredictable(f)
	}
	return f
}

func callError(err error) string {
	var bug function.PanicError
	if errors.As(err, &bug) {
		return failed
	}
	var arg function.ArgError
	if errors.As(err, &arg) {
		return fmt.Sprintf("argument %d: %s", arg.Index, err)
	}
	return "error " + err.Error()
}

// variadicProblem says if the first problem is a variadic argument that does not
// conform to its parameter.
func variadicProblem(f function.Function, args []cty.Value) bool {
	params := f.Params()
	if len(args) < len(params) {
		return false
	}
	for i, v := range args {
		p := f.VarParam()
		if i < len(params) {
			p = &params[i]
		}
		if p == nil || v.IsNull() && !p.AllowNull {
			return false
		}
		if v.Type() == cty.DynamicPseudoType {
			if !p.AllowDynamicType {
				return false
			}
			continue
		}
		if v.Type().TestConformance(p.Type) != nil {
			return i >= len(params)
		}
	}
	return false
}

// valuesOf gives the values that the programs build.
func valuesOf(programs []string) []cty.Value {
	values := make([]cty.Value, 0, len(programs))
	for _, p := range programs {
		values = append(values, valueOf(p))
	}
	return values
}

// callResults calls a function. It gives the kind of the row, and the texts for
// the type and the value of the result. show gives the text of a value.
func callResults(f function.Function, args []cty.Value, show func(cty.Value) string) (kind, ty, result string) {
	ty = settled(func() string {
		t, err := f.ReturnTypeForValues(args)
		if err != nil {
			return callError(err)
		}
		return programForType(t)
	})
	result = settled(func() string {
		v, err := f.Call(args)
		if err != nil {
			return callError(err)
		}
		return show(v)
	})
	kind = "call"
	if variadicProblem(f, args) {
		kind = "variadic"
	}
	return kind, ty, result
}

func functions(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	call := func(description string, programs ...string) {
		f := newFunction(description)
		kind, ty, result := callResults(f, valuesOf(programs), programFor)
		line(kind, description, strings.Join(programs, " ; "), ty, result)
	}

	var flags []string
	for i := range 16 {
		word := "+"
		for bit, letter := range []string{"n", "u", "d", "m"} {
			if i>>bit&1 == 1 {
				word += letter
			}
		}
		flags = append(flags, word)
	}
	values := []string{
		"s:x", "s:y", "string null", "string unknown", "string notnull", "string unknown ^ab", "dynamic unknown", "dynamic null", "n:1", "s:x mark/a",
		"string null mark/a", "string unknown mark/a mark/b", "dynamic unknown mark/a", "s:x mark/a [1] mark/b", "string unknown [1]", "dynamic list unknown",
		"string emptylist", "n:1 s:x mark/c <a,b>",
	}
	behaviors := []string{"echo", "peek", "count", "count notnull", "echo unpredictable", "count notnull unpredictable"}
	types := []string{"string", "dynamic", "string list", "dynamic list"}
	for _, t := range types {
		for _, flag := range flags {
			for i, does := range behaviors {
				for j, v := range values {
					if i < 1 || (i+j)%3 == 0 {
						call(t+" "+flag+" => "+does, v)
					}
				}
			}
		}
	}
	for _, does := range append(behaviors, "wrong", "wrong notnull", "fail-type", "fail-type-arg", "fail-run", "fail-run-arg", "fail-run unpredictable", "fail-type unpredictable") {
		for _, list := range []string{"string +", "string +, dynamic +n", "string +, ...string +", "...string +u", "string +m, ...dynamic list +dn"} {
			call(list+" => "+does, "s:x", "s:y")
			call(list+" => "+does, "s:x", "s:y mark/a", "string unknown mark/b")
			call(list+" => "+does, "s:x")
			call(list+" => "+does, "s:x", "n:1")
			call(list+" => "+does, "s:x", "s:y [1]", "n:1 [1]")
			call(list+" => "+does, "s:x mark/a", "s:y mark/b [1]", "dynamic unknown mark/c", "bool null")
			if does != "peek" && !strings.Contains(does, "-arg") {
				call(list + " => " + does)
			}
		}
	}
	deep := "s:x [1] {k} <a> n:1 (2)"
	call(" => echo")
	call(" => count", "s:x")
	call("string number object/a,b tuple/1 +, ...string list map object/a dynamic tuple/2 + => echo", "s:x s:x <a,b> (1)")
	call("string number object/a,b tuple/1 +, ...number list map object/a dynamic tuple/2 + => echo", "s:x n:1 <a,b> (1)", deep)
	call("string number list object/a,b tuple/1 + => echo", "s:x s:x [1] <a,b> (1)")
	call("string list map object/a dynamic tuple/2 + => echo", deep)

	rnd := rand.New(rand.NewSource(8))
	for range 1500 {
		param := func() string { return types[rnd.Intn(len(types))] + " " + flags[rnd.Intn(len(flags))] }
		var list, programs []string
		n := rnd.Intn(3)
		for range n {
			list = append(list, param())
		}
		if rnd.Intn(2) == 0 {
			list = append(list, "..."+param())
			n += rnd.Intn(3)
		}
		for i := range n {
			t := typeOf("string")
			if i < len(list) {
				t = typeOf(strings.TrimPrefix(strings.Split(list[i], "+")[0], "..."))
			}
			if rnd.Intn(8) == 0 {
				programs = append(programs, values[rnd.Intn(len(values))])
				continue
			}
			p := randomValue(rnd, t)
			if rnd.Intn(3) == 0 {
				p = withMarks(rnd, p)
			}
			programs = append(programs, p)
		}
		does := behaviors[rnd.Intn(len(behaviors))]
		if n == 0 {
			does = "echo"
		}
		call(strings.Join(list, ", ")+" => "+does, programs...)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

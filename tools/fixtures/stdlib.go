package main

import (
	"bufio"
	"fmt"
	"iter"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function"
)

// stdlibRows writes the results of functions of the standard library of go-cty.
// Each area of the library has its own file, in cty/stdlib/testdata.
//
// Each row is one call: a kind, the name of the function in Blood, the programs of
// the arguments with " ; " between them, the return type for these arguments, and
// the result. containers.go describes the programs. As in functions.tsv, the kind
// is "variadic" if Go counts the index of an argument from the first variadic
// argument, and otherwise "call". An area can have more kinds for results that differ
// from Blood, and tests of its own for them.
type stdlibRows struct {
	out *os.File
	w   *bufio.Writer
}

func newStdlibRows(path string) (*stdlibRows, error) {
	out, err := os.Create(path)
	if err != nil {
		return nil, err
	}
	return &stdlibRows{out, bufio.NewWriter(out)}, nil
}

func (r *stdlibRows) call(name string, f function.Function, programs ...string) {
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
		return programFor(v)
	})
	kind := "call"
	switch {
	case variadicProblem(f, args):
		kind = "variadic"
	case name == "setproduct" && canBeEmpty(args) && strings.Contains(result, " len>=1"):
		// Go gives a wrong bound here.
		kind = "empty"
	}
	// The writer keeps the first error, and Flush returns it.
	_, _ = fmt.Fprintln(r.w, strings.Join([]string{kind, name, strings.Join(programs, " ; "), ty, result}, "\t"))
}

func (r *stdlibRows) close() error {
	if err := r.w.Flush(); err != nil {
		return err
	}
	return r.out.Close()
}

// ordered gives the entries of a map in the order of their names, so that each
// run writes the same rows.
func ordered[V any](all map[string]V) iter.Seq2[string, V] {
	return func(yield func(string, V) bool) {
		for _, name := range slices.Sorted(maps.Keys(all)) {
			if !yield(name, all[name]) {
				return
			}
		}
	}
}

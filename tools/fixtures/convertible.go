package main

import (
	"bufio"
	"errors"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"reflect"
	"slices"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	"github.com/zclconf/go-cty/cty/gocty"
)

// The rows of convertible.tsv are about the package gocty. cty/convertible_tests.blood
// has a type for each name in goTargets. The rows are:
//
//	type TARGET TYPE                 the implied type
//	direct TARGET PROGRAM RESULT     a conversion without a look at the type before
//	convert TARGET PROGRAM RESULT    the same after a conversion to the implied type
//
// The programs are those of containers.go. A result is the program for the value
// that the Go value converts back to, or "at PATH" for an error.
// The path "-" is the value itself.
// The word "error" stands for a panic.

type goInner struct {
	A int64   `cty:"a"`
	B *string `cty:"b"`
}

type goOuter struct {
	Inner goInner            `cty:"inner"`
	List  []goInner          `cty:"list"`
	Some  *goInner           `cty:"some"`
	Table map[string]goInner `cty:"table"`
	Any   cty.Value          `cty:"any"`
}

var goTargets = []struct {
	name string
	of   reflect.Type
}{
	{"bool", reflect.TypeFor[bool]()},
	{"str", reflect.TypeFor[string]()},
	{"i8", reflect.TypeFor[int8]()},
	{"i16", reflect.TypeFor[int16]()},
	{"i32", reflect.TypeFor[int32]()},
	{"i64", reflect.TypeFor[int64]()},
	{"u8", reflect.TypeFor[uint8]()},
	{"u16", reflect.TypeFor[uint16]()},
	{"u32", reflect.TypeFor[uint32]()},
	{"u64", reflect.TypeFor[uint64]()},
	{"f32", reflect.TypeFor[float32]()},
	{"f64", reflect.TypeFor[float64]()},
	{"value", reflect.TypeFor[cty.Value]()},
	{"option_i64", reflect.TypeFor[*int64]()},
	{"option_value", reflect.TypeFor[*cty.Value]()},
	{"option_list", reflect.TypeFor[*[]string]()},
	{"option_inner", reflect.TypeFor[*goInner]()},
	{"list_str", reflect.TypeFor[[]string]()},
	{"list_option_i64", reflect.TypeFor[[]*int64]()},
	{"list_list_i64", reflect.TypeFor[[][]int64]()},
	{"list_value", reflect.TypeFor[[]cty.Value]()},
	{"list_inner", reflect.TypeFor[[]goInner]()},
	{"map_i64", reflect.TypeFor[map[string]int64]()},
	{"map_list_str", reflect.TypeFor[map[string][]string]()},
	{"map_value", reflect.TypeFor[map[string]cty.Value]()},
	{"inner", reflect.TypeFor[goInner]()},
	{"outer", reflect.TypeFor[goOuter]()},
}

// withoutNil gives a nil slice or map no elements, and makes a pointer to one
// nil. In Blood, a Vec cannot be nil, and a null value for an Option is none.
func withoutNil(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		if inner := v.Elem(); (inner.Kind() == reflect.Slice || inner.Kind() == reflect.Map) && inner.IsNil() {
			v.SetZero()
			return
		}
		withoutNil(v.Elem())
	case reflect.Slice:
		if v.IsNil() {
			v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		}
		for i := range v.Len() {
			withoutNil(v.Index(i))
		}
	case reflect.Map:
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		for _, key := range v.MapKeys() {
			// An element of a map cannot change in place.
			element := reflect.New(v.Type().Elem()).Elem()
			element.Set(v.MapIndex(key))
			withoutNil(element)
			v.SetMapIndex(key, element)
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[cty.Value]() {
			if v.Interface().(cty.Value) == cty.NilVal {
				v.Set(reflect.ValueOf(cty.DynamicVal))
			}
			return
		}
		for i := range v.NumField() {
			withoutNil(v.Field(i))
		}
	}
}

// errorPlace gives the path of an error.
func errorPlace(err error) string {
	var at cty.PathError
	if errors.As(err, &at) && pathText(at.Path) != "" {
		return "at " + pathText(at.Path)
	}
	return "at -"
}

// throughGo converts a value to a Go value and back.
func throughGo(v cty.Value, target reflect.Type, implied cty.Type) string {
	into := reflect.New(target)
	if err := gocty.FromCtyValue(v, into.Interface()); err != nil {
		return errorPlace(err)
	}
	withoutNil(into.Elem())
	back, err := gocty.ToCtyValue(into.Elem().Interface(), implied)
	if err != nil {
		return "no value"
	}
	return programFor(back)
}

func convertible(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	programs := []string{
		"true", "bool null", "bool unknown", "true mark/a", "s:x", "s:", "s:true", "s:12", "s:1.5", "string null", "string unknown", "s:x mark/a", "dynamic null", "dynamic unknown",
		"n:0", "n:-0", "n:1.5", "n:127", "n:128", "n:-128", "n:-129", "n:255", "n:256", "n:32767", "n:32768", "n:-32769", "n:65535", "n:65536", "n:2147483647", "n:2147483648", "n:-2147483649",
		"n:4294967295", "n:4294967296", "n:9223372036854775807", "n:9223372036854775808", "n:-9223372036854775808", "n:-9223372036854775809", "n:18446744073709551615", "n:18446744073709551616",
		"n:0.1", "n:3.4028234663852886e38", "n:1e308", "n:1e309", "n:-1e309", "n:1e-400", "n:16777217", "n:9007199254740993", "number null", "number unknown", "n:1 mark/a",
		"number emptylist", "string emptylist", "number emptyset", "number emptymap", "(0)", "<>", "number list null", "string list unknown", "string set null", "string map null", "number map unknown",
		"s:a s:b [2]", "s:b s:a #2", "n:1 n:2 [2]", "n:1 number null [2]", "n:1 number unknown [2]", "n:1 n:1.5 [2]", "n:1 n:1.5 #2", "n:1 [1] n:2 n:3 [2] [2]", "n:1 [1] number list null [2]",
		"n:1 s:a (2)", "s:1 n:2 (2)", "n:1 n:2 [2] mark/a", "n:1 mark/a n:2 [2]", "s:a mark/a [1]", "n:1 n:2 {a,b}", "s:x {a} [1]", "s:x string null {a,b}",
		"s:a [1] string emptylist {x,y}", "s:a [1] string list null {x,y}", "n:1 n:1.5 {a,b}",
		"n:1 s:x <a,b>", "n:1 string null <a,b>", "number null s:x <a,b>", "n:1 <a>", "s:x <b>", "n:1 s:x true <a,b,c>", "s:1 n:2 <a,b>", "n:1.5 s:x <a,b>", "n:1 string unknown <a,b>", "n:1 s:x <a,b> mark/m",
		"n:1 s:x (2)", "n:1 (1)", "s:x n:1 (2)", "number string object/a,b null", "number string object/a,b unknown", "n:1 s:x <a,b> n:2 string null <a,b> [2]", "number string object/a,b emptylist",
		"n:1 s:x <a,b> n:1.5 string null <a,b> [2]",
	}
	inner := "n:1 s:x <a,b>"
	outer := func(list, some, table, any string) string {
		return strings.Join([]string{inner, list, some, table, any, "<inner,list,some,table,any>"}, " ")
	}
	programs = append(programs,
		outer(inner+" [1]", inner, inner+" {k}", "true"),
		outer("number string object/a,b emptylist", "number string object/a,b null", "number string object/a,b emptymap", "dynamic null"),
		outer("number string object/a,b list null", "number string object/a,b null", "number string object/a,b map null", "string unknown"),
		outer(inner+" n:1.5 s:x <a,b> [2]", inner, inner+" {k}", "true mark/a"),
		outer(inner+" [1]", inner, "n:1 s:x <a,b> n:1.5 s:x <a,b> {k,l}", "n:1 [1]"),
		inner+" "+inner+" <inner,some>",
	)
	rnd := rand.New(rand.NewSource(17))
	for range 150 {
		programs = append(programs, randomValue(rnd, typeOf(randomType(rnd, 2))))
	}

	for _, target := range goTargets {
		implied, err := gocty.ImpliedType(reflect.New(target.of).Interface())
		if err != nil {
			return err
		}
		line("type", target.name, programForType(implied))
		// Random values for the type show more than random values of any type.
		all := slices.Clone(programs)
		// randomValue knows only objects with the attributes a and b.
		if target.name != "outer" {
			for range 60 {
				all = append(all, randomValue(rnd, implied))
			}
		}
		slices.Sort(all)
		for _, p := range slices.Compact(all) {
			v := valueOf(p)
			direct := settled(func() string { return throughGo(v, target.of, implied) }, v.Type())
			line("direct", target.name, p, direct)
			result := settled(func() string {
				converted, err := convert.Convert(v, implied)
				if err != nil {
					return errorPlace(err)
				}
				return throughGo(converted, target.of, implied)
			}, v.Type(), implied)
			if result != direct {
				line("convert", target.name, p, result)
			}
		}
	}
	for _, text := range []string{"0", "1.5", "123456789012345678901234567890", "1e400"} {
		v := valueOf("n:" + text)
		var f big.Float
		if err := gocty.FromCtyValue(v, &f); err != nil {
			return err
		}
		line("direct", "number", "n:"+text, programFor(cty.NumberVal(&f)))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

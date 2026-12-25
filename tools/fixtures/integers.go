package main

import (
	"bufio"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// integers writes the whole numbers that go-cty makes from other numbers and
// from digits. Each row has the operation, the number or the text, the base for
// "digits", and the exact result.
func integers(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	rnd := rand.New(rand.NewSource(20))
	number := func(name string, f func(cty.Value) (cty.Value, error), text string, v cty.Value) {
		result, err := f(own(v))
		if err != nil {
			panic(err)
		}
		// The writer keeps the first error, and Flush returns it.
		_, _ = fmt.Fprintf(w, "%s\t%s\t\t%s\n", name, text, exact(result))
	}
	all := func(text string, v cty.Value) {
		// An error in Go.
		if !v.AsBigFloat().IsInf() {
			number("trunc", stdlib.Int, text, v)
		}
		number("floor", stdlib.Floor, text, v)
		number("ceil", stdlib.Ceil, text, v)
	}
	texts := []string{
		"0", "-0", "0.5", "-0.5", "1", "-1", "1.5", "-1.5", "1e-400", "-1e-400", "1e400", "inf", "-inf", "0.99999999999999999999999999999999999999999999", "18446744073709551615.5", "-18446744073709551616.5",
		"13407807929942597099574024998205846127479365820592393377723561443721764030073546976801874298166903427690031858186486050853753882811946569946433649006084095.5",
	}
	for range 60 {
		texts = append(texts, fmt.Sprintf("%s%d.%de%d", []string{"", "-"}[rnd.Intn(2)], rnd.Int63(), rnd.Int63(), rnd.Intn(60)-25))
	}
	for _, s := range texts {
		all(s, cty.MustParseNumberVal(s))
	}
	for _, f := range []float64{0.5, -0.5, 1.5, -2.75, 4503599627370495.5, -4503599627370495.5, 1e300} {
		all("f:"+strconv.FormatUint(math.Float64bits(f), 10), cty.NumberFloatVal(f))
	}

	const digits = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	parse := func(text string, base int) {
		result := failed
		if v, err := stdlib.ParseInt(cty.StringVal(text), cty.NumberIntVal(int64(base))); err == nil {
			result = exact(v)
		}
		_, _ = fmt.Fprintf(w, "digits\t%s\t%d\t%s\n", text, base, result)
	}
	for base := range 65 {
		for _, s := range []string{"", "+", "-", "-0", "+1", "--1", "01", "9", "a", "Z", "z", "1_1", "1.0", " 1"} {
			parse(s, base)
		}
		if base < 2 || base > 62 {
			continue
		}
		for _, n := range []int{1, 7, 12, 13, 40, 63, 64, 65, 129, 700} {
			var b strings.Builder
			for range n {
				b.WriteByte(digits[rnd.Intn(base)])
			}
			parse(b.String(), base)
			parse("-"+strings.ToUpper(b.String()), base)
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

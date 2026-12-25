package main

import (
	"bufio"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os"
	"strconv"

	"github.com/zclconf/go-cty/cty"
)

// formats writes numbers as text with a precision. Each row is a number, the
// letter of the style, the precision or "none", and the text. The rows with the
// style "base" have the base in place of the precision.
func formats(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...any) { _, _ = fmt.Fprintf(w, "%v\t%v\t%v\t%v\n", fields...) }

	texts := []string{
		"0", "-0", "1", "-1", "5", "9.5", "0.5", "0.05", "0.95", "0.995", "1.5", "2.5", "0.1", "1.1", "99.9999", "123456", "1234567", "999999.5",
		"0.0001", "0.00001", "0.000099999", "100", "1e5", "1e6", "1e20", "1e21", "1e-7", "-1e100", "1.5e-300", "7.3e-3000", "9.99999e4000", "3e617", "1p-2048",
		"1p-2049", "1p3000", "3p-3000", "-Inf", "inf", "340282366920938463463374607431768211455", "255", "-4096",
		"3.14159265358979323846264338327950288419716939937510582097494459230781640628620899862803482534211706798214808651",
	}
	rnd := rand.New(rand.NewSource(22))
	for range 30 {
		texts = append(texts, fmt.Sprintf("%d.%de%d", rnd.Intn(1000), rnd.Intn(1000000), rnd.Intn(80)-40))
	}
	for _, text := range texts {
		f := cty.MustParseNumberVal(text).AsBigFloat()
		for _, style := range "efg" {
			line(text, string(style), "none", f.Text(byte(style), -1))
			for _, prec := range []int{0, 1, 2, 3, 6, 17, 155, 199, 200, 260} {
				line(text, string(style), prec, f.Text(byte(style), prec))
			}
		}
		if f.IsInt() {
			i, _ := f.Int(nil)
			for _, base := range []int{2, 8, 10, 16, 36} {
				line(text, "base", base, i.Text(base))
			}
		}
	}
	for _, text := range []string{"0.1", "0.3", "1e23", "5e-324", "2.5", "1.7976931348623157e308"} {
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return err
		}
		for _, style := range "efg" {
			for _, prec := range []int{-1, 0, 3, 20} {
				name := strconv.Itoa(prec)
				if prec < 0 {
					name = "none"
				}
				line("f:"+strconv.FormatUint(math.Float64bits(v), 10), string(style), name, big.NewFloat(v).Text(byte(style), prec))
			}
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

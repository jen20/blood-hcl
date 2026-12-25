// Command fixtures writes the results of go-cty that the Blood tests compare
// with. Run it from the root of the repository:
//
//	nix develop .#fixtures -c go -C tools/fixtures run . ../../cty/testdata
//
// With the flag -nfc it writes the tables for Unicode characters and the test
// data for normalization instead. It downloads the test data from unicode.org.
//
// With the flag -only NAME it writes only the file with that name. This flag also
// works together with -hcl.
//
// With the flag -hcl it writes the tables and the results of HCL instead, for
// the directory ../../hcl/testdata.
//
// With the flag -edits SEED it writes only the random changes of files, with that
// seed, for the directory ../../hcl/write/testdata. The flag -literals SEED does the
// same for the random values and structs.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"log"
	"math"
	"math/big"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"

	"github.com/zclconf/go-cty/cty"
)

func main() {
	tables := flag.Bool("nfc", false, "write the tables for Unicode normalization and their test data")
	syntax := flag.Bool("hcl", false, "write the tables and the results of HCL")
	only := flag.String("only", "", "write only the file with this name, such as numbers.tsv")
	edits := flag.Int64("edits", 0, "write only the random changes of files, with this seed")
	literals := flag.Int64("literals", 0, "write only the random values and structs, with this seed")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: fixtures [-nfc | -hcl | -edits SEED | -literals SEED | -only NAME] DIR")
	}
	dir := flag.Arg(0)
	if *edits != 0 {
		if err := writeFile(filepath.Join(dir, "edits.tsv"), hclEdits(*edits, 1500)); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *literals != 0 {
		if err := errors.Join(
			writeFile(filepath.Join(dir, "values.tsv"), hclValues(*literals, 1500)),
			writeFile(filepath.Join(dir, "encodings.tsv"), hclEncodings(*literals, 60)),
		); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *syntax {
		if err := hclFixtures(dir, *only); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *tables {
		if err := nfc(dir); err != nil {
			log.Fatal(err)
		}
		if err := printTables(filepath.Join(dir, "..", "print_tables.blood")); err != nil {
			log.Fatal(err)
		}
		if err := regexTables(filepath.Join(dir, "..", "stdlib", "regex_tables.blood")); err != nil {
			log.Fatal(err)
		}
		if err := caseTables(filepath.Join(dir, "..", "stdlib", "case_tables.blood")); err != nil {
			log.Fatal(err)
		}
		return
	}
	// Each area writes its own file.
	for name, write := range map[string]func(path string) error{
		"capsules.tsv":       capsules,
		"containers.tsv":     containers,
		"conversions.tsv":    conversions,
		"convertible.tsv":    convertible,
		"formats.tsv":        formats,
		"functions.tsv":      functions,
		"integers.tsv":       integers,
		"json.tsv":           jsonTexts,
		"marks.tsv":          valueMarks,
		"msgpack.tsv":        messagePack,
		"numbers.tsv":        numbers,
		"operations.tsv":     operations,
		"primitives.tsv":     primitives,
		"set_operations.tsv": setOperations,
		"sets.tsv":           sets,
		"walk.tsv":           walks,

		// The areas of the standard library have a directory of their own.
		"../stdlib/testdata/collections.tsv": collections,
		"../stdlib/testdata/dates.tsv":       dates,
		"../stdlib/testdata/encodings.tsv":   encodings,
		"../stdlib/testdata/format.tsv":      textFormats,
		"../stdlib/testdata/regex.tsv":       regexes,
		"../stdlib/testdata/scalar.tsv":      stdlibScalar,
	} {
		if *only != "" && *only != filepath.Base(name) {
			continue
		}
		if err := write(filepath.Join(dir, name)); err != nil {
			log.Fatal(err)
		}
	}
}

// exact describes a number without any loss: its sign, the hexadecimal
// mantissa without zero bits at the end, the power of two, and the precision.
func exact(v cty.Value) string {
	f := v.AsBigFloat()
	sign := "+"
	if f.Signbit() {
		sign = "-"
	}
	if f.IsInf() {
		return sign + "inf"
	}
	if f.Sign() == 0 {
		return fmt.Sprintf("%s0/%d", sign, f.Prec())
	}
	mant := new(big.Float)
	exp := f.MantExp(mant)
	bits := int(f.MinPrec())
	mant.SetMantExp(mant, bits)
	i, _ := mant.Int(nil)
	return fmt.Sprintf("%s%sp%d/%d", sign, i.Abs(i).Text(16), exp-bits, f.Prec())
}

// try gives "undefined" for an operation that makes go-cty panic.
func try(f func() cty.Value) (s string) {
	defer func() {
		if recover() != nil {
			s = "undefined"
		}
	}()
	return exact(f())
}

// own replaces an infinity with the object that go-cty compares with. Modulo
// panics for any other infinity.
func own(v cty.Value) cty.Value {
	switch f := v.AsBigFloat(); {
	case f.IsInf() && f.Signbit():
		return cty.NegativeInfinity
	case f.IsInf():
		return cty.PositiveInfinity
	default:
		return v
	}
}

func numbers(path string) error {
	texts := []string{
		"0", "-0", "1", "-1", "2", "3", "7", "10", "49", "100", "0.1", "0.2", "0.3", "-0.5", "1.1", "1.5", "2.5",
		"1.21", "4.35", "00012.500", ".5", "5.", "+3", "1e3", "1E-3", "1e+2", "1p10", "3p-4", "inf", "-Inf", "+inf",
		"123456789012345678901234567890", "0.000001", "9999999999999999999999", "18446744073709551615",
		"18446744073709551616", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
		"1.7976931348623157e308", "1.7976931348623159e308", "4.9e-324", "2.4e-324", "2.5e-324", "2.2250738585072011e-308",
		"1e100", "1e-100", "1e1000", "1e-1000", "1e10000", "7.3e-9000", "123.456e5000", "9.99999e-4000", "1e600000000", "-1e600000000", "1e-600000000", "1e646456993",
		"3.14159265358979323846264338327950288419716939937510582097494459230781640628620899862803482534211706798214808651",
		"13407807929942597099574024998205846127479365820592393377723561443721764030073546976801874298166903427690031858186486050853753882811946569946433649006084095",
		"13407807929942597099574024998205846127479365820592393377723561443721764030073546976801874298166903427690031858186486050853753882811946569946433649006084097",
	}
	bad := []string{
		"", "-", ".", "e1", "1e", "1e+", "1.2.3", "0x10", "1_000", " 1", "1 ", "nan", "NaN", "infinity", "INF", "--1",
		"1e99999999999", "1e-99999999999", "1e99999999999999999999999", "1e646456994", "abc", "1a", "0e99999999999",
		"0e9223372036854775807", "0e-9223372036854775808", "0e9223372036854775808", "0e-9223372036854775809", "0e99999999999999999999", "0e0000000000000000000000001",
	}
	rnd := rand.New(rand.NewSource(1))
	for range 60 {
		digits := make([]byte, 1+rnd.Intn(180))
		for i := range digits {
			digits[i] = byte('0' + rnd.Intn(10))
		}
		texts = append(texts, fmt.Sprintf("%c.%se%d", digits[0], digits, rnd.Intn(400)-200))
	}

	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
	for _, s := range bad {
		v, err := cty.ParseNumberVal(s)
		result := "error"
		if err == nil {
			result = exact(v)
		}
		line("parse\t%s\t\t%s\n", s, result)
	}

	type operand struct {
		text string
		v    cty.Value
	}
	var all []operand
	for _, s := range texts {
		v := cty.MustParseNumberVal(s)
		line("parse\t%s\t\t%s\n", s, exact(v))
		all = append(all, operand{s, v})
	}
	// Integers and floats have less precision than numbers from text.
	for _, n := range []int64{0, 1, 3, -7, 10, math.MaxInt64, math.MinInt64} {
		all = append(all, operand{"i:" + strconv.FormatInt(n, 10), cty.NumberIntVal(n)})
	}
	for _, f := range []float64{0.1, -2.5, 1e300, 5e-324, math.MaxFloat64, 1.0 / 3} {
		bits := strconv.FormatUint(math.Float64bits(f), 10)
		all = append(all, operand{"f:" + bits, cty.NumberFloatVal(f)})
	}
	for _, a := range all {
		f := a.v.AsBigFloat()
		if e := f.MantExp(nil); e < 40000 && e > -40000 {
			line("text\t%s\t\t%s\n", a.text, f.Text('f', -1))
		}
		d, _ := f.Float64()
		line("f64\t%s\t\t%d\n", a.text, math.Float64bits(d))
		line("int\t%s\t\t%t\n", a.text, f.IsInt())
		i, acc := f.Int64()
		whole := "none"
		if acc == big.Exact {
			whole = strconv.FormatInt(i, 10)
		}
		line("i64\t%s\t\t%s\n", a.text, whole)
	}
	for i, a := range all {
		for j, b := range all {
			// A sample of the pairs, to keep the file small.
			if (i*7+j)%13 != 0 {
				continue
			}
			x, y := a.v, b.v
			row := func(op, result string) { line("%s\t%s\t%s\t%s\n", op, a.text, b.text, result) }
			row("cmp", strconv.Itoa(x.AsBigFloat().Cmp(y.AsBigFloat())))
			row("add", try(func() cty.Value { return x.Add(y) }))
			row("sub", try(func() cty.Value { return x.Subtract(y) }))
			row("mul", try(func() cty.Value { return x.Multiply(y) }))
			row("div", try(func() cty.Value { return x.Divide(y) }))
			// Go builds the whole quotient, so leave out the huge ones.
			if q := x.AsBigFloat().MantExp(nil) - y.AsBigFloat().MantExp(nil); q < 1<<24 {
				row("rem", try(func() cty.Value { return own(x).Modulo(own(y)) }))
			}
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

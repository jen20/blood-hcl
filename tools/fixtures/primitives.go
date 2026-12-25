package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand"
	"os"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"golang.org/x/text/unicode/norm"
)

// describe names a primitive value in the way that the Blood tests read.
func describe(v cty.Value) string {
	ty := v.Type().FriendlyName()
	switch {
	case v.IsNull():
		return "null:" + ty
	case !v.IsKnown() && v.Range().DefinitelyNotNull():
		return "notnull:" + ty
	case !v.IsKnown():
		return "unknown:" + ty
	default:
		return strconv.FormatBool(v.True())
	}
}

// goText is the text of a value. A byte that is not valid UTF-8 becomes
// U+FFFD, as Go does when it writes a string as JSON or reads its characters.
func goText(s string) string {
	return string([]rune(cty.StringVal(s).AsString()))
}

func primitives(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	for _, ty := range []cty.Type{cty.String, cty.Number, cty.Bool, cty.DynamicPseudoType} {
		line("type", ty.FriendlyName(), ty.FriendlyNameForConstraint())
	}
	for _, s := range texts() {
		line("text", hex.EncodeToString([]byte(s)), hex.EncodeToString([]byte(goText(s))))
	}

	type operand struct {
		name string
		v    cty.Value
	}
	var all []operand
	add := func(name string, v cty.Value) { all = append(all, operand{name, v}) }
	for _, s := range []string{"", "a", "true", "1", "e\u0301", "\u00e9", "\u212b", "A\u030a"} {
		add("string:"+hex.EncodeToString([]byte(s)), cty.StringVal(s))
	}
	for _, s := range []string{
		"0", "-0", "1", "-1", "1.0", "0.1", "0.10", "0.3", "-0.1", "1e100", "1e-100", "1e-9000", "1.1e-9000", "inf", "-inf",
		"0.1000000000000000055511151231257827021181583404541015625", "9007199254740993", "3.5", "0.333333333333333314829616256247390992939472198486328125",
	} {
		add("number:"+s, cty.MustParseNumberVal(s))
	}
	for _, f := range []float64{0, 0.1, 0.3, 1, 3.5, 1e100, 1e-100, 9007199254740992, 1.0 / 3, math.Inf(1), math.Inf(-1)} {
		add("float:"+strconv.FormatUint(math.Float64bits(f), 10), cty.NumberFloatVal(f))
	}
	sum := cty.NumberFloatVal(0.1).Add(cty.NumberFloatVal(0.2))
	add("sum", sum)
	add("bool:true", cty.True)
	add("bool:false", cty.False)
	for _, ty := range []cty.Type{cty.String, cty.Number, cty.Bool, cty.DynamicPseudoType} {
		add("null:"+ty.FriendlyName(), cty.NullVal(ty))
		add("unknown:"+ty.FriendlyName(), cty.UnknownVal(ty))
	}
	// The result of a comparison with an unknown value is not null.
	add("notnull:bool", cty.UnknownVal(cty.String).Equals(cty.StringVal("")))
	for _, a := range all {
		line("state", a.name, a.v.Type().FriendlyName(), strconv.FormatBool(a.v.IsKnown()), strconv.FormatBool(a.v.IsNull()))
		for _, b := range all {
			line("equal", a.name, b.name, describe(a.v.Equals(b.v)), strconv.FormatBool(a.v.RawEquals(b.v)))
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

// texts gives strings that test the normal form and invalid UTF-8.
func texts() []string {
	mark := func(n int) string { return strings.Repeat("\u0300", n) }
	list := []string{
		"plain", "e\u0301", "\u00e9", "\u212b", "\u0344", "a\u0327\u0325", "a\u0325\u0327", "\u1100\u1161\u11a8", "\uac00\u11a8",
		"\u1161\u11a8", "\u0958", "\U0001d160", "\u0f81", "\u0301", "\u0301e",
		// A joiner goes after 30 combining characters in sequence.
		mark(30), mark(31), "a" + mark(30), "a" + mark(31), "a" + mark(32), "a" + mark(95), "\u00e0" + mark(29), "\u00e0" + mark(30),
		"a" + mark(15) + strings.Repeat("\u0316", 16), "\u0344" + mark(29), strings.Repeat("\u0344", 16), "\uff9e" + mark(30),
		mark(30) + "\uff9e", mark(30) + "\u3133x", "\uac00" + strings.Repeat("\u11a8", 31), "\uac01" + mark(29), "\u0d46" + strings.Repeat("\u0d3e", 31),
		"b" + mark(31) + "e\u0301",
		// Invalid UTF-8.
		"\xff", "a\xffb", "\xc3", "\xc3(", "\xe2\x82", "\xe2\x82x", "\xe2\x28\xa1", "\xf0\x9f\x98", "\xf0\x9f\x98\xf0\x9f\x98\x80", "\xc0\xaf", "\xe0\x80\x80",
		"\xed\xa0\x80", "\xf4\x90\x80\x80", "\xf8\x88\x80\x80\x80", "e\xff\u0301", "e\u0301\xff\u0301", "\x80\x80\x80", "\xef\xbf\xbd", "\xef\xbb\xbfa", "a\x00b",
	}
	alphabet := []string{
		"a", "e", "o", "A", "s", " ", "\u00e9", "\u1e69", "\u01d7", "\u212b", "\u0344", "\u0f73", "\u0958", "\ufb1d", "\U0001d15e", "\U0002f800", "\U0001f600",
		"\u0300", "\u0301", "\u0307", "\u0308", "\u0323", "\u0327", "\u0331", "\u0338", "\u0345", "\u05b0", "\u3099", "\u304b", "\u0b47", "\u0b3e", "\U000110b9", "\U000110ba",
		"\u1100", "\u1112", "\u1161", "\u1175", "\u11a8", "\u11c2", "\uac00", "\uac01", "\u4e00", "\uff9e", "\u034f", "\xff", "\xc3", "\xe2\x82",
	}
	rnd := rand.New(rand.NewSource(1))
	for range 3000 {
		var b strings.Builder
		for range 1 + rnd.Intn(12) {
			b.WriteString(alphabet[rnd.Intn(len(alphabet))])
		}
		// Package norm has bugs that change the text, such as U+0307 that moves
		// to the "s" in "s\u0b3e\u0307\u0f73". Text in NFC must be equivalent.
		if s := b.String(); norm.NFD.String(norm.NFC.String(s)) == norm.NFD.String(s) {
			list = append(list, s)
		}
	}
	return list
}

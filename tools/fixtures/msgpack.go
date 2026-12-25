package main

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	codec "github.com/vmihailenco/msgpack/v5"
	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/msgpack"
)

// The rows of msgpack.tsv hold values as the hexadecimal digits of their
// MessagePack for the dynamic type, which also has their type. Types are JSON.
//
//	encode VALUE TYPE BYTES      the bytes of the value as that type, or "error"
//	decode BYTES TYPE VALUE      the value, "error" and its path, or "refused"
//	implied BYTES TYPE           the type, or "error"
//	prefix TEXT BYTES            the unknown string that starts with the text
//	number TEXT BYTES            the number
//	long KIND N CRC              the CRC-32 of the bytes of a long value
//
// "refused" is for input where go-cty panics, or where it gives a value that does
// not have the type. The README describes other rare differences, for which there
// are no rows: strings and keys with invalid UTF-8, a type that go-cty implies
// although the input ends in the middle of a value, an optional attribute in the
// type of a value, an infinite bound that says nothing, and a tuple type that is
// made from a nil slice.
//
// Go gives one of several results at random if two keys of a map are the same only
// in NFC. Such a row lists all of them with " or " between them.

// invalidText is a result that has no row.
const invalidText = "invalid text"

func typeJSON(t cty.Type) string {
	b, err := t.MarshalJSON()
	if err != nil {
		panic(err)
	}
	return string(b)
}

func packed(v cty.Value, t cty.Type) string {
	b, err := msgpack.Marshal(v, t)
	if err != nil {
		return "error"
	}
	return hex.EncodeToString(b)
}

// validText says if all the strings in a value are valid UTF-8. A Blood string
// cannot hold others.
func validText(v cty.Value) bool {
	valid := true
	_ = cty.Walk(v, func(p cty.Path, v cty.Value) (bool, error) {
		if v.Type() == cty.String && v.IsKnown() && !v.IsNull() {
			valid = valid && utf8.ValidString(v.AsString())
		}
		valid = valid && (len(p) == 0 || validSteps(p[len(p)-1:]))
		return true, nil
	})
	return valid
}

func validSteps(p cty.Path) bool {
	return !slices.ContainsFunc(p, func(step cty.PathStep) bool {
		index, ok := step.(cty.IndexStep)
		return ok && index.Key.Type() == cty.String && index.Key.IsKnown() && !index.Key.IsNull() && !utf8.ValidString(index.Key.AsString())
	})
}

// isWhole says if the bytes are one complete MessagePack value and nothing else.
func isWhole(b []byte) bool {
	r := bytes.NewReader(b)
	return codec.NewDecoder(r).Skip() == nil && r.Len() == 0
}

// keyPath writes a path of indexes: [2] for a number, and the hexadecimal digits
// of any other key.
func keyPath(err error) string {
	var at cty.PathError
	if !errors.As(err, &at) {
		return ""
	}
	var b strings.Builder
	for _, step := range at.Path {
		key := step.(cty.IndexStep).Key
		if key.Type() == cty.Number {
			fmt.Fprintf(&b, "[%s]", key.AsBigFloat().Text('f', -1))
		} else {
			fmt.Fprintf(&b, "[x%x]", key.AsString())
		}
	}
	return b.String()
}

func unpacked(b []byte, t cty.Type) (s string) {
	defer func() {
		if recover() != nil {
			s = "refused"
		}
	}()
	v, err := msgpack.Unmarshal(b, t)
	if err != nil {
		var at cty.PathError
		if errors.As(err, &at) && !validSteps(at.Path) {
			return invalidText
		}
		return "error" + keyPath(err)
	}
	if !validText(v) {
		return invalidText
	}
	if v.Type().TestConformance(t) != nil {
		return "refused"
	}
	return packed(v, cty.DynamicPseudoType)
}

// longValue makes a value whose length has a header of more than one byte.
func longValue(kind string, n int) cty.Value {
	elems := make([]cty.Value, n)
	attrs := make(map[string]cty.Value, n)
	for i := range elems {
		elems[i] = cty.True
		attrs[fmt.Sprintf("k%06d", i)] = cty.True
	}
	switch kind {
	case "string":
		return cty.StringVal(strings.Repeat("a", n))
	case "list":
		return cty.ListVal(elems)
	case "tuple":
		return cty.TupleVal(elems)
	case "map":
		return cty.MapVal(attrs)
	default:
		return cty.ObjectVal(attrs)
	}
}

func messagePack(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	nilTuple := hex.EncodeToString([]byte(`["tuple",null]`))
	line := func(fields ...string) {
		if row := strings.Join(fields, "\t"); !strings.Contains(row, nilTuple) {
			_, _ = fmt.Fprintln(w, row)
		}
	}
	seen := map[string]bool{}
	encode := func(v cty.Value, t cty.Type) {
		// The bytes have no sign for zero, so take the value that they give.
		b, err := msgpack.Marshal(v, cty.DynamicPseudoType)
		if err != nil {
			panic(err)
		}
		if v, err = msgpack.Unmarshal(b, cty.DynamicPseudoType); err != nil {
			panic(err)
		}
		value, result := packed(v, cty.DynamicPseudoType), packed(v, t)
		if key := value + " " + typeJSON(t); !seen[key] {
			seen[key] = true
			line("encode", value, typeJSON(t), result)
		}
	}
	decode := func(b []byte, t cty.Type) {
		if key := string(b) + typeJSON(t); !seen[key] {
			seen[key] = true
			if result := unpacked(b, t); result != invalidText {
				line("decode", hex.EncodeToString(b), typeJSON(t), result)
			}
		}
	}
	implied := func(b []byte) {
		t, err := msgpack.ImpliedType(b)
		if err == nil && !isWhole(b) {
			return
		}
		if err != nil {
			line("implied", hex.EncodeToString(b), "error")
			return
		}
		line("implied", hex.EncodeToString(b), typeJSON(t))
	}

	rnd := rand.New(rand.NewSource(30))
	var samples [][]byte
	for range 900 {
		t := typeOf(randomSetType(rnd, 3))
		p := conversionValue(rnd, t)
		if rnd.Intn(3) == 0 {
			p = randomSetElement(rnd, t)
		}
		v := valueOf(p)
		encode(v, t)
		// The conversion of a random value to a related type fails often, and the
		// README lists where Go then differs, so this has only those that work.
		if to := typeOf(relatedType(rnd, t)); attempt(func() string { return packed(v, to) }) != "error" {
			encode(v, to)
		}
		b, err := msgpack.Marshal(v, t)
		if err != nil {
			return err
		}
		samples = append(samples, b)
		implied(b)
		decode(b, t)
		decode(b, cty.DynamicPseudoType)
		for range 3 {
			if len(b) == 0 {
				break
			}
			c := []byte(string(b))
			i := rnd.Intn(len(c))
			switch rnd.Intn(4) {
			case 0:
				c = c[:i]
			case 1:
				c[i] = byte(rnd.Intn(256))
			case 2:
				c[i] = []byte{0xc0, 0xc2, 0x90, 0x80, 0xa0, 0xa1, 0x91, 0x81, 0xd4, 0xcb, 0xc1, 0xc4}[rnd.Intn(12)]
			default:
				c[i] ^= 1 << rnd.Intn(8)
			}
			if !strings.HasPrefix(unpacked(c, t), "error") || rnd.Intn(4) == 0 {
				decode(c, t)
			}
			implied(c)
		}
		// Another value for the same type.
		decode(samples[rnd.Intn(len(samples))], t)
	}

	for _, p := range []string{"string", "number", "bool", "dynamic", "string list", "number set", "bool map", "dynamic list", "dynamic map", "string tuple/1", "string object/a", "object/", "tuple/0"} {
		t := typeOf(p)
		for _, words := range manyValues(rnd, t) {
			if v := valueOf(words); !v.ContainsMarked() {
				encode(v, t)
				encode(v, cty.DynamicPseudoType)
			}
		}
	}
	for _, words := range []string{
		"unknown", "notnull", "notnull >1", "unknown >=1", "notnull <=-5 >-1000000", "unknown <0.1", "notnull >=1 <1e30",
	} {
		encode(valueOf("number "+words), cty.Number)
	}
	for _, words := range []string{"len>=1", "len<=7", "len>=2 len<=300", "len>=2000 len<=2000", "len>=70000"} {
		for _, kind := range []string{"list", "set", "map"} {
			encode(valueOf("string "+kind+" unknown "+words), typeOf("string "+kind))
			encode(valueOf("string "+kind+" notnull "+words), typeOf("string "+kind))
		}
	}

	for _, s := range []string{
		"a", "foo-", "e\u0301-", "\u1100", strings.Repeat("a", 255), strings.Repeat("a", 256), strings.Repeat("b", 1024), strings.Repeat("c", 255) + "-",
		strings.Repeat("c", 254) + "-" + "cc", strings.Repeat("d", 255) + "🤷🤷", strings.Repeat("d", 253) + "🤷🤷", strings.Repeat("🤷", 100), strings.Repeat("é", 200),
		strings.Repeat("x\u0300\u0301", 90), strings.Repeat("d", 252) + "-é-é", strings.Repeat("\u0301", 200), strings.Repeat("\r\n", 200),
	} {
		v := cty.UnknownVal(cty.String).Refine().StringPrefixFull(s).NewValue()
		line("prefix", hex.EncodeToString([]byte(s)), packed(v, cty.String))
	}

	texts := []string{
		"0", "-0", "0.1", "0.5", "-0.5", "1.5", "0.8", "1e21", "1e-3", "-1e40", "4.9e-324", "2.5e-324", "1.7976931348623157e308", "1.7976931348623159e308", "9007199254740993", "inf", "-inf",
		"3.14159265358979323846264338327950288419716939937510582097494459", "0.333333333333333314829616256247390992939472198486328125", "1e400", "-1e-400", "18446744073709551615.5",
	}
	for _, shift := range []int{5, 7, 8, 15, 16, 31, 32, 53, 63, 64} {
		for _, off := range []int64{-1, 0, 1} {
			n := cty.NumberIntVal(1)
			for range shift {
				n = n.Multiply(cty.NumberIntVal(2))
			}
			n = n.Add(cty.NumberIntVal(off))
			for _, v := range []cty.Value{n, n.Negate()} {
				texts = append(texts, v.AsBigFloat().Text('f', -1))
			}
		}
	}
	for _, s := range texts {
		line("number", s, packed(cty.MustParseNumberVal(s), cty.Number))
	}

	for _, kind := range []string{"string", "list", "tuple", "map", "object"} {
		for _, n := range []int{15, 16, 31, 32, 255, 256, 65535, 65536} {
			v := longValue(kind, n)
			b, err := msgpack.Marshal(v, v.Type())
			if err != nil {
				return err
			}
			line("long", kind, strconv.Itoa(n), strconv.FormatUint(uint64(crc32.ChecksumIEEE(b)), 10))
		}
	}

	// Input that Marshal does not write.
	for _, row := range [][2]string{
		{"string", "c403616263"},
		{"string", "d903616263"},
		{"string", "da0003616263"},
		{"string", "db00000003616263"},
		{"string", "c50003616263"},
		{"string", "c600000003616263"},
		{"string", "a26180"},
		{"string", "a465cc8161"},
		{"string", "01"},
		{"string", "dbffffffff61"},
		{"string", "c6ffffffff61"},
		{"string", "c1"},
		{"string", ""},
		{"string", "a1"},
		{"string", "a16100"},
		{"number", "ca3f800000"},
		{"number", "ca7f800000"},
		{"number", "ca7fc00000"},
		{"number", "cb7ff8000000000001"},
		{"number", "cbfff0000000000000"},
		{"number", "cfffffffffffffffff"},
		{"number", "d3ffffffffffffffff"},
		{"number", "d0ff"},
		{"number", "d1ff00"},
		{"number", "d2ff000000"},
		{"number", "d005"},
		{"number", "cc05"},
		{"number", "a3312e35"},
		{"number", "a3307831"},
		{"number", "a0"},
		{"number", "a3696e66"},
		{"number", "c40131"},
		{"number", "a42d302e30"},
		{"number", "a5316535"},
		{"number", "a431653130"},
		{"number", "cb8000000000000000"},
		{"number", "e0"},
		{"number", "ff"},
		{"number", "c3"},
		{"number", "d3"},
		{"bool", "c2"},
		{"bool", "01"},
		{"bool", "a474727565"},
		{"bool", "c0"},
		{"string list", "dc0001a161"},
		{"string list", "dd00000001a161"},
		{"string list", "81a161a162"},
		{"string list", "93a161a162"},
		{"string list", "dd0000ffff"},
		{"string list", "91c1"},
		{"string list", "9201a161"},
		{"string list", "92a16101"},
		{"string set", "93a161a162a161"},
		{"string set", "92d40000d40000"},
		{"number set", "93cb3ff000000000000001a131"},
		{"string set", "dcffff"},
		{"string set", "80"},
		{"string map", "de0001a161a162"},
		{"string map", "df00000001a161a162"},
		{"string map", "82a161a162a161a163"},
		{"string map", "81c0a161"},
		{"string map", "81c40161a162"},
		{"string map", "df0000ffff"},
		{"string map", "90"},
		{"string map", "81a16101"},
		{"string map", "81a161"},
		{"tuple/0", "90"},
		{"tuple/0", "91c0"},
		{"tuple/0", "80"},
		{"string tuple/1", "92a161a162"},
		{"string number tuple/2", "92a161a162"},
		{"string number tuple/2", "9101"},
		{"string number tuple/2", "dc0002a16101"},
		{"object/", "80"},
		{"object/", "81a161c0"},
		{"object/", "90"},
		{"string object/a", "81a162c0"},
		{"string object/a", "81a16101"},
		{"string object/a", "8101a161"},
		{"string object/a", "81c0c0"},
		{"string object/a", "81a161c0"},
		{"string number object/a,b", "82a16201a161a178"},
		{"string number object/a,b", "81a16201"},
		{"string object/a?", "81a161a162"},

		{"dynamic", "9201a161"},
		{"dynamic", "92c0c0"},
		{"dynamic", "92c400c0"},
		{"dynamic", "90"},
		{"dynamic", "93c0c0c0"},
		{"dynamic", "a161"},
		{"dynamic", "c0"},
		{"dynamic", "d40000"},
		{"dynamic", "c70c0c81"},
	} {
		b, err := hex.DecodeString(row[1])
		if err != nil {
			return err
		}
		decode(b, typeOf(row[0]))
		implied(b)
	}
	typed := func(t, value string) []byte {
		b, err := hex.DecodeString(value)
		if err != nil {
			panic(err)
		}
		return append([]byte{0x92, 0xd9, byte(len(t))}, append([]byte(t), b...)...)
	}
	list := func(parts ...[]byte) []byte {
		b := []byte{0x90 | byte(len(parts))}
		for _, p := range parts {
			b = append(b, p...)
		}
		return b
	}
	inner := string(typed(`"string"`, "a161"))
	for _, b := range [][]byte{
		typed(`"string"`, "a161"), typed(`"string"`, "01"), typed(`"dynamic"`, hex.EncodeToString([]byte(inner))), typed(`"dynamic"`, "c0"), typed(`"dynamic"`, "d40000"), typed(`["list","dynamic"]`, "90"),
		typed(`["list","dynamic"]`, hex.EncodeToString(list([]byte(inner), []byte(inner)))), typed(`["object",{"a":"string"},["a"]]`, "81a161c0"), typed(`"nothing"`, "c0"), typed(`{`, "c0"),
		typed(`["set","dynamic"]`, hex.EncodeToString(list([]byte(inner), []byte{0xc0}, []byte{0xd4, 0, 0}))), typed(` "string"`, "c0"),
		typed(`["tuple",["dynamic","string"]]`, "92c0c0"), typed(`["tuple",["dynamic",["map","dynamic"]]]`, "92"+hex.EncodeToString([]byte(inner))+"81a162"+hex.EncodeToString([]byte(inner))),
	} {
		decode(b, cty.DynamicPseudoType)
		implied(b)
	}
	one, two := typed(`"string"`, "a161"), typed(`"number"`, "01")
	null, unknown := []byte{0xc0}, []byte{0xd4, 0, 0}
	for _, p := range []string{"dynamic list", "dynamic set", "dynamic tuple/1 list", "dynamic list list"} {
		t := typeOf(p)
		for _, parts := range [][][]byte{
			{one, one},
			{one, two},
			{null, one},
			{unknown, one},
			{one, null},
			{null, unknown},
			{null},
			{list(one), list(one)},
			{list(one), list(two)},
			{list(one), null},
			{list(one), list(null)},
			{list(null), list(one)},
			{null, null},
			{list(one), list()},
		} {
			decode(list(parts...), t)
		}
	}

	// Unknown values. The first byte of the body is the number of entries.
	refined := func(body string) []byte {
		b, err := hex.DecodeString(body)
		if err != nil {
			panic(err)
		}
		return append([]byte{0xc7, byte(len(b)), 0x0c}, b...)
	}
	for _, row := range [][2]string{
		{"string", "8101c2"},
		{"string", "8101c3"},
		{"string", "8101c0"},
		{"string", "810101"},
		{"string", "8102a3666f6f"},
		{"string", "8102a465cc8161"},
		{"string", "8102c403666f6f"},
		{"string", "8102a180"},
		{"string", "810201"},
		{"string", "8202a3666f6f02a4666f6f64"},
		{"string", "8202a3666f6f02a3626172"},
		{"string", "8102c0"},
		{"string", "8102a0"},
		{"string", "81039201c3"},
		{"string", "810501"},
		{"string", "810705"},
		{"string", "81c0c2"},
		{"string", "81a161c2"},
		{"string", "8000"},
		{"string", "9000"},
		{"string", "c0c0"},
		{"string", "8201c202"},
		{"string", "8101c2ffff"},
		{"string", "8201c202a161"},
		{"string", "8202a16101c2"},
		{"string", "8301c201c202a161"},
		{"string", "8201c201c3"},
		{"string", "8201c302a161"},
		{"string", "de000101c2"},
		{"string", "81cc01c2"},
		{"string", "81d001c2"},
		{"string", "81cf0000000000000001c2"},
		{"number", "81039201c3"},
		{"number", "81039201c2"},
		{"number", "81049201c3"},
		{"number", "82039201c3049205c2"},
		{"number", "82039201c3049201c3"},
		{"number", "8301c2039201c3049201c3"},
		{"number", "8301c2039201c2049201c2"},
		{"number", "8301c2039202c3049201c3"},
		{"number", "810392a3302e31c3"},
		{"number", "810392cb3ff8000000000000c3"},
		{"number", "810392cb7ff0000000000000c3"},

		{"number", "810392c0c3"},
		{"number", "81039201c0"},
		{"number", "81039201"},
		{"number", "8103920101"},
		{"number", "81039101"},
		{"number", "8103c0"},
		{"number", "810390"},
		{"number", "8103dc000201c3"},
		{"number", "8102a161"},
		{"number", "8103d40000"},
		{"string list", "810501"},
		{"string list", "810607"},
		{"string list", "8201c20502"},
		{"string list", "8301c205020602"},
		{"string list", "820502060a"},
		{"string list", "8205020601"},
		{"string list", "8301c205000600"},
		{"string list", "8105ff"},
		{"string list", "8106ff"},
		{"string list", "8105cd0400"},
		{"string list", "8105c0"},
		{"string list", "8106c0"},
		{"string list", "8201c206c0"},
		{"string list", "8105a131"},
		{"string list", "81059201c3"},
		{"string list", "8105cb3ff0000000000000"},
		{"string list", "8301c205cd040006cd0400"},
		{"string set", "8301c205010601"},
		{"string set", "8301c205020602"},
		{"string set", "8201c20600"},
		{"string map", "8301c205010601"},
		{"string map", "8201c20600"},
		{"dynamic list", "8301c205030603"},
		{"string list", "82060a06cd0100"},
		{"string list", "82050a0502"},
		{"string list", "8106cf7fffffffffffffff"},
		{"string list", "8106cfffffffffffffffff"},
		{"string list", "8101c3"},
		{"bool", "8101c2"},
		{"bool", "8102a161"},
		{"dynamic", "8101c2"},
		{"string tuple/1", "8101c2"},
		{"string object/a", "8101c2"},
		{"string tuple/1", "810501"},
		{"dynamic", "9000"},
	} {
		decode(refined(row[1]), typeOf(row[0]))
	}
	for _, row := range [][2]string{
		{"string", "d40000"},
		{"string", "d40c00"},
		{"string", "d47f80"},
		{"string", "c70000"},
		{"string", "c70100ff"},
		{"string", "d50c8000"},
		{"string", "d5008000"},
		{"string", "d50c8101"},
		{"string", "d5ff8101"},
		{"string", "c800030c8101c2"},
		{"string", "c9000000030c8101c2"},
		{"string", "c9ffffffff0c8101c2"},
		{"string", "d4"},
		{"string", "d400"},
		{"string", "d60c8101c2c0"},
		{"string", "d6ff00000000"},
		{"string", "c804010c8101c2" + strings.Repeat("00", 1022)},
		{"string", "c804000c8101c2" + strings.Repeat("00", 1021)},
	} {
		b, err := hex.DecodeString(row[1])
		if err != nil {
			return err
		}
		decode(b, typeOf(row[0]))
		implied(b)
	}
	for _, s := range []string{"81a16101", "82a16101a161a162", "8101c0", "81c001", "91c40161", "9191919190", "de0000", "dc0000", "dd00000000", "c001", "81a18001"} {
		b, err := hex.DecodeString(s)
		if err != nil {
			return err
		}
		implied(b)
	}

	// Keys that are the same only in NFC, in both orders.
	for _, row := range [][2]string{
		{"string map", "82a365cc81a161a2c3a9a162"},
		{"string map", "82a2c3a9a161a365cc81a162"},
		{"string map list", "9182a365cc81a161a2c3a9a162"},
		{"number map", "82a365cc8101a2c3a9c3"},
		{"number map", "82a2c3a901a365cc81c3"},
		{"string map", "82a365cc81a161a2c3a9c0"},
	} {
		b, err := hex.DecodeString(row[1])
		if err != nil {
			return err
		}
		t := typeOf(row[0])
		line("decode", row[1], typeJSON(t), settled(func() string { return unpacked(b, t) }, t))
		// The implied type has an object where t has a map.
		line("implied", row[1], settled(func() string {
			implied, err := msgpack.ImpliedType(b)
			if err != nil {
				return "error"
			}
			return typeJSON(implied)
		}, t))
	}

	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

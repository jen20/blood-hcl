package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"

	"github.com/zclconf/go-cty/cty"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

// The rows of json.tsv hold the programs that containers.go describes, and JSON
// texts as the words that textWord gives.

// textWord gives the word for the bytes of a text. It writes them in
// hexadecimal if one of them is a space or not printable ASCII.
func textWord(text []byte) string {
	for _, b := range text {
		if b <= ' ' || b >= 0x7f {
			return "x:" + hex.EncodeToString(text)
		}
	}
	return "s:" + string(text)
}

// written gives the JSON of a value for a type.
func written(v cty.Value, t cty.Type) string {
	text, err := ctyjson.Marshal(v, t)
	if err != nil {
		return errorText(err)
	}
	return string(text)
}

func typeResult(t cty.Type, err error) string {
	if err != nil {
		return errorText(err)
	}
	return programForType(t)
}

// untyped reads JSON without a type.
func untyped(text []byte) string {
	var v ctyjson.SimpleJSONValue
	if err := v.UnmarshalJSON(text); err != nil {
		return errorText(err)
	}
	return programFor(v.Value)
}

// damaged changes a few bytes of a text.
func damaged(rnd *rand.Rand, text []byte) []byte {
	out := slices.Clone(text)
	for range 1 + rnd.Intn(2) {
		at := rnd.Intn(len(out) + 1)
		switch rnd.Intn(4) {
		case 0:
			out = out[:at]
		case 1:
			if at < len(out) {
				out = slices.Delete(out, at, at+1)
			}
		default:
			const some = `{}[]:,"\ 0n-t.eu` + "\n\x01\xc3"
			out = slices.Insert(out, at, some[rnd.Intn(len(some))])
		}
	}
	return out
}

func jsonTexts(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	rnd := rand.New(rand.NewSource(7))

	var texts [][]byte
	write := func(p, t string) []byte {
		v, want := valueOf(p), typeOf(t)
		line("write", p, t, settled(func() string { return written(v, want) }, v.Type(), want))
		text, err := ctyjson.Marshal(v, want)
		if err != nil {
			return nil
		}
		return text
	}
	read := func(text []byte, t string) {
		want := typeOf(t)
		line("read", textWord(text), t, attempt(func() string { return converted(ctyjson.Unmarshal(text, want)) }))
	}
	free := func(text []byte) {
		line("implied", textWord(text), attempt(func() string { return typeResult(ctyjson.ImpliedType(text)) }))
		line("untyped", textWord(text), attempt(func() string { return untyped(text) }))
	}
	readType := func(text []byte) {
		line("readtype", textWord(text), attempt(func() string { return typeResult(ctyjson.UnmarshalType(text)) }))
	}
	writeType := func(p string) {
		text, err := ctyjson.MarshalType(typeOf(p))
		if err != nil {
			line("writetype", p, errorText(err))
			return
		}
		line("writetype", p, string(text))
		readType(text)
		readType(damaged(rnd, text))
	}

	for _, p := range []string{
		"string", "number", "bool", "dynamic", "tuple/0", "object/", "string object/a?", "string number object/b?,a", "string bool number object/<&>,\"q\",\\é?",
		"string object/a? list object/b? map", "string list set map tuple/1",
	} {
		writeType(p)
	}
	for range 150 {
		writeType(randomSetType(rnd, 4))
	}

	for _, s := range []string{
		"", "a\"b\\c/d", "\x00\x01\b\t\n\v\f\r\x1b\x1f\x7f", "<a href='x'>&amp;</a>", "\u2028\u2029\u2027", "é e\u0301 日本 😀 \U0010ffff \ufffd", "a\xffb\xc3", "\u00a0\u0085",
	} {
		read(write(stringWord(s), "string"), "string")
		write(stringWord(s), "dynamic")
	}
	for _, n := range []string{
		"0", "-0", "1", "-1.50", "1e21", "1e-7", "1e100", "123456789012345678901234567890.123456789012345678901234567890", "0.1", "1.7976931348623157e308", "4.9e-324", "inf", "-inf",
		"3.14159265358979323846264338327950288419716939937510582097494459230781640628620899862803482534211706798214808651", "18446744073709551616",
	} {
		read(write("n:"+n, "number"), "number")
		write("n:"+n, "string")
		write("n:"+n, "dynamic")
	}
	for _, p := range [][2]string{
		{"s:15", "number"},
		{"s:x", "number"},
		{"s:x s:1 (2)", "number list"},
		{"n:1", "bool"},
		{"s:x mark/a", "string"},
		{"s:x mark/a", "dynamic"},
		{"s:x mark/a [1]", "dynamic"},
		{"string unknown", "string"},
		{"string unknown", "dynamic"},
		{"dynamic unknown", "dynamic"},
		{"dynamic null", "dynamic"},
		{"string null", "dynamic"},
		{"n:1 number unknown (2)", "dynamic"},
		{"n:1 number unknown (2) <a>", "dynamic object/a"},
		{"true dynamic unknown <a,b> {k}", "dynamic map"},
		{"n:1 number unknown #2", "number set"},
		{"n:inf <a>", "number object/a"},
		{"true s:x <\"<,a>", "bool string object/\"<,a"},
		{"true {\"<}", "bool map"},
		{"s:x mark/a {k}", "string map"},
		{"s:x <a>", "string string object/a,b?"},
		{"s:x <a>", "string dynamic object/a,b?"},
		{"dynamic null dynamic null (2)", "dynamic tuple/1"},
		{"dynamic list null", "dynamic"},
		{"dynamic emptylist", "dynamic"},
		{"dynamic emptylist", "dynamic list"},
		{"dynamic null [1]", "dynamic list"},
	} {
		write(p[0], p[1])
	}
	for range 1200 {
		p := conversionValue(rnd, typeOf(randomSetType(rnd, 3)))
		if rnd.Intn(8) == 0 {
			p = withMarks(rnd, p)
		}
		own := programForType(valueOf(p).Type())
		t := own
		switch rnd.Intn(4) {
		case 0:
			t = "dynamic"
		case 1:
			t = relatedType(rnd, valueOf(p).Type())
		}
		text := write(p, t)
		if text == nil {
			continue
		}
		read(text, t)
		if rnd.Intn(3) == 0 {
			read(text, relatedType(rnd, typeOf(t)))
		}
		if rnd.Intn(2) == 0 {
			read(damaged(rnd, text), t)
		}
		if len(text) < 200 {
			texts = append(texts, text)
		}
	}
	for i, text := range texts {
		if i%3 == 0 {
			free(text)
			free(damaged(rnd, text))
		}
	}

	hand := []string{
		"", " ", "null", "nul", "nulx", "true", "fals", "false ", " 1 ", "1 2", "1,", "1}", "1]", "{}boop", "{}{}", "-", "-1", "01", "1.", "1.x", "1e", "1e+", "1E-2", "1e999", "1e99999999999", "+1", ".5", "NaN",
		`"`, `"a`, `"\`, `"\x"`, `"\u12"`, `"\u12`, `"\u12G4"`, `"\ud83d\ude00"`, `"\ud83d"`, `"\ude00x"`, `"\ud83d\ud83d\ude00"`, `"\ud83d\n"`, `"\b\f\n\r\t\/\\\""`, "\"\t\"", "\"\x7f\"", "\"\xff\xc3\"", "\"\xe2\x82\"", "\"\xe2\x82",
		"\"e\\u0301\"", "\xef\xbb\xbf1", "'a'", "\x00", "é", "\xff", "[", "]", "{", "}", "[}", "{]", "[1", "[1}", "[1 2]", "[1,]", "[1,,2]", "[,1]", "[!]", "[1,!]", "[true,fals]", "[[1,2],[3,!]]", "[1,[2}]", "[ 1 , 2 ]",
		`{"a"}`, `{"a" 1}`, `{"a":}`, `{"a":1,}`, `{"a":1`, `{"a":`, `{"a"`, `{"a`, `{true:1}`, `{1:2}`, `{:1}`, `{,}`, `{"a":1 "b":2}`, `{"a":1]`, `{"a":1,"b":!}`, `{"a":1,!}`, `{"a":1,1:2}`, `{"a":1,"b"}`, `{"a":{"b":!}}`,
		`{"a":1,"a":2}`, `{"a":1,"a":"x"}`, `{"a":1,"a":null}`, `{"a":[1],"a":[2]}`, "{\"e\\u0301\":1}", `{"é":1}`, `{"b":1,"a":2}`, `{"a": "hello", "a": true}`, `[{"a":1,"a":"x"},!]`, `{"":1}`,
		`["1",1,true,null]`, `["true","1","TRUE","x"]`, `{"a":"1","b":"x"}`, `{"a":{"b":[1,null,"x"]}}`, `"0x10"`, `"1_000"`, `" 1"`, `"inf"`, "[]", "{}", "[[],{}]", `{"x":1}`,
	}
	for _, text := range hand {
		free([]byte(text))
		for _, t := range []string{
			"string", "number", "bool", "string list", "number set", "bool map", "number object/a", "number string object/a,b", "number tuple/1", "number number tuple/2", "dynamic", "tuple/0", "object/", "number list list",
			"string string object/a,b?",
		} {
			read([]byte(text), t)
		}
	}
	for _, text := range []string{
		`{"value":1,"type":"number"}`, `{"type":"number","value":1}`, `{"value":1}`, `{"type":"number"}`, `{"value":"x","type":"number"}`, `{"value":1,"type":"x"}`, `{"value":1,"type":null}`, `{"value":null,"type":"number"}`,
		`{"value":1,"type":"number","x":1}`, `{"x":1`, `{"value":1,"type":"number"`, `{"value":1,"type":"number"]`, `{"value":!`, `{"value":1,"value":2,"type":"string","type":"number"}`, `{"value":{"value":1,"type":"number"},"type":"dynamic"}`,
		`{"value":[{"value":1,"type":"number"},{"value":2,"type":"number"}],"type":["list","dynamic"]}`, `{"value":[{"value":1,"type":"number"},{"value":"2","type":"string"}],"type":["list","dynamic"]}`,
		`{"value":[null,{"value":"2","type":"string"}],"type":["list","dynamic"]}`, `{"value":[{"value":1,"type":"number"},{"value":true,"type":"bool"}],"type":["set","dynamic"]}`,
		`{"value":{"a":{"value":1,"type":"number"},"b":{"value":true,"type":"bool"}},"type":["map","dynamic"]}`, `{"value":{"a":{"value":1,"type":"number"},"b":{"value":true,"type":"bool"}},"type":["object",{"a":"dynamic","b":"dynamic"}]}`,
		`{"value":[1],"type":["tuple",["number","bool"]]}`, `{"value":[1,2,3],"type":["tuple",["number","bool"]]}`, `{"value":[[1]],"type":["list",["tuple",["number","bool"]]]}`, `{"value":{"a":"x"},"type":["object",{"a":"number"}]}`,
		`{"value":{},"type":["object",{"a":"number"},["a"]]}`, `[1]`, `5`, `null`, `{}`, `{"value":["x"],"type":["set","number"]}`, `{"value":1,"type":"number"} x`, `{"value":1,"type":["list"]}`,
	} {
		read([]byte(text), "dynamic")
		read([]byte("["+text+"]"), "dynamic list")
		read([]byte(`{"k":`+text+`}`), "dynamic object/k")
	}
	for _, text := range []string{
		`"x"`, `"string" 1`, `"string"]`, `["list","bool"] 1`, `["list","bool"]]`, `["list","bool"`, `["list","bool",]`, `["list","bool",1]`, `["list"]`, `["list",]`, `["list"`, `[`, `[]`, `[1]`, `["foo"]`, `["foo","bool"]`, `[["list","bool"]]`,
		`{}`, `1`, `null`, `true`, `["list",null]`, `["list",1]`, `["list","x"]`, `["map",{}]`, `["object",null]`, `["object",[]]`, `["object","a"]`, `["object",{"a":1}]`, `["object",{"a":null}]`, `["object",{"a":"bool","a":"string"}]`,
		`["object",{"a":"bool"},["b"]]`, `["object",{"a":"bool"},["a","a"]]`, `["object",{"a":"bool"},[]]`, `["object",{"a":"bool"},null]`, `["object",{"a":"bool"},[1]]`, `["object",{"a":"bool"},"a"]`, `["object",{"a":"bool"},[null]]`,
		`["object",{"":"bool"},[null]]`, `["object",{"a":"bool"},["a"],1]`, `["tuple",null]`, `["tuple",{}]`, `["tuple",1]`, `["tuple",[1]]`, `["tuple",["bool"],1]`, `["tuple"]`, `["object"]`, ` [ "map" , "bool" ] `, "",
		"[\"object\",{\"e\\u0301\":\"bool\"}]", `["set",["tuple",[["object",{}]]]]`,
	} {
		readType([]byte(text))
	}

	// Go writes the data of a capsule, but a capsule in Blood has none. So these
	// rows have only the types, and values that Go does not write either.
	for _, t := range []string{
		"capsule/door", "capsule/door list", "capsule/door set map", "capsule/door tuple/1", "string capsule/door object/a,b", "capsule/door tuple/1 object/a list",
	} {
		writeType(t)
		write(t+" null", t)
		write(t+" null", "dynamic")
		write(t+" null "+t+" null [2]", "dynamic list")
		write("n:1 "+t+" null <a,b>", "number dynamic object/a,b")
		write(t+" unknown", "dynamic")
		write(t+" null (1) mark/a", "dynamic")
		read([]byte("null"), t)
	}
	write("c:door:7", "dynamic")
	write("c:door:7 (1)", "dynamic")
	write("c:door:7 number unknown (2)", "dynamic")
	write("c:door:7 #1", "dynamic set")
	write("c:door:7", "string")
	write("c:door:7", "capsule/key")

	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

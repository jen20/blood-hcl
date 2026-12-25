package main

import (
	"encoding/csv"
	"math/rand"
	"strings"

	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// encodings writes the rows of encodings.tsv, the calls of csvdecode, jsonencode and
// jsondecode.
func encodings(path string) error {
	rows, err := newStdlibRows(path)
	if err != nil {
		return err
	}
	special := []string{"string null", "string unknown", "string notnull", "dynamic unknown", "dynamic null", "n:1"}

	table := func(text string) {
		// The programs cannot have a type with such a name.
		names, _ := csv.NewReader(strings.NewReader(text)).Read()
		all := strings.Join(names, "")
		if len(names) == 1 && all == "" || strings.ContainsAny(all, " \t\r\n,") {
			return
		}
		rows.call("csvdecode", stdlib.CSVDecodeFunc, stringWordOf(text))
	}
	for _, text := range []string{
		"", "\n", "\n\n\r\n", "\r", "a", "a\n", "a\r\n", "a,b\n1,2", "a,b\n1,2\n", "a,b\r\n1,2\r\n3,4\r\n", "b,a\n1,2\n", "a,b\n1", "a,b\n1,2,3", "a,b\n\n1,2\n\n\n3,4\n", "a,a\n1,2",
		",\n1,2", ",a\n1,2", "a\n\"1\"", "a\n\"1\n2\"\n", "a\n\"1\r\n2\"\n", "a\n\"1\n\n2\"\n", "a\n\"1\"\"2\"\n", "a\n\"\"\n", "a\n\"\"\"\"\n", "a\n\"1\"2\n", "a\n1\"2\n", "a\n\"1",
		"a\n\"1\n", "a\n\"1\n2\n3", "a\n\"1\n2\n3\n", "a\n\"", "a\n\"\n", "a\n\"\"\"", "a\n1\r", "a\n1\r\r\n", "a\n\r\n", "a\n\r", "a\n \n", "a, b\n 1, \"2\"", "a, b\n 1, 2 ", "\"a\",\"b,c\"\n1,2",
		"\"a\nb\",c\n1,2\n1", "\"a\nb\",c\n1,\"", "a\n1,2", "a,b\n1,2\n3", "a,b\n\"x\ny\",2\n3", "a\n\"x\ny\"z", "a\n\"x\ny\n\"z", "\"a", "a\"", "\"a\"b", "é,日本\nü,\"語\"", "\ufeffa\n1", "a\tb\n1\t2",
		"id,name,size\n1,foo,100\n2,bar,200\n3,baz,300\n", "a\n\"1\"\r", "a\n\"1\"\r\n", "a\n\"1\r\"", "a,\"b\"\r\n\"1\",2\r\n", "a\n,", "a,b\n,", "x\n\"\"\r\n\"\"\n",
	} {
		table(text)
	}
	rnd := rand.New(rand.NewSource(22))
	for range 1500 {
		var b strings.Builder
		b.WriteString([]string{"a\n", "a,b\n", "a,\"b\"\r\n", ""}[rnd.Intn(4)])
		for range rnd.Intn(12) {
			b.WriteString([]string{"\"", "\"", ",", "\n", "\r\n", "\r", "x", "é", " "}[rnd.Intn(9)])
		}
		table(b.String())
	}

	types := []string{
		"string", "number", "bool", "dynamic", "string list", "number set", "bool map", "tuple/0", "string number tuple/2", "object/", "string number object/a,b", "dynamic list", "capsule/door",
		"capsule/door list", "dynamic object/a",
	}
	for _, t := range types {
		for _, state := range []string{"null", "unknown", "notnull", "null mark/a", "unknown mark/a"} {
			rows.call("jsonencode", stdlib.JSONEncodeFunc, t+" "+state)
			rows.call("jsonencode", stdlib.JSONEncodeFunc, t+" "+state+" (1)")
			rows.call("jsonencode", stdlib.JSONEncodeFunc, t+" "+state+" [1]")
			rows.call("jsonencode", stdlib.JSONEncodeFunc, t+" "+state+" {k}")
		}
	}
	for _, v := range []string{
		"s:", "s:a", "s:<a>&\"\\", "x:e280a8 ", "n:0", "n:-0", "n:1.5", "n:1e30", "n:inf", "true", "string emptylist", "string emptymap", "string emptyset", "dynamic emptylist", "(0)", "<>",
		"n:1 n:2 [2]", "s:b s:a #2", "n:1 n:2 {b,a}", "n:1 s:x <b,a>", "n:1 s:x mark/m (2) mark/n", "n:inf [1]", "n:1 [1] n:2 [1] [2] <a> (1)", "string unknown ^ab",
		"n:1 number unknown #2", "string unknown s:a <a,b>",
	} {
		rows.call("jsonencode", stdlib.JSONEncodeFunc, strings.TrimSpace(v))
	}

	decode := func(text string) { rows.call("jsondecode", stdlib.JSONDecodeFunc, stringWordOf(text)) }
	for _, text := range []string{
		"null", "true", "false", "0", "-1.5e3", "\"\"", "\"a\"", "\"\\u0041\\n\"", "[]", "{}", "[1,\"a\",null,[true]]", "{\"b\":1,\"a\":[]}", " { \"a\" : 1 } ", "{\"a\":1,\"a\":2}", "{\"a\":null}",
		"\"e\\u0301\"", "1e400", "123456789012345678901234567890",
	} {
		decode(text)
	}
	prefixes := []string{
		"{", "[", "n", "t", "f", "tx", "\"", "\"abc", "-", "0", "9", ".", "+", "x", "N", "}", "]", "'", "\\", "é", "/", "e\u0301", "\u200b{",
	}
	for _, p := range prefixes {
		rows.call("jsondecode", stdlib.JSONDecodeFunc, "string unknown ^"+p)
		rows.call("jsondecode", stdlib.JSONDecodeFunc, "string notnull ^"+p)
	}
	for _, v := range append(special, "s:1 mark/a", "string unknown mark/a", "s:x [1]") {
		rows.call("csvdecode", stdlib.CSVDecodeFunc, v)
		rows.call("jsondecode", stdlib.JSONDecodeFunc, v)
	}
	return rows.close()
}

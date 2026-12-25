package main

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// textFormats writes the rows of format.tsv, the calls of format and formatlist.
func textFormats(path string) error {
	rows, err := newStdlibRows(path)
	if err != nil {
		return err
	}
	format := func(text string, programs ...string) {
		rows.call("format", stdlib.FormatFunc, append([]string{stringWordOf(text)}, programs...)...)
	}
	list := func(text string, programs ...string) {
		rows.call("formatlist", stdlib.FormatListFunc, append([]string{stringWordOf(text)}, programs...)...)
	}

	letters := "vtbdoxXeEfgGsq"
	values := []string{
		"n:0", "n:-0", "n:1", "n:-42", "n:255", "n:1.5", "n:-0.05", "n:1e21", "n:1e-7", "n:123456.789", "n:inf", "n:-inf", "s:", "s:hello", "s:12", "s:-1.5", "s:true",
		"x:" + fmt.Sprintf("%x", "noe\u0308l 👩‍👩‍👧 <a>"), "true", "false", "string null", "number null", "dynamic null", "s:a s:b [2]", "n:1 s:b (2)", "n:1 true <b,a>", "n:2 n:1 #2",
	}
	options := []string{"", "#", "+", " ", "-", "0", "+ ", "-0", "10", "-10", "010", "-010", "+10", " 010", "#10", "#012", ".0", ".", ".2", ".3", "12.3", "-12.3", "012.3", "+012.3", "#.4", "3", "# 0-+14.1"}
	for i, option := range options {
		for j, letter := range letters {
			for k, v := range values {
				if i > 4 && (i+j+k)%4 != 0 {
					continue
				}
				format("<%"+option+string(letter)+">", v)
			}
		}
	}
	for _, letter := range letters {
		for _, option := range []string{"10000010", ".10000010", "10000010.5", "99999999999", "18446744073709551626", "9223372036854775817", ".18446744073709551617", ".99999999999999999999.", "10000009.99999999", "18446744073709551619.18446744073709551618"} {
			// Go would make a text of this length.
			if strings.ContainsRune("vsq", letter) && !strings.HasPrefix(option, "18") && !strings.HasPrefix(option, "92") && !strings.HasPrefix(option, ".") {
				continue
			}
			format("%"+option+string(letter), "n:5")
			format("%"+option+string(letter), "n:-1.5")
		}
	}
	// The largest and smallest numbers in each place of a verb.
	limits := []string{
		"2147483647", "2147483648", "4294967295", "4294967296", "9223372036854775806", "9223372036854775807", "9223372036854775808", "9223372036854775809", "18446744073709551614", "18446744073709551615",
		"18446744073709551616", "18446744073709551617", "27670116110564327423", "27670116110564327424", strings.Repeat("9", 400),
	}
	for _, limit := range limits {
		for _, letter := range letters {
			// The text of Go would have this length if the wrapped number is large.
			n := int64(0)
			for _, c := range limit {
				n = n*10 + int64(c-'0')
			}
			isText := strings.ContainsRune("vsq", letter)
			for _, v := range []string{"n:5", "n:-1.5", "s:abc"} {
				if !isText || n < 100 {
					for _, flags := range []string{"", "-", "0", "-0+#"} {
						format("%"+flags+limit+string(letter), v)
					}
					format("%"+limit+"."+limit+string(letter), v)
				}
				format("%."+limit+string(letter), v)
				format("%["+limit+"]"+string(letter), v)
				format("%"+string(letter)+"%["+limit+"]"+string(letter)+"%"+string(letter), v)
			}
		}
	}
	for _, letter := range "acijklmnpruwyzABCDFHIJKLMNOPQRSTUVWYZ" {
		format("%"+string(letter), "n:1")
	}
	for _, text := range []string{
		"", "plain", "%%", "a%%b%%", "%", "a%", "%5", "%5.", "%.", "%[", "%[1", "%[1]", "%[0]d", "%[]d", "%[a]d", "%[1d", "%[1]%", "%5%", "%é", "%5é", "%\n", "%'", "%\"", "%\\", "%-5!",
		"%[1]d", "%[2]d", "%[1]d %[1]s", "%[2]d %d", "%[2]d %[1]d", "%[3]d", "%d", "%d %d", "%d %d %d", "%s%s", "%[1]5d", "%5[1]d", "%5.1[2]f", "%.[1]f", "%*d", "%%%d%%", "%[18446744073709551617]d",
		"%[18446744073709551616]d", "%[9223372036854775807]d", "%[9223372036854775808]d", "é%d", "%d é %q", "%05[1]d|%-5[1]d|%+[2]d", "% x", "%s %é",
	} {
		format(text)
		format(text, "n:7")
		format(text, "n:7", "s:8")
		format(text, "s:x", "n:1.5", "true")
	}
	unknowns := []string{"string unknown", "dynamic unknown", "string notnull", "number unknown", "string unknown [1]", "s:a string unknown (2)", "string list unknown", "string unknown <a>"}
	for _, v := range unknowns {
		for _, text := range []string{"%s", "a%s", "hello-%s", "e\u0301%s", "%%x%s", "none", "a-%d %s", "bad-%!", "xy👩‍%s"} {
			format(text, v)
			format(text, "n:1", v)
			list(text, v)
			list(text, "n:1", v)
			list(text, "s:a s:b [2]", v)
		}
	}
	for _, f := range []string{"string null", "string unknown", "dynamic unknown", "n:5", "s:%s mark/f", "string unknown mark/f", "s:a [1]"} {
		rows.call("format", stdlib.FormatFunc, f, "s:a")
		rows.call("format", stdlib.FormatFunc, f, "s:a mark/m [1] mark/n")
		rows.call("formatlist", stdlib.FormatListFunc, f, "s:a mark/m [1] mark/n")
		rows.call("formatlist", stdlib.FormatListFunc, f)
	}
	for _, text := range []string{"", "plain", "%", "%s", "%d", "%s %s", "%s-%s-%s", "%[2]s", "%v %#v", "%[1]v", "%z"} {
		list(text)
		for _, v := range [][]string{
			{"s:a"},
			{"string emptylist"},
			{"(0)"},
			{"n:1 n:2 [2]"},
			{"n:2 n:1 #2"},
			{"n:1 s:b (2)"},
			{"n:1 n:2 [2]", "s:x"},
			{"s:x", "n:1 n:2 [2]"},
			{"n:1 n:2 [2]", "s:a s:b (2)", "true"},
			{"n:1 n:2 [2]", "s:a [1]"},
			{"s:x", "n:1 n:2 [2]", "string emptylist"},
			{"string emptylist", "s:x"},
			{"string list null", "s:a"},
			{"string list null"},
			{"dynamic null"},
			{"string string tuple/2 unknown"},
			{"string string tuple/2 unknown", "s:a [1]"},
			{"string string tuple/2 unknown", "s:a s:b [2]"},
			{"string unknown s:a [2]"},
			{"string unknown s:a #2"},
			{"s:b string unknown (2)", "s:x"},
			{"string set unknown", "string emptylist"},
			{"dynamic unknown", "string emptylist"},
			{"s:a s:b {x,y}"},
			{"s:a <x>", "n:1 n:2 [2]"},
			{"s:a [1] s:b [1] [2]"},
			{"string null s:a [2]"},
			{"s:a mark/m [1]", "s:b [1] mark/n"},
			{"string emptylist", "string unknown"},
			{"string list unknown len>=2", "s:a [1]"},
			{"dynamic emptylist", "dynamic null"},
		} {
			list(text, v...)
		}
	}
	rnd := rand.New(rand.NewSource(22))
	pick := func(from []string) string { return from[rnd.Intn(len(from))] }
	for range 2500 {
		var b strings.Builder
		for range 1 + rnd.Intn(3) {
			b.WriteString(pick([]string{"", "", "a", "é ", "%%"}))
			b.WriteString("%")
			for range rnd.Intn(3) {
				b.WriteString(pick([]string{"0", "#", "-", "+", " "}))
			}
			if rnd.Intn(2) == 0 {
				fmt.Fprint(&b, 1+rnd.Intn(30))
			}
			if rnd.Intn(2) == 0 {
				fmt.Fprintf(&b, ".%d", rnd.Intn(25))
			}
			if rnd.Intn(4) == 0 {
				fmt.Fprintf(&b, "[%d]", 1+rnd.Intn(3))
			}
			b.WriteByte(letters[rnd.Intn(len(letters))])
		}
		var programs []string
		for range 1 + rnd.Intn(3) {
			if rnd.Intn(2) == 0 {
				programs = append(programs, fmt.Sprintf("n:%d.%de%d", rnd.Intn(2000)-1000, rnd.Intn(10000), rnd.Intn(40)-20))
			} else {
				programs = append(programs, pick(values))
			}
		}
		format(b.String(), programs...)
	}
	return rows.close()
}

// stringWordOf gives the word of a program for any text.
func stringWordOf(text string) string { return "x:" + fmt.Sprintf("%x", text) }

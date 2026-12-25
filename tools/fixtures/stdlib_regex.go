package main

import (
	"math/rand"
	"regexp"
	"strings"
	"unicode"

	"github.com/zclconf/go-cty/cty/function"
	"github.com/zclconf/go-cty/cty/function/stdlib"
)

// regexPatterns has at least one pattern for each part of the syntax of Go, and
// for each error of its parser. The text after " @ " is the text to search. A
// pattern without one uses all of regexTexts.
var regexPatterns = []string{
	// Characters and escapes.
	`abc`, `é`, `日本`, `\.`, `\_`, `\-`, `\ `, `\#`, `\é @ é`, `\q`, `\8`, `\1`, `\07 @ ` + "\a", `\101`, `\1011`, `\18`, `\0`, `\012 @ ` + "\n",
	`\x41`, `\x4`, `\x`, `\xg1`, `\x{41}`, `\x{}`, `\x{1F600} @ 😀`, `\x{110000}`, `\x{41`, `\x{4g}`, `\x{D800}`, `\x{000000000041}`,
	`\a\f\t\n\r\v @ ` + "\a\f\t\n\r\v", `\e`, `\Z`, `\G`, `\K`, `\R`, `\X`, `\C`, `\h`, `\N`, `\u0041`,
	// Text between \Q and \E.
	`\Qa.b\E @ a.b`, `\Qa.b\E @ acb`, `\Qa.b @ a.b`, `\Q(*\E+ @ (***`, `\Q\E`, `\Q\E*`, `a\Q\E*`, `a*\Q\E*`, `\Qab\E* @ abbb`, `\Q\\E @ \`, `\E`, `(?i)\Qa-B\E @ A-b`, `[\Qa\E]`,
	// Any character, and classes.
	`.`, `.+`, `(?s).+`, `(?s:.)+`, `[abc]+`, `[^abc]+`, `[a-c]+`, `[^a-c\n]+`, `[]a]+ @ ]a`, `[^]a]+ @ ]ab`, `[]`, `[^]`, `[a`, `[a-`, `[-a]+ @ a-`, `[a-]+ @ a-`, `[a-b-c]+ @ a-c`, `[c-a]`,
	`[--/]+ @ -./`, `[a&&b]+ @ a&b`, `[a--b]`, `[a~~b]+ @ a~b`, `[[a]+ @ [a`, `[a[b]c] @ ab]c]`, `[[]+ @ [`, `[\]]+ @ ]`, `[\\]+ @ \`, `[\^a]+ @ ^a`, `[a^]+ @ ^a`, `[.]+ @ a.`, `[$]+ @ $`,
	`[\n]+`, `[\x41-\x43]+`, `[\x{41}-\x{43}]+`, `[\101-\103]+`, `[\a]`, `[\b]`, `[\A]`, `[\z]`, `[\q]`, `[é-ü]+`, `[^é]+`, `[\x{0}-\x{10FFFF}]+`, `[^\x{0}-\x{10FFFF}]`, `a|[^\x{0}-\x{10FFFF}]`,
	`[^\x{0}-\x{10FFFF}]*a`, `([^\x{0}-\x{10FFFF}])?a`, `[\x{D800}-\x{DFFF}]`, `[^\x{D800}]+`, `[ #]+ @  # `, `[a-a]+`,
	// Perl and POSIX classes.
	`\d+`, `\D+`, `\s+`, `\S+`, `\w+`, `\W+`, `[\d]+`, `[^\d]+`, `[\D]+`, `[\s\d]+`, `[^\s\d]+`, `[\w-]+ @ a-b`, `[\d-z]+ @ 1-z`, `[a-\d]`, `\s @ ` + "\v", `\s @ ` + "\u0085", `\s @ ` + "\u00a0", `\d @ ٣`,
	`[[:alnum:]]+`, `[[:alpha:]]+`, `[[:ascii:]]+`, `[[:blank:]]+`, `[[:cntrl:]]+`, `[[:digit:]]+`, `[[:graph:]]+`, `[[:lower:]]+`, `[[:print:]]+`, `[[:punct:]]+`, `[[:space:]]+`, `[[:upper:]]+`,
	`[[:word:]]+`, `[[:xdigit:]]+`, `[[:^alnum:]]+`, `[[:^alpha:]]+`, `[[:^ascii:]]+`, `[[:^blank:]]+`, `[[:^cntrl:]]+`, `[[:^digit:]]+`, `[[:^graph:]]+`, `[[:^lower:]]+`, `[[:^print:]]+`, `[[:^punct:]]+`,
	`[[:^space:]]+`, `[[:^upper:]]+`, `[[:^word:]]+`, `[[:^xdigit:]]+`, `[^[:alpha:]]+`, `[^[:^alpha:]]+`, `[[:alpha:][:digit:]_]+`, `[[:nope:]]`, `[[:alpha]`, `[[:alpha:]`, `[:alpha:]+ @ alph:`, `[[:alpha:]-z]+ @ a-z`, `[[=a=]]+`, `[[.a.]]+`,
	// Unicode classes.
	`\pL+`, `\PL+`, `\pN+`, `\p{L}+`, `\P{L}+`, `\p{^L}+`, `\P{^L}+`, `\p{Lu}+`, `\p{Ll}+`, `\p{Letter}+`, `\p{greek}+`, `\p{Greek}+`, `\p{Old_Italic}+ @ 𐌀a`, `\p{old italic}+ @ 𐌀a`, `\p{Han}+`, `\p{Any}+`, `\p{Zs}+`,
	`\p{ASCII}+`, `\P{ascii}+`, `\p{Assigned}+`, `\p{Cn} @ ` + "\u0378", `\p{Lc}+`, `\p{LC}+`, `\p{Cased_Letter}+`, `\p{UppercaseLetter}+`, `\p{L}\p{N}`, `[\p{Lu}\d]+`, `[^\p{Lu}\d]+`, `[\P{Lu}]+`, `\p{Nope}`, `\p`, `\pX`, `\p{}`, `\p{L`, `\p{^}`,
	`\p{^^L}`, `[\p{Nope}]`, `\p{Script=Greek}`, `\p{Alphabetic}`, `\pé`, `\p{Cs}`, `\P{Cs}+`, `\p{Zl}+ @ ` + "\u2028", `\p{digit}+`, `\p{cntrl}+`, `\p{punct}+`, `\p{Mn}+`, `e\pM @ x` + "\u0323\u0307" + `e` + "\u0325\u0308",
	// Case.
	`(?i)ABC`, `(?i)k+ @ kKK`, `(?i)s+ @ sSſ`, `(?i)[a-z]+ @ aZſK`, `(?i)[^k]+ @ aKbKc`, `(?i)É+ @ éÉ`, `(?i)σ+ @ σΣς`, `(?i)[σ]+ @ σΣς`, `(?i)\w+ @ aſK`, `(?i)\W+ @ aſK`, `(?i)[\W]+ @ aſK`, `(?i)[^\W]+ @ aſK`, `(?i)[[:lower:]]+ @ aBſ`,
	`(?i)[[:^lower:]]+ @ aBſ1`, `(?i)\p{Lu}+ @ aBſ`, `(?i)\P{Lu}+ @ aB1`, `(?i)[^\p{Lu}]+ @ aB1`, `(?i)\p{Greek}+ @ µα`, `(?i)\p{LC}+ @ ` + "a\u0323\u0345", `(?i)İ @ i`, `(?i)ß @ ẞ`, `(?i)ǆ @ ǅ`, `(?i)ǅ+ @ ǄǅǆDž`, `(?i:a)b @ Ab`, `(?i:a)b @ AB`,
	`(?i)a(?-i)b @ Ab`, `(?i)a(?-i)b @ AB`, `(?i)a(?-i:b)c @ AbC`, `(?i)a|b @ B`, `(a(?i)b)c @ aBc`, `(a(?i)b)c @ aBC`, `(?i)[A-\x{1e943}]+`, `(?i)[@-_]+ @ a@_`, `(?i)[+-9]+`, `(?i)\x41 @ a`, `(?i)[ǅ]+ @ Ǆǅǆ`, `(?i)ꮿ+ @ ꮿᏯ`,
	// Other flags.
	`(?U)a+`, `(?U)a+?`, `(?U)a*?b`, `(?U:a+)a`, `(?-U)a+`, `(?m)^b$`, `(?m)^`, `(?m)$`, `(?m)^.*$`, `(?m-m)^b$`, `(?ims)A.B`, `(?i-s)A.B`, `(?s)a.b`, `(?-s).+`, `(?s-m:^.+$)`, `(?)a`, `(?:)a`, `(?-)a`, `(?i-)a`, `(?--i)a`, `(?i`, `(?`, `(?i-i)A`,
	`(?x)a b`, `(?u)a`, `(?P)a`, `(?#c)a`, `(?=a)`, `(?!a)`, `(?<=a)b`, `(?<!a)b`, `(?>a)`, `(?|a)`, `(?&a)`, `(?1)`, `(?R)`, `(?ii)A`, `(?i)(?-i)A`, `(?m:^)b`, `(?i)*`, `a(?i)*`, `a*(?i)*`, `a*(?i)+?b`, `(?i-m)$`,
	// The places between characters.
	`^`, `$`, `^a`, `a$`, `^$`, `$^`, `a^`, `$a`, `\A`, `\z`, `\Aa`, `a\z`, `(?m)\Ab`, `(?m)a\z`, `\b`, `\B`, `\bb`, `b\b`, `\Bb`, `b\B`, `\b\w+\b`, `\bé`, `a\bé`, `é\B`, `\B.\B`, `\b\B`, `^*`, `$+a`, `\b*a`, `\b+a`, `(?:^)*a`, `(^)*a`, `(^)+a`, `(\b)?`, `(|^)a`, `(?:^|b)a`,
	`(^a|b)`, `(a|b$)`, `\b{2}a`, `(?i)\bk`, `(?:\b|é)a`, `^|a`, `(?m)^\s+|\s+$`,
	// Repeats.
	`a*`, `a+`, `a?`, `a*?`, `a+?`, `a??`, `a*?b`, `a+?b`, `a{2}`, `a{2,}`, `a{1,2}`, `a{0}`, `a{0,0}b`, `a{0,}`, `a{1}`, `a{1,}`, `a{0,1}`, `a{2}?`, `a{1,}?`, `a{1,2}?`, `a{2,1}`, `a{,2} @ a{,2}`, `a{2 @ a{2`, `a{ @ a{`, `a{} @ a{}`, `a{x} @ a{x}`, `a{2,x} @ a{2,x}`,
	`a{02} @ a{02}`, `a{1, 2} @ a{1, 2}`, `a{1001}`, `a{1000}`, `a{0,1000}`, `a{0,1001}`, `a{1001,}`, `a{99999999999}`, `a{1,99999999999}`, `(a{100}){11}`, `(a{100}){10}`, `(?:a{0}b{40}){30}`, `(?:(?:a{40}){0}b){30}`, `((a{10}){10}){10}`, `((a{10}){10}){11}`, `(a{500,}){3}`,
	`(a{2}){0,}`, `{`, `}`, `{1}`, `a}`, `a**`, `a*+`, `a++`, `a+*`, `a?*`, `a???`, `a*??`, `a{2}{3}`, `a{2}*`, `a*{2}`, `a+?+`, `*`, `+a`, `?`, `(*)`, `(+a)`, `a|*`, `|*`, `(?:*)`, `^*`, `(a)*{2}`, `{2}`, `(?:a*)*`, `(?:a*)+`, `(?:a+)?`, `(?:a?)*`, `(?:a*?)*`, `(?:a*)*?b`, `(?:a{2}){2}`,
	`(?:ab)*`, `(?:ab)c*`, `(?:a|b)*`, `(?:a|ab)(?:c|bcd)(?:d*)`, `ab*`, `ab{2}`, `(?:)*`, `(?:)+a`, `(?:){3}a`, `()*`, `()+`, `(){2}a`, `(?:|)*a`, `(|)+`, `(a|b)*?c`, `(a)(b)?`, `(a)|b`,
	// Groups, alternatives and empty matches.
	`()`, `(a)`, `((a))`, `(a)(b)`, `(a|b)`, `(a|ab)`, `(ab|a)`, `(a|ab)(b?)`, `(|a)`, `(a|)`, `(|a)*`, `(|a)+`, `(a|)*`, `(a|)+`, `(a*)*`, `(a*)+`, `(a*?)*`, `(a*?)+`, `(a?)*`, `(a?)+`, `(a+)*`, `(a*)*?`, `(a*)+?`, `((a)|b)*`, `((a)|b)+`, `((a)|(b))*`, `(?:(a)|b)*`, `(?:(a)|(b))+`,
	`(a*)(a*)`, `(a*?)(a*)`, `(a+)(b+)`, `(a|b|ab)*`, `(ab|a|b)+?$`, `(a){0}b`, `(a){0,2}`, `(a){2,3}`, `(a|b){2}`, `(a*){2}`, `(a*){2,}`, `(a|){3}`, `(a?){3}`, `(a??){3}`, `(a?){2,}`, `|a`, `a|`, `|`, `||a`, `a||b`, `(a|b)|c`, `a|b|c|d`, `abc|abd|ab`, `(?:a|b|)c`, `(a(b(c)))`, `(a)?(b)?(c)?`,
	`(?:(?:(?:a)))`, `(?:a)`, `(?:a|b)`, `(?:a|b)c`, `x*`, `(x)*`, `b*|a`, `(a`, `a)`, `(`, `)`, `(()`, `())`, `(?:a`, `a|(b`, `a))`, `(a|b`, `)(`,
	// A repeat of something that can match without a character, where this is not the last choice.
	`(?:b?|a+|a+?)+ @ bac`, `(?:b|b*|a[ab]*?a*)+ @ ba`, `(?:(?:(?:a)+?)*?b?)* @ bab`, `(?:(?:^+?|.??^*)*?[ab]*)+ @ aac`, `(?:(a)|(b*))* @ ac`, `(b?|a+)* @ ba`, `((b?|a+)*c|(d))+ @ bacd`, `(?:b?|a){2,} @ ba`, `(?:(x)??|(?P<n>a))+ @ xa`, `(?U)(?:b*|(a))*c @ bac`,
	// Names.
	`(?P<x>a)`, `(?<x>a)`, `(?P<x>a)(?P<y>b)?`, `(?P<x>a)(?P<x>b)`, `(?P<x>a)|(?P<x>b)`, `(?P<x>a)(b)`, `(a)(?<y>b)`, `(?P<x>a)(?:b)`, `(?P<1>a)`, `(?P<x_1>a)`, `(?P<>a)`, `(?P<x-y>a)`, `(?P<é>a)`, `(?P<x`, `(?P<x>`, `(?P<`, `(?P<x a)`, `(?<`, `(?<x`, `(?'x'a)`, `(?P=x)`, `(?P>x)`, `(?P<x>a|b)*`,
	`(?P<b>b)|(?P<a>a)`, `(?P<x>)`,
	// Patterns that people write.
	`(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))? @ v1.22.333-rc.1`, `^(?:(?P<scheme>[^:/?#]+):)?(?://(?P<authority>[^/?#]*))? @ https://example.com/a?b#c`, `[\w.+-]+@[\w-]+\.[\w.-]+ @ mail x.y+z@example.co.uk now`,
	`^arn:aws:iam::(\d{12}):role/(.+)$ @ arn:aws:iam::123456789012:role/a/b`, `(?i)^(true|yes|1)$ @ YES`, `"([^"\\]|\\.)*" @ say "a \"b\" c" now`, `(?m)^\s*#.*$ @ ` + "a\n  # b\nc # d", `[^/]+$ @ a/b/c.txt`, `^\s+|\s+$ @   a b  `, `(\w+)\s+(\w+) @ hello  world`,
	`(?:a|b)*abb @ abababb`, `(x+x+)+y @ xxxxxxxxxxxxxxxxxxxxxxxxxx`, `(.*)(\d+) @ abc123`, `(.*?)(\d+) @ abc123`, `(.*)-(.*)-(.*) @ a-b-c-d`,
}

var regexTexts = []string{"", "a", "aabbc", "ab\nb c1é-Z"}

var regexReplacements = []string{
	``, `x`, `$0`, `[$1]`, `${1}x`, `$1x`, `$$`, `$$1`, `$`, `a$`, `$ 1`, `${`, `${1`, `${}`, `${x}`, `$x`, `$x-$y`, `${x}y`, `$xy`, `$2$1`, `$9`, `$00`, `$01`, `${0}`, `$999999999999`, `$100000000`, `$é`, `$1é`, `$_`, `${x }`, `\1`, `\$1`, `$1$1$1`, `$-1`, `${1}${2}`, `$٣`, `$x_1`, `$x٣`,
}

// randomPattern makes a pattern from the parts of the syntax that decide which
// match wins. Most of the patterns are valid.
func randomPattern(rnd *rand.Rand, depth int) string {
	atoms := []string{"a", "b", "c", "a", "b", "ab", "é", ".", "[ab]", "[^a]", `\w`, `\d`, `\s`, `\b`, `\B`, "^", "$", "(?m:^)", "(?m:$)", `\z`, "(?i)", "(?i:K)", "(?s:.)", `\pL`, "(?U)", "", "", `\n`}
	repeats := []string{"*", "+", "?", "*?", "+?", "??", "{2}", "{0}", "{1}", "{0,2}", "{1,3}?", "{2,}", "{0,}?", "{1,}"}
	var s strings.Builder
	for range 1 + rnd.Intn(3) {
		atom := atoms[rnd.Intn(len(atoms))]
		if depth > 0 {
			switch rnd.Intn(6) {
			case 0, 1:
				atom = "(" + randomPattern(rnd, depth-1) + ")"
			case 2:
				atom = "(?:" + randomPattern(rnd, depth-1) + ")"
			case 3:
				atom = "(" + randomPattern(rnd, depth-1) + "|" + randomPattern(rnd, depth-1) + ")"
			}
		}
		s.WriteString(atom)
		if rnd.Intn(5) < 2 {
			s.WriteString(repeats[rnd.Intn(len(repeats))])
		}
	}
	if rnd.Intn(5) == 0 {
		return s.String() + "|" + randomPattern(rnd, depth)
	}
	return s.String()
}

func randomText(rnd *rand.Rand) string {
	letters := []string{"a", "b", "c", "a", "b", "a", "b", "é", "\n", " ", "1", "k", "K"}
	var s strings.Builder
	for range rnd.Intn(9) {
		s.WriteString(letters[rnd.Intn(len(letters))])
	}
	return s.String()
}

func regexes(path string) error {
	r, err := newStdlibRows(path)
	if err != nil {
		return err
	}
	find := func(pattern, text string) {
		r.call("regex", stdlib.RegexFunc, stringWord(pattern), stringWord(text))
		r.call("regexall", stdlib.RegexAllFunc, stringWord(pattern), stringWord(text))
	}
	replace := func(text, pattern, with string) {
		r.call("regexreplace", stdlib.RegexReplaceFunc, stringWord(text), stringWord(pattern), stringWord(with))
	}
	for i, p := range regexPatterns {
		pattern, text, ok := strings.Cut(p, " @ ")
		if ok {
			find(pattern, text)
			replace(text, pattern, "<$0|$1>")
			continue
		}
		if _, err := regexp.Compile(pattern); err != nil {
			find(pattern, "a")
			replace("a", pattern, "")
			continue
		}
		for _, text := range regexTexts {
			find(pattern, text)
		}
		replace(regexTexts[2+i%2], pattern, "<$0|$1>")
	}
	// The error of the other functions for these ends with a space, which a commit
	// hook removes from the file.
	replace("a", `\`, "")
	replace("a", `a\`, "")
	replace("aa", "(?P<1234567890>a)(?P<01>a)", "$1234567890-$01-$2")
	for _, with := range regexReplacements {
		replace("abcab", "(a)(b)?", with)
		replace("abcab", "(?P<x>a)(?P<y>b)?", with)
		replace("abcab", "(?P<x>c)|(?P<x>b)", with)
		replace("ab", "", with)
	}
	// One name of each table, and characters at its limits.
	for name, table := range ordered(unicode.Scripts) {
		text := "a"
		for _, x := range table.R16 {
			text += string(rune(x.Lo)) + string(rune(x.Hi)) + " "
			break
		}
		for _, x := range table.R32 {
			text += string(rune(x.Lo)) + string(rune(x.Hi)+1)
			break
		}
		r.call("regexall", stdlib.RegexAllFunc, stringWord(`\p{`+name+`}+`), stringWord(text))
	}
	for name := range ordered(unicode.CategoryAliases) {
		r.call("regexall", stdlib.RegexAllFunc, stringWord(`\p{`+name+`}+`), stringWord("aB1_ -+\u0301\u2028ʰ(\"«»)$²Ⅷ\t"))
	}

	special := []string{"string null", "string unknown", "string notnull", "dynamic unknown", "dynamic null", "n:1", "s:( mark/p", "s:(b) mark/p", "s:abc mark/s", "s:z"}
	for name, f := range ordered(map[string]function.Function{"regex": stdlib.RegexFunc, "regexall": stdlib.RegexAllFunc}) {
		for _, v := range special {
			r.call(name, f, v, "s:abc")
			r.call(name, f, "s:(b)", v)
			r.call(name, f, "s:(?P<x>b)", v)
			r.call(name, f, "s:(", v)
			r.call(name, f, v, v)
		}
		r.call(name, f)
		r.call(name, f, "s:a")
		r.call(name, f, "s:a", "s:a", "s:a")
	}
	for name, f := range ordered(map[string]function.Function{"regexreplace": stdlib.RegexReplaceFunc, "replace": stdlib.ReplaceFunc}) {
		for _, v := range special {
			r.call(name, f, v, "s:b", "s:x")
			r.call(name, f, "s:abc", v, "s:x")
			r.call(name, f, "s:abc", "s:b", v)
			r.call(name, f, "s:abc", "s:(", v)
		}
		r.call(name, f, "s:a", "s:a")
	}
	for _, text := range append(regexTexts, "éaéé", "aaaaa", "a.b.c", "e\u0301x") {
		for _, part := range []string{"", "a", "aa", "b", "ab", "é", ".", "abc", "\n", "x", text} {
			for _, with := range []string{"", "x", "aa", "$0", "\u0301"} {
				r.call("replace", stdlib.ReplaceFunc, stringWord(text), stringWord(part), stringWord(with))
			}
		}
	}

	rnd := rand.New(rand.NewSource(23))
	for range 2000 {
		pattern, text := randomPattern(rnd, 2), randomText(rnd)
		if rnd.Intn(3) == 0 {
			replace(text, pattern, "<$0|$1|$2>")
			continue
		}
		find(pattern, text)
	}
	return r.close()
}

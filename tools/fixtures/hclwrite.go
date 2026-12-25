package main

import (
	"bufio"
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// layoutSources are configurations with a layout that the tests of Go HCL do
// not have.
var layoutSources = []string{
	"", " ", "\t", "\n", "  \n", "a=1", "a=1  ", "a=1\n  ", "a=1\n\t", "\ufeff", "\ufeffa=1\n", "\ufeff\n a=1\n", "\ufeff  a=1\nbcd=2", "\ufeff\ufeffa=1\n",
	"a=1\r\nbcd =2 # x\r\n\r\nb  {\r\nc=1 // y\r\n}\r\n", "a=1\rb=2\n", "a=<<E\r\n  x\r\n  E\r\nb=1\r\n",
	"a=1 #x\nbcd=2 #y\n\ne=3 #z\n", "a=1 /*x*/\nbcd=2 /*y*/", "a=1 /*x*/", "/*x*/a=1\n/*x\ny*/b=2 #z\nc=3 #z\n", "#x\n  #y\na=1\n", "a=1 #x", "#x", "  #x", "b { #x\na=1 #y\n} #z\n",
	"é=1\ne\u0301=22\n😀=3\nab=\"👨‍👩‍👧\" #x\nabc=1 #y\n", "a=\"é\" #x\na=\"ee\" #x\na=\"\xff\" #x\n",
	"a=<<E\nx\nE\nb=1\nbcd=2\n", "b {\na=<<-E\n   x\n     ${ y+1 }\n  E\nb=1\n}\n", "a=f(<<E\nx\nE\n,2)\n", "a=[<<E\nx\nE\n  ,<<F\ny\nF\n]\n", "a=<<E\n${[\n1,\n2\n]}\nE\n", "a=<<E\n%{ if x }\ny\n%{ else }\nz\n%{ endif }\nE\n", "a=<<E\nx", "a=<<E\nx\n E  \n",
	"a=\"${ b }%{ if x~}y%{~ endif}${c}${ {} }${ {a=1} }\"\n", "a=\"${\nb\n}\" #x\nc=1 #y\n", "a=\"x\ny\"\n", "a=\"$\" \n", "a=\"${b # x\n}\"\n",
	"a=-1\nb=- 1\nc=1-1\nd=1 -1\ne=(-1)\nf=[-1,- 2]\ng=a?-1:-2\nh=1- -1\ni=!  a\nj=a== -1\nk=a&&-1\nl=a>=-1\nm=a%-1\nn={a=-1}\no=[for x in y:-x]\np={for k,v in y:k=>-v}\nq=-a[0]\nr=\"${-1}\"\ns=f(1)-1\n",
	"a=[for x in[1]:x]\nb=[for in in[in]:in]\nc=[in [1]]\nd=a [ 0 ]\ne=f ( 1 ) [ 0 ]\nf=\"a\" [0]\ng=1 [0]\nh=[1] [0]\ni={} [0]\n", "a=x::y (1)\nb=x :: y::z( a ... )\nc=a . b . *. c [ * ] . d\n",
	"a={}\nb={ }\nc={a=1}\nd={\na=1\nbcd=2,\n\"x y\"=3\n(z)=4\nw:5\n}\n", "a={b={c={d=1}}}\n", "a=[[[\n1\n]]]\n", "a=[[\n[\n1\n]\n]]\n", "a=[{\nb=1\n},{\nc=1\n}]\n", "a=f({\nb=1\n})\n", "}\na=1\n", "]]]\nb {\na=1\n}\n", "a=[\n1,\n2\n]]]\nb {\nc=1\n}\n",
	"b\"x\"  y{}\nb x{\n}\nb {a=1}\nb {\na=1}\nb { c {\nd=1\n}\n}\n", "a==1\n", "a=1=2\n", "a=(b=\n1)\n", "a=(\n1+\n2\n)\nb=3\n", "a=(b)=1\n", "a[\n0\n]=1\nb=1\n",
	"a=1;b=2\n", "a=1&2|3^~4\n", "a='x'\n", "a=`x`\n", "a=1 .5\n", "a=x.1 .2 .3\n", "a=x.*.1 .2\n", "a=x.0.y\nb=x.1 .e\nc=x.1 .ex5\nd=x.1.e-\n", "a=x.1 .e5-3\n", "a=x.1 .E-5\n", "a=x.1 .e--5\n", "a=! =1\n", "a=. . .\n", "a=b ?c :d\n", "a=b=>c\n",
	"a=1 /* x\ny */\nb=2 /* z */\n", "a=1\n#x\nbcd=2\n", "a=1\n\nbcd=2\n", "a=[\n#x\n1,#y\n22,#z\n]\n", "a=1\nb {\n}\nbcd=2\n", "a=[]\nbcd=[\n]\nef=1\n",
	"  terraform {\nrequired_version=\">= 1.0\"\n   required_providers {\naws={\nsource=\"hashicorp/aws\"\nversion=\"~> 5.0\"\n}\n}\n}\n\nresource \"aws_instance\"   \"web\" {\n  count=var.enabled?1:0 # only one\n  ami=data.aws_ami.ubuntu.id // from above\n\n  tags=merge(var.tags,{\n    Name=\"web-${count.index+1}\"\n    \"Long name\"=\"x\"\n  })\n  user_data=<<-EOF\n    #!/bin/sh\n    echo ${var.name}\n  EOF\n  lifecycle { create_before_destroy=true }\n}\n",
}

// layoutPieces build random sources. Most of them are not valid.
var layoutPieces = []string{
	"a", "bcd", "é", "e\u0301", "in", "for", "if", "1", "2.5", "=", "=", "=", " = ", "==", "=>", "(", ")", "[", "]", "{", "}", "{", "}", "[\n", "]\n", "{\n", "}\n", "(\n", ")\n", ",", ",", ".", ".", "...", "::", ":", "?", "!", "-", "-", "+", "*", "/", "%", "&&", "||", "<", ">=",
	" ", " ", "  ", "\t", "\n", "\n", "\n", "\r\n", "\n  ", "#x\n", " // y\n", "/*z*/", " /* z */\n", "/*\n*/", "#x", "\"", "\"x\"", "\"${", "}\"", "\"${a}\"", "\"%{ if a }", "%{endif}\"", "${", "<<E\n", "<<-E\n", "E\n", " E\n", "text", "\xff", "&", "~", ";", "'", "\ufeff",
	"a=1\n", "bcd = 2\n", "a=1 #x\n", "bcd=2 //x\n", "b {\n", "b \"x\" {\n", "a=<<E\nx\nE\n",
}

// randomSpaces puts a random number of spaces before each token. A token that
// had a space before it always keeps one.
func randomSpaces(rnd *rand.Rand, source string) string {
	tokens, _ := hclsyntax.LexConfig([]byte(source), "", hcl.InitialPos)
	var b strings.Builder
	end := 0
	for _, t := range tokens {
		spaces := pick(rnd, []int{0, 0, 0, 1, 2, 5})
		if t.Range.Start.Byte > end {
			spaces++
		}
		b.WriteString(strings.Repeat(" ", spaces))
		b.Write(t.Bytes)
		end = t.Range.End.Byte
	}
	return b.String()
}

// randomLayout gives a configuration that is mostly valid.
func randomLayout(rnd *rand.Rand, depth int) string {
	names := []string{"a", "bcd", "é", "in", "x.y", "long_name"}
	var b strings.Builder
	for range 1 + rnd.Intn(5) {
		b.WriteString(pick(rnd, []string{"", "", "", "\n", "# c\n", "/* c */ "}))
		end := pick(rnd, []string{"\n", "\n", "\n", " # c\n", " // c\n", " /* c */\n", "\r\n"})
		name := pick(rnd, []string{"a", "bc", "é", "in", "long_name"})
		switch n := rnd.Intn(9); {
		case n < 3:
			b.WriteString(name + " = " + randomExpression(rnd, names, rnd.Intn(4)) + end)
		case n == 3:
			b.WriteString(name + ` = "` + strings.ReplaceAll(randomTemplate(rnd, names, 1), "\n", "") + `"` + end)
		case n == 4:
			b.WriteString(name + " = <<-EOT\n" + randomTemplate(rnd, names, 1) + "\n  EOT\n")
		case n == 5:
			b.WriteString(name + " = " + randomCollection(rnd, names, 2) + end)
		case n == 6:
			b.WriteString(name + " = [" + end + randomExpression(rnd, names, 1) + "," + end + randomExpression(rnd, names, 1) + end + "]" + end)
		case n == 7:
			b.WriteString(name + " = f({" + end + randomLayout(rnd, 0) + "})" + end)
		case depth > 0:
			b.WriteString(name + ` "l" {` + end + randomLayout(rnd, depth-1) + "}" + end)
		default:
			b.WriteString(name + " { a = 1 }" + end)
		}
	}
	return b.String()
}

// moduleSources gives the texts in the tests of the Go formatter, and all the
// configurations that come with Go HCL.
func moduleSources() ([]string, error) {
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/hashicorp/hcl/v2").Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	dir := strings.TrimSpace(string(out))
	tests, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, "hclwrite", "format_test.go"), nil, 0)
	if err != nil {
		return nil, err
	}
	var sources []string
	ast.Inspect(tests, func(n ast.Node) bool {
		if text, ok := n.(*ast.BasicLit); ok && text.Kind == token.STRING {
			if s, err := strconv.Unquote(text.Value); err == nil {
				sources = append(sources, s)
			}
		}
		return true
	})
	err = filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !slices.Contains([]string{".hcl", ".hcldec", ".t"}, filepath.Ext(path)) {
			return err
		}
		text, err := os.ReadFile(path)
		sources = append(sources, string(text))
		return err
	})
	return sources, err
}

// joinsNumbers says whether Go removes the space in tokens such as `1 .2`, so
// that they become one number. This can make an error of a valid source. The
// README lists this difference.
func joinsNumbers(source string) bool {
	tokens, _ := hclsyntax.LexConfig([]byte(source), "", hcl.InitialPos)
	for i := range len(tokens) - 2 {
		if tokens[i].Type != hclsyntax.TokenNumberLit || tokens[i+1].Type != hclsyntax.TokenDot {
			continue
		}
		text := slices.Concat(tokens[i].Bytes, tokens[i+1].Bytes, tokens[i+2].Bytes)
		joined, _ := hclsyntax.LexConfig(text, "", hcl.InitialPos)
		if len(joined[0].Bytes) > len(tokens[i].Bytes) {
			return true
		}
	}
	return false
}

// hclLayouts writes a kind, a source, and what Go makes of it. A result that is
// the source is "same". The kind is "error" if Go finds an error in the source,
// "joined" if joinsNumbers is true, and otherwise "valid".
func hclLayouts(w *bufio.Writer) error {
	sources, err := moduleSources()
	if err != nil {
		return err
	}
	sources = append(sources, layoutSources...)
	rnd := rand.New(rand.NewSource(24))
	for range 1300 {
		sources = append(sources, randomPieces(rnd, layoutPieces, 24))
	}
	for range 500 {
		source := randomLayout(rnd, 2)
		sources = append(sources, source, randomSpaces(rnd, source))
	}
	for _, source := range sources {
		_, diags := hclsyntax.ParseConfig([]byte(source), "f", hcl.InitialPos)
		result := hclwrite.Format([]byte(source))
		text := "same"
		if !bytes.Equal(result, []byte(source)) {
			text = fmt.Sprintf("%x", result)
		}
		kind := "valid"
		if joinsNumbers(source) {
			kind = "joined"
		} else if diags.HasErrors() {
			kind = "error"
		}
		_, _ = fmt.Fprintf(w, "%s\t%x\t%s\n", kind, source, text)
	}
	return nil
}

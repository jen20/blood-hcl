package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/dynblock"
	"github.com/hashicorp/hcl/v2/hcldec"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	hcljson "github.com/hashicorp/hcl/v2/json"
)

var (
	twiceSeeds = []int64{33, 34, 35}
	twiceRows  = 250
)

// twiceCases are bodies for two expansions. The first one makes dynamic blocks
// for the second one.
var twiceCases = []string{
	"dynamic \"dynamic\" {| for_each = [\"m\"]| iterator = it| labels = [\"m\"]| content {|  for_each = [\"p\", \"q\"]|  iterator = it|  labels = [it.value]|  content {|  }| }|}",
	"dynamic \"dynamic\" {| for_each = [\"m\"]| iterator = it| labels = [\"m\"]| content {|  for_each = [\"p\", \"q\"]|  labels = [it.value]|  content {|  }| }|}",
	"dynamic \"dynamic\" {| for_each = [\"m\"]| iterator = it| labels = [\"m\"]| content {|  for_each = [\"p\", \"q\"]|  labels = [\"${it.value}-${m.value}\"]|  content {|  }| }|}",
	"dynamic \"dynamic\" {| for_each = [\"m\"]| iterator = s| labels = [\"m\"]| content {|  for_each = [1]|  labels = [s]|  content {|  }| }|}",
	"dynamic \"dynamic\" {| for_each = [\"t\"]| iterator = it| labels = [it.value]| content {|  for_each = [it.key, 5]|  iterator = it|  content {|   x = [it.key, it.value]|  }| }|}",
	"dynamic \"dynamic\" {| for_each = [\"t\"]| labels = [dynamic.value]| content {|  for_each = [dynamic.key, 5]|  content {|   x = [dynamic.value, t.value]|   dynamic \"m\" {|    for_each = [t.value]|    iterator = dynamic|    labels = [dynamic.value]|    content {|     n = dynamic.key|    }|   }|  }| }|}",
	"dynamic \"b\" {| for_each = [\"x\", \"y\"]| iterator = it| content {|  dynamic \"dynamic\" {|   for_each = [\"m\"]|   iterator = d|   labels = [d.value]|   content {|    for_each = [it.value]|    labels = [it.value]|    content {|    }|   }|  }| }|}",
}

func twiceText(source string) string {
	var raw hcl.Body
	if strings.HasPrefix(source, "{") {
		file, diags := hcljson.Parse([]byte(source), "f")
		if diags.HasErrors() {
			return failed
		}
		raw = file.Body
	} else {
		file, diags := hclsyntax.ParseConfig([]byte(strings.ReplaceAll(source, "|", "\n")+"\n"), "f", hcl.InitialPos)
		if diags.HasErrors() {
			return failed
		}
		raw = file.Body
	}
	ctx := dynamicContext()
	v, diags := hcldec.Decode(dynblock.Expand(dynblock.Expand(raw, ctx), ctx), dynamicSpec(3), ctx)
	return plainProgram(v) + "\t" + sortedDiagnostics(diags)
}

// twiceBody gives a body in which the iterators often have the same names. No
// collection is marked or unknown, because Go loses that in the second expansion.
func twiceBody(rnd *rand.Rand, scope []string, depth int, around string) string {
	collections := []string{"l", "m", "set", "o", "one", "deep", "e", "[1, 2]", "{ k = [1, 2] }"}
	values := []string{"1", "n", "s", "l", "\"x-${s}\""}
	for _, name := range scope {
		values = append(values, name+".key", name+".value", "\"${"+name+".key}\"")
		collections = append(collections, "["+name+".key, "+name+".value]", "[for v in l : "+name+".key]", name+".value")
	}
	var b strings.Builder
	switch isLeaf := around == "l" || around == "m" || around == "w"; {
	case !isLeaf && rnd.Intn(2) == 0:
		fmt.Fprintf(&b, "x = %s|", pick(rnd, values))
	case isLeaf && rnd.Intn(2) == 0:
		b.WriteString(pick(rnd, []string{"n = 1|", "n = n|"}))
	}
	if around == "l" || around == "m" {
		if rnd.Intn(2) == 0 {
			fmt.Fprintf(&b, "s = %s|", pick(rnd, values))
		}
		return b.String()
	}
	if depth == 0 {
		return b.String()
	}
	kinds := []string{"t", "o", "b", "m", "m", "l", "w"}
	if around == "w" {
		kinds = []string{"l"}
	}
	for range 1 + rnd.Intn(2) {
		kind := pick(rnd, kinds)
		n := labelCounts[kind]
		dynamic := func(scope, collections []string) string {
			iterator := kind
			s := fmt.Sprintf("for_each = %s|", pick(rnd, collections))
			if rnd.Intn(2) == 0 {
				iterator = pick(rnd, []string{"it", "outer", "dynamic", "l"})
				s += "iterator = " + iterator + "|"
			}
			if n > 0 {
				list := []string{}
				for range n {
					list = append(list, pick(rnd, append([]string{"\"a\"", iterator + ".key", iterator + ".key", iterator + ".value"}, values...)))
				}
				s += "labels = [" + strings.Join(list, ", ") + "]|"
			}
			return s + "content {|" + twiceBody(rnd, append(slices.Clone(scope), iterator), depth-1, kind) + "}|"
		}
		switch rnd.Intn(4) {
		case 0:
			fmt.Fprintf(&b, "dynamic \"%s\" {|%s}|", kind, dynamic(scope, collections))
		case 1:
			b.WriteString(kind + strings.Repeat(" \"p\"", n) + " {|" + twiceBody(rnd, scope, depth-1, kind) + "}|")
		default:
			iterator := pick(rnd, []string{"outer", "dynamic", "it", "t"})
			collection, label := pick(rnd, collections), "\""+kind+"\""
			if rnd.Intn(3) == 0 {
				collection, label = "[\""+kind+"\"]", iterator+".value"
			}
			name := "iterator = " + iterator + "|"
			if iterator == "dynamic" {
				name = ""
			}
			more := append(slices.Clone(collections), "["+iterator+".key, "+iterator+".value]", iterator+".value")
			fmt.Fprintf(&b, "dynamic \"dynamic\" {|for_each = %s|%slabels = [%s]|content {|%s}|}|", collection, name, label, dynamic(append(slices.Clone(scope), iterator), more))
		}
	}
	return b.String()
}

// hclDynamicTwice writes the value and the diagnostics of a decode after two
// expansions of the same body. The variables are those of dynamic_blocks.tsv.
func hclDynamicTwice(w *bufio.Writer) error {
	emit := func(source string) {
		run := func() string { return attempt(func() string { return twiceText(source) }) }
		text := run()
		if text == failed || len(text) > 2500 {
			return
		}
		for range 8 {
			if run() != text {
				return
			}
		}
		_, _ = fmt.Fprintf(w, "body\t%s\t%s\n", source, text)
	}
	both := func(rnd *rand.Rand, source string) {
		emit(source)
		if form, ok := inJSON(rnd, source); ok {
			emit(form)
		}
	}
	fixed := rand.New(rand.NewSource(1))
	for _, source := range twiceCases {
		both(fixed, source)
	}
	for _, seed := range twiceSeeds {
		rnd := rand.New(rand.NewSource(seed))
		for range twiceRows {
			if source := twiceBody(rnd, nil, 1+rnd.Intn(3), ""); len(source) > 0 && len(source) < 700 {
				both(rnd, source)
			}
		}
	}
	return nil
}

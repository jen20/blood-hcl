package main

import (
	"bufio"
	"bytes"
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/hashicorp/hcl/v2/hclwrite"
)

// editSources are configurations with a layout that randomLayout does not make.
var editSources = []string{
	"", "\n", "a=1", "a=1 # x", "#x", "#x\n\n#y\na=1\n", "b {}", "b {}\n", "b { a = 1 }\n", "b { /*x*/ a = 1 /*y*/ }\n", "b {\n}\n", "b { # x\n}\n", "b {\n  # x\n}",
	"b \"x\" y { }\nb {\n}\n\nb \"x\" \"y\" {\n  c {\n  }\n\n  c {}\n}\n", "b/*x*/{\n}\n", "a=1 // x\n// y\nbc=2 // z\n\n// w\n", "a=[]\nb \"a\\nb\" \"\" {\n}\n",
	"a={}\nbc={ }\né={\n}\nin={a=1}\n", "a={a=1,b=2,}\nbc={a=1,b=2 /*x*/}\né={\n a=1\n}\n", "a={\n  a=1, # x\n  \"b\"=2 # y\n  # z\n}\n", "a={a=1\n}\nbc={\na=1}\né={a=1,\nb=2}\n",
	"a={\"a\"=1,(b)=2,a.b=3,\"${a}\"=4,\"x y\":5}\n", "a=<<E\nx\nE\nbc=[<<E\nx${y.z}\nE\n]\né={a=<<E\nx\nE\n}\n", "a=x.y[0].z[\"k\"].w\nbc=x[y.z].w+f(x.y,[x.y.z,{x=x.y}]...)\né=x . /*c*/ y\n", "a=x.0.y\nbc=x.*.y\né=x[*].y[x.y]\n",
	"a=[for x in x.y:x.y]\nbc={for k,v in x.y:k=>v.y}\né=\"${x.y}%{ for x in x.y }${x.y}%{ endfor }\"\n",
}

// An edit takes a body and its arguments. The body is a list of the places of
// the blocks around it, with dots between them.
type edit struct {
	op, body string
	args     []string
}

func (e edit) String() string {
	fields := []string{e.op, e.body}
	for _, a := range e.args {
		fields = append(fields, fmt.Sprintf("%x", a))
	}
	return strings.Join(fields, " ")
}

// bodyAt gives the body of an edit.
func bodyAt(f *hclwrite.File, path string) *hclwrite.Body {
	body := f.Body()
	for place := range strings.SplitSeq(path, ".") {
		if place != "" {
			body = blockAt(body, place).Body()
		}
	}
	return body
}

func blockAt(body *hclwrite.Body, place string) *hclwrite.Block {
	i, _ := strconv.Atoi(place)
	return body.Blocks()[i]
}

// sourceTokens gives the tokens of a source, without EOF.
func sourceTokens(source string) hclwrite.Tokens {
	native, _ := hclsyntax.LexConfig([]byte(source), "", hcl.InitialPos)
	var out hclwrite.Tokens
	end := 0
	for _, t := range native {
		if t.Type != hclsyntax.TokenEOF {
			out = append(out, &hclwrite.Token{Type: t.Type, Bytes: bytes.Clone(t.Bytes), SpacesBefore: t.Range.Start.Byte - end})
		}
		end = t.Range.End.Byte
	}
	return out
}

// applyEdit makes a change, and gives what the operation returns.
func applyEdit(f *hclwrite.File, e edit) (result string) {
	body := bodyAt(f, e.body)
	parsed := func(source string) *hclwrite.Expression {
		expr, diags := hclwrite.ParseExpression([]byte(source), "", hcl.InitialPos)
		if diags.HasErrors() {
			panic(diags)
		}
		return expr
	}
	switch e.op {
	case "set":
		body.SetAttribute(e.args[0], parsed(e.args[1]))
	case "raw":
		body.SetAttributeRaw(e.args[0], sourceTokens(e.args[1]))
	case "reference":
		traversal, _ := hclsyntax.ParseTraversalAbs([]byte(e.args[1]), "", hcl.InitialPos)
		body.SetAttributeTraversal(e.args[0], traversal)
	case "remove":
		return strconv.FormatBool(body.RemoveAttribute(e.args[0]) != nil)
	case "rename":
		return strconv.FormatBool(body.RenameAttribute(e.args[0], e.args[1]))
	case "variables":
		if a := body.GetAttribute(e.args[0]); a != nil {
			a.Expr().RenameVariablePrefix(strings.Split(e.args[1], "."), strings.Split(e.args[2], "."))
		}
	case "item":
		if a := body.GetAttribute(e.args[0]); a != nil {
			object := a.Expr().AsObjectConsExpr()
			if object == nil {
				return "false"
			}
			object.SetItem(e.args[1], parsed(e.args[2]))
			return "true"
		}
	case "type":
		blockAt(body, e.args[0]).SetType(e.args[1])
	case "labels":
		blockAt(body, e.args[0]).SetLabels(e.args[1:])
	case "append":
		body.AppendNewBlock(e.args[0], e.args[1:])
	case "delete":
		body.RemoveBlock(blockAt(body, e.args[0]))
	case "move":
		block, to := blockAt(body, e.args[0]), bodyAt(f, e.args[1])
		body.RemoveBlock(block)
		to.AppendBlock(block)
	case "find":
		found := body.FirstMatchingBlock(e.args[0], e.args[1:])
		return strconv.Itoa(slices.Index(body.Blocks(), found))
	case "newline":
		body.AppendNewline()
	case "tokens":
		body.AppendUnstructuredTokens(sourceTokens(e.args[0]))
	case "closer":
		return strconv.FormatBool(body.RemoveNewlineBeforeBlock(blockAt(body, e.args[0])))
	case "clear":
		body.Clear()
	}
	return ""
}

// randomEdit gives an edit for the current state of the file.
func randomEdit(rnd *rand.Rand, f *hclwrite.File) edit {
	path, body := "", f.Body()
	for len(body.Blocks()) > 0 && rnd.Intn(3) > 0 {
		i := rnd.Intn(len(body.Blocks()))
		path, body = path+"."+strconv.Itoa(i), body.Blocks()[i].Body()
	}
	if path == "" {
		path = "."
	}
	names := []string{"a", "bc", "é", "in", "long_name", "for"}
	variables := []string{"a", "bcd", "x.y", "x"}
	name := pick(rnd, names)
	if known := slices.Sorted(maps.Keys(body.Attributes())); len(known) > 0 && rnd.Intn(3) > 0 {
		name = pick(rnd, known)
	}
	expression := func() string {
		return pick(rnd, []string{"1", "x.y", "-1", "\"s\"", "[1,x.y ,  2]", "{a=1}", "{\na=1\n  b=x.y\n}", "f(x.y,\n1)", "[for x in y:x]", "<<E\nx\nE\n", "<<-E\n    x${x.y}\n  E\n", randomExpression(rnd, variables, 2), randomCollection(rnd, variables, 2)})
	}
	// Go loses the key true in x[true].
	valid := func() string {
		for {
			source := expression()
			expr, diags := hclwrite.ParseExpression([]byte(source), "", hcl.InitialPos)
			if !diags.HasErrors() && sameText(expr.BuildTokens(nil), sourceTokens(source)) {
				return source
			}
		}
	}
	// Go does not give a label with a dollar or percent sign.
	labels := pick(rnd, [][]string{nil, {"l"}, {"x"}, {"x", "y"}, {"é", "a\"b\n\u200b"}, {""}})
	types := []string{"a", "bc", "b", "c"}
	if n := len(body.Blocks()); n > 0 && rnd.Intn(2) == 0 {
		place := strconv.Itoa(rnd.Intn(n))
		block := blockAt(body, place)
		switch rnd.Intn(8) {
		case 0:
			return edit{"type", path, []string{place, pick(rnd, types)}}
		case 1:
			return edit{"labels", path, append([]string{place}, labels...)}
		case 2:
			return edit{"delete", path, []string{place}}
		case 3, 4:
			return edit{"closer", path, []string{place}}
		case 5:
			// The place of the target is the one before the move.
			to := pick(rnd, []string{".", path})
			return edit{"move", path, []string{place, to}}
		default:
			return edit{"find", path, append([]string{block.Type()}, block.Labels()...)}
		}
	}
	switch rnd.Intn(15) {
	case 0, 1:
		return edit{"set", path, []string{name, valid()}}
	case 2:
		source := valid()
		for strings.Contains(source, "<<") {
			source = valid()
		}
		return edit{"raw", path, []string{name, source}}
	case 3:
		return edit{"reference", path, []string{name, pick(rnd, []string{"x", "x.y", "x[0].y", "x[\"a b\"]", "x[12].in", "x.y.z[1.5]"})}}
	case 4:
		return edit{"remove", path, []string{name}}
	case 5:
		return edit{"rename", path, []string{name, pick(rnd, names)}}
	case 6, 7:
		rename := pick(rnd, [][2]string{{"x", "é"}, {"x.y", "n.m"}, {"a", "abc"}, {"x.y.z", "x.y.w"}, {"bcd", "x"}, {"x.a", "x.b"}})
		return edit{"variables", path, []string{name, rename[0], rename[1]}}
	case 8, 9, 10:
		for known, a := range body.Attributes() {
			// The smallest name, because the order of a map is random.
			isObject := a.Expr().AsObjectConsExpr() != nil
			if old := body.GetAttribute(name); isObject && (old == nil || old.Expr().AsObjectConsExpr() == nil || known < name) {
				name = known
			}
		}
		return edit{"item", path, []string{name, pick(rnd, []string{"a", "b", "c", "x y", "for", "é", "${a}", "$${a}", "a%%{"}), valid()}}
	case 11:
		return edit{"append", path, append([]string{pick(rnd, types)}, labels...)}
	case 12:
		return edit{"newline", path, nil}
	case 13:
		return edit{"tokens", path, []string{pick(rnd, []string{"# x\n", "/* x */\n", "\n\n", "// x\n\n", "# x\n\n\n"})}}
	default:
		if rnd.Intn(3) > 0 {
			return edit{"newline", path, nil}
		}
		return edit{"clear", path, nil}
	}
}

// contents describes what is in a body: the attributes with their comments,
// tokens, kinds and variables, and then the blocks.
func contents(b *strings.Builder, body *hclwrite.Body) {
	// A comment can have its newline or not.
	text := func(tokens hclwrite.Tokens) {
		for _, t := range tokens {
			b.Write(bytes.TrimSuffix(t.Bytes, []byte("\n")))
			b.WriteByte(' ')
		}
	}
	attributes := body.Attributes()
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		a := attributes[name]
		text(a.LeadComments())
		b.WriteString(name + " = ")
		text(a.Expr().BuildTokens(nil))
		if call := a.Expr().AsFunctionCallExpr(); call != nil {
			b.WriteString("call " + call.Name())
		} else if a.Expr().AsObjectConsExpr() != nil {
			b.WriteString("object")
		} else if a.Expr().AsTupleConsExpr() != nil {
			b.WriteString("tuple")
		} else if len(a.Expr().AsQuotedLiteral()) > 0 {
			b.WriteString("text")
		}
		for _, v := range a.Expr().Variables() {
			b.WriteString(" | ")
			text(v.BuildTokens(nil))
		}
		b.WriteString(" ; ")
		text(a.LineComments())
		b.WriteByte('\n')
	}
	for _, block := range body.Blocks() {
		text(block.LeadComments())
		fmt.Fprintf(b, "%s %q {\n", block.Type(), block.Labels())
		contents(b, block.Body())
		b.WriteString("}\n")
	}
}

func contentsOf(f *hclwrite.File) string {
	var b strings.Builder
	contents(&b, f.Body())
	return b.String()
}

// structure is contents without what a new parse can find in another way: the
// variables of raw tokens, and comments that move to another place.
func structure(b *strings.Builder, body *hclwrite.Body) {
	attributes := body.Attributes()
	for _, name := range slices.Sorted(maps.Keys(attributes)) {
		b.WriteString(name + " = ")
		for _, t := range attributes[name].Expr().BuildTokens(nil) {
			b.Write(t.Bytes)
			b.WriteByte(' ')
		}
		b.WriteByte('\n')
	}
	for _, block := range body.Blocks() {
		fmt.Fprintf(b, "%s %q {\n", block.Type(), block.Labels())
		structure(b, block.Body())
		b.WriteString("}\n")
	}
}

// joinsBrace says whether an edit removes the newline after an opening brace.
func joinsBrace(f *hclwrite.File, e edit) bool {
	if e.op != "closer" || e.body == "." {
		return false
	}
	body := bodyAt(f, e.body)
	block := blockAt(body, e.args[0]).BuildTokens(nil)
	return slices.Index(body.BuildTokens(nil), block[0]) == 1
}

func structureOf(f *hclwrite.File) string {
	var b strings.Builder
	structure(&b, f.Body())
	return b.String()
}

// isSound says whether a new parse of the result finds the tokens and the contents
// of the tree.
func isSound(f *hclwrite.File, result []byte) bool {
	again, diags := hclwrite.ParseConfig(result, "", hcl.InitialPos)
	if diags.HasErrors() {
		return false
	}
	// A line comment without a newline hides the tokens after it.
	if !sameText(withoutEOF(f.BuildTokens(nil)), sourceTokens(string(result))) {
		return false
	}
	return structureOf(f) == structureOf(again)
}

// hclEdits writes the results of random changes: a kind, the source, the edits
// with what they return, the source after them, and what is in the tree.
//
// The kind is "sound", "wrong" if Go writes a wrong source after one of the
// changes, and there is then no source, or "cleared" if the last change removes the contents
// of a body, and there is then no tree.
func hclEdits(seed int64, count int) func(w *bufio.Writer) error {
	return func(w *bufio.Writer) error {
		rnd := rand.New(rand.NewSource(seed))
		for row := 0; row < count; {
			source := pick(rnd, editSources)
			if rnd.Intn(3) > 0 {
				source = randomLayout(rnd, 2)
				if rnd.Intn(3) == 0 {
					source = randomSpaces(rnd, source)
				}
				if rnd.Intn(4) == 0 {
					source = strings.TrimSuffix(source, "\n")
				}
			}
			f, diags := hclwrite.ParseConfig([]byte(source), "", hcl.InitialPos)
			// Go loses the comments before the first label of a block, and a key
			// such as `a[true]`.
			if diags.HasErrors() || joinsNumbers(source) || !bytes.Equal(f.Bytes(), hclwrite.Format([]byte(source))) {
				continue
			}
			f, _ = hclwrite.ParseConfig([]byte(source), "", hcl.InitialPos)
			row++
			writeRow(w, rnd, f, source)
		}
		return nil
	}
}

func writeRow(w *bufio.Writer, rnd *rand.Rand, f *hclwrite.File, source string) {
	var edits []string
	kind, tree := "sound", ""
	var result []byte
	for range 1 + rnd.Intn(8) {
		e := randomEdit(rnd, f)
		before, joins := structureOf(f), joinsBrace(f, e)
		edits = append(edits, e.String()+" ="+applyEdit(f, e))
		result = f.Bytes()
		// RemoveNewlineBeforeBlock can lose the block and those after it.
		if joins || e.op == "closer" && before != structureOf(f) {
			kind, tree = "wrong", ""
			break
		}
		// Go keeps the removed items, and panics when it looks for them.
		if e.op == "clear" {
			if _, diags := hclwrite.ParseConfig(result, "", hcl.InitialPos); diags.HasErrors() {
				kind = "wrong"
			} else if kind == "sound" {
				kind = "cleared"
			}
			tree = ""
			break
		}
		tree = contentsOf(f)
		// A later change can hide that a result is wrong.
		if !isSound(f, result) {
			kind = "wrong"
		}
	}
	if kind == "wrong" {
		result = nil
	}
	// No row can end with a tab.
	shown := cmp.Or(fmt.Sprintf("%x", tree), "-")
	_, _ = fmt.Fprintf(w, "%s\t%x\t%s\t%x\t%s\n", kind, source, strings.Join(edits, ","), result, shown)
}

func withoutEOF(tokens hclwrite.Tokens) hclwrite.Tokens {
	return slices.DeleteFunc(tokens, func(t *hclwrite.Token) bool { return t.Type == hclsyntax.TokenEOF })
}

func sameText(a, b hclwrite.Tokens) bool {
	return slices.EqualFunc(a, b, func(a, b *hclwrite.Token) bool { return bytes.Equal(a.Bytes, b.Bytes) })
}

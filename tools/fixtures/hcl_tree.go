package main

import (
	"bufio"
	"fmt"
	"math/rand"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// treeWalker lists the nodes that a walk enters. A node with other nodes in it
// has them in brackets.
type treeWalker struct{ out strings.Builder }

func (w *treeWalker) Enter(node hclsyntax.Node) hcl.Diagnostics {
	if name := nodeName(node); name != "" {
		fmt.Fprintf(&w.out, "%s %s[", name, span(node.Range()))
	}
	return nil
}

func (w *treeWalker) Exit(node hclsyntax.Node) hcl.Diagnostics {
	if nodeName(node) != "" {
		w.out.WriteString("]")
	}
	return nil
}

// nodeName gives a name and the parts that are not nodes. It is empty for the
// lists of attributes and of blocks, for the scope of a loop and for the parent
// of the loop in a "for" directive, which are nodes only in Go.
func nodeName(node hclsyntax.Node) string {
	switch n := node.(type) {
	case hclsyntax.Attributes, hclsyntax.Blocks, hclsyntax.ChildScope, *hclsyntax.TemplateJoinExpr:
		return ""
	case *hclsyntax.Body:
		return "body"
	case *hclsyntax.Attribute:
		return "attribute " + n.Name
	case *hclsyntax.Block:
		return "block " + n.Type
	case *hclsyntax.LiteralValueExpr:
		return "literal " + programFor(n.Val)
	case *hclsyntax.ParenthesesExpr:
		return "parentheses"
	case *hclsyntax.ScopeTraversalExpr:
		return "variable " + traversalText(n.Traversal)
	case *hclsyntax.RelativeTraversalExpr:
		return "steps " + traversalText(n.Traversal)
	case *hclsyntax.IndexExpr:
		return "index " + span(n.BracketRange)
	case *hclsyntax.UnaryOpExpr:
		return "unary " + operatorName(n.Op) + " " + span(n.SymbolRange)
	case *hclsyntax.BinaryOpExpr:
		return "binary " + operatorName(n.Op)
	case *hclsyntax.ConditionalExpr:
		return "conditional"
	case *hclsyntax.TupleConsExpr:
		return "tuple"
	case *hclsyntax.ObjectConsExpr:
		return "object"
	case *hclsyntax.ObjectConsKeyExpr:
		// This is the rule of the walk in Go for a key that is only a name.
		name := ""
		if !n.ForceNonLiteral {
			name = hcl.ExprAsKeyword(n.Wrapped)
		}
		return "key " + name
	case *hclsyntax.ForExpr:
		return fmt.Sprintf("for %s %s %t", n.KeyVar, n.ValVar, n.Group)
	case *hclsyntax.SplatExpr:
		return "splat " + span(n.MarkerRange)
	case *hclsyntax.AnonSymbolExpr:
		return "item"
	case *hclsyntax.FunctionCallExpr:
		return fmt.Sprintf("call %s@%s %t", n.Name, span(n.NameRange), n.ExpandFinal)
	case *hclsyntax.TemplateExpr:
		return "template"
	case *hclsyntax.TemplateWrapExpr:
		return "interpolation"
	case *hclsyntax.ExprSyntaxError:
		return "error " + strconv.Itoa(len(n.ParseDiags))
	default:
		panic(fmt.Sprintf("no name for %T", node))
	}
}

func operatorName(op *hclsyntax.Operation) string {
	names := map[*hclsyntax.Operation]string{
		hclsyntax.OpLogicalOr: "Or", hclsyntax.OpLogicalAnd: "And", hclsyntax.OpLogicalNot: "Not", hclsyntax.OpEqual: "Equal", hclsyntax.OpNotEqual: "NotEqual",
		hclsyntax.OpGreaterThan: "Greater", hclsyntax.OpGreaterThanOrEqual: "GreaterOrEqual", hclsyntax.OpLessThan: "Less", hclsyntax.OpLessThanOrEqual: "LessOrEqual",
		hclsyntax.OpAdd: "Add", hclsyntax.OpSubtract: "Subtract", hclsyntax.OpMultiply: "Multiply", hclsyntax.OpDivide: "Divide", hclsyntax.OpModulo: "Remainder", hclsyntax.OpNegate: "Negate",
	}
	return names[op]
}

// hclTree writes sources and the nodes that a walk through their trees visits.
func hclTree(w *bufio.Writer) error {
	rnd := rand.New(rand.NewSource(16))
	names := []string{"a", "b.c", "l[0]", "l[0].a", "a.0"}
	sources := slices.Clone(blockSources)
	for range 500 {
		sources = append(sources, randomSource(rnd, 14))
	}
	for range 900 {
		sources = append(sources, "b \"l\" {\n y = "+randomExpression(rnd, names, 1+rnd.Intn(4))+"\n}\nz = "+randomExpression(rnd, names, 2)+"\n")
	}
	for range 900 {
		sources = append(sources, "a = "+randomCollection(rnd, names, 1+rnd.Intn(4))+"\n")
	}
	sources = append(sources, "a = (b).c[0].d", "a = (b)[c].d.e[f]", "a = -(b.c[d])[0]", "a = b[", "a = (1 +", "a = b.\n", "a = )", "a = t ? 1 :")
	for range 500 {
		sources = append(sources, "a = "+randomCallOrTemplate(rnd, 1+rnd.Intn(4))+"\n")
	}
	for _, source := range sources {
		file, _ := hclsyntax.ParseConfig([]byte(source), "f", hcl.InitialPos)
		body := file.Body.(*hclsyntax.Body)
		// Go keeps the attributes of a body in a random order.
		if !oneAttributeInEach(body) {
			continue
		}
		if _, ok := syntaxTree(body); !ok {
			continue
		}
		walker := &treeWalker{}
		_ = hclsyntax.Walk(body, walker)
		_, _ = fmt.Fprintf(w, "%x\t%s\n", source, walker.out.String())
	}
	return nil
}

func oneAttributeInEach(root *hclsyntax.Body) bool {
	bodies := []*hclsyntax.Body{root}
	for i := 0; i < len(bodies); i++ {
		if len(bodies[i].Attributes) > 1 {
			return false
		}
		for _, b := range bodies[i].Blocks {
			bodies = append(bodies, b.Body)
		}
	}
	return true
}

// randomCallOrTemplate gives a template or a function call with others in it.
func randomCallOrTemplate(rnd *rand.Rand, depth int) string {
	if depth == 0 {
		return pick(rnd, []string{"a", "b.c", "1", `"a"`, `""`, "f()", "ns::f(1)"})
	}
	in := func() string { return randomCallOrTemplate(rnd, depth-1) }
	switch rnd.Intn(8) {
	case 0:
		return "f(" + in() + ", " + in() + pick(rnd, []string{"", ",", "..."}) + ")"
	case 1:
		return "ns::f(" + in() + ")" + pick(rnd, []string{"", "[0]", ".a", "[*].b"})
	case 2:
		return `"${` + in() + `}"`
	case 3:
		return `"%{ for ` + pick(rnd, []string{"x", "k, x"}) + " in " + in() + " }${" + in() + `}%{ endfor }"`
	case 4:
		return `"%{ if ` + in() + " }a${" + in() + "}" + pick(rnd, []string{"", "%{ else }b"}) + `%{ endif }"`
	case 5:
		return "[" + in() + ", " + in() + "]"
	case 6:
		return "<<E\n x${" + in() + "}\nE\n"
	default:
		return `"a ${~ ` + in() + " } b${" + in() + `}"`
	}
}

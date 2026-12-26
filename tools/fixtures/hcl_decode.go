package main

import (
	"bufio"
	"fmt"
	"log"
	"maps"
	"math/rand"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// The rows of decode.tsv are
//
//	variable NAME PROGRAM
//	decode TARGET SOURCE DIAGNOSTICS VALUE
//
// SOURCE has "|" in the place of each line end. TARGET is the name of one of the
// decodeTargets. VALUE is the text that show gives for the struct, or "none" if there
// is an error. Both are "error" if Go panics. hcl/struct_decode_tests.blood has the same structs.

type goCheck struct {
	Kind string `hcl:"kind,label"`
	Path string `hcl:"path,optional"`
}

type goService struct {
	Name   string    `hcl:"name,label"`
	Port   uint16    `hcl:"port"`
	Host   string    `hcl:"host,optional"`
	Note   *string   `hcl:"note"`
	Tags   []string  `hcl:"tags,optional"`
	Checks []goCheck `hcl:"check,block"`
	Backup *goCheck  `hcl:"backup,block"`
}

type goServices struct {
	All    []goService      `hcl:"service,block"`
	Others map[string]int64 `hcl:",remain"`
}

type goTree struct {
	Value int64    `hcl:"value,optional"`
	Child []goTree `hcl:"child,block"`
	Next  *goTree  `hcl:"next,block"`
}

type goItem struct {
	Name       string    `hcl:"name,label"`
	Key        string    `hcl:"key,label"`
	Value      *string   `hcl:"value"`
	Whole      hcl.Range `hcl:",def_range"`
	Type       hcl.Range `hcl:",type_range"`
	NameRange  hcl.Range `hcl:"name,label_range"`
	KeyRange   hcl.Range `hcl:"key,label_range"`
	Attribute  hcl.Range `hcl:"value,attr_range"`
	ValueName  hcl.Range `hcl:"value,attr_name_range"`
	ValueRange hcl.Range `hcl:"value,attr_value_range"`
}

type goPlaces struct {
	Item []goItem `hcl:"item,block"`
}

type goLimit struct {
	N cty.Value `hcl:"n"`
}

type goRaw struct {
	Expression hcl.Expression `hcl:"expression"`
	Attribute  *hcl.Attribute `hcl:"attribute"`
	Maybe      *hcl.Attribute `hcl:"maybe,optional"`
	Limit      goLimit        `hcl:"limit,block"`
	Rest       hcl.Attributes `hcl:",remain"`
}

type goShared struct {
	A int64   `hcl:"a"`
	B *string `hcl:"b"`
}

type goGroup struct {
	Name string                    `hcl:"name,label"`
	All  map[string]hcl.Expression `hcl:",body"`
	Kept hcl.Body                  `hcl:",remain"`
	C    bool                      `hcl:"c,optional"`
}

type goBodies struct {
	Group  []goGroup         `hcl:"group,block"`
	D      map[string]string `hcl:"d,optional"`
	Shared goShared          `hcl:",remain"`
}

// goWithoutDefaults has a list and a map that a body must give.
type goWithoutDefaults struct {
	Names []string         `hcl:"names"`
	Ages  map[string]int64 `hcl:"ages"`
}

func placeText(r hcl.Range) string {
	if r.Filename == "" {
		return "none"
	}
	return span(r)
}

func textOf[T any](x *T) string {
	if x == nil {
		return "none"
	}
	return fmt.Sprint(*x)
}

func (c goCheck) show() string { return c.Kind + "(" + c.Path + ")" }

// showAll joins the texts of a list.
func showAll[T interface{ show() string }](list []T) string {
	texts := []string{}
	for _, x := range list {
		texts = append(texts, x.show())
	}
	return "[" + strings.Join(texts, " ") + "]"
}

func (s goService) show() string {
	backup := "none"
	if s.Backup != nil {
		backup = s.Backup.show()
	}
	return fmt.Sprintf("%s{%d %s %s [%s] %s %s}", s.Name, s.Port, s.Host, textOf(s.Note), strings.Join(s.Tags, " "), showAll(s.Checks), backup)
}

func showMap[T any](m map[string]T, text func(T) string) string {
	texts := []string{}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		texts = append(texts, name+"="+text(m[name]))
	}
	return "{" + strings.Join(texts, " ") + "}"
}

func (s goServices) show() string {
	return showAll(s.All) + showMap(s.Others, func(n int64) string { return strconv.FormatInt(n, 10) })
}

func (t goTree) show() string {
	next := "none"
	if t.Next != nil {
		next = t.Next.show()
	}
	return fmt.Sprintf("%d%s(%s)", t.Value, showAll(t.Child), next)
}

func (i goItem) show() string {
	places := []string{}
	for _, r := range []hcl.Range{i.Whole, i.Type, i.NameRange, i.KeyRange, i.Attribute, i.ValueName, i.ValueRange} {
		places = append(places, placeText(r))
	}
	return fmt.Sprintf("%s,%s=%s@%s", i.Name, i.Key, textOf(i.Value), strings.Join(places, ","))
}

func (p goPlaces) show() string { return showAll(p.Item) }

func showExpression(e hcl.Expression) string { return placeText(e.Range()) }

func showAttribute(a *hcl.Attribute) string {
	if a == nil {
		return "none"
	}
	return a.Name + "@" + placeText(a.Range) + "@" + showExpression(a.Expr)
}

func (r goRaw) show() string {
	return strings.Join([]string{showExpression(r.Expression), showAttribute(r.Attribute), showAttribute(r.Maybe), plainProgram(r.Limit.N), showMap(r.Rest, showAttribute)}, " ")
}

func (g goGroup) show() string {
	rest, _ := g.Kept.JustAttributes()
	return fmt.Sprintf("%s%s%s%t", g.Name, showMap(g.All, showExpression), showMap(rest, showAttribute), g.C)
}

func (b goBodies) show() string {
	return fmt.Sprintf("%s%s%d,%s", showAll(b.Group), showMap(b.D, func(s string) string { return s }), b.Shared.A, textOf(b.Shared.B))
}

func (w goWithoutDefaults) show() string {
	return "[" + strings.Join(w.Names, " ") + "]" + showMap(w.Ages, func(n int64) string { return strconv.FormatInt(n, 10) })
}

// decodeTargets give a struct with its defaults, and its text after a decode.
var decodeTargets = map[string]func() (target any, show func() string){
	"services": func() (any, func() string) { var x goServices; return &x, func() string { return x.show() } },
	"tree":     func() (any, func() string) { var x goTree; return &x, func() string { return x.show() } },
	"places":   func() (any, func() string) { var x goPlaces; return &x, func() string { return x.show() } },
	"raw":      func() (any, func() string) { var x goRaw; return &x, func() string { return x.show() } },
	"bodies":   func() (any, func() string) { var x goBodies; return &x, func() string { return x.show() } },
	"without_defaults": func() (any, func() string) {
		var x goWithoutDefaults
		return &x, func() string { return x.show() }
	},
	"service": func() (any, func() string) {
		x := goService{Host: "localhost"}
		return &x, func() string { return x.show() }
	},
}

func decodeText(name, source string) (problems, value string) {
	defer func() {
		// Go panics for a value with marks.
		if recover() != nil {
			problems, value = failed, failed
		}
	}()
	file, diags := hclsyntax.ParseConfig([]byte(source), "f", hcl.InitialPos)
	if diags.HasErrors() {
		log.Fatalf("not valid: %s", source)
	}
	target, show := decodeTargets[name]()
	diags = gohcl.DecodeBody(file.Body, specContext(), target)
	if diags.HasErrors() {
		return sortedDiagnostics(diags), "none"
	}
	return sortedDiagnostics(diags), show()
}

var decodeValues = []string{
	"1", "2", "80", "-3", "1.5", "70000", "\"t\"", "\"5\"", "true", "null", "n", "s", "yes", "nul", "nuls", "u", "un", "l", "o", "secret", "ms", "missing",
	"[1, s]", "[]", "{ a = 1 }", "{ a = s, b = 2 }", "1 + s", "o.a", "[null]",
}

// randomBody writes a body that often fits the struct type.
func randomBody(rnd *rand.Rand, ty reflect.Type, depth int, b *strings.Builder) {
	for ty.Kind() != reflect.Struct {
		ty = ty.Elem()
	}
	attribute := func(name string) {
		value := pick(rnd, decodeValues)
		// gocty cuts the fraction off a number for an unsigned integer.
		if name == "port" && value == "1.5" {
			value = "[]"
		}
		_, _ = fmt.Fprintf(b, "%s = %s|", name, value)
	}
	for _, field := range reflect.VisibleFields(ty) {
		name, kind, _ := strings.Cut(field.Tag.Get("hcl"), ",")
		switch kind {
		case "", "optional":
			if rnd.Intn(5) == 0 {
				continue
			}
			// Values that fit are too rare if all of them are random.
			switch field.Type.Kind() {
			case reflect.Uint16, reflect.Int64:
				if rnd.Intn(3) != 0 {
					_, _ = fmt.Fprintf(b, "%s = %d|", name, rnd.Intn(100))
					continue
				}
			case reflect.Slice:
				if rnd.Intn(3) != 0 {
					_, _ = fmt.Fprintf(b, "%s = [\"x\", s, 3]|", name)
					continue
				}
			case reflect.Map:
				if rnd.Intn(3) != 0 {
					_, _ = fmt.Fprintf(b, "%s = { x = 1, y = s }|", name)
					continue
				}
			case reflect.Bool:
				if rnd.Intn(3) != 0 {
					_, _ = fmt.Fprintf(b, "%s = true|", name)
					continue
				}
			}
			attribute(name)
		case "remain":
			if field.Type.Kind() == reflect.Struct {
				randomBody(rnd, field.Type, depth, b)
			} else if rnd.Intn(3) == 0 {
				attribute(pick(rnd, []string{"p", "q", "r"}))
			}
		case "block":
			if depth == 0 {
				continue
			}
			inner := field.Type
			for inner.Kind() != reflect.Struct {
				inner = inner.Elem()
			}
			count := pick(rnd, []int{0, 1, 1, 2})
			if field.Type.Kind() != reflect.Slice {
				count = pick(rnd, []int{0, 1, 1, 1, 1, 2})
			}
			for range count {
				b.WriteString(name)
				for _, label := range reflect.VisibleFields(inner) {
					if strings.HasSuffix(label.Tag.Get("hcl"), ",label") && rnd.Intn(20) != 0 {
						b.WriteString(pick(rnd, []string{" \"p\"", " \"q r\"", " k"}))
					}
				}
				b.WriteString(" {|")
				randomBody(rnd, inner, depth-1, b)
				b.WriteString("}|")
			}
		}
	}
	if rnd.Intn(25) == 0 {
		b.WriteString(pick(rnd, []string{"e = 1|", "f {}|", "check = 1|", "child = 2|", "port {}|"}))
	}
}

// hclDecode writes decodes to Go structs.
func hclDecode(w *bufio.Writer) error {
	for _, name := range slices.Sorted(maps.Keys(specVariables)) {
		_, _ = fmt.Fprintf(w, "variable\t%s\t%s\n", name, specVariables[name])
	}
	rnd := rand.New(rand.NewSource(17))
	for _, name := range slices.Sorted(maps.Keys(decodeTargets)) {
		seen := map[string]bool{}
		for range 500 {
			target, _ := decodeTargets[name]()
			var b strings.Builder
			randomBody(rnd, reflect.TypeOf(target), 1+rnd.Intn(3), &b)
			source := b.String()
			if seen[source] || len(source) > 500 {
				continue
			}
			seen[source] = true
			problems, value := decodeText(name, strings.ReplaceAll(source, "|", "\n"))
			_, _ = fmt.Fprintf(w, "decode\t%s\t%s\t%s\t%s\n", name, source, problems, value)
		}
	}
	return nil
}

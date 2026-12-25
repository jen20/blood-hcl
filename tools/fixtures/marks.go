package main

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/ctymarks"
)

// The rows of marks.tsv hold the programs that containers.go describes. The
// word "mark/a" adds the mark "a" to the value on top of the stack.
//
// A path is a list of steps with ";" between them: ".a" is an attribute, and
// any other step is the program of a key. Marks with their paths are written
// PATH=a,b with "|" between them, or "none". The empty path is the value itself.

func markWords(marks cty.ValueMarks) string {
	var b strings.Builder
	for _, m := range sortedMarks(marks) {
		b.WriteString(" mark/" + m)
	}
	return b.String()
}

func sortedMarks(marks cty.ValueMarks) []string {
	all := make([]string, 0, len(marks))
	for m := range marks {
		all = append(all, m.(string))
	}
	slices.Sort(all)
	return all
}

func pathText(p cty.Path) string {
	steps := make([]string, 0, len(p))
	for _, step := range p {
		switch step := step.(type) {
		case cty.GetAttrStep:
			steps = append(steps, "."+step.Name)
		case cty.IndexStep:
			steps = append(steps, programFor(step.Key))
		}
	}
	return strings.Join(steps, ";")
}

func pathMarksText(all []cty.PathValueMarks) string {
	parts := make([]string, 0, len(all))
	for _, pm := range all {
		parts = append(parts, pathText(pm.Path)+"="+strings.Join(sortedMarks(pm.Marks), ","))
	}
	return cmp.Or(strings.Join(parts, "|"), "none")
}

func pathMarksOf(text string) []cty.PathValueMarks {
	var all []cty.PathValueMarks
	for part := range strings.SplitSeq(text, "|") {
		steps, marks, _ := strings.Cut(part, "=")
		var p cty.Path
		if steps != "" {
			for step := range strings.SplitSeq(steps, ";") {
				if name, ok := strings.CutPrefix(step, "."); ok {
					p = p.GetAttr(name)
				} else {
					p = p.Index(valueOf(step))
				}
			}
		}
		set := cty.NewValueMarks()
		for _, m := range names(marks) {
			set = cty.NewValueMarks(set, m)
		}
		all = append(all, cty.PathValueMarks{Path: p, Marks: set})
	}
	return all
}

// rewrite changes the marks of a value as a list of rules such as "a-drop"
// says. The actions are drop, keep and expand, and any other action is the new
// mark. The rule "top" keeps all marks of the value itself.
func rewrite(v cty.Value, rules string) string {
	got, err := v.WrangleMarksDeep(func(mark any, path cty.Path) (ctymarks.WrangleAction, error) {
		for rule := range strings.SplitSeq(rules, ",") {
			if rule == "top" {
				if len(path) == 0 {
					return ctymarks.WrangleKeep, nil
				}
				continue
			}
			name, action, _ := strings.Cut(rule, "-")
			if name != mark {
				continue
			}
			switch action {
			case "drop":
				return ctymarks.WrangleDrop, nil
			case "keep":
				return ctymarks.WrangleKeep, nil
			case "expand":
				return ctymarks.WrangleExpand, nil
			default:
				return ctymarks.WrangleReplace(action), nil
			}
		}
		return nil, nil
	})
	if err != nil {
		panic(err)
	}
	return programFor(got)
}

// withMarks adds marks at random places of a program. A place is after each
// word that makes a value.
func withMarks(rnd *rand.Rand, program string) string {
	var out []string
	for word := range strings.FieldsSeq(program) {
		out = append(out, word)
		isType := slices.Contains([]string{"string", "number", "bool", "dynamic", "list", "map", "set"}, word) ||
			strings.HasPrefix(word, "tuple/") || strings.HasPrefix(word, "object/")
		for !isType && rnd.Intn(4) == 0 {
			out = append(out, "mark/"+[]string{"a", "b", "c"}[rnd.Intn(3)])
		}
	}
	return strings.Join(out, " ")
}

func valueMarks(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }

	rules := []string{
		"a-drop", "b-expand", "a-c", "a-drop,b-drop,c-drop", "a-expand,b-z,c-keep", "top,a-drop,b-drop,c-expand", "a-b", "a-a", "z-drop",
	}
	single := func(p string) {
		v := valueOf(p)
		line("value", p, programFor(v))
		unmarked, all := v.UnmarkDeep()
		_, paths := v.UnmarkDeepWithPaths()
		shallow, own := v.Unmark()
		line("unmark", p, programFor(shallow), strings.Join(sortedMarks(own), ","), programFor(unmarked), strings.Join(sortedMarks(all), ","), pathMarksText(paths))
		line("restore", p, strconv.FormatBool(unmarked.MarkWithPaths(paths).RawEquals(v)))
		for _, m := range []string{"a", "b"} {
			line("has", p, m, strconv.FormatBool(v.HasMark(m)), strconv.FormatBool(v.HasMarkDeep(m)))
		}
		line("marked", p, strconv.FormatBool(v.IsMarked()), strconv.FormatBool(v.ContainsMarked()))
		for _, r := range rules {
			line("rewrite", p, r, rewrite(v, r))
		}
	}
	equal := func(a, b string) {
		va, vb := valueOf(a), valueOf(b)
		// As in containers.tsv, the row lists each result that Go gives.
		seen := map[string]bool{}
		for range 1000 {
			seen[programFor(va.Equals(vb))] = true
		}
		line("equal", a, b, strings.Join(slices.Sorted(maps.Keys(seen)), "|"), strconv.FormatBool(va.RawEquals(vb)))
	}

	values := []string{
		"s:a", "s:a mark/a", "s:a mark/b", "s:a mark/b mark/a", "s:a mark/a mark/b", "s:a mark/a mark/a", "n:1 mark/a", "true mark/a",
		"string null", "string null mark/a", "string null mark/b", "string unknown mark/a", "dynamic unknown mark/a", "dynamic null mark/a", "bool notnull mark/a",
		"string emptylist mark/a", "s:a [1]", "s:a mark/a [1]", "s:a [1] mark/a", "s:a mark/b [1] mark/a", "s:a mark/a s:b mark/b [2]", "s:a s:b mark/b [2]",
		"string unknown mark/b [1] mark/a", "dynamic unknown mark/a s:a [2]", "string list null mark/a", "string list unknown mark/a", "string emptymap mark/b",
		"s:a {k}", "s:a mark/a {k}", "s:a {k} mark/a", "s:a mark/b {k} mark/a", "s:a mark/a s:b mark/b {k,a}", "string map unknown mark/a", "string map null mark/a",
		"(0) mark/a", "s:a mark/a n:1 mark/b (2) mark/c", "string number tuple/2 unknown mark/a", "string number tuple/2 null mark/a",
		"<> mark/a", "s:a mark/a n:1 <a,k>", "s:a mark/a n:1 mark/b <a,k> mark/c", "string object/a unknown mark/a", "string object/a null mark/a",
		"s:a mark/a [1] mark/b [1] mark/c", "s:a mark/a <k> mark/b {a} mark/a (1) mark/b", "s:a mark/a <e\u0301>",
	}
	keys := []string{
		"n:0", "n:0 mark/b", "n:1", "n:1 mark/c", "n:9 mark/b", "s:k", "s:k mark/b", "s:z mark/c", "number unknown mark/b", "string unknown mark/c", "dynamic unknown mark/b", "true mark/a",
		"number null mark/b",
	}
	for _, p := range values {
		v := valueOf(p)
		single(p)
		for _, q := range values {
			equal(p, q)
		}
		for _, k := range keys {
			key := valueOf(k)
			line("index", p, k, attempt(func() string { return programFor(v.Index(key)) }), attempt(func() string { return programFor(v.HasIndex(key)) }))
		}
		for _, name := range []string{"a", "k", "e\u0301"} {
			line("attribute", p, name, attempt(func() string { return programFor(v.GetAttr(name)) }))
		}
		line("length", p, attempt(func() string { return programFor(v.Length()) }), attempt(func() string { return strconv.Itoa(v.LengthInt()) }))
		line("elements", p, attempt(func() string {
			var all []string
			for key, e := range v.Elements() {
				all = append(all, programFor(key), programFor(e))
			}
			return cmp.Or(strings.Join(all, " "), "none")
		}))
	}

	// Different element types stay an error, and marks do not change a type.
	for _, p := range []string{"s:a mark/a n:1 mark/a [2]", "s:a mark/a n:1 {a,b}", "dynamic null mark/a s:a [2]"} {
		line("value", p, attempt(func() string { return programFor(valueOf(p)) }))
	}

	deep := "s:a s:b [2] s:c [1] <x,y> n:1 {k} <m> mark/q (2)"
	for _, row := range [][2]string{
		{"s:a", "=a"},
		{"s:a mark/b", "=a"},
		{"s:a", "n:0=a|.x=b|s:k=c"},
		{"s:a", "="},
		{"s:a s:b [2]", "n:1=a|n:0=b"},
		{"s:a s:b [2]", "n:2=a|n:-1=a|n:0.5=b"},
		{"s:a s:b [2]", "n:1=a|n:1=b"},
		{"s:a s:b [2]", "=a|=b|n:0=c"},
		{"s:a s:b [2]", "n:1.0=a"},
		{"s:a s:b [2]", "n:0 mark/a=a"},
		{"s:a s:b [2]", "number unknown=a"},
		{"s:a s:b [2]", "number null=a"},
		{"s:a s:b [2]", ".a=a|s:a=b"},
		{"s:a {k}", "s:k=a"},
		{"s:a {k}", ".k=a|n:0=b"},
		{"s:a {k}", "s:z=a|s:k=b"},
		{"s:a <k>", ".k=a|s:k=b"},
		{"s:a <k>", ".z=a|s:k=b"},
		{"s:a mark/x [1] mark/y", "n:0=a|=b"},
		{"string list null", "n:0=a|=b"},
		{"string number tuple/2 unknown", "n:0=a|=b"},
		{"string object/k unknown", ".k=a"},
		{"string null [1]", "n:0=a"},
		{"string null [1]", "n:0;n:0=a"},
		{deep, "n:0;.x;n:1=a,b|n:0;.x=c|n:1;.m;s:k=d|n:1=e|n:0;.y;n:0=f"},
		{deep, "n:1;.m;s:z=a|n:1;.z=b|n:7;.m=c|=d"},
	} {
		line("mark", row[0], row[1], programFor(valueOf(row[0]).MarkWithPaths(pathMarksOf(row[1]))))
	}

	rnd := rand.New(rand.NewSource(2))
	for range 300 {
		t := typeOf(randomType(rnd, 4))
		p := randomValue(rnd, t)
		a, b := withMarks(rnd, p), withMarks(rnd, p)
		single(a)
		equal(a, a)
		equal(a, b)
		equal(a, p)
		equal(a, withMarks(rnd, changed(rnd, p)))
		_, paths := valueOf(a).UnmarkDeepWithPaths()
		if len(paths) > 0 {
			line("mark", b, pathMarksText(paths), programFor(valueOf(b).MarkWithPaths(paths)))
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

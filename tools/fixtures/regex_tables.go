package main

import (
	"bufio"
	"fmt"
	"maps"
	"os"
	"regexp/syntax"
	"slices"
	"strings"
	"unicode"
)

// regexTables writes the Unicode classes that a regular expression can name, and
// the characters that are equal if the case does not count.
//
// The names have the form in which the Go parser compares them: no spaces, hyphens
// or underscores, and only the first letter in upper case. The ranges come from
// the parser itself.
func regexTables(path string) error {
	all := map[string]bool{}
	for name := range unicode.Categories {
		all[name] = true
	}
	for name := range unicode.CategoryAliases {
		all[name] = true
	}
	for name := range unicode.Scripts {
		all[name] = true
	}
	for _, name := range []string{"Any", "ASCII", "Assigned"} {
		all[name] = true
	}
	joined := strings.NewReplacer("_", "", "-", "", " ", "")
	places := map[string]int{}
	for name := range all {
		name = joined.Replace(name)
		places[strings.ToUpper(name[:1])+strings.ToLower(name[1:])] = 0
	}

	var ranges []rune
	starts := map[string]int{}
	var (
		classes  []int
		unfolded []string
	)
	names := slices.Sorted(maps.Keys(places))
	for _, name := range names {
		class, err := classOf(`\p{` + name + `}`)
		if err != nil {
			return err
		}
		complete, err := addsFolds(name, class)
		if err != nil {
			return err
		}
		if !complete {
			unfolded = append(unfolded, name)
		}
		key := string(class)
		if _, ok := starts[key]; !ok {
			starts[key] = len(classes)
			classes = append(classes, len(ranges))
			ranges = append(ranges, class...)
		}
		places[name] = starts[key]
	}
	classes = append(classes, len(ranges))

	var folds []rune
	for r := range unicode.MaxRune + 1 {
		if next := unicode.SimpleFold(r); next != r {
			folds = append(folds, r, next)
		}
	}

	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	_, _ = fmt.Fprintf(w, `/// The classes of characters of Unicode %s for regular expressions. Do not edit
/// this file: tools/fixtures writes it from the Go packages unicode and
/// regexp/syntax.
namespace cty.stdlib

/// The names of the classes in the order of their bytes.
priv const CLASS_NAMES: [str; %d] = [
`, unicode.Version, len(names))
	for _, name := range names {
		_, _ = fmt.Fprintf(w, "    %q,\n", name)
	}
	_, _ = w.WriteString("]\n\n")
	_, _ = fmt.Fprintf(w, "/// The names of the classes that are the same if the case does not count.\npriv const UNFOLDED_NAMES: [str; %d] = [\"%s\"]\n\n", len(unfolded), strings.Join(unfolded, `", "`))
	writeTable(w, "The place in CLASS_STARTS for each name.", "CLASS_PLACES", "u16", len(names), func(i int) uint64 { return uint64(places[names[i]]) })
	_, _ = w.WriteString("\n")
	writeTable(w, "The place of the first range of each class in CLASS_RANGES, and then the end.", "CLASS_STARTS", "u16", len(classes), func(i int) uint64 { return uint64(classes[i]) })
	_, _ = w.WriteString("\n")
	writeTable(w, "The first and the last character of each range, in order.", "CLASS_RANGES", "u32", len(ranges), func(i int) uint64 { return uint64(ranges[i]) })
	_, _ = w.WriteString("\n")
	writeTable(w, "Each character that is equal to others if the case does not count, and the next\n/// one of them. The last one leads back to the first.", "FOLDS", "u32", len(folds), func(i int) uint64 { return uint64(folds[i]) })
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

// classOf gives the ranges of a pattern that is one class.
func classOf(pattern string) ([]rune, error) {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, err
	}
	switch re.Op {
	case syntax.OpCharClass:
		return re.Rune, nil
	case syntax.OpLiteral:
		return []rune{re.Rune[0], re.Rune[0]}, nil
	case syntax.OpAnyChar:
		return []rune{0, unicode.MaxRune}, nil
	}
	return nil, fmt.Errorf("%s is not a class", pattern)
}

// addsFolds says if a class without case is the class and all characters that
// SimpleFold gives for it. Go has a table for this, and the table has no entry for
// LC. For such a class, the result is false, and the class is the same with and
// without case. Any other difference is an error.
func addsFolds(name string, class []rune) (bool, error) {
	folded, err := classOf(`(?i)\p{` + name + `}`)
	if err != nil {
		return false, err
	}
	want := map[rune]bool{}
	for i := 0; i < len(class); i += 2 {
		for r := class[i]; r <= class[i+1]; r++ {
			want[r] = true
			for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
				want[f] = true
			}
		}
	}
	n := 0
	for i := 0; i < len(folded); i += 2 {
		for r := folded[i]; r <= folded[i+1]; r++ {
			if !want[r] {
				return false, fmt.Errorf("the class %s has more characters without case", name)
			}
			n++
		}
	}
	if n == len(want) {
		return true, nil
	}
	if !slices.Equal(folded, class) {
		return false, fmt.Errorf("the class %s has only some of its characters without case", name)
	}
	return false, nil
}

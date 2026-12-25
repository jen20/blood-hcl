package main

import (
	"bufio"
	"fmt"
	"os"
	"unicode"
)

// caseRun is a run of characters that a case mapping moves by the same distance.
// The characters are step apart.
type caseRun struct{ first, last, step, distance rune }

// caseRuns gives the runs for the characters that changes accepts. No character
// of a run is between the characters of another one.
func caseRuns(changes func(rune) bool, mapped func(rune) rune) []caseRun {
	var runs []caseRun
	for r := range rune(unicode.MaxRune + 1) {
		if !changes(r) {
			continue
		}
		distance := mapped(r) - r
		if n := len(runs); n > 0 {
			run := &runs[n-1]
			gap := r - run.last
			if run.distance == distance && gap <= 2 && (run.first == run.last || gap == run.step) {
				run.last, run.step = r, gap
				continue
			}
		}
		runs = append(runs, caseRun{r, r, 1, distance})
	}
	return runs
}

// caseTables writes the simple case mappings of the unicode package, which the
// strings package uses.
func caseTables(path string) error {
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	// The writer keeps the first error, and Flush returns it.
	_, _ = fmt.Fprintf(w, `/// Tables of the case of characters, for Unicode %s.
///
/// tools/fixtures writes this file. Do not edit it.
namespace cty.stdlib
`, unicode.Version)
	table := func(doc, name string, runs []caseRun) {
		_, _ = fmt.Fprintf(w, "\n/// %s\npriv const %s: [CaseRun; %d] = [\n", doc, name, len(runs))
		for _, r := range runs {
			_, _ = fmt.Fprintf(w, "    CaseRun { first: %d, last: %d, step: %d, distance: %d },\n", r.first, r.last, r.step, r.distance)
		}
		_, _ = w.WriteString("]\n")
	}
	table("The characters with a different upper-case character.", "UPPER_RUNS",
		caseRuns(func(r rune) bool { return unicode.ToUpper(r) != r }, unicode.ToUpper))
	table("The characters with a different lower-case character.", "LOWER_RUNS",
		caseRuns(func(r rune) bool { return unicode.ToLower(r) != r }, unicode.ToLower))
	table("The characters whose title-case character is not the upper-case one.", "TITLE_RUNS",
		caseRuns(func(r rune) bool { return unicode.ToTitle(r) != unicode.ToUpper(r) }, unicode.ToTitle))
	if err := w.Flush(); err != nil {
		return err
	}
	return out.Close()
}

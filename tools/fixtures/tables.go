package main

import (
	"bufio"
	"fmt"
	"strconv"
	"unicode/utf8"
)

// writeTable writes a constant array of Blood. The caller checks the errors
// of the writer.
func writeTable(w *bufio.Writer, doc, name, kind string, n int, at func(int) uint64) {
	_, _ = fmt.Fprintf(w, "/// %s\npriv const %s: [%s; %d] = [", doc, name, kind, n)
	for i := range n {
		if i%16 == 0 {
			_, _ = w.WriteString("\n   ")
		}
		_, _ = w.WriteString(" " + strconv.FormatUint(at(i), 10) + ",")
	}
	_, _ = w.WriteString("\n]\n")
}

// writeRuneTables writes a value for each character as two tables. NAME_BLOCKS
// has the number of a block for each 128 characters, and NAME_VALUES has the
// blocks. The characters after the last block have the value 0.
func writeRuneTables(w *bufio.Writer, doc, name string, value func(rune) byte) {
	var (
		values  []byte
		blocks  []int
		blockOf = map[string]int{}
	)
	last := 0
	for first := rune(0); first <= utf8.MaxRune; first += blockSize {
		block := make([]byte, blockSize)
		for i := range block {
			block[i] = value(first + rune(i))
			if block[i] != 0 {
				last = len(blocks) + 1
			}
		}
		b, ok := blockOf[string(block)]
		if !ok {
			b = len(blockOf)
			blockOf[string(block)] = b
			values = append(values, block...)
		}
		blocks = append(blocks, b)
	}
	blocks = blocks[:last]
	writeTable(w, fmt.Sprintf("The block of 128 characters in %s_VALUES for each code point divided by 128.", name),
		name+"_BLOCKS", "u16", len(blocks), func(i int) uint64 { return uint64(blocks[i]) })
	writeTable(w, doc, name+"_VALUES", "u8", len(values), func(i int) uint64 { return uint64(values[i]) })
}

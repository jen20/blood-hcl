package main

import (
	"bufio"
	"cmp"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/gohcl"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/hashicorp/hcl/v2/hclsimple"
	"github.com/zclconf/go-cty/cty"
)

// The rows of files.tsv are
//
//	file NAME HEX          a file with these bytes, or "empty"
//	closed NAME HEX        a file that nobody can read
//	folder NAME
//	link NAME TARGET       a symbolic link
//	read NAME DIAGNOSTICS VALUE        hclsimple.DecodeFile
//	source NAME HEX DIAGNOSTICS VALUE  hclsimple.Decode
//	merge NAMES DIAGNOSTICS VALUE      hclparse for each file, then gohcl for all
//
// Each name is a path in a folder that has only these files. A diagnostic about a
// whole file has its text. All others have only their file and range. VALUE is the
// text of the struct, or "none" if there is an error.

type fileItem struct {
	Name string `hcl:"name,label"`
	N    *int64 `hcl:"n"`
}

type fileConfig struct {
	Foo   string     `hcl:"foo"`
	Baz   *string    `hcl:"baz"`
	Items []fileItem `hcl:"item,block"`
}

func (c fileConfig) show() string {
	words := []string{strconv.Quote(c.Foo)}
	if c.Baz != nil {
		words = append(words, "baz="+strconv.Quote(*c.Baz))
	}
	for _, item := range c.Items {
		n := "none"
		if item.N != nil {
			n = strconv.FormatInt(*item.N, 10)
		}
		words = append(words, strconv.Quote(item.Name)+"="+n)
	}
	return strings.Join(words, " ")
}

func fileDiagnostics(diags hcl.Diagnostics) string {
	list := []string{}
	for _, d := range diags {
		switch {
		// Go gives a range at line 0 if a JSON file has no contents.
		case d.Subject != nil && d.Subject.Start.Line > 0:
			list = append(list, d.Subject.Filename+" "+span(*d.Subject))
		case slices.Contains([]string{"Unsupported file format", "Configuration file not found", "Failed to read configuration"}, d.Summary):
			list = append(list, d.Summary+": "+d.Detail)
		default:
			list = append(list, "no place")
		}
	}
	slices.Sort(list)
	return "[" + strings.Join(list, "; ") + "]"
}

func fileContext() *hcl.EvalContext {
	return &hcl.EvalContext{Variables: map[string]cty.Value{"v": cty.StringVal("from context")}}
}

// fileResult gives the last two cells of a row.
func fileResult(err error, config fileConfig) string {
	if err == nil {
		return "[]\t" + config.show()
	}
	var diags hcl.Diagnostics
	if !errors.As(err, &diags) {
		return err.Error()
	}
	return fileDiagnostics(diags) + "\tnone"
}

const byteOrderMark = "\ufeff"

// nativeContents and jsonContents have the parts of random files.
var (
	nativeContents = []string{
		"foo = \"bar\"\n", "foo = \"bar\"", "foo = v\r\n", "baz = \"${v}!\"\n", "baz = null\n", "baz = 5\n", "item \"a\" {\n  n = 1\n}\n", "item b {}\n", "item {}\n",
		"# \xff\n", "baz = \"\xff\xc3\"\n", "foo = \"é\"\n", "other = 1\n", "other {}\n", "foo = \n", "foo = missing\n", "item \"a\" {\n", "}\n", byteOrderMark, "\x00", "\n", "// c", "{}",
	}
	jsonContents = []string{
		"\"foo\": \"bar\"", "\"foo\": \"${v}\"", "\"baz\": \"b\"", "\"baz\": null", "\"baz\": 5", "\"item\": {\"a\": {\"n\": 1}}", "\"item\": [{\"a\": {}}, {\"b\": {\"n\": 2}}]", "\"item\": 1",
		"\"//\": \"\xff\"", "\"baz\": \"\xff\xc3\"", "\"foo\": \"é\"", "\"other\": 1", "\"foo\": ", "\"foo\"", "\"foo\": [}", "\"foo\": \"${missing}\"", "\r\n", byteOrderMark, "\x00",
	}
	wholeContents = []string{
		"", " ", "\n", byteOrderMark, byteOrderMark + "foo = \"a\"\n", byteOrderMark + "{\"foo\": \"a\"}", "\xff\xfef\x00o\x00o\x00", "\xff", "[]", "[{\"foo\": \"a\"}, {\"baz\": \"b\"}]", "null", "\"foo\"", "{", "}", "{}", "{\"foo\": \"a\"} x",
		"foo = \"bar\"\nbaz = \"boop\"\n", "{\"foo\": \"bar\", \"baz\": \"boop\"}", "foo = <<E\n\xff\nE\n",
	}
	fileNames = []string{
		"x.hcl", "x.HCL", "x.hCl", "x.json", "x.JSON", "x.Json", "x.tf.json", "x.hcl.json", "x.json.hcl", ".hcl", ".json", "x", "", ".", "..", "x.", "x..hcl", "x.hcl.", "a.hcl/x", "a.b/x.json", "x.hcl/", "/x.hcl", "x.yaml", "x.tf", "x.hcl2", "x.hcl ", " .hcl",
		"x.Ä", "x.İ", "x.ΑΣ", "x.ſ", "x.\"q", "x.a\\b", "x.\u200b", "x.é\u0301", "a\\b.hcl", "é.hcl", "x.jſon",
	}
)

func randomFile(rnd *rand.Rand, json bool) string {
	if rnd.Intn(12) == 0 {
		return pick(rnd, wholeContents)
	}
	parts := []string{}
	for i := range 1 + rnd.Intn(4) {
		// Most files need the required argument.
		if i == 0 && rnd.Intn(3) != 0 {
			parts = append(parts, map[bool]string{false: "foo = \"bar\"\n", true: "\"foo\": \"bar\""}[json])
			continue
		}
		parts = append(parts, pick(rnd, map[bool][]string{false: nativeContents, true: jsonContents}[json]))
	}
	if !json {
		return strings.Join(parts, "")
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

func hclFiles(w *bufio.Writer) error {
	line := func(fields ...string) { _, _ = fmt.Fprintln(w, strings.Join(fields, "\t")) }
	dir, err := os.MkdirTemp("", "files")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	// The names in the rows are relative to the folder.
	back, err := os.Getwd()
	if err != nil {
		return err
	}
	if err := os.Chdir(dir); err != nil {
		return err
	}
	defer func() { _ = os.Chdir(back) }()

	source := func(name, text string) {
		var config fileConfig
		err := hclsimple.Decode(name, []byte(text), fileContext(), &config)
		line("source", name, hex.EncodeToString([]byte(text)), fileResult(err, config))
	}
	for _, name := range fileNames {
		for _, text := range []string{"foo = \"bar\"\n", "{\"foo\": \"bar\"}"} {
			source(name, text)
		}
	}
	for _, text := range wholeContents {
		source("x.hcl", text)
		source("x.json", text)
	}
	rnd := rand.New(rand.NewSource(19))
	for range 400 {
		source("x.hcl", randomFile(rnd, false))
		source("x.json", randomFile(rnd, true))
	}

	files := []string{}
	write := func(kind, name, text string, mode os.FileMode) error {
		// A row must not end with a tab.
		line(kind, name, cmp.Or(hex.EncodeToString([]byte(text)), "empty"))
		return os.WriteFile(name, []byte(text), mode)
	}
	read := func(name string) {
		var config fileConfig
		err := hclsimple.DecodeFile(name, fileContext(), &config)
		line("read", name, fileResult(err, config))
	}
	for _, name := range []string{"folder.hcl", "sub", "closed_folder"} {
		line("folder", name)
		if err := os.Mkdir(name, 0o755); err != nil {
			return err
		}
	}
	for i, text := range wholeContents {
		for _, extension := range []string{".hcl", ".json"} {
			name := fmt.Sprintf("w%d%s", i, extension)
			files = append(files, name)
			if err := write("file", name, text, 0o644); err != nil {
				return err
			}
		}
	}
	for i := range 40 {
		json := i%2 == 1
		name := fmt.Sprintf("r%d%s", i, map[bool]string{false: ".hcl", true: ".json"}[json])
		files = append(files, name)
		if err := write("file", name, randomFile(rnd, json), 0o644); err != nil {
			return err
		}
	}
	for _, name := range []string{"plain", "text.yaml", "UP.HCL", "sub/in.json.hcl", ".hcl"} {
		if err := write("file", name, "foo = \"a\"\n", 0o644); err != nil {
			return err
		}
	}
	for _, name := range []string{"closed.hcl", "closed.json", "closed.yaml"} {
		if err := write("closed", name, "foo = \"a\"\n", 0); err != nil {
			return err
		}
	}
	for _, link := range [][2]string{{"to_file.hcl", "w16.hcl"}, {"to_other.json", "w16.hcl"}, {"to_folder.hcl", "sub"}, {"to_nothing.hcl", "nothing.hcl"}, {"to_itself.hcl", "to_itself.hcl"}} {
		line("link", link[0], link[1])
		if err := os.Symlink(link[1], link[0]); err != nil {
			return err
		}
	}
	for _, name := range files {
		read(name)
	}
	for _, name := range []string{
		"plain", "text.yaml", "UP.HCL", "sub/in.json.hcl", "./sub/../w16.hcl", "sub//in.json.hcl", ".hcl", "closed.hcl", "closed.json", "closed.yaml", "folder.hcl", "folder.hcl/", "sub", "nothing.hcl", "nothing.json", "nothing", "nothing/x.hcl", "w16.hcl/x.hcl", "w16.hcl/",
		"to_file.hcl", "to_other.json", "to_folder.hcl", "to_nothing.hcl", "to_itself.hcl", strings.Repeat("n", 300) + ".hcl", "é \".hcl",
	} {
		read(name)
	}

	for range 400 {
		names := []string{}
		for range 1 + rnd.Intn(4) {
			names = append(names, pick(rnd, files))
		}
		if rnd.Intn(4) == 0 {
			names = append(names, names[0])
		}
		parser := hclparse.NewParser()
		cells := []string{}
		bodies := []*hcl.File{}
		for i, name := range names {
			parse := parser.ParseHCLFile
			if filepath.Ext(name) == ".json" {
				parse = parser.ParseJSONFile
			}
			file, diags := parse(name)
			bodies = append(bodies, file)
			// The parser of Go keeps quiet about a file that it parsed before.
			if slices.Contains(names[:i], name) {
				continue
			}
			cells = append(cells, fileDiagnostics(diags))
		}
		var config fileConfig
		// In blood-hcl, a merge of one body is that body, so the error for a missing
		// argument has a place.
		body := bodies[0].Body
		if len(bodies) > 1 {
			body = hcl.MergeFiles(bodies)
		}
		diags := gohcl.DecodeBody(body, fileContext(), &config)
		result := fileResult(nil, config)
		if diags.HasErrors() {
			result = fileResult(diags, config)
		}
		line("merge", strings.Join(names, " "), strings.Join(cells, " "), result)
	}
	return nil
}

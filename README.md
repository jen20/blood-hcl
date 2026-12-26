# `blood-hcl`

`blood-hcl` reads, evaluates, edits and writes files in the [HashiCorp Configuration Language](https://github.com/hashicorp/hcl) (HCL) from programs in Blood. HCL is the language of the configuration files of Terraform and other tools. The library also contains a port of [cty](https://github.com/zclconf/go-cty), the type system of HCL, with its standard library of functions.

Go HCL and go-cty define what the results are, and the tests compare more than 100,000 results with theirs. Three things are different on purpose:

- An operation that is not valid gives an error. In Go, many of them stop the program with a panic.
- No input can overflow the stack, at any depth of nesting.
- Diagnostics never show values that have marks. A mark can mean that a value is a secret.

`blood-hcl` is an independent project, not affiliated with or endorsed by HashiCorp or IBM.

## Packages

| Package | Use it to |
| --- | --- |
| `hcl.file` | decode a file to a struct in one call |
| `hcl` | parse the native syntax and the JSON syntax, evaluate expressions, decode bodies, and write diagnostics |
| `hcl.write` | edit and format files, and write values and structs as source |
| `hcl.ext` | add dynamic blocks, `try`, `can`, `convert`, type expressions, and functions that a file declares |
| `cty` | work with types and values, convert them, and read and write them as JSON |
| `cty.stdlib` | give expressions functions such as `upper`, `merge`, `format` and `regex` |
| `cty.msgpack` | read and write values as MessagePack |
| `hclfmt` | format files from the command line |

Only `hcl.file` and `hclfmt` use the file system. The other packages take bytes, and also run in WebAssembly.

## Start

Add the packages that you use to the `deps` in your `package.blood`. `URL` is the address of this repository, and `TAG` is a version of it:

```text
Dep { name: "hcl", source: .Git { url: "URL", tag: "TAG", path: "hcl" } }
Dep { name: "hcl.file", source: .Git { url: "URL", tag: "TAG", path: "hcl/file" }, caps: [.Fs] }
```

If the compiler says that it cannot verify a dependency, run `blood pkg fetch`. A new copy of this repository needs this once too, before `blood test`.

`caps: [.Fs]` permits `hcl.file` to read files. The compiler refuses the package without it. This version needs Blood 0.0.22.

Here is a file with two services, `examples/services.hcl`:

```hcl
domain = "example.org"

service "web" {
  image = "nginx:1.27"
  tags  = ["public", "http"]
}

service "db" {
  image = "postgres:17"
  port  = 5432
}
```

This program makes a struct from it:

```blood
namespace examples.start

@derive(hcl.Decode)
struct Service {
    @hcl.Decode(label) name: str
    image: str
    port: u16 = 80
    tags: Vec<str> = []
}

@derive(hcl.Decode)
struct Config { domain: str, @hcl.Decode(block) service: Vec<Service> }

/// Lists the services in a file. If the file has an error, gives its text.
fn list_services(path: str) -> str needs { std.sys.Fs } {
    let hcl.file.DecodedFile { value, diagnostics, source, .. } = hcl.file.decode_file<Config>(path, hcl.EvalContext.new())
    let .Some(config) = move value else {
        let writer = hcl.DiagnosticWriter.new(.Some(80), false)
        if move source is .Some(file) { writer.add(path, move file) }
        return writer.text(diagnostics)
    }
    let out = ""
    for s in config.service { out.push("${s.name}.${config.domain} runs ${s.image} on port ${s.port}\n") }
    out
}

pub fn main() -> u8 {
    provide { std.sys.Host } {
        std.sys.Stdio.write_out(list_services("examples/services.hcl")) ?? { return 1 }
        0
    }
}
```

It prints:

```text
web.example.org runs nginx:1.27 on port 80
db.example.org runs postgres:17 on port 5432
```

A field with a default, such as `port`, is optional in the file. If a required attribute is not there or has the wrong type, the program prints the problem and the lines of the source. The documentation of `hcl.Decode` lists the kinds of fields.

The extension of the file selects the syntax: `.hcl` for the native syntax, and `.json` for the JSON syntax. The same struct reads both. If you have the bytes and not a file, use `hcl.file.decode`, or `hcl.parse` and `hcl.decode` without `hcl.file`.

The programs in this document are in the folder `examples`, and `blood test` runs them. `blood run examples.main` shows the results of most of them.

## Evaluate expressions

An expression can use variables and functions that your program gives:

```blood
/// Evaluates an expression such as `upper(user.name)`.
fn evaluate(src: str) -> cty.Value from {} fails { hcl.Diagnostics } {
    let user = cty.Value.object([("name", cty.Value.string("ada")), ("id", cty.Value.number(cty.Number.from_i64(7)))])
    let variables: Map<str, cty.Value> = Map.new()
    variables.insert("user", move user)
    let ctx = hcl.EvalContext.of(move variables)
    let functions = hcl.OnValues { set: cty.stdlib.Stdlib {} }
    let expression = hcl.parse_expression(std.bytes.of_str(src), "input", .initial()).get()?
    expression.value_with(ctx, functions).get()?
}
```

`evaluate("upper(user.name)")` gives the string `ADA`. The evaluator also handles values that are not known yet. Make one with `cty.Value.unknown`, and the result says which parts depend on it.

To add a function, implement the trait `cty.Function`, and list it in a set:

```blood
/// `repeat(text, count)` gives the text several times.
struct Repeat {}

impl cty.Function for Repeat {
    fn signature(_f: Repeat) -> cty.Signature { cty.Signature { parameters: [cty.Parameter { name: "text", ty: .String }, cty.Parameter { name: "count", ty: .Number }] } }

    fn return_type(_f: Repeat, _args: [cty.Value]) -> cty.Type fails { cty.CallError, cty.Error, cty.ElementsError, cty.PathError } { .String }

    fn run(_f: Repeat, move args: Vec<cty.Value>, _ty: cty.Type) -> cty.Value fails { cty.CallError, cty.Error, cty.ElementsError, cty.PathError } {
        let count = args[1].clone().decode<u8>()?
        let out = ""
        for _ in 0..count { out.push(args[0].as_str()?) }
        cty.Value.string(out)
    }
}

/// The standard library and `repeat`.
struct MyFunctions {}

impl cty.FunctionSet for MyFunctions {
    fn list(_s: MyFunctions, mut l: cty.Lookup) {
        l.add("repeat", Repeat {})
        cty.stdlib.Stdlib.list(cty.stdlib.Stdlib {}, mut l)
    }
}
```

Then use `hcl.OnValues { set: MyFunctions {} }` in the place of the standard library.

## Decode without a struct

A program can make a description of a file while it runs. The result is a value and not a struct:

```blood
/// Decodes a body whose attributes and blocks are only known while the program runs.
fn read_rules(src: [u8]) -> cty.Value from {} fails { hcl.Diagnostics } {
    let rule = hcl.Spec.object([("action", hcl.Spec.label(0, "action")), ("port", hcl.Spec.required_attribute("port", .Number))])
    let spec = hcl.Spec.object([("name", hcl.Spec.required_attribute("name", .String)), ("rules", hcl.Spec.block_list("rule", hcl.BlockCount { least: 1 }, move rule))])
    let body = hcl.parse(src, "rules.hcl").get()?
    spec.decode(move body, hcl.EvalContext.new()).get()?
}
```

## Dynamic blocks

A file can make blocks from the elements of a collection:

```hcl
dynamic "rule" {
  for_each = ports
  labels   = [rule.key]
  content {
    port = rule.value
  }
}
```

`hcl.ext.expand` wraps a body, and then each decode sees the blocks that the dynamic blocks make:

```blood
@derive(hcl.Decode)
struct Rule { @hcl.Decode(label) name: str, port: u16 }

@derive(hcl.Decode)
struct Firewall { @hcl.Decode(block) rule: Vec<Rule> }

/// Decodes a file that can make rules with dynamic blocks.
fn read_firewall(src: [u8], ports: cty.Value) -> Firewall from {} fails { hcl.Diagnostics } {
    let variables: Map<str, cty.Value> = Map.new()
    variables.insert("ports", ports.clone())
    let body = hcl.parse(src, "main.hcl").get()?
    hcl.decode<Firewall, hcl.ext.Expanded<hcl.Body, hcl.ext.AnyCollection>>(hcl.ext.expand(move body), hcl.EvalContext.of(move variables)).get()?
}
```

If `ports` is the map `{ ssh = 22, web = 443 }`, there are two rules.

## Functions that a file declares

`hcl.ext` reads blocks such as this one, and adds `try`, `can` and `convert` to the functions of your program:

```hcl
function "twice" {
  params = [x]
  result = x * 2
}
result = twice(4)
```

```blood
/// Gives the attribute `result` of a file that declares its own functions.
fn result_of(src: [u8]) -> cty.Value from {} fails { hcl.Diagnostics } {
    let body = hcl.parse(src, "main.hcl").get()?
    let hcl.ext.Declarations { functions, rest } = hcl.ext.declared_functions(move body, "function").get()?
    let extra = hcl.ext.WithFunctions { functions: [("try", .Try), ("can", .Can), ("convert", .Convert)], inner: hcl.OnValues { set: cty.stdlib.Stdlib {} } }
    let ctx = hcl.EvalContext.new()
    let spec = hcl.Spec.required_attribute("result", .Dynamic)
    spec.decode_with(move rest, ctx, functions.with(move extra, .Some(ctx)), mut hcl.NoActions {}).get()?
}
```

## Edit a file

`hcl.write.File` holds a file that a program can change. Everything that you do not change keeps the same bytes, with its comments:

```blood
/// Changes the image of each service, and adds a block to it.
fn update(src: [u8]) -> Vec<u8> fails { hcl.Diagnostics, hcl.write.EditError } {
    let file = hcl.write.File.parse(src, "main.hcl")?
    for service in file.blocks(file.body())? {
        let body = file.block_body(service)?
        let image = hcl.write.NewExpression.parse(b"var.image", "", .initial())?
        let _ = file.set_attribute(body, "image", move image)?
        let _ = file.append_block(body, "check", ["http"])?
    }
    file.to_bytes()
}
```

The file owns all its parts, and the functions give an ID of each part. After you remove a part, its ID gives the error `EditError.Removed`. `File.to_bytes` changes no spaces around your changes. `File.to_formatted_bytes` gives the whole file in the canonical layout. A new line ends with a line feed (LF), as in Go, also in a file whose other lines end with CRLF.

## Write values and structs

`File.from_struct` makes a file from a struct, and `NewExpression.from_value` gives the source of a value:

```blood
@derive(hcl.Decode)
struct Service { @hcl.Decode(label) name: str, port: u16, tags: Vec<str> = [] }

@derive(hcl.Decode)
struct Config { @hcl.Decode(block) service: Vec<Service> }

/// The source of a file with the services and one more attribute.
fn write(config: Config, zone: cty.Value) -> Vec<u8> fails { hcl.EncodeError, hcl.write.EditError, cty.PathError } {
    let file = hcl.write.File.from_struct<Config>(config)?
    let _ = file.set_attribute(file.body(), "zone", hcl.write.NewExpression.from_value(zone)?)?
    file.to_formatted_bytes()
}
```

`File.append_struct` adds one struct as a block with its labels, and `File.set_contents` replaces the contents of a body. The functions `Tokens.tuple`, `Tokens.object`, `Tokens.call` and `Tokens.from_traversal` join parts to a larger expression.

A value with marks gives an error, and its contents are never in the source. To write it, first take its marks off, for example with `cty.Value.unmark_deep`.

## Work with values

`cty` also works without HCL. This function reads JSON, converts it to a type, and writes MessagePack:

```blood
/// Converts JSON to a type, and gives the value as MessagePack.
fn to_msgpack(json: [u8]) -> Vec<u8> fails { cty.PathError } {
    let ty = cty.Type.object([("id", .Number), ("tags", .Set(.String))])
    let value = cty.Value.from_untyped_json(json)?.convert(ty)?
    cty.msgpack.encode(value, ty)?
}
```

## Format files from the command line

This builds the command `hclfmt`, and prints a file in the canonical layout:

```sh
mkdir -p bin
blood build hclfmt.main --release -o bin/hclfmt
bin/hclfmt main.hcl
```

With no files, the command reads standard input. Add `--write` to change the files. With `--list`, the command prints the names of the files that it would change, and exits with status 3 if there are any. Use that in a check before a merge.

The command does not change a file that has a syntax error. It prints the error, goes on with the next file, and exits with status 1. Use `--skip-check` to format such a file too.

`--write` makes a new file in the same directory, and then gives it the name of the old file. So the file is complete at each moment, also if the command stops in the middle. The new file has the read, write and execute permissions of the old file, but not its setuid, setgid and sticky bits. If a signal ends the command in the middle, a file with a name such as `.main.hcl.blood-tmp-*` can stay in the directory. You can delete it.

## Files from people that you do not trust

If your application evaluates such files, give the evaluation a limit on time and on memory, for example in a process of its own. The library has no such limit. A deep file cannot overflow the stack, but a small file can need more time and memory than a computer has:

- For `for` expressions inside each other, each level multiplies the number of elements. With lists of two elements, the time doubles with each level, and with longer lists it grows more. For example, `[for x in [1, 2]: [for y in [1, 2]: …]]` with 20 levels needed 1.01 s here and 0.65 s in Go.
- Dynamic blocks inside each other grow in the same way. With two elements at each of 16 levels, a decode needed 0.55 s here and 1.89 s in Go.

Go HCL has the same growth. With lists of one element, there is none.

## Develop

`nix develop` starts a shell with the compiler and the other tools. [The design](docs/design.md) explains the decisions.

| Command | What it does |
| --- | --- |
| `blood check && blood test && blood lint` | the tests for each change, some hundred changed files for each parser included |
| `depth/run.sh` | runs each operation on 1,000,000 levels of nesting with a stack of 512 KiB |
| `cycles/run.sh` | finds each function that calls itself, also in the dependencies |
| `fuzz/run.sh` | gives as many changed files as you want to every parser and decoder |
| `fuzz/wasm.sh` | builds and runs all the libraries in WebAssembly |
| `refusals/run.sh` | makes sure that the compiler refuses wrong uses of the derives |

## Differences from the Go libraries

The list has every difference that a program can see, by package. The names of functions and types follow the style of Blood, for example `Value.from_json` for `ctyjson.Unmarshal`, and the list does not repeat this.

### `cty`

#### Numbers

- The remainder of a division treats every infinity in the same way. Go accepts only its own `PositiveInfinity` and `NegativeInfinity` objects, and panics for an infinity that comes from text or from arithmetic.
- An operation without a numeric result, such as infinity minus infinity, gives an error. Go panics.
- The conversion of a number to text gives an error if the text has more than about 1,300,000 digits. Go tries to make the text, which can take a very long time.
- For a fraction with more than 512 bits of precision, which only comes from a calculation with a very large whole number, the limit is about 390,000 digits.
- For a number with more than 100,000 digits, only the first 100,000 digits and whether the rest are zero affect the result. The last bit of the result can differ from Go for text that is written for this purpose.

#### Strings

- A string always holds valid UTF-8. Each byte that is not part of valid UTF-8 becomes `U+FFFD`. Go keeps the raw bytes, and makes the same replacement when it writes the string as JSON.
- Two bugs of the Go normalization are fixed. In rare text, Go moves a combining mark past a character that blocks it: `U+0073 U+0B3E U+0307 U+0F73` becomes text that starts with `U+1E61`. Go also confuses some characters above `U+FFFF` with other characters: `U+10041 U+0300` becomes `U+00C0`.

#### Lists, maps, objects and tuples

- A list, map or set that is made from no values, or from values of different types, gives an error. Go panics. Use `Value.list_of`, `Value.map_of` or `Value.set_of` to make an empty one.
- If two names of a map or object are the same text in NFC, the last one counts. Go chooses one of them at random.
- An object type with an optional attribute that it does not declare gives an error. Go panics.

#### Sets

- `Value.has_element` accepts a value with marks in it, and the result has these marks if the elements decide it. Go panics. In both, the result has the marks of the value itself.
- A `ValueSet` gives an error for a value of a different type, for a value with marks at any depth, and for an operation on two sets with different types. Go panics.
- The order of elements that are not strings, numbers or bools depends on which characters are printable. It always uses the rules of Unicode 17.0.0. Go does the same if the compiler is Go 1.27 or later. An older compiler has an older version of Unicode, so the order can differ for newer characters.

#### Equality

- Go compares the elements of maps and the attributes of objects in a random order. If one pair is unknown and another pair is different, Go gives sometimes unknown and sometimes false. Here the order is that of the names, and the first pair that is not equal gives the result. Two maps with different keys are never equal, even if an element is unknown. But if the type of the elements also has a dynamic part, the result is unknown.

#### Reading a value

- The contents of a null value, an unknown value or a value of a different type give an error. Go panics.
- An index that is negative, not a whole number or too large gives an error, and so does an attribute that the object does not have. Go panics. As in Go, a key that a map does not have gives a null value.
- The length of an unknown object, or of a value that has no length, gives an error. Go panics.

#### Marks

- A mark is a string. In Go, it can be any value that can be the key of a Go map.
- A read of an element, such as `Value.index`, lends the element without a copy, and adds the marks of the collection and of the key to a set that the caller passes. In Go, the element itself has these marks.
- The contents, the number of elements and the elements by place of a marked value give the error `Marked`. Go panics.
- `Value.rewrite_marks` takes one function, which cannot fail. Go takes a list of functions that can fail. The function sees only the marks that the value had before. In Go, if the function replaces a mark with a second mark that the value also has, the order of the marks decides if the second mark goes too, and that order is random.
- The names in a path are in NFC. In Go, a path with a name that is not in NFC never matches an attribute.

#### Path sets

- A `PathSet` compares the keys in paths with `==`, so a path with an unknown key is equal to the same path. In Go, a path with an unknown key matches no path, not even itself.
- The paths come in the order in which they were added. The order in Go has no meaning.

#### Walks, transforms and paths

- `Value.walk` takes a function that says whether to go into the value, to skip the values in it or to stop. There is no iterator such as `DeepValues` in Go.
- `Value.walk` and the transforms lend the path of a value as a `WalkPath`. Use `WalkPath.to_path` to keep it. Such a copy of a path through nested sets holds a copy of the inner sets for each step.
- `Value.transform` visits the attributes of an object in the order of their names. In Go, the order is random.
- A transform that gives the elements of a list, map or set different types gives an error with the path of the collection. Go panics.
- `Transformer.enter` says whether to keep a value, to replace it or to stop, so that a kept value needs no copy.
- `Path.apply` lends the value at the end of the path, and adds the marks on the way to a set that the caller passes. As in Go, the result has no marks if it is not known whether a list or map has the key.
- A step of a path with a null key gives an error, except into a set, and an unknown index into a tuple gives an unknown value of the dynamic type. Go panics.
- `Path.apply` accepts a value with marks in it as the key of a step into a set. Go panics.

#### Refinements and ranges

- A bound of a number range is a number. In Go, it is a value that can also be unknown, null or marked.
- A refinement that does not agree with the value, or that its type cannot have, gives an error. Go panics.
- A list that is not null and has exactly one possible length becomes a list of unknown elements only if the length is at most 1024. A longer list stays unknown, but its length is known. Go makes a list of any length, so a few bytes of input can use gigabytes of memory.
- A refinement that says nothing, such as an empty prefix, leaves the value equal to an unknown value without refinements. In Go, `RawEquals` finds a difference.
- An unknown number with a refinement can be an infinity. In Go, `Equals` and `Range().Includes` say that it cannot be one, although `1 / 0` is an infinity.
- The range of a marked value gives the error `Marked`. Go panics. The value that `ValueRange.includes` takes can have marks, and the result has them too.
- Characters in a string prefix always follow the rules of Unicode 17.0.0. Go does the same if the compiler is Go 1.27 or later.

#### Operations

- An operand that is null or has a different type gives an error where Go panics. For the remainder of null and zero, Go gives null, and here it is an error.
- Zero times an unknown number is zero only if the number has two finite bounds, because zero times infinity does not exist. Go gives zero for its own `Zero` object, but not for other zeros.

#### Conversions

- The attributes of objects and the elements of maps convert in the order of their names, and so do the errors about them. If two of them have a problem, the error is always about the same one. The text of `Type.mismatch` names missing attributes first, and then the first attribute with a different type. Go uses a random order, so its error can be about each of them.
- If the unification of types makes a list from tuples or a map from objects, Go converts a tuple or object twice. The second conversion takes the original value, and it can fail or panic if a part does not convert in one step. Here, such a value goes through the first list or map. All other values give the same result as in Go.
- A conversion gives an error for a value that does not have the type that the conversion is for. But if `Type.unify` finds that no conversion is necessary, or that the result is unknown, it does not look at the value. In Go, the result is not defined, and it can be a panic.
- A null or unknown value of any type goes through an unsafe conversion from the dynamic type, even if its own type does not convert. Go does the same, but it panics if the value does not fit a tuple type.
- In the path of an error about the conformance of types, the key of a step into a set is an unknown value of the dynamic type. In Go, it has the type of the elements, which would need memory for the square of the depth of nested sets.

#### Functions

- A function is a type that implements the trait `Function`, and not a value. A set of functions implements the trait `FunctionSet`.
- The index in an argument error always counts from the first argument of the call. If a variadic argument has the wrong type, Go counts from the first variadic argument.
- A function that gives a result of the wrong type, or a result that does not agree with its refinements, gives an error. In Go, a wrong refinement panics.
- Go changes a panic in a function to an error. Blood cannot do this, so a function must not trap.
- `with_descriptions` gives an error if the number of descriptions is wrong. Go panics.

#### Conversions to types of the caller

These are the differences from the package `gocty`.

- `Value.decode` is `FromCtyValue`, `Value.of` is `ToCtyValue`, and `Convertible.implied_type` is `ImpliedType`. `@derive(cty.Convertible)` gives a struct these functions. The compiler finds a type that has no conversion. Go gives an error or panics during the run.
- All fields of a struct with the derive are attributes. In Go, only the fields with a `cty` tag are.
- A field with a default is an optional attribute. It has the default if the attribute is missing or null. So an `Option` that has a default and is none becomes the default on the way back.
- A null list or map converts to an empty `Vec` or `Map`. Blood has no `nil` for them.
- A number with a fraction gives an error for an unsigned integer. Go cuts the fraction off, but gives an error for a signed integer.
- A number that is too large for an `f32` gives an error. Go gives an infinity. A field of the type `f64` has 53 bits, as in Go, so a large number such as `18446744073709551615` changes. A `Number` keeps all of its digits.
- A value with marks gives an error, if the type of the caller is not a `Value`. Go panics.
- The derive refuses a struct that contains itself. In Go, `ImpliedType` does not end for such a struct.
- A capsule converts to a type of the caller only if that type has the functions of `Convertible`. See the capsules below for the reason.

#### Capsules

- A capsule holds the name of its type and a number, which is the place of the data in a table of the caller. In Go, it holds a pointer to the data.
- Two capsule types with the same name are equal. In Go, each call of `cty.Capsule` makes a different type.
- A capsule type has no operations of its own. Two capsules of one type are equal if their numbers are, and a capsule converts to no other type. The [design](docs/design.md) says what a caller can do instead.

#### JSON of types and values

- There is no limit on the nesting of JSON. Go accepts 10,000 levels.
- For JSON that is not valid, the text of the error can differ from Go, and so can the choice of the error if the text has more than one problem. The end of the text always gives "unexpected end of JSON input".
- If several objects in JSON without types have two members with the same name and different types, the error can name another member than Go does. Go always names the first one in the text.
- If the elements of a list, map or set of the dynamic type have different types, the JSON gives an error with the path of the collection. Go panics.
- A tuple with too few elements gives an error with the path of the tuple. Go gives the path of the value around the tuple, and panics if there is none.
- In the path of an error, the key of an element of a set is an unknown value of the dynamic type. In Go, it is the element when Go writes JSON, and has the type of the elements when Go reads it. For nested sets, this would need memory for the square of the depth.
- A value from JSON never has a type with optional attributes. In Go, a null value can have one.
- The JSON of a type with an optional attribute that is not one of its attributes gives an error. Go panics.
- The empty tuple type is always `["tuple",[]]`. Go writes `["tuple",null]` if the type was made from a nil slice.
- A capsule has no JSON, because its data is in a table of the caller. A capsule value gives an error with its path, and so does JSON other than null for a capsule type. Go writes and reads the data itself. Use `Value.transform` to replace the capsules first.
- For a capsule type in the type of an object or tuple, the error is "type not allowed" and the name of the type. In Go, it also has the names of Go functions in front.

### `cty.stdlib`

#### Strings and numbers

- `log`, and `pow` with a power that is not whole, give the same result on each processor: the one of the algorithm in the Go source, with each step rounded. On some processors, such as arm64, Go uses assembly or joins a multiplication and an addition to one step, and then the last bits differ for some numbers.
- `upper`, `lower` and `title` always use Unicode 17.0.0, and so do the functions that count characters. Go does the same if the compiler is Go 1.27 or later.
- `join` and `indent` give an error if the separators or the spaces need more than 256 MiB. Go tries to make the text.
- `indent` accepts any whole number of spaces that fits in 64 bits for a text of one line. Go makes the spaces first, and can run out of memory.
- For a negative number of spaces, `indent` gives an error about that argument, with its source range. Go panics inside of the function, and the error is about the whole call.
- `parseint` gives an error for more than 10,000,000 digits. Go tries to parse them, which can take a very long time.
- The names in `Stdlib` are those of Terraform where it has the same function. go-cty gives no names. `tolist`, `toset`, `tomap`, `tostring`, `tonumber` and `tobool` are uses of `ConvertTo`, which is `MakeToFunc` in Go.

#### Format, date, CSV and byte functions

- The texts that one call of `format` or `formatlist` makes can have at most 1 GiB together. A larger result, such as that of a very large width, gives an error. Go tries to make the text, and can run out of memory.
- `format` gives an error for a number whose text has too many digits, such as `%d` with `1e600000000`. Go tries to make the text. The limit is about 1,300,000 digits before the point and 10,000,000 after it.
- An argument index in a format string that does not fit in 64 bits wraps around, as in Go. If the result is zero or negative, there is an error. Go panics for some of these.
- In `formatdate`, a part of the format can have any length. Go stops without an error at a part of more than 64 KiB, and the result has only the text before it.
- The text of an error about a timestamp or a duration can differ from Go. For example, the error for month 13 says "month must be between 1 and 12 inclusive", and Go says `cannot use "-02T15:04:05Z" as month`.
- The bytes of a buffer are in a `BufferTable` of the caller, and `byteslen` and `bytesslice` take this table. So they are in `ByteFunctions`, and not in `Stdlib`. In Go, the capsule has a pointer to the bytes.
- Two values for the same part of the same buffer are equal. In Go, each call of `BytesSlice` gives a different value.

#### Collection and set functions

- If a set or list that `setproduct` gets can be empty, the unknown result can be empty too. Go says that the result has at least one element.
- `setproduct` gives an error for a result that needs more than about 1 GiB, or whose size is too large for an integer. Go tries to make the result, or panics.
- Each element of a tuple and each attribute of an object holds its own type. In Go, they can share one. So `flatten`, `concat` and `merge` give an error if they make a tuple or an object from the elements of a list or map, and the types need more than about 4,000,000 parts in addition to the values. Types with at most 16 parts do not count. An example is 3,000 null values whose type has 3,000 attributes.
- `range` gives an error for each step of zero, except if the start is equal to the end. Then the list is empty. Go does the same for a zero from a configuration, but its own `Zero` object always gives an error.
- `setunion` and the other functions for sets give an error if the element types unify to a type with a dynamic part and the sets then have different types. Go panics. As in Go, the sets after the first one with an unknown element make no difference for `setintersection` and `setsymmetricdifference`, so the result is then unknown and there is no error.

#### Regular expressions

- The functions `regex`, `regexall` and `regexreplace` of `cty.stdlib` accept the syntax of the Go package `regexp`, and find the same matches. The Blood package `regex` does the search, but it has a different syntax. So `cty.stdlib` first translates each pattern.
- Groups can nest only about 30 deep, and Go accepts 1000 levels. A deeper pattern gives an error. Only these groups count: a group that captures, a group with a `|` in it, and a group before a repeat with several items, a repeat or a test for a place in it. A repeat without an end, such as `*`, can count twice if the item before it can match an empty string.
- A pattern has limits for its size, and a larger pattern gives an error. The translated pattern can have 1,048,576 bytes, 16,384 groups that capture and 16,384 different sets of characters. It can be longer than the original, because `\d` becomes `[0-9]`, and `\pL` becomes a list of about 700 ranges.
- Go also refuses some patterns that are very large or deep, although the search itself does not need this limit. An example is `a` with 1,000 repeats of `(?i){1}` after it. Some of these patterns work here.
- Classes such as `\p{Greek}`, and letters without case, always follow Unicode 17.0.0. Go does the same if the compiler is Go 1.27 or later. An older compiler has an older version of Unicode, and does not know names such as `\p{Letter}`.
- One search takes a time in proportion to the length of the text. As in Go, a search for all matches can take longer for a pattern such as `.*x|a`, because each match can read the rest of the text again.

### `cty.msgpack`

- A tuple or object with a wrong number of elements, a map with a key that is not a string or nil, and a list, map or set with elements of different types give an error. Go accepts some of this input, and gives a value that does not have its type, or it panics.
- An array or map that is longer than the rest of the input gives an error with the path of the array or map. In Go, the error has the path of the first missing element, and Go can first use gigabytes of memory for a false length.
- `implied_type` gives an error if the input ends in the length of an array or map. Go ignores this error, and gives the dynamic type.
- If two keys of a map are the same text in NFC, the last one in the input counts, also for `implied_type`. Go chooses one of them at random.
- In one input, the lengths of unknown lists make at most 1024 unknown elements in all. After that, such a list stays unknown, but its length is known.
- An unknown refinement and its value have no effect. Go does not skip the value, and reads it as the next refinement.
- Refinements that do not agree with each other or with the type, and a bound that is not a number, give an error. Go panics.
- An infinite bound that says nothing goes away. Go keeps it.
- A null, unknown or empty value of an object type with optional attributes has the type without them. In Go, the type of the value still has them.
- The type of an empty tuple in a dynamic value is always `["tuple",[]]`. Go writes `["tuple",null]` if the Go slice of the types is `nil`. Both forms can be read.
- In the path of an error of `encode`, the key of a step into a set is an unknown value of the dynamic type. In Go, it is the element.

### `hcl`

#### Native syntax

- The errors and their source ranges match Go, but the text of the messages can differ.
- An identifier always holds valid UTF-8. Go accepts some invalid bytes in one, and parses the bytes `61 C4 20 3D 20 31` as an attribute with the name `61 C4 20`. Here, the byte `C4` gives the error "Invalid character encoding".
- Columns always count characters by the rules of Unicode 17.0.0. Go HCL does the same if the compiler is Go 1.27 or later. With an older compiler, it uses Unicode 15.0.0.
- As in Go, a byte that cannot be a part of UTF-8 is a syntax error. Some bytes have the form of UTF-8 but give no character, such as `ED A0 80`. In a label of a block, each of these becomes `U+FFFD`. Go keeps the raw bytes.

#### Bodies and schemas

- A read with a schema, such as `partial_content`, takes the body apart and copies no attribute or block. To read a body again, clone it first. In Go, the body stays as it is.
- The attributes of a body are in the order of the source, and so are the errors about them. Go keeps attributes in a map, so their order is random.
- A merged body that is made from one body is the same as that body. In Go, the error for a missing required attribute then has no source range.
- A merged body without bodies has no place for a missing item. Go gives a range in a file with the name `<empty>`.

#### JSON syntax

- `hcl.parse_json` gives a `JsonBody` and not a file. `JsonBody.context_at` is the `ContextString` of the file in Go, and `SourceFile.with_json` gives it to a `DiagnosticWriter`. The package has no `ParseFile`, because it does not use files.
- There is no `IsJSONBody`, because the type of the body shows its syntax. `Expression.is_json` is `IsJSONExpression`.
- In Go, an evaluation without a context gives the text of a string and not the result of its template. Here, only `EvalContext.literal` does this. With `EvalContext.new`, a string is a template that has no variables.
- If the contents of a file are not an object or an array, its body is empty and has no place for a missing item. The error for a missing required attribute thus has no source range. Go gives a range at line 0.
- If a key of an object has marks, the object has them too, also if the key is unknown or has an error. Go panics for a known string with marks. It loses the marks of an unknown string and of a value that cannot be a key, such as a list. This is a fix of `swift-hcl`.
- Columns count characters by the rules of Unicode 17.0.0. The JSON scanner of Go always uses Unicode 15.0.0.
- A quote, a backslash or a control character is always a character of its own. In Go, it can be a part of the character before it, for example after `U+0600` or after an invalid byte, and then it has no effect. The part about the quote and the backslash is a fix of `swift-hcl`.
- An error in a string has the offset that Go 1.27 gives. An older compiler can give another one.

#### Expressions

- A diagnostic of an evaluation holds a summary of the variables in its expression, and not the expression and the context. The summary of a marked value says only that it has marks. All the summaries of one evaluation together have a limit of 1,000,000 units, and after it the diagnostics have no variables. A node of the syntax tree is one unit. Each byte in the source of a variable, in a string value and in the name of a type is one more. Go evaluates all the variables again for each message, which can take time for the square of the source.
- If a name is unknown, the error suggests a similar one from the nearest context that has one, and the first one in the order of the names. Go chooses one of them at random. One evaluation compares names with at most 20,000,000 bytes in all, and after that the errors suggest nothing.
- If the results of a conditional have types that do not fit together, the error names the place of the first difference, also in lists of lists. Go gives only the names of the types there.
- An evaluation copies the value at the end of a chain of names. If an expression uses a large variable many times, there is a copy for each use. In Go, the uses share one value. If many chains such as `(a ? b : c)[0]` are in each other, and each one goes into a list or map, the copies of the types need time for the square of the depth. A `for` expression and a splat also copy the collection and its elements. So many splats in each other, on a value with as many levels, need time for the square of the number of levels.
- If an element of a splat has an error, Go evaluates the splats in it again to find the type of the result. For splats in splats, this can take exponential time. Here, the result is the same, but the second evaluation leaves out the parts that cannot change it.
- Go evaluates the condition of a `for` expression once without an element and then for each element, and the key in `list[*][key]` for each element. If these parts have loops with such parts of their own, this takes exponential time, also for lists of one element. Here, the evaluator uses the result of a loop in such a part again while the variables that it uses come from the same elements. The results are the same. The time can still be exponential if the inner loops use the variables of many outer loops, or if each loop has two or more elements that the inner loops use, or if the loops are in the bodies of different functions that call each other. This does not make other loops inside each other fast: their time grows with each level as in Go. See "Files from people that you do not trust".
- A diagnostic never shows an element of a marked collection, although the elements have no marks of their own there. This is true for the variables of a `for` expression or a `for` directive, and for the parameters of a function if their arguments have marks. In such a loop or body, no variable that another loop or call adds is in a diagnostic. If a function evaluates an argument with variables, they are hidden if any argument of the call has marks. The reason of a failed conversion and the names of attributes in it can come from a marked key. So they are not in a diagnostic if the expression uses a variable with marks, or an object that a loop or a function call gives. After a function gives a value with marks, they are not in the later diagnostics of that evaluation. If a function with a marked argument fails, the diagnostic does not have the message of the function or the diagnostics that it gives as causes. The diagnostics about the form of an argument, such as a type in `convert`, stay. One evaluation looks at no more than 20 million values to find marks. After that, everything counts as marked, so variables and reasons without marks are hidden too. Go shows all of these. This is a fix of `swift-hcl`.
- If a loop uses a result again, its diagnostics occur again, as in Go. After about 100,000 such copies, an evaluation gives each diagnostic only once. Go gives all of them, and their number can be exponential.
- `hcl.ExprList` and `hcl.ExprMap` are `elements` and `pairs` here. They lend each part of an expression as an `ExpressionView`. Use `ExpressionView.to_expression` to keep a part. `to_traversal_pattern` is `hcl.AbsTraversalPatternForExpr`.
- `hcl.index`, `hcl.attribute` and `hcl.apply_path` give a value with diagnostics, as `hcl.Index`, `hcl.GetAttr` and `hcl.ApplyPath` do in Go. A traversal that is relative in Go is a `Vec` of steps here, for `hcl.follow_steps`.

#### Function calls

- The functions are not in the evaluation context. A caller gives a type with the trait `hcl.Functions` to `value_with`. For functions that only take and give values, that type is `hcl.OnValues`.
- For each call that it reaches, the evaluator evaluates each argument and each body at most one time. In Go, `try` and functions that are defined in HCL evaluate them twice, so calls in calls can take time that doubles with each level. The part of a `for` or a splat for each element is evaluated for each element, with its calls. The evaluator can evaluate a part again, for example after an error in a splat, and it can use a result again and not call the functions in it. So a function must always give the same result for the same arguments.
- A function gets copies of its arguments. If each call in many nested calls adds a level to a value, the time grows with the square of the number of calls.
- If more than 1,000 bodies of functions wait for each other, the evaluation ends with one error, and `try` and `can` do not catch it. In Go, a function that calls itself without end stops the program.
- If a call fails because of errors in a body or in an argument, the diagnostic holds these errors as its causes. Its detail does not repeat them, but a `DiagnosticWriter` writes them after it. Go puts their text in the detail.
- If a function name in a namespace is unknown, the error suggests a similar name from the same namespace. Go compares the short name with full names, so it finds almost none.
- If a call has an error and no closing parenthesis, its source goes to the end of the file. In Go, the range has an end at line 0.
- There is one type for a parameter that takes an expression, `hcl.expression_type()`. Go has the types `ExpressionType` and `ExpressionClosureType`. A function here can read or evaluate the expression only during the call. A capsule type has no decoder of its own, so the function itself reads the expression.
- `to_call` also says if `...` is after the last argument.

#### Templates

- If a template in a template is an element of a tuple or an object, each level copies the text below it, as in Go.
- A `for` directive copies each element of its collection. If loops are nested over the levels of a deep value, each loop copies all the levels below it. In Go, the elements share one value.
- `Token.decoded` gives none for a token that is not text. `ParseStringLiteralToken` panics in Go.

#### Specifications

- `Spec` is one type with a function for each kind of specification. In Go, each kind is a type of the package `hcldec`.
- A specification has names in the place of Go functions. A caller gives the names a meaning with the trait `SpecActions`: the function of `Spec.call`, the rule of `Spec.validate`, and the context of `Spec.evaluate`. `Spec.refine` takes a list of limits. A caller can also decode the expression of an attribute with a capsule type in its own way, as with the package `customdecode` of Go.
- A decode with a specification that is not valid gives the error "Invalid specification". Go panics, or gives a wrong result. `Spec.check` finds the same error without a body. Such a specification has a map or object of blocks without labels, a map of blocks with a part of the dynamic type, a label that is not in a block, or a label index of 1,000,000 or more. It is also an error if two parts read the blocks of one type with different numbers of labels.
- Two parts can need the same required attribute. In Go, the attribute then gives the error "Missing required argument" also if it is there.
- A map of blocks with several labels has its implied type also if there are no blocks. In Go, the empty map then has only one level.
- The source range of a label in a map or an object of blocks is that of the label. Go gives the range of another label.
- The diagnostic about an attribute of the wrong type does not have the reason if the value has marks, or if the expression uses a variable with marks at any depth. It names only the type that the attribute needs, because the reason can name an attribute whose name comes from a marked value. The diagnostic about blocks of different types never has the reason. The diagnostic about two blocks with the same labels does not have the labels if the block has marks, or if a label can come from a marked collection. Go shows all of these.
- A constant has no source range. Go gives a range in a file with the name `<unknown>`.
- The type of a value never has optional attributes. In Go, the type of an empty list, map or set of blocks keeps them.
- A value that does not agree with the limits of `Spec.refine` gives an error. Go panics.
- The attributes of a block in `Spec.block_attributes`, or the blocks of a map, that have values of different types give an error. Go panics.
- The order of diagnostics is that of the specification and of the source. In Go, it is random for the parts of an object and for the attributes of a block.
- If two parts read blocks of the same type, each one decodes the blocks, as in Go. The decoder copies the bodies of these blocks. If this occurs at each level of a deep specification, the time is quadratic.
- `Spec.evaluate` copies the value for each use of its variable, but Go shares it. So many of them around each other are slow if each one makes a larger value. `Spec.call` makes no copy.

#### Decodes to structs

These are the differences from the package `gohcl`.

- `@derive(hcl.Decode)` takes the place of the `hcl` tags. A field without a kind is an attribute with the name of the field. A field that must not decode has `@hcl.Decode(skip)`. In Go, a field without a tag does not decode.
- The compiler finds the wrong use of a tag, for example a block that is not a struct, or two fields for the rest of the body. Go panics during the run.
- A field is optional if it is an `Option` or has a default. There is no tag for it. As in Go, a `Vec` or `Map` without a default is a required attribute, and an `hcl.Expression` is always optional.
- A field of the type `hcl.Attribute` is a required attribute. In Go, `*hcl.Attribute` is always optional. `Option<hcl.Attribute>` is the same as in Go.
- If there is an error, the result has all the diagnostics but no struct. Go gives a struct with the parts that did decode.
- The diagnostics about the body itself come first, then those of the attributes, and then those of the blocks, each in the order of the fields. In Go, the order is random.
- A field cannot hold a body, because the body can be of any kind. It holds a `KeptBody`, and `KeptBodies.take` of the same result gives the body. If the body can have dynamic blocks, decode with `hcl.decode_in`.
- A field with `body` needs a copy of the whole body. If each level of a deep struct has one, the time is quadratic.
- A range for something that is not there is none, or the place where it is missing if the field is not an `Option`. Go gives a range without a file.
- A value with marks gives an error, except for a field of the type `cty.Value`, which keeps them. The reason in a diagnostic does not have parts of a value with marks. Go panics for the first, and shows the second.
- A body with marks or an unknown body gives the error "Unsuitable body", because a struct has no marks and cannot be unknown. Only a body from an extension can be so, for example the content of a dynamic block with a marked or an unknown `for_each`. Go ignores both, so the marks are lost. `Merged` is unknown if one of its bodies is, and has the marks of all of them.
- A struct can contain itself only as `Vec<Self>` or `Option<Box<Self>>` blocks. It then decodes at any depth. Do not derive `Eq` or `Show` for such a struct: the derived `==` and the text call themselves for each level, so a deep value can overflow the stack. A copy and the release of the value are safe. The derive refuses a struct that contains itself through another type. Go decodes it, but calls itself for each level.
- The struct for a `remain` or `body` field cannot have a label, because only a block has labels. In Go, the field for the label stays as it was.
- If a block field is optional and the body has no such block, the field has its default, also if the default has blocks.
- The type of a field cannot have a type parameter of the struct.

#### Syntax tree

- `SyntaxNode.walk` takes one function, which gets each node before and after the nodes in it. The function can skip a node or stop the walk. It collects its own results, and gives no diagnostics.
- The lists of attributes and of blocks in a body are not nodes. The attributes come in the order of the source. In Go, their order is random.
- `ExpressionView.kind` says what an expression is made of. A `for` directive is one node, and not a `ForExpr` in a `TemplateJoinExpr`. The part of a `for` expression that can use its variables is not a node of its own, as `ChildScope` is in Go.

#### Text of diagnostics

- A `DiagnosticWriter` writes to a string. It gets the files as `SourceFile` values, which index their lines and blocks once. Go looks at the whole file again for each diagnostic.
- Each byte of the source that is not part of valid UTF-8 becomes `U+FFFD`. Go writes the raw bytes.
- If the source of a diagnostic is empty, Go gives a color to the next byte, which can be only a part of a character. Here, the whole character has the color.
- A variable with marks is never in the text. Go says that a null value with marks is null.
- As in Go, each diagnostic shows the whole lines of its source. If many errors are on one long line, the text repeats that line for each of them, so it grows with the number of errors times the length of the line.
- After a diagnostic, the text has its causes, each with a level that says how deep it is. Go has only the text of these errors in the detail. The causes of one diagnostic can show about 64 KiB of source. The causes after the one that reaches this limit have only their line and column in place of the source.
- A `Diagnostic` cannot hold details that an application defines, as `Diagnostic.Extra` can in Go. Blood has no type that can hold data of any type. Keep such details in a list of your own, next to the diagnostics. For a problem with a function call, `Diagnostic.call` has the details.
- A `RangeScanner` can start at any position. In Go, `NewRangeScannerFragment` also skips as many bytes as the byte offset of that position.

### `hcl.file`

These are the differences from the packages `hclsimple` and `hclparse`.

- `hcl.file.Parser` parses its source in each call, and gives the diagnostics each time. The new file takes the place of the old one with the same name. Go gives the first file again without its diagnostics, also if the source or the syntax is different now. This is a fix of `swift-hcl`.
- If a file cannot be read, `Parser` gives the same diagnostics as `decode_file`. In Go, `hclparse` has other texts, and does not say why.
- `Parser.read_file` selects the syntax by the extension. In Go, the caller selects the function for the syntax. `Parser.read_file_as` is the same as that.
- The body of a file is a `FileBody`, which is a native or a JSON body. `hcl.Merged` can join files of both syntaxes.
- `DecodedFile` has the source of the file if there are diagnostics about it. Give it to a `DiagnosticWriter` to show the lines. Go gives only the diagnostics.
- A result has the warnings too. Go drops them if there is no error.
- As in Go, a read of a named pipe waits until another program writes to it and closes it. If no program does, the call never ends.
- The path of a file is a `str`, so a name that is not valid UTF-8 is not possible.

### `hcl.write`

#### Formatting

- If a source has spaces between two numbers or names that would be one number without them, one space stays: `x.1 .2` means `x[1][2]`, and `x.1 .e5` is the attribute `e5` of `x[1]`. Go writes `x.1.2`, which is an error, and `x.1.e5`, where `1.e5` is one number. All other valid sources give the same result as in Go.
- As in Go, tokens that have no meaning next to each other can become a different token if the source has a syntax error. For example, `! =` becomes `!=`.
- `hcl.write.Token` holds its own bytes. `Tokens.format` changes only the tokens that the caller gives to it.

#### Editing

These differences are between `hcl.write.File` and the Go package `hclwrite`.

- The caller holds IDs and not pointers. The ID of a removed part, or of something in it, gives `EditError.Removed`. In Go, you can still use the removed node.
- A block cannot be outside a file. `File.append_block` makes a block in its place, and `File.move_block` moves one. In Go, you make a block first, or remove one and append it again.
- `File.to_bytes` keeps the spaces of all that did not change. `File.to_formatted_bytes` gives what `File.Bytes` gives in Go. There, this also changes the spaces in the file.
- The name of a new attribute, block or variable must be an identifier. Go writes any text. A new name for an attribute that is the name of another one gives `EditError.NameTaken`, where Go gives `false`.
- After `File.clear`, the body is empty and can get new contents. After `Body.Clear` in Go, a search for a block causes a panic.
- `File.remove_newline_before` never joins a block with the line of an opening brace, and never loses the block. Go does both.
- A new attribute or block starts on its own line, also in a block such as `b { a = 1 }` and after a last line without a newline. In Go, the result has a syntax error.
- If you remove the first attribute of a block, and its comment is on the line of the opening brace, the next attribute stays on its own line. Go puts it after the brace.
- A value that ends with a heredoc gets a newline after its marker. In Go, a comment, a comma or a brace can come on that line, and the result has a syntax error.
- If a comma and then a comment come after the last item of an object, a new item gets no second comma. Go writes one, which is a syntax error.
- A new first item with the key `for` has quotes. Go writes `{ for = 1 }`, which is a syntax error.
- A key such as `true` in `a[true]`, and a comment between the type of a block and its first label, stay. Go loses them.
- `File.labels` gives each label. Go leaves out a label with a dollar sign or an escaped template sequence, such as `"$${a}"`.
- `File.item` and `File.set_item` find a key by its normal form (NFC), and `File.first_block` does this for labels, because values are in this form. Go compares the bytes.
- `File.kind` gives the value of a string, and not its tokens. An expression from `NewExpression.from_tokens` has the kind `Other` and no variables, as in Go.
- A file keeps the memory of the parts that you removed until the file itself goes away.
- `File.to_bytes` keeps a byte order mark at the start of the source. Go removes it, or writes three spaces if there is nothing after it.

#### Source of values

These differences are between `Tokens.from_value` and `TokensForValue` in Go.

- An unknown value, an infinity, a capsule and a value with marks give a `cty.PathError`, also inside another value. Go panics for an unknown value, a capsule and most values with marks. It writes a null value with marks as `null`.
- A whole number that does not come back from its fewest digits has all its digits. For example, the float 1e23 becomes `99999999999999991611392`. Go writes a 1 with 23 zeros, which is another number.
- As in Go, a string with several lines becomes a quoted string with `\n` escapes. `swift-hcl` can write a heredoc. To get one, make the tokens with `Tokens.lex`.
- A number with more digits than a number in a source can have (512 bits) gives an error. Go writes digits that give another number.
- The key `for` has quotes if it is the first one of an object, and so does each key that starts with a byte order mark. The result of Go does not parse, or gives another key.
- `Tokens.call` writes a name such as `a::f` as separate tokens, and refuses a name that is not an identifier. `Tokens.call_expanding` adds `...` after the last argument. In Go, the caller must add these tokens.
- `Tokens.tuple` and the other functions that join parts drop the `EOF` token of a part, and put a newline after a heredoc.

#### Structs as source

These differences are between `File.from_struct`, `File.set_contents` and `File.append_struct` and the functions of `gohcl` that encode.

- A value that the source cannot express, or a name that is not an identifier, gives an `hcl.EncodeError` with the way to the block and the name of the attribute. Go panics, or writes the bad name. The type of the block that the caller gives to `File.append_struct` gives an `EditError` instead. If there is an error, the file does not change.
- A field with `remain` that is a struct or a `Map` of values writes its attributes and blocks in its place. Go leaves them out, so they are lost. A name in it that another field has gives an error, because a decode would give the value to that field.
- A field with `remain` that is a `KeptBody` or that holds attributes or expressions writes nothing. So do a field with `body`, whose contents the other fields write, and an `hcl.Expression`, an `hcl.Attribute`, a range and a field with `skip`.
- A field that is none writes nothing. But if it has a default, it writes `null`, because the decoder would use the default without it. A block has no such form: if a block field is empty and its default is not, a decode gives the default.
- A list, map or set in a `cty.Value` field becomes a tuple or an object in the source, as in Go. A decode does not give the first type back.
- A struct can contain itself at any depth, as for a decode. Go calls itself for each level.

### `hcl.ext`

#### Functions that a configuration declares

- `hcl.ext.declared_functions` is `userfunc.DecodeUserFunctions`. It gives a `DeclaredFunctions` and the rest of the body, and `DeclaredFunctions.with` adds these functions to the ones of the caller. A Go function is a value, so Go gives a map, and a caller can call each function without an expression.
- There is no `ContextFunc`. The caller gives the variables for the bodies to `with`, when it evaluates an expression. A body can always call the functions that are declared with it, and those in the set that `with` adds them to. In Go, a body can call only the functions in the context from the `ContextFunc`. For another choice, implement `hcl.Functions` and use the number of the body that has the call.
- If a body calls a function twice, and the body of that function calls another one twice, and so on, as in `f1() = f0() + f0()`, the time doubles with each function. In Go, it grows by a factor of four, because Go evaluates each body twice.

#### Type expressions

- The names of attributes are in NFC, also in the default values. In Go, the defaults keep the name from the source. If that name is not in NFC and the value has the attribute, Go chooses the value or the default at random.
- `cty.Defaults` and `cty.TypeBuilder` are in `cty`. A program that makes defaults itself uses the builder, which converts each default value to its type. In Go, a program fills the struct `Defaults` with any values.
- A default value can have marks if a program gives it. Go panics when such defaults apply.
- `hcl.ext.type_text` gives the name of a capsule type. `TypeString` panics in Go. In both, the text does not say which attributes are optional.
- If default values contain elements with defaults of their own at many levels, such as `[{}, {}]`, the result can double with each level. This is the same in Go.
- A value that stands for a type is a capsule with a number, from the table `hcl.ext.TypeValues` of the caller. Two such values are equal if their types are, with their optional attributes.

#### `try`, `can` and `convert`

- `hcl.ext.WithFunctions` adds the functions to those of a caller, which chooses their names. In Go, they are values of the type `function.Function`.
- If the type in a call of `convert` has an error, only the errors of the type are in the result. If the value has errors too, only those of the value are. Go gives both.
- `try` and `can` look at each part of a result to find something unknown. If each of many nested calls adds a level to the value, the time grows with the square of the number of calls, as for all functions.

#### Dynamic blocks

- `hcl.ext.expand` is `dynblock.Expand`, but it takes no context. The values of `for_each` and `labels` come from the context and the functions that the caller gives to the decoder, so they are the same for the whole decode. A decoder that is not a specification reads the bodies with `hcl.Reading`, and evaluates the attributes with `Reading.context`. In another context, an attribute that uses an iterator gives the error "Missing iterators".
- The rest of a partial read does not repeat the errors for blocks of the types that the read took, and it does not have the attributes that the read took. Go gives both again. This is a fix of `swift-hcl`.
- A dynamic block of a type that the schema does not name gives an error that suggests a similar type, as a static block does. Go gives no suggestion. This is a fix of `swift-hcl`.
- `hcl.ext.expand_with` takes one check of the collections, a type with the trait `ForEachCheck`. The check does not get the context.
- No diagnostic has the contents of a marked collection. The iterator values have no marks, as in Go, but diagnostics hide them, and also the labels that come from them. Go shows them.
- To read several files, expand each body and merge the results. If you expand a merged body and read it in parts, blocks that the first read left can come in another order than the files.
- `dynamic_variables` is `VariablesHCLDec`, and `ExpandVariablesHCLDec` with `ExpansionOnly`. `variables_in_blocks` is for `WalkVariables` and `WalkExpandVariables`. It asks the caller for the schema of each body. The list also has the variables of a block that `Spec.block_attributes` reads. Go leaves them out, so a decode with only the listed variables fails.
- A struct or a caller can keep a body or an expression from a dynamic block for later. It then needs the iterators of the read that gave it. So use `hcl.decode_in` or `Spec.decode_in` with one `Reading` for all of these. With another reading that has other values, the result is the error "Missing iterators". In Go, the body has its context.
- An expansion of an expansion has the marks of the inner one, is unknown if the inner one is, and also hides its labels. In Go, the outer expansion loses the marks of a block and does not tell that it is unknown.
- Each element gets a copy of the content, and each iterator has a copy of its element. In Go, the elements share them.

#### Transforms of bodies

- `transform_bodies` is `transform.Deep`. For `transform.Shallow`, call the transformer. A `TransformerPair` is a `transform.Chain` of two.
- A transformer gives a body of the type that it takes. For the bodies with diagnostics of Go, use the type `Reported`: `Reported.invalid` is `NewErrorBody`, and `Reported.report` is `BodyWithDiagnostics`.
- A transformed body tells that it is unknown, and gives its marks. In Go, a transform hides this, so an unknown dynamic block gives one block with unknown attributes.

### `hclfmt`

- The options are those of `swift-hcl`. `--write` is `-w` in Go. `--list` takes the place of `-require-no-change`, but it prints only the names and exits with status 3. In Go, that option prints the text too and exits with status 1. There is no `-version`.
- The command always looks for syntax errors, as Go does with `-check`. `--skip-check` turns this off.
- `--help` prints to standard output and exits with status 0. Go exits with status 2. As in Go, an unknown option gives status 2, and other problems give status 1.
- `--write` replaces the file with a new one, so the command must be able to make a file in the directory. Another hard link to the old file keeps the old text, and the new file has none of the extended attributes of the old one. Go writes into the old file, and can leave a part of it if it stops in the middle.
- `--write` refuses to replace a pipe or a device. If its text is in the canonical layout already, there is nothing to replace and no error.

## License

The license is the Mozilla Public License, version 2.0. See [LICENSE](LICENSE). Some code is derived from other projects. See [NOTICE](NOTICE).

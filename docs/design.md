# Design of the HCL and cty port

This document records the decisions for the port of HCL and cty to Blood, and the reason for each one. cty is the type system that HCL uses.

## Goal

The goal is a complete public library with the features of `swift-hcl`.

The port leaves out these features of `swift-hcl`:

- `HCLTest`, the mock bodies and expressions.
- `HCLDiagnosticExtra`, the details that an application can put in a diagnostic. In Go, this is `Diagnostic.Extra`. Blood has no type that can hold data of any type, so `Diagnostic` and all functions that give diagnostics would need a type parameter for the details. An application can keep its details next to the diagnostics. The details that the evaluator itself gives, about function calls, are in `Diagnostic.call`.
- Heredocs in generated source. `swift-hcl` can write a string with several lines as a heredoc. `hcl.write` writes the same text as Go, a quoted string with escapes.

Go defines the behavior. The reference versions are HCL v2.26.0 (commit `94e232b58b12531a80299e3aa7566f345e17c21b`) and `go-cty` v1.19.0. `swift-hcl` is the guide to structure. The port keeps the fixes that `swift-hcl` makes to Go bugs, and its rule that an invalid operation gives an error and not a panic. It does not keep differences that exist only because of Swift.

## Packages

The repository is a workspace. The compiler is pinned to 0.0.22.

| Package       | Contents                                             | Dependencies beyond `std` |
| ------------- | ---------------------------------------------------- | ------------------------- |
| `cty`         | Types, values, conversions, functions, and JSON      | None                      |
| `cty.stdlib`  | The cty standard library functions                   | `cty`, `regex`            |
| `cty.msgpack` | MessagePack encoding                                 | `cty`, `msgpack`          |
| `hcl`         | Native syntax, JSON syntax, diagnostics, decoding    | `cty`                     |
| `hcl.file`    | Reads a file and selects the parser by extension     | `cty`, `hcl`              |
| `hcl.write`   | Generates, edits, and formats native syntax          | `cty`, `hcl`              |
| `hcl.ext`     | Type expressions, dynamic blocks, `try`, `userfunc`  | `cty`, `hcl`              |
| `hclfmt`      | The formatting command                               | `hcl`, `hcl.write`        |

These packages are only for tests: `depth` for deep input, `cycles` for functions that call themselves, `fuzz` for changed copies of real files, `examples` for the code in the README, and `programs` for the values and types in the test data.

Only `hcl.file` and `hclfmt` use the file system. The other packages declare `caps: []` and take bytes. No package uses foreign code. Tests can use `verify`.

All the libraries build for WebAssembly (WASI). `fuzz/wasm.sh` builds a program that uses each of them, and runs it. A program there has no files, so it cannot use the functions of `hcl.file` that open one, or `hclfmt`.

## Decisions

### Functions

Blood cannot store a function in a value. The caller implements a `Functions` trait, and the evaluator is generic over it. A wrapper type adds functions to another set. The standard library is one implementation.

The trait `hcl.Functions` has four methods: the signature of a function, the names for suggestions, the call, and the body with a number. The call gives one of these answers:

- A value.
- The number of a body. The evaluator checks the arguments with the rules of the signature, gives the parameters to the body as variables, and runs it.
- The number of an argument to evaluate, perhaps with more variables. The evaluator then calls the function again with the result. The answer hands the state of the call back, so nothing needs a second evaluation. `try` and `can` use this.
- A failure, with other diagnostics as its causes.
- The diagnostics of an argument that is not evaluated and has the wrong form, such as a type expression. They have the source of the problem, so nothing goes around them.

A parameter with the type `hcl.expression_type()` takes an expression that is not evaluated. The function reads it through the place of the call. The methods also get the number of the body that has the call, so a body can have other functions than the expression that uses it.

The functions that a configuration declares in blocks are a wrapper too, `hcl.ext.WithDeclared`. Its bodies have the first numbers, and those of the functions in it come after them. So a caller can put wrappers with bodies in each other. The functions in a wrapper do not see those around it: what a function does depends only on where it is declared.

The evaluator does not keep the result of a body for another call with equal arguments. That would only help for calls with equal arguments and without errors, and it would have to keep all the arguments and results, which can be large.

`hcl.OnValues` makes this trait from any `cty.FunctionSet`.

In `cty`, each function is a type that implements the trait `Function`. It gives its signature, its return type and its result. The function `call` checks the arguments against the signature, as `Function.Call` does in Go. A type that wraps a function implements the same trait, as `Unpredictable` does.

A `FunctionSet` lists its functions in one method, which gives each name and function to a `Lookup`. The lookup uses only the function that it is for: it calls it, gets its signature, or gets the names. So a set names each function once, and a wrapper lists its own functions and then those of the set in it. The first function with a name counts. The time to find a function grows with the number of functions, but one step only compares two names.

A function can fail with the errors of the operations on values, such as `Error` and `PathError`. Each implementation must repeat the same list of errors, because Blood 0.0.22 accepts no shorter one. `call` changes them all to a `CallError`. Blood cannot catch a panic, so a function must give an error for each input that it does not accept.

### Values

A value owns its contents, and `.clone()` copies all of them. Evaluation borrows a value while it follows a chain that starts at a variable, such as `a.b.c`, and copies only the final result. A chain with another start, such as `(a ? b : c).d`, owns the value there. `Value.into_end` then takes the final result out of that value, and does not copy it. Only the type of the result is copied, and only if the chain goes into a list or map, because Blood 0.0.22 cannot take a `Type` out of a `Type` without a copy. An evaluation context borrows its parent.

A value is a type together with contents. The contents of an element hold no type, because the type of the collection gives it, as in Go. If each element held its type, a value with many levels would need space for the square of the number of levels. A borrowed element is a `ValueView`, a small pair of views: one of its type and one of its contents.

`==` on two values is the raw equality of Go. `Value.equals` is the equality of the HCL language, and it can give an unknown bool.

An unknown value can hold refinements: that it is not null, and one limit that depends on its type (a string prefix, a range of numbers or a range of lengths). `Value.refine` adds them, and `Value.range` reads them. A length never decides how much memory the program uses: a list becomes known from its length alone only up to 1024 elements.

Types and contents are enums that hold nested types and contents directly or in a `Vec`. The attributes of an object are a sorted `Vec` of names and a `Vec` of types or contents with the same indexes. A `Map` or a separate struct for an attribute is not safe: the derived `==` then uses the stack for each level.

The elements of a set are a `Vec` in the order of `go-cty`, without equal elements. For most types, that order comes from a text that `go-cty` makes for each element, and from the CRC-32 of this text. The set keeps the CRC-32 of each element to find one quickly. It also keeps the CRC-32 and the length of its own text. The CRC-32 of a joined text follows from those of its parts, so a set in a set needs no second look at its elements. Without this, a value with many levels of sets would need time for the square of the number of levels.

The hash of Go uses only ten digits of a number, and anyone can make many texts with the same CRC-32. Go compares each new element with all others that have its hash, so a small input can use much time. Here, elements that share a hash also get a key: 64 bits of the BLAKE3 hash of a text that is the same only for equal elements. The keys find an equal element, but they do not change the order. A set of paths finds its members by the same kind of key.

Go compares two sets in both directions, so its time doubles for each level of sets in sets. One direction is sufficient for sets with the same number of elements, because no two elements of a set are equal.

### Numbers

A number is a binary float with 512 bits of precision, or an infinity. The float uses `std.bigint`. The `rational` package is exact, so it gives different results from Go. For example, a simulation of the Go rounding gives false for `1.1 * 1.1 == 1.21`, and `rational` gives true. The `rational` package also has no infinity.

Blood stops the program if a shift of a `BigInt` is too large, so no operation shifts by an amount that comes from the exponent of a number. For example, `1e600000000 + 1` only uses the small number to choose the rounding.

`==` on two numbers follows `go-cty`. Two numbers that are not whole are equal if they have the same shortest decimal text. The order of two numbers uses their exact values, also as in `go-cty`.

### Default values in types

`hcl.ext` reads a type expression, but the default values of its optional attributes are in `cty`, as `cty.Defaults`. Each level of defaults needs the type of its default values, and a type with many levels must not be copied for each level. Only `cty` can see the table that gives each type a number, so only `cty` can share the types.

`cty.TypeBuilder` makes a type and its defaults from the inside to the outside, as a machine with a stack. The reader of type expressions keeps its pending work in a list and calls the builder at the end of each part. The builder also converts the default values, with the rules that it keeps for all levels.

### Syntax tree

The nodes of an expression are in one `Vec`, and a node names the nodes in it by their index. The parser adds a node after the nodes in it. Copy and release thus need no recursion, and the pending steps of the evaluator are numbers, not borrowed data.

Each group of constructs has its own files, for example `parse_operators.blood` and `evaluate_operators.blood`. The parser is one loop over the constructs that wait for an expression (`Pending`). A new construct adds a case to `Pending` and a kind of node. It also adds the nodes in this node to `children`, the steps for them to `prepare`, and its result to `apply`.

The nodes are private, so their form can change. `SyntaxNode` and `ExpressionView` are the public form: small borrowed references to a part of a tree. `ExpressionView.kind` gives an `ExpressionKind`, which has a case for each kind of node, with borrowed parts. A new kind of node adds a case to it, and a missing one does not compile. The walk through a tree uses only `children`, so it needs no change.

One function parses all binary operators. It keeps the operators that wait for a right operand in a `Vec`. An operator takes its operands when the next operator does not bind more strongly.

A part of the tree holds only its positions (a `Span`). A body and an expression hold the file name, and a function that returns a `Range` or a diagnostic adds it. Thus the file name is not copied for each node.

### Templates

The parser first reads a template as a flat list of parts: texts, interpolations and markers such as `%{ if a }`. It then removes the space that `~` and `<<-` remove, and puts the markers together. The open templates and the open directives are each in a `Vec`.

The evaluator writes the text of a template to one buffer. A template, a directive or a conditional in a template writes to the end of the same buffer. If each one gave a string to the template around it, the time would grow with the depth times the length. An unknown part or an error cuts the buffer at the known start.

A conditional in a template evaluates the text that it does not choose first, and removes it. Its marks count, as in Go.

A part of an expression is an `ExpressionView`, a borrowed expression and the index of a node. The functions that read the structure of a literal give such parts. A copy of a part at each level would need time for the square of the number of levels.

### Loops

A `for` expression does not make a child context for each element, because a context borrows its parent and the evaluator cannot keep a list of such contexts. The evaluator has one `Scope` with the variables of all open loops and function bodies. It looks for a name there first, and then in the context of the caller. In the body of a function, the variables of its callers do not count. A `for` directive in a template uses the same scope.

A mark can mean that a value is a secret. A loop and a function take the marks off the collection or the arguments, so the variables that they add no longer have them. The `Scope` therefore knows which variables are hidden, and a diagnostic says only that they are marked. All variables that are added in a hidden loop or body are hidden too, because an expression such as `[x]` gives the element again. A search for the variables that a collection uses would miss such cases or need much time.

The text of an error can have contents of a value too: a name from a marked key, or an argument that a function quotes. The type of a value can keep such a name after the marks are gone. Only `hcl/secrets.blood` makes text of such errors and names. It looks at the variables that the expression uses, and not at the values, which can be gone. A new diagnostic about a value must use these functions. An extension uses the public one, `hcl.conversion_reason`. A test looks for text of errors in all the other files of `hcl`, `hcl.ext`, `hcl.file` and `hcl.write`, and lists each exception with its reason.

In Go, the element of a splat is in the syntax tree, and the evaluation changes it. Here, the syntax tree has a node that stands for the element, and the evaluator keeps the value.

### Bodies

Each kind of body implements the trait `AnyBody`: the native syntax, the JSON syntax, merged bodies, and dynamic blocks. The trait reads a body with a schema. An attribute always holds an `Expression`, so a new syntax adds kinds of nodes and not a new type of expression.

A read takes ownership of the body and gives its parts back: the content, and a body with the rest. Go borrows the body and keeps a list of hidden names. Blood 0.0.22 cannot keep a value that has both borrowed and owned data in a `Vec`, so a borrowed body with such a list could not wait in a list of pending work. A caller that needs the body again clones it.

The body of a block has the same type as the body around it. A decoder thus keeps all the bodies that it did not read yet in one `Vec`, and needs no recursion. A body that is made from bodies of different syntaxes needs an enum that implements the trait.

A dynamic block needs the value of its collection before the body can give its blocks. In Go, the body keeps the context. Here, it cannot, for the same reason as above. A trait method of Blood 0.0.22 also cannot be generic, so a read cannot take the functions of the caller. Thus a body asks: `AnyBody.prepare` gives expressions, and `Reading` calls it again with their values until there are no more questions. Then `Reading` calls the read. A body without questions needs no code for this, and a body that contains another one passes the call on.

The iterators of dynamic blocks are in one table, `Iterators`, which the `Reading` owns. Each one knows the one around it. When a body gives an attribute, the table finds the iterators that the expression uses, and puts only their places into the expression. So a body with 1,000,000 levels has no copies of the scopes, and the evaluator finds an iterator without a search. The table remembers the place of the last search. The decoder reads a body and all the bodies in it before the next one, so the way from one place to the next is short.

A caller can keep a body or an expression, and use it after the read. It is of use only with the table that gave it. So each scope has a digest of its iterators and of those around it, and a table finds out if a scope is from another one. `Value.digest` covers the type, the marks and all of the contents with 256 bits of BLAKE3. An evaluation with the wrong table gives an error, and does not use the wrong iterator.

The table cannot compare the contents themselves. A kept body needs all iterators around it, and a copy of them in each body takes a time that is quadratic in the depth. A number for each `Reading` is not possible either: Blood 0.0.22 has no global counter and no hidden reference counts, a memory address can come again, and random bytes need the service `std.sys.Random` in each decode. `decode_in` and `Spec.decode_in` take the `Reading` of the caller, so that a later decode has the table.

### JSON syntax

The parser of the JSON syntax makes a tree of JSON values. It is not the parser of `cty`, because it goes on after an error and knows the source of each value. A `JsonBody` owns its part of that tree. Only a schema decides whether a property is an attribute or blocks, so a read takes members out of the tree, and the rest is the tree without them.

A value that becomes an attribute becomes nodes of an `Expression`. A string can be three things: a template for an evaluation, a traversal for `to_traversal`, and a call for `to_call`. The template and the call are in the same tree as the string, because the static analysis lends parts of that tree. The traversal is parsed for each question, because it is short and an owned result. The errors of a template are in the expression, and an evaluation reports them, as in Go.

In Go, an evaluation without a context reads a string as text. A context here always exists, so `EvalContext.literal` has that meaning.

### Elements of one type

A `Value` owns its type, and a list has the type of its elements only once. Code that takes the elements out as values thus copies the type for each one, and a short list with a large type can need much memory. The operations in `cty/elements.blood`, such as `Value.pick` and `Value.join_lists`, work on all the elements and copy the type once. The functions of `cty.stdlib` use them. The elements of a tuple and the attributes of an object need a type for each one, so a function that makes a tuple from a list has a limit for the size of these types.

### Capsules and marks

A capsule holds a type name and a `u64`. The number is an index into a table that the caller owns. A mark is a string.

Two capsule types are equal if their names are. In Go and `swift-hcl`, a capsule type can also have its own operations. Here they would need stored functions, so `cty` has none of them. A caller gets the same effects in other ways:

| Operation of a capsule type | Here |
| --- | --- |
| Equality | Two capsules are equal if their types and numbers are. A caller that wants data to be equal by its contents gives equal data one number. |
| Hash key for sets | Not necessary. The number is the key. |
| Conversion to and from other types | None. A function of the caller can take a capsule or give one that has a number already, and `Value.transform` replaces capsules at any depth. |
| Text for people | `Type.name` gives the name of the type. The caller has the data. |
| Extension data | The name of the type identifies it. |

A function only borrows its table, so it cannot add data to the table. It can still give a capsule for new data if the number says what the data is. The functions for bytes in `cty.stdlib` do this. A `BufferTable` gives a buffer of `n` bytes `(n + 1)²` numbers, one for each offset and length, so a part of a buffer has a number before a function asks for it. A table that functions can change would need a lock or a cell in each value of the caller, and the number of a result would depend on the order of the calls.

A borrowed value is only a reference, so it cannot hold marks that come from both a collection and its key. A read of an element therefore adds these marks to a set that the caller passes, and the caller puts them on the final result. The compiler rejects a read without such a set, so a caller always sees that there can be marks. A borrowed value that owns its marks does not work: Blood 0.0.22 cannot put it in a `Vec`, and an evaluator without recursion needs that.

### Decoding

There are two ways to decode: `@derive(hcl.Decode)` for structs, and specifications that a program builds at run time. Both use one decoder.

The decoder works on any `AnyBody`, and has two parts:

1. `read_all_bodies` reads a body and all the bodies in it. A `BodyPlan` gives the schema for one body, and names the plans for the blocks in it by their index. So the plan of a struct that contains itself can name itself. The result is a flat list, where a body comes before the bodies in it. This part does not know what a specification is, and `@derive(hcl.Decode)` uses it too.
2. A loop from the last body to the first one makes the values. So the results of the blocks are ready before the body that contains them.

For `@derive(hcl.Decode)`, each struct type has one plan. For a decode, the derive writes three functions for a type: one gives its name, one adds its fields to a plan, and one makes the struct from a body that was read. The trait is not generic, because Blood 0.0.22 cannot derive a generic trait. So a function of the trait does not know the kind of the body or the functions of the caller. The decoder thus evaluates all attributes and converts them to their types before the first struct. A field cannot have a body as its value for the same reason, so it holds the number of one.

The attributes of a struct convert with the trait `cty.Convertible`, which works in both directions. It has a derive too, for objects.

The same trait also encodes, because a derive sees only the attributes of its own trait. So one description of the fields serves both directions. One more function adds the fields of a struct to the current body of an encoder, and another one lends the blocks of the same type. `hcl.encode` keeps those blocks in a list, so its depth does not follow the depth of the struct. Its result is a flat list of bodies with `cty` values. The package `hcl` thus does not need to know `hcl.write`, which makes the source from that list. It makes the tokens of all values before it changes the file, so an error changes nothing.

A field for the rest of a body writes what it holds if that is values. The other kinds, such as a body or an expression, have no text that is sure to be right in another file, so they write nothing.

A test cannot hold code that the compiler refuses. The script `refusals/run.sh` thus compiles wrong uses of the two derives, and compares the messages. It also makes sure that a package cannot use `hcl.file` without the permission `.Fs`.

A specification is a flat table of nodes, as an expression is. A node names the nodes in it by their index. A function that puts one specification into another adds a node to the same table. If several specifications become one, the largest table stays where it is, so deep nesting costs no more than flat text.

A value of Blood cannot keep a function. So a specification has the names of functions, and the trait `SpecActions` runs them.

A body can say that its contents are unknown, or give marks for its value. These are methods of `AnyBody` with a default. In Go, they are the interfaces `UnknownBody` and `MarkedBody`. The dynamic blocks need them.

### Files

A body of the native syntax and one of the JSON syntax have different types. The extension of a file is known only at run time, so `hcl.file` joins both in one enum, `FileBody`, which is an `AnyBody` too. Only the body that a caller holds is in the enum. The blocks in it get the enum when a read gives them, so a decode does not change the whole tree first.

A decode takes the body apart, but the text of a diagnostic needs the contents of the file. So a decode with diagnostics parses the source a second time. Without diagnostics, it costs nothing more.

### Diagnostics

Parsing and evaluation return a value together with diagnostics (errors and warnings about the configuration). A `.get()` call fails with the diagnostics if there is an error. Errors and source ranges match Go. The text of a message does not have to match.

A diagnostic of an evaluation owns the source range of its expression and a summary of each variable in it. It does not borrow the context, so a caller can keep it. The evaluation makes the summary at once, because only then are the variables of a `for` expression known. The summary never holds the contents of a marked value, which can be a secret.

An operator can drop the diagnostics of an operand, and most operators add those of both. The evaluator thus keeps a list of diagnostics as a number that stands for two other lists. If it copied the lists, a long chain of operators would need time for the square of its length.

The text of a diagnostic comes from that summary and from a `SourceFile`, which owns the bytes of a file and an index of its lines and top-level blocks. A caller makes it once for each file. Without the index, each diagnostic would need time for the size of the file. The causes of a diagnostic can be as deep as the source, and all of them can be on one long line. Thus the writer keeps them in a list, and limits the source that they show together.

### Loops in the conditions of loops

As in Go, a `for` expression evaluates its condition once without an element, to find errors that do not depend on one, and then for each element. A splat evaluates the keys after it for each element. If such a part contains another loop with such a part, and so on, a direct evaluation needs time that doubles for each level.

The evaluator thus keeps the result of the first loop in such a part. A number stands for each element of a loop. The key of a result is the node and the numbers of the elements whose variables the node uses. A search of the tree finds these variables before the first such loop, in time that is proportional to the number of nodes. A loop that uses the variables of more than 16 other loops does not keep its result, so a key has a fixed largest size. The evaluator drops all kept results after the outermost loop.

The kept results belong to one expression. If a function has a body, the evaluator starts without results for each call of it, and has those of the caller again after the call. The parameters thus do not need a number. A function can also add variables for the evaluation of an argument, and the search of the tree does not find their names. Each set of such variables has a number, which is in the keys of all results in that argument.

The diagnostics of a kept result can occur again. A function such as `try` thus gets copies of them.

A new kind of loop takes its numbers from `element_numbers` and gives them to `enter_loop`. If it evaluates a part more than once, it also needs a case in `repeated_part`.

### No stack overflow

No input can overflow the stack, at any size of file or depth of nesting. Memory is the only limit.

Code that follows the nesting of its input must not call itself, directly or through other functions. It keeps its pending work in a `Vec` on the heap. This rule covers every operation: parsing, evaluation, conversion, comparison, hashing, JSON, formatting, and decoding. There is no nesting limit, because a limit is safe only if the size of the stack is known.

A function in a configuration does not call the evaluator. It gives back a value, or the number of a body for the evaluator to run. The evaluator permits 1,000 active bodies, because a function that calls itself never ends, and each active call can hold a copy of a large value. More of them end the whole evaluation with one diagnostic. A function such as `try` cannot catch it: if each level tried two calls, the evaluation would need 2^1,000 of them. Calls in the arguments of other calls do not count.

A struct that contains itself is a special case for `@derive(hcl.Decode)`. If it contains itself directly, as `Vec<Self>` or `Option<Box<Self>>` blocks, it decodes without recursion. The decoder lists the bodies of this type, and makes the structs from the last one to the first one. A finished struct waits in a `Vec` until the body around it needs it. For a block of another type, the decoder calls itself, but only as many times as there are types in the program.

A cycle through several types has no such limit. The decoder would need one list with structs of different types, and Blood has no type for that. So the derive refuses each other way in which a struct contains itself, with a message that names the field. `cty.Convertible` refuses each struct that contains itself, because the type of its value is infinite.

The automatic release and `.clone()` of a value do not use the stack for each level. The derived `==` and `Show` do, so do not derive `Eq` or `Show` for a struct that contains itself.

A struct cannot hold the marks of a body, and cannot be unknown. So a body with marks or an unknown body gives an error, as such a value of an attribute does. Only the outermost of such bodies has the error.

The rule also covers dependencies. The tree decoder of `msgpack` is recursive, so `cty.msgpack` uses its streaming reader. The parser of `regex` is recursive too, but it refuses groups that nest more than about 30 deep. `cty.stdlib` reads each pattern itself without recursion, and gives `regex` a pattern without the groups that change nothing.

Each stage adds a test that runs its operations on input with 1,000,000 levels and a 512 KiB stack. The compiler itself needs more stack than that, so these tests are not `test` blocks. They are the programs in `depth`, and `depth/run.sh` builds and runs them. Each area has its own file.

`cycles/run.sh` finds each function that calls itself, directly or through others, in the code that the compiler makes for these programs. So it also sees what a derive, a generic type and a dependency add. [known.txt](../cycles/known.txt) lists the ones that are safe, with the reason, and any other one is an error. Add to this list only a function whose depth does not come from the input.

### Text

`cty` contains generated tables for NFC (the standard composed form of Unicode text). The tables have the Unicode version of the Go package that `go-cty` uses, which is 15.0.0. As in that package, a sequence of more than 30 combining characters gets a `U+034F` after each 30. `cty` also has tables of Unicode 17.0.0 for grapheme clusters, the characters that a reader sees. `hcl` uses them to count the characters in a column, and has the identifier tables of Go HCL. The text of a string in a set uses a table of the characters that Go prints without an escape, also from Unicode 17.0.0. `cty.stdlib` has tables for upper, lower and title case, from Unicode 17.0.0 too. The standard library of Blood has a different version of Unicode from Go. Invalid UTF-8 in a string becomes `U+FFFD`, because a Blood `str` holds valid UTF-8. Go keeps the raw bytes.

### Regular expressions

The syntax of `regex` is not that of Go. For example, `\d` matches all digits of Unicode, and `[a&&b]` is the intersection of two sets. Other patterns are valid in only one of the two. A wrong match without an error is the worst result, so `cty.stdlib` does not pass a pattern on. It parses the pattern as Go does, with the flags, the classes and the errors of Go. Then it writes a new pattern from a few simple parts: characters, sets as ranges, groups, `|`, repeats and tests for a place. The classes come from tables of Unicode 17.0.0.

The two packages also treat one kind of repeat in different ways: `x*`, if `x` can match without a character. [pattern.blood](../cty/stdlib/pattern.blood) explains how the new pattern gives the result of Go.

### Editing

An `hcl.write` file owns all of its nodes. The caller holds small ID handles and edits through the file. A handle of a removed node gives an error.

The nodes are in one list, and each one has the numbers of its parent, its neighbors and its first and last child. The number of a removed node is never used again, so an old handle cannot find a new node. Only a node without children has tokens. A token is a place in one text, which starts with the source, and new bytes go to its end. So the bytes that no edit touches stay the same.

Two indexes find an attribute or an item by its name, and the first block by its type and labels. Each edit updates them, so its time does not grow with the size of the file.

A new expression is a small tree of its own. An edit moves its nodes into the file.

The source of a value never has the contents of a value with marks. A mark can mean a secret, so only the caller can decide to write it, and takes the marks off first. The text of a value is the one that Go writes, but only if it gives the same value again.

A token of `hcl.write` owns its bytes and holds the number of spaces before it, because an edit makes the positions in the source wrong. The formatter works on a list of these tokens, and changes only the spaces.

### License

The license is MPL-2.0, as in `swift-hcl`. A `NOTICE` file carries the notices of the projects that the code is derived from.
## Proof of parity

1. The HCL specsuite.
2. Tests ported from Swift and Go.
3. Result files that a small Go program generates. The files are in the repository, so only a new generation needs Go.
4. Property tests of the parsers. The package `fuzz` changes real files at random and gives them to each parser and decoder. A wrong result is, for example, a value that does not come back from its JSON, or an edited file with a syntax error. `blood test` runs some hundred cases of each, and `fuzz/run.sh` runs as many as you want.

Tests run locally for now. GitHub Actions comes later. The README lists each difference from Go when the code for it arrives.

## Stages

0. A prototype of the function trait and value ownership. It is no longer in the repository.
1. The `cty` core with JSON.
2. `hcl` native syntax, evaluation, and diagnostics.
3. Typed decoding, `hcl.file`, and HCL JSON syntax.
4. `cty.stdlib`.
5. `hcl.write` and `hclfmt`.
6. `hcl.ext` and `cty.msgpack`.

The work happens on `main`, in small commits. The tickets are in `.scratch/blood-hcl/issues`. A ticket can start when all the tickets that block it are done.

## Limits of the compiler

Blood 0.0.22 has two limits that affect this design:

- The compiler cannot generate code for a `Vec` of an enum that holds both borrowed and owned data. `blood check` accepts it, but the build fails. Pending steps therefore hold only borrowed data and numbers.
- The compiler rejects some calls that pass a name borrowed from a pending step. A copy of the name solves this.

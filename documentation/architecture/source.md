# Source compilation

`Compile(name, source)` produces an immutable `Program`, without creating a state or allocating Lua objects.
`State.Load(program)` materializes constants and supplies a fresh global environment table. To provide host
functions or shared globals, use `State.LoadWithEnvironment(program, environment)` with a state-owned value.
The entry function is `loaded.Function(0)`. Call it through the existing `State.Call` API.

```go
program, err := lua.Compile("sum.lua", `
    local total, index = 0, 0
    while index < 10 do
        total = total + index
        index = index + 1
    end
    return total
`)
if err != nil {
    return err
}
state := lua.NewState()
defer state.Close()
loaded, err := state.Load(program)
if err != nil {
    return err
}
defer loaded.Close()
entry, err := loaded.Function(0)
if err != nil {
    return err
}
results, err := state.Call(entry, nil, nil) // one integer result: 45
```

Object results remain borrowed. Retain a returned closure or table before a later collection. A retained closure
survives releasing its `LoadedProgram`; it keeps its loaded code/constants and captured values alive. Independent
closures from the same program can be reclaimed independently. `LoadedProgram.Function` rejects nested functions
that require captures: execute their enclosing function to create those closures.

## What a script can reach

A script reaches exactly what its host lists when it makes the script's environment, and nothing is there by
default:

```go
environment, err := state.NewEnvironment(
    lua.Base.Only("assert", "error", "ipairs", "pairs", "pcall", "select", "tostring", "type"),
    library.String.Without("rep"),
    library.Table,
    library.Math,
    lua.NewLibrary("host", func(state *lua.State, members lua.Value) error {
        return state.SetFunctions(members, map[string]lua.HostFunction{"log": log})
    }),
)
loaded, err := state.LoadWithEnvironment(program, environment)
```

A `lua.Library` is a value: `lua.Base`, `lua.Coroutine`, `lua.Debug` and `lua.Package`, those of package
`library`, and whatever a host describes with `lua.NewLibrary`. Two of them, `library.IO` and `library.OS`, are
made from what the host lets a script reach of the machine; see [the io and os libraries](io-os-libraries.md).
`lua.Debug` lets a script read and change what it is otherwise kept from, so a host that does not trust a script
leaves it out. The list is read as written:

- **A library not listed is not there.** Neither is anything else: the environment starts empty.
- **`Only` keeps the members named and `Without` leaves the members named out.** Leaving `load` out of the base
  library leaves a script no way to compile text. Leaving `rep` out of the string library removes the method
  `s:rep` with it, because the library's table is where string methods are found.
- **A name the library does not have is an error**, so a misspelt name cannot leave a script holding what the
  host meant to withhold.
- **A host's own functions are a library like any other.** With an empty name its members are globals, and a
  library listed later replaces a global of the same name, as a host does for `print` or `collectgarbage`.
  `State.SetOutput` redirects the base library's own `print`.
- **Every environment is apart from every other.** Each has library tables and functions of its own, so a script
  that changes `math.floor` changes it for itself. `load` compiles into the environment its library went into.

The environment is an ordinary table, which the host can go on to edit with `State.Get` and `State.Set`.

### Modules

`lua.Package(read)` is the package library: `require`, `loadfile`, `dofile` and the table `package`. A state
reads no files, so `read` is how the host lets a file of Lua be found. `loadfile` and `dofile` ask it for the
name they are given. `require` makes file names of a module's name with `package.path`, as C Lua does, and asks
`read` for each until one exists:

```go
modules := lua.Package(os.ReadFile)                                    // files beside the program
embedded := lua.Package(func(name string) ([]byte, error) {            // or files built into it
    return fs.ReadFile(scripts, strings.TrimPrefix(name, "./"))
})
```

The path is `./?.lua;./?/init.lua` until a host or a script sets another. With a nil `read`, `require` finds
only what `package.preload` and `package.loaded` hold, which is where a host puts modules of its own. The
libraries an environment is made with are in `package.loaded`, so `require("string")` returns the table.
Compiling a module is charged to the instruction budget as `load` charges it. There are no C modules:
`package.cpath` is searched, so that a module not found is reported with the names the reference lists, and a
file found there is an error. A file's first line is skipped when it begins with `#`, and the chunk `dofile`
runs can yield.

Two things are per state and not per environment. A string has the methods and arithmetic of the string library
opened last, in every environment of the state: a script that must have none needs a state in which the library
was never opened, and a host that runs scripts apart in one state closes the metatable strings share by setting
its `__metatable` field, which `State.Metatable` of any string reaches. And the limits on instructions, call
depth and memory are the state's. `library/environment_test.go` builds such an environment and checks what a
script in it can reach.

## Compiler boundaries

The syntax package handles bytes, tokens, source positions, and a bounded syntax tree. It does not import the
runtime. The internal compiler resolves lexical names/captures and emits register instructions, then calls the
internal constructor for independent bytecode verification. Line/column pairs occupy 8 bytes per instruction;
the source name is stored once per routine. Syntax and
runtime errors carry the source name, line, and byte column; wrapped runtime errors preserve `errors.Is` identity.

The parser scans on demand. It keeps the current token, one lookahead token and the previous token's
start position and final line. A rule that needs an opening token after parsing a body keeps a copy.
For `global <const>`, the parser reads the attribute once. It then applies it to `*` or passes it to the
name list. The lexer counts lines in long comments without building a string from their contents.

Locals occupy stable registers within their scope. Temporary registers are reused after expressions/statements,
and scope exit releases local registers. Capture descriptors distinguish an enclosing local from an enclosing
upvalue. Only captured locals get shared cells. An assignment computes all its values before it writes, and reads
what it stores into as late as the reference does: a local that is the table or the key is read where it lives
when the store is made, and so is the environment of a global and an upvalue indexed by a constant name. So in
`t[1] = f()` a call that assigns to `t` decides which table gets the value. Only a variable that a later target of
the same assignment assigns, as in `t[i], t = 1, 2`, is copied first. A single local assignment writes directly
to its destination after evaluating its inputs. Calls, constructors, and short-circuit expressions use separate
temporary storage until their result is complete. Runtime result instructions publish only on success,
preserving captured locals after an error.
Calls receive an explicit required result count, or an open result request.
Parentheses force a single result. Only the final expression expands in calls, returns, and table list fields.

Global names resolve through lexical `_ENV`, including local shadowing and captured environments. The source
entry has one environment upvalue. No global functions, standard libraries, or metatables are installed implicitly.
List `lua.Base` in `State.NewEnvironment` to give a script the [base library](core-language.md#base-library).
Host callbacks use `CallContext.Call` for controlled reentry. Escaping Lua failures own a root; see
[error values and ownership](continuations.md#error-values-and-ownership) before handling them in Go.

Literal constants use their own named kinds. Loading explicitly converts those literals to runtime values;
the compiler and verifier do not depend on the runtime's value-tag encoding. Verification rejects malformed
nil/boolean payloads and constants that mix text with a scalar payload.

The compiler currently prioritizes transparent code generation. Local operands can refer directly to their
registers; other operands are materialized when needed. The operand an instruction evaluates first is computed
in the register its result goes to, unless that is a local's, so a chain such as `a + b + c + d` or `a.b.c.d`
takes one register however long it is. Single fixed returns can read an operand register directly.
Small literal right operands use direct constant-pool indices for addition and table lookup. Comparison branches
combine comparison and control flow, with a second word for the full branch displacement. Constant indices above
255 fall back to ordinary register operands, preserving the full 65,536-entry constant pool.
While loops test at the bottom with an initial jump to the test, giving the numeric workload three dispatched
instructions per iteration. There is no loop-constant scan, persistent hoisting window, or compilation retry.
Token kinds, operators, literal kinds and attributes are enumerations. The parser finds how a token binds, and
the compiler the instruction an operator compiles to, by indexing a table with them.

Differential cases verify C Lua's observable behavior when a call mutates a local used elsewhere in an expression,
and when a closure observes a local after failed assignment. The compiler does not have a general optimizing
intermediate representation or a register-allocation pass across control-flow blocks.
Source benchmarks intentionally measure the emitted instructions rather than substituting hand-written bytecode.

## Table constructors

A constructor makes its table with room for the list items and the fields with keys it writes out, as many as
the sixteen bits of the instruction say (32,767 list items, or 255 with up to 127 keys), evaluates the list
items into consecutive registers, and stores them with one instruction, straight into the array part when the
table has the room: `SetList` for fifty at a time and for those left when the
brace closes, as in the reference, and `SetListAll` when the list ends in a call or `...`, whose values follow
the items that wait. The register below the items holds the key of the first, and the instruction moves it on,
so a list of any length needs no constant for a key: a list of more than 65,536 items did not compile while
each item had one, nor did a list of more than 255 that ended in a call.

The instruction clears the registers it stored from. An item left in a register that nothing reads again
would keep alive what only a weak table still refers to. A field with a key is stored as it is read, above
the items that wait.

Storing at the brace is also what the reference's lines require: a hook is given the lines of a constructor
spread over several, the closing brace among them, as C Lua gives them.

## Concatenation

A chain of concatenations, `a .. b .. c`, is one instruction, as in the reference. Each value is copied to
the next of a run of registers, and `ConcatenateRun` joins the run from the right: every stretch of strings
and numbers at once, into one new string, where an instruction for each operator made a string for each
pair. Two values written on one line keep the older instruction, `Concatenate`, which joins them where they
stand and copies nothing. Parentheses on the right change nothing, `a .. (b .. c)` is the same chain; on the
left they make a value, as in the reference.

**The instruction can stop part of the way and go on.** A value that is neither a string nor a number is
left, with the value before it, to the `__concat` handler of one of them, whose result takes their place. The
handler is a frame of its own, so it may yield, and several may run in one chain. Room for a result may only
be found by a collection, and a finalizer may be due first. Each time the instruction runs again from its
beginning, and must know how far it got. The values left are always the first so many, so their count is all
there is to know: it is kept in the register of the last operand, which holds nothing once any two values have
become one, and the frame is marked as having a concatenation part of the way. A hook is not told of the
instruction twice. While a handler runs the frame waits as it does for a comparison's handler, so that the
function a call returns through has no case more: with one, a method call was 16% slower in one binary of
this code; see [the measurements](../../performance/conformance.md#two-instructions-and-what-they-did-to-the-loop).

Copying the operands is also what the reference's lines require: in a concatenation of locals written over
several lines, a hook is given the line of each, as C Lua gives them. An error names the variable a value
was copied from, as before.

**A short result is built on the stack.** A string of up to 128 bytes is put together in a buffer there, with
numbers written straight into it, and looked up among the strings that exist before memory is asked for: a
string made of pieces is very often one that exists, and then nothing is allocated. A longer one is built
once, in the memory it keeps.

`concatenation_test.go` runs a chain with handlers that make garbage under 327 limits of memory and under
budgets of instructions from one up, and each run ends with the limit's error or the chain's result. Leaving
out the count, counting the handler's two values as two, and telling the hook again each make a test fail or
hang.

## Constant expressions

An arithmetic or bitwise operator applied to numbers that are written out is computed while compiling:
`2 * 3 + 1` is the constant 7, `-5` a constant and not a negation, and `t[1 + 1]` a read with a constant key.
`not` of a constant is a constant too. The rules are the reference's, so that an error says of a value what
the reference says of it:

- only numbers are computed, never a string that would convert to one, and no comparison or concatenation;
- a division or remainder by zero is left for the program, where it is an error for integers;
- an operation that would fail, such as a shift by `2.5`, is left to fail when it runs;
- a float result that is zero or not a number is left too, since a constant must not lose the sign of a zero.

**The compiler does not do the arithmetic itself.** It is handed the functions the interpreter computes with,
so a constant is by construction the value the instruction would have produced: `internal/compiler/folding.go`
decides what is computed, and `foldArithmetic` in the runtime computes it. A test compares every operator on
twenty-nine operands at the edges of both number types, written with constants and with variables, for the
same value, type and sign or the same error.

The constant stands where the expression stood, so the instruction that loads it is on the line a literal's
would be. An expression is as deep for this as for the instructions it would become, so a chain of constants
past 65,536 links is refused as any chain is.

**A `<const>` local whose value is known is a compile-time constant.** As in the reference, it is the last
variable of a `local` statement that gives each variable one value, declared `<const>`, whose value is nil, a
boolean, a number or a string once constant expressions are computed. Such a local has no register and no
instruction: its name is the value wherever it is written, in functions within too, which capture nothing for
it. A debugger does not list it, and an error about its value names no variable. `_ENV` is the one exception:
declared this way it is still a variable, since it is where globals are looked up.

One rule of naming came out of this. An error calls a key `'integer index'` only when it is an integer from 0
to 255, the keys C Lua has an instruction for; any other number is `'?'`, where every integer was named.

## Lines

C Lua compiles as it reads, and gives each instruction the line of the last token it had read when it made the
instruction. That is the line an error names and the line a hook is given, and for a statement on several lines
it is seldom the line the statement begins on. This compiler works from a tree, after the whole chunk is read,
so it reproduces the rule: the parser records the last token of every expression and statement and the token
that follows an expression, and the compiler places each instruction by them.

What an expression needs done last, a constant loaded, a variable read or a field fetched, the reference does
not when it has read the expression but when whatever uses the value asks for it. So:

- an argument is computed on the line of the comma after it, and the last on the line of the closing
  parenthesis; the call is on the line of the opening one, and a method is looked up on the line of its name;
- the left operand of an operator is computed on the operator's line, where an arithmetic instruction also is;
  a comparison is on the line its right operand ends on, and `not` likewise;
- a store is on the last line of its statement, and so is a `return`; the store a function statement makes is
  on its first;
- a condition is tested on its last line, a numeric loop is prepared on the line of its `do` and counted on the
  line of its `for`, and a generic loop calls its iterator on the line its expressions begin on;
- the jump over the branches after one of an `if` is on that branch's last line.

An instruction that is on the line its expression begins on keeps that expression's column; one that is placed
by another token has that token's. A branch that lands on a jump goes where the jump goes, as in the reference,
so the jump is no line of its own. `conformance_lines_test.go` runs a hundred statements, spread over lines in
every way, under a line hook and compares the lines with the reference's.

Three things about a generic loop are the reference's too, and no difference in the lines of a hook is now
known:

- **Entering the loop does not give the line of its expressions again.** The reference's instruction for
  entering goes on into the iterator's call and the test without looking for a hook. Here the call is an
  instruction of its own, and a hook is not told of it when it is reached from the jump that enters.
- **The loop's end is a line of its own.** The reference closes the loop's fourth value there whether or not
  there is one. A loop without one has an instruction there all the same, which closes nothing.
- **A break closes the fourth value where the break stands**, and goes past the loop's end, so the line of
  the end is not given for a loop that was broken out of, and an error of the value's `__close` handler is on
  the line of the break.

## Supported subset

| Area | Implemented |
| --- | --- |
| Literals | Nil, booleans, decimal/hexadecimal integers and floats, byte strings, long strings |
| Strings/comments | Quoted escapes, long delimiters, line/block comments, CR/LF normalization |
| Variables | Locals, parameters, assignments, lexical shadowing, globals through `_ENV` |
| Control flow | `if`, `do`, `while`, `repeat`, numeric and generic `for`, `break`, `goto` and labels, `return` |
| Declarations | `local` with `<const>` and `<close>`, `global` with `<const>`, `global *`, `global function` |
| Metamethods | Every event of Lua 5.5 that applies to tables, including `__close`, `__gc`, and `__tostring` |
| Functions | Named/anonymous functions, local recursion, closures, methods, tail calls |
| Results | Varargs, variable returns, adjustment/nil padding, final-call expansion |
| Tables | Constructors, array/record/keyed fields, reads/writes, final list expansion |
| Operators | Arithmetic including `^`, bitwise, comparisons, `and or not`, length, `..` |

A loop's control variable is read-only, as Lua 5.5 specifies: assigning to it is a compile error.
Unicode escapes currently accept Unicode scalar values, excluding Lua's extended
nonstandard UTF-8 range. String ordering uses byte order, without locale configuration.

Limits are 1 GiB per source input that the host compiles and 1 MiB per chunk that a script loads, 200 levels of
nesting, 256 registers, 200 locals and 255 captures per function, 65,536 routines/constants, and 255 fixed
operands for the three-operand instructions. The final expanded table-list field must start at an array index
representable by its eight-bit operand. These are implementation limits, not
claims about C Lua's limits. Execution retains the configured instruction and frame budgets.

## Validation

Our own source cases cover values and numeric types, simultaneous assignments, shadowing, captures, scope reuse,
loops, methods, environments, varargs, parenthesized calls, and expanded returns/table fields. Additional cases cover
loop constant scope, register-pressure fallback, and 600-value result lists within loops. An optional reference
test runs the same programs against C Lua 5.5, serializing scalar types and exact floating-point bit patterns.
It also compares the five source benchmark workloads and selected defined errors; error text is not compared.
It does not run the complete official Lua conformance suite.

Lifetime tests collect after releasing loaded programs, exercise shared captured tables and sibling independence,
force stack growth while a captured local is open, and verify captures surviving error cleanup. A vararg tail loop
runs 20,000 calls with a one-frame limit. Open-result tests exceed the fixed register window. Source fuzzing both
compiles and executes accepted programs under bounded instruction/frame limits, followed by collection.

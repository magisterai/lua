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

## Compiler boundaries

The syntax package handles bytes, tokens, source positions, and a bounded syntax tree. It does not import the
runtime. The internal compiler resolves lexical names/captures and emits register instructions, then calls the
internal constructor for independent bytecode verification. Line/column pairs occupy 8 bytes per instruction;
the source name is stored once per routine. Syntax and
runtime errors carry the source name, line, and byte column; wrapped runtime errors preserve `errors.Is` identity.

Locals occupy stable registers within their scope. Temporary registers are reused after expressions/statements,
and scope exit releases local registers. Capture descriptors distinguish an enclosing local from an enclosing
upvalue. Only captured locals get shared cells. Multiple assignment computes table/key addresses and all right-hand
values before writing destinations. A single local assignment writes directly to its destination after evaluating
its inputs. Calls, constructors, and short-circuit expressions use separate temporary storage until their result
is complete. Runtime result instructions publish only on success, preserving captured locals after an error.
Calls receive an explicit required result count, or an open result request.
Parentheses force a single result. Only the final expression expands in calls, returns, and table list fields.

Global names resolve through lexical `_ENV`, including local shadowing and captured environments. The source
entry has one environment upvalue. No global functions, standard libraries, or metatables are installed implicitly.
Call `State.OpenBase(environment)` before loading to install the implemented base functions:
`error`, `pcall`, `next`, `pairs`, `ipairs`, `setmetatable`, `getmetatable`, `rawget`, `rawset`, `rawequal`,
and `rawlen`.
Host callbacks use `CallContext.Call` for controlled reentry. Escaping Lua failures own a root; see
[error values and ownership](continuations.md#error-values-and-ownership) before handling them in Go.

Literal constants use their own named kinds. Loading explicitly converts those literals to runtime values;
the compiler and verifier do not depend on the runtime's value-tag encoding. Verification rejects malformed
nil/boolean payloads and constants that mix text with a scalar payload.

The compiler currently prioritizes transparent code generation. Local operands can refer directly to their
registers; other operands are materialized when needed. Single fixed returns can read an operand register directly.
Small literal right operands use direct constant-pool indices for addition and table lookup. Comparison branches
combine comparison and control flow, with a second word for the full branch displacement. Constant indices above
255 fall back to ordinary register operands, preserving the full 65,536-entry constant pool.
While loops test at the bottom with an initial jump to the test, giving the numeric workload three dispatched
instructions per iteration. There is no loop-constant scan, persistent hoisting window, or compilation retry.
Operator dispatch uses switches instead of constructing maps for every expression. Parser token kinds remain
strings; changing that representation is deferred until compilation profiles justify the extra parser churn.

Differential cases verify C Lua's observable behavior when a call mutates a local used elsewhere in an expression,
and when a closure observes a local after failed assignment. The compiler does not have a general optimizing
intermediate representation, constant folding, or a register-allocation pass across control-flow blocks.
Source benchmarks intentionally measure the emitted instructions rather than substituting hand-written bytecode.

## Supported subset

| Area | Implemented |
| --- | --- |
| Literals | Nil, booleans, decimal/hexadecimal integers and floats, byte strings, long strings |
| Strings/comments | Quoted escapes, long delimiters, line/block comments, CR/LF normalization |
| Variables | Locals, parameters, assignments, lexical shadowing, globals through `_ENV` |
| Control flow | `if`/`elseif`/`else`, `do`, `while`, `repeat`/`until`, numeric and generic `for`, `break`, `return` |
| Metamethods | `__index`, `__newindex`, `__call`, arithmetic, `__unm`, `__concat`, `__len`, `__eq`, `__lt`, `__le` |
| Functions | Named/anonymous functions, local recursion, closures, methods, tail calls |
| Results | Varargs, variable returns, adjustment/nil padding, final-call expansion |
| Tables | Constructors, array/record/keyed fields, reads/writes, final list expansion |
| Operators | Numeric `+ - * / // %`, unary minus, comparisons, `and or not`, raw length, limited `..` |

Current exclusions are explicit: `global` declarations, `goto`/labels, local attributes (`const`/`close`),
exponent and bitwise operators, numeric-string coercions, the `__gc`, `__close`, and `__tostring` metamethods,
a generic loop's closing value, coroutines, userdata, libraries, and debug hooks.
A loop's control variable is read-only, as Lua 5.5 specifies: assigning to it is a compile error.
Concatenation accepts strings and integers; float formatting is intentionally rejected until its compatibility
contract is implemented. Unicode escapes currently accept Unicode scalar values, excluding Lua's extended
nonstandard UTF-8 range. String ordering uses byte order, without locale configuration.

Limits are 1 MiB per source input, 200 syntax/expression nesting levels, 256 registers/captures per function,
65,536 routines/constants, and 255 fixed operands for the three-operand instructions. The final expanded table-list
field must start at an array index representable by its eight-bit operand. These are implementation limits, not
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

# Architecture

A Go implementation of Lua 5.5 for embedding. Source is parsed to a tree, compiled to register bytecode, checked,
and run by one interpreter loop over explicit call frames. Values are sixteen bytes with no Go pointer in them;
objects live in arenas owned by a state and are freed by an incremental mark and sweep collector. What a Lua 5.5
program can expect and does not get is listed in [what is missing](../../TODO.md).

## Where to start reading

| Subject | Files |
| --- | --- |
| The embedding interface | `state.go`, `programs.go`, `calls.go`, `host_*.go`, `errors.go`, `example_test.go` |
| Values and objects | `values.go`, `arena.go`, `objects.go`, `tables.go`, `table_*.go`, `closures.go`, `userdata.go` |
| The interpreter | `execution.go` (the loop), `calls.go`, `calls_fixed.go`, `continuations.go`, `threads.go` |
| What the loop leaves to slower code | `fallbacks.go`, `metamethods.go`, `operand_errors.go`, `variables.go` |
| Numbers and operators | `numbers.go`, `arithmetic.go`, `operations.go`, `conversions.go`, `loops.go` |
| Coroutines, scopes, overflow | `coroutines.go`, `closing.go`, `stack_overflow.go`, `vararg_tables.go` |
| Memory and collection | `memory.go`, `collection.go`, `incremental.go`, `collection_*.go`, `finalizers.go` |
| The libraries | `base*.go`, `coroutine_library.go`, `debug_*.go`, `package_library.go`; package `library` for six |
| Hooks and contexts | `debug_hooks.go`, `contexts.go`, and `budget_slices.go`, which stops a thread for both |
| What a debugger reads | `debug_frames.go`, `debug_variables.go`, and `tracebacks.go`, for a host as well |
| Source to instructions | `internal/syntax`, `internal/compiler`, `internal/bytecode` |

Three ideas recur. A rule is written once: the interpreter applies a small inlined form of it and the complete
operation begins with the same call. A fast path remembers where it found something and checks before believing
it, so it is never wrong, only unhelpful. And anything that may call Lua or fail leaves the loop, which keeps
nothing alive across a call: [`fallbacks.go`](../../fallbacks.go) reads the instruction again from the frame.

The string, table, math, utf8, io and os libraries are a package of their own, `library`. They use the exported
interface of `lua` alone: the argument checks of `host_arguments.go` and the access, results, budget and held
values of `host_access.go`. What a library keeps between calls belongs to the library that was opened, not to
the state: the math library's generator, the string library's matchers. The base, coroutine and debug
libraries stay in the runtime, because protected calls, errors, collection, coroutines and the frames a
debugger reads are the interpreter's own machinery.

`internal/bytecode/operations.go` holds one table that says, for every operation, what each operand addresses,
which registers it writes and whether it calls. The verifier, the listing and the runtime's reading of an
instruction after a failure all go by that table.

## Decisions and their status

| Area | Initial decision | Status |
| --- | --- | --- |
| Execution | Register bytecode with 32-bit instructions | Implemented and tested |
| Calls | Contiguous value slots and explicit frames; tail calls reuse frames | Fixed and variable results implemented |
| Errors | Rooted Lua values and shared unwind/continuation protocol | pcall, error, and controlled host reentry |
| Closures | Shared open/closed captured-variable cells | Implemented with collection and unwind tests |
| Compiler | Syntax tree, lexical resolution, register emission | Documented source subset implemented |
| Values | 16-byte tagged values; generation-checked object handles | Implemented; layout tradeoffs measured |
| Numbers | Separate 64-bit integers and binary64 floats | Arithmetic subset and edge tests implemented |
| Tables | Dense array plus open-addressed hash; normalized numeric keys | Checked access, raw operations, and Next |
| Ownership | Shared heap and separate execution threads | Each coroutine is a thread; the host runs the main one |
| Collection | Lua reachability over ordinary Go-allocated storage | Automatic, incremental mark and sweep |
| Loops | Count-based numeric loops; iterator-call generic loops | Read-only control variable; matches C Lua 5.5 |
| Metamethods | Raw rule first; a fallback outside the instruction loop | Index, arithmetic, comparison, call |
| Limits | Instruction budget, frame limit, byte accounting | Memory released at collection only |
| Dispatch | One switch, one case per operation, frame state in locals | Shared inlined rules; exact budget pinned |
| Optimizations | Constant operands, fused branches, fixed calls, ordered captures | Validated and measured |

The root `lua` package owns runtime values, heap ownership, threads, calls, tables, and collection.
`internal/syntax` handles parsing, `internal/compiler` resolves scopes and emits code, and `internal/bytecode`
owns the instruction format, literal constants, source positions, and verifier. None of those internal packages
imports the runtime. The public Program is opaque; host code compiles source rather than constructing opcodes.
The performance tools are separate from the runtime.

## Design details

How each part works:

- Values and memory: [value representation and ownership](values.md), [table partitioning](table-partitioning.md),
  [collection and weak references](collection.md)
- Execution: [execution and bytecode](execution.md), [call continuations](continuations.md),
  [host calls in place](host-calls.md), [coroutines](coroutines.md), [stack overflow](stack-overflow.md),
  [contexts](contexts.md), [tracebacks for a host](tracebacks.md), [the `lua` command](command.md)
- Speed: [fast paths](fast-paths.md), [slot hints and float results](slot-hints.md),
  [table storage kept for reuse](table-storage.md)
- Language and libraries: [source compilation and embedding](source.md),
  [core language and base library](core-language.md), [memory limits, loops, and metamethods](language-features.md),
  [string library](string-library.md), [table and math libraries](table-math-libraries.md),
  [debug library](debug-library.md), [userdata](userdata.md), [io and os libraries](io-os-libraries.md)
- Conformance: [C Lua's test suite](official-suite.md)

Records of the reviews that shaped it, kept as they were written:

- [Initial review](review.md), [architecture review](architecture-review.md),
  [protected execution review](continuations-review.md), [interpreter loop review](interpreter-loop-review.md)
- [Performance measurements and regression checks](../../performance/README.md)

## Conformance boundaries

The language and every standard library are complete apart from the points in [what is missing](../../TODO.md).
Every run compares 2,460 chunks with the results C Lua 5.5.1 gave for them, and 77 command lines of the
[`lua` command](command.md) with what C Lua's `lua` did for them. All 27 files of
[C Lua's own suite](official-suite.md) that are run finish, three with an assertion about string identity
struck and one, the tests of the interpreter, with two tests struck.

Shared semantic fallback paths must precede specialized instructions. Metamethods, error unwinding, yield/resume,
debug observability, and `__close` must remain correct when faster paths are introduced. Coroutine state belongs
in explicit runtime structures; ordinary Lua calls must not consume one Go frame or goroutine per activation.

Compatibility with native C modules and with C Lua binary chunks are separate decisions. The internal instruction
encoding is experimental and has no stable serialization format. Do not advertise full conformance until the
language, libraries, debug behavior, collection behavior, and compatibility scope are covered by tests.

## Reference points

- C Lua 5.5.1: [values](../../refrences/lua-c/lobject.h), [instructions](../../refrences/lua-c/lopcodes.h),
  [execution](../../refrences/lua-c/lvm.c), [tables](../../refrences/lua-c/ltable.c),
  and [collection](../../refrences/lua-c/lgc.c).
- Existing Go fork: [values](../../refrences/gopher-lua/value.go),
  [number allocation](../../refrences/gopher-lua/alloc.go),
  [dispatch](../../refrences/gopher-lua/vm.go), and [functions](../../refrences/gopher-lua/function.go).
  Its language baseline is Lua 5.1 with extensions, so it is a performance reference, not the conformance oracle.
- [Lua 5.5 manual](../../refrences/documents/lua-5.5-reference-manual.md).

Reference checkouts and converted documents remain ignored. Our benchmarks are our own code; the retained
reference comparison contains measurements and methodology rather than a copy of either project's test suite.

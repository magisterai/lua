# Architecture

The target is a performant Go implementation of Lua 5.5. The current implementation compiles and executes a
documented source subset, including lexical closures and variable arguments/results. It also includes a value
representation, table baseline, and incremental collector. Full conformance remains the goal.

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
| Ownership | Shared heap and separate execution thread | Main-thread API; coroutine exposure remains future work |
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

- [Architecture review decisions](architecture-review.md)
- [Protected execution review](continuations-review.md)
- [Table partitioning review](table-partitioning.md)
- [Interpreter loop review](interpreter-loop-review.md)
- [Memory limits, loops, and metamethods](language-features.md)
- [Core language and base library](core-language.md)
- [String library](string-library.md)
- [Table and math libraries](table-math-libraries.md)
- [Coroutines](coroutines.md)
- [Stack overflow](stack-overflow.md)
- [Fast paths](fast-paths.md)
- [C Lua's test suite](official-suite.md)
- [Host calls in place](host-calls.md)
- [Slot hints and float results](slot-hints.md)
- [Call continuation design](continuations.md)
- [Execution and bytecode](execution.md)
- [Source compilation and embedding](source.md)
- [Value representation and ownership](values.md)
- [Collection and weak references](collection.md)
- [Initial review and remaining work](review.md)
- [Performance measurements and regression checks](../../performance/README.md)

## Conformance boundaries

The runtime implements source compilation, hand-authored bytecode, raw values/table operations, lexical closures,
variable argument/result lists, frame reuse for tail calls, protected calls, host reentry, numeric and generic
`for` loops, metamethod dispatch, and execution bounded by instruction, frame, and memory limits.
The core language and the base library are complete apart from the points listed in
[core language](core-language.md). Missing features include coroutines, userdata, the standard libraries other
than the base library, and debug hooks.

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

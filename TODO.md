# What is missing

This is the list of what a Lua 5.5 program can expect that this runtime does not yet provide. It is kept current:
an item leaves this file in the commit that implements it. Design notes for what exists are under
[documentation/architecture](documentation/architecture/README.md). What stops each file of C Lua's own test
suite is in [the suite's record](documentation/architecture/official-suite.md).

## Language

- **Coroutines from the host.** A Go program cannot create or resume a coroutine; only Lua code can. Inside
  Lua they are complete, with one difference: a coroutine cannot close itself from inside a host callback.
- **Userdata.** No full or light userdata, so a host cannot hand Lua an opaque object with a metatable.
- **Metatables for other types.** Tables have their own and strings share one. Numbers, booleans, functions, and
  nil have no way to receive one (`debug.setmetatable`).
- **Depth of recursion.** Stack overflow is the error it is in C Lua, but comes at a different depth: 200,000
  frames by default against about a million for a small function there. Metamethods that recurse report
  `stack overflow` at that depth, where C Lua reports `C stack overflow` near 200.
- **Integer `for` loop accuracy and other semantics** are covered by conformance tests; no gap is known.

## Standard libraries

- **string**: `dump` is missing. `pack` and `unpack` use the sizes of a 64-bit C compiler and little-endian
  byte order as "native" on every machine. The string metatable has no arithmetic
  metamethods (`getmetatable("").__add` is nil); numeric strings are converted by the interpreter instead.
- **math**: the trigonometric, exponential, and logarithm functions are Go's and may differ from a C library's
  in the last bit.
- **os**, **io**: not implemented. A state reads no files and no clock; any part of these that is added must be
  opt-in for the embedder.
- **debug**: not implemented. No hooks, no `debug.traceback`.
- **package**: no `require`, `package.path`, or loaders.

## Base library

- `dofile`, `loadfile`, `require`: deliberately absent; a state reads no files.
- `warn`: not implemented. Finalizer errors are reported to the host through `CollectionStats.Warnings`.
- `load` rejects binary chunks; there is no `string.dump`.
- `collectgarbage` reports collector parameters but cannot change them, and has one collector mode: the
  options `"incremental"` and `"generational"` are not accepted.
- `xpcall` runs its message handler after unwinding; C Lua runs it before, which a traceback could observe.

## Diagnostics

- **Compile-time constants.** C Lua folds constant expressions and gives a `<const>` local initialized with a
  constant no register. This runtime does neither, which shows only in error messages: `t[1 + 1].x` reports
  `field '?'` where C Lua reports `field 'integer index'`, and a failing `<const>` local is named where C Lua
  names nothing.
- **Order of compile errors.** Messages follow C Lua's wording. But an error about meaning (assigning to a
  constant, a `goto` without a label) is found only after the whole chunk has parsed, so a chunk with such an
  error followed by a syntax error reports the syntax error; C Lua reports whichever comes first.
- **Limits on a function** (registers, captured variables, nesting) are reported in this runtime's own words.
- **Tracebacks.** An error carries one position, not a stack.

## Embedding

- **Host functions cannot yield.**
- **Host finalizers** exist for tables only.
- **The module path** in `go.mod` (`magisterai/lua`) does not match the repository name (`lua-go`).

## Performance

Measured against C Lua 5.5.1 on the shared workloads; see [performance](performance/README.md).

- The median over the 30 shared workloads is 2.07 times C. The largest gaps: the float loop 3.05, host reentry
  2.73, failed protected calls 2.57, Lua and host calls 2.53, method calls through `__index` 2.38, and closure
  calls 2.32.
- **Calls are the largest remaining gap.** A Lua call and return cost about 10 ns against C's 4. The cost is
  spread evenly over entering the frame, returning, and reloading the interpreter's state, with no single hot
  spot; closing it needs a different frame design, not tuning.
- **The float loop** pays for moving each operand from an integer register to a floating-point one. Go does
  not load a value's payload as a float, and doing so by hand needs `unsafe`.
- **A method found through `__index`** is still looked up by hashing in the receiver and then in the class.
  A hint cannot help, because the receiver must first be shown not to have the key.
- **A read of a missing constant key** is 8% slower than before slot hints.
- The `ValueCopy` benchmark is one large `copy` whose time depends on where the allocator puts its buffers. It
  fails the timing gate at random and should be replaced or given aligned buffers.
- Calls with a variable number of arguments or results, and tail calls, to a host function still take the
  general entry, not the in-place one.
- `gmatch` allocates three times for each loop it starts.
- Concatenation with `..` is not charged to the instruction budget by length, unlike the string library.
- No benchmark exercises bitwise operators, `goto`, to-be-closed variables, finalizers, `load`, or the table
  and math libraries, and the revision that added those two libraries has not been fuzzed.
- Collector pauses are measured by driving the collector directly, not inside running programs.

## Limits that are deliberate

These are implementation limits, not gaps: 1 MiB of source per chunk, 200 levels of syntax nesting, 256
registers and 256 captured variables per function, 65,536 constants and functions per chunk, and 128 nested
host calls.

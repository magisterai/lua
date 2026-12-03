# What is missing

This is the list of what a Lua 5.5 program can expect that this runtime does not yet provide. It is kept current:
an item leaves this file in the commit that implements it. Design notes for what exists are under
[documentation/architecture](documentation/architecture/README.md).

## Language

- **Coroutines.** No `coroutine` library, no yield across calls. Each coroutine needs its own stack, which the
  collector must trace, and host functions need a way to yield.
- **Userdata.** No full or light userdata, so a host cannot hand Lua an opaque object with a metatable.
- **Metatables for other types.** Tables have their own and strings share one. Numbers, booleans, functions, and
  nil have no way to receive one (`debug.setmetatable`).
- **Integer `for` loop accuracy and other semantics** are covered by conformance tests; no gap is known.

## Standard libraries

- **string**: `pack`, `unpack`, `packsize`, and `dump` are missing. The string metatable has no arithmetic
  metamethods (`getmetatable("").__add` is nil); numeric strings are converted by the interpreter instead.
- **table**: not implemented, including `table.unpack` and `table.concat`.
- **math**: not implemented, including `math.type`, `math.floor`, and `math.random`.
- **utf8**: not implemented.
- **coroutine**: not implemented; see above.
- **os**, **io**: not implemented. A state reads no files and no clock; any part of these that is added must be
  opt-in for the embedder.
- **debug**: not implemented. No hooks, no `debug.traceback`.
- **package**: no `require`, `package.path`, or loaders.

## Base library

- `dofile`, `loadfile`, `require`: deliberately absent; a state reads no files.
- `warn`: not implemented. Finalizer errors are reported to the host through `CollectionStats.Warnings`.
- `load` rejects binary chunks; there is no `string.dump`.
- `collectgarbage` reports collector parameters but cannot change them, and has one collector mode.
- `xpcall` runs its message handler after unwinding; C Lua runs it before, which a traceback could observe.

## Diagnostics

- **Compile-time constants.** C Lua folds constant expressions and gives a `<const>` local initialized with a
  constant no register. This runtime does neither, which shows only in error messages: `t[1 + 1].x` reports
  `field '?'` where C Lua reports `field 'integer index'`, and a failing `<const>` local is named where C Lua
  names nothing.
- **Compile error messages** do not follow C Lua's wording (`unexpected symbol near 'x'`).
- **Tracebacks.** An error carries one position, not a stack.

## Embedding

- **Host functions cannot yield.**
- **Host finalizers** exist for tables only.
- **The module path** in `go.mod` (`magisterai/lua`) does not match the repository name (`lua-go`).

## Performance

Measured against C Lua 5.5.1 on the shared workloads; see [performance](performance/README.md).

- Method calls through `__index` are about 2.8 times slower than C.
- Host calls are about 3.4 times slower than C.
- The float loop is about 3.3 times slower than C; the cause is not established.
- A method call on a string takes the interpreter's fallback path on every call.
- Concatenation with `..` is not charged to the instruction budget by length, unlike the string library.
- No benchmark exercises bitwise operators, `goto`, to-be-closed variables, finalizers, `load`, or strings.
- Collector pauses are measured by driving the collector directly, not inside running programs.

## Limits that are deliberate

These are implementation limits, not gaps: 1 MiB of source per chunk, 200 levels of syntax nesting, 256
registers and 256 captured variables per function, 65,536 constants and functions per chunk, and 128 nested
host calls.

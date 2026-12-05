# What is missing

This is the list of what a Lua 5.5 program can expect that this runtime does not yet provide. It is kept current:
an item leaves this file in the commit that implements it. Design notes for what exists are under
[documentation/architecture](documentation/architecture/README.md). What stops each file of C Lua's own test
suite is in [the suite's record](documentation/architecture/official-suite.md).

## Language

- **Coroutines** are complete in Lua and from the host; no gap is known.
- **Depth of recursion.** Stack overflow is the error it is in C Lua, but comes at a different depth: 200,000
  frames by default against about a million for a small function there. Metamethods that recurse report
  `stack overflow` at that depth, where C Lua reports `C stack overflow` near 200.
- **Integer `for` loop accuracy and other semantics** are covered by conformance tests; no gap is known.

## Standard libraries

- **string**: complete. `pack` and `unpack` use the sizes of a 64-bit C compiler and little-endian byte order
  as "native" on every machine. A chunk that `dump` writes loads only in the process that wrote it, and is not
  C Lua's format; see [the string library](documentation/architecture/string-library.md#dumped-functions).
- **math**: the trigonometric, exponential, and logarithm functions are Go's and may differ from a C library's
  in the last bit.
- **os**, **io**: complete over what a host gives them; see
  [the design note](documentation/architecture/io-os-libraries.md#differences-from-c-lua). `os.exit` cannot
  close the state, `os.setlocale` knows the C locale only, and `os.clock` of the local system is time passed,
  not processor time. The commands of `io.popen` and `os.execute` need `/bin/sh`.
- **debug**: no interactive `debug.debug`. The few places where a listing of locals or of lines differs from
  C Lua's are in [the design note](documentation/architecture/debug-library.md#differences-from-c-lua).
- **package**: no C modules. `package.cpath` is searched and a file found there is an error, and
  `package.loadlib` says there are none. `require`, `loadfile` and `dofile` read a file through a function the
  host supplies, and without one `require` finds only what is preloaded.

## Base library

- `dofile`, `loadfile` and `require` are in the package library, which reads through the host.
- `warn` delivers to a handler the host sets and writes nothing itself. Errors in finalizers are not warnings
  here: they are reported to the host through `CollectionStats.Warnings`.
- `collectgarbage` has one collector. `"generational"` is accepted as a mode name over the incremental
  collector, and its three parameters are stored without effect.

## Diagnostics

- **Compile-time constants.** C Lua gives a `<const>` local initialized with a constant no register, and
  uses the constant wherever the local is named. Here the local is a variable like any other, which shows in
  error messages, where a failing `<const>` local is named and C Lua names nothing, and in `debug.getlocal`,
  which lists it. [Constant expressions](documentation/architecture/source.md#constant-expressions) are
  computed while compiling, as in C Lua.
- **Order of compile errors.** Messages follow C Lua's wording. But an error about meaning (assigning to a
  constant, a `goto` without a label) is found only after the whole chunk has parsed, so a chunk with such an
  error followed by a syntax error reports the syntax error; C Lua reports whichever comes first.
- **Lines within a statement.** An instruction is on the line C Lua gives it, so an error in a statement that
  spans lines names the reference's line, and a line hook is given the reference's lines. Three shapes still
  differ for a hook, because the instructions differ: C Lua copies each operand of a concatenation, so a
  concatenation of locals on several lines gives a line for each where this runtime gives one; it stores the
  list items of a table constructor when it has read the closing brace, which is then a line of its own; and
  a generic loop whose `do` is on a line of its own gives the line of its expressions once more on entry.
- **Limits on a function** are the reference's and worded as it words them, though those the compiler finds,
  on registers and upvalues, lack the token its messages end with. Nesting is refused near 200 levels in both,
  not always at the same level, and here with `chunk has too many syntax levels` where C Lua 5.5 says
  `C stack overflow`. A chain of operators that group to the right, `a .. b .. c` or `a ^ b ^ c`, is nesting;
  one that groups to the left, or a chain of field accesses, is as long as the program likes, up to 65,536
  links.
- **A message handler for a host.** An error that reaches the host has its
  [stack](documentation/architecture/tracebacks.md), but the host has no handler of its own to set, which
  would run where the error was raised and could read the variables there. It calls `xpcall` for that.

## Embedding

- **A read from a file is not interrupted.** A [context](documentation/architecture/contexts.md) ends a
  script that runs, a function that charges for its work, and a wait for a command. A script that waits in
  `io.read` for a file to have something, standard input above all, waits on. A command that is stopped is the
  shell alone: what the shell started lives on.
- **A host function that yields cannot go on afterwards.** `CallContext.Yield` is the function's last act,
  and what the resume passes are its results. C Lua's `lua_yieldk` names a function to continue in.
- **The module path** in `go.mod` (`magisterai/lua`) does not match the repository name (`lua-go`).

## Performance

Measured against C Lua 5.5.1 on the shared workloads; see [performance](performance/README.md).

- The median over the 30 shared workloads is 1.88 times C. The largest gaps: the float loop 3.04, host reentry
  2.53, host calls 2.45, Lua calls 2.42, closure calls 2.21, `string.sub` 2.17, varargs 2.14, and array writes 2.11.
- **Calls are the largest remaining gap.** A Lua call and return cost about 10 ns against C's 4. The cost is
  spread evenly over entering the frame, returning, and reloading the interpreter's state, with no single hot
  spot; closing it needs a different frame design, not tuning.
- **Metamethods that are functions** cost about three times C's: `__index`, `__add`, `__lt`, and `__call`
  handlers at 29 to 45 ns against 9 to 15. An instruction's rule fails, and the fallback finds and enters the
  handler; the remaining cost is in that detour.
- **Concatenating three or more values** with `..` makes an intermediate string for each pair, where C Lua
  joins the whole run at once. `a .. b .. c` is 2.7 times C's.
- **The float loop** pays for moving each operand from an integer register to a floating-point one. Go does
  not load a value's payload as a float, and doing so by hand needs `unsafe`.
- **Showing that a receiver lacks a method** still costs one hash probe on every method call.
- **A read of a missing constant key** is 8% slower than before slot hints.
- **Comparing two strings** with `<` is 5% slower than before the fast-path revision, which tests the left
  operand's type once for strings and floats alike.
- `and` and `or` used for a value, as in `x = a or b`, still compute through a temporary and a jump.
- `tonumber` of a string and `select("#", ...)` are 2.6 to 2.8 times C's and have not been looked at.
- The `ValueCopy` benchmark is one large `copy` whose time depends on where the allocator puts its buffers. It
  fails the timing gate at random and should be replaced or given aligned buffers.
- Calls with a variable number of arguments or results, and tail calls, to a host function still take the
  general entry, not the in-place one.
- `gmatch` allocates four times for each loop it starts, once for the subject and pattern its function
  captures as the reference's does.
- Concatenation with `..` is not charged to the instruction budget by length, unlike the string library.
- No benchmark exercises bitwise operators, `goto`, to-be-closed variables, finalizers, `load`, or the table
  and math libraries, and the revision that added those two libraries has not been fuzzed.
- Collector pauses are measured by driving the collector directly, not inside running programs.

## Code structure

- **The base and coroutine libraries are part of the runtime's package**, because they are written with its
  internals: a protected call is a continuation of a frame, and a coroutine is a thread.
- **The libraries of package `library` cost more than they did inside the runtime**, because each element read
  or written, each comparison and each result is a checked call across the package boundary. Against the
  libraries as they were, the table functions are 5 to 20% slower, the math functions 9 to 16%, and the string
  functions that do least up to 9%; see [the measurements](performance/restructuring.md). A table checked once
  and then read and written without further checks would remove most of what the table functions pay, and
  `CallContext.Spend` is eight units of the compiler's cost over what inlines into a library function.
- **Some tests of the libraries remain in the root package**: those that look inside the runtime while a
  library function runs, at its frames, the values it holds and the collector under stress. They reach the
  libraries through a hook, as the benchmarks that use strings do.
- **String methods are the state's, not an environment's.** A string has the methods of the string library
  opened last, so two environments of one state that list different parts of it share one set.
- The debug library, userdata, require, coroutines from the host, and the io and os libraries are checked by
  tests and against C Lua, not by benchmarks: no benchmark reads or writes a file, the frames gained three
  bytes that were spare, a tail call and a `__call` chain each store one of them, `xpcall` no longer keeps a
  second continuation, and the general path of a host call tests whether a hook is set.
- `execution.go` is one function and stands at 514 lines against the 500-line target. Shortening it changes the
  hottest code in the runtime, so it waits for a measured change.
- The collector's `mark` repeats the switch that `markOf` holds, pending a measurement of calling it instead.
- The compiler emits a final return that nothing reaches. `Program.Listing` shows it.
- A table constructor stores its list items one instruction at a time. One instruction for a run of them, as
  the reference has, would be fewer to dispatch and would put the stores on the closing brace's line.

## Limits that are deliberate

These are implementation limits, not gaps: 1 MiB of source per chunk, 200 levels of syntax nesting, 256
registers, 200 local variables and 255 captured variables per function, 65,536 constants and functions per
chunk, and 128 nested host calls.

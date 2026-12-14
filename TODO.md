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
- **The order of a traversal** is unspecified in Lua, and differs from C Lua's for integer keys stored out of
  order: after `t[3], t[2], t[1] = true, true, true`, `pairs` gives 1, 2, 3 there and 1, 3, 2 here. C Lua moves
  such keys to the array part when its hash part fills, and visits the array part first; here they stay where
  they were stored until [the table is repartitioned](documentation/architecture/table-partitioning.md). A
  table filled in order, and a constructor, are visited in order in both.

## Standard libraries

- **string**: complete. `pack` and `unpack` use the sizes of a 64-bit C compiler and little-endian byte order
  as "native" on every machine. A chunk that `dump` writes loads only in the process that wrote it, and is not
  C Lua's format; see [the string library](documentation/architecture/string-library.md#dumped-functions).
- **math**: the trigonometric, exponential, and logarithm functions are Go's and may differ from a C library's
  in the last bit.
- **os**, **io**: complete over what a host gives them; see
  [the design note](documentation/architecture/io-os-libraries.md#differences-from-c-lua). `os.setlocale`
  knows the C locale only, and `os.clock` of the local system is time passed,
  not processor time, on Windows. The commands of `io.popen` and `os.execute` are run by `/bin/sh`, and on
  Windows by `cmd`. On Windows the local files are in text mode unless a script asks for binary, as C Lua's
  are; a position in such a file is a count of the file's bytes, where the C library's own is known to be
  unreliable.
- **debug**: `debug.debug` reads the keyboard, so the library leaves it out and the [`lua`
  command](README.md#the-lua-command) supplies it. The few places where a listing of locals or of lines differs
  from C Lua's are in [the design note](documentation/architecture/debug-library.md#differences-from-c-lua).
- **package**: no C modules. `package.cpath` is searched and a file found there is an error, and
  `package.loadlib` says there are none. `require`, `loadfile` and `dofile` read a file through a function the
  host supplies, and without one `require` finds only what is preloaded. Standard input, which `loadfile` and
  `dofile` read when given no name, is asked of that function under the empty name.

## Base library

- `dofile`, `loadfile` and `require` are in the package library, which reads through the host.
- `warn` delivers to a handler the host sets and writes nothing itself. An error in a finalizer is a warning
  to that handler, as in C Lua, and is also reported to the host through `CollectionStats.Warnings`.
- `collectgarbage` has one collector. `"generational"` is accepted as a mode name over the incremental
  collector, and its three parameters are stored without effect.

## Diagnostics

- **Order of compile errors.** Messages follow C Lua's wording. But an error about meaning (assigning to a
  constant, a `goto` without a label) is found only after the whole chunk has parsed, so a chunk with such an
  error followed by a syntax error reports the syntax error; C Lua reports whichever comes first.
- **Limits on a function** are the reference's and worded as it words them, though those the compiler finds,
  on registers and upvalues, lack the token its messages end with. Nesting is refused near 200 levels in both,
  not always at the same level, and here with `chunk has too many syntax levels` where C Lua 5.5 says
  `C stack overflow`. A chain of operators that group to the right, `a .. b .. c` or `a ^ b ^ c`, is nesting;
  one that groups to the left, or a chain of field accesses, is as long as the program likes, up to 65,536
  links.

## Embedding

- **A write to a file is not interrupted.** A [context](documentation/architecture/contexts.md) ends a
  script that runs, a function that charges for its work, a wait for a command, and a read that waits for
  standard input or for a file that can be told when to stop, as a pipe or a terminal can. A script that
  writes to a pipe nobody reads waits on, and so does one that reads a file of the host's own kind that can
  wait and has no `SetReadDeadline`. A command that is stopped is the shell alone: what the shell started
  lives on. A read of standard input that was given up leaves a goroutine waiting for the input, which keeps
  what it reads for the next reader.
- **A host function that yields cannot go on afterwards.** `CallContext.Yield` is the function's last act,
  and what the resume passes are its results. C Lua's `lua_yieldk` names a function to continue in.
- **A context that raises** does not interrupt a host function that works for long, as an interrupt does
  not reach a C function in C Lua: the error is raised when the function returns to the script.
- **Machines with 32-bit integers.** The tests pass on Linux for the 386 on every push. The runtime compiles
  for 32-bit ARM, where they have not been run.

## The `lua` command

The [command](README.md#the-lua-command) does what C Lua's `lua` does for 77 command lines and for the tests
of `main.lua` in C Lua's suite, with these differences:

- **No line editor.** The prompt reads lines as they come, with no editing and no history. C Lua loads the
  readline library for that when it can; `LUA_READLINELIB` is answered with the warning C Lua gives for a
  library it cannot load.
- **The version line** names this implementation, and the usage text goes on to the command's own options.
- **Standard output** that is not a terminal is buffered by the command, and written out by `print`, by
  `io.flush` and at the end, as a C program's is. `io.stdout:setvbuf` does not change that.
- **A second interrupt** ends the command with status 130. In C Lua it is the signal that ends the process,
  which a shell reports in a different way.
- **Whether an input is a terminal** is judged by its being a character device other than the null device,
  which is what the standard library can tell.
- **Two tests of `main.lua` are struck**: one loads a C module, and one loads a chunk that another process
  dumped.

## Performance

Measured against C Lua 5.5.1 on the shared workloads; see [performance](performance/README.md).

- The median over the 35 shared workloads is 1.77 times C. The largest gaps: appending to a table 3.21, the
  float loop 3.06, host calls 2.32, host reentry 2.28, a string method 2.17, tail calls 2.07, a sparse
  table 2.04, `string.byte` 1.95, varargs 1.95, and branches 1.93.
- **A coroutine dropped while it is suspended takes 411 ns to make against C's 166**, where one that runs
  to its end takes 164 against 106. A stack holds a window of 256 registers past its top, so a suspended
  coroutine is charged 5.2 KB at the least, where C's stack is about 1 KB, and a program that drops them
  reaches the collector's threshold about five times as often. See
  [the measurements](performance/coroutine-storage.md#what-else-was-found).
- **A coroutine is charged 256 bytes and its thread is 504**, so a state under a memory limit holds about
  250 bytes more of Go's memory for each coroutine than its limit counts.
- **`t[#t + 1] = v` is 3.2 times C's**, 18 ns against 5.5. The length, the sum and the store are three
  instructions that each take the general path, and an array part past 32 elements is not made of kept
  storage. See [the measurements](performance/table-storage.md#what-else-was-found), which list what
  follows too.
- **An operator with a constant operand takes two instructions**, but for `+`: `i - 1`, `i * 2`, `i % 3`,
  `i // 2` and `i / 2` load the constant first and are 2.0 to 2.4 times C's. `t[1]` with a constant index is
  2.9 times C's to read and 3.7 to write: it goes the way a constant name does and misses.
- **Small tables take more memory than C's.** A hash part has eight slots at least, 256 bytes, where C gives
  a table of one or two fields a node for each. Sizing it to the constructor was measured: it saves 3 to 8 ns
  a table and makes a table that gets fields after its constructor twice as slow for the rebuilding. The
  memory shows where many tables are alive: with 100,000 of them a table of two fields takes 119 ns to make
  against C's 47, because each cycle marks a heap that no longer fits in the cache; see
  [the measurements](performance/arena-sweep.md).
- **An arena gives back its high end only.** A chunk that empties below an object that lives long stays, and
  an object made while a sweep is at the high end can be that object. With one table kept in each chunk of
  a million, a table of two fields takes 154 ns to make.
- **A Lua call and a host call are 3 to 4% slower than before the arenas got their flags**, for where the
  fields of a state lie. 48 unused bytes before the thread give the time back and no other padding does.
- `x ^ 2` is 6 times C's, which multiplies. `string.rep` of 100 characters is 3.9 times C's.
- **Compiling is 14 to 17% slower than before the reference's lines and debug information were recorded**,
  and an error that reaches the host 45% slower for the copy of its stack; see
  [the measurements](performance/conformance.md).
- **`table.insert` and `table.remove` at the front** move each element by a call across the package
  boundary, and their speed varies by a third with how the code around them is laid out.
- **Calls are still twice C's.** One turn of a loop that calls a Lua function takes 14.4 ns against C's 7.7,
  where it took 18.4. What is left is that a call and a return each leave the interpreter's loop and come
  back to it, and the loop reads its frame's state again and stores seven values of it; see
  [the measurements](performance/call-path.md). The count of the instruction budget and the clearing of a new
  frame's registers were measured and cost nothing, so a frame laid over its arguments as C's is would not
  help. Tail calls and varargs take the general entry, which still makes calls on its usual path.
- **Host calls are 2.3 times C's.** A host call keeps what it works with across the callback, and counts an
  activation, the collector's debt and the finalizers due on each call.
- **Three loops are 3 to 5% slower than before the call path was rewritten**, the `while` loop, branches and
  string comparison, for where the loop's code lies now.
- **Metamethods that are functions** cost about three times C's: `__index`, `__add`, `__lt`, and `__call`
  handlers at 29 to 45 ns against 9 to 15. An instruction's rule fails, and the fallback finds and enters the
  handler; the remaining cost is in that detour.
- **Concatenation** of two or three short values takes 1.5 times C's time, and of four 1.3 times; eight
  values, and a line built of pieces with numbers in it, take what they take C.
- **A profile for the compiler makes the interpreter slower**: method calls 12%, the `while` loop 9%, Lua
  calls 4 to 7%. Only the part of it that names the libraries is used, and only for the `lua` command; see
  [the measurements](performance/profile-guided.md). The profile is of the benchmarks and wants making again
  after a large change to the libraries.
- **`string.gmatch` is 1.8 times C's**, and the matcher's helpers still do not inline without a profile,
  which makes `find`, `match` and `format` 8 to 9% faster.
- **The interpreter's speed depends on how its one function is laid out.** A case more in its switch, or an
  argument more to a call in it, has made an unrelated loop 5% slower, and a case more in the function a
  call returns through a method call 16%, in one binary and not another; see
  [the measurements](performance/conformance.md#two-instructions-and-what-they-did-to-the-loop). Each such
  change wants the paired suite and the four-engine comparison both.
- **The float loop** pays for moving each operand from an integer register to a floating-point one. Go does
  not load a value's payload as a float, and doing so by hand needs `unsafe`.
- **Showing that a receiver lacks a method** still costs one hash probe on every method call.
- **A read of a missing constant key** is 8% slower than before slot hints.
- **Comparing two strings** with `<` is 5% slower than before the fast-path revision, which tests the left
  operand's type once for strings and floats alike.
- `and` and `or` used for a value, as in `x = a or b`, still compute through a temporary and a jump.
- `tonumber` of a string and `select("#", ...)` are 3 times C's and have not been looked at.
- The `ValueCopy` benchmark is one large `copy` whose time depends on where the allocator puts its buffers. It
  fails the timing gate at random and should be replaced or given aligned buffers.
- Calls with a variable number of arguments or results, and tail calls, to a host function still take the
  general entry, not the in-place one.
- `gmatch` allocates four times for each loop it starts, once for the subject and pattern its function
  captures as the reference's does.
- Concatenation with `..` is not charged to the instruction budget by length, unlike the string library.
- No benchmark exercises bitwise operators, `goto`, to-be-closed variables, finalizers, or `load`.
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
- **The accessors of a host function do not inline**, `StringArgument`, `IntegerArgument`, `Return` and the
  rest: the usual case alone costs the compiler 106 units against its limit of 80. A profile makes the
  compiler inline them, and the `lua` command is built with one; a program that embeds the runtime has to
  copy it. See [the measurements](performance/profile-guided.md).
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
- **Table constructors**: a list of three items is built in 0.9 times C's time, of eight in 1.1 and of
  thirty-two in 1.6; a record with two keys takes 1.7 times C's, and `{...}` twice. None of this is in the
  benchmark suite, only in a script that times itself.

## Limits that are deliberate

These are implementation limits, not gaps: 1 MiB of source for a chunk a script loads and 1 GiB for one the
host compiles, 200 levels of syntax nesting, 256 registers, 200 local variables and 255 captured variables per
function, 65,536 constants and functions per chunk, and 128 nested host calls.

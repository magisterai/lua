# Conformance work: performance

Thirty-one revisions after `c9f55dc` were made without a measurement: the debug library and hooks, userdata,
`require`, the io and os libraries, coroutines from the host, `__close` handlers as frames, the lines of the
reference, contexts, tracebacks for a host, and constant expressions. They were measured together afterwards.
The interpreter came through unharmed, and four things had become slower:

- **Compiling was 27 to 32% slower.** It is now 14 to 17% slower.
- **An error that reaches the host was 57% slower**, 222 ns where it was 139. It is now 196 ns.
- **A failed protected call was 11% slower.** It is now 3 to 5% slower.
- **`gmatch` is 12% slower**, which is left: it is the price of two features.

One fault was found by measuring and is fixed:
[a script could outlive its context](#a-script-that-outlived-its-context).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage
collection. The machine was in light use by other programs, so a difference under 3% says little. Every record
alternates the binary of `c9f55dc` with a later binary for nine pairs of 200 ms samples.

- **[First](conformance-first-paired.json).** The full suite, before anything here was changed.
- **[Final](conformance-paired.json).** The full suite, after the changes described here.
- **[Libraries](conformance-library-paired.json).** The thirteen programs of `BenchmarkLibrary`, final.

The revision that introduced each cost was found by building a binary of every one of the 31 and running the
affected benchmarks on each.

## Compiling

| Program | `c9f55dc` | First | Final |
| --- | ---: | ---: | ---: |
| Numeric | 2.88 µs, 7,056 B | 3.98 µs, 9,512 B, +31.8% | 3.35 µs, 7,912 B, +16.7% |
| LuaCall | 4.52 µs, 11,096 B | 5.88 µs, 14,464 B, +27.4% | 5.14 µs, 12,016 B, +14.3% |

The time went in four steps, each a feature: recording where a function is defined and its chunk's name
(7 to 9%), placing each instruction on the reference's line, which needs the last token of every expression
and the token after it (10 to 12%), computing constant expressions (up to 3%), and compile-time constants
(2%). Three changes took back about half:

- **A position in the source is twelve bytes**, where it was twenty-four: three 32-bit numbers. A syntax node
  holds three positions since the lines were matched, so every node had grown by 48 bytes.
- **A chunk with no compile-time constant looks no name up as one.** The values of the constants are kept
  apart from the bindings, which are again as small as they were.
- **Only a chain of operators is remembered as not constant.** An operator on two names is seen through at a
  glance, and no longer costs an entry in a map.

What is left is the work the features do: four allocations and 8 to 12% more memory for the debug
information, and the bookkeeping of the reference's lines.

## Errors

| Benchmark | `c9f55dc` | First | Final |
| --- | ---: | ---: | ---: |
| An error value reaching the host | 135 ns, 200 B, 5 allocations | 230 ns, 448 B, 7 | 196 ns, 368 B, 6 |
| The same through a host function | 350 ns, 320 B, 10 | 511 ns, 688 B, 12 | 472 ns, 624 B, 11 |
| 256 failed protected calls | 25.1 µs, 28,672 B | 30.0 µs, 32,768 B | 26.5 µs, 32,768 B |

**An error that reaches the host is given a copy of its stack**, for [a
traceback](../documentation/architecture/tracebacks.md) the host may ask for. Switched off, the same binary
takes 147 ns, so the copy is about 50 ns. It was two allocations and is one: the frames follow their header in
one block, sized for a stack of two, four, eight or twenty-one functions, and a frame is 48 bytes where it was
80. Each function of the stack adds about 5 ns, for the name a library installed it under. An error from ten
functions down takes 735 ns to reach the host, where the same error caught by a `pcall` takes 458 ns; asking
for the text takes it to 1.34 µs.

**A failed protected call** paid for the record that lets a `__close` handler run as a frame while an error
unwinds. A call that failed with no variable to close now makes no such record. What is left is 16 bytes: the
error has a place for its stack.

## Contexts

A call under a context is the same call. `BenchmarkContext` runs four programs under no context, under one
that can never be done, and under one that can:

| Program | No context | Background | Cancellable |
| --- | ---: | ---: | ---: |
| A call that does nothing | 27.1 ns | 38.3 ns | 42.8 ns |
| Numeric loop | 11.56 µs | 11.54 µs | 11.54 µs |
| Field reads | 19.01 µs | 19.03 µs | 19.03 µs |
| Lua calls | 74.5 µs | 75.1 µs | 75.2 µs |
| Host calls | 69.9 µs | 70.1 µs | 69.8 µs |

**Beginning to watch a context costs 16 ns and no allocation**; it was 30 ns and 48 bytes until the watch of
a call that returned was kept for the next. Running in slices of 16,384 instructions costs nothing that these
programs show.

How long a script goes on after its context is cancelled from another goroutine, over 400 cancellations each:

| Script | Median | 99th percentile |
| --- | ---: | ---: |
| An empty loop | 7 µs | 16 µs |
| Arithmetic in a loop | 11 µs | 24 µs |
| Table writes in a loop | 13 µs | 26 µs |
| Calls in a loop | 21 µs | 42 µs |
| `string.find` in a loop | 138 µs | 599 µs |
| `string.rep` of 100 bytes in a loop | 584 µs | 1.07 ms |

A slice is 16,384 units of the budget, and a unit buys more time in a string function than in the loop.

### A script that outlived its context

The last two rows did not finish at first. A function of the string library ends with a charge for the steps
it took, and nothing looks at what that charge returns. When the slice ran out inside that charge, the context
was seen to be done, the error went nowhere, and the thread was given a fresh slice; with a loop whose cost
divides the slice evenly, every slice ended there. **A thread that has seen its context done is now left with
nothing to run on**, so its next instruction stops it whatever became of the error. The case is one of the
fourteen in `TestNothingInAScriptOutlivesItsContext`, and hangs without the change.

## What was left

- **`gmatch` is 12% slower**, 335 µs for 512 loops where it was 298, and allocates four times a loop for
  three. About five points came with the matcher charging for its steps as it goes, which is what lets a
  context or the limit stop a pattern that backtracks without end, and about four with the subject and
  pattern its function captures, as the reference's does. `match` is 2 to 4% slower for the first reason.
- **A call into a state that does nothing is 5% slower**, 25.4 ns for 24.1: a call clears what a stopped call
  left.
- **A new state** is 8% slower and 512 bytes larger.

## Table constructors

One revision after these measurements changed the interpreter: a constructor stores its list items with one
instruction and makes its table with room for them. It was measured against the build the figures above
are of: [the suite](conformance-constructors-paired.json) and
[the libraries](conformance-constructors-library-paired.json).

| A million tables of | Before | After | C Lua 5.5.1 |
| --- | ---: | ---: | ---: |
| three items | 74 ms | 40 ms | 38 ms |
| eight items | 138 ms | 72 ms | 44 ms |
| thirty-two items | 433 ms | 214 ms | 84 ms |
| two fields and two items | 129 ms | 108 ms | 60 ms |

These are a script timing itself with `os.clock`, the best of five runs; the suite has no such program.
Of the suite's 112 benchmarks, 95 moved by less than 3%. `table.insert` and `table.remove` at the end of a
list are 25% faster, because the length of a table is now found from the border last found.

## Two instructions, and what they did to the loop

Two revisions added an instruction each: `SetList`, above, and `ConcatenateRun`, which joins a chain of
concatenations at once. Neither is on the path of a program that builds no table and joins no strings, and
both made such programs slower. The final record is of both against the build the figures above are of:
[the suite](conformance-instructions-paired.json) and
[the four engines](conformance-instructions-reference.jsonl).

**The loop that reads a field was 4 to 5% slower** from the revision that added `SetList`, in every later
build and in two binaries, with the same compiled program and with the code that reads a field untouched. A
binary of each revision placed it; then single files of that revision were applied to the one before it, and
then single lines. Two things in the interpreter's switch did it, each about half:

- `SetList` shared the case of `SetListAll`;
- the function that case calls was handed the instruction, where it had been handed two operands.

With the old case and the old arguments, and the two new instructions reached through the default branch with
their operands, the loop is 0.9% from where it was. The same was true of nothing else that was tried first:
moving the new instruction out of the cases alone, moving table creation out, and restoring the loop's text
but for that one call each left it 4% slower.

**A method call was 16% slower in one binary and unchanged in another.** `ConcatenateRun` had a case of its own
in the function a call returns through, for a `__concat` handler that returns. The paired suite showed calls
within 1.5%; the four-engine comparison, which is another binary of the same source, had the method call at 153
µs for 132, host calls at 74 µs for 70, and `string.sub` at 249 µs for 202, in every one of nine samples. A
`__concat` handler now returns the way a comparison's does, which leaves that function as it was: the method
call is at 131 µs and host calls at 70.

**Both findings are about where the compiler puts code, not about what the code does**, and a paired record of
one binary would have shown neither in full. Of the suite's 112 benchmarks, 90 are within 3% of the build before
the two instructions and 102 within 5%; a closure call and a string method call are 4% slower than that build,
which had them faster than `c9f55dc` did, and are where they were at `c9f55dc`.

| Three million of | Before | After | C Lua 5.5.1 |
| --- | ---: | ---: | ---: |
| `a .. b` | 87 ms | 87 ms | 48 ms |
| `a .. b .. c` | 174 ms | 133 ms | 64 ms |
| `a .. b .. c .. d` | 275 ms | 150 ms | 74 ms |

| | Before | After | C Lua 5.5.1 |
| --- | ---: | ---: | ---: |
| Eight values joined, two million times | 443 ms | 147 ms | 109 ms |
| `"item" .. i .. "/" .. i`, two million times | 530 ms | 238 ms | 305 ms |
| A line of twelve pieces, a million times | 440 ms | 210 ms | 145 ms |

These are a script timing itself, as for the constructors.

## Short strings on the stack, and tables with room

Two later revisions were measured against the build before them, [the suite](conformance-speed-paired.json)
and [the four engines](conformance-speed-reference.jsonl): a concatenation whose result is short is built on
the stack and looked up before memory is asked for, and a constructor's table is made with room for its keys
too and takes its list items in one copy.

| Three million of | Before | After | C Lua 5.5.1 |
| --- | ---: | ---: | ---: |
| `a .. b` | 90 ms | 71 ms | 49 ms |
| `a .. b .. c` | 123 ms | 94 ms | 63 ms |
| `a .. b .. c .. d` | 140 ms | 101 ms | 75 ms |

| | Before | After | C Lua 5.5.1 |
| --- | ---: | ---: | ---: |
| Eight values joined, two million times | 144 ms | 107 ms | 107 ms |
| `"item" .. i .. "/" .. i`, two million times | 230 ms | 199 ms | 301 ms |
| A line of twelve pieces, a million times | 201 ms | 136 ms | 144 ms |
| A table of three items, two million times | 81 ms | 67 ms | 77 ms |
| A table of eight items, a million times | 73 ms | 51 ms | 45 ms |
| A table of thirty-two items, 300,000 times | 66 ms | 40 ms | 25 ms |
| A record of two keys and two items, a million times | 110 ms | 104 ms | 62 ms |
| `{...}` of three values, two million times | 194 ms | 193 ms | 97 ms |

**The first form of the change made one thing twice as slow.** A long string with a number appended, which
is how `Lifecycle/LongStrings` builds its strings, was put together in the buffer on the stack, which then
grew on the heap, and copied once more to become a string: 388 allocations for 160, and 33.6 µs for 17.4. A
result too long for the buffer is now built once at its own size, and a long string with something appended
is joined before anything else is looked at. That benchmark takes what it took, with 132 allocations for 160.

Of the suite's 112 benchmarks, 86 are within 3% of the build before and 100 within 5%; none of those outside
is a program the changes touch, and the suite's own check of time passes. The median against C Lua is 1.89
in this record, for 1.85 in the one before: the times of this runtime are within 2% of that record's in 21
of the 30 workloads, and the reference's own are within 1% of theirs in 17. The generic loop's new lines, a
revision between the two, cost nothing: [103 of 112](conformance-loops-paired.json) within 3%.

## Against C Lua

The [four-engine comparison](conformance-reference.jsonl) was run again, nine samples of each of the 30 shared
workloads. **The median was 1.88 times C Lua 5.5.1, as it had been, and is 1.85 after the two instructions**, in
[the record](conformance-instructions-reference.jsonl) the figures that follow are of. Array writes went from
2.11 times C to 1.73; `gmatch` went from 1.63 to 1.89 and a failed protected call from 1.55 to 1.63. Still above
twice C: the float loop 3.07, Lua calls 2.43, host reentry 2.38, host calls 2.36, closure calls 2.23, a string
method 2.22, varargs 2.11, tail calls 2.10, `string.sub` 2.10, multiple results 2.08 and `string.byte` 2.02.
Four workloads are faster than C: `string.format` 0.57, string comparison 0.70, `string.upper` 0.92 and the
generic loop 0.92.

## The rest of the suite

Of 112 benchmarks, 80 moved by less than 3% and 91 by less than 5%. **The interpreter's own programs are as
fast or faster**: array writes 19% faster, since a store to a field of a local is two instructions fewer;
string comparison 10%, a read of a missing key 7%, closure calls 6% and method calls 4%.

Three benchmarks say more about the machine than the code:

- **`string.sub`** takes 197 to 234 µs from one run to the next of one binary, the baseline too. The records
  show it 12% slower once and 6% once.
- **`table.insert` at the front** of 200 elements is steady for a binary and differs between binaries by up
  to 35%, moving with revisions that touched no table code: 280 µs at `c9f55dc`, 330 µs once the io library
  was added, 375 µs now. Each element is moved by a call across the package boundary, and the loop is as fast
  as the code around it happens to be laid out. [What is missing](../TODO.md) names the cure, a table checked
  once and then moved in one piece.
- **`ValueCopy`** is one large copy, as before.

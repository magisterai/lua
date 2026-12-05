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

**The new instruction is not a case of the interpreter's switch.** As a case it left the loop that reads a
field 3.9% slower in two records of nine and eleven pairs; reached through the default branch it leaves
that loop 1.8% slower. Two programs differ between these two builds by more and in both builds, a string
method call 5% slower and a closure call 3%: both are faster than at `c9f55dc`, and have moved by as much
between builds that changed nothing they run.

## Against C Lua

The [four-engine comparison](conformance-reference.jsonl) was run again, nine samples of each of the 30 shared
workloads. **The median is 1.88 times C Lua 5.5.1, as it was.** Array writes went from 2.11 times C to 1.71;
`gmatch` went from 1.63 to 1.93 and a failed protected call from 1.55 to 1.64. Still above twice C: the float
loop 3.06, Lua calls 2.42, host reentry 2.39, host calls 2.36, closure calls 2.17, a string method 2.15, tail
calls 2.13, varargs 2.11, multiple results 2.07 and `string.byte` 2.02. Four workloads are faster than C:
`string.format` 0.56, string comparison 0.69, `string.upper` 0.92 and the generic loop 0.95.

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

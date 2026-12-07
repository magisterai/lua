# The call path

A Lua call and its return cost about 10 ns against C Lua's 4, and calls were the top of the list of gaps:
Lua calls 2.44 times C, closure calls 2.24, varargs 2.09, multiple results 2.08. This is the record of what
was tried, of the two guesses that measuring ended, and of what the compiled code showed instead.

## Method

Apple M4 Pro, macOS, Go 1.27.1. Every comparison is the paired suite: the build before and the build after,
nine times each, in alternation. The steps were measured on the interpreter's programs, and the result on
the whole suite. The four-engine comparison took nine samples of each of the 30 shared workloads, for the
build before and the build after one after the other.

## Two guesses, measured first

Two things this runtime does and C Lua does not looked like the cost: it counts the instruction budget on
every instruction, and it clears the registers of a new frame on every call. A build without each said how
much there was to gain before anything was built.

| Removed | Numeric loops | Lua calls | All programs |
| --- | ---: | ---: | ---: |
| [the budget's count](call-path-no-budget-paired.json) | -0.7 to +1.6% | -2.9 to +0.7% | -9.1 to +2.9% |
| [the clearing of a new frame](call-path-no-clearing-paired.json) | -4.0 to +0.5% | -0.3 to +3.0% | -4.0 to +3.0% |

Neither is worth having. Without the count most programs are within 2%, and the few that are not follow no
rule: field reads are 9.1% faster compiled from source and 0.5% from a hand-made routine that runs the same
instructions. A count kept in a register and a store of nil to each of a few registers cost nothing that can
be told from the layout of the code on this machine. That also ends the thought of laying a callee's
registers over its arguments, as C Lua does: it would save the copy of the arguments, which is the same kind
of work.

## What the compiled code showed

The function a call enters through, `enterFixed`, was 864 bytes of machine code. Read, it did three things
the source does not show.

- **It stored seven values it never read back.** Go keeps a value that is live across a call in memory, and
  stores it where every path that reads it again has passed. `enterFixed` called `growStack` on one rare
  path and `growFrames` on another, with the usual path between them, so the stores stood on the usual path.
- **It built the frame record twice.** `append(frames, callFrame{...})` zeroed 64 bytes of the Go stack,
  filled them, asked whether the collector was marking, and copied them into the slice.
- **It read the stack's address again for each argument.**

`finish`, which a return goes through, stored four values the same way, for the block copy and the block
clear that only a return of many results needs.

So the usual call and the usual return were written to make no call of their own. Each makes one test for
everything that is not usual and hands it to a second function as the last thing it does. The frame record
is written field by field where it stands.

| Step | Lua call | Closure call | Method call | Multiple results | Varargs | Host call |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| [`enterFixed` without calls](call-path-step-lean2-paired.json) | -11 to -19% | -12% | -9% | -11% | -1% | 0% |
| [a routine's code and sizes read directly](call-path-step-hop-paired.json) | -2% | -2% | -5% | -3% | -2% | -1% |
| [`finish` without calls](call-path-step-ret-paired.json) | -3% | -4% | -5% | -8% | -2% | +2% |
| [the host frame in place](call-path-step-host-paired.json) | -1% | 0% | +3% | 0% | +1% | -5% |
| [the general entry's frame in place](call-path-step-general-paired.json) | 0% | 0% | 0% | +1% | -5% | 0% |

The first row is against the build before, and has the frame written in place as well; each other row is
what its step added to the rows above it. The second step is one pointer less on the way to a function's
instructions: a loaded routine now holds its code and its two sizes itself, where a call read them through
the compiled routine it points to.

`enterFixed` is 608 bytes, `finish` 528 for 880, `callHost` 1,488 for 1,648 and `enter` 2,432 for 2,608.
The interpreter's loop is the 10,400 bytes it was.

## Result

[Against the build before](call-path-paired.json):

| | Before | After | Change |
| --- | ---: | ---: | ---: |
| Lua call, compiled from source | 75.5 µs | 59.1 µs | -22% |
| Lua call, from a hand-made routine | 89.9 µs | 75.4 µs | -16% |
| Multiple results | 88.6 µs | 71.6 µs | -20% |
| Closure call | 79.9 µs | 66.2 µs | -17% |
| Method call | 133.9 µs | 113.7 µs | -15% |
| Varargs | 140.2 µs | 125.8 µs | -10% |
| Recursion through a captured variable | 367.9 µs | 337.5 µs | -8% |
| A callback into Lua | 204.1 µs | 188.2 µs | -8% |
| A protected call that fails | 26.9 µs | 24.9 µs | -8% |
| Host call | 69.6 µs | 66.8 µs | -4% |
| An empty Lua call from Go | 25.8 ns | 24.3 ns | -5% |

Three loops that make no call are slower: the `while` loop by 3.2%, branches by 3.6% and string comparison
by 4.5%. They run the same instructions as before, in a loop of the same size, whose first instructions are
one fewer. A build that [left the loop byte for byte as it was](call-path-step-nohop-paired.json) had the
`while` loop at +0.7% and method calls 5% faster, not 15%. This is
[the layout of the loop](conformance.md#two-instructions-and-what-they-did-to-the-loop) again, and the
exchange was taken.

Of the suite's 112 benchmarks 73 are within 3% and 94 within 5%. Calls to a function with 128 registers more
than it needs measured 9% slower and, [measured again](conformance.md#the-rest-of-the-suite), 0.1%. A new
state allocates 48 bytes more, for the three fields a loaded routine gained. The
[library benchmarks](call-path-library-paired.json) are within 4.1%, but `table.sort` with a comparator,
which is 5.7% faster for the calls it makes.

Against C Lua the median over the 30 shared workloads goes from [1.83](call-path-before-reference.jsonl) to
[1.75](call-path-reference.jsonl):

| | Before | After |
| --- | ---: | ---: |
| Lua call | 2.44 | 1.95 |
| Closure call | 2.24 | 1.79 |
| Multiple results | 2.08 | 1.66 |
| Method call | 1.90 | 1.62 |
| Varargs | 2.09 | 1.93 |
| A callback into Lua | 2.47 | 2.25 |
| Host call | 2.38 | 2.26 |
| Tail call | 2.12 | 2.02 |

In the comparison's binary the numeric loop is 4.9% slower, the array loop 6.9% and the sparse table 5.1%,
where the paired suite has the same three within 1.2%. That binary is laid out on its own.

## What is left

A call and a return still leave the interpreter's loop and come back to it, and each time the loop reads the
frame, the routine, the code, the constants and the registers again and stores seven of them for the calls
it may make. That is what a Lua call costs now beyond C's. Writing the call into the loop was
[tried before and was slower](../documentation/architecture/execution.md#dispatch-decision). Host calls
keep what they work with across the callback, which nothing written here can change.

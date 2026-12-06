# The `lua` command, and what it asked of the runtime

The [`lua` command](../documentation/architecture/command.md) is a host like any other, so it costs a script
nothing. What it needed of the runtime does touch code a script runs through: an error raised with no value
keeps its nil until a message handler has seen it, a host function has a message handler for the call it
makes, a context can raise an error where it would end the call, and a function can close the state. This
is the record of what those cost.

## Method

Apple M4 Pro, macOS, Go 1.27.1. The [paired suite](command-paired.json) ran the build before and the build
after nine times each, in alternation, and the [libraries](command-library-paired.json) likewise. The
[four-engine comparison](command-reference.jsonl) took nine samples of each of the 30 shared workloads.

## Result

**Nothing a script runs is slower.** Of the suite's 112 benchmarks 96 are within 3% of the build before and
100 within 5%. The interpreter's own programs are within 2%: the five source workloads between -0.1% and
+1.4%, a call from the host 26 ns as before, a protected call that fails 26.8 µs as before. The library
benchmarks are within 3.5% but one, `utf8.len` at +5%, which no change is near.

Outside 5% are the benchmarks that say more about the machine than the code, as in
[the record before](conformance.md#the-rest-of-the-suite): `ValueCopy`, one of the register benchmarks, and
the table lookups of 2.5 and 5 ns, whose medians are the same to a tenth of a nanosecond while their paired
differences run from -1% to +11%, as they ran from -13% to +10% between two builds in the record before.

**Against C Lua the median is 1.89, as it was.** This runtime's times are within 2% of the last record's in
22 of the 30 workloads, and C Lua's own in 25. One moved: the array loop takes 19.5 µs for 18.4 in the
comparison's binary, 1.89 times C for 1.79, and its nine samples run from 18.4 to 19.6 where they ran from
17.9 to 18.6. A second run gave the same. In the paired suite the same loop is unchanged, at +0.2%.

## Method calls, and where a check is written

The first build made method calls a fifth slower, 159 µs for 132, and nothing else. No change was near a
method call. Seven builds, each with one change undone, placed it:

| Undone | Method calls |
| --- | ---: |
| nothing | +19.7% |
| the check of a context that raises, in the function a spent slice arrives at | +21.9% |
| the three additions to the function a call from Go goes through | +20.7% |
| the host's handler, in the search for a message handler | +19.1% |
| standard input for `loadfile` and `dofile` | +1.2% |
| the nil an error is raised with | -0.5% |
| the test of the error, in the function a spent budget arrives at | +0.6% |

The three that did nothing each make their function 64 bytes shorter. The three that cured it change the
size of theirs by 32 or 48 bytes, or by several at once. So what matters is where the code after them lands
within 64 bytes, and none of the three is code a method call runs. No one function's position tells the fast
builds from the slow: the interpreter's loop stands at the same address in two fast builds and two slow.

The test of the error is now a function of its own, `leavesFunction`, kept out of line and written near the
end of the package, which leaves the function that calls it the size it was. Method calls take 133.7 µs for
131.1, within what two runs differ by.

This is the third time [the layout of the code](conformance.md#two-instructions-and-what-they-did-to-the-loop)
has decided a benchmark, and the first time the code that moved was not the interpreter's. The array loop of
the comparison's binary is likely the same thing in another binary, and was left: each arrangement tried is
a new draw for both binaries.

## The speed problems reported against go-lua

Two of [the reports against Shopify's go-lua](../library/conformance_reports_test.go) are about speed, so
they are timed and not compared. Neither is a problem here.

| | C Lua 5.5.1 | This runtime |
| --- | ---: | ---: |
| 50,000 string keys stored | 11.5 ms | 21.9 ms |
| the table traversed 20 times with `pairs` | 30.6 ms | 28.3 ms |
| the table traversed once with `next` by hand | 1.5 ms | 2.3 ms |
| 200,000 calls that each create and close a closure, first batch | 18.4 ms | 21.7 ms |
| the same, eighth batch in the same state | 17.8 ms | 20.9 ms |

A traversal is linear in the size of the table, and a state does not slow as closures come and go.

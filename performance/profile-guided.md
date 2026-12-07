# A profile for the compiler, and what it pointed at

Go compiles a program differently when it is given a profile of the program running: it inlines the calls
the profile shows to be hot, well past the size it would otherwise stop at, and lays the hot code out
together. This is the record of trying that on the runtime, of what the profile showed could be done by hand
for every program that embeds the runtime, and of the part of the profile that was kept.

## Method

Apple M4 Pro, macOS, Go 1.27.1. Every comparison is the paired suite: the build before and the build after,
nine times each, in alternation. The four-engine comparison took nine samples of each of the 30 shared
workloads. The profile is a CPU profile of the interpreter's own benchmarks, 33 seconds of them.

## The whole profile

A build with the whole profile is
[faster in the libraries and slower in the interpreter](profile-guided-whole-paired.json):

| | Change |
| --- | ---: |
| `string.upper` | -28% |
| `string.format`, `find`, `sub`, `match`, `byte`, a string method | -10 to -16% |
| `gsub`, `gmatch` | -8 to -9% |
| an empty call from Go, of a Lua function or a host function | -11 to -14% |
| a call of a host function | -4 to -8% |
| a Lua call, a closure call, several results | +4 to +7% |
| the `while` loop | +9% |
| a method call | +12% |
| a lookup in the hash part of a table, from Go | +13 to +24% |

Against C Lua the median goes from [1.88](profile-guided-before-reference.jsonl) to
[1.82](profile-guided-whole-reference.jsonl), with method calls 15% slower than without the profile. The
compiler had inlined 109 more calls into the interpreter's loop, which grew from 10,400 bytes to 18,832, and
the function a Lua call enters through grew from 864 bytes to 3,456. The loop is
[sensitive to how it is laid out](conformance.md#two-instructions-and-what-they-did-to-the-loop), and a
profile rearranges all of it.

## The profile in two parts

A profile can be cut down before the compiler sees it, and what is cut away the compiler treats as cold.
Two cuts say where the gain and the loss come from.

| | Library side only | All but the loop |
| --- | ---: | ---: |
| `string.upper` | -24% | -25% |
| `find`, `gsub`, `format`, `match`, `byte`, `gmatch` | -8 to -15% | -8 to -13% |
| `string.sub`, a string method | -2 to -4% | -8% |
| a call of a host function | +1 to +3% | -7 to -10% |
| a method call | -0.5% | +13% |
| the other Lua programs | within 2% | -9 to +4% |

[Library side only](profile-guided-library-side-paired.json) keeps the functions of package `library` and the
methods of `CallContext` they call. The interpreter's functions come out the size they were. [All but the
loop](profile-guided-outside-loop-paired.json) hides the loop and the functions a call enters and returns
through, which also come out the size they were, and method calls are 13% slower all the same.

So the gain in the libraries does not need the loss in the interpreter. What the compiler does with the
library side of the profile is inline the accessors of the exported interface, `StringArgument`,
`OptionalInteger`, `Return` and the rest, into the library functions that call them, and inline the pattern
matcher's helpers into the matcher.

## What could be done by hand

A program that embeds the runtime is built without this profile unless its author copies it. So what the
profile showed was done by hand where it could be, for every build.

**The accessors cannot be made to inline.** `IntegerArgument` with the usual case written first, an integer
that is there, and the rest left to a second function, costs the compiler 106 to 114 units against its limit
of 80. The call of the second function alone is 60 of them, and the test that the call context is the active
one, the bounds and the type are more than 20.

**The pattern matcher and the case functions could be made faster than the profile made them.** Each row
is the build with that step and the steps above it, against the build before any of them, on the string
workloads:

| Step | `upper` | `find` | `gsub` | `match` | `gmatch` |
| --- | ---: | ---: | ---: | ---: | ---: |
| `upper` and `lower` test each byte in line, not by a function passed to them | -24% | +1% | 0% | +2% | -1% |
| the depth of nested matches is an argument, where a `defer` counted it back | -25% | -10% | -10% | -5% | -5% |
| a class is a table lookup, and an item of one character has no end to look for | -23% | -19% | -16% | -12% | -6% |
| a search goes to the next place the pattern's first plain character stands | -24% | -39% | -16% | -11% | -5% |

The last applies to a pattern that begins with a character that is no class, set or capture and that no
`*`, `?` or `-` makes optional. The places skipped are charged to the instruction budget as the steps that
trying them took, so a search costs a script what it did.

## Result

[Against the build before](pattern-matching-paired.json), with no profile:

| | Before | After | Change |
| --- | ---: | ---: | ---: |
| `string.find` with a pattern | 216.0 µs | 129.5 µs | -40% |
| `string.upper` | 68.3 µs | 51.3 µs | -25% |
| `string.gsub` | 194.5 µs | 169.6 µs | -13% |
| `string.match` | 138.2 µs | 123.1 µs | -10% |
| `string.gmatch` | 348.3 µs | 325.2 µs | -7% |

Of the suite's 112 benchmarks 96 are within 3% and 103 within 5%. The interpreter's own programs are within
2%. Outside 5%, apart from the five above, are table lookups of 5 ns, which
[say more about the machine than the code](conformance.md#the-rest-of-the-suite). The
[library benchmarks](pattern-matching-library-paired.json) are within 3.5%.

[Against C Lua](pattern-matching-reference.jsonl) the median over the 30 shared workloads goes from 1.88 to
1.81. `string.find` goes from 1.66 times C's time to 1.04, `gsub` from 1.50 to 1.29, `match` from 1.77 to
1.55, `gmatch` from 1.88 to 1.82, and `upper` from 0.93 to 0.71.

The matcher gives the results it gave. Twelve comparison chunks were added for it, among them every class
against every character, and one more that gives 3,000 patterns and subjects put together at random to
`find`, `match`, `gsub` and `gmatch` and compares the sum of what they return and raise with C Lua's. The
same comparison was run once over 320,000 patterns, with no difference.

## The profile that was kept

The `lua` command is built with a profile, `cmd/lua/default.pgo`, which the Go tool finds by its name. It is
the library side only, recorded from the interpreter's benchmarks and the libraries' together after the
changes above. It makes the compiler inline 455 more calls, all of them in package `library`, in the
accessors and in the base library, and none in the interpreter, whose functions are the size they are
without it. On top of the changes above it [gives](library-profile-paired.json):

| | Change |
| --- | ---: |
| `string.format`, `find`, `match` | -8 to -9% |
| a string method, `gmatch`, `byte` | -6 to -7% |
| `sub`, `gsub`, `upper` | -1 to -2% |
| the Lua programs | -2.4 to +3.1% |
| an empty call from Go of a Lua function, of 25 ns | +5% |

and in [the libraries' own benchmarks](library-profile-library-paired.json):

| | Change |
| --- | ---: |
| `utf8.len` | -29% |
| `table.insert` at the front, `table.unpack`, `table.sort`, `table.move` | -10 to -13% |
| `math.random`, the math functions, `table.insert` and `remove` at the end | -8 to -12% |
| `table.sort` with a comparator, `table.concat`, `string.pack` | -2 to -5% |
| `table.pack`, `utf8.codes` | 0 to +3% |

This is most of what [moving the libraries onto the exported interface](restructuring.md) cost them. A
program that embeds the runtime gets it by copying the file into the directory of its own main package, or
by merging it with a profile of its own with `go tool pprof -proto`.

The profile is made so:

```sh
go test -trimpath -c -o lua.test .
go test -trimpath -c -o library.test ./library
./lua.test -test.run '^$' -test.bench 'Extended|Kernel|Source|Boundary|Control' \
    -test.benchtime 300ms -test.cpuprofile interpreter.pprof
(cd library && ../library.test -test.run '^$' -test.bench . \
    -test.benchtime 300ms -test.cpuprofile ../library.pprof)
go tool pprof -proto -show 'magisterai/lua/library\.|magisterai/lua\.CallContext\.' \
    interpreter.pprof library.pprof > cmd/lua/default.pgo
```

A profile holds the path of each binary it was recorded from. In the stored one the paths are cut down to
the names. A profile that is older than the code still helps where the code has not moved, so it wants
making again after a large change to the libraries, not after every change.

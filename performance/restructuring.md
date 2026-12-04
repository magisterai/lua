# Restructuring: performance

The revisions from `46c6b5b` on changed how the code is arranged and not what it does: a typed front end, one
table of operations, a regrouped state, the string, table, math and utf8 libraries in a package of their own
written on the exported interface, and environments made from the libraries a host lists. They were measured
only afterwards. Two of them had cost a good deal, and both costs are mostly taken back:

- **Interpreter loops were 5 to 10% slower** because the operations had been renumbered. They are back where
  they were.
- **The table functions were up to 93% slower** on the exported interface. They are now 5 to 20% slower, the
  math functions 9 to 16%, and the string functions that do least up to 9%.
- **A host's own table reads and writes are about 40% faster**, and passing 64 arguments or results 23 to 29%,
  from the same work on the exported calls.
- **Compiling is 5 to 8% faster** with the typed front end.

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage
collection. The machine was in light use by other programs throughout, so a difference under 3% says little, and
the benchmarks that mostly allocate moved by up to 5% between runs of the same binaries. Every record alternates
the binary of commit `bfe8fee`, the last before the restructuring, with a later binary for nine pairs of 200 ms
samples.

- **[First](restructuring-first-paired.json).** The full suite, as the restructuring stood before any of it was
  measured.
- **[Final](restructuring-paired.json).** The full suite, after the changes described here.
- **Libraries, [before](restructuring-library-first-paired.json) and [after](restructuring-library-paired.json)
  the checked calls were shortened.** Thirteen programs that spend their time in one table, math or utf8
  function each. The suite had none; they are now `BenchmarkLibrary` in package `library`. The baseline binary
  ran the same programs from a file added to its tree. The earlier record already has the first two of the
  changes below, to results and to integer arguments, which the string functions showed first.

The commit that introduced each cost was found by running the affected benchmarks on a binary of every commit.

## The numbering of operations

The commit that described every operation in one table also listed the operation constants by family, which
renumbered them. The interpreter's switch is compiled to a jump table over those numbers, and the new numbers
moved its cases. Nothing else in the loop had changed:

| Benchmark | Baseline | Renumbered | Change | Numbered as before | Change |
| --- | ---: | ---: | ---: | ---: | ---: |
| Numeric kernel | 22.53 µs | 24.67 µs | +9.4% | 22.73 µs | +0.1% |
| While loop | 18.54 µs | 20.41 µs | +9.3% | 18.57 µs | -0.2% |
| Sparse table | 26.92 µs | 28.79 µs | +7.5% | 27.52 µs | +2.6% |
| Missing key | 43.39 µs | 46.36 µs | +7.1% | 44.11 µs | +0.9% |
| Field source | 19.21 µs | 20.51 µs | +6.7% | 19.61 µs | -0.2% |
| Array kernel | 29.39 µs | 31.81 µs | +6.6% | 30.35 µs | +2.2% |
| Field kernel | 42.16 µs | 45.16 µs | +6.3% | 42.91 µs | -0.3% |
| Array source | 18.44 µs | 19.57 µs | +5.7% | 19.24 µs | +2.1% |
| Array write | 36.75 µs | 38.70 µs | +4.6% | 37.33 µs | +0.9% |
| Numeric source | 11.93 µs | 12.55 µs | +4.5% | 12.25 µs | -0.9% |

The constants keep the numbers they had, in the order the operations were added. The table that describes them
is indexed by name and still lists them by family.

## The libraries on the exported interface

Inside the runtime a library function read its arguments, compared values and stored elements with calls that
trusted what the interpreter had already checked. In their own package the libraries use the calls an
embedder's functions use, and each of those checks that the context is active and that every value belongs to
the state and is alive. The checks themselves are a few comparisons. What cost was how they were reached:

- **A value was checked by a call** even when it was a number, which needs none. The check now inlines, and only
  an object goes on to be looked up.
- **A key was normalised by a call** although an integer or a string is already in its final form.
- **Returning values, reading an integer argument and comparing two values** each passed through a second
  exported call that checked again.
- **Reading or writing an array element** went through the general table read and write. Both now try the
  array part first, as the interpreter does.
- **The text of a string** was found by checking the string and then looking it up again.

| Library program | Baseline | Checked by calls | Change | Now | Change |
| --- | ---: | ---: | ---: | ---: | ---: |
| `table.insert` at the front | 254.0 µs | 494.9 µs | +93.4% | 291.6 µs | +11.6% |
| `table.move` | 6.40 µs | 12.34 µs | +91.6% | 7.49 µs | +15.8% |
| `table.sort` | 139.4 µs | 223.5 µs | +60.1% | 166.2 µs | +16.2% |
| `table.concat` | 9.98 µs | 14.55 µs | +45.4% | 11.89 µs | +14.4% |
| `table.unpack` | 137.2 µs | 185.6 µs | +35.0% | 137.6 µs | -1.9% |
| `table.insert` and `table.remove` at the end | 105.5 µs | 134.3 µs | +27.4% | 130.6 µs | +20.5% |
| `table.pack` | 167.7 µs | 197.8 µs | +18.6% | 191.6 µs | +5.3% |
| `table.sort` with a comparison function | 427.9 µs | 493.7 µs | +15.9% | 458.2 µs | +4.6% |
| `math.random` | 28.03 µs | 31.35 µs | +12.1% | 33.00 µs | +15.8% |
| `math.floor`, `math.max`, `math.abs` | 75.26 µs | 83.42 µs | +10.4% | 84.44 µs | +9.2% |
| `utf8.len` | 292.6 µs | 315.7 µs | +6.3% | 321.2 µs | +6.7% |
| `utf8.codes` | 27.40 µs | 28.45 µs | +3.9% | 30.34 µs | +8.0% |
| `string.pack` and `string.unpack` | 137.0 µs | 141.3 µs | +3.6% | 143.1 µs | +3.0% |

The two timed columns come from separate records, so their baselines differ by up to 9%; each change is against
its own. The string functions are in the full suite:

| String benchmark | Baseline | First | Change | Final | Change |
| --- | ---: | ---: | ---: | ---: | ---: |
| `s:len()` | 102.5 µs | 117.3 µs | +14.2% | 111.7 µs | +9.0% |
| `s:byte(i)` | 131.2 µs | 149.0 µs | +13.6% | 137.3 µs | +3.1% |
| `gmatch` | 283.7 µs | 305.4 µs | +7.8% | 308.4 µs | +8.1% |
| `format` | 71.37 µs | 75.61 µs | +5.9% | 75.64 µs | +4.8% |
| `gsub` | 183.5 µs | 192.3 µs | +4.5% | 188.8 µs | +2.5% |
| `find` | 203.1 µs | 210.6 µs | +3.9% | 210.2 µs | +2.6% |
| `sub` | 212.4 µs | 211.4 µs | +3.0% | 200.5 µs | -2.8% |

What remains is a call across the package boundary for each element, comparison and result, and a liveness
check of each object passed. [What is missing](../TODO.md) names what would remove most of it.

## What a host gains

The exported calls a host makes directly became cheaper by the same changes:

| Benchmark | Baseline | Final | Median paired change |
| --- | ---: | ---: | ---: |
| `State.Set` of an array element | 5.26 ns | 2.80 ns | -46.6% |
| `State.Get` of an array element | 4.50 ns | 2.58 ns | -41.7% |
| `State.Get` across the 18 table layouts | 4.3 to 8.7 ns | 2.5 to 5.3 ns | -39 to -42% |
| A call with 64 arguments | 128.3 ns | 90.7 ns | -29.1% |
| A call with 64 results | 154.3 ns | 118.9 ns | -23.4% |
| `State.Get` of a field | 6.03 ns | 5.22 ns | -16.1% |
| Building a table through `State.Set`, dense | 16.79 µs | 14.26 µs | -15.6% |

## The rest of the suite

Of the 122 benchmarks, 88 moved by less than 5% in the final record, and those outside it are the ones above,
the string functions, and benchmarks that this machine does not hold steady:

- **Compiling** was 4.6 and 7.4% faster in the first record and 6.8 and 8.1% faster in an intermediate one. The
  final record shows the numeric program unchanged and the call program 4.2% slower; a rerun of those two alone
  on the same binaries gave 6.4 and 5.3% faster. The front end did not change between those builds.
- **The first call on a new state** was 5.5 to 9.3% slower across the records and 3.1% in a rerun. No cause
  was found: on a binary of every commit it varied between 1% faster and 7% slower without a pattern.
- **Collection under churn** was 3.6 and 4.3% slower in the final record and within 2% in the others.
- **The copy and pointer representation benchmarks** do not run the runtime and moved by up to 17% in both
  directions.

Allocation counts did not change. A few byte counts rose by 1 to 39 bytes per operation.

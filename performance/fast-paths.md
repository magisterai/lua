# Fast paths: performance

This revision removes work from paths that had none to spare. Compiling is 42% faster, a failed protected
call 39%, a method call through `__index` 20%, and a callback into Lua 10%. Against C Lua 5.5.1 the median over
the 30 shared workloads goes from 2.04 times C to 1.88, and over 57 small programs from 2.14 to 1.91. Three
checks got slower by 3 to 5%. See [the design](../documentation/architecture/fast-paths.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage
collection, on a quiet machine. Three records were taken:

- **[Paired](fast-paths-paired.json).** The binary of commit `fe0fc52` and the new binary, alternated for nine
  pairs with 200 ms samples over the full suite. No threshold was changed.
- **Four engines.** Identical source in this runtime, C Lua 5.5.1, GopherLua, and Shopify go-lua:
  [before](fast-paths-reference-before.jsonl), five samples, and [after](fast-paths-reference.jsonl), nine.
- **[Survey](fast-paths-survey.txt).** [57 one-line programs](fast-paths-survey-programs.txt), 200,000
  iterations each, timed in this runtime before and after and in C Lua with `os.clock`. Each figure is the best
  of 21 runs. This is how the slow paths were found, and it is coarser than the other two: allocating programs
  vary by about 5% between runs.

## Where the time went before

The 30 shared workloads did not show most of it. The survey did:

| Program | Before | After | Change | Times C before | After |
| --- | ---: | ---: | ---: | ---: | ---: |
| `(i & 0xff) ~ (i >> 3)` | 19.80 ns | 7.17 ns | -64% | 5.98 | 2.17 |
| `i // 3` | 9.46 ns | 5.19 ns | -45% | 4.06 | 2.23 |
| `pcall` of a function that fails | 18.97 ns | 11.91 ns | -37% | 0.21 | 0.13 |
| Push two, pop one, on a table | 49.80 ns | 33.62 ns | -33% | 2.52 | 1.70 |
| `i % 7` | 7.47 ns | 5.15 ns | -31% | 3.26 | 2.25 |
| `i * 0.5` | 7.67 ns | 5.44 ns | -29% | 3.45 | 2.45 |
| `while flag do` | 7.67 ns | 5.44 ns | -29% | 1.66 | 1.18 |
| `while not done do` | 8.66 ns | 6.20 ns | -28% | 2.50 | 1.79 |
| `#t` | 7.92 ns | 5.71 ns | -28% | 2.13 | 1.54 |
| `t[#t + 1] = i` | 17.37 ns | 12.62 ns | -27% | 2.99 | 2.17 |
| `i / 3` | 6.18 ns | 4.71 ns | -24% | 2.78 | 2.12 |
| `while true do` | 7.78 ns | 5.95 ns | -24% | 2.34 | 1.79 |
| `if a and b then` | 6.43 ns | 5.13 ns | -20% | 2.14 | 1.70 |
| `x < i`, float and integer | 8.90 ns | 7.17 ns | -19% | 2.95 | 2.37 |
| `object:get()` | 32.73 ns | 27.08 ns | -17% | 2.62 | 2.17 |
| `table.insert(t, i)` | 34.40 ns | 28.50 ns | -17% | 2.30 | 1.91 |
| `__add` handler | 46.35 ns | 40.09 ns | -14% | 3.71 | 3.21 |
| `__index` handler | 43.53 ns | 37.75 ns | -13% | 3.48 | 3.02 |

Programs more than three times C fall from 11 to 6, and more than two and a half times from 21 to 11. The six
that remain above three are the metamethod handlers (`__add`, `__lt`, `__call`, `__index`), recursion, and a
function that writes a captured variable; the last two are the cost of a call. `pcall` and coroutines were
already several times faster than C Lua's, which unwinds with `longjmp`.

## Against the previous commit

Every change of 3% or more in the paired record, leaving out lookups that take under 10 ns, which move by 3% in
both directions, and the two unstable benchmarks named below:

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| Compile, call program | 8.27 µs | 4.77 µs | -42.1% |
| Compile, numeric program | 5.27 µs | 3.08 µs | -41.4% |
| Protected call, failure | 41.93 µs | 25.43 µs | -39.5% |
| Error value escaping to Go | 184.1 ns | 136.0 ns | -25.9% |
| Table build, ascending | 21.76 µs | 16.61 µs | -23.6% |
| Method call through `__index` | 168.5 µs | 135.4 µs | -19.7% |
| Branches | 35.32 µs | 31.45 µs | -10.9% |
| `string.sub` | 225.6 µs | 203.0 µs | -10.1% |
| Host reentry | 232.6 µs | 210.3 µs | -9.5% |
| Numeric loop, kernel | 24.48 µs | 22.44 µs | -8.4% |
| Array read, kernel | 31.73 µs | 29.51 µs | -7.1% |
| Empty Lua call from Go | 25.81 ns | 24.13 ns | -6.5% |
| Field read, kernel | 44.67 µs | 42.91 µs | -6.0% |
| Empty host call from Go | 27.35 ns | 25.77 ns | -5.4% |
| Sparse keys | 28.15 µs | 26.71 µs | -5.4% |
| While loop | 19.38 µs | 18.41 µs | -5.2% |
| Array read | 19.84 µs | 18.48 µs | -5.1% |
| Numeric loop | 12.65 µs | 12.35 µs | -4.4% |
| `string.byte` | 136.7 µs | 130.7 µs | -4.3% |
| Multiple results | 92.66 µs | 88.86 µs | -4.0% |
| Host call, kernel | 85.65 µs | 83.44 µs | -3.8% |
| Lua call | 79.13 µs | 76.64 µs | -3.2% |
| Error through host reentry | 338.1 ns | 349.8 ns | +3.3% |
| Field lookup, table only | 5.81 ns | 5.93 ns | +3.3% |

The numeric and array loops, the while loop, and the field read run almost no code this revision changed. They
moved in the other direction by as much across the commits before this one, and are largely the placement
effect recorded in earlier reports. Comparing two strings with `<` is 3.9% slower against C in the four-engine
record and was 5% slower in an earlier paired run: the complete comparison rule now tests the left operand's
type once, for strings and floats alike, where it tested for strings first.

Seven checks fail:

- **`ValueCopy`** and **activation with 128 registers** fail the timing gate. Both are unstable: run alone,
  either binary gives between 140 and 400 µs for the activation benchmark, and `ValueCopy` has failed this way
  in three records.
- **An error escaping to Go** allocates 200 bytes in 5 allocations, from 184 in 7. **An error passing through
  host reentry** allocates 320 bytes, from 256, in the same 10 allocations, and is the 3.3% above. The raised
  error grew from 32 bytes to 64 to carry what describing it later takes.
- Three allocation sizes rise by one to five bytes per operation, which is rounding.

## Against C Lua

Time relative to C Lua 5.5.1 on the shared workloads, where 1.00 is equal and lower is faster:

| Workload | Before | After | Workload | Before | After |
| --- | ---: | ---: | --- | ---: | ---: |
| Protected call, failure | 2.69 | 1.55 | Branches | 2.08 | 1.89 |
| Method call | 2.38 | 1.95 | `string.byte` | 2.09 | 1.94 |
| Host reentry | 2.99 | 2.53 | Closure call | 2.33 | 2.21 |
| Lua call | 2.50 | 2.42 | Host call | 2.53 | 2.45 |
| Numeric loop | 1.57 | 1.49 | String compare | 0.77 | 0.81 |

The median over the 30 is 1.88. Still above twice C: the float loop 3.04, host reentry 2.53, host calls 2.45,
Lua calls 2.42, closure calls 2.21, `string.sub` 2.17, varargs 2.14, array writes and string method calls 2.11,
tail calls 2.10, and multiple results 2.05.

## What was tried and dropped

- **Comparing floats inside the interpreter loop.** It made the float comparison a little faster and the while
  loop 5% slower, by moving code that loop does not run. The comparison is decided at the top of the
  out-of-line rule instead.
- **Starting an appended array at four slots.** A workload of many one-element tables allocated 17% more.
- **Doubling an array from any size.** A table that began with seven slots held 3,584 where 2,048 would do.
  Growth goes to a power of two.
- **Eight more bytes in every table**, for the length hint. A collection cycle over a million tables took 60%
  longer. The hint now fits in the object's existing size.

## Where it stops

The remaining gaps are structural. A call costs what it cost, and the metamethod and float figures follow
from decisions this revision does not reopen: an explicit frame per call, a fallback reached by a rule
failing, and a value whose payload Go will not load as a float without `unsafe`. Two things the survey found
were left alone because they are larger changes with their own risks: joining three or more values with `..`
in one step, and `and` and `or` used for a value.

## Verification

The ordinary suite, the race suite, and the reference tests pass, with 1,788 comparison chunks against C Lua
5.5.1. C Lua's own suite stands where it stood, 8 of 26 files; one of its files is what caught the temporary
left reachable by a tested condition. Eight fuzz targets ran for 40 seconds each without a failure.

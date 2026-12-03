# Host calls and string functions: performance

This revision makes host functions run in their caller's registers and removes most of the allocation from the
string library. Host calls are 27–29% faster, protected calls 13%, and the string workloads 22–63%. Against
C Lua 5.5.1 a host call goes from 3.5 times slower to 2.5, a string method call from 4.4 to 2.1, and
`string.format` and `string.upper` are now faster than C. See [the design](../documentation/architecture/host-calls.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage collection,
on a quiet machine. The [paired record](host-calls-paired.json) alternates the binary of commit `823cbc7` and
the new binary for nine pairs with 200ms samples, over the benchmarks both binaries have. No threshold was changed.

The four-engine comparison runs identical source in this runtime, C Lua 5.5.1, GopherLua, and Shopify go-lua.
[Before](host-calls-reference-before.jsonl) is five samples of the previous commit with the new string
workloads added; [after](host-calls-reference.jsonl) is nine samples. Shopify go-lua does not implement string
patterns, so four workloads are recorded as unsupported for it.

## Against the previous commit

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| Source host calls | 109.4 µs | 77.4 µs | -29.43% |
| Kernel host calls | 115.8 µs | 84.7 µs | -27.01% |
| Protected call, success | 210.8 µs | 184.1 µs | -12.53% |
| Host reentry | 252.5 µs | 228.9 µs | -9.58% |
| Protected call, failure | 46.08 µs | 43.41 µs | -5.20% |

Of 96 benchmarks, 95 pass the timing gate. The record shows `ValueCopy` 35.6% slower, a benchmark that copies
values and runs no code this revision changed. Fifteen pairs of the value benchmarks alone measured it at
-0.90%; the record caught a disturbance. It is left in the record as measured.

The first version of this change made table reads about 5% slower: the test for a string operand was compiled
into the table read path. It is out of line now, and field reads, hash misses, and method calls measure within
3% of the previous commit.

The string workloads did not exist in the previous commit's binary, so they are not in the paired record. In
the four-engine runs below this runtime's own times fell by 22% (`gmatch`) to 63% (`format`).

## Against C Lua

Time relative to C Lua 5.5.1, where 1.00 is equal and lower is faster:

| Workload | Before | After | Workload | Before | After |
| --- | ---: | ---: | --- | ---: | ---: |
| Host call | 3.50 | 2.51 | String method call | 4.42 | 2.12 |
| Host reentry | 3.06 | 2.80 | `string.byte` | 3.68 | 2.07 |
| Protected call, success | 2.15 | 1.92 | `string.sub` | 3.25 | 2.10 |
| Protected call, failure | 2.96 | 2.69 | `string.format` | 1.66 | 0.64 |
| | | | `string.find` | 2.25 | 1.60 |
| | | | `string.match` | 2.09 | 1.70 |
| | | | `string.gsub` | 1.81 | 1.43 |
| | | | `string.gmatch` | 1.99 | 1.65 |
| | | | `string.upper` | 1.73 | 0.91 |

Across all 30 shared workloads the median is 2.09 times C, from 2.14. The workloads this change does not touch
are where they were: the numeric loop 1.59, field reads 2.95, Lua calls 2.50, the float loop 3.26, and method
calls through `__index` 2.99 in this run and 2.73 in the one before, with the paired comparison showing no
change.

GopherLua is 2.6 to 27.7 times slower than C on these workloads and Shopify go-lua 2.8 to 24.5.

## What made the difference

- **In-place host calls.** A host function called with a fixed number of arguments used to get a frame above its
  caller's registers, with the arguments copied in, and the interpreter loop then came round again to run it.
  It now runs where its arguments already are and returns before the loop continues.
- **String method lookup.** `s:upper()` used to fail a table read, leave the loop, and come back through the
  fallback. The read path now answers it, and remembers which slot of the string metatable holds `__index`.
- **Trusted results.** Library functions write their results without the validation the public `SetResult`
  performs on a host's values.
- **Allocation.** `format` writes into a stack buffer and formats plain `%d` and `%s` itself; `upper`, `lower`,
  `reverse`, and `gsub` build in a stack buffer and look the result up among interned strings before making a
  Go string; pattern matchers are reused. The format workload went from 6,929 allocations per run to none.

## Limits of these measurements

The before column of the four-engine table has five samples and the after column nine. The string workloads
are short loops over small strings; they measure call overhead more than the functions' inner loops.

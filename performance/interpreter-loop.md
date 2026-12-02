# Interpreter loop: performance

The single-switch interpreter loop keeps the active frame's state in locals and decides common operand kinds with
shared inlined rules. The 18 source programs run 6–53% faster than the previous build. The first version's complete
timing gate did **not** pass: two value microbenchmarks that execute none of the changed code failed it. Both are
examined below. An external review then found two unmeasured regressions, in cold start and in calls to large
functions. The [corrected build](#corrected-build) fixes both, and its paired record passes all 87 checks.

See [the review](../documentation/architecture/interpreter-loop-review.md) for the design, the rejected
alternatives, and the safety and sandbox review.

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor, normal garbage collection, and no
race or coverage instrumentation. The [paired record](interpreter-loop-paired.json) alternates the saved previous
binary and the final binary for nine pairs with 200ms samples across all 87 cases. Executable hashes and build
settings are recorded. No other builds, tests, or benchmarks ran alongside. No threshold or baseline was changed.

## Before and after

| Source workload | Before, µs | After, µs | Median paired change |
| --- | ---: | ---: | ---: |
| Numeric | 34.036 | 17.504 | -48.62% |
| Array | 48.537 | 23.612 | -51.39% |
| Field | 54.156 | 33.664 | -37.81% |
| Lua calls | 128.249 | 77.600 | -39.47% |
| Host calls | 135.328 | 112.889 | -16.80% |
| Floating-point loop | 37.038 | 18.494 | -50.04% |
| Conditional branches | 72.975 | 41.613 | -42.82% |
| Array read/write | 88.119 | 41.250 | -53.15% |
| String-field miss | 75.581 | 47.339 | -37.42% |
| Half-dense integer keys | 66.492 | 31.843 | -52.11% |
| Captured helper call | 138.461 | 81.538 | -41.13% |
| Tail recursion | 3.138 | 2.281 | -27.42% |
| Variable arguments | 206.835 | 141.820 | -30.04% |
| Multiple results | 147.797 | 89.702 | -39.35% |
| String comparison | 63.330 | 39.852 | -37.25% |
| Protected success | 260.799 | 210.953 | -19.28% |
| Protected failure | 48.438 | 45.616 | -6.05% |
| Host reentry | 292.949 | 247.965 | -15.34% |

The five hand-authored kernels improve 21–49%, captured recursion 13–15%, and the four lifecycle cases 6–14%.
Public array and partition lookups improve 7–15% because `Get` shares the restructured table rules; the public
field lookup is flat. The collection cycle improves 4.6%. Table construction, traversal, compilation, and the
64-value boundary cases move by less than 2.1%.

Empty Lua and host calls through `State.Call` are slower: 22.11 to 23.81 ns (+7.30%) and 23.65 to 24.49 ns
(+3.32%). Each outer call now derives the frame locals once before its first instruction. Both pass the gate and
remain allocation-free; they are retained costs.

All allocation-count and byte checks pass. Warmed source and kernel workloads still allocate nothing.

## Failed timing checks

Eighty-five of 87 timing checks pass. The two failures are `BenchmarkValueCopy` (736.3 to 945.9 ns, gate ratio
+28.5%) and `BenchmarkValueIntegerRoundTrip` (0.27 to 0.33 ns, +20.5%). Neither benchmark enters the interpreter:
one copies a slice of values and the other constructs and reads one integer.

A [focused nine-pair rerun](interpreter-loop-value-confirmation.json) of the value benchmarks did not reproduce the
integer round-trip change (0.32 and 0.32 ns). The value copy failed again at +16.4%. Five further alternating runs
of that benchmark alone ranged from 630 to 943 ns for the previous binary and from 681 to 951 ns for the final
binary; two unrelated rebuilds fell in the same range. The benchmark's run-to-run spread within one binary exceeds
the gate. This matches the earlier value-copy records, and it does not establish that the copy is unchanged.
Both failing records are retained.

## Three engines

The [comparison record](interpreter-loop-reference.jsonl) uses the same harness and 18 programs as before: nine
samples per engine and program, 1,000 calls per sample after 50 warmups, rotating engine order. C Lua 5.5.1 uses
Apple Clang 21.0.0 with `-O2 -std=c99 -DMAKE_LIB -DLUA_USE_MACOSX`. The original Go fork targets Lua 5.1.
Values are median microseconds per call.

| Workload | Native C | Original Go | Current | Current ÷ C | Previous build |
| --- | ---: | ---: | ---: | ---: | ---: |
| Numeric sum | 13.469 | 91.159 | 17.546 | 1.30 | 33.486 |
| Dense array read | 15.057 | 118.534 | 23.629 | 1.57 | 49.480 |
| String-field hit | 14.464 | 142.273 | 33.795 | 2.34 | 54.103 |
| Lua helper call | 34.617 | 309.201 | 77.274 | 2.23 | 126.457 |
| Host callback | 33.937 | 286.856 | 106.013 | 3.12 | 132.103 |
| Floating-point loop | 13.107 | 92.948 | 18.473 | 1.41 | 36.877 |
| Conditional branches | 21.272 | 382.801 | 42.951 | 2.02 | 71.022 |
| Array read/write | 21.945 | 213.138 | 41.571 | 1.89 | 87.715 |
| String-field miss | 27.304 | 190.654 | 47.548 | 1.74 | 73.053 |
| Half-dense integer keys | 17.654 | 158.194 | 31.975 | 1.81 | 102.261 |
| Captured helper call | 38.826 | 334.241 | 83.247 | 2.14 | 134.388 |
| Tail recursion | 1.080 | 4.032 | 2.257 | 2.09 | 3.012 |
| Variable arguments | 68.033 | 481.697 | 139.411 | 2.05 | 198.676 |
| Multiple results | 45.977 | 384.627 | 90.237 | 1.96 | 144.179 |
| String comparison | 48.529 | 164.063 | 40.599 | 0.84 | 59.759 |
| Protected success | 113.906 | 621.502 | 216.286 | 1.90 | 259.912 |
| Protected failure | 17.023 | 460.833 | 46.438 | 2.73 | 49.018 |
| Host reentry | 94.006 | 575.640 | 248.400 | 2.64 | 289.096 |

The previous-build column is the [protected-execution confirmation](continuations-reference-confirmation.jsonl),
recorded before table partitioning; part of the half-dense improvement belongs to that later revision. Current time
is 0.84–3.12 times native C, with a median of 1.99, against 1.06–5.79 before. The original Go fork takes 1.79–9.92
times our time. This is one complete run on one machine: repeat it before relying on a ranking. The programs cover
the supported subset, not full-language performance.

## Corrected build

The first version's records above did not measure a new state's first call or calls to callees with many
registers. `BenchmarkActivation` now does. These medians come from seven alternating runs of three binaries with
150ms samples: the previous build, the first version, and the corrected build. They are not paired-tool records.

| Measurement | Previous build | First version | Corrected build |
| --- | ---: | ---: | ---: |
| New state through first call | 701 ns, 6,696 B | 1,476 ns, 18,968 B | 1,024 ns, 12,056 B |
| 4,096 calls, about 3 registers | 128.5 µs | 77.9 µs | 78.4 µs |
| 4,096 calls, 16 extra registers | 150.6 µs | 107.0 µs | 95.6 µs |
| 4,096 calls, 64 extra registers | 251.8 µs | 221.0 µs | 142.7 µs |
| 4,096 calls, 128 extra registers | 279.5 µs | 359.3 µs | 251.3 µs |
| 4,096 calls, 250 extra registers | 253.4 µs | 606.5 µs | 293.8 µs |

The first version allocated the stack twice on a first call and initialized callee registers with a loop that
branched on every register. The corrected build reserves headroom so the first call allocates once, initializes
small callees with two plain loops, and routes callees with more than 128 registers through the general entry.
Two costs remain. A first call is 46% slower than the previous build and holds about 5 KiB more, which is the
register window. Calls to a 250-register function are about 16% slower than the previous build.

The [corrected paired record](interpreter-loop-followup-paired.json) repeats the nine-pair, 87-case comparison
against the same previous binary. Every timing and allocation check passes. `BenchmarkValueCopy` measured 860.8 ns
for the previous binary in this run, against 736.3 ns in the first, and the corrected build measured 770.8 ns.
The source rows of the table above are within 2% in this record, except variable arguments, which measured
147.0 µs against 141.8 µs. Empty outer Lua and host calls are 8.69% and 3.91% slower than the previous build.

The three-engine table predates the corrected build. Its programs moved by less than 4% in this record.

## Rejected measurements

- Writing the fixed Lua call inline, with frame locals reassigned in the loop, was 7–13% slower on the source
  workloads than calling `enterFixed` and restarting.
- A separate fast loop reached about 63 µs on Lua calls and 26 µs on field hits. It was rejected because every
  common operation then had two implementations.
- A one-multiply table hash saved about 3 µs on field hits and made keys differing only in high bits collide:
  20,000 such keys took 319 ms against 1.1 ms.
- Clearing callee registers in bulk for every size, or testing the size inside `enterFixed`, each cost about 6%
  on calls to small functions. Loops for every size stayed 53% slower than the previous build at 250 registers.
- Reading a fused comparison's register operand unconditionally was about 3% faster on the numeric loop and reads
  a slot outside the frame when the operand is a constant index.

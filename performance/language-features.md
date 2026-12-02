# Memory limits, loops, and metamethods: performance

This revision adds memory accounting, `for` loops, and metamethod dispatch, and converts the shared workloads to
`for` loops. Benchmarks whose workload did not change are up to 7.9% slower, and one allocation-size check fails.
The converted workloads are faster than their `while` forms because a numeric loop spends one instruction per
iteration. See [the design](../documentation/architecture/language-features.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal garbage collection.
The [paired record](language-features-paired.json) alternates the previous commit's binary and the final binary
for nine pairs with 200ms samples. It covers only benchmarks whose workload is unchanged: values, tables, the
hand-authored kernels, collection, compilation, boundaries, captured recursion, and activation. The source
workloads changed from `while` to `for`, so their old and new timings measure different programs and are not
paired. No threshold was changed.

## Unchanged benchmarks

Every timing check passes the 15% gate. The largest increases:

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| New state through first call | 1.007 µs | 1.074 µs | +7.86% |
| Collection cycle | 3.255 µs | 3.516 µs | +7.83% |
| Reentry error transfer | 333.4 ns | 353.1 ns | +6.73% |
| Kernel Lua calls | 86.167 µs | 91.613 µs | +6.25% |
| Captured recursion, 8,000 deep | 706.445 µs | 732.415 µs | +5.58% |
| Public array update | 5.14 ns | 5.38 ns | +4.73% |
| Public field lookup | 5.83 ns | 5.96 ns | +4.20% |
| Kernel field lookup | 41.346 µs | 42.754 µs | +3.35% |

Kernel numeric, array, and host-call workloads and the boundary calls move by less than 2%. Compilation is
9–13% faster. Table partition cases range from -4.2% to +3.5%.

One allocation check fails. A new state's first call allocates 12,776 bytes, up from 12,072: the state holds
the memory counters, iterator handles, and a pointer to the metamethod names.

These costs have known sources. Collection releases each swept object's charge. Calls check frame capacity so
frame storage stays inside the memory limit, and result delivery tests one more continuation tag. Table reads
and writes test for a metatable when a key is missing.

## While-loop workloads before conversion

Before the workloads were converted, seven alternating runs compared the previous commit with this revision on
the original `while` sources. These are not paired-tool records.

| Workload | Change | Workload | Change |
| --- | ---: | --- | ---: |
| Numeric | +4.6% | Half-dense keys | +6.4% |
| Array | +6.4% | Closure call | +7.7% |
| Field | +9.7% | Multiple results | +3.2% |
| Lua call | +2.9% | Branches | +6.2% |
| Host call | -0.5% | Array write | +4.5% |
| Float | +1.0% | Field miss | +6.1% |

Tail calls, variable arguments, string comparison, protected calls, reentry, and the boundary cases were within 1%.

The first complete version was 10–19% slower on these workloads. Two causes were found in the compiled code.
The failure path took three results from `fallback` inside the instruction loop, and two loop cases used the
instruction word after a call. Each forced the compiler to store a per-instruction value to the stack on every
instruction. Returning through `recover` and reading operands before calls removed both.

## Four engines

The [comparison record](language-features-reference.jsonl) uses the converted workloads: nine samples per engine
and program, 1,000 calls per sample after 50 warmups. C Lua 5.5.1 uses Apple Clang 21.0.0 with
`-O2 -std=c99 -DMAKE_LIB -DLUA_USE_MACOSX`. The original Go fork targets Lua 5.1 and Shopify go-lua targets
Lua 5.2; the [Shopify comparison](shopify-comparison.md) describes that engine and why its protected-failure
result is not comparable. Values are median microseconds per call.

| Workload | Native C | Original Go | Shopify | Current | Current ÷ C |
| --- | ---: | ---: | ---: | ---: | ---: |
| Numeric sum | 7.761 | 96.874 | 107.246 | 12.286 | 1.58 |
| Dense array read | 10.333 | 125.637 | 139.046 | 18.483 | 1.79 |
| String-field hit | 10.338 | 149.416 | 182.405 | 29.737 | 2.88 |
| Lua helper call | 31.275 | 311.076 | 300.113 | 76.981 | 2.46 |
| Host callback | 29.856 | 296.941 | 226.929 | 101.859 | 3.41 |
| While loop | 13.474 | 91.330 | 106.339 | 18.531 | 1.38 |
| Floating-point loop | 5.728 | 96.359 | 109.909 | 18.663 | 3.26 |
| Conditional branches | 16.943 | 388.383 | 417.854 | 35.524 | 2.10 |
| Array read/write | 17.461 | 219.415 | 222.844 | 37.104 | 2.12 |
| String-field miss | 23.493 | 200.814 | 186.583 | 41.380 | 1.76 |
| Half-dense integer keys | 13.524 | 170.827 | 257.165 | 26.992 | 2.00 |
| Generic for with ipairs | 38.097 | 377.046 | 205.088 | 37.115 | 0.97 |
| Captured helper call | 37.016 | 328.493 | 302.810 | 83.253 | 2.25 |
| Method call through __index | 70.486 | 576.005 | 710.315 | 198.340 | 2.81 |
| Tail recursion | 1.095 | 4.191 | 4.672 | 2.300 | 2.10 |
| Variable arguments | 64.397 | 482.156 | 459.745 | 138.442 | 2.15 |
| Multiple results | 43.307 | 389.526 | 378.268 | 91.121 | 2.10 |
| String comparison | 43.513 | 173.254 | 136.294 | 34.311 | 0.79 |
| Protected success | 97.741 | 596.890 | 845.297 | 209.728 | 2.15 |
| Protected failure | 16.322 | 458.500 | Not comparable | 46.428 | 2.84 |
| Host reentry | 83.359 | 567.758 | 663.144 | 245.140 | 2.94 |

Current time is 0.79–3.41 times native C, with a median of 2.12, and is the fastest Go engine on every program.
C Lua gained more from `for` than this runtime did: its loop instruction also avoids a budget check.

Two programs were improved after a first measurement. The `ipairs` loop took 138.8 µs when every step was a
host call; stepping the built-in iterators in place brought it to 37.1 µs. The method call took 280.9 µs when
each inherited lookup left the instruction loop; following `__index` tables inside the read, and writing an
existing field without a second lookup, brought it to 198.3 µs. The float loop is 3.26 times C. Its additions
move each operand between integer and floating-point registers, which is the likely cause; it is not confirmed.
This is one complete run on one machine. The programs cover the supported subset, not full-language performance.

## Constant keys

A later pass gave field writes, method lookups, global accesses, and table constructors a constant key operand
where they had loaded the key into a register first. The method-call program runs 10 instructions per iteration
instead of 12. Seven alternating runs against the previous commit measured the method call at 203.4 to 191.9 µs
(-5.6%) and the `ipairs` loop at 36.8 to 35.1 µs (-4.6%). The numeric and array loops measured 3–5% slower,
although their bytecode is unchanged; moving the new case within the switch did not change that. Other programs
were within 3%. A one-multiply hash for object keys was measured in the same pass and not adopted: it helped the
method call by a further 7% and slowed the single-field read by 7%.

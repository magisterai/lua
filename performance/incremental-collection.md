# Incremental collection: performance

This revision adds automatic incremental collection. Against the commit before it, 92 of 96 unchanged benchmarks
move by less than 5%, every timing check passes the 15% gate, and three allocation-size checks fail by small
amounts. A collector step pauses a program for 8–75 µs depending on heap size, where a full collection of the
same heaps takes 0.13–25 ms. See [the design](../documentation/architecture/collection.md).

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor and normal Go garbage collection.
The machine was not idle: its load average was between 3.7 and 4.9 throughout, so absolute times are roughly
10% higher than in earlier records and the paired changes carry about ±3% of noise.

The [paired record](incremental-collection-paired.json) alternates the binary of commit `e8f3f3c` and the final
binary for nine pairs with 200ms samples. The [pause record](incremental-collection-pauses.txt) is five runs of
`BenchmarkCollectionPause` and `BenchmarkCollectionAutomatic` on the final binary; neither benchmark exists in
the earlier commit. No threshold was changed.

## Unchanged benchmarks

The largest increases:

| Benchmark | Before | After | Median paired change |
| --- | ---: | ---: | ---: |
| Mixed table build and collect, hash only | 607.8 ns | 648.3 ns | +7.23% |
| Mixed table build and collect, array first | 476.7 ns | 520.3 ns | +6.93% |
| Method call through `__index` | 216.5 µs | 230.6 µs | +6.08% |
| Mixed table build and collect, array last | 516.3 ns | 539.0 ns | +5.33% |
| Captured recursion, 4,000 deep | 429.4 µs | 450.8 µs | +4.22% |
| Empty Lua call from the host | 27.58 ns | 28.35 ns | +3.93% |
| Source host calls | 117.5 µs | 122.4 µs | +3.80% |
| Host reentry | 273.7 µs | 284.6 µs | +3.71% |

The other source workloads range from -3.2% to +1.1%, the kernels from -1.5% to +0.7%, and compilation is
within 1%. An explicit collection cycle of 256 dead tables is +0.9%.

Three allocation checks fail. A new state's first call allocates 12,968 bytes, up from 12,776, because the state
holds the cycle's phase, work list, and deferred finalizer results. The long-string lifecycle allocates 74,201
bytes, up from 74,121. The 128-register activation rounds to 11 bytes per operation, up from 10.

These costs have known sources:

- **Mixed table builds** run one explicit collection per iteration on a heap of three objects. A cycle now sets
  up resumable traversal and ends with the atomic step an incremental cycle needs, about 40 ns in all.
- **Captured recursion** tests for the marking phase each time a captured variable closes.
- **Host calls** test the pacing threshold on entry and release callback roots on return.
- **Method calls** execute the same machine code as before. `execute`, `enterFixed`, `finish`, `enter`, and
  `read` are instruction-for-instruction identical between the last two builds, yet the first measures -0.1% and
  the second +3.7% to +6.1%. Only the functions' addresses differ. This is a placement effect, not a cost of the
  collector, and a later unrelated change may remove or reverse it.

Two regressions were found and removed during this work. Inlining the pacing test into the interpreter loop made
call-heavy workloads 5–7% slower; each allocating instruction now makes one out-of-line call that paces and
allocates. The explicit-collection benchmark was 8% slower, all of it in the table allocation it performs, until
the allocation's limit test and coloring test were split into inlined fast paths.

## Pauses

Each heap retains the stated number of two-slot tables. Grouped heaps hang them from a two-level tree of
100-element tables; the last heap holds them all in one array. A step is what a running program waits for.

| Heap | Steps per cycle | Typical longest step | Full collection |
| --- | ---: | ---: | ---: |
| 10,000 tables, grouped | 27 | 7.5 µs | 131 µs |
| 100,000 tables, grouped | 241 | 23 µs | 1.68 ms |
| 1,000,000 tables, grouped | 2,377 | 73 µs | 24.5 ms |
| 1,000,000 tables, one array | 2,362 | 54 µs | 18.7 ms |

The typical longest step is the longest step of the median cycle, taking the median of five runs. The longest
step of any cycle was 93–438 µs, which on this machine includes the scheduler: a probe of three cycles on the
100,000-table heap found no step above 20 µs. A step does a fixed 2,048 slots of work, and it gets slower on
larger heaps because each slot it marks is then a cache miss.

Before large tables were traversed in parts, the one-array heap's longest step was 3.6 ms, because a table was
traversed whole by the step that reached it. The grouped million-table heap's was 182 µs for the same reason: its
root table holds 10,000 groups.

Running a cycle in steps took 5–22% longer than the best of five full collections of the same heap.

One part of a cycle is still not bounded by the step size: the atomic step that ends marking is proportional to
the stack depth and to the size of weak tables, which it clears whole.

## Churn workloads

Each program runs 20,000 iterations and discards nearly everything it allocates. The time includes allocation
and the automatic collection that keeps it bounded.

| Workload | Time per run | Per iteration |
| --- | ---: | ---: |
| String concatenation | 2.13 ms | 107 ns |
| Table construction | 3.49 ms | 174 ns |
| Closure creation | 1.83 ms | 92 ns |

These have no earlier counterpart: without automatic collection the same programs grow without bound.

## Limits of these measurements

The machine was busy, so differences under 3% should not be read as real in either direction. Pauses were
measured by driving the collector directly, not from inside a running program. No program with a deep stack or
large weak tables was measured, and those are the two cases where the atomic step is longest.

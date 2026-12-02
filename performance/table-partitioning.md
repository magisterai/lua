# Table partitioning: performance and tradeoffs

The density-based table policy improves half-dense integer access and construction, and releases unnecessary
hash storage after dense keys migrate into arrays. It also adds work to lower-density construction.
The final 87-case comparison passes every allocation and retained-storage check, but **four lookup timing
checks fail**. Those failures are confirmed and remain visible; this is not an all-green performance result.

See [the architecture review](../documentation/architecture/table-partitioning.md) for the storage rules,
iteration invariants, border search, and rejected capacity-minimization design.

## Method

Measurements use the Apple M4 Pro, macOS, and Go 1.27.1, with one Go processor, normal garbage collection,
and no race or coverage instrumentation. The final comparison alternates saved before/after binaries for
nine pairs, with 150ms per benchmark sample. Executable hashes and build settings are recorded.
No other tests, builds, or benchmark processes run alongside these measurements.

The existing 45 cases remain. Forty-two cases add:

- Lookup and construction across six densities and three insertion orders: 36 cases.
- Complete traversal at three densities: three cases.
- Small mixed tables with the array key introduced first or last, plus a hash-only control: three cases.

The density matrix uses 2,048 integer keys, with strides 1, 2, 3, 4, 8, and 64: approximately 100%, 50%,
33.3%, 25%, 12.5%, and 1.56% occupancy of their integer range. Orders are ascending, reverse, and a fixed
PCG shuffle. Lookup uses the same permuted access order regardless of insertion order. Construction includes
explicit collection after each table, with arena initialization warmed before timing. Results are checked.

Thirty-nine cases report retained backing bytes: all lookup/build cases plus the three mixed-table cases.
This is array capacity × 16 bytes plus hash capacity × 32 bytes. It excludes table headers, arena chunks,
allocator size-class effects, process RSS, transient peak storage, and GC pause measurements. It describes
these fixtures, not every possible table distribution.

The existing gate rejects more than a 15% increase in the ratio of independent timing medians, or any increase
in median allocated bytes or allocation count. The new gate also rejects increased retained backing bytes
and missing/invalid retained measurements. Printed paired changes are medians of pairwise ratios and can
differ from ratios of independent medians. No threshold or historical baseline was relaxed.

## Main results

| Measurement | Before | After | Median paired time change |
| --- | ---: | ---: | ---: |
| Half-dense source program | 103.713 µs | 66.528 µs | -35.65% |
| Half-dense ascending construction | 78.685 µs | 19.415 µs | -75.29% |
| Half-dense ascending lookup | 8.84 ns | 5.04 ns | -41.37% |
| Half-dense traversal | 19.691 µs | 9.606 µs | -51.60% |
| Dense reverse construction | 107.426 µs | 40.960 µs | -61.81% |
| Dense traversal | 10.114 µs | 8.650 µs | -15.18% |
| Public dense-array lookup | 4.161 ns | 5.093 ns | +21.69% |
| Collection cycle | 3.196 µs | 3.390 µs | +6.46% |
| Table-allocation lifecycle | 9.938 µs | 10.436 µs | +5.99% |

The source case is named `Sparse` in the harness, but its even integer keys are **half dense**. The improvement
does not establish that arbitrary sparse tables improve. Lower-density construction takes approximately
11–13% longer in the final matrix, with unchanged allocation counts and storage.

All 87 allocation-count and byte comparisons pass, as do all 39 retained-storage checks. Successful warmed
source and kernel programs retain zero allocations. Eighty-three timing checks pass; the four failures are
public dense-array lookup and the three dense partition-lookup cases.

A separate nine-pair, 250ms confirmation reproduces the four lookup regressions at roughly 20–21% by independent
medians. The two relevant functions, State.Get and tableObject.get, have unchanged source and unchanged compiled
instruction sequences apart from relocated addresses. Their disassemblies are retained. Code placement is a
possible explanation, not an established cause. Do not dismiss this reproducible result as measurement noise
or alter source ordering solely to obtain a favorable binary layout.

The original five source workloads are nearly flat: paired changes range from +0.26% to +1.03%. The raw
interpreter path therefore does not show the same dense-array slowdown as the checked public-API microbenchmark.

| Original source workload | Before, µs | After, µs | Median paired change |
| --- | ---: | ---: | ---: |
| Numeric | 34.200 | 34.379 | +0.35% |
| Array | 48.699 | 48.913 | +0.26% |
| Field | 54.842 | 55.193 | +0.88% |
| LuaCall | 128.502 | 129.453 | +0.81% |
| HostCall | 135.171 | 136.420 | +1.03% |

## Density and order matrix

Every cell is before → after, using independent medians. Construction includes explicit collection.
Retained storage is measured after construction and excludes transient allocations.

| Stride | Insertion order | Lookup, ns | Construction, µs | Retained, KiB |
| --- | --- | ---: | ---: | ---: |
| 1 | ascending | 4.08 → 5.03 | 24.05 → 18.48 | 40 → 40 |
| 1 | reverse | 4.11 → 5.03 | 107.43 → 40.96 | 168 → 32 |
| 1 | shuffled | 4.24 → 5.01 | 106.64 → 40.99 | 168 → 32 |
| 2 | ascending | 8.84 → 5.04 | 78.69 → 19.41 | 128 → 64 |
| 2 | reverse | 8.81 → 5.04 | 77.45 → 69.95 | 128 → 64 |
| 2 | shuffled | 8.59 → 5.15 | 77.19 → 69.80 | 128 → 64 |
| 3 | ascending | 8.64 → 9.60 | 77.33 → 85.77 | 128 → 128 |
| 3 | reverse | 8.76 → 9.54 | 77.13 → 86.12 | 128 → 128 |
| 3 | shuffled | 8.62 → 9.41 | 77.03 → 86.19 | 128 → 128 |
| 4 | ascending | 8.79 → 9.48 | 77.17 → 86.09 | 128 → 128 |
| 4 | reverse | 8.78 → 9.42 | 77.73 → 87.15 | 128 → 128 |
| 4 | shuffled | 8.50 → 9.57 | 77.52 → 87.21 | 128 → 128 |
| 8 | ascending | 8.77 → 9.50 | 77.25 → 86.91 | 128 → 128 |
| 8 | reverse | 8.77 → 9.55 | 77.13 → 86.28 | 128 → 128 |
| 8 | shuffled | 8.56 → 9.39 | 77.24 → 86.60 | 128 → 128 |
| 64 | ascending | 8.68 → 9.59 | 77.37 → 87.55 | 128 → 128 |
| 64 | reverse | 8.86 → 9.38 | 77.64 → 86.22 | 128 → 128 |
| 64 | shuffled | 8.74 → 9.26 | 77.70 → 86.82 | 128 → 128 |

The dense ascending array keeps Go's ordinary amortized append capacity: 2,048 logical slots occupy a
2,560-slot backing array, or 40 KiB. Reverse and shuffled dense builds finish with exactly 2,048 array slots
and no hash storage. Previously, they retained a 4,096-slot empty hash beside the 40 KiB array: 168 KiB total.

Half-dense tables now occupy a 4,096-slot array, 64 KiB, instead of a 4,096-slot hash, 128 KiB.
The denser layouts improve traversal as well as lookup. The lower-density fixtures retain their hash layout.

Allocated bytes for dense reverse/shuffled construction fall from 381,936 to 98,048; allocation count falls
from 24 to nine. Half-dense ascending construction falls from 261,888 to 130,944 allocated bytes, with ten
allocations in both versions. Reverse/shuffled half-dense construction uses 196,352 bytes and ten allocations.

The three small-table controls retain their original allocation counts and storage:

| Small-table order | Before, ns | After, ns | Retained bytes, both |
| --- | ---: | ---: | ---: |
| Array key first | 398.8 | 402.1 | 272 |
| Array key last | 420.1 | 435.5 | 272 |
| Hash only | 485.4 | 520.6 | 512 |

## Three-engine source comparison

Two complete nine-sample runs compare identical source across this implementation, native C Lua 5.5.1, and
the pinned MagisterAI GopherLua fork. Each sample executes 1,000 calls after 50 warmups; most calls perform
4,096 inner iterations. Tail recursion uses 128 and protected failure uses 256. Setup, compilation, and process
startup are excluded. Engine order rotates and reverses, normal Go GC remains enabled, and each result is checked.
Go garbage from prior samples is collected before warmup. Native allocation counts are not measured.

C is built with Apple Clang 21, -O2, -std=c99, -DMAKE_LIB, and -DLUA_USE_MACOSX. Its adapter reports
`platform=macos; protection=_setjmp/_longjmp`. Reference commits and executable hashes are embedded in both
records, and the two runs use identical binaries.

| Workload | Current, µs | Native C, µs | Original Go, µs |
| --- | ---: | ---: | ---: |
| Numeric | 33.332 | 13.506 | 91.853 |
| Array | 49.275 | 15.115 | 118.281 |
| Field | 53.845 | 14.333 | 142.674 |
| LuaCall | 128.696 | 34.698 | 313.439 |
| HostCall | 135.943 | 33.524 | 297.485 |
| Float | 36.861 | 13.348 | 94.297 |
| Branches | 68.809 | 21.287 | 385.188 |
| ArrayWrite | 89.109 | 21.981 | 211.671 |
| HashMiss | 74.579 | 27.401 | 191.032 |
| Half-dense integer keys | 66.987 | 17.651 | 157.151 |
| ClosureCall | 136.383 | 39.003 | 334.479 |
| TailCall | 3.051 | 1.087 | 4.061 |
| Varargs | 211.280 | 68.009 | 497.926 |
| MultipleResults | 143.421 | 46.229 | 387.245 |
| StringCompare | 60.469 | 49.480 | 167.792 |
| ProtectedSuccess | 275.916 | 114.049 | 649.253 |
| ProtectedFailure | 50.841 | 18.971 | 478.491 |
| HostReentry | 299.177 | 92.792 | 578.460 |

These are confirmation-run medians. Both complete runs put native C first and this implementation ahead of
the original Go fork on all 18 workloads. The half-dense program now takes approximately 3.8 times C's time,
compared with about 5.8 times in the preceding protected-execution measurements. The paired comparison above
establishes the local improvement; absolute timings from separate runs should not be treated as paired samples.

The original fork implements a broader Lua 5.1 runtime; this remains a Lua 5.5 subset. These shared programs
do not establish full-language engine rankings. [First final run](table-partition-reference-final.jsonl) and
[confirmation](table-partition-reference-final-confirmation.jsonl) each contain 486 samples plus metadata.
The earlier table-partition-reference records precede the final small-table refinement and remain historical.

## Correctness and architectural review

Normal tests, race checks, vet, and native C Lua differential tests pass. Two bounded fuzz targets completed
1,401,392 executions during this revision, including a final partition-fuzz run after the small-table refinement.
Tests cover mixed numeric-key churn, float/integer equivalence, deletion while iterating, weak values, integer
weak keys, border predicates across both partitions, and integer overflow.

The table owns partition selection; the hash part owns probing and slot replacement. A scratch histogram is
computed only under storage pressure. There are no per-table density counters or extra counter updates on
ordinary writes and collector paths. Existing-entry updates and deletions never repartition, preserving
Next's ability to resume after deletion. Small mixed tables preserve compact arrays and reuse unchanged hashes.

The first prototype minimized exact rounded capacity. It repeatedly moved a few keys at a time while leaving
the hash nearly full, causing allocation and construction regressions. A 3/8 density threshold fixed that
problem, but half-dense ascending construction still allocated 49 times instead of ten. A separate 1/4 threshold
for an existing array prevents repeated temporary overflow hashes. The final refinement reserves eight array
slots only when they hold the entire table, and skips hash copying when no existing entry changes partition.

The next focused performance task is the checked host lookup path: isolate why the unchanged short call chain
is sensitive in the final binary, then measure any simplification across integer, float, string, missing, and
invalid keys. Preserve full validation and the raw interpreter path. After that, the next language milestone
is __index/__newindex using the existing continuation protocol.

## Preserved records and reproduction

- [Final 87-case comparison](table-partition-final-paired.json).
- [Four-case lookup confirmation](table-partition-lookup-confirmation.json).
- [Lookup assembly before](table-partition-lookup-before.asm.txt) and
  [after](table-partition-lookup-after.asm.txt).
- [Saved baseline source](table-partition-baseline-source.tar.gz).
- [Rejected rounded-capacity prototype](table-partition-pilot.json).
- [Density-only experiment](table-partition-density.json).
- [Growth-threshold experiment](table-partition-growth.json).
- [Earlier 84-case comparison](table-partition-reviewed-paired.json).
- [Focused small-table refinement](table-partition-mixed-check.json).

The earlier 84-case binary passes its timing gate, but precedes the small-table refinement and does not replace
the final 87-case result. The first two prototypes used a per-key testing helper in construction; the final
fixture calls State.Set directly. Their absolute construction timings must not be mixed with the corrected
growth/final records. All before/after comparisons within a record use identical benchmark fixtures.

To reconstruct the baseline, extract the saved source into an empty directory and copy the current
table_partition_benchmark_test.go into it. Build its test binary and the current test binary with the same
Go toolchain and settings. Then run from the current project:

```sh
go run ./tools/performance pair \
  -before /tmp/lua-before.test -after /tmp/lua-after.test \
  -count 9 -duration 150ms -output performance/results/table-partition-paired.json
```

See [the reference harness](../tools/reference/README.md) for the separate native/original-Go comparison.
Existing result files are not overwritten. The baseline archive excludes downloaded references and performance
records; it preserves the production implementation before this revision.


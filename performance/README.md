# Performance

Measurements cover the supported source workloads and matching hand-authored kernels, not a complete Lua
implementation. The refreshed four-engine comparison compiles identical source in every engine. Historical
kernel comparisons remain below, with their original methodology. None establishes general engine superiority.

## Parser memory

[Token storage](parser.md) stays the same size as a chunk grows. The lexer also skips the text of
long comments while counting lines. Compilation allocated 36 to 42% fewer bytes over three sets of
Lua sources. The syntax tree and the compiled program still grow with the code they represent.

## Script environments

[Building a script environment](environment.md) takes less time and allocates less Go memory.
The runtime reads function names and values together and sorts them in local buffers. Each script
still gets its own library tables. Five Invoker workloads took 13 to 17% less time inside the worker,
including compilation, execution and teardown. The measurements exclude process launch and network
requests. The paired suite now measures environment creation separately from running compiled code.

## Coroutine storage

The preceding record is of [coroutine storage kept for reuse](coroutine-storage.md). A coroutine took its
stack, 5.2 KB, its thread and its frames from Go's allocator and gave them back to Go's collector, and one
made with `coroutine.wrap` and run took 2.6 µs against C Lua's 0.13. The state's reserve now keeps the stack
and frames of a coroutine that ends and the thread of one the collector frees, and the next coroutine is
made of them. Making a coroutine and running it takes 184 ns, and a generator of ten values a third of the
time it took. Two workloads with coroutines joined the comparison with C Lua 5.5.1: over its 35 workloads
the median is 1.77 times C, and `CoroutineWrap` goes from 6.5 times C to 1.2. `coroutine.wrap` charged
32 bytes that were never given back, which the change brought out.

## The sweep

The record before is of [the sweep, and a state after a peak](arena-sweep.md). A sweep read every slot a
state had ever used, so a state that had held 100,000 tables and dropped them made a table of two fields in
248 ns where a new state made it in 49. An arena now keeps its flags apart from its slots, a sweep reads the
slots it releases and no other, and the chunks at the high end of an arena that held nothing for a cycle are
let go of. After a peak a table is made in 49 ns again, C Lua's 45, and a cycle over a million tables takes
18% less. A Lua call and a host call measure 3 to 4% slower for where the fields of a state now lie, and
the comparison with C Lua 5.5.1 is where it was, the median 1.76 times C. A finalizer that reaches the
memory limit now gets a collection, which the change brought out.

## Table storage

An earlier record is of [table storage kept for reuse](table-storage.md). No shared workload made a table,
and a constructor of two fields took 2.3 times C Lua's time, for the storage it took from Go's allocator and
gave back to Go's collector. A state now keeps the storage of the tables its collector frees, up to a bound,
and makes the next tables of it. A constructor of one to eight fields takes about half the time it took,
`table.pack` 27% less, and a table filled key by key after `{}` about half. Three workloads that make tables
joined the comparison with C Lua 5.5.1: over its 33 workloads the median is 1.76 times C, and a table of two
fields goes from 1.80 times C to 1.13. The record lists what else the search found, which is most of the
gaps now known.

## The call path

An earlier record is of [the call path](call-path.md). The usual call and the usual return were written to
make no call of their own, which keeps what they work with out of memory, and the frame record is written
where it stands. Lua calls are 16 to 22% faster, multiple results 20%, closure calls 17%, method calls 15%
and varargs 10%; three loops that make no call are 3 to 5% slower for where the loop's code now lies. The
median against C Lua 5.5.1 goes from 1.83 to 1.75. Two guesses were measured first and dropped: the count of
the instruction budget and the clearing of a new frame cost nothing that can be measured.

## A profile for the compiler

An earlier record is of [a build with a profile, and what the profile pointed at](profile-guided.md). The
whole profile makes the libraries faster and the interpreter slower, method calls by 12%. What it showed in
the pattern matcher was done by hand: `string.find` with a pattern is 40% faster, `upper` and `lower` 25%,
`gsub` 13% and `match` 10%, and the median against C Lua 5.5.1 goes from 1.88 to 1.81. The part of the
profile that leaves the interpreter alone is kept for the `lua` command, where it makes most of the table
and math functions 4 to 13% faster.

## Conformance work

An earlier record is of [the `lua` command and what it asked of the runtime](command.md): nothing a script
runs is slower, and one check had to be written where it does not move the code after it.

The current [results](conformance.md) measure the 31 revisions that brought the debug library, the io and os
libraries, contexts, tracebacks and the reference's lines, none of which had been measured. The interpreter's
programs are as fast or faster, and array writes 19% faster. Compiling is 14 to 17% slower and an error that
reaches the host 45%, each for a feature and each after about half of what it had cost was taken back. A call
under a context costs 16 ns to begin and nothing while it runs. Against C Lua 5.5.1 the median over the 30
shared workloads is 1.88 times C, unchanged. Measuring found a script that outlived its context, now fixed.

## Restructuring

The earlier [results](restructuring.md) measure revisions that rearranged the code without changing what it
does. Renumbering the operations had made interpreter loops 5 to 10% slower, and they are back where they were.
Moving four libraries onto the exported interface had made the table functions up to 93% slower; they are now 5
to 20% slower, and a host's own table reads and writes are about 40% faster. Compiling is 5 to 8% faster.

## Fast paths

The earlier [results](fast-paths.md) remove work from paths found by comparing 57 small programs with C Lua.
Compiling is 42% faster, a failed protected call 39%, a method call through `__index` 20%, and a callback into
Lua 10%; bitwise operators, floor division, appends, and loop conditions that the shared workloads do not
exercise are 24 to 64% faster. Against C Lua 5.5.1 the median over the 30 shared workloads goes from 2.04 times
C to 1.88.

## Slot hints and float results

The earlier [results](slot-hints.md) remember where an instruction last found its constant key and store float
results directly. Field reads are 33% faster, method calls 12%, protected calls 9%, and the float loop 6%; a
read of a missing key is 8% slower. Against C Lua 5.5.1 field reads go from 2.96 times slower to 1.90 and
method calls from 3.00 to 2.38; the median over 30 shared workloads is 2.07 times C.

## Host calls and string functions

The [host call results](host-calls.md) make host functions run in their caller's registers and cut allocation in
the string library. Host calls are 27–29% faster and protected calls 13%. Against C Lua 5.5.1 a host call goes
from 3.5 times slower to 2.5 and a string method call from 4.4 to 2.1; the median over 30 shared workloads is
2.09 times C.

## Variable names and the string library

The [string library results](string-library.md) add debug information for error messages and the string library.
Against the previous commit, 93 of 96 benchmarks move by less than 5% and all pass the timing gate. The three
above 5% run code that compiles identically in both builds. Compilation is about 4% slower, which is the cost
of recording the debug information.

## Core language and base library

The [core language results](core-language.md) add the remaining operators, statements, base functions,
and metamethods. Against the previous commit, 95 of 96 benchmarks move by less than 5% and all pass the timing
gate; nine allocation checks fail by small amounts. Error values escaping to Go are 7% slower, because a host
function in tail position now keeps its caller's frame and the error records a position.

## Incremental collection

The [collection results](incremental-collection.md) add automatic incremental collection. Against the
previous commit, 92 of 96 unchanged benchmarks move by less than 5% and all pass the timing gate; three
allocation-size checks fail by small amounts. A collector step pauses a program for 8–75 µs on heaps of ten
thousand to a million tables, where a full collection of the same heaps takes 0.13–25 ms. The machine was not
idle for these measurements.

## Memory limits, loops, and metamethods

The [language-feature results](language-features.md) add a memory limit, `for` loops, and metamethod
dispatch, and convert the shared workloads to `for` loops. Benchmarks whose workload is unchanged are up to 7.9%
slower, inside the unchanged timing gate; one allocation-size check fails for a new state's first call.
On the 21 converted and added programs, current time is 0.79–3.41 times native C with a median of 2.12.

## Shopify go-lua comparison

The [four-engine comparison](shopify-comparison.md) adds the pinned Shopify Lua 5.2 implementation alongside
native C Lua, our current implementation, and the original MagisterAI Go fork. All four are measured together
with identical source and checked results. Shopify's numeric-error behavior prevents a valid ProtectedFailure
measurement; that cell is explicitly not comparable. The harness records its exclusion and keeps upstream source
unchanged. The linked report contains the complete table, allocation measurements, and repeat-run evidence.

## Interpreter loop

The current [interpreter-loop results](interpreter-loop.md) restructure execution into one switch with frame state
in locals and shared inlined rules. The 18 source programs run 6–53% faster than the previous build, with unchanged
exact instruction budgets and no allocation changes. Current time is 0.84–3.12 times native C Lua on those programs,
with a median of 1.99. The first version failed two of 87 timing checks, in value microbenchmarks that do not
enter the interpreter; the corrected build passes all 87. Empty outer calls are 4–9% slower, and a new state's
first call is 46% slower with about 5 KiB more stack. The linked report keeps every record.

## Table partitioning

The current [table-partitioning results](table-partitioning.md) replace consecutive-only array growth with
density-based partitioning and conservative growth thresholds. The half-dense source workload improves about
35%, and its 2,048-entry table's backing storage falls from 128 KiB to 64 KiB. Reverse-built dense tables shed
the old empty hash allocation, falling from 168 KiB to 32 KiB in the same matrix.

All 87 allocation checks and 39 retained-storage checks pass in nine alternating pairs. Four dense-array lookup
timing checks fail the unchanged 15% gate; a focused confirmation reproduces roughly a 0.9 ns increase per lookup.
The source array workload remains nearly flat. Lower-density construction is about 11–13% slower, and collection
and table-allocation cases rise about 6%. The final result is not an all-green timing comparison.
The linked report includes the full matrix, rejected prototypes, three-engine comparison, and exact methodology.

## Historical protected execution comparisons

The current [protected-execution results](continuations.md) cover the continuation/unwind implementation,
rooted error values, pcall, and controlled host reentry. The production suite grows from 19 to 45 cases,
with nine samples by default. Forty cases run against the saved implementation; five cover the new APIs.
The three-engine harness grows from five programs to 18 and records its native platform configuration.

All 40 paired allocation checks pass. Thirty-eight timing checks pass the unchanged 15% gate. Empty Lua and
host calls rise from approximately 18.7/18.5 ns to 22.2/23.9 ns, so the complete timing gate does **not** pass.
Host-heavy source execution is 7.8% slower; the other four original source workloads are flat or slightly faster.
Successful protected calls and reentry remain allocation-free once warmed. Reviewing the new failure benchmark
halved its allocations and roughly halved its execution time.

See the linked results for the full comparison, remaining costs, exact methodology, and preserved intermediate
records. New default records cannot be compared directly with the old 19-case baseline because their benchmark
sets differ. Do not replace historical baselines or increase thresholds to erase regressions.

## Historical architecture comparison

Two complete seven-sample runs compare native C Lua 5.5.1, the pinned MagisterAI GopherLua fork, and this revision
on the Apple M4 Pro with Go 1.27.1. All engines compile identical source. Each call performs 4,096 inner iterations;
each sample measures 1,000 calls after 50 warmups. Compilation, setup, and process startup are excluded.
Engine order rotates and reverses. Go uses one processor, normal collection remains enabled, and previous Go
garbage is collected before each sample's warmup. Lower times are better.

| Workload | Native C Lua, µs | Original Go fork, µs | Current implementation, µs |
| --- | ---: | ---: | ---: |
| Numeric sum | 13.488 | 90.898 | 33.075 |
| Dense array sum | 15.028 | 118.686 | 47.527 |
| String-field lookup | 14.451 | 140.692 | 54.428 |
| Lua helper call | 34.055 | 314.813 | 121.172 |
| Host callback | 32.804 | 287.405 | 126.700 |

These are confirmation-run medians. Both complete runs preserve the ordering. The original Go fork takes
2.27–2.75 times our execution time; our time is 2.45–3.86 times native C Lua's.
The fork implements a broader Lua 5.1 runtime, while this implementation remains a Lua 5.5 subset.
The workloads exercise semantics shared by all three engines.

All five current warmed source workloads allocate zero bytes and objects. The original Go fork allocates
approximately 64 KB per numeric/array/field call and 96–97 KB per helper/callback call. C allocations are unmeasured.

Final records: [first run](architecture-reference-reviewed.jsonl) and
[confirmation](architecture-reference-reviewed-confirmation.jsonl), each with 105 samples plus metadata.
They include executable hashes, toolchain, and reference commits. C uses Apple Clang 21.0.0,
`-O2 -std=c99 -DMAKE_LIB`, with no JIT. The [harness](../tools/reference/README.md) remains a separate optional module.
Earlier `reference-source-*` and `architecture-reference*` records are retained as historical/intermediate results.
Do not mix older harness timings into these engine ratios.

## Architecture revision

[The decision matrix](../documentation/architecture/architecture-review.md) covers every external review proposal.
Changes include fixed calls, logical stack liveness, ordered captures, stable arena chunks, shared heap/thread
separation, custom table hashing and Next, trusted runtime operations, internal compiler/bytecode packages,
compact locations, specialized collector lists, constant operands, and fused comparison branches.

The final [19-case paired check](architecture-reviewed-paired.json) passes the unchanged 15% timing threshold
and all allocation checks, using seven alternating pairs of saved binaries and 200ms samples.

| Source workload | Before, µs | After, µs | Median paired time change |
| --- | ---: | ---: | ---: |
| Numeric sum | 38.730 | 32.418 | -16.38% |
| Dense array sum | 58.382 | 46.835 | -19.68% |
| String-field lookup | 83.423 | 53.976 | -35.37% |
| Lua helper call | 155.852 | 127.951 | -17.83% |
| Host callback | 134.854 | 124.700 | -7.53% |

Compilation improves about 14–16% and uses fewer allocations: Numeric falls from 113 to 105 allocations and
11,344 to 8,776 bytes; LuaCall falls from 160 to 149 allocations and 18,888 to 15,472 bytes. Collection-cycle time
improves about 12%. Every warmed source/kernel workload still has zero allocations.

The hand-written numeric kernel is 8.4% slower, and public array reads rise from 3.67 to 4.00 ns (paired +8.5%).
These are retained costs, not hidden by the source improvements. Public array writes improve about 8%, and field
reads about 36%. The unchanged sub-nanosecond and copy microbenchmarks show measurement variation; no improvement
there is attributed to this architecture revision.

`architecture-paired.json` preserves the initial failing array-access gate. `architecture-final-paired.json`
records the first successful refinement before compacting capture cells. The final record above supersedes it
for current timings. Baselines and thresholds were never changed to erase failures.

### Captured recursion

Both versions explicitly warm stacks, frames, arenas, and capture storage before timing. Collection runs outside
the measured calls. The benchmark checks the result every time and uses only public APIs, allowing identical
source to be compiled against the saved baseline. Five alternating pairs use 100ms samples.

| Recursive depth | Before, ms | After, ms | Bytes per call, both versions |
| --- | ---: | ---: | ---: |
| 2,000 | 25.183 | 0.197 | 64,000 |
| 4,000 | 104.214 | 0.406 | 128,000 |
| 8,000 | 431.000 | 0.814 | 256,000 |

The ordered open-capture structure removes the quadratic unwind: doubling depth now roughly doubles runtime.
The [final warmed record](architecture-captures-reviewed-paired.json) passes time, allocation-count, and byte checks.

`architecture-captures-paired.json` is an initial experiment that included cold setup asymmetrically; do not use
its allocation ratios. `architecture-captures-warm-paired.json` corrected warmup and exposed an 8-byte-per-capture
increase from explicit thread ownership. The final representation reuses index/closed-value storage and restores
the original 24-byte capture cell. That failed intermediate allocation record is retained.

### Alternative value layout

[Seven-sample raw measurements](architecture-representations.txt) include a 16-byte payload-plus-pointer prototype
with static scalar type sentinels, alongside handles and the older 24-byte pointer candidate.

| Measurement | Handle, 16 bytes | Pointer, 16 bytes | Pointer, 24 bytes |
| --- | ---: | ---: | ---: |
| Copy 4,096 values | 632.0 ns | 602.5 ns | 847.5 ns |
| Checked object read | 1.006 ns | 0.506 ns | 0.504 ns |
| Whole Go GC with 1,048,576 live scalar values | 0.071 ms | 5.539 ms | Not measured |

The 16-byte pointer candidate eliminates the array-size argument for handles and has cheaper object reads.
Copying is comparable. Pointer-bearing scalar arrays impose scanning work on Go's collector; this GC experiment
includes the fixed whole-collection cost and is not an estimate of application GC latency. The pointer prototype
also lacks the same explicit-release and stale-handle contract. It is a useful candidate, not evidence to switch
production representations without object-heavy, long-lived workload measurements.

### Remaining bottlenecks and validation

The retained [call profile](architecture-calls-reviewed-profile.txt) measures the final Lua helper workload.
About 54% is attributed directly to the execution loop, and fixed-call entry plus result delivery account for
about 31% including their callees. Register clearing accounts for about 1%. These are workload-specific samples,
not a whole-application profile or a prediction for future metamethod-heavy code.

Normal tests, race checks, vet, C Lua differential cases, and more than 4.5 million bounded fuzz executions across
source, bytecode, and checked handles passed during this revision. New tests exercise stable slot addresses,
inactive stack liveness, capture ordering, deletion-safe iteration, hash churn, collector tracking changes,
constant-pool fallback, register pressure, and fused-branch validation.

The continuation/unwind milestone proposed here is implemented in the
[protected-execution revision](continuations.md), with broader comparisons and explicit regression reporting.

## Historical checked object access

Typed table, string, and function access now shares one checked slot resolver. Successful access resolves the
handle once; a compact descriptor check covers owner and type, followed by bounds, occupancy, and generation.
The resolver inlines, while error classification handles invalid and wrong-type values separately. Function entry
accepts the object already resolved at the host boundary, without carrying its pointer into a callback.

Seven alternating before/after pairs in `object-access-confirmation.json` pass all nineteen existing timing and
allocation checks. The final median paired changes are:

| Workload | Time change |
| --- | ---: |
| Array lookup | -23.08% |
| Array update | -19.20% |
| Field lookup | -11.00% |
| Compiled source array sum | -4.45% |
| Compiled source field lookup | -3.23% |
| Compiled source Lua helper | +1.88% |
| Compiled source host callback | +0.19% |

The initial `object-access-experiment.json` showed a roughly 10% call slowdown despite passing the broad 15%
regression threshold. We investigated and removed the uninlined helper layers. `object-access-refinement.json`
records the intermediate design. The final resolver returns the checked slot directly, allowing Go to inline it.
All ten warmed source/kernel workloads still allocate zero bytes and objects. Unchanged microbenchmarks varied;
their apparent improvements should not be attributed to this refactor.

## Historical compiler refinement

The compiler now emits local assignments into their final destinations when intermediate storage is unnecessary,
returns a single fixed operand directly, and loads loop literal operands once into scoped registers. The numeric
loop executes five instructions per iteration instead of eight, matching the hand-written kernel's loop body.
Single-result runtime instructions publish only after success, preserving escaped captures when assignment fails.

The final comparison uses seven alternating pairs of saved before/after binaries, with 200ms per sample and one
Go processor on the same Apple M4 Pro. Both binary hashes and Go build settings are recorded. A preceding seven-pair
same-binary control measured median paired changes of +0.55% for kernel numeric and -0.21% for source numeric.

| Compiled source workload | Before median, µs | After median, µs | Median paired time reduction |
| --- | ---: | ---: | ---: |
| Numeric sum | 68.210 | 39.050 | 42.85% |
| Dense array sum | 87.403 | 63.101 | 27.38% |
| String-field lookup | 126.227 | 87.847 | 30.57% |
| Lua helper call | 186.034 | 155.477 | 16.33% |
| Host callback | 171.973 | 137.029 | 20.01% |

The last column is the median of the seven paired ratios, not the ratio of the two independent medians.
All ten warmed source/kernel workloads retain zero bytes and zero allocations per call. Compilation time is
approximately unchanged: 5.828 to 5.826 microseconds for numeric and 8.405 to 8.505 for the helper-call source.
Numeric compilation drops from 115 to 113 allocations and 11,520 to 11,344 bytes; helper compilation drops from
162 to 160 allocations and 19,048 to 18,888 bytes. All nineteen benchmark cases pass the existing 15% timing
and zero allocation/byte increase checks in this paired run. No historical baseline or threshold was changed.

The first constant-hoisting experiment used a separate register map, adding three compilation allocations.
That experiment's failed allocation check is retained. The final implementation uses the existing constant map
and the loop's initializer instructions, avoiding that extra map. Register pressure can trigger one retry of the
already parsed source without hoisting; the optimization does not reduce accepted register capacity.

Records are `compiler-refinement-control.json`, `compiler-refinement-paired.json` (destination handling only),
`compiler-constants-experiment.json` (the rejected extra map), and `compiler-refinement-confirmation.json` (final).
The historical several-fold timing variation is still unexplained; these results establish a local paired
improvement, not a hardware-independent throughput guarantee or a new comparison against C Lua.

To compare a future change, save a test binary before editing, then build the candidate and alternate both:

```sh
go test -c -o /tmp/lua-before.test .
# Apply the proposed change.
go test -c -o /tmp/lua-after.test .
go run ./tools/performance pair \
  -before /tmp/lua-before.test -after /tmp/lua-after.test \
  -output performance/results/paired.json
```

The tool rejects different Go build settings, changed binaries, or inconsistent benchmark sets. It preserves raw
samples even when regression checks fail. The paired records use binary hashes for code identity; their source
digest is intentionally empty because the current working tree need not match either saved executable.

## Historical reference comparison

Recorded on 2026-12-01 using an Apple M4 Pro, macOS 26.5.2, and Go 1.27.1. Go ran with `GOMAXPROCS=1`, normal
collection enabled, and no race or coverage instrumentation. C Lua used Apple Clang 21.0.0, `-O2 -std=c99`,
the official `onelua.c` library build, and the standard libraries. No native-code compilation was enabled.

- C Lua: 5.5.1, commit `7579fc9d7ed90240487251dfb69168f8e64e9294`.
- Existing Go implementation: the MagisterAI GopherLua fork, commit `65de3c1de913f13de7fb3bcde5e383add8b76b76`.
- [Raw measurements](reference-comparison.jsonl): seven samples per engine and workload.
- [Confirmation measurements](reference-confirmation.jsonl): a second seven-sample run with the same harness.

Each measured call runs 4,096 inner iterations. Every sample measures 1,000 calls after 50 warmup calls; setup,
compilation, state creation, and C process startup are excluded. Engine order alternates across samples. Every
engine's result is checked. Values are small enough for identical integer results with GopherLua's float numbers.
C uses a monotonic timer around a Lua outer loop; Go uses a monotonic timer around host calls. The outer-loop and
embedding overheads differ and are amortized across the 4,096 inner iterations, not mathematically subtracted.

| Workload | Our kernel, microseconds/call | C Lua | Go fork | Go fork time / our time |
| --- | ---: | ---: | ---: | ---: |
| Numeric sum | 262.739 | 76.325 | 544.101 | 2.07 |
| Dense array sum | 373.165 | 101.059 | 735.311 | 1.97 |
| Repeated string-field lookup | 497.839 | 122.495 | 819.914 | 1.65 |
| Lua helper call | 852.379 | 239.486 | 1,805.829 | 2.12 |
| Host increment callback | 738.594 | 233.237 | 1,715.683 | 2.32 |

All entries are first-run medians; lower elapsed time is better. C Lua is 3.2 to 4.1 times faster in that run.
The confirmation run preserved the ordering: the Go fork took 1.7 to 2.3 times our time and C Lua was 3.1 to
4.3 times faster. These are preliminary measurements of this harness and subset, not general engine rankings.
Our warmed calls measured zero allocated bytes and zero allocations. The Go fork allocated roughly 64 KB per
numeric/array/field call and 96 to 97 KB per helper-call workload. C allocation counters were not collected.

Numeric sums add indices 0 through 4,095. Array sums read indices 1 through 4,096. Field lookups repeatedly read
one interned key with value 7. Helper workloads call an increment function once per inner iteration and sum results.
The host case crosses Go-to-Lua-to-Go or C-to-Lua-to-C boundaries using each engine's ordinary embedding API.

Only measurement values and this methodology were retained for the historical runs. Their temporary comparison
harness and Lua scripts were not added to this project. No reference project's benchmark suite was copied into
our tests. These comparisons are calibration snapshots; ongoing regression checks run our own code and benchmarks.

## Value representation experiments

Our retained candidate benchmarks compare a 16-byte handle representation with a 24-byte Go-pointer representation.
An initial three-sample, 100ms exploration measured these medians on the same machine:

| Operation | Handle representation | Pointer representation |
| --- | ---: | ---: |
| Copy 4,096 values | 693.9 ns | 919.8 ns |
| Read one checked object from a 4,096-object working set | 0.8404 ns | 0.5157 ns |

The handle layout occupies one third less value-array storage and copied faster; the pointer layout read objects
faster. These short microbenchmarks do not measure total retained memory, full collection cost, or application
throughput. They also ran separately from the reference comparison, so their absolute timings must not be combined.
The production baseline retains handles provisionally. Revisit with string-heavy and object-heavy Lua programs.

The dispatch experiment uses the same instruction stream for switch and function-table candidates with shared
handlers. Results varied substantially and did not establish a switch advantage. It is retained for investigation
but excluded from the production regression baseline, along with the alternative value-layout benchmarks.

## Regression checks

The Go command in `tools/performance` records timing, allocated bytes, and allocation counts. Records include the
machine, processor, operating system, architecture, Go version, benchmark pattern, duration, selected runtime
settings, and a digest of the root Go sources and module file. The initial baseline contains seven samples per
production benchmark at 200ms per sample, with one Go processor.

```sh
mkdir -p performance/results
go run ./tools/performance record -output performance/results/current.json
go run ./tools/performance compare \
  -baseline performance/baseline-darwin-arm64.json \
  -current performance/results/current.json
```

Recording refuses to overwrite files. Comparison refuses mismatched machines, toolchains, settings, benchmark
sets, or insufficient samples. By default it fails for a median time increase over 15%, or any median increase
in bytes or allocations per operation. `-threshold 0.05` can tighten the timing gate on a controlled runner.
The tests also verify that synthetic timing and allocation regressions are rejected.

These checks detect regressions; they cannot guarantee zero degradation. Thermal changes, background load, and
processor scheduling affect timings, especially sub-nanosecond microbenchmarks. Run on an idle machine and inspect
repeated samples before accepting or rejecting a change. Do not update the baseline just to make a failure pass.
A different machine or Go release needs a separately reviewed baseline.

Normal `go test ./...` enforces zero allocations for warmed numeric, array, field, Lua-call, and host-call workloads,
plus basic scalar/table operations. These contracts deliberately run without race instrumentation. Timing checks
are separate so ordinary correctness tests do not become dependent on machine load.

The first baseline and an independent verification recording passed comparison: all twelve benchmark medians
were within the 15% threshold, with unchanged allocations and bytes. The largest timing increase was 6.54%.
The kernel baseline medians were 41.602, 64.200, 88.261, 149.846, and 145.147 microseconds for numeric, array,
field, Lua calls, and host calls respectively; all five measured zero bytes and zero allocations.

This environment showed substantial execution-path sensitivity: launching a compiled test binary directly gave
numeric-loop times around 247 to 327 microseconds, whereas the `go test` recording path gave about 42 microseconds.
The cause has not been isolated. The standalone reference harness gave about 240 to 280 microseconds for our
numeric loop. Compare only recordings made through the same path; do not combine the reference table with the
package baseline to infer ratios. Repeat reference comparisons on a controlled runner before firm speed claims.

## Source compiler and launch experiments

`BenchmarkSource` compiles each of the five workloads once, loads and calls its factory, retains the returned
function, and then measures warmed execution. Compilation, loading, factory closure allocation, and result-buffer
allocation are outside execution timings. `BenchmarkCompile` measures compilation separately, including syntax,
scope resolution, instruction generation, immutable program construction, and verification.

The initial source output contained redundant local-register copies. Reading local operands directly, as C Lua
does, reduced the numeric median from 107.011 to 68.116 microseconds in the first comparison. Differential cases
cover a later function call mutating an operand local, table-expression mutation, parenthesized operands, and
call-target preservation. This optimization changes code generation, not the 16-byte value representation.

Retained records:

- `source-baseline-darwin-arm64.json`: initial compiler output before eliminating redundant copies.
- `source-compiler-validation.json`: the first operand-generation experiment.
- `source-compiler-confirmation.json`: final source execution and compilation measurements.
- `source-kernel-validation.json`: intermediate fixed-call overhead, including a 15.4% timing-gate failure.
- `source-kernel-confirmation.json`: final kernel implementation and its complete raw samples.
- `launch-comparison.json`: seven alternating paired measurements of exactly one compiled test binary.

The final fixed-call implementation avoids duplicate arena lookups and empty capture cleanup. Vararg count and
result-top offset are bounded 32-bit fields; absolute indices remain full-width. This restores the frame's original
64-byte size without packing object pointers or introducing `unsafe`. Tests exercise the dynamic value limit.
The final kernel record has zero allocation increases. Its numeric/array/field medians are 42.139, 65.276, and
90.515 microseconds; Lua calls are 160.509 and host calls 143.680 microseconds. Lua calls are 7.12% above the original
reviewed baseline, while the other four kernel workloads are within 2.6% in this record.

The complete historical timing gate did **not** pass for that record: the unchanged value-copy microbenchmark
measured 897.3 ns versus its original 707.3 ns baseline, a 26.9% increase. A separate investigation alternated the
original saved binary and the final binary for seven pairs. The medians were 694.7 ns original and 661.3 ns current;
individual original samples ranged from 614.3 to 874.8 ns. This does not reproduce a value-copy regression and
demonstrates substantial measurement variation, but does not erase the failing full-run record.
`value-copy-investigation.json` preserves these paired samples. A controlled runner remains necessary for a strict
whole-suite timing sign-off. No baseline or threshold was changed to conceal the failure.

The source comparison passed its timing/allocation checks against the first source compiler. Its final execution
medians were 74.173, 93.038, 140.170, 208.763, and 179.465 microseconds for numeric, array, field, Lua calls, and host
calls respectively, all with zero warmed allocations. Numeric and array execution improved about 31% over the
initial compiler, while the other workloads improved 9–17%. Compilation medians were 6.250 and 9.125 microseconds
for the numeric and helper-call sources. The new keyword rejection tests were added after this measurement;
the runtime and measured source workloads are unchanged. Inspect the raw sample spread rather than treating
these medians as precise hardware-independent costs.

The launch tool builds once and relays `go test` execution to the same binary used for direct execution, recording
its SHA-256 and matching settings. Direct versus relayed numeric medians were 43.570 and 43.535 microseconds,
approximately 0.08% apart. The historical 42 versus 247–327 microsecond discrepancy was not reproduced. Its original
cause remains unknown; do not retroactively adjust the old cross-engine ratios or attribute it to an unproven cause.

```sh
go run ./tools/performance launch -output performance/results/launch.json
go run ./tools/performance record \
  -bench '^Benchmark(Source|Compile)' -output performance/results/source.json
go run ./tools/performance compare \
  -baseline performance/source-baseline-darwin-arm64.json -current performance/results/source.json
```

The source digest now includes our nested compiler/tool Go files and any Lua fixtures, while excluding reference
checkouts. Recording refuses results if these sources change during measurement. Existing baselines are preserved.

## Coverage and limits

Production benchmarks cover integer construction, mixed numeric addition, copying value arrays, array reads and
writes, string-field reads, the five execution workloads, and allocation churn with explicit collection. Collection
checks live object counts as well as timing and allocated bytes. It does not yet report pauses, resident memory,
or combined collector behavior for a realistic long-lived Lua application.

The five representative source programs are implemented. Extend benchmarks with closure allocation, variable returns,
metamethods, strings, coroutines, large sparse tables, retained memory, and collection pressure before making
application-level performance claims. Keep result verification in every workload and preserve semantic tests when
adding fast paths.

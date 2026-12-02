# Protected execution performance

Recorded on 2026-12-02 using the Apple M4 Pro, Go 1.27.1, one Go processor, and normal Go collection.
This revision adds protected calls, rooted error values, and synchronous host reentry. It is primarily a semantic
and architectural milestone; the new safety and cleanup work has measurable boundary costs.

## Wider coverage

The production suite grows from 19 to 45 cases. Default sampling increases from seven to nine.
Forty workloads run against the saved implementation; five establish baselines for the new control APIs.

| Group | Cases | What it covers |
| --- | ---: | --- |
| Scalar and table primitives | 6 | Integer values, arithmetic, copies, array reads/writes, field reads |
| Hand-authored kernels | 5 | Numeric, array, field, Lua calls, host calls |
| Original source programs | 5 | The same five workloads through the compiler |
| Compilation | 2 | Numeric and helper-call compilation |
| Collection cycle | 1 | Allocation, explicit collection, and live-object counts |
| Additional source programs | 10 | Floats, branches, writes, misses, sparse keys, closures, tails, varargs, strings |
| Allocation and collection | 4 | Closure/table allocation and short/long concatenation |
| Host boundaries | 4 | Empty calls and 64 arguments/results |
| Captured recursion | 3 | Depths 2,000, 4,000, and 8,000 |
| Protected execution and reentry | 3 | Protected success/failure and host-to-Lua calls |
| Rooted error boundaries | 2 | Escaping values and reentry transfer |

The [shared sources](../internal/benchmarks) supply both our benchmarks and the three-engine harness. Every
timed workload verifies its result. Allocation/collection cases collect inside every measured iteration on both
sides and verify stable live-object counts. They are excluded from the three-engine table because automatic and
explicit Lua collection schedules differ. This suite still does not measure application latency, retained memory,
collector pauses, every table density, or unsupported language features.

## Before and after

[The final 40-case record](continuations-reviewed-paired.json) uses nine alternating pairs of saved binaries,
with 150ms samples, matching toolchains/settings, and binary hashes. All allocation-count and byte checks pass.
Thirty-eight timing checks pass the unchanged 15% threshold. The two empty-call checks fail.

| Source workload | Before, µs | After, µs | Median paired change |
| --- | ---: | ---: | ---: |
| Numeric | 34.102 | 33.284 | -2.72% |
| Array | 48.631 | 48.207 | -0.62% |
| Field | 55.465 | 54.691 | -1.62% |
| Lua calls | 129.589 | 128.911 | -0.48% |
| Host calls | 125.669 | 135.498 | +7.83% |

The last column is the median of paired ratios, not the ratio of independently calculated medians.
Empty Lua calls rise from 18.72 to 22.18 ns; empty host calls rise from 18.54 to 23.91 ns. These are real overheads
from shared invocation cleanup and callback activation/lifetime checks. The complete timing gate does **not** pass.
Both remain allocation-free. The boundary refinement recovered about 1 ns by keeping checked function resolution
inline and sharing argument validation; it did not remove safety checks.

The 64-argument and 64-result cases improve about 14% and 12%. Captured recursion remains linear and essentially
unchanged. The ten additional source cases range from approximately -5.2% to +2.3% in paired medians. The host-call
kernel is 7.4% slower. Small improvements in unchanged primitives should not be attributed to this revision.

The pilot's value-copy failure did not reproduce in either full nine-pair run. Its failing record is preserved;
measurement variation does not erase recorded failures. No baseline or threshold was changed.

## New control paths

[Nine-sample measurements](continuations-controls-reviewed.json) establish the new APIs' costs. The two successful
control workloads run 4,096 inner calls, while the failure workload catches 256 errors.

| Workload | Median, µs/call | Bytes/call | Allocations/call |
| --- | ---: | ---: | ---: |
| Protected success | 268.734 | 0 | 0 |
| Protected failure, 256 errors | 53.159 | 36,865 | 1,280 |
| Host reentry | 294.259 | 0 | 0 |
| Escaping error value | 0.187 | 160 | 6 |
| Reentry error transfer | 0.368 | 256 | 9 |

The first failure implementation took 111.385 µs and 2,560 allocations per 256-error invocation. The
[allocation profile](continuations-error-allocation-profile.txt) exposed temporary generic error-inspection
objects. Direct handling of the runtime's own error types halved allocations to five per caught error and
reduced this workload's median time by about 52%. Arbitrary Go wrappers still use generic inspection. Tests
verify that wrapped payloads preserve identity and joined resource interruptions remain uncatchable.

Successful protected calls and host reentry have enforced zero-allocation tests. Error paths deliberately
allocate diagnostic and ownership objects; they are now measured explicitly.

## Three engines

Two complete runs use the same 18 source programs, nine samples per engine/program, 1,000 calls per sample,
and 50 warmup calls. Each record has 486 samples plus metadata. Setup, compilation, and process startup are
excluded. Engine order rotates and reverses. The Go harness collects Go garbage before each sample's warmup.
All engines time their outer loop through their host API. Do not combine these results with historical C runs
that placed the outer measurement loop in Lua.

C Lua 5.5.1 uses commit 7579fc9d7ed90240487251dfb69168f8e64e9294. The original MagisterAI GopherLua fork uses
commit 65de3c1de913f13de7fb3bcde5e383add8b76b76 and targets Lua 5.1. These programs use shared semantics; the
original runtimes implement broader functionality than our current Lua 5.5 subset.

Native compilation uses Apple Clang 21.0.0 with
`-O2 -std=c99 -DMAKE_LIB -DLUA_USE_MACOSX`, without a JIT. The adapter records the compiled platform and
protection mode alongside its hash: macos and _setjmp/_longjmp.

| Workload | Inner iterations | Native C, µs | Original Go, µs | Current, µs |
| --- | ---: | ---: | ---: | ---: |
| Numeric sum | 4,096 | 13.479 | 91.143 | 33.486 |
| Dense array read | 4,096 | 15.025 | 117.939 | 49.480 |
| String-field hit | 4,096 | 14.537 | 141.710 | 54.103 |
| Lua helper call | 4,096 | 34.766 | 313.772 | 126.457 |
| Host callback | 4,096 | 32.980 | 289.866 | 132.103 |
| Floating-point loop | 4,096 | 13.219 | 94.668 | 36.877 |
| Conditional branches | 4,096 | 21.679 | 392.027 | 71.022 |
| Array read/write | 4,096 | 21.992 | 212.796 | 87.715 |
| String-field miss | 4,096 | 27.717 | 191.647 | 73.053 |
| Sparse integer keys | 4,096 | 17.653 | 155.823 | 102.261 |
| Captured helper call | 4,096 | 39.118 | 339.706 | 134.388 |
| Tail recursion | 128 | 1.055 | 4.033 | 3.012 |
| Variable arguments | 4,096 | 68.062 | 487.752 | 198.676 |
| Multiple results | 4,096 | 46.087 | 389.894 | 144.179 |
| String comparison | 4,096 | 56.147 | 163.150 | 59.759 |
| Protected success | 4,096 | 112.530 | 653.061 | 259.912 |
| Protected failure | 256 | 18.880 | 461.464 | 49.018 |
| Host reentry | 4,096 | 92.977 | 546.288 | 289.096 |

These are [confirmation-run medians](continuations-reference-confirmation.jsonl).
The [first platform-correct run](continuations-reference-platform.jsonl) preserves the same ordering:
current execution is faster than the original Go fork and slower than native C on all 18 programs.
Across the confirmation workloads, the original fork takes about 1.34–9.41 times our time, while our execution
takes about 1.06–5.79 times C Lua's. These are workload observations, not whole-engine rankings.

Seventeen current workloads allocate no bytes or objects after warmup. Protected failure allocates about 36.9 KB
and 1,280 objects per call. C allocation counters are not measured. Fractional Go allocation counters in reference
records come from averaging runtime memory counters over 1,000 calls; the package benchmarks report the exact
per-operation allocation counts separately.

### Native configuration investigation

The initial [generic-build record](continuations-reference.jsonl) used the previous native build command without
a platform macro. The new protected-call cases exposed its generic setjmp/longjmp overhead. The native protected
success median was 786.901 µs in that run, versus 113.260 µs in the first macOS-configured run. Protected failure
fell from 158.813 to 18.530 µs. Those generic-build results do not represent normal platform-configured C Lua.

The corrected command and self-reporting adapter are in the [harness instructions](../tools/reference/README.md).
Reference source files were not modified. Earlier generic-build records remain historical evidence.

## Reproduction and remaining work

The [pre-change source snapshot](continuations-baseline-source.tar.gz) preserves the implementation used as the
baseline. To reconstruct the expanded baseline binary, extract it into a separate directory and copy the current
internal/benchmarks directory plus source_benchmark_test.go, extended_benchmark_test.go, and
boundary_benchmark_test.go into that directory. Those benchmark files use only the earlier public API.
Build both test binaries with the same Go toolchain and settings, then use the pair command with the common
40-case pattern. Do not include Control or ErrorBoundary when comparing against the earlier implementation.

The default record command now measures all 45 cases:

```sh
go run ./tools/performance record -output performance/results/current.json
```

Preserved intermediate records include continuations-pilot-paired.json, continuations-boundary-refinement.json,
continuations-final-paired.json, and continuations-controls.json. The reviewed records above supersede their
timings without deleting their failures.

Normal and race tests, vet, C Lua differential cases, and more than five million bounded fuzz executions passed
during this revision. The final tests include protected reentry with collection, closed captures, arbitrary
payload identity, wrapped errors, shared budgets, and panic cleanup.

The new sparse-integer case reveals the largest measured C gap. Our array part grows only through consecutive
keys; the benchmark's even keys stay in the hash part. C Lua chooses array capacity by a density/memory-cost
calculation. The next performance experiment should measure that partitioning policy across densities and
insertion orders, including memory cost, deletion-safe iteration, and weak-table correctness. This is a concrete
architectural investigation, not a reason to add a benchmark-specific fast path. Metamethod continuations remain
the next language milestone after that review.


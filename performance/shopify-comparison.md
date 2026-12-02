# Four-engine comparison including Shopify go-lua

Measured on 2026-12-02, after the interpreter-loop follow-up. Shopify go-lua is now a pinned reference and part
of the optional source-comparison harness. This change adds no dependencies to the runtime module and changes
neither the runtime implementation nor any upstream implementation.

Our current runtime is faster than Shopify on all 17 comparable workloads in both complete runs. In the
confirmation run, Shopify takes 2.06–9.54 times our time. Shopify is competitive with the original Go fork:
it has lower medians on six workloads, although the small Lua-call and multiple-result differences should not
be treated as decisive. Native C is faster than our runtime on 17 of 18 programs; string comparison is the
exception. These measurements cover selected shared semantics, not complete language implementations.

## Implementations

| Engine | Language baseline | Pinned reference |
| --- | --- | --- |
| Current | Lua 5.5 subset | Current workspace, executable hash in records |
| Native C Lua | Lua 5.5.1 | 7579fc9d7ed90240487251dfb69168f8e64e9294 |
| Original Go fork | Lua 5.1 with extensions | 65de3c1de913f13de7fb3bcde5e383add8b76b76 |
| Shopify go-lua | Lua 5.2 | 3f823f845ff9c2ce15a9877b60cf374ce570bffd |

The [Shopify source](../refrences/shopify-go-lua/README.md) is a shallow checkout of
[the upstream repository](https://github.com/Shopify/go-lua), with its original MIT license and source unchanged.
The [reference index](../refrences/README.md) records the commit, tree, documentation, and code entry points.
The comparison module pins its commit-derived pseudo-version and replaces it with this local checkout.

## Execution time

Values are median microseconds per call from the confirmation run. **Lower is better.**
Every nonempty cell has nine samples; every measured call checks its result.

| Workload | Current, µs | Native C, µs | Original Go, µs | Shopify, µs |
| --- | ---: | ---: | ---: | ---: |
| Numeric sum | 17.59 | 13.58 | 95.15 | 106.70 |
| Dense array reads | 23.68 | 15.12 | 119.04 | 137.56 |
| String-field hit | 33.94 | 14.38 | 142.36 | 167.67 |
| Lua helper call | 77.36 | 34.67 | 305.89 | 304.62 |
| Host callback | 108.27 | 33.31 | 296.97 | 233.27 |
| Floating-point loop | 18.50 | 13.14 | 91.88 | 106.38 |
| Conditional branches | 42.94 | 21.24 | 390.25 | 409.50 |
| Array read/write | 41.50 | 22.04 | 214.43 | 231.76 |
| String-field miss | 47.88 | 27.27 | 191.41 | 170.98 |
| Half-dense integer keys | 31.93 | 17.63 | 160.61 | 251.90 |
| Captured helper call | 84.94 | 38.90 | 325.78 | 319.09 |
| Tail recursion | 2.29 | 1.07 | 4.06 | 4.72 |
| Variable arguments | 139.53 | 68.23 | 471.93 | 476.97 |
| Multiple results | 92.95 | 46.07 | 383.33 | 377.98 |
| String comparison | 40.11 | 48.02 | 163.97 | 137.97 |
| Protected success | 209.93 | 113.25 | 646.77 | 897.85 |
| Protected failure | 46.91 | 18.71 | 465.83 | Not comparable |
| Host reentry | 247.83 | 90.24 | 571.91 | 705.84 |

The half-dense workload is named Sparse in the raw records. Its even integer keys occupy half their index range;
it does not represent every sparse-table distribution. Cross-row comparisons are also inappropriate: most calls
perform 4,096 inner iterations, tail recursion uses 128, and protected failure uses 256.

## Numeric errors are not comparable

The pinned Shopify base library uses IsString when deciding whether to prefix an error with a source location.
That predicate also accepts numbers. As a result, this diagnostic returns a string error object:

```lua
local ok, value = pcall(error, 23)
return ok, value
```

The existing ProtectedFailure workload raises numeric values and sums the caught values. In Shopify it fails
with an arithmetic-on-string error because the returned string includes a source location. The other three engines
return the expected numeric result. We retain the shared program, exclude Shopify for this workload, and record
the reason in each JSONL file's metadata. No timing is reported for incorrect execution, and error handling has
not been replaced by a benchmark-specific host callback.

A compatibility test pins this mismatch so an upstream fix prompts removal of the exclusion. ProtectedSuccess
and host reentry remain comparable and are measured normally.

## Allocation measurements

These are Go allocated bytes per measured call, not retained memory. Each value is the median of per-sample
averages over 1,000 calls. Native C allocation counts are not measured.

| Workload | Current, KiB | Original Go, KiB | Shopify, KiB | Shopify allocations/call |
| --- | ---: | ---: | ---: | ---: |
| Numeric sum | 0.0 | 62.9 | 64.1 | 8,194 |
| Lua helper call | 0.0 | 93.9 | 96.1 | 12,291 |
| Host callback | 0.0 | 94.9 | 96.1 | 12,291 |
| Protected success | 0.0 | 93.9 | 672.1 | 24,579 |
| Host reentry | 0.0 | 93.9 | 672.1 | 24,579 |

All 17 comparable successful workloads allocate zero bytes and objects in the current warmed runtime.
Shopify's numeric loop allocates about 64 KiB across 8,194 allocations per call; its protected-success and
reentry workloads allocate about 672 KiB. These differences are observations, not a profile attributing the
entire execution-time gap to allocation. Startup, retained memory, and collection latency are separate questions.

## Method and repeatability

Both complete runs use the same Go and C executable hashes on the Apple M4 Pro, macOS, and Go 1.27.1.
The Go harness uses one processor, normal collection, and no race/coverage instrumentation. C uses Apple
Clang 21 with -O2 -std=c99 -DMAKE_LIB -DLUA_USE_MACOSX and reports _setjmp/_longjmp protection.

Each sample executes 1,000 calls after 50 warmup calls. Source compilation, state creation, table setup,
warmup, and process startup are excluded. Every engine compiles exactly the shared source from
internal/benchmarks, with its ordinary host-call API and the same inputs and expected result.
Go garbage from previous samples is collected before warmup; collection remains enabled during timing.
All builds and tests finish before timing, and the two comparison runs execute serially.

Engine order rotates through every starting position, then reverses for a full cycle. This matters when
adding a fourth engine: reversing every other sample would prevent two engines from ever running first.
The ordering test checks every position across two cycles for both three and four active engines.

Shopify retains its function and arguments on the Lua stack, copies them for each call, invokes ProtectedCall,
checks the result, and removes the result. Host reentry uses ProtectedCall too. Its state is managed by Go's
collector; cleanup clears the retained stack. Host API overhead differs by implementation and is included,
as it was in the previous comparison harness. It is amortized by the inner workload, not subtracted.

Each record contains 639 measurements plus metadata: 17 × 4 × 9, plus 1 × 3 × 9 for ProtectedFailure.
Metadata records all reference revisions, executable hashes, source programs, input configuration, repetition
counts, the native build configuration, and the excluded engine/workload pair. Schema version is now three.

- [First complete run](shopify-reference.jsonl).
- [Confirmation run](shopify-reference-confirmation.jsonl).
- [Build and run instructions](../tools/reference/README.md).
- [Adapter and ordering tests](../tools/reference/engines_test.go).

Root-module tests pass. The comparison module's result checks, repeated-call checks with collection, known
compatibility case, race tests, and vet pass. The Shopify checkout is clean. The upstream lua-tests submodule
was not initialized, so this is not a claim that Shopify's entire upstream conformance suite was run.

## Next comparison

Add a mixed application workload combining strings, table mutations, closures, and host calls. The current
suite isolates useful costs; a mixed workload would test whether their relative advantages persist together.


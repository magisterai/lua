# Current architecture review

See [the decision matrix](architecture-review.md) for the latest review and
[the continuation design](continuations.md) for the next semantic milestone.
The earlier review records below describe their respective historical implementations;
constant hoisting, moving arena slots, and checked interpreter table access have since been replaced.

# Implementation review

The kernel now supports source compilation, lexical closures, and variable arguments/results. The performance
evidence supports retaining the 16-byte handle layout as a provisional baseline. It does not
justify claiming superiority over C Lua, selecting a final collector, or freezing the public API.

## Checked object access review

Table and text access previously validated a handle and then resolved its arena slot again. Function entry had
its own equivalent checks, and the public call boundary repeated function resolution. These now share one typed
slot resolver for closed state, owner/type descriptor, bounds, occupancy, and generation. The resolver inlines;
error classification stays outside the successful path. Keys, stored values, and arguments retain their checks.
The public call boundary validates the function before arguments, with a stable `ErrStringExpected` for text access.

Review covered pointer lifetimes through call setup, arena growth, collection, closure capture, and cleanup.
Resolved pointers do not survive callbacks or arena allocation. The new tests exercise all typed public access
paths with valid, wrong-type, stale, foreign, and closed-state values, plus invalid keys/arguments/stored values.
A callback grows the function arena and collects during execution. A bounded handle fuzz probe completed
1,213,252 cases without failure; regular tests, race checks, C Lua comparisons, and vet pass.

An initial shared helper made function calls slower by adding uninlined layers. That design was refined before
acceptance. The final nineteen-case paired regression run passes, retaining zero warmed allocations. Array lookup
time falls about 23%, field lookup about 11%, and source array/field workloads about 4.5%/3.2%. Host-call time is
approximately unchanged; the source Lua-call workload is 1.9% higher in this run. Intermediate measurements remain
available. Further call optimization needs representative evidence rather than treating the 15% gate as a target.

The cross-engine comparison now has a separate optional module and a small C embedding adapter. It compiles the
same source in every engine and times host calls, with reference commits and binary hashes in the result metadata.
It adds no dependencies to the runtime module and does not modify upstream reference code.
Two complete runs preserve the same ordering: current source execution is about 1.7–2.3 times faster than the
original Go fork, while native C Lua is about 2.9–5.9 times faster than ours on the five measured workloads.
This supports continuing architectural/performance work; it does not establish complete-language competitiveness.

## Compiler refinement

Single local assignments now publish directly from completed expressions. Multi-step expressions retain separate
temporary storage, and runtime result instructions leave their destination unchanged on failure. This preserves
captured locals through error cleanup. Loop literal operands live in scoped registers below local/temporary
windows; open result lists cannot overwrite them. Hoisting reuses existing constant metadata and retries without
hoisting if register pressure would reject otherwise valid source. Single fixed returns reuse operand registers.

The numeric loop now matches the hand-written kernel's five instructions per iteration, down from eight. Seven
alternating before/after pairs show 16–43% lower time across the five compiled source workloads, with zero warmed
allocations. Compilation time is approximately unchanged with two fewer allocations in both measured sources.
The complete nineteen-case paired regression check passes. The preliminary hoisting map increased allocations
and was replaced; its failed experiment is preserved alongside the final passing measurements.

Regular tests, race checks, vet, and the C Lua comparisons pass. New cases cover assignment visibility and failed
assignment, loop constant/capture lifetimes, 600-result windows, and register-pressure fallback. Bounded fuzz
probes completed 562,483 source executions and 1,491,306 validated bytecode executions without failure. These
checks are not the full Lua conformance suite. Historical absolute timing variation remains unexplained; see
the performance notes for the same-binary control and the limits of these paired results.

## Initial source milestone

The compiler separates runtime-independent syntax from lexical resolution and register emission. Programs remain
immutable and state-independent; loaded constants and closure instances belong to individual states. Closures
share captured-variable cells, use indices while those cells are open, and close them before scope/frame reuse.
The old strong sibling-function graph is gone. Legacy noncapturing function loads use a weak cache, while the
loaded program explicitly retains the functions exposed through its API.

The five existing workloads now execute from source as well as hand-authored bytecode, retaining zero-allocation
contracts for warmed calls. The optional C Lua 5.5 comparison covers scalar values and numeric types, closures,
scopes, environments, varargs, assignments, defined errors, and all five source workloads. Separate lifetime tests
exercise collection after program release, independent sibling reclamation, open captures during stack growth,
error cleanup, dynamic results beyond 256 registers, and 20,000 vararg tail calls under a one-frame limit.

The launch experiment compiles one binary and measures that exact binary directly and through a `go test` relay,
alternating execution order. Its seven-pair record shows approximately 43.57 versus 43.54 microseconds for the
numeric workload. The earlier several-fold difference is not reproducible under these controlled conditions;
its historical cause remains unknown. This is not evidence for changing any cross-engine speed claim.

An initial implementation increased fixed-call cost enough to fail the timing gate. Separating ordinary fixed
dispatch from open-call handling, skipping empty upvalue cleanup, avoiding redundant handle lookups, and reducing
frame metadata lowered that overhead. Raw measurements and limitations remain in the performance notes.

No automatic collection, coroutine continuation, Lua protected call, or `__close` mechanism is implied by this
milestone. Captured-local cleanup is implemented, but those broader semantic paths remain future work.

The normal suite, race suite, and vet checks pass. The final bounded fuzz probes completed approximately 300,000
source cases and 1.31 million validated instruction-stream cases without failure. These are smoke tests, not a
proof of conformance. The source benchmark comparison passes; the complete historical timing gate still flags
the value-copy microbenchmark. Alternating the original and current binaries did not reproduce that slowdown;
the full record and the paired investigation are both preserved rather than replacing the baseline.

## Initial kernel findings addressed

- Host calls originally cleared a 256-slot window on every invocation. The implementation now sizes that window
  to actual arguments/results and grows on demand. Tests cover expansion, nil-filled gaps, and invalid counts.
- Tail calls copy arguments before shrinking a reused window, preserving arguments located above its new end.
- Pending finalizers can reveal otherwise-unreachable weak tables. A second weak-value pass clears dead targets
  before sweeping, preventing stale handles. A regression test covers this graph; C Lua agrees on the outcome.
- Mixed integer/float comparison preserves distinctions above 2^53. Tests include the signed integer boundaries,
  negative floor division/modulo, integer wraparound, signed zero, NaN, and infinities.
- Arena generations reject stale handles, including slot reuse; generation exhaustion retires a slot.
- Race instrumentation changes allocations. Functional tests run with race detection; strict allocation contracts
  run in the normal build. Performance records reject mismatched execution environments.

## Initial kernel validation

The regular suite, race suite, and `go vet ./...` pass. Root runtime statement coverage was 88.7% in the initial
review. Three fuzz targets ran for three seconds each with two workers: approximately 541,000 integer arithmetic
cases, 416,000 numeric table-key cases, and 464,000 validated instruction-stream cases, without a failure.
These short runs are smoke coverage, not exhaustive fuzzing or a proof of conformance.

C Lua independently confirmed selected arithmetic/key expectations, an ephemeron self-cycle, and clearing a weak
value reachable through a pending finalizer. This was a temporary semantic probe, not the full official suite.
The full upstream Lua suite cannot run against this kernel until a parser and libraries exist.

Five warmed execution workloads and basic scalar/table operations have zero-allocation regression assertions.
The performance comparison tool tests median-based slowdown detection, allocation/byte increases, incompatible
metadata, missing benchmarks, insufficient samples, and invalid metrics. Measurements and reproduction commands
are in the [performance notes](../../performance/README.md).
An independent baseline verification passed with no allocation increases and timing changes within the threshold.
Standalone executable timings differed substantially from the `go test` launch path; the notes preserve this
unresolved measurement limitation. Cross-engine ratios remain preliminary until repeated on a controlled runner.

## Remaining risks and next work

1. Measure string-heavy, closure-heavy, and allocation-heavy programs. Investigate open-capture scans, retained
   constants, arena high-water capacity, Go-map field access, and ephemeron full scans with realistic lifetimes.
2. Implement shared metamethod and coercion fallback paths, preserving the numeric/table fast paths. Design
   continuation and unwind state alongside these calls so coroutines and to-be-closed variables can use it.
3. Extend source semantics with numeric/generic `for`, remaining operators, local attributes, and protected calls.
   Keep target-version differential cases beside each semantic change.
4. Add temporary-root scopes before automatic collection. Host handles and captured Go variables are not roots
   unless retained. Current collection is explicit, synchronous, and intentionally incomplete.
5. Add the standard libraries and target-version conformance corpus incrementally. Decide native C-module and
   binary-chunk compatibility explicitly; neither follows automatically from language conformance.

No broad optimization should replace a working semantic path without a benchmark and a correctness test.

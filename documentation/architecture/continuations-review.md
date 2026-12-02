# Protected execution review

This revision implements the previously proposed continuation/unwind boundary, rooted Lua errors, protected
calls, and controlled host reentry. It also expands the measurement suite so fixed overhead, variable calls,
allocation, and error paths remain visible alongside arithmetic loops.

## Architecture decisions

| Concern | Decision and reason |
| --- | --- |
| Call boundaries | Outer calls and callback reentry share one invocation boundary and cleanup path. |
| Protected calls | Receiver-frame tags drive result delivery; nested pcall does not grow the Go stack. |
| Error ownership | LuaError owns a root at Go boundaries; returning it through a callback transfers ownership. |
| Diagnostics | Lua payload identity stays separate from Go causes and source information. |
| Go errors | Ordinary callback errors become Lua strings; Raise preserves arbitrary non-nil values. |
| Go panics | Panics propagate after cleanup; pcall does not recover Go implementation failures. |
| Resource limits | One exact thread budget spans reentry and protection; interruptions cannot be suppressed. |
| Host recursion | Synchronous reentry has a separate 128-boundary limit because it consumes Go stack. |
| Context lifetime | Activation tokens reject retained contexts and suspended outer contexts. |
| Frame size | Bounded result counts leave room for the continuation tag in the existing 64-byte frame. |
| Compiler isolation | Explicit literal conversion removes dependence on runtime type-tag numbers. |

The review removed duplicate outer-call cleanup, centralized panic restoration, and reacquires frames after
callbacks that can grow their backing slice. Failure transfer validates ownership before releasing an error
root, preventing foreign or stale handles from reaching trusted interpreter operations. A single thread budget
also prevents a host that recovers a nested Go panic from restoring already-consumed instructions.

The first protected-failure measurement exposed ten allocations per caught numeric error. An allocation profile
identified generic error inspection as avoidable work on the runtime's own error types. Typed errors now take a
direct path; arbitrary Go wrappers retain the generic inspection path, including joined interruptions. This
halves caught-error allocations to five and roughly halves the measured failure-loop time. Escaping and
transferred errors still establish or transfer owned roots; this refinement does not weaken their lifetime checks.

The public checked layer remains explicit. The two call entry points resolve functions inline and share argument
validation. This small amount of boundary code avoids another uninlined call on empty invocations. The interpreter
continues to use trusted operations once validation and liveness are established.

## Validation and measurements

Semantic tests cover arbitrary error values, Lua 5.5 nil-error normalization, nested protection, 600 open results,
2,000 protected activations, capture closing after failed assignments, reentry during frame growth, collection
across error transfer, foreign/stale errors, inactive contexts, shared limits, and panic cleanup. Selected cases
are run against the pinned C Lua 5.5 interpreter. Normal tests, race checks, and vet accompany bounded fuzzing.

There are 45 production measurements: 40 run against the saved pre-change implementation, and five establish
baselines for protected execution, host reentry, and rooted error transfer. Nine alternating pairs replace the
previous seven-sample default. The three-engine harness grows from five programs to 18, all sourced from one
shared workload catalog. Both result verification and allocation accounting remain in the harness.

The broader suite deliberately retains tiny-call and error measurements even when they expose costs hidden by
large loops. Allocation/collection cases use the same explicit collection schedule on both sides of the paired
comparison. They are excluded from the three-engine table, whose automatic collection semantics differ.
The new protected-call cases also exposed a missing macOS configuration in the native reference build.
The corrected adapter uses the platform's _setjmp/_longjmp path and reports its configuration in the metadata;
the generic-build record is retained as a measurement investigation.
See [performance records](../../performance/continuations.md) for measured tradeoffs and retained failed gates.

## Remaining boundaries

Only error and pcall are installed by OpenBase; library installation is explicit. Coroutine yielding, metamethods,
xpcall, local closing attributes, and Lua finalizer semantics remain unsupported. General numeric-string coercion
is also outside the current source subset. The collector remains explicit and synchronous.

The immediate performance experiment is the array/hash partitioning policy: the new sparse-integer workload
exposes the largest native-C gap. Measure density, insertion order, memory, and iteration invariants together
before changing storage. This belongs to table representation rather than a special instruction for one benchmark.
That experiment is now documented in the [table partitioning review](table-partitioning.md).

The next semantic milestone is metamethod fallback, starting with __index and __newindex. Those operations should
use the new receiver continuation protocol, preserve the raw fast path, and carry tests for reentry, collection,
and protected failure. Error-path allocation profiles should accompany this work before expanding higher-level
callback-heavy standard libraries. Do not weaken ownership or exact limits merely to recover nanoseconds.

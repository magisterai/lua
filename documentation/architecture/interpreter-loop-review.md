# Interpreter loop review

This revision restructures `execute` so the active frame's state lives in locals, and it removes the per-instruction
overhead that dominated every profile. It follows an external prototype that placed a separate fast loop in front of
the general switch. That prototype was faster on calls and field reads, but implemented each common operation twice.
The adopted loop has exactly one case per operation. Measurements are in the
[performance record](../../performance/interpreter-loop.md).

## Decisions

| Proposal | Decision |
| --- | --- |
| Frame state in locals | Implemented. Position and budget are stored back before any observer can read them. |
| Inline scalar and array paths | Implemented as shared inlined rules that the complete operations also begin with. |
| Separate fast loop before the general switch | Rejected: every fast operation would have two implementations. |
| Fixed 256-slot register window | Implemented. `resizeStack` keeps the storage through its one growth helper. |
| Fixed Lua call written inline in the loop | Rejected: 7–13% slower on source workloads; frame locals turn mutable. |
| Fixed return written inline in the loop | Rejected: it would restate result delivery already owned by `finish`. |
| One-multiply table hash | Rejected: it ignores high key bits. The existing hash is unchanged. |
| Inline first hash probe, flatter constant-key read | Rejected: about 5% on one workload for a second lookup rule. |
| Dedicated host-call entry | Not adopted: it would duplicate host frame setup in the general entry. |
| Routine pointer in the function object | Implemented. It replaces the routine index; there is no second copy. |
| Unconditional register read in fused comparisons | Rejected: about 3% faster, but reads a slot outside the frame. |
| Unknown operations | The loop returns an error instead of publishing nil. The verifier already rejects them. |
| Stack headroom | Added after review: each allocation reserves 64 slots, so a first call allocates once. |
| Register initialization by size | Added after review: loops up to 128 registers, the general entry above. |

The rejected hash was measured before rejection. With 20,000 keys, integers shifted left by 50 bits took 319 ms to
insert and read, against 1.1 ms for the existing hash: every key shared one slot. One table instruction could then
take time proportional to the table, outside the instruction budget.

## What the loop relies on

1. **Register window.** Storage extends 256 slots beyond the live top, so every frame base converts to a complete
   array. `resizeStack` raises the top, growing the stack through `growStack`, and `enterFixed` raises it where
   it has found the storage already there; `finish` and `unwind` only lower it or restore a previous value. A
   test checks the window during deep calls, variable arguments, open results, and host results.
2. **No reassignment while a frame runs.** Calls, returns, and variable-argument loading store the position and
   budget, call their single implementation, and restart from the innermost frame. Nothing inside the instruction
   loop appends frames or grows the stack.
3. **Stored before observed.** Errors report locations from stored positions. Host reentry shares the stored budget.
   Every exit from the instruction loop stores both first.
4. **Publish after success.** Value-producing cases share one tail that checks the error before writing the
   destination. The failed-assignment tests now cover register operands as well as constant operands.
5. **One rule, one implementation.** An inlined rule either decides the result or reports that it did not. The
   complete operation begins with the same rule. A differential test runs both instruction forms against the complete
   operations across operand kinds that are decided inline, completed out of line, or rejected.

## Safety and sandbox review

The loop uses no `unsafe`. Register accesses lose their individual bounds checks, but the window is always valid
stack storage and the conversion itself is checked. A verifier defect could therefore read or write another Lua stack
slot, as before, and never memory outside the stack. Instruction and constant accesses keep their bounds checks.

The instruction budget is unchanged. The minimal budget of all 22 workloads was computed with the previous loop and
with this one; the 22 values are identical, and a test now pins them. Host activations and completed protected calls
still consume one unit each. The frame limit, argument limits, and host-call depth limit are enforced by the same
functions as before. Collection still happens only inside host callbacks, which run outside the instruction loop, so
no loop local can outlive a collection or a stack move.

Verification on the final build:

- The regular suite, the race suite, `go vet`, and `gofmt` pass. Warmed workloads still allocate nothing.
- The C Lua 5.5.1 differential suites pass: four suites and 109 cases, including the new failed assignments.
- Three execution fuzz targets ran for 60 seconds each and three value/table targets for 15 seconds each, without
  failure. These remain smoke runs.
- Four deliberate mutations were each caught: an uncounted jump, a stack without the window, a wrong rule in the
  fused comparison, and publishing before success. The last was not caught until the register-operand cases were
  added.

The review also found limits of the sandbox that this revision neither introduced nor changed:

- **Memory was not bounded.** A loop that doubles a string built 64 MiB within a 200-unit budget. Byte accounting
  and `SetMemoryLimit` have since closed this; see [language features](language-features.md).
- **Some single instructions do work proportional to their operands.** Concatenation, string comparison, table
  repartitioning, open result lists, and variable arguments each consume one unit regardless of size.
- **A broken internal invariant is a Go panic.** The runtime restores its state and the panic reaches the host.
  That is memory-safe, but an embedding that must survive runtime defects needs its own recovery boundary.
- **Host callbacks are unbounded**, as the execution notes already state.

## Corrections after external review

A review of the first version of this revision raised three points. All three were correct.

**Cold-start and retained stack memory were unmeasured.** The first call on a new state grew the stack twice,
once for the register window and again for the callee's registers. A new state's first call cost 1,476 ns and
18,968 bytes, against 701 ns and 6,696 bytes before this revision. Reserving headroom makes that one allocation:
about 1,024 ns and 12,056 bytes. The remaining 5 KiB is the register window itself and is a retained cost of
this design for every thread, including future coroutines. `BenchmarkActivation/ColdState` now measures it.

**Fixed-call initialization was unmeasured for large callees.** The first version initialized registers with a
loop that branched on every register. It was faster for small callees and much slower for large ones: calls to a
250-register function took more than twice as long as before this revision. No existing benchmark entered a large
callee through `enterFixed`. The loop is now split into an argument loop and a clearing loop, and routines with
more than 128 registers use the general entry. `BenchmarkActivation/Registers*` covers five sizes. Three
alternatives were measured and rejected: a bulk clear for every size and a size test inside `enterFixed` each cost
about 6% on calls to small functions, and loops for every size remained 50% slower at 250 registers.

**Storing local state is a maintenance rule that tests must guard.** Deliberately breaking the rule in four places
showed that two were not covered. An instruction that failed without storing the budget passed the whole suite,
so protected code could have repeated unbounded work for free. A variable-argument load that did not restart after
moving the stack also passed. `TestFailingInstructionsStillConsumeBudget` and `TestRegistersFollowStackGrowth` now
fail on those mutations. Any new exit from the instruction loop, such as a metamethod call, a yield, a debug hook,
or automatic collection, needs the same kind of test: break the store or the restart and confirm a test fails.

## Remaining costs

Host calls improve least. Their cost is now the checked boundary: activation identities, host roots, per-access
activation checks, result validation, and the general entry and delivery paths. Field reads pass through three calls
(`rawGet`, `get`, `find`) because the lookup rule stays in one place and exceeds the inlining budget. Modulo,
division, integer-keyed hash reads, variable arguments, tail calls, and protected calls use complete operations
without an inlined rule. Each is a candidate for the same pattern when a workload justifies it.

The inlined rules depend on the Go compiler's inlining budget. A toolchain change that stops inlining one of them
costs time, not correctness, and the paired regression check will show it.

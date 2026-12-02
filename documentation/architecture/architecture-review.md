# Architecture review decisions

The external review identified useful changes, but its microbenchmark timings and projections were hypotheses.
The current implementation and the retained end-to-end comparisons are the evidence for this revision.

| Proposal | Decision |
| --- | --- |
| Fixed Lua calls and stack top | Implemented dedicated entry and explicit liveness; retained entry initialization. |
| Replace table maps | Implemented open addressing, tombstones, and checked State.Next. |
| Quadratic upvalue closing | Implemented sorted open cells and closing from the tail. |
| Constants and fused instructions | Implemented; removed hoisting and retry; numeric loop dispatches three instructions. |
| Split heap and thread | Implemented executionThread; only the main thread is exposed publicly. |
| Metamethods, protection, reentry | Shared design in continuations.md; these features remain unimplemented. |
| Checked API over trusted operations | Implemented; runtime still checks dynamic Lua types and key rules. |
| Internal bytecode and compiler | Implemented; Program is opaque and encoding is no longer public API. |
| Stable arena slots | Implemented 32-slot chunks and cached loaded constants. |
| 16-byte pointer layout | Measured copy, object reads, and Go collection; retained handles in production. |
| Source-location size | Implemented 8-byte coordinates and one source name per routine. |
| Operator maps and token kinds | Replaced per-expression maps; retained string token kinds pending profiling. |
| Collector special-phase scans | Implemented weak and finalizer table tracking lists. |
| Intern only short strings | Deferred until equality and hash-key identity can change coherently. |
| Budget checks at calls/back edges | Rejected weakening the exact limit; retained per-instruction accounting. |

Go maps can support key-based iteration with extra bookkeeping. Their replacement was a performance and
storage-design choice, not a logical necessity. Deleting an existing key preserves its continuation position;
inserting a new key can invalidate traversal order. Numeric keys still normalize, and contiguous sparse entries
migrate into the dense array.

Generation checks do not turn stale storage into nil. Returns stop clearing dead Value windows, but frame entry
still initializes every newly active slot. The collector visits only the live stack prefix. Stable arena pointers
can survive allocation; an unrooted pointer can still become invalid during collection.

Open captures identify their owning execution thread. Their ordered slice shares cells and supports captures
encountered out of order; closing only visits the affected suffix. State retains shared arenas, interning, and roots.

Small constant operands use direct pool indices; larger indices fall back to registers. Comparison branches use
an extension word for their displacement, without a second dispatch. No loop scan or compilation retry remains.
Parser token strings remain readable and bounded; no profile yet supports a broader token/AST rewrite.

Selective string interning cannot change allocation alone: Value.Equal and hash-key identity currently depend on
canonical string handles. A coherent experiment must address state-aware equality, hashing, and concatenation churn.
Likewise, checking budgets only at calls/back edges weakens the existing exact limit and leaves long straight-line
regions unchecked. Basic-block accounting could preserve the contract, but this review does not justify adding it.

The pointer prototype uses a payload plus an ordinary Go pointer, with static scalar type sentinels. It removes
the array-storage advantage of handles but adds pointer scanning. It does not implement identical explicit-release
and stale-handle behavior, so its microbenchmarks do not establish a whole-runtime winner.

## Correctness and review

Tests cover non-monotonic capture creation, shared cells and deep captured recursion, arena pointer stability,
unrooted inactive stack slots, nil initialization on reuse, deletion during traversal, hash growth and collisions,
numeric key equivalence, tombstones that do not root deleted keys, weak-mode changes, finalizer re-registration,
large constant pools, register pressure, branch extensions, and operand mutation during fused comparisons.
The existing source suite also runs against the pinned native C Lua reference.

The verifier rejects branches into the second word of a fused instruction. Instruction limits count logical
instructions exactly; an extension word is operand data. Source diagnostics retain their original coordinates.

The first full performance gate exposed slower public array access. Inlining diagnostics identified a checked
resolver that exceeded Go's inline budget and an extra boundary call. The refined resolver keeps every check,
and Get/Set enter it directly before delegating to table storage. Both the failed and final records are retained;
no baseline or threshold was loosened.

The first capture benchmark included cold setup asymmetrically because the slower baseline ran fewer iterations.
A revised benchmark explicitly warms both implementations before timing. It exposed an 8-byte increase per capture
from separately storing an open stack index and a closed value alongside the new owning-thread pointer.
An upvalue now uses its non-nil thread as the discriminator: its Value stores the integer stack index while open
and the captured Lua value after closing. This retains explicit ownership and the original 24-byte cell size,
without unsafe memory access. Both the failed warmed allocation record and the refined record are retained.

## Remaining boundaries

The fixed chunks and explicit stack top retain high-water storage until state closure. This trades stable addresses
for some cold-state slack and is not a claim of minimum memory consumption. Hash tombstones are compacted on
insertion, not deletion, to preserve deletion-safe traversal. Inserting new keys can invalidate traversal order.

The collector is still explicit and synchronous. Automatic collection needs temporary roots at allocation boundaries;
the new weak-table lists alone do not make automatic collection safe. Thread storage is separated, but coroutine
reachability, scheduling, and yield semantics remain future work. No standard library or metamethod support was added.

The next step proposed by this review was rooted Lua error values and the common unwind/result-delivery protocol,
followed by protected calls and controlled host reentry. That work is now covered by the
[protected execution review](continuations-review.md), including broader performance comparisons.

# Collection and weak references

Lua reachability cannot be delegated entirely to Go's collector. Lua specifies weak tables, ephemerons,
finalization, resurrection, and collector controls. Go manages the memory storing our runtime structures;
the experimental Lua collector decides which Lua objects remain logically reachable.

## Current proof of semantics

Raised values are rooted throughout their host callback, and pending failures are traced during unwinding.
An error escaping to Go owns an explicit root until its LuaError is closed or returned through a host callback.

`Collect` performs a synchronous full collection. It marks explicit host roots, the thread's live stack range,
and active functions. Inactive high-water storage is not traced. Functions trace loaded constants and captures,
without tracing sibling closure objects. Tables trace live array and hash entries according to weakness settings.
Hash tombstones are not roots. Collection uses an explicit work list instead of recursive object-graph traversal.

A weak-key, strong-value table is an ephemeron: its value becomes reachable only when the key is independently
reachable. The collector repeatedly traces newly reachable values until no ephemeron adds an object. A value
pointing back to its otherwise-dead key cannot keep that key alive. Weak strings retain Lua's value-like string
semantics; tables and functions are the collectible object kinds currently supported.

Weak values are cleared before pending finalizers are retained. Pending finalizers and their graphs are then
marked, ephemerons converge again, and newly discovered weak tables have dead values cleared too. Weak keys are
cleared after this marking phase. Sweeping zeros released objects, invalidates handles, and removes dead strings
from the intern table. Finalizers then run in reverse registration order.

The second weak-value pass matters: a table reachable only through a pending finalizer can itself contain weak
references. Review added a regression test ensuring such a reference clears before its target is swept.

Weak and finalizer-bearing tables have separate weak-handle tracking lists. Specialized phases visit those lists
rather than scanning every table slot. Lists are compacted by generation and current registration at collection;
ordinary full marking and arena sweeping still inspect the heap. Changing weakness and re-registering a finalizer
do not introduce duplicate tracking entries.

## Finalizers and shutdown

`SetFinalizer` is an experimental host API. It tests registration order, warnings, allocation during callbacks,
and resurrection through explicit roots. It is not Lua metatable-based `__gc`. Finalized objects survive their
finalization cycle and are reclaimed subsequently unless resurrected. A registration clears before its callback,
so it does not automatically run twice. Callback errors become returned warnings.

Recursive collection is rejected. Shutdown runs currently registered finalizers and releases backing storage.
Hosts must close states explicitly. Registration during shutdown, Lua warning hooks, protected Lua finalizer
calls, userdata, and metatable registration rules require further conformance work.

## Remaining design work

- Automatic collection needs scoped temporary roots and allocation accounting.
- Incremental and generational modes need invariants, write barriers, and pause/throughput measurements.
- Coroutine stacks and userdata must participate in tracing when implemented. Captured locals and explicit
  host references already participate, including captures closed during error cleanup.
- Lua `__gc`, `__close`, and error unwinding must integrate with real Lua calls.
- Collector controls must implement the target Lua version's observable behavior.
- Arena capacity follows its high-water mark until closure. Sweeping releases object payloads but does not shrink
  arena chunks. Retained-memory and pause measurements must cover long-lived states.

The collection benchmark measures allocation churn followed by explicit collection and checks live object counts.
It does not establish collection competitiveness with C Lua. Both Go collection costs and Lua tracing costs must
be included in later representative application benchmarks.

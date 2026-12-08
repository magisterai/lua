# Collection and weak references

Lua reachability cannot be delegated entirely to Go's collector. Lua specifies weak tables, ephemerons,
finalization, resurrection, and collector controls. Go manages the memory storing our runtime structures;
the experimental Lua collector decides which Lua objects remain logically reachable.

## Current proof of semantics

Raised values are rooted throughout their host callback, and pending failures are traced during unwinding.
An error escaping to Go owns an explicit root until its Error is closed or returned through a host callback.

`Collect` performs a synchronous full collection. It marks explicit host roots, the live part of the stack,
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
calls, and metatable registration rules require further conformance work.

## Incremental collection

Collection is automatic and incremental, following C Lua's incremental collector. `SetAutomaticCollection`
turns it off. `Collect` still runs a complete cycle at once, abandoning any cycle in progress.

**Pacing.** The memory charge is the collector's clock. A cycle starts when the charge reaches 250% of what
survived the previous cycle, or half the memory limit if that is lower. From then on, every 9,600 bytes of
allocation buys one step of 2,400 slots of marking or sweeping, so a cycle finishes while the heap grows by about
a quarter. An allocation larger than one step's bytes owes a step for each, up to 64 at once.

**Parameters.** Those three numbers are C Lua's `pause`, `stepsize`, and `stepmul`, with its defaults, and a
script changes them with `collectgarbage("param", name, value)`. A step handles `stepmul` percent of
`stepsize / 8` slots, the reference's formula, and a step size or multiplier of zero makes every step a whole
cycle. Values are kept in the reference's one-byte encoding, so 30,000 reads back as 28,800 in both. Whatever a
script sets, a cycle still starts by half the memory limit. `minormul`, `majorminor`, and `minormajor` are stored
and read back and do nothing.

**Mode.** `collectgarbage("generational")` and `("incremental")` switch a name and return the previous one.
There is one collector. In generational mode `collectgarbage("step")` runs a whole collection and returns
false: a program sees the garbage a young collection would have freed, freed. A state starts in incremental
mode, as a C Lua state does; the standalone `lua` program switches to generational before running a script.
Steps run at instructions that allocate, before they allocate, and on entry to a host callback, because a
callback's allocations cannot step the collector themselves. At both points every live value is in a register
or reachable from one. Steps are not charged to the instruction budget; their size is fixed.

**Phases.** Outside a cycle every object is unmarked. Starting a cycle marks the roots. Marking steps traverse
objects from a work list. One atomic step ends marking: it marks the roots again, settles ephemerons, and clears
weak references. Sweep steps then go over the arenas in order, releasing unmarked objects and unmarking the
survivors; [the sweep](#the-sweep-and-the-size-of-an-arena) is described below. The atomic step is
proportional to the stack and the weak tables, not to the heap.

**Large tables.** A step traverses a table only as far as its budget allows, and at least 64 slots, then leaves
it as the cycle's one partial table; the next step continues it before anything else. Writes into the table need
no extra care, because the barrier marks whatever is stored. Rebuilding the table's storage moves entries without
a barrier, so the traversal remembers the array and hash storage it was reading and starts the table over when
either has been replaced. The 64-slot minimum lets the step that reaches a small table finish it, so marking
always outpaces a program that allocates one small object per step.

**Write barrier.** While marking, storing a reference into a table, a closed captured variable, or a metatable
slot marks the stored value. Closing a captured variable marks its value too, because the closure may already be
traversed and the stack slot is about to die. The stack, frames, and host roots have no barrier, which is why
the atomic step marks them again. Making a weak table strong during marking marks its contents.

**New objects.** An object created while marking is marked and queued for traversal. An object created ahead
of the sweep, which is below it in the arena being swept or in an arena not yet swept, is marked so the sweep
keeps it; one created behind the sweep stays unmarked like every survivor.
Looking up an interned string that the sweep has not reached marks it, and the weak function cache ignores such
a function: both would otherwise hand out an object about to be released.

**At the memory limit.** When an instruction fails with `ErrMemoryLimit`, the interpreter completes a full cycle
and, if that brought the charge under the limit, runs the instruction again. If it fails again at once, the
memory it needs is live and the error stands. The limit therefore bounds live memory plus one step of slack.
An allocation a host callback requests through the state gets the same full cycle before it is refused, but
the callback is never run again. Stack and frame growth past the limit stops execution at the next instruction;
a full cycle runs there, and if it makes room execution continues with its instruction budget intact. A call
that ends over the limit gives its stack and frame storage back, so the state stays usable. A finalizer that
reaches the limit gets the same full cycle, as it does from C Lua's emergency collection: the cycle runs no
finalizer, the object being finalized is a root while its finalizer runs, and the objects whose finalizers
have yet to run are kept as every object with a finalizer is.

**Host values.** Collection never runs while only host code is running. During a callback, values the host
creates through the state and results it receives from a reentrant call are held as roots until the callback
returns. Between calls nothing collects, but a cycle may finish during the next call, so a value kept across
calls must be retained. Those roots are released only when the callback returns: a callback that creates or
receives many objects keeps all of them. Each root is charged 16 bytes against the memory limit, and a reentrant
call whose results cannot be rooted within the limit fails with `ErrMemoryLimit`.

**Finalizers.** The step that ends an automatic cycle's marking runs the host finalizers of unreachable tables,
in the same order and with the same resurrection rule as `Collect`; a later cycle releases them. Lua `__gc`
handlers are queued there and run at the next allocating instruction or host call; see
[core language](core-language.md#finalizers). A finalizer
therefore runs between two Lua instructions or on entry to a host callback. It cannot ask for a collection or
call Lua, and what it creates is rooted only while it runs. Its errors, and the count of finalizers run, are reported
by the next `Collect` (at most 64 errors are kept). An emergency cycle at the memory limit keeps finalizer tables
alive without running them, because it can happen inside a callback.

Tests run every source case with a step at each allocation and compare results with collection off, then walk
the heap for references to released objects. Each barrier and coloring rule has a direct test, and removing any
of fourteen of them makes a test fail. Further cases cover host-only allocation with and without a limit, live
memory over the limit, automatic finalization, explicit collection inside a callback, charged callback roots,
and stack growth at the limit. Removing any of eleven of those rules also makes a test fail. Large-table
traversal is tested against every way a table's storage can change while it is partly traversed.

## The sweep and the size of an arena

An arena keeps two bits for each slot, occupied and marked, in a word of each for every chunk of 32 slots,
apart from the slots. The collector marks an object by its bit, and sweeps a chunk by its two words: the
slots to release are those occupied and not marked, and clearing the marks of the survivors is one store. A
sweep therefore reads no slot but the ones it releases. A chunk with nothing to release costs it a word,
whether the chunk is full of live objects or empty. Marking an object that is already marked reads no slot
either, which is most of the marking of a string that many tables have as a key.

Before, the two were fields of the slot, and a sweep read every slot the state had ever used. A state that
had held 100,000 tables and dropped them then made a table of two fields in 248 ns, where a new state made
it in 49: every cycle went over 100,000 empty slots. Measurements are in the
[performance record](../../performance/arena-sweep.md).

**Giving room back.** The sweep of an arena goes from its high end down. The slots it frees go on a list
that gives out the last one first, so the next object gets the lowest free slot. Objects then gather at the
low end, and the high end empties. When the sweep of an arena begins, the chunks above the last one that
holds an object are let go of, but for a quarter as many as are in use and one at least. Nothing but a sweep
frees a slot, so a chunk that is empty when a sweep begins has held nothing since the sweep before went over
it. The quarter is for a program that uses a little more in one cycle than in the next, which would
otherwise make the same chunks again and again.

**Generations.** A handle holds the generation of its slot, and a slot that is freed moves to the next one,
so a handle to an object that is gone matches nothing. A chunk that is let go of takes the generations of
its slots with it. The arena therefore remembers the highest generation any slot of a chunk it let go of had
given out, and a slot made later begins after it. A slot whose generations are used up is given out no more,
and its chunk is never let go of.

**What it does not do.** A chunk in the middle of an arena that empties stays, and costs each sweep its
word. An object that lives long and was made while a sweep was at the high end can keep chunks below it from
being let go of.

**Verification.** A test runs an arena against a model for 200 rounds of allocation, marking and sweeping in
steps of every size, with the chunks let go of in a third of them, and checks after each that every object
is there, that no released handle is found, and that no mark is left. Others check that objects are given
the lowest slots, that an arena lets go of its high end and makes the chunks again without a handle to what
they held being taken for a new one, that a slot with no generation left is never given out and keeps its
chunk, and that a state that held 20,000 tables, strings, closures and coroutines keeps fewer than 4,000
slots of each afterwards. Seven comparison chunks hold a peak of objects, drop most or all of them, and go
on: all agree with C Lua 5.5.1.

## Remaining design work

- A generational mode would need object ages and a second barrier; no workload has shown the need.
- Pauses and churn throughput are [measured](../../performance/incremental-collection.md) by driving the
  collector directly. Pauses inside running programs, with deep stacks or large weak tables, are not.
- The atomic step grows with the stack depth and with weak tables, which it clears whole.
- Coroutine stacks, captured locals, explicit host references and [userdata](userdata.md) all participate in
  tracing, including captures closed during error cleanup.
- There is no generational collector; the mode is accepted and is a name.
- An arena lets go of the chunks at its high end and of no other. Retained-memory and pause measurements
  must cover long-lived states.

The collection benchmark measures allocation churn followed by explicit collection and checks live object counts.
It does not establish collection competitiveness with C Lua. Both Go collection costs and Lua tracing costs must
be included in later representative application benchmarks.

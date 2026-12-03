# Host calls in place

A host function called with a fixed number of arguments runs in its caller's registers. This document says why
that is sound and what depends on it. Measurements are in the
[performance record](../../performance/host-calls.md).

## What changed

Before, every call to a host function went through the general entry: a frame above the caller's registers, the
arguments copied into it, the rest cleared, and a return to the top of the interpreter loop, which noticed a
host frame and ran it. Results were then copied back down.

Now `enterFixed` hands a host callee to `callHost`, which pushes a frame whose base is the first argument, runs
the function, moves its results one register down to where the caller expects them, and pops the frame, all
before the interpreter loop continues. Nothing is copied on the way in. `SetResult` writes over the arguments,
as it always did within the function's own frame.

The general entry is still used when the call cannot simply proceed: the instruction budget is spent, the frame
limit is reached, or the caller is itself a host frame. It reports the limit at a point where the interpreter can
resume, so limits behave exactly as before. Calls with a variable number of arguments or results, and tail
calls, also still take it.

## Why the caller's registers are free

The compiler evaluates a call's function and arguments into the registers at the top of those in use. Locals
are below them; nothing live is above. So from the first argument upward the caller's registers are free for
the callee: for its results, however many, and for anything it calls.

`pcall` and `xpcall` run in place too. They leave their frame waiting and enter a callee, which gets a frame
above the caller's registers like any Lua call; its results come back to the waiting frame's own slots. When an
error unwinds to them, the stack top drops into the caller's registers until the protected call delivers its
results, and a message handler's frame is entered there. That is the same free region.

This is an invariant of the compiler, not something the bytecode verifier checks. Hand-built bytecode that kept
a live value above a call's arguments would lose it. Bytecode is not a public interface.

## The collector

The collector already relied on the same invariant: a Lua frame waiting for a call has nothing live above the
called function's register. A host function running in place adds one case. Its frame is the top frame, and the
stack top is still its caller's, far above what it uses. The thread tracks `hostExtent`, one past the highest
slot the running host function was given or has written, and the collector marks the top host frame only that
far, clearing the rest. Without it a value last held by a dead register would never be collected, which the
finalizer tests detect.

## What else rides on the host call path

- **Results are trusted for the library.** `setResults` writes values without the checks `SetResult` makes on a
  host's values, and `argument` reads without checking that the context is active.
- **String methods.** A read of a string's field is answered in the read path: the string metatable's `__index`
  is found through a remembered hash slot, which is read again on every lookup, so replacing or removing
  `__index` is seen. The branch is kept out of line; inlined into the table read it cost every table read 5%.

## Verification

- Ten programs run through in-place calls with and without a collector step at every allocation: locals around
  a call, more results than arguments, fewer than wanted, calls nested in arguments, reentry, errors, a full
  collection in the middle of a call, captures, and generic loops.
- Every instruction budget from one unit up to the exact cost of a loop of host calls is tried; each smaller
  one must stop with the instruction limit.
- The conformance chunks, which use `pcall` and `xpcall` heavily, and four fuzz targets pass.
- Of 16 rules deliberately broken, 12 make a test fail. The other four are conservative redundancies: restoring
  the stack top and the host extent to exact rather than larger values, and setting the extent before the
  collector is paced, which the frame's own argument count already covers.

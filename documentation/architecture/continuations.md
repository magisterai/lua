# Calls, errors, and continuations

State owns the shared heap and host roots. Its executionThread owns registers, frames, open captures, callback
activations, and execution limits. Only the main thread is public today. Future coroutines must participate in
tracing, including their live registers, frame functions, and open captures.

## Result delivery and unwinding

Ordinary Lua calls use explicit frames; fixed calls keep their dedicated entry path. A small continuation tag
on the receiving frame distinguishes ordinary delivery, a pending protected call, and a completed protected
call. Result counts are bounded 32-bit fields, so the tag fits without increasing the 64-byte frame.

`pcall` enters its child and returns control to the interpreter before the child executes. The interpreter
copies successful results behind a true flag. On failure, it closes captures and discards frames up to the
nearest protected receiver, then delivers false and the error value. A ready protected frame completes through
the same result-delivery function as an ordinary call. Deeply nested protected calls do not consume Go stack.
The private continuation sentinel is an interpreter control result; it never escapes through the public API.

One invocation boundary serves both outer calls and synchronous host reentry. One unwind operation closes
captures before discarding frames or reusing their slots. Deferred boundary cleanup also runs when a host
callback panics. Go panics propagate unchanged; they are not converted to catchable Lua errors.

Frames retain stable loaded-routine pointers. A frame pointer itself must not survive a host callback:
reentry can grow the frame slice. The interpreter records the frame index and reacquires the pointer afterward.
Open captures retain their 24-byte representation and close from the end of the ordered capture list.

## Error values and ownership

`CallContext.Raise(value)` raises a validated Lua value. Following Lua 5.5, nil becomes the string
`"<no error object>"`; other values retain their type and identity. The value is rooted until the callback
returns, including when the callback explicitly collects after raising it. The returned error is borrowed for
that callback and must not be saved for later invocations.

Ordinary Go callback errors and runtime errors become Lua strings containing their diagnostic message.
Their Go causes remain available through `errors.Is` and `errors.As`. This is an explicit embedding policy;
use `Raise` when the Lua payload should be a number, table, boolean, function, or other non-string value.
Source diagnostics are separate from the payload, so diagnostic wrapping does not change table identity.

An error escaping to Go is a `*LuaError` with an owned root. `Value()` exposes the Lua payload and `Close()`
releases the root. At the Go boundary that handles or discards the error:

```go
var failure *lua.LuaError
if errors.As(err, &failure) {
    defer failure.Close()
    value, valueError := failure.Value()
    // Inspect value here; it remains alive across collection until failure.Close().
    _, _ = value, valueError
}
```

Inside a callback, either handle and close a nested LuaError, or return it without closing it. Returning it
transfers its root back to the interpreter. The interpreter validates the payload against the receiving state
before releasing the transferred root. Foreign errors are rejected without closing their original owner's root.
A pending failure is traced while frames are unwound and results delivered.

## Host reentry and limits

`State.Call` starts an outer invocation and rejects active reentry. An active host callback instead uses
`CallContext.Call`, which establishes a synchronous, non-yieldable boundary on the same thread. Results are
borrowed, like outer-call results; retain objects needed across collection.

Every callback receives a unique activation token. Argument reads, result writes, raising, and reentry require
that token to be active. A retained context becomes inactive after return, and an outer context is suspended
while a nested callback executes. Reading inactive arguments returns nil or zero; writes and calls return
`ErrInactiveCallContext`. Activation restoration is covered by the shared panic-cleanup boundary.

Instruction accounting stays in the thread and is exact per interpreter dispatch. Protected calls and host
reentry share the outer budget and frame limit. Native host reentry additionally permits at most 128 nested
boundaries because each consumes Go stack. Running out of frames or of nesting is a Lua error a script can
catch; see [stack overflow](stack-overflow.md). The instruction and memory limits interrupt the entire
invocation and cannot be caught by pcall or discarded by a callback. Invalid or foreign handles, closed states,
and inactive contexts are also embedding interruptions. Host callback wall-clock time is not bounded.

## Implemented library surface and next extension

`State.OpenBase(environment)` explicitly installs the [base library](core-language.md#base-library). Loading a
chunk never installs libraries implicitly. `xpcall` is a second pair of continuation tags on the same frame: one
while its callee runs and one while its message handler runs. The other standard libraries and yield/resume
remain future work. A comparison handler returns through a third continuation tag: the receiving frame converts the
result to a boolean and either stores it or takes the fused branch. Other handlers deliver their result as an
ordinary call does, and `__call` is resolved when a frame is entered.
These APIs establish the error and call boundary, not complete Lua conformance.

Metamethod continuations should complete the interrupted instruction after the callable returns. Keep their
operands in explicit runtime state, not Go closures. Raw arithmetic and table operations remain the fast path;
fallback belongs after a type or lookup miss. Checked public methods continue to establish ownership and
lifetime before reaching runtime operations. Yieldable host functions will need an explicit continuation API;
synchronous CallContext.Call must not silently become yieldable.

# Contexts: cancelling a call and giving it a deadline

A call can be given a `context.Context`. When the context is done, because some goroutine cancelled it or its
deadline passed, the call ends.

```go
ctx, cancel := context.WithTimeout(parent, 2*time.Second)
defer cancel()
results, err := state.CallWithContext(ctx, chunk, nil, nil)
if errors.Is(err, context.DeadlineExceeded) {
    // the script ran out of time
}
```

`State.CallWithContext` and `State.ResumeWithContext` are `Call` and `Resume` with a context. `Call` and
`Resume` are the same call under no context, and cost what they did.

## What ends, and how

The error matches `lua.ErrContextDone`, what the context itself reports (`context.Canceled` or
`context.DeadlineExceeded`), and the cause the context was cancelled with. It reads as the cause does, after
the position the script had reached: `job.lua:12:3: context deadline exceeded`. `lua.Traceback` gives the
stack it had there; see [tracebacks](tracebacks.md).

A context ends a call the way the instruction limit does. No `pcall` in the script catches the error, no
`__close` handler and no message handler runs for it, and a coroutine it stops is dead. The state is as usable
afterwards as after any other error. A call whose context is done before it begins runs nothing.

The instruction limit still applies to a call that has a context. A host that bounds a script by time alone
sets the limit high with `State.SetLimits`.

## Host functions

`CallContext.Context` is the context of the call in progress, or the background context when the call was
given none. `State.Context` is the same for code that has the state and not the call. **A host function that
waits is not interrupted**: it hands the context to what it waits for, a request or a query, and returns the
error it gets.

A function that works for long without waiting is stopped where it charges for its work: `CallContext.Spend`
returns the context's error once the context is done, as it returns `ErrInstructionLimit` once the budget is
spent, and the function returns that error. The libraries charge as they go, the pattern matcher among them,
so a pattern that backtracks without end is stopped as a loop is.

## Part of a script on a shorter deadline

A host function can give what it calls a context of its own with `CallContext.CallWithContext`:

```go
func runTool(call lua.CallContext) (int, error) {
    ctx, cancel := context.WithTimeout(call.Context(), toolTimeout)
    defer cancel()
    results, err := call.CallWithContext(ctx, call.Argument(0), nil, nil)
    if errors.Is(err, lua.ErrContextDone) {
        return call.Return(lua.Boolean(false)) // the tool ran out of time, and the script goes on
    }
    ...
}
```

When that context is done, the call it was given to ends and the error comes back to the function. Everything
the call had running is gone, as above, but the script that called the function goes on: the function can
report the failure as a result, or return the error, which is then an ordinary error that a `pcall` catches.
When the context of a call further out is done, everything up to that call ends, whatever the function does
with the error. The contexts need not derive from one another: each call in progress is watched.

## How it works

**The interpreter loop has no check for a context.** It tests one thing between instructions, whether the
thread's budget is spent, and a context is made to look like that, as a [hook](debug-library.md#hooks) is. A
thread that runs under a context is handed its budget a slice of 16,384 instructions at a time, and the rest is
kept in reserve. When the slice is spent the thread stops as if out of budget, looks whether a context is
done, and goes on with another slice. Looking is one receive that does not block, from the channel the context
gave when the call began. `budget_slices.go` is that mechanism, for hooks and contexts both.

A script is charged the same instructions with a context as without, and a hook is given the same events.

The contexts of the calls in progress are a stack in the state, outermost first, and the one that is done
furthest out decides how far the error goes. The error is of the kind that nothing catches for as long as its
call has not returned. When the call returns, to the host or to the host function that made it, the thread is
no longer interrupted and the error is like any other.

## A context that raises

`lua.Raising(ctx)` marks a context for the one call it is given to. When it is done the call does not end.
An error is raised in the script instead, once, before the next instruction of a Lua function: its message is
the cause the context was cancelled with, after the position, and a protected call catches it as any other.
A script that is interrupted this way can clean up and go on, which is what C Lua's `lua` does for an
interrupt from the keyboard and what the [`lua` command](command.md) uses it for.

A host function that works for long is not interrupted, as a C function is not there: the error is raised
when it returns to the script. A context made from a marked one is not marked.

## What is not covered

- **A read from a file ends with the context in two cases.** A file that can be told when to stop waiting,
  which is one with a method `SetReadDeadline` that works, as a pipe, a terminal or a socket of package `os`
  has, is told. Standard input is read on a goroutine of its own when it cannot be told, and what that read
  brings after the context has ended is kept for the next read. `library.Interruptible` is both, for a host
  that reads standard input itself. The read returns the cause of the context to the script as a failed
  read, and the script ends where it next runs. A file of a host's own kind that can wait and cannot be told
  waits on, and so does any write. [Commands](io-os-libraries.md#commands-and-contexts) are stopped.
- **Finalizers and `State.Close` run under no context.** The instruction limit bounds them.
- **Noticing takes up to a slice.** A context that is done is seen within 16,384 instructions, or at the next
  charge of a function that works for long. [Measured](../../performance/conformance.md#contexts), a script
  goes on for 7 to 21 µs in loops and calls, and for up to a millisecond inside string functions, whose work
  a unit of the budget buys more of. A call under a context takes 16 ns longer to begin, and runs as fast.

## Verification

`contexts_test.go` ends a script from inside, so that nothing depends on how long anything takes: fourteen
ways a script might outlive its context, among them a protected call, a variable to close, a coroutine, each
kind of hook, a metamethod, a pattern that backtracks, and a loop of short matches, each of which ends with
a charge that nothing looks at. Others cover a deadline, a cancellation from
another goroutine under the race detector, a host function that limits part of a script, and that a context
changes neither the instructions charged nor the events of a hook.

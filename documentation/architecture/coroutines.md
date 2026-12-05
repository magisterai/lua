# Coroutines

Listing `lua.Coroutine` in an environment installs `coroutine` with `close`, `create`, `isyieldable`, `resume`,
`running`, `status`, `wrap`, and `yield`. A coroutine is a value of type `thread`.

## A coroutine is a second stack, not a goroutine

The interpreter keeps a thread's call frames and values in an `executionThread`, on the heap. A coroutine is
another one. Resuming runs the interpreter loop on it, as a nested Go call; yielding returns from that call and
leaves the coroutine's frames where they are; the next resume carries on from them. This is how the reference
implementation works, with a Go return in place of a `longjmp`.

No goroutine is involved, and that is deliberate:

- **One loop runs at a time**, so the instruction budget and the memory limit cover every coroutine without
  anything being handed between threads of execution.
- **A suspended coroutine is plain data.** The collector traces its stack and frees it like a table. A parked
  goroutine's stack is invisible to this collector, and one that is abandoned stays parked.
- **A switch is a few assignments**, with no scheduler in between.

What goroutines would make easy is yielding from inside a host function that has called back into Lua: a
`table.sort` comparison, a `gsub` replacement function. That is refused with `attempt to yield across a C-call
boundary`, as it is in C Lua. `pcall`, `xpcall`, metamethods, and iterators all run as frames on the coroutine's
own stack here, so a yield passes through them.

## Yielding and resuming

`coroutine.yield` is a host function. It records where its arguments lie, and returns a sentinel that takes the
loop back to the resume without unwinding anything. The resume copies those values out. Next time, it writes its
own arguments into the frame `yield` left on the stack and marks that frame as having its results ready, which is
the state a protected call's frame is in when its callee returns; the loop then finishes the call as it would any
other.

A coroutine can yield only from its outermost run of the loop. Every other run was entered by a Go call, in a
host function or a metamethod the runtime calls for a value, which a yield cannot leave. A `__close` handler is
a frame of the coroutine both at the end of a scope and while an error unwinds to a `pcall`, so it can
[yield in either](core-language.md#to-be-closed-variables).

Resumes nest Go calls, so their depth is bounded at 190. Past that, `resume` reports `C stack overflow`, an
ordinary error. A `__close` handler that closes another coroutine nests the same way and shares the bound.

## Errors and closing

An error that nothing in the coroutine catches ends it. `resume` returns `false` and the error value. The
coroutine keeps its stack, and with it any to-be-closed variables, until `coroutine.close` runs their handlers
and reports the error; this is Lua 5.5's rule. `wrap` closes at once and raises the error in the caller.

A coroutine may close itself, from anywhere: inside protected calls, and inside host functions that called
back, such as a `gsub` replacement. The close leaves all of them as an interruption does, whatever a host
function does with the error, and the `resume` returns after the handlers have run. Those handlers cannot
yield: there is nothing left to come back to.

A coroutine that is closed while it is suspended did not fail, so its handlers are given no error, even when
it yielded from a handler while an error of its own was unwinding. A message handler of an `xpcall` it was
suspended in is not called for an error one of those handlers raises.

A limit of instructions or memory reached inside a coroutine is not an error of the coroutine: it stops the
whole call, through every resume, as it does anywhere else. [Stack overflow](stack-overflow.md) is an error of
the coroutine, which `resume` reports.

## From the host

A host drives a coroutine as a script does. `State.NewCoroutine` makes one of a function, `State.Resume` runs
it until it yields, returns or fails, and `State.CloseCoroutine` ends one that is suspended or has failed,
running the `__close` handlers of the variables it still holds. The coroutine is the same object either way,
so a host can resume what a script created and a script what a host created.

```go
coroutine, _ := state.NewCoroutine(producer)
for {
    values, finished, err := state.Resume(coroutine, nil, nil)
    if err != nil || finished {
        break
    }
    consume(values)
}
```

`Resume` starts a call of its own, as `State.Call` does, with a fresh instruction budget each time. It is
therefore for a host that is not itself being called: a host function running inside a call resumes through
`coroutine.resume`, which shares the budget of the call it is in. A coroutine that fails is dead and its error
is an `*Error`; it keeps its stack until it is closed or collected, so `debug.traceback` can still show where
it failed.

## Host functions that yield

A host function suspends the coroutine it runs in with `CallContext.Yield`, which is `coroutine.yield` for Go.
The values go to whatever resumed the coroutine, and what the next resume passes are the function's results:

```go
// fetch hands a request to the host, and returns to the script what the host answers with.
func fetch(call lua.CallContext) (int, error) {
    return call.Yield(call.Argument(0))
}
```

This is how a script waits for something without a goroutine being parked for it. The script calls `fetch`
as any function; the host, which runs the script as a coroutine, is given the request by `State.Resume`, does
the work however it likes, and resumes with the answer.

**The function ends at the yield.** It returns what `Yield` returns and runs nothing after it, because the Go
call it was running in is gone once the coroutine is suspended; there is nothing to come back into. The frame
it leaves on the coroutine's stack is the one `coroutine.yield` leaves, so resuming, closing, hooks and
tracebacks treat the two alike. `Yield` fails where `coroutine.yield` does, in the same words: outside a
coroutine, and in a function that a host function called. `CallContext.Yieldable` tells beforehand.

## Collection

A coroutine is a collected object. What it holds is its stack, the functions it is running, and an error on its
way to being reported. Three rules keep an incremental cycle correct, since a stack is written without a
barrier:

- **Every reachable coroutine is traversed again when marking ends.** One traversed early in the cycle may have
  run since.
- **A write through a captured variable into another coroutine's stack marks the value.** The coroutine that
  owns the variable may be unreachable, and then nothing would traverse its stack again, while closures that
  share the variable live on.
- **Each thread mirrors whether a cycle is marking**, since the interpreter loop asks the running thread before
  a write. A coroutine created during marking starts with the flag set.

When a coroutine is collected its captured variables are closed first, so that a closure that outlives it holds
the value and not a slot in a stack that is gone. A coroutine that finishes gives back its stack at once.

## Limits

A coroutine costs 256 bytes and its stack, charged as the stack grows. A program that keeps creating coroutines
runs into the memory limit; one that abandons them does not, since they are collected.

## Verification

- 48 chunks agree with C Lua 5.5.1: values passed in and out, status at each point, yields through protected
  calls, metamethods and iterators, the refusals, and the order and arguments of `__close` handlers. Ten more
  are about handlers while an error unwinds: yields from them, errors they raise, a coroutine closed while
  one is suspended, and a coroutine that closes itself inside a host function.
- Go tests run coroutines with a collector step at every allocation; drive a cycle one step at a time while
  moving a value between holders at each point of it, once for each of the three rules above; check that the
  budget is shared, that memory returns exactly after abandoned coroutines are collected, that a limit inside
  nested coroutines leaves the state clean, and that a state closes with coroutines suspended.
- `host_yield_test.go` yields from host functions: to a script and to a host that answers, with more values
  out than came in and with none, through a protected call, a hundred times with a collector step between,
  under a hook, under the context of each resume, and at the two places it is refused.
- Of 24 rules deliberately broken, 20 make a test fail and one breaks the build. Three do not, and stay: marking
  the chain of running coroutines, which the stacks of their resumers already reach; closing captured variables
  at collection, whose absence would show only in Go's own memory; and rooting an error value across the release
  of its coroutine's stack, during which nothing can collect today.
- This revision has not been fuzzed or benchmarked.


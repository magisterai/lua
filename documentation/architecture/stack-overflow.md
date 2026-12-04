# Stack overflow

Running out of stack is an ordinary Lua error, as in C Lua. `pcall` catches it, a message handler receives it,
`resume` reports it, and the message is the reference's. Nothing here is a Go stack overflow: Lua calls,
protected calls, and metamethods run on explicit frames, so each limit below is a number the runtime checks.

## The limits

| Limit | Default | Message | Go sentinel |
| --- | --- | --- | --- |
| Call frames on one stack, set with `SetLimits` | 200,000 | `stack overflow` | `ErrFrameLimit` |
| Values on one stack | 4,000,000 | `stack overflow` | `ErrFrameLimit` |
| Nested `pcall` and `xpcall` | 200 | `C stack overflow` | `ErrHostCallLimit` |
| Nested host callbacks, as in `gsub` or `sort` | 128 | `C stack overflow` | `ErrHostCallLimit` |
| Nested resumes and nested `coroutine.close` | 190 | `C stack overflow` | none |

An overflow that nothing catches reaches the host as a `LuaError` carrying the message, and `errors.Is` finds the
sentinel behind it. The instruction budget and the memory limit are different: they stop the call, and no
script can catch them.

`stack overflow` carries the position of the call that did not fit, as any runtime error does.

Protected calls nest no Go calls here and could nest as deep as the frame limit. They are limited to 200 because
that is what a program meets in C Lua, where each is a C call. A program that recurses through `pcall` and
re-raises builds a longer message at every level, and 100,000 levels of that took 20 seconds.

## Room to handle the error

When a stack overflows, 200 more frames and 12,800 more values become available on it. `__close` handlers of
the frames being left run there, while the stack is still full, and so does anything an `xpcall` message handler
calls. Running out of that room too is `error in error handling`, without a position. The room is withdrawn
when a `pcall` catches the error or the message handler returns, provided the stack is back inside its limits
by then, and when the outer call ends. A catch made inside the room, by a handler running there, leaves it open.
C Lua keeps 200 slots back for the same purpose.

After the outer call returns, a stack that overflowed is given back whole; storage is otherwise kept at its
high-water mark.

## Errors in a message handler

An error raised by an `xpcall` message handler goes to the handler again, with the new error value. In C Lua
each such call nests a C call, so the count is bounded the same way: when the nesting of protected calls plus
the attempts reaches 200, the handler is told `C stack overflow`, and at 220 the result is
`error in error handling`. The attempt count lives in a stack slot of the `xpcall` frame.

## Differences from C Lua

- **Depth.** C Lua's frames overlap and its limit is 1,000,000 stack slots, so a small recursive function reaches
  a depth near a million there and 200,000 here. A host can raise the frame limit. The limit on values is four
  times the reference's because a call here copies its arguments.
- **Metamethods recursing** stop at the frame limit with `stack overflow`. In C Lua each is a C call, and they
  stop near 200 with `C stack overflow`.
- **Counts differ by a few.** C Lua's 200 C calls include the ones that started the program.

## Evidence

27 chunks in the conformance suite compare messages and outcomes with C Lua 5.5.1, none of them a depth.
`stack_overflow_test.go` checks what the reference cannot show: the Go error, the memory given back, the exact
depth under a configured limit, and the counters after every way a protected call can end. `cstack.lua` of C
Lua's own suite passes whole once its `io` use is set aside.

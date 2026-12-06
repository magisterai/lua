# Tracebacks for a host

An error that ends a call tells the host where the script was: the stack of functions, innermost first, in
the form `debug.traceback` writes.

```go
if _, err := state.CallWithContext(ctx, chunk, nil, nil); err != nil {
    log.Printf("%v\n%s", err, lua.Traceback(err))
}
```

```
job.lua:2:22: bad value
stack traceback:
	[C]: in global 'error'
	job.lua:2: in upvalue 'check'
	job.lua:5: in field 'run'
	job.lua:7: in main chunk
```

`lua.Traceback` takes any error and returns the empty string for one that has no stack: an error no script
raised, such as one from compiling. `Error.Traceback` is the same for an `*Error` in hand. The debug library
need not be among the script's libraries.

## Which errors have one

- **An error nothing in the script catches.** The stack is the one the error was raised at. A host function
  that runs part of a script with `CallContext.Call` is handed the error with that stack, its own callers
  included, and the stack stays with the error when the function returns it.
- **A call that is stopped**, by the instruction limit, the memory limit or its
  [context](contexts.md). This is where a script that ran out of time was. The error is otherwise what it
  was: it matches `ErrInstructionLimit` or `ErrContextDone`, and its position is a `*SourceError`.
- **A coroutine that fails under `State.Resume`.** The stack is the coroutine's.

An error raised while a protected call of the script's stands to catch it has none, for the script may deal
with it; a script that wants the stack there takes it with `xpcall` and `debug.traceback`, as in C Lua. If the
script raises the value again, the stack is that of the place it did so.

## How it works

**The text is not made when the error is.** Where an error is found to have nothing to catch it, in the one
place every such error passes, what the text will say is copied out of the frames: for each function its code,
its line, and the instruction of its caller that called it. A deep stack gives the first ten and the last
eleven levels, as the reference shows them, so the copy is at most twenty-one records, in one allocation
with their header.
`debug.traceback` makes the same copy, on the Go stack, and writes it out at once.

The text is made from the copy when it is asked for. Finding the name a function was called by reads its
caller's code backwards from the call, which is the expensive part, and an error whose stack nobody reads does
not pay for it. The copy holds code and names and no value of the state's, so the text can be asked for after
the error is closed, after the state is, and from another goroutine.

**A call that is stopped keeps the first stack.** The error of a limit or a context passes every call on its
way out, host functions and coroutines among them, and each sees a shorter stack. The stack is taken where the
error is first seen and kept in the state until the call returns. The position in the message is likewise the
one the script had reached, not that of a call further out.

## Differences from C Lua

C Lua has no host traceback as such: a host sets a message handler for its call, as the `lua` program does,
and the handler usually calls the traceback function. What that prints and what `lua.Traceback` returns agree
line for line on the scripts compared, with these differences.

- **No line for the host.** The `lua` program ends a traceback with `[C]: in ?`, which is its own function.
  Nothing stands for the host here, as for [the debug library](debug-library.md#differences-from-c-lua).
- **A stopped coroutine gives its own stack**, not that of what resumed it. C Lua has no limit that stops a
  script, so nothing to compare with.
- **An error of a `__close` handler** that runs because an uncaught error is leaving shows the calls that
  failed below the handler. In C Lua they are gone by then. Under a protected call they are hidden, as there.
- **A host function has a message handler of its own**, for the call it makes with
  `CallContext.CallHandled`. A handler can do more than take a traceback: it runs where the error was raised
  and can look at the variables there. It is called for an error that no protected call above the host
  function's call catches, as the handler of `lua_pcall` is, and it adds no function to the stack: the
  [`lua` command](command.md) runs every chunk under one. A call from outside any host function,
  `State.Call`, has none.

## Verification

`tracebacks_test.go` checks the text line by line for an error from `error` and from a failed operation, a tail
call, a host function that runs part of a script, with and without a protected call around it, a `__close`
handler that raises, a stack deep enough to be cut and one that overflows, a script stopped by its limit and
by its context inside a function, a protected call, a coroutine and a host function that charges for its
work, a part stopped by a host function's own context, a coroutine the host resumes, and a traceback read
after the error and the state are closed. Eleven scripts with errors in methods, metamethods, iterators,
coroutines and library functions were run by the `lua` program too, and its traceback is the same but for its
last line.

[Measured](../../performance/conformance.md#errors), the copy costs an error that reaches the host about
50 ns and one allocation, and making the text of a stack of twelve functions about 600 ns more.

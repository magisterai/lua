# Debug library

Listing `lua.Debug` in an environment installs `debug` with `gethook`, `getinfo`, `getlocal`, `getmetatable`,
`getregistry`, `getupvalue`, `getuservalue`, `sethook`, `setlocal`, `setmetatable`, `setupvalue`,
`setuservalue`, `traceback`, `upvalueid`, and `upvaluejoin`. Results were compared with C Lua 5.5.1 case by
case; see [conformance](core-language.md#conformance).

The library reads and changes what a script is otherwise kept from: the variables of running functions, the
upvalues of any function, and the metatable of any value. A host that does not trust a script leaves it out of
the script's environment, and nothing else in the runtime depends on it.

## What it reads

Everything the library reports was already there for error messages, with three additions.

- **A frame says how it was entered.** It records that it replaced its caller in a tail call, how many values
  `__call` handlers put before its arguments, and that it is a `__close` handler run at the end of a scope.
  These fit in the three bytes a frame had spare.
- **A function knows where it was defined.** A routine carries the lines of its opening and closing keywords,
  and a program the chunk name it was loaded under, of which messages show only a shortened form.
- **Instructions are placed where the reference places them.** A function is made, and a function returns, on
  the line of its closing `end`, and a chunk ends at its last token. This changes no error message; it is what
  `activelines` and a traceback read.

A level counts frames from the top of a thread's stack, and a host function has a frame like any other, so
level 0 is the debug function itself, as in C Lua. The reference adds a frame for the C function that started
the script. Nothing stands for the host here, so a traceback ends one line sooner and the level above the
outermost chunk does not exist.

## Names

A function is named by how it was called, which the calling instruction says: the register it was called
through is followed back to a local, an upvalue, a global, a field, a method or a constant. This is the search
error messages already made, in [`variables.go`](../../variables.go). A function entered by a metamethod is
named for the event, a loop's iterator is `for iterator`, and a finalizer is `__gc`. A function that host code
called, or that a tail call entered, has no name: no instruction is left that could give one.

A traceback falls back on the name a library was installed under, as in `function 'string.rep'`, and then on
where the function was defined, as in `function <file.lua:12>`.

## Variables

The locals of a frame are those in scope at the instruction it is at, in the order declared. The compiler
records each local's register and the instructions it is in scope for, including the hidden registers of a
loop, which are named `(for state)` as in the reference. Past the locals, whatever else the frame's registers
hold is `(temporary)`, and a host function's arguments are `(C temporary)`. Negative numbers are the varargs.

An upvalue's identity is a light userdata whose number is given to its cell when first asked for. Two closures
that share a variable hold one cell, so they report the same number. The numbers are kept beside the cells,
weakly, so asking keeps no variable alive and costs a closure nothing.

## Metatables of every type

A table has its own metatable. For every other type the state holds one that all values of the type share,
which `debug.setmetatable` and `State.SetMetatable` set; the two kinds of number have the same one. Strings had
theirs already, and the others use the same slot, so finding a handler is one rule for every value.

Two details follow the reference. A core error names a value by its type unless it is a table whose metatable
has `__name`, while an error about an argument uses `__name` for any value. And a bitwise operator on a float
with no integer value asks the number metatable for a handler before it fails.

## Tracebacks

`debug.traceback` writes the reference's lines: where each function is, and what it is called. It is most often
given to `xpcall` as the message handler, which is called while the functions that failed are still on the
stack; see [message handlers](continuations.md#message-handlers).

## Hooks

A hook is a function called as a thread runs: when a function is called or returns, when execution reaches a
new line, and every so many instructions. Each thread has its own events and count.

**The functions are in a table of the registry**, `_HOOKKEY`, with the threads for keys, as in C Lua: the keys
are weak, and the table is its own metatable. `debug.sethook` records the function there and the function is
looked up for each event, so what a script puts in the table by hand is what is called. A coroutine starts
with the events and count of the thread that made it and with no entry in the table: until it is given a hook
of its own it calls nothing, and `debug.gethook` in it returns nil for the function.

**The interpreter loop has no check for hooks.** A thread already stops when its instruction budget is spent,
which the loop must test on every instruction. A thread with a hook is handed its budget a slice at a time and
the rest is kept in reserve: one instruction for the events that depend on where execution is, and the count
for a hook that only counts. When the slice is spent the thread stops as if out of budget, the hook is called
for whatever is due there, and the thread goes on with another slice. A thread without a hook never takes
this path, and the budget a script is charged is the same with a hook as without, plus what the hook function
itself runs. `budget_slices.go` is the slicing, which a call under a [context](contexts.md) uses too.

- **Call** is given at the first instruction of a function, and for a host function before it runs. A frame
  remembers that it was announced, so a loop back to a function's first instruction is not a second call.
- **Return** is given before a function's return instruction, and for a host function when it has returned.
  A tail call gives `tail call` for the new function and no return for the one it replaces.
- **Line** is given when the line changes, at each backward jump, and on entering a function, as in C Lua. A
  return into a caller is not a new line.
- **Count** is given when that many instructions have been charged since the last one.

**What a call or a return passes** can be read from its hook. `debug.getinfo(2, "r")` gives `ftransfer` and
`ntransfer`: the number of the first value, as `debug.getlocal` numbers the variables of that function, and how
many there are. A call passes its arguments, for a Lua function those its parameters name. A return passes its
results, which `getlocal` shows as temporaries. Outside a call or return hook both are zero.

A function loaded without its lines still gives line events, with nil for the line: on entry and at each jump
back, where the event would come whatever the lines were.

The hook function runs as a nested call with the thread's whole budget, and is not itself hooked. An error it
raises is an error of the code it interrupted. While it runs, level 2 is the function the event is about, at
the instruction it is about to run.

## Differences from C Lua

- **Three shapes of statement that spans lines** give a hook other lines than in C Lua: a concatenation of
  locals, a table constructor with list items, and a generic loop whose `do` is on a line of its own. Everywhere
  else an instruction is on the reference's line; [source compilation](source.md#lines) says how.
- **Count events** fall where this runtime's instructions do, which are not C Lua's.
- **No `debug.debug`**, which reads commands from a terminal.
- **A constant local is listed.** C Lua gives a `<const>` local initialized with a constant no register, so
  `getlocal` does not list it there.
- **A generic loop has two hidden variables, or three when it may have a closing value**, which is when its
  expressions end in a call. C Lua always has three. They are listed in the reference's order, before the
  loop's own variables.
- **The results of a host function are at the bottom of its frame**, where its arguments were, so in a return
  hook `ftransfer` is 1 for one. In C Lua the results follow the arguments.
- **A host function has no upvalues unless it was created with captured values.** The iterator `gmatch`
  returns captures its subject and its pattern, where C Lua's has a third for its state.
- **A global Lua function that host code calls** is named by where it was defined. C Lua finds its global name.

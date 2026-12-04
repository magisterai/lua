# Debug library

Listing `lua.Debug` in an environment installs `debug` with `getinfo`, `getlocal`, `getmetatable`,
`getregistry`, `getupvalue`, `getuservalue`, `setlocal`, `setmetatable`, `setupvalue`, `setuservalue`,
`traceback`, `upvalueid`, and `upvaluejoin`. Hooks are not there yet; see [TODO.md](../../TODO.md). Results were
compared with C Lua 5.5.1 case by case; see [conformance](core-language.md#conformance).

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

An upvalue's identity is a number given to its cell when first asked for. Two closures that share a variable
hold one cell, so they report the same number. The numbers are kept beside the cells, weakly, so asking keeps
no variable alive and costs a closure nothing.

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

## Differences from C Lua

- **No hooks.** `sethook` and `gethook` are absent, and so is the interactive `debug.debug`.
- **`upvalueid` returns an integer**, not a light userdata. It compares the same way.
- **A constant local is listed.** C Lua gives a `<const>` local initialized with a constant no register, so
  `getlocal` does not list it there.
- **A generic loop has two hidden variables, or three when it has a closing value.** C Lua always has three.
- **A host function has no upvalues unless it was created with captured values.** The iterator `gmatch`
  returns has some in C Lua and none here.
- **A return that spans lines** is on the line it begins on. C Lua places it on the last.
- **A global Lua function that host code calls** is named by where it was defined. C Lua finds its global name.

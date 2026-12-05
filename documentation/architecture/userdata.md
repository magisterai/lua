# Userdata

A userdata is a value of the host's that a script holds and cannot look into. There are two kinds, and to a
script both have the type `userdata`.

## Full userdata

`State.NewUserdata(value, bytes, userValues)` wraps any Go value. The script can pass it around, use it as a table key
and compare it; what else it can do is what the userdata's metatable says, which the host sets with
`State.SetMetatable`. `State.Userdata` gives the host its value back, and reports false for anything that is not a
full userdata of that state, which is how a host function checks its arguments.

```go
metatable, _ := state.NewTable(0)        // filled once with __index, __name and the rest
file, _ := state.NewUserdata(handle, 4096, 0)
state.SetMetatable(file, metatable)
```

A full userdata is an object like a table. It has an arena of its own, a metatable of its own, and as many
user values as the host asked for when it made it: Lua values that live as long as the userdata does, which
`State.SetUserValue` and `debug.setuservalue` set. Most have none, as the files of the io library have none,
and then `debug.setuservalue` fails as it does in C Lua. The collector follows the metatable and the user
values. The host counts them from zero and a script from one.

**Memory.** The runtime cannot see inside a Go value, so the host says how many bytes the userdata stands for
when it makes it. That much is charged to the memory limit until the userdata is collected.

**Collection.** A userdata is finalized as a table is, by the same code: a metatable that has `__gc` when it is
set registers it, and `State.SetFinalizer` registers a host function, which is how a host releases what the
userdata wraps. A to-be-closed variable may hold one whose metatable has `__close`.

**Names.** An error names a userdata by the `__name` of its metatable, as C Lua does: an operator applied to
one reports `attempt to perform arithmetic on a File value`, and a wrong argument `File expected, got number`.

## Light userdata

`lua.LightUserdata(number)` is a number of the host's choosing with the type `userdata`. It is not an object:
there is nothing to collect, two with the same number are equal, and all of them share one metatable, which
only `debug.setmetatable` and `State.SetMetatable` can set. `debug.upvalueid` returns one.

In C Lua a light userdata is a pointer. A Go pointer cannot be kept in a value, which the Go collector does not
scan, so the host keeps the pointer and hands out a number for it.

## Two kinds of value

Full and light userdata are two kinds of `Value`. The kinds that are objects stand together, strings to full
userdata, so that one comparison tells an object from a scalar; light userdata comes after them, which left
the numbers of the existing kinds as they were.

## Differences from C Lua

- **A light userdata is a number, not a pointer.**
- **The files of the io library are full userdata**, made through the interface a host uses, so the chunks
  about files compare full userdata with C Lua. Light userdata is compared through `debug.upvalueid`.

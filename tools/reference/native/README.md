# Native adapter

`runner.c` is the small C-only boundary needed to benchmark C Lua without a foreign-function bridge. It accepts
a setup script, expected integer result, repetition count, and warmup count. The script returns a function followed
by its arguments. The adapter retains those values on the Lua stack and invokes the function with `lua_pcall`.
No Lua interpreter source has been modified; the build links the pinned upstream `onelua.c` library.

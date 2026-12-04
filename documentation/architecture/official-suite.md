# C Lua's test suite

C Lua ships its own tests, about 18,000 lines in `refrences/lua-c/testes`. `TestOfficialSuite` runs each file as
far as it goes. The files stay in the reference checkout; the test is skipped when the checkout is absent, and
`LUA_TESTS` names another location.

## How a file is run

Each file is one chunk that asserts as it goes, so it stops at the first thing it cannot do. The runner records,
for each file, whether it finished, how many lines it printed, and where and why it stopped. The files print a
line for each group of tests, so the count is a measure of progress. The record is `testdata/official-suite.json`.

The test fails when a file that finished no longer does, or when a file prints fewer lines than its record. A
file that gets further passes and says so; `LUA_UPDATE_BASELINE=1` rewrites the record, which is how progress is
kept.

The runner sets the suite's own switches `_port`, `_soft`, and `_nomsg`, which turn off tests that depend on the
platform or run long. It also supplies a stand-in for `require`, which this runtime does not have and which
nearly every file calls in its first lines. The stand-in returns an open library by name, runs the two modules
that are files of the suite, and returns an empty table for `debug`, so that a file runs until it first uses a
debug function. Without it, 15 files would stop at line 6 and say nothing more.

Eight files are not run: the driver, the tests of the standalone interpreter, of the C API and of the C
allocator, two that need gigabytes, and two that are modules.

## Record

Ten files of 26 finish: `big.lua`, `code.lua`, `constructs.lua`, `gc.lua`, `gengc.lua`, `goto.lua`, `math.lua`,
`tpack.lua`, `utf8.lua`, and `vararg.lua`. What stops the rest, by cause:

| Cause | Files | Kind |
| --- | --- | --- |
| `io`, `os` | attrib, cstack, errors, events, files, locals, sort, strings | missing libraries |
| `package` | bitwise, nextvar | missing library |
| `string.dump` | calls | missing function |
| Debug hooks | db | missing functions |
| A coroutine closing itself from a host callback | coroutine | missing |
| The iterator of `gmatch` has no upvalue | closure | difference |
| Equal strings are one object | literals, pm | difference, deliberate |

Each file stops at its first obstacle, so more lie behind these. `errors.lua` checks about 250 error messages:
apart from those about files and light userdata all agree, and it runs to line 306, where it needs
`string.dump`. `cstack.lua`, which tests stack overflow, needs `io` only for a module it loads, and passes
whole with that set aside. `closure.lua` stops eighteen lines from its end.

`pm.lua` stops where it checks that `gsub` returns a new string object, by comparing `%p` of two equal strings,
and `literals.lua` where it checks that two long strings built apart are two objects. Every string is interned
here, so equal strings are the same object. Nothing but `%p` can tell.

## Bugs it found

Two were fixed in the change that added the runner:

- **String escapes above the Unicode range.** `"\u{7FFFFFFF}"` is legal Lua and encodes in six bytes; the
  scanner rejected anything above `10FFFF`, and surrogates.
- **Length of a sparse table.** For a table whose keys are the powers of two, `#t` was a border near 2^62, and a
  loop up to it never finished. The probe now doubles with a random low bit, as the reference's does.

A third came with `string.pack`: `table.create(0, n)` for an `n` above 2^30 now fails with `table overflow`, the
reference's message.

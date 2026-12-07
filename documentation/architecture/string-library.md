# String library

Listing `library.String` in an environment installs the table `string` and makes it the `__index` of a metatable
that every string shares, so `s:upper()` and `("x"):rep(3)` work. It provides `byte`, `char`, `find`, `format`,
`dump`, `gmatch`, `gsub`, `len`, `lower`, `match`, `pack`, `packsize`, `rep`, `reverse`, `sub`, `unpack`, and
`upper`. Results and error messages were compared with C Lua 5.5.1 case by case; see
[conformance](core-language.md#conformance). What is missing is listed in [TODO.md](../../TODO.md).

## Strings and their metatable

A string is a sequence of bytes; no function here knows about encodings. Character classes and case conversion
follow the C locale, as an unconfigured C Lua does: only ASCII letters have a case.

Only strings and tables have metatables. A string's is one table per state, rooted by the collector. A method
call on a string is answered in the read path when `__index` is a table that has the method, which is the usual
case; see [host calls](host-calls.md). Anything else falls back as a missing key does.

Arithmetic on strings belongs to this metatable, as in C Lua. It holds `__add`, `__sub`, `__mul`, `__div`,
`__idiv`, `__mod`, `__pow`, and `__unm`: functions that convert strings spelling numbers, and otherwise turn to
the second operand's metamethod. `"10" + 1` is 11 because of them. A program that replaces one gets its own
function called, one that removes one gets `attempt to perform arithmetic on a string value`, and a state
without the library has no arithmetic on strings at all. The interpreter does not call the library's own
function: it recognises it in the metatable and does the same work in place.

## Arguments and their errors

Library functions check arguments with the equivalents of C Lua's `luaL_check` functions and raise the same
messages. The function is named as the caller wrote it, which the debug information recorded for
[variable names](core-language.md#error-messages-and-positions) makes possible:

- `string.rep()` reports `bad argument #1 to 'rep'`, and `local f = string.rep; f()` reports `to 'f'`.
- A method call does not count the receiver: `("x"):rep({})` reports argument #1, and a bad receiver reports
  `calling 'rep' on bad self`.
- A caller that is not Lua code wrote no name. Then the name is where a library installed the function:
  `pcall(string.rep)` reports `to 'string.rep'`.

This applies to the base library too.

## Formatting

`string.format` parses each conversion as C Lua does, with at most two digits of width and of precision and the
flags each conversion allows, and rejects the rest with C Lua's messages. Integers and the `e`, `f`, and `g`
conversions are formatted by Go's `fmt`, which agrees with C's `printf` once the precision is explicit. The
cases where they differ are handled here: infinities and not-a-number are spelled `inf` and `nan`; `%a` writes
as few exponent digits as it can; `%x` and `%o` treat the integer as unsigned and print no prefix for zero;
`%s` truncates by bytes; `%q` writes a literal the Lua lexer reads back, with floats in hexadecimal.

## Patterns

The matcher is a port of C Lua's, kept close to it so that it accepts and rejects the same patterns with the
same messages: character classes, sets, the four repetition suffixes, anchors, captures and position captures,
back references, `%b`, and `%f`. Like the original it recurses for alternatives, to a depth of 200, and holds at
most 32 captures. `gmatch` returns a new function for each call, whose state is the subject, the pattern, and
two positions held in a Go closure; nothing in it needs tracing.

Three things are done another way than the original does them, and give the same results:

- **A class is two table lookups.** `%a`, `%d`, `%s` and the rest are bits in a table of 256 entries, one bit
  for each class a character is in, where the original asks the C library. The classes are those of the C
  locale, which is the only locale a script has here.
- **The depth is an argument.** Each nested match is handed how many more may nest in it. The original counts
  in the matcher and counts back on the way out, which in Go wants a `defer` in the function that recurses.
- **A search goes to where the pattern can begin.** A pattern that begins with a plain character, one that is
  no class, set or capture and that no `*`, `?` or `-` makes optional, matches only where that character
  stands. `find`, `match`, `gmatch` and `gsub` go from one such place to the next and do not try the places
  between. They charge the steps that trying them would have taken, so a search costs a script's budget what
  it did.

## Packing

`pack`, `unpack`, and `packsize` follow the reference implementation option by option, including alignment with
`!` and `X`, integers of up to 16 bytes, and its error messages. One thing is fixed where C leaves it to the
machine: the "native" sizes are those of a 64-bit C compiler (`int` 4, `long` 8, `size_t` 8) and the native byte
order is little endian, everywhere. A string packed on one machine reads the same on another.

Each option is charged to the instruction budget, and so are the bytes of every string read or written. The
buffer a result is built in is reserved against the state's memory limit as it grows, so a format such as
`c999999999` cannot make Go allocate what the state may not hold.

## Dumped functions

`string.dump` writes a Lua function as a binary chunk, and `load` reads one back. The function is written as a
program of its own: its instructions, and those of every function it can create, renumbered from it. Its
upvalues are not written. Loaded, the function has new ones: the first is the environment given to `load`,
whatever the variable was, and the rest are nil, as in C Lua. Stripped, a chunk leaves out names, positions and
the source, and an error in such a function is reported at `?:?:`.

**A chunk is good only in the process that wrote it.** C Lua warns that a crafted binary chunk can crash it,
and tells a host that loads untrusted code to refuse them. Here every chunk ends in a seal made with a key the
process draws at random, and `load` refuses a chunk whose seal does not match before it reads anything else. So
a script can dump its functions and load them again, in any state of the process, and cannot hand the
interpreter instructions the compiler did not write. What is read is then checked as compiled code is.

The chunk begins with C Lua's own header for a 64-bit machine, which programs that inspect chunks look at, and
what follows is this runtime's own form. Neither runtime reads the other's chunks. `State.Dump` and
`lua.Undump` are the same two operations for a host. A string is written once however many functions of the
chunk name it, as in C Lua 5.5, and referred to by its place after that.

## Limits

A script chooses the subject and the pattern, so the library bounds what one call can cost:

- **Time.** Matching counts its steps, and 16 steps cost one unit of the instruction budget. A pattern that
  backtracks exponentially therefore stops at the instruction limit, like a loop would. The matcher charges
  every 65,536 steps, so it also stops when the [context](contexts.md) of its call is done. Building or scanning
  a string costs one unit per 64 bytes, so a call cannot do work bounded only by the memory limit.
- **Memory.** Every result is reserved against the memory limit before it is built. A single string may not
  exceed 1 GiB whatever the limit: `string.rep("x", 1 << 40)` fails with `not enough memory`, an ordinary error
  that `pcall` catches, where C Lua would ask the allocator.
- **Results.** A host function may return as many values as any call carries, 1,000,000, which
  `string.byte(s, 1, -1)` needs. The earlier limit was 256.

Concatenation with `..` is not charged by length; it predates this accounting.

## Verification

- 245 string and pattern chunks agree with C Lua 5.5.1, including every error message. One of them tests
  every class against every character. One gives 3,000 patterns and subjects, put together at random, to
  `find`, `match`, `gsub` and `gmatch`, and compares the sum of what they return and raise. The same
  comparison was run once over 320,000.
- A fuzz target feeds arbitrary subjects, patterns, and replacements to `find`, `match`, `gsub`, `gmatch`, and
  `format` under a small budget and requires that each either finishes or stops at the limit. It found one
  defect: a back reference to a position capture read a negative length. The input is kept as a seed.
- Go tests cover the budget for ten kinds of expensive call, the memory bounds, and the library under a
  collector step at every allocation.
- Of 21 rules deliberately broken, 19 make a test fail or hang. The other two change no result: reserving
  memory for `rep` before building it, which only avoids a wasted allocation, and returning early when `rep`
  would produce nothing, which only saves time.

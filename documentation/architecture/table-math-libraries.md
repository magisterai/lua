# Table and math libraries

Listing `library.Table` in an environment installs `table` with `concat`, `create`, `insert`, `move`, `pack`,
`remove`, `sort`, and `unpack`. `library.Math` installs `math` with every function and
constant of Lua 5.5.
Results and error messages were compared with C Lua 5.5.1 case by case; see
[conformance](core-language.md#conformance). What differs is listed at the end.

## Table library

The table functions work on any value whose metatable supplies what they need, as in C Lua: `__index` to read,
`__newindex` to write, and `__len` to measure. Each function takes its argument as a *sequence*, which reads,
writes, and measures through metamethods. A table without a metatable, the usual case, is accessed directly.

**Sort** is the reference implementation's quicksort, ported step for step. A different algorithm would sort
correctly, but elements that compare equal would end up in a different order, and an inconsistent comparison
function would be detected at a different point or not at all. It reads and writes the table as it goes, as the
reference does, so a comparison function sees the same intermediate states. Pivots are the middle element until
a partition comes out badly unbalanced; from then on they are chosen at random, in a way a script cannot predict
or seed.

While a comparison function or a `__newindex` handler runs, the sort holds values that are in no table: the
pivot, and one half of a swap. They are kept in three slots of the function's own frame, above its arguments,
where the collector marks them with the frame.

**Unpack** returns up to 1,000,000 values, the limit on any call. That is C Lua's limit on the size of its
stack, raised here from 65,536 so that a program which unpacks a large table behaves the same in both. The stack
such a call needs, 16 bytes a value, is charged to the memory limit like any other stack growth.

**Create** allocates both parts asked for: the array part, and a hash part with room for the given number of
entries, so that filling the table rebuilds nothing. Both are charged when the table is created.

## Math library

The integer and float rules follow the reference: `floor` and `ceil` return an integer when the result fits,
`abs` wraps at the minimum integer, `fmod` on two integers is exact, and `max` and `min` return the argument
itself, so its subtype is kept, comparing with `<` and therefore honoring `__lt`.

**Random numbers** use xoshiro256\*\*, the reference's generator, with its seeding, its conversion to a float in
[0, 1), and its unbiased projection onto an integer range. A program that calls `math.randomseed(n)` gets the
same sequence here and in C Lua. Each opened math library has a generator of its own, seeded differently every time.

**Transcendental functions** (`sin`, `cos`, `tan`, `asin`, `acos`, `atan`, `exp`, `log`) are Go's. They may
differ from a C library's in the last bit of a result. The conformance chunks for them compare twelve digits.
`log` with base 2 and base 10 uses the dedicated functions, as the reference does, so exact powers give exact
results.

## Limits

- **Time.** Every element a table function reads is charged to the instruction budget, eight to the unit. A
  comparison function or metamethod is ordinary Lua and is budgeted as such. A loop over a range no real table
  could hold, such as `table.concat(proxy, "", 1, 1 << 40)`, stops at the instruction limit.
- **Memory.** `concat` reserves its result against the memory limit and is capped at 1 GiB like any string.
  `create` is refused above 16,777,216 slots in either part with `not enough memory`, an ordinary error. Values a
  metamethod returns are rooted only until the library has used them, so a long sequence read through `__index`
  does not hold all its elements at once.

## Verification

- 235 chunks agree with C Lua 5.5.1, 130 for tables and 105 for math, including every error message, the order
  of equal elements after a sort, the number of comparisons a sort makes, and seeded random sequences.
- Go tests cover the instruction budget for six kinds of long loop, the memory bounds, the libraries with a
  collector step at every allocation and with a full collection inside every metamethod, a call carrying
  999,000 values, the room and the accounting of a table created with a hash size, and that two states do not
  share a random sequence.
- Of 28 rules deliberately broken, 26 make a test fail. Two turned out to protect nothing and were removed: a
  root for the table being unpacked, which is an argument of every metamethod called, and marking the sort's
  scratch slots as in use, which the frame already covers.
- `fuzz_test.go` has three targets, each run for five minutes, seven to twelve million inputs, without a
  failure:
  the math functions computed a second time in Go, which must agree in value, type and the sign of a zero;
  a list worked on by the table functions and, step for step, a Go slice; and the functions of the table,
  math and utf8 libraries given arguments of every type, which must end in a result, an error or a limit.
  The first corrected the model and not the library: `math.modf` gives an integer where the integral part
  has one, as in C Lua 5.5.

## Differences from C Lua

- The last bit of a transcendental function's result may differ.
- `table.move` over a range C Lua would loop through for hours stops at the instruction limit.

## UTF-8 library

`library.UTF8` installs `utf8` with `char`, `charpattern`, `codepoint`, `codes`, `len`, and
`offset`, after the reference implementation. Like it, the library accepts the original UTF-8 scheme of up to
six bytes, for values below 2^31, and refuses values above `10FFFF` and surrogates unless a function is asked
to be lax. The two iterator functions `utf8.codes` returns belong to the state, so a program that clears the
`utf8` table cannot make them stale. Every function is charged by the bytes it reads. 62 chunks agree with C
Lua 5.5.1.

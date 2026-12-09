# Table storage kept for reuse

A table's two parts are Go slices. Until this change every one of them came from Go's allocator and went back
to Go's collector. A program that makes many small tables and drops them, which is what a program with
records, points or objects does, paid for that twice over: the constructor of a two-field table took 102 ns
against C Lua's 45, where an empty table took 16 against 17. Measurements are in the
[performance record](../../performance/table-storage.md).

## Where the time went

The time of a constructor followed the bytes it allocated, at about a third of a nanosecond a byte, and not
the number of fields it stored. Two things make a byte from Go's allocator dear here.

- **It is cold.** C Lua frees a table with `free` and makes the next with `malloc`, which hands back the
  block just freed, still in the cache. Go's allocator hands out memory that its collector has reclaimed some
  time ago, and clears it.
- **It has to be collected twice.** The runtime's collector finds the table dead and drops the slices. Go's
  collector then has to find the slices dead. A state with a small heap makes Go start a cycle for every 4 MB
  it allocates.

## The reserve

The state keeps the storage of the tables a sweep frees, and gives it to the tables made next. A table made
this way is given memory the program used a moment ago, and Go's allocator and collector see nothing.

- **What is kept.** The hash part and the array part of a table the sweep frees, when their size is a power
  of two of at most 32 elements. Larger tables are made too seldom to be worth holding storage for.
- **Who takes it.** A constructor, for both parts. A table that grows: the first hash part of a table filled
  key by key, and each doubling of a small array part that is appended to. `NewTable` and
  `NewTableWithCapacity`. Storage is cleared when it is taken, so it is in the cache when the table is filled.
- **Sizes.** An array part of up to 32 elements is made with room for the next power of two, so that a list
  of three items and a list of four are made of the same storage. The room is charged to the table.
- **How much.** No more bytes than a quarter of what the state held when its last cycle ended, never less
  than 256 KiB, and never more than a quarter of a memory limit. 256 KiB is what the tables of one cycle of a
  small state come to: with less the reserve runs out before the next sweep fills it, and more adds nothing.
- **For how long.** Storage that no table has taken for a whole cycle is let go of when the next sweep
  begins. That is storage of sizes the program has stopped making, which would otherwise fill the reserve and
  keep out the sizes it makes now. A full collection that the host or a script asks for lets go of all of it,
  so a state that is put aside holds nothing.

The reserve also keeps the stacks, frames and threads of coroutines, within the same bound; see
[coroutines](coroutines.md#storage-kept-for-the-next-coroutine).

What is kept is charged to no limit. It is no part of what the script holds, and it is bounded by what the
script held. A state has no reserve until its collector first frees a table with storage to keep, so a new
state is the size it was.

Only storage of a table that the sweep has found dead is kept. Nothing can refer to it: the table's slot in
the arena is released in the same step, and a value is a handle to that slot, not a pointer into the storage.
Storage a table outgrows is not kept, because the same argument has not been made for it.

## A new key in one walk

`t.name = value` with a key the table does not hold used to walk the hash part three times: once to find the
key absent, once more in the general store to find it absent again, and once to find it a slot. `seat` does
the three in one walk: it returns the slot that holds the key, or else the slot `insert` would give it. An
instruction with a constant key that is no number stores through it when the table has room for one key more
and no metatable to ask. Every field of a constructor is such a store, because the constructor's table is
made with the room. A field costs about 4 ns less.

## What was tried and left out

**A hash part of the size the constructor needs.** A table of one field got two slots and one of two fields
four, where both get eight. With the reserve in place that gained 3 to 8 ns a table, and it would halve the
memory of small records. It was left out for two reasons. A table given one field by its constructor and two
more afterwards was rebuilt for the second, and took 155 ns where it takes 64. And a state under a memory
limit whose finalizers allocate ran out of memory where it had not: smaller tables mean more of them wait for
their finalizers at once, and a finalizer that reaches the limit gets no collection. The second is a weakness
of its own and is listed in [the work that remains](../../TODO.md).

## Verification

- Fourteen comparison chunks make tables of many shapes, drop them and make more, store keys a table does not
  hold yet, remove keys and store them again, and count what each table holds. All agree with C Lua 5.5.1.
  One builds constructors of 1 to 40 fields with `load` and checks that no table holds a key of the table its
  storage came from.
- Go tests check that kept storage is given out cleared and of the size asked for, that the reserve stays
  within its bound, follows a memory limit and is empty after a full collection, that the charge returns to
  where it was once the tables are gone, and that `seat` agrees with `find` and `insert` over 20,000 random
  stores and removals.
- The write-barrier test has three more cases: a new field, a removed field stored again, and a new key that
  is an object, each stored while the collector is marking.
- A loop that makes 4,096 tables of two fields asks Go's allocator for storage 20 times, where it asked 4,096
  times.

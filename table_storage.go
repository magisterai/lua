package lua

import (
	"math/bits"
	"math/rand/v2"
)

// spareStorage is the storage of the tables a sweep freed, kept for the tables made next. a
// program that makes many small tables and drops them is given the memory it has just used,
// where storage from go's allocator is cold and has to be collected by go again. only storage of
// a small size that is a power of two is kept, and only so much of it.
// what is kept is charged to no limit, being no part of what the script holds. what no table has
// taken for a whole cycle is let go of, and a full collection that the host or a script asks for
// lets go of all of it.
//
// a state has none until its collector first frees a table with storage to keep, so a state that
// drops no tables is no larger for it. every method takes a nil receiver as a reserve with
// nothing kept.
type spareStorage struct {
	slots  spareList[tableEntry]
	arrays spareList[Value]
	// stacks and frames are the storage of threads that have ended, and threads those of
	// coroutines the collector has freed.
	stacks  spareRuns[[]Value]
	frames  spareRuns[[]callFrame]
	threads spareRuns[*executionThread]
	// share is a quarter of what the state held when the last sweep ended, in bytes.
	share int
}

// spareClasses is the number of sizes kept, and maximumSpareSize the largest of them in
// elements: larger tables are made too seldom for their storage to be worth holding.
const (
	spareClasses     = 6
	maximumSpareSize = 1 << (spareClasses - 1)
)

// spareFloor is how many bytes a state may keep whatever its size, which is what the tables of
// one collection cycle of a small state come to.
const spareFloor = 256 << 10

// spareList keeps storage by size: at class the storage of 1<<class elements, which is taken
// from the end it was put at.
type spareList[T any] struct {
	classes [spareClasses][][]T
	// idle is how many at the front of each class nothing has taken since the last sweep began.
	idle [spareClasses]int
	// held is the number of elements kept, over all classes.
	held int
}

// take gives storage of exactly size elements, cleared, or nil when none is kept.
func (list *spareList[T]) take(size int) []T {
	if size <= 0 || size > maximumSpareSize || size&(size-1) != 0 {
		return nil
	}
	number := bits.TrailingZeros(uint(size))
	class := &list.classes[number]
	last := len(*class) - 1
	if last < 0 {
		return nil
	}
	storage := (*class)[last]
	(*class)[last] = nil
	*class = (*class)[:last]
	list.idle[number] = min(list.idle[number], last)
	list.held -= size
	clear(storage)
	return storage
}

// put keeps storage, when it is of a size that is kept.
func (list *spareList[T]) put(storage []T) {
	size := len(storage)
	if size == 0 || size > maximumSpareSize || size&(size-1) != 0 {
		return
	}
	class := &list.classes[bits.TrailingZeros(uint(size))]
	*class = append(*class, storage)
	list.held += size
}

// age lets go of what nothing has taken since the last sweep began: storage of sizes the program
// makes no more, or more of a size than it makes in a cycle. it is called when a sweep begins.
func (list *spareList[T]) age() {
	for number := range list.classes {
		class, idle := list.classes[number], list.idle[number]
		if idle == 0 {
			list.idle[number] = len(class)
			continue
		}
		kept := copy(class, class[idle:])
		clear(class[kept:])
		list.classes[number], list.idle[number] = class[:kept], kept
		list.held -= idle << number
	}
}

func (spare *spareStorage) age() {
	if spare != nil {
		spare.slots.age()
		spare.arrays.age()
		spare.stacks.age()
		spare.frames.age()
		spare.threads.age()
	}
}

// drop lets go of everything kept.
func (spare *spareStorage) drop() {
	if spare != nil {
		*spare = spareStorage{share: spare.share}
	}
}

func (spare *spareStorage) bytes() int {
	if spare == nil {
		return 0
	}
	return spare.slots.held*tableEntryBytes + (spare.arrays.held+spare.stacks.held)*valueBytes +
		spare.frames.held*frameBytes + spare.threads.held*threadBytes
}

// takeSlots gives the cleared storage of a hash part of exactly size slots, or nil.
func (spare *spareStorage) takeSlots(size int) []tableEntry {
	if spare == nil {
		return nil
	}
	return spare.slots.take(size)
}

// takeArray gives the cleared storage of an array part of exactly size elements, or nil.
func (spare *spareStorage) takeArray(size int) []Value {
	if spare == nil {
		return nil
	}
	return spare.arrays.take(size)
}

// spareBound is how many bytes a state may keep: a quarter of what survived its last cycle, so
// that a large state that drops many tables in a cycle has them for the next, never less than
// spareFloor, and never more than a quarter of a memory limit.
func (state *State) spareBound() int {
	bound := spareFloor
	if state.spare != nil {
		bound = max(bound, state.spare.share)
	}
	if limit := state.memoryLimit / 4; state.memoryLimit != 0 && limit < uint64(bound) {
		bound = int(limit)
	}
	return bound
}

// keepStorage takes the storage of a table the collector is freeing, while there is room for it.
func (state *State) keepStorage(table *tableObject) {
	if state.spare.bytes()+table.footprint() > state.spareBound() {
		return
	}
	if state.spare == nil {
		state.spare = new(spareStorage)
	}
	state.spare.slots.put(table.entries.slots)
	state.spare.arrays.put(table.array[:cap(table.array)])
}

// roomyEntries is a hash part of size slots for a table made with room, of kept storage when
// there is some of that size.
func (state *State) roomyEntries(size int) tableEntries {
	if slots := state.spare.takeSlots(size); slots != nil {
		return tableEntries{slots: slots, seed: rand.Uint64()}
	}
	return makeTableEntries(size, 0)
}

// arrayRoom is the storage an array part of size elements is given: a small one is rounded up
// to a size that is kept, which the next list of about that length is then made of.
func arrayRoom(size int) int {
	if size <= 0 || size > maximumSpareSize {
		return size
	}
	return 1 << bits.Len(uint(size-1))
}

// roomyArray is an array part of size elements for a table made with room.
func (state *State) roomyArray(size int) []Value {
	room := arrayRoom(size)
	if array := state.spare.takeArray(room); array != nil {
		return array[:size]
	}
	return make([]Value, size, room)
}

// widenArray gives a small array part that is full kept storage of twice its size, charged to
// the state, and reports whether there was some: an append then has room and allocates nothing.
func (state *State) widenArray(table *tableObject) bool {
	length := len(table.array)
	array := state.spare.takeArray(max(2*length, 1))
	if array == nil {
		return false
	}
	copy(array, table.array)
	state.memoryUsed += uint64((len(array) - cap(table.array)) * valueBytes)
	table.array = array[:length]
	return true
}

// firstEntries gives a table that has no hash part a kept one for a first key that is no
// index, which set then finds room in. the charge is made where set's own growth is charged.
func (state *State) firstEntries(table *tableObject, key Value) {
	if key.Kind() == IntegerKind && key.payload-1 < maximumArraySlots {
		return
	}
	if slots := state.spare.takeSlots(firstHashSize); slots != nil {
		table.entries = tableEntries{slots: slots, seed: rand.Uint64()}
	}
}

package lua

import (
	"math"
	"math/bits"
	"slices"
)

type arenaSlot[Object any] struct {
	value Object
	// generation is that of the handle to the object held, or of the next one if none is. a
	// handle to an object that is gone has an older one. zero is a slot whose generations are
	// used up, which is never given out again.
	generation uint32
}

const arenaChunkSize = 32

// chunkFlags has a bit for each slot of a chunk. a slot that is marked is occupied.
type chunkFlags struct{ occupied, marked uint32 }

// Allocation never moves a slot. Collection can still invalidate an unrooted slot.
type arena[Object any] struct {
	chunks []*[arenaChunkSize]arenaSlot[Object]
	// flags are apart from the slots, so that a sweep passes over the slots it has nothing to
	// do to without reading them.
	flags []chunkFlags
	free  []uint32
	count uint32
	// spent is the highest generation a slot that was let go of with its chunk may have given
	// out. a slot that is new begins after it.
	spent uint32
	live  int
}

func (storage *arena[Object]) allocate(value Object, kind Kind, owner uint64) Value {
	var index uint32
	if len(storage.free) != 0 {
		index = storage.free[len(storage.free)-1]
		storage.free = storage.free[:len(storage.free)-1]
	} else {
		if storage.count == math.MaxUint32 {
			panic("Lua object arena exhausted")
		}
		index = storage.count
		if index%arenaChunkSize == 0 {
			storage.chunks = append(storage.chunks, new([arenaChunkSize]arenaSlot[Object]))
			storage.flags = append(storage.flags, chunkFlags{})
		}
		storage.count++
		storage.at(index).generation = storage.spent + 1
	}
	slot := storage.at(index)
	slot.value = value
	storage.flags[index/arenaChunkSize].occupied |= 1 << (index % arenaChunkSize)
	storage.live++
	return objectValue(kind, owner, index, slot.generation)
}

// find checks slot lifetime only. The caller must establish the arena kind and owner.
func (storage *arena[Object]) find(value Value) *arenaSlot[Object] {
	index := uint32(value.payload)
	if index >= storage.count {
		return nil
	}
	slot := storage.at(index)
	if slot.generation != uint32(value.payload>>32) {
		return nil
	}
	return slot
}

func (storage *arena[Object]) at(index uint32) *arenaSlot[Object] {
	return &storage.chunks[index/arenaChunkSize][index%arenaChunkSize]
}

// locate returns the flags of the chunk that holds the object a handle names and the object's
// bit in them. the bit is zero when the object is gone.
func (storage *arena[Object]) locate(value Value) (*chunkFlags, uint32) {
	if storage.find(value) == nil {
		return nil, 0
	}
	index := uint32(value.payload)
	return &storage.flags[index/arenaChunkSize], 1 << (index % arenaChunkSize)
}

// mark marks the object a handle names and reports whether it was unmarked until now. an object
// that is marked is passed over without its slot being read, and a handle to an object that is
// gone marks nothing.
func (storage *arena[Object]) mark(value Value) bool {
	index := uint32(value.payload)
	if index >= storage.count {
		return false
	}
	flags, bit := &storage.flags[index/arenaChunkSize], uint32(1)<<(index%arenaChunkSize)
	if flags.marked&bit != 0 || storage.at(index).generation != uint32(value.payload>>32) {
		return false
	}
	flags.marked |= bit
	return true
}

// markedAt reports whether the slot at an index is marked.
func (storage *arena[Object]) markedAt(index uint32) bool {
	return storage.flags[index/arenaChunkSize].marked&(1<<(index%arenaChunkSize)) != 0
}

// held yields every object the arena holds, with the index of its slot.
func (storage *arena[Object]) held(yield func(uint32, *Object) bool) {
	for chunk := range storage.flags {
		for occupied := storage.flags[chunk].occupied; occupied != 0; occupied &= occupied - 1 {
			position := uint32(bits.TrailingZeros32(occupied))
			if !yield(uint32(chunk)*arenaChunkSize+position, &storage.chunks[chunk][position].value) {
				return
			}
		}
	}
}

func (storage *arena[Object]) clearMarks() {
	for chunk := range storage.flags {
		storage.flags[chunk].marked = 0
	}
}

// sweepDown sweeps the count slots below limit and returns where they begin. it releases the
// slots that are occupied and not marked, and clears the mark of every survivor, so a finished
// sweep leaves the arena unmarked for the next cycle. a chunk with nothing to release costs it
// one word.
//
// it goes down, so that the slot it frees last, which is the next one given out, is the lowest.
// objects then gather at the low end of the arena, and trim can let go of the high end.
func (storage *arena[Object]) sweepDown(limit, count uint32, beforeRelease func(*Object)) (uint32, int) {
	released, first := 0, limit-min(limit, count)
	for end := limit; end > first; {
		chunk := (end - 1) / arenaChunkSize
		start := max(first, chunk*arenaChunkSize)
		// mask has the bits of the slots from start up to end.
		mask := uint32(math.MaxUint32) << (start % arenaChunkSize) &
			(math.MaxUint32 >> (arenaChunkSize - (end - chunk*arenaChunkSize)))
		flags := &storage.flags[chunk]
		dead := flags.occupied &^ flags.marked & mask
		flags.marked &^= mask
		flags.occupied &^= dead
		storage.live -= bits.OnesCount32(dead)
		released += bits.OnesCount32(dead)
		// a chunk never moves, whatever releasing an object does to the arena.
		for slots := storage.chunks[chunk]; dead != 0; {
			position := uint32(bits.Len32(dead) - 1)
			dead &^= 1 << position
			slot := &slots[position]
			if beforeRelease != nil {
				beforeRelease(&slot.value)
			}
			var zero Object
			slot.value = zero
			// a wrapped generation could alias an ancient borrowed handle. retire the slot instead.
			if slot.generation < math.MaxUint32 {
				slot.generation++
				storage.free = append(storage.free, chunk*arenaChunkSize+position)
			} else {
				slot.generation = 0
			}
		}
		end = start
	}
	return first, released
}

func (storage *arena[Object]) sweep(beforeRelease func(*Object)) int {
	_, released := storage.sweepDown(storage.count, storage.count, beforeRelease)
	return released
}

// trim lets go of chunks at the high end that hold nothing and returns how many slots are left.
// the collector calls it as its sweep of the arena begins. nothing but a sweep frees a slot, so a
// chunk that is empty then has held nothing since the sweep before went over it. a quarter more
// chunks than the cycle used are kept, and one at least: a program that uses a little more in
// one cycle than in the next would otherwise make the same chunks again and again.
func (storage *arena[Object]) trim() uint32 {
	used := len(storage.chunks)
	for used > 0 && storage.flags[used-1].occupied == 0 {
		used--
	}
	kept := len(storage.chunks)
	for kept > used+max(used/4, 1) && storage.spend(kept-1) {
		kept--
	}
	if kept == len(storage.chunks) {
		return storage.count
	}
	clear(storage.chunks[kept:])
	storage.chunks, storage.flags = storage.chunks[:kept], storage.flags[:kept]
	storage.count = uint32(kept) * arenaChunkSize
	storage.free = slices.DeleteFunc(storage.free, func(index uint32) bool { return index >= storage.count })
	return storage.count
}

// spend takes the generations the slots of a chunk have given out into spent, so that the
// chunk can be let go of: a slot made where one of them was then has a generation no handle to
// them had. it reports false for a chunk with a slot whose generations are used up, which has
// to stay.
func (storage *arena[Object]) spend(chunk int) bool {
	first := uint32(chunk) * arenaChunkSize
	slots := storage.chunks[chunk][:min(storage.count-first, arenaChunkSize)]
	for index := range slots {
		if slots[index].generation == 0 {
			return false
		}
	}
	for index := range slots {
		storage.spent = max(storage.spent, slots[index].generation-1)
	}
	return true
}

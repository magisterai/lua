package lua

import "math"

type arenaSlot[Object any] struct {
	value      Object
	generation uint32
	occupied   bool
	marked     bool
}

const arenaChunkSize = 32

// Allocation never moves a slot. Collection can still invalidate an unrooted slot.
type arena[Object any] struct {
	chunks []*[arenaChunkSize]arenaSlot[Object]
	count  uint32
	free   []uint32
	live   int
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
		}
		storage.count++
		storage.at(index).generation = 1
	}
	slot := storage.at(index)
	slot.value, slot.occupied, slot.marked = value, true, false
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
	if !slot.occupied || slot.generation != uint32(value.payload>>32) {
		return nil
	}
	return slot
}

func (storage *arena[Object]) at(index uint32) *arenaSlot[Object] {
	return &storage.chunks[index/arenaChunkSize][index%arenaChunkSize]
}

func (storage *arena[Object]) clearMarks() {
	for index := uint32(0); index < storage.count; index++ {
		storage.at(index).marked = false
	}
}

// sweepRange releases the unmarked slots among count slots from first and clears the mark of
// every survivor, so a finished sweep leaves the arena unmarked for the next cycle.
func (storage *arena[Object]) sweepRange(first, count uint32, beforeRelease func(*Object)) (uint32, int) {
	released, end := 0, min(storage.count, first+count)
	for index := first; index < end; index++ {
		slot := storage.at(index)
		if !slot.occupied {
			continue
		}
		if slot.marked {
			slot.marked = false
			continue
		}
		if beforeRelease != nil {
			beforeRelease(&slot.value)
		}
		var zero Object
		slot.value, slot.occupied = zero, false
		// a wrapped generation could alias an ancient borrowed handle. retire the slot instead.
		if slot.generation < math.MaxUint32 {
			slot.generation++
			storage.free = append(storage.free, index)
		}
		storage.live--
		released++
	}
	return end, released
}

func (storage *arena[Object]) sweep(beforeRelease func(*Object)) int {
	_, released := storage.sweepRange(0, storage.count, beforeRelease)
	return released
}

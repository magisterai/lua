package lua

import (
	"math/bits"
	"math/rand/v2"
)

type tableEntry struct{ key, value Value }

// A nil key is empty; a non-nil key with a nil value is a tombstone.
// Deletion preserves the key so next can resume after removing its current entry.
// Insertion may rebuild the hash part, as Lua permits during an invalidated traversal.
type tableEntries struct {
	slots []tableEntry
	seed  uint64
	// a hash part has at most 2^30 slots, so its counts fit in half a word each. that leaves
	// the table room for its hints without growing.
	live int32
	used int32
}

func (entries *tableEntries) position(key Value) int {
	hash := key.payload ^ bits.RotateLeft64(key.descriptor, 23) ^ entries.seed
	hash ^= hash >> 30
	hash *= 0xbf58476d1ce4e5b9
	hash ^= hash >> 27
	hash *= 0x94d049bb133111eb
	hash ^= hash >> 31
	return int(hash & uint64(len(entries.slots)-1))
}

func (entries *tableEntries) find(key Value) int {
	if len(entries.slots) == 0 {
		return -1
	}
	position := entries.position(key)
	for {
		entry := &entries.slots[position]
		if entry.key == key {
			return position
		}
		if entry.key.Kind() == NilKind {
			return -1
		}
		position = (position + 1) & (len(entries.slots) - 1)
	}
}

// seat finds where a key that is about to be stored belongs, in a hash part that has slots: the
// slot that holds the key, which known reports, or else the slot insert would give it. held
// reports that the key is there with a value. it is find and the search of insert in one walk.
func (entries *tableEntries) seat(key Value) (position int, held, known bool) {
	position, vacant := entries.position(key), -1
	for {
		entry := &entries.slots[position]
		if entry.key == key {
			return position, entry.value.Kind() != NilKind, true
		}
		if entry.key.Kind() == NilKind {
			if vacant >= 0 {
				position = vacant
			}
			return position, false, false
		}
		if vacant < 0 && entry.value.Kind() == NilKind {
			vacant = position
		}
		position = (position + 1) & (len(entries.slots) - 1)
	}
}

// full reports that one key more wants the hash part rebuilt: a quarter of it stays empty.
func (entries *tableEntries) full() bool {
	return (int(entries.used)+1)*4 >= len(entries.slots)*3
}

// occupy stores a key that has no value in the hash part at the slot seat chose for it.
func (entries *tableEntries) occupy(position int, key, value Value) {
	if entries.slots[position].key.Kind() == NilKind {
		entries.used++
	}
	entries.slots[position] = tableEntry{key, value}
	entries.live++
}

func (entries *tableEntries) get(key Value) Value {
	if position := entries.find(key); position >= 0 {
		return entries.slots[position].value
	}
	return Nil()
}

func (entries *tableEntries) remove(position int) {
	if entries.slots[position].value.Kind() != NilKind {
		entries.slots[position].value = Nil()
		entries.live--
	}
}

func (entries *tableEntries) replace(position int, value Value) {
	if entries.slots[position].value.Kind() != NilKind {
		entries.live--
	}
	entries.slots[position].value = value
	if value.Kind() != NilKind {
		entries.live++
	}
}

func makeTableEntries(size int, seed uint64) tableEntries {
	if size == 0 {
		return tableEntries{seed: seed}
	}
	if seed == 0 {
		seed = rand.Uint64()
	}
	return tableEntries{slots: make([]tableEntry, size), seed: seed}
}

func (entries *tableEntries) insert(key, value Value) {
	position := entries.position(key)
	for entries.slots[position].value.Kind() != NilKind {
		position = (position + 1) & (len(entries.slots) - 1)
	}
	if entries.slots[position].key.Kind() == NilKind {
		entries.used++
	}
	entries.slots[position] = tableEntry{key, value}
	entries.live++
}

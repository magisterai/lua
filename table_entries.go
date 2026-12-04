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

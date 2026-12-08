package lua

import "math"

// Interpreter operands are live, same-state values established by checked host boundaries
// and the verifier. Dynamic Lua types and key rules still need checking here.
func (state *State) rawGet(tableValue, key Value) (Value, error) {
	return state.read(tableValue, key, true)
}

func (state *State) rawSet(tableValue, key, value Value) error {
	return state.write(tableValue, key, value, true)
}

// read is the one table read. unless raw, a missing key in a table that has a metatable
// continues through __index tables here, which is how inherited methods are found. only a
// handler that must be called reports errMetamethod.
func (state *State) read(tableValue, key Value, raw bool) (Value, error) {
	if tableValue.Kind() != TableKind {
		return state.readOther(tableValue, key, raw)
	}
	table := &state.tables.at(tableValue.index()).value
	if !plainKey(key) {
		canonical, err := canonicalKey(key)
		if err != nil {
			if raw || table.metatable.Kind() == NilKind {
				return Nil(), nil
			}
			return Nil(), errMetamethod
		}
		key = canonical
	}
	// get's two steps are written out so a hashed key costs one call from here, not two.
	var value Value
	if slot := table.arraySlot(key); slot != nil {
		value = *slot
	} else if position := table.entries.find(key); position >= 0 {
		value = table.entries.slots[position].value
	}
	if value.Kind() != NilKind || raw || table.metatable.Kind() == NilKind {
		return value, nil
	}
	return state.inherited(table, key)
}

// readConstant and writeConstant serve an instruction whose key is a constant when its hint
// missed. they record where the key is, if it is in the hash part, and otherwise are read and write.
func (state *State) readConstant(tableValue, key Value, hint *uint32) (Value, error) {
	if tableValue.Kind() != TableKind {
		return state.readOther(tableValue, key, false)
	}
	if !plainKey(key) {
		return state.read(tableValue, key, false)
	}
	// this is read, with the position of a hashed key noted on the way.
	table := &state.tables.at(tableValue.index()).value
	var value Value
	if slot := table.arraySlot(key); slot != nil {
		value = *slot
	} else if position := table.entries.find(key); position >= 0 {
		*hint = uint32(position)
		value = table.entries.slots[position].value
	}
	if value.Kind() != NilKind || table.metatable.Kind() == NilKind {
		return value, nil
	}
	return state.inheritedConstant(table, key, hint)
}

// inheritedConstant is inherited for an instruction's constant key, which is how a method is
// found in a class. the receiver does not have the key, so its hint is free to remember where
// the class keeps it; with the metatable remembering where its __index is, a method call hashes
// only once, to learn the receiver has no such field.
func (state *State) inheritedConstant(table *tableObject, key Value, hint *uint32) (Value, error) {
	handler := state.indexHandler(&state.tables.at(table.metatable.index()).value)
	if handler.Kind() != TableKind {
		if handler.Kind() == NilKind {
			return Nil(), nil
		}
		return Nil(), errMetamethod
	}
	class := &state.tables.at(handler.index()).value
	slots := class.entries.slots
	if index := int(*hint); index < len(slots) && slots[index].key == key && slots[index].value.Kind() != NilKind {
		return slots[index].value, nil
	}
	if position := class.entries.find(key); position >= 0 && slots[position].value.Kind() != NilKind {
		*hint = uint32(position)
		return slots[position].value, nil
	}
	// not in the class's hash part: its array part, or further up the chain.
	return state.inherited(table, key)
}

// writeConstant stores under a key that is no number, and so never belongs in the array part,
// with one walk of the hash part: it replaces a value that is there, and gives a key that is
// not there a slot when the table has room for it and no metatable to ask. that is every field
// of a constructor, whose table is made with the room. anything else is write.
func (state *State) writeConstant(tableValue, key, value Value, hint *uint32) error {
	if tableValue.Kind() != TableKind || value.Kind() == NilKind || key.Kind() == IntegerKind || !plainKey(key) {
		return state.write(tableValue, key, value, false)
	}
	table := &state.tables.at(tableValue.index()).value
	entries := &table.entries
	if len(entries.slots) == 0 {
		return state.write(tableValue, key, value, false)
	}
	position, held, known := entries.seat(key)
	if !held {
		// a key that was removed keeps its slot. a new one counts against the room.
		if table.metatable.Kind() != NilKind || !known && entries.full() {
			return state.write(tableValue, key, value, false)
		}
		if state.thread.marking {
			state.barrier(key)
			state.barrier(value)
		}
		entries.occupy(position, key, value)
	} else {
		if state.thread.marking {
			state.barrier(value)
		}
		entries.slots[position].value = value
	}
	*hint = uint32(position)
	return nil
}

// readOther is read for a value that is not a table. it stays out of line so that the table
// path compiles as it did before strings had fields: inlined there, it made every table read
// about 5% slower.
//
//go:noinline
func (state *State) readOther(value, key Value, raw bool) (Value, error) {
	if value.Kind() == StringKind && !raw {
		return state.stringField(key)
	}
	return Nil(), ErrTableExpected
}

// stringField reads a key of a string, which is how every string method is found. the common
// case, a library function in the table that the string metatable's __index names, is answered
// here; anything else takes the general fallback.
func (state *State) stringField(key Value) (Value, error) {
	if state.sharedMetatables[StringKind].Kind() == NilKind {
		return Nil(), ErrTableExpected
	}
	handler := state.indexHandler(&state.tables.at(state.sharedMetatables[StringKind].index()).value)
	if handler.Kind() != TableKind || !plainKey(key) {
		return Nil(), errMetamethod
	}
	library := &state.tables.at(handler.index()).value
	if value := library.get(key); value.Kind() != NilKind || library.metatable.Kind() == NilKind {
		return value, nil
	}
	return Nil(), errMetamethod
}

// indexHandler is a metatable's __index, found where it was found last when it is still there.
func (state *State) indexHandler(metatable *tableObject) Value {
	slots := metatable.entries.slots
	if index := int(metatable.indexHint); index < len(slots) && slots[index].key == state.events[eventIndex] {
		return slots[index].value
	}
	position := metatable.entries.find(state.events[eventIndex])
	if position < 0 {
		return Nil()
	}
	if position <= math.MaxUint16 {
		metatable.indexHint = uint16(position)
	}
	return slots[position].value
}

// inherited follows a chain of __index tables for a canonical key missing from table.
func (state *State) inherited(table *tableObject, key Value) (Value, error) {
	for range maximumHandlerChain {
		handler := state.indexHandler(&state.tables.at(table.metatable.index()).value)
		if handler.Kind() == NilKind {
			return Nil(), nil
		}
		if handler.Kind() != TableKind {
			return Nil(), errMetamethod
		}
		table = &state.tables.at(handler.index()).value
		if value := table.get(key); value.Kind() != NilKind || table.metatable.Kind() == NilKind {
			return value, nil
		}
	}
	return Nil(), errIndexChain
}

// write is the one raw table write. unless raw, a missing key in a table that has a metatable
// reports errMetamethod instead of storing, so the caller continues with __newindex.
func (state *State) write(tableValue, key, value Value, raw bool) error {
	if tableValue.Kind() != TableKind {
		return ErrTableExpected
	}
	table := &state.tables.at(tableValue.index()).value
	if !plainKey(key) {
		var err error
		if key, err = canonicalKey(key); err != nil {
			return err
		}
	}
	if !raw && table.metatable.Kind() != NilKind {
		slot := table.present(key)
		if slot == nil {
			return errMetamethod
		}
		if value.Kind() != NilKind {
			// replacing a present value changes no counts, so the second lookup in store is skipped.
			if state.thread.marking {
				state.barrier(value)
			}
			*slot = value
			return nil
		}
	}
	return state.store(table, key, value)
}

// setListAll stores an open result list, which begins at stack index first, under consecutive
// keys from key on. a key of zero stands for one the instruction cannot hold: the register below
// the values has it, with the list items of the constructor that wait there before the values.
func (thread *executionThread) setListAll(frame *callFrame, tableValue Value, first, key int) error {
	count, err := thread.openCount(frame, first)
	if err != nil {
		return err
	}
	if key == 0 {
		return thread.setList(tableValue, first, count)
	}
	return thread.storeList(tableValue, first, count, key)
}

// setList stores so many list items of a constructor, which begin at stack index first, under
// consecutive keys. the register below them holds the key of the first, and is moved on past
// the last one stored.
func (thread *executionThread) setList(tableValue Value, first, count int) error {
	key := int(thread.stack[first-1].payload)
	if err := thread.storeList(tableValue, first, count, key); err != nil {
		return err
	}
	// the key moves on only when every item is stored: an instruction that ran out of memory
	// part of the way is run again from its first item.
	thread.stack[first-1] = Integer(int64(key + count))
	return nil
}

func (thread *executionThread) storeList(tableValue Value, first, count, key int) error {
	// a table made with room has an array part the items go straight into.
	if tableValue.Kind() != TableKind {
		return ErrTableExpected
	}
	if table := &thread.tables.at(tableValue.index()).value; key > 0 && key-1+count <= len(table.array) {
		if thread.marking {
			for _, value := range thread.stack[first : first+count] {
				thread.barrier(value)
			}
		}
		copy(table.array[key-1:], thread.stack[first:first+count])
		clear(thread.stack[first : first+count])
		return nil
	}
	for index := 0; index < count; index++ {
		if err := thread.rawSet(tableValue, Integer(int64(key+index)), thread.stack[first+index]); err != nil {
			return err
		}
	}
	// the table has the items now. left in registers nothing reads again, they would keep alive
	// what only a weak table still refers to.
	clear(thread.stack[first : first+count])
	return nil
}

// Next returns the entry after key, or ok=false at the end. Nil starts a traversal.
// Removing existing keys is supported, including the current key. Inserting a new key
// may invalidate traversal order, matching Lua's next contract.
func (state *State) Next(tableValue, key Value) (nextKey, value Value, ok bool, err error) {
	table, err := state.table(tableValue)
	if err != nil {
		return Nil(), Nil(), false, err
	}
	if err = state.validate(key); err != nil {
		return Nil(), Nil(), false, err
	}
	arrayStart, hashStart := 0, 0
	if key.Kind() != NilKind {
		key, err = canonicalKey(key)
		if err != nil {
			return Nil(), Nil(), false, ErrInvalidIterationKey
		}
		if key.Kind() == IntegerKind && int64(key.payload) > 0 && key.payload <= uint64(len(table.array)) {
			arrayStart = int(key.payload)
		} else {
			position := table.entries.find(key)
			if position < 0 {
				return Nil(), Nil(), false, ErrInvalidIterationKey
			}
			arrayStart, hashStart = len(table.array), position+1
		}
	}
	for index := arrayStart; index < len(table.array); index++ {
		if value := table.array[index]; value.Kind() != NilKind {
			return Integer(int64(index + 1)), value, true, nil
		}
	}
	for index := hashStart; index < len(table.entries.slots); index++ {
		entry := table.entries.slots[index]
		if entry.value.Kind() != NilKind {
			return entry.key, entry.value, true, nil
		}
	}
	return Nil(), Nil(), false, nil
}

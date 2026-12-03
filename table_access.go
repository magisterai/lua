package lua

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
		return Nil(), ErrTableExpected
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

// inherited follows a chain of __index tables for a canonical key missing from table.
func (state *State) inherited(table *tableObject, key Value) (Value, error) {
	for range maximumHandlerChain {
		handler := state.tables.at(table.metatable.index()).value.get(state.events[eventIndex])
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
	return Nil(), ErrHandlerChain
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

// setList stores an open result list starting at stack index first into consecutive array keys.
func (thread *executionThread) setList(frame *callFrame, tableValue Value, first, key int) error {
	count, err := thread.openCount(frame, first)
	if err != nil {
		return err
	}
	for index := 0; index < count; index++ {
		if err := thread.rawSet(tableValue, Integer(int64(key+index)), thread.stack[first+index]); err != nil {
			return err
		}
	}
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

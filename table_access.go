package lua

// Interpreter operands are live, same-state values established by checked host boundaries
// and the verifier. Dynamic Lua types and key rules still need checking here.
func (state *State) rawGet(tableValue, key Value) (Value, error) {
	if tableValue.Kind() != TableKind {
		return Nil(), ErrTableExpected
	}
	if !plainKey(key) {
		var err error
		if key, err = canonicalKey(key); err != nil {
			return Nil(), nil
		}
	}
	return state.tables.at(tableValue.index()).value.get(key), nil
}

func (state *State) rawSet(tableValue, key, value Value) error {
	if tableValue.Kind() != TableKind {
		return ErrTableExpected
	}
	if !plainKey(key) {
		var err error
		if key, err = canonicalKey(key); err != nil {
			return err
		}
	}
	return state.store(&state.tables.at(tableValue.index()).value, key, value)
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

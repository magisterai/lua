package lua

import (
	"errors"
	"math"
	"math/bits"
	"slices"
)

var (
	ErrTableExpected       = errors.New("table value required")
	ErrInvalidIterationKey = errors.New("invalid key to 'next'")
	ErrInvalidKey          = errors.New("table key is nil or NaN")
	errNilIndex            = &runtimeError{message: "table index is nil", cause: ErrInvalidKey}
	errNaNIndex            = &runtimeError{message: "table index is NaN", cause: ErrInvalidKey}
)

type tableObject struct {
	array            []Value
	entries          tableEntries
	metatable        Value
	weakKeys         bool
	weakValues       bool
	weakTracked      bool
	finalizerTracked bool
	// scripted marks a finalizer that calls lua, which an automatic cycle has to defer.
	scripted bool
	// indexHint is the hash slot that held __index when this table was last asked for it as a
	// metatable. it is checked before it is believed, so it is never wrong, only unhelpful.
	indexHint uint16
	// lengthHint is the border last found inside the array part. like indexHint it is checked
	// before it is believed: a program that appends finds its border one past the last one.
	lengthHint     uint32
	finalizer      Finalizer
	finalizerOrder uint64
}

func (state *State) NewTable(arrayCapacity int) (Value, error) {
	if state.closed {
		return Nil(), ErrClosedState
	}
	if arrayCapacity < 0 || arrayCapacity > maximumArraySlots {
		return Nil(), errors.New("array capacity outside the limit")
	}
	if err := state.reserveForHost(tableOverheadBytes + arrayRoom(arrayCapacity)*valueBytes); err != nil {
		return Nil(), err
	}
	return state.hold(state.newTable(arrayCapacity)), nil
}

// NewTableWithCapacity is NewTable for a table that will also hold about entryCapacity keys
// outside its array part: they are stored without the table being rebuilt on the way.
func (state *State) NewTableWithCapacity(arrayCapacity, entryCapacity int) (Value, error) {
	if entryCapacity < 0 || entryCapacity > 1<<30 {
		return Nil(), errTableOverflow
	}
	if arrayCapacity > maximumArraySlots || entryCapacity > maximumArraySlots {
		return Nil(), ErrTooLarge
	}
	table, err := state.NewTable(arrayCapacity)
	if err != nil || entryCapacity == 0 {
		return table, err
	}
	size := hashCapacity(entryCapacity)
	if err := state.reserveForHost(size * tableEntryBytes); err != nil {
		return Nil(), err
	}
	state.tables.at(table.index()).value.entries = state.roomyEntries(size)
	state.charge(size * tableEntryBytes)
	return table, nil
}

func (state *State) newTable(arrayCapacity int) Value {
	return state.newTableWithRoom(arrayCapacity, 0)
}

// newTableWithRoom makes a table with an array part of arrayCapacity and room for so many keys
// outside it, which a constructor's fields with keys then fill without the table being rebuilt.
func (state *State) newTableWithRoom(arrayCapacity, entryCapacity int) Value {
	table := tableObject{}
	if arrayCapacity != 0 {
		table.array = state.roomyArray(arrayCapacity)
		// a search for a border begins in the middle of a table made with room, as the
		// reference's does: with holes in it, that decides which border is found.
		table.lengthHint = uint32(min(uint64(arrayCapacity/2), math.MaxUint32))
	}
	if entryCapacity != 0 {
		table.entries = state.roomyEntries(hashCapacity(entryCapacity))
	}
	state.charge(tableOverheadBytes + table.footprint())
	value := state.tables.allocate(table, TableKind, state.owner)
	state.born(value)
	return value
}

func (state *State) table(value Value) (*tableObject, error) {
	slot := resolveSlot(state, &state.tables, value, TableKind)
	if slot == nil {
		return nil, state.objectError(value, ErrTableExpected)
	}
	return &slot.value, nil
}

// Only nil and float keys need normalization. plainKey inlines, so the interpreter skips the
// call for every other key; canonicalKey remains the only normalization rule.
func plainKey(key Value) bool { return key.Kind() != NilKind && key.Kind() != FloatKind }

func canonicalKey(key Value) (Value, error) {
	if plainKey(key) {
		return key, nil
	}
	if key.Kind() == NilKind {
		return Nil(), errNilIndex
	}
	number := math.Float64frombits(key.payload)
	if math.IsNaN(number) {
		return Nil(), errNaNIndex
	}
	if integer, exact := exactInteger(number); exact {
		return Integer(integer), nil
	}
	return key, nil
}

func (state *State) Get(tableValue, key Value) (Value, error) {
	slot := resolveSlot(state, &state.tables, tableValue, TableKind)
	if slot == nil {
		return Nil(), state.objectError(tableValue, ErrTableExpected)
	}
	table := &slot.value
	if err := state.validate(key); err != nil {
		return Nil(), err
	}
	if !plainKey(key) {
		canonical, err := canonicalKey(key)
		if err != nil {
			// reading with nil or NaN is a miss; assigning such keys is an error.
			return Nil(), nil
		}
		key = canonical
	}
	// get's two steps are written out, so that an element of the array part costs no second call.
	if slot := table.arraySlot(key); slot != nil {
		return *slot, nil
	}
	return table.entries.get(key), nil
}

// arraySlot is the only rule deciding whether a canonical key addresses the array part.
// It inlines, so the interpreter applies it directly and get/set begin with the same call.
func (table *tableObject) arraySlot(key Value) *Value {
	if key.Kind() == IntegerKind && key.payload-1 < uint64(len(table.array)) {
		return &table.array[key.payload-1]
	}
	return nil
}

// present returns the storage of a canonical key that currently holds a value.
func (table *tableObject) present(key Value) *Value {
	if slot := table.arraySlot(key); slot != nil {
		if slot.Kind() == NilKind {
			return nil
		}
		return slot
	}
	if position := table.entries.find(key); position >= 0 && table.entries.slots[position].value.Kind() != NilKind {
		return &table.entries.slots[position].value
	}
	return nil
}

func (table *tableObject) get(key Value) Value {
	if slot := table.arraySlot(key); slot != nil {
		return *slot
	}
	return table.entries.get(key)
}

func (state *State) Set(tableValue, key, value Value) error {
	slot := resolveSlot(state, &state.tables, tableValue, TableKind)
	if slot == nil {
		return state.objectError(tableValue, ErrTableExpected)
	}
	table := &slot.value
	if err := state.validate(key); err != nil {
		return err
	}
	if err := state.validate(value); err != nil {
		return err
	}
	if !plainKey(key) {
		canonical, err := canonicalKey(key)
		if err != nil {
			return err
		}
		key = canonical
	}
	// store's first case is written out, so that an element of the array part costs no second call.
	if slot := table.arraySlot(key); slot != nil {
		if state.thread.marking {
			state.barrier(value)
		}
		*slot = value
		return nil
	}
	return state.store(table, key, value)
}

func (table *tableObject) set(key, value Value) {
	if slot := table.arraySlot(key); slot != nil {
		*slot = value
		return
	}
	if key.Kind() == IntegerKind && key.payload == uint64(len(table.array))+1 &&
		len(table.array) < maximumArraySlots && table.entries.live == 0 && value.Kind() != NilKind {
		// A consecutive append with no hashed entries needs neither a scan nor migration. a
		// small array is left to go's own growth, which doubles it. a large one would grow by a
		// quarter and be copied several times over while it is filled, so it goes to the next
		// power of two, as the reference's does.
		if length := len(table.array); length == cap(table.array) && length >= 256 {
			table.array = slices.Grow(table.array, min(1<<bits.Len(uint(length)), maximumArraySlots)-length)
		}
		table.array = append(table.array, value)
		return
	}
	if position := table.entries.find(key); position >= 0 {
		table.entries.replace(position, value)
		return
	}
	if value.Kind() == NilKind {
		return
	}
	if table.entries.full() {
		table.repartition(key)
		if slot := table.arraySlot(key); slot != nil {
			*slot = value
			return
		}
	}
	table.entries.insert(key, value)
}

// TableLength returns a valid Lua border. Sparse-table traversal order is unspecified.
func (state *State) TableLength(tableValue Value) (int64, error) {
	table, err := state.table(tableValue)
	if err != nil {
		return 0, err
	}
	return table.length(), nil
}

// SetWeakness sets weakness directly. assigning a metatable applies its __mode through here.
func (state *State) SetWeakness(tableValue Value, weakKeys, weakValues bool) error {
	table, err := state.table(tableValue)
	if err != nil {
		return err
	}
	if state.thread.marking && (table.weakKeys && !weakKeys || table.weakValues && !weakValues) {
		// references that were weak when the table was traversed are strong now.
		for _, element := range table.array {
			state.barrier(element)
		}
		for _, entry := range table.entries.slots {
			state.barrier(entry.key)
			state.barrier(entry.value)
		}
	}
	table.weakKeys, table.weakValues = weakKeys, weakValues
	if (weakKeys || weakValues) && !table.weakTracked {
		state.collection.weakTables = append(state.collection.weakTables, tableValue)
		table.weakTracked = true
	}
	return nil
}

// store is the accounted table write. growth is charged after it happens, so one write can
// exceed the limit by the storage that write allocated.
func (state *State) store(table *tableObject, key, value Value) error {
	if state.thread.marking {
		state.barrier(key)
		state.barrier(value)
	}
	if slot := table.arraySlot(key); slot != nil {
		*slot = value
		return nil
	}
	if length := len(table.array); key.Kind() == IntegerKind && key.payload == uint64(length)+1 &&
		table.entries.live == 0 && value.Kind() != NilKind {
		if length < cap(table.array) {
			// an append into storage already charged for: set's own rule, without the accounting.
			table.array = table.array[:length+1]
			table.array[length] = value
			return nil
		}
		if state.widenArray(table) {
			table.array = table.array[:length+1]
			table.array[length] = value
			return state.memoryError()
		}
	}
	before := table.footprint()
	if len(table.entries.slots) == 0 && value.Kind() != NilKind {
		state.firstEntries(table, key)
	}
	table.set(key, value)
	if after := table.footprint(); after != before {
		state.memoryUsed += uint64(after - before)
		return state.memoryError()
	}
	return nil
}

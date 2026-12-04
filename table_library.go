package lua

import (
	"errors"
	"math"
)

// OpenTable installs the table library in environment as the table "table".
func (state *State) OpenTable(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	library, err := state.NewTable(0)
	if err != nil {
		return err
	}
	if err := state.store(table, state.intern("table"), library); err != nil {
		return err
	}
	return state.install(&state.tables.at(library.index()).value, "table.", []libraryFunction{
		{"concat", tableConcat}, {"create", tableCreate}, {"insert", tableInsert}, {"move", tableMove},
		{"pack", tablePack}, {"remove", tableRemove}, {"sort", tableSort}, {"unpack", tableUnpack},
	})
}

const (
	sequenceRead = 1 << iota
	sequenceWrite
	sequenceLength
)

// a sequence is a table argument as the table library uses one: read, written, and measured
// with metamethods. the library accepts any value whose metatable supplies the operations it
// needs. a table without a metatable, the usual case, is accessed directly.
type sequence struct {
	call  CallContext
	value Value
	plain bool
	// roots is where the callback's roots stood when the sequence was taken. values a
	// metamethod returns are rooted only until the library has stored them.
	roots      int
	operations int
}

func (call CallContext) sequence(index, needs int) (sequence, error) {
	value, thread := call.argument(index), call.thread
	result := sequence{call: call, value: value, roots: len(thread.hostRoots)}
	if value.Kind() == TableKind {
		result.plain = thread.tables.at(value.index()).value.metatable.Kind() == NilKind
		return result, nil
	}
	suitable := thread.metatable(value).Kind() != NilKind &&
		(needs&sequenceRead == 0 || thread.handler(value, eventIndex).Kind() != NilKind) &&
		(needs&sequenceWrite == 0 || thread.handler(value, eventNewIndex).Kind() != NilKind) &&
		(needs&sequenceLength == 0 || value.Kind() == StringKind || thread.handler(value, eventLength).Kind() != NilKind)
	if !suitable {
		return result, call.typeMismatch(index, "table")
	}
	return result, nil
}

// step charges the instruction budget for one element handled: eight elements to the unit.
func (items *sequence) step() error {
	if items.operations++; items.operations&63 != 0 {
		return nil
	}
	items.call.thread.dropRoots(items.roots)
	return items.call.thread.spend(8 * bytesPerUnit)
}

func (items *sequence) length() (int64, error) {
	thread := items.call.thread
	if items.plain {
		return thread.tables.at(items.value.index()).value.length(), nil
	}
	handler := thread.handler(items.value, eventLength)
	if handler.Kind() == NilKind {
		if items.value.Kind() == StringKind {
			return int64(len(thread.strings.at(items.value.index()).value.text)), nil
		}
		return thread.tables.at(items.value.index()).value.length(), nil
	}
	arguments, destination := [2]Value{items.value, items.value}, [1]Value{}
	results, err := items.call.Call(handler, arguments[:], destination[:0])
	if err != nil {
		return 0, err
	}
	if len(results) != 0 {
		if length, valid := items.call.thread.exactIntegerValue(results[0]); valid {
			return length, nil
		}
	}
	return 0, thread.raiseText("object length is not an integer")
}

// exactIntegerValue is an integer, or a float or numeric string with an integer value.
func (state *State) exactIntegerValue(value Value) (int64, bool) {
	number, valid := state.coerced(value)
	if !valid {
		return 0, false
	}
	if number.Kind() == IntegerKind {
		return int64(number.payload), true
	}
	return exactInteger(math.Float64frombits(number.payload))
}

func (items *sequence) get(index int64) (Value, error) {
	if err := items.step(); err != nil {
		return Nil(), err
	}
	if items.plain {
		return items.call.thread.rawGet(items.value, Integer(index))
	}
	return items.call.index(items.value, Integer(index))
}

func (items *sequence) set(index int64, value Value) error {
	if items.plain {
		return items.call.thread.rawSet(items.value, Integer(index), value)
	}
	return items.call.assign(items.value, Integer(index), value)
}

// assign writes through __newindex from a host function, as index reads through __index.
func (call CallContext) assign(container, key, value Value) error {
	thread := call.thread
	for range maximumHandlerChain {
		handler := thread.handler(container, eventNewIndex)
		if container.Kind() == TableKind {
			existing, err := thread.rawGet(container, key)
			if err != nil || existing.Kind() != NilKind || handler.Kind() == NilKind {
				return thread.rawSet(container, key, value)
			}
		} else if handler.Kind() == NilKind {
			return thread.typeError(ErrTableExpected, "index", container, "")
		}
		if handler.Kind() == FunctionKind {
			arguments, destination := [3]Value{container, key, value}, [1]Value{}
			_, err := call.Call(handler, arguments[:], destination[:0])
			return err
		}
		container = handler
	}
	return ErrHandlerChain
}

func tableConcat(call CallContext) (int, error) {
	items, err := call.sequence(0, sequenceRead|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	separator, err := call.optionalString(1, "")
	if err != nil {
		return 0, err
	}
	first, err := call.optionalInteger(2, 1)
	if err != nil {
		return 0, err
	}
	last, err := call.optionalInteger(3, length)
	if err != nil {
		return 0, err
	}
	var storage [256]byte
	result := storage[:0]
	for index := first; index <= last; index++ {
		value, err := items.get(index)
		if err != nil {
			return 0, err
		}
		text, valid := call.thread.stringOrNumber(value)
		if !valid {
			return 0, call.thread.raiseText("invalid value (" + typeName(value) + ") at index " +
				call.thread.integerText(index) + " in table for 'concat'")
		}
		result = append(result, text...)
		if index != last {
			result = append(result, separator...)
		}
		if len(result) > maximumStringBytes {
			return 0, errNotEnoughMemory
		}
		if index == math.MaxInt64 {
			break
		}
	}
	return call.returnBytes(result)
}

func (state *State) integerText(value int64) string {
	text, _ := numberText(Integer(value))
	return text
}

func tableCreate(call CallContext) (int, error) {
	array, err := call.requiredInteger(0)
	if err != nil {
		return 0, err
	}
	hashed, err := call.optionalInteger(1, 0)
	if err != nil {
		return 0, err
	}
	if array < 0 || array > math.MaxInt32 {
		return 0, call.argumentError(1, "out of range")
	}
	if hashed < 0 || hashed > math.MaxInt32 {
		return 0, call.argumentError(2, "out of range")
	}
	if hashed > 1<<30 {
		return 0, &runtimeError{message: "table overflow", cause: ErrStringTooLarge}
	}
	if array > maximumArraySlots || hashed > maximumArraySlots {
		return 0, errNotEnoughMemory
	}
	state := call.thread.State
	table, err := state.NewTable(int(array))
	if err != nil {
		return 0, err
	}
	if hashed != 0 {
		// room for that many entries without a rebuild, charged like any hash storage.
		size := hashCapacity(int(hashed))
		if err := state.reserveForHost(size * tableEntryBytes); err != nil {
			return 0, err
		}
		state.tables.at(table.index()).value.entries = makeTableEntries(size, 0)
		state.charge(size * tableEntryBytes)
	}
	return call.setResults(table)
}

func tableInsert(call CallContext) (int, error) {
	items, err := call.sequence(0, sequenceRead|sequenceWrite|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	end := int64(uint64(length) + 1)
	position := end
	switch call.argumentCount {
	case 2:
	case 3:
		if position, err = call.requiredInteger(1); err != nil {
			return 0, err
		}
		if uint64(position)-1 >= uint64(end) {
			return 0, call.argumentError(2, "position out of bounds")
		}
		for index := end; index > position; index-- {
			value, err := items.get(index - 1)
			if err != nil {
				return 0, err
			}
			if err := items.set(index, value); err != nil {
				return 0, err
			}
		}
	default:
		return 0, call.thread.raiseText("wrong number of arguments to 'insert'")
	}
	return 0, items.set(position, call.argument(call.argumentCount-1))
}

func tableRemove(call CallContext) (int, error) {
	items, err := call.sequence(0, sequenceRead|sequenceWrite|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	position, err := call.optionalInteger(1, length)
	if err != nil {
		return 0, err
	}
	if position != length && uint64(position)-1 > uint64(length) {
		return 0, call.argumentError(2, "position out of bounds")
	}
	removed, err := items.get(position)
	if err != nil {
		return 0, err
	}
	// the removed value has to outlive the writes below, which may call metamethods.
	call.thread.root(removed)
	items.roots = len(call.thread.hostRoots)
	for ; position < length; position++ {
		value, err := items.get(position + 1)
		if err != nil {
			return 0, err
		}
		if err := items.set(position, value); err != nil {
			return 0, err
		}
	}
	if err := items.set(position, Nil()); err != nil {
		return 0, err
	}
	return call.setResults(removed)
}

func tableMove(call CallContext) (int, error) {
	first, err := call.requiredInteger(1)
	if err != nil {
		return 0, err
	}
	last, err := call.requiredInteger(2)
	if err != nil {
		return 0, err
	}
	target, err := call.requiredInteger(3)
	if err != nil {
		return 0, err
	}
	destinationIndex := 0
	if call.argument(4).Kind() != NilKind {
		destinationIndex = 4
	}
	source, err := call.sequence(0, sequenceRead)
	if err != nil {
		return 0, err
	}
	destination, err := call.sequence(destinationIndex, sequenceWrite)
	if err != nil {
		return 0, err
	}
	if last >= first {
		if first <= 0 && last >= math.MaxInt64+first {
			return 0, call.argumentError(3, "too many elements to move")
		}
		count := last - first + 1
		if target > math.MaxInt64-count+1 {
			return 0, call.argumentError(4, "destination wrap around")
		}
		forward := target > last || target <= first || destinationIndex != 0 && source.value != destination.value
		for offset := int64(0); offset < count; offset++ {
			step := offset
			if !forward {
				step = count - 1 - offset
			}
			value, err := source.get(first + step)
			if err != nil {
				return 0, err
			}
			if err := destination.set(target+step, value); err != nil {
				return 0, err
			}
		}
	}
	return call.setResults(destination.value)
}

func tablePack(call CallContext) (int, error) {
	thread := call.thread
	count := call.argumentCount
	table, err := thread.State.NewTable(count)
	if err != nil {
		return 0, err
	}
	for index := range count {
		if err := thread.rawSet(table, Integer(int64(index+1)), call.argument(index)); err != nil {
			return 0, err
		}
	}
	if err := thread.rawSet(table, thread.intern("n"), Integer(int64(count))); err != nil {
		return 0, err
	}
	return call.setResults(table)
}

var errTooManyResults = errors.New("too many results to unpack")

func tableUnpack(call CallContext) (int, error) {
	items, err := call.sequence(0, sequenceRead|sequenceLength)
	if err != nil {
		return 0, err
	}
	first, err := call.optionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	last := int64(0)
	if call.argument(2).Kind() != NilKind {
		last, err = call.requiredInteger(2)
	} else {
		last, err = items.length()
	}
	if err != nil {
		return 0, err
	}
	if first > last {
		return 0, nil
	}
	count := uint64(last) - uint64(first)
	if count >= maximumCallValues {
		return 0, call.thread.raiseText(errTooManyResults.Error())
	}
	// the results overwrite the arguments, the table among them. it needs no root: a collection
	// can only run inside a metamethod, and the table is an argument of every one called here.
	for offset := uint64(0); offset <= count; offset++ {
		value, err := items.get(first + int64(offset))
		if err != nil {
			return 0, err
		}
		if err := call.SetResult(int(offset), value); err != nil {
			return 0, err
		}
	}
	return int(count) + 1, nil
}

package library

import (
	"errors"
	"math"
	"strconv"

	"magisterai/lua"
)

// OpenTable installs the table library in environment as the table "table".
func OpenTable(state *lua.State, environment lua.Value) error {
	_, err := state.OpenLibrary(environment, "table", map[string]lua.HostFunction{
		"concat": tableConcat, "create": tableCreate, "insert": tableInsert, "move": tableMove,
		"pack": tablePack, "remove": tableRemove, "sort": tableSort, "unpack": tableUnpack,
	})
	return err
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
	call  lua.CallContext
	state *lua.State
	value lua.Value
	plain bool
	// mark is where the values this function holds stood when the sequence was taken. what a
	// metamethod returns is held only until the library has stored it.
	mark       int
	operations int
}

func newSequence(call lua.CallContext, index, needs int) (sequence, error) {
	value, state := call.Argument(index), call.State()
	result := sequence{call: call, state: state, value: value, mark: call.Mark()}
	metatable, _ := state.Metatable(value)
	if value.Kind() == lua.TableKind {
		result.plain = metatable.Kind() == lua.NilKind
		return result, nil
	}
	provides := func(metamethod string) bool { return state.Metamethod(value, metamethod).Kind() != lua.NilKind }
	suitable := metatable.Kind() != lua.NilKind &&
		(needs&sequenceRead == 0 || provides("__index")) &&
		(needs&sequenceWrite == 0 || provides("__newindex")) &&
		(needs&sequenceLength == 0 || value.Kind() == lua.StringKind || provides("__len"))
	if !suitable {
		return result, call.ArgumentTypeError(index, "table")
	}
	return result, nil
}

// step charges the instruction budget for one element handled: eight elements to the unit.
func (items *sequence) step() error {
	if items.operations++; items.operations&63 != 0 {
		return nil
	}
	items.call.Release(items.mark)
	return items.call.Spend(8)
}

func (items *sequence) length() (int64, error) {
	if items.plain {
		return items.state.TableLength(items.value)
	}
	return items.call.Length(items.value)
}

func (items *sequence) get(index int64) (lua.Value, error) {
	if err := items.step(); err != nil {
		return lua.Nil(), err
	}
	if items.plain {
		return items.state.Get(items.value, lua.Integer(index))
	}
	return items.call.Index(items.value, lua.Integer(index))
}

func (items *sequence) set(index int64, value lua.Value) error {
	if items.plain {
		return items.state.Set(items.value, lua.Integer(index), value)
	}
	return items.call.Assign(items.value, lua.Integer(index), value)
}

func tableConcat(call lua.CallContext) (int, error) {
	items, err := newSequence(call, 0, sequenceRead|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	separator, err := call.OptionalString(1, "")
	if err != nil {
		return 0, err
	}
	first, err := call.OptionalInteger(2, 1)
	if err != nil {
		return 0, err
	}
	last, err := call.OptionalInteger(3, length)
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
		text, valid := call.State().ToText(value)
		if !valid {
			return 0, call.RaiseString("invalid value (" + value.TypeName() + ") at index " +
				strconv.FormatInt(index, 10) + " in table for 'concat'")
		}
		result = append(result, text...)
		if index != last {
			result = append(result, separator...)
		}
		if len(result) > lua.MaximumStringBytes {
			return 0, lua.ErrTooLarge
		}
		if index == math.MaxInt64 {
			break
		}
	}
	return call.ReturnBytes(result)
}

func tableCreate(call lua.CallContext) (int, error) {
	array, err := call.IntegerArgument(0)
	if err != nil {
		return 0, err
	}
	hashed, err := call.OptionalInteger(1, 0)
	if err != nil {
		return 0, err
	}
	if array < 0 || array > math.MaxInt32 {
		return 0, call.ArgumentError(0, "out of range")
	}
	if hashed < 0 || hashed > math.MaxInt32 {
		return 0, call.ArgumentError(1, "out of range")
	}
	table, err := call.State().NewTableWithCapacity(int(array), int(hashed))
	if err != nil {
		return 0, err
	}
	return call.Return(table)
}

func tableInsert(call lua.CallContext) (int, error) {
	items, err := newSequence(call, 0, sequenceRead|sequenceWrite|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	end := int64(uint64(length) + 1)
	position := end
	switch call.ArgumentCount() {
	case 2:
	case 3:
		if position, err = call.IntegerArgument(1); err != nil {
			return 0, err
		}
		if uint64(position)-1 >= uint64(end) {
			return 0, call.ArgumentError(1, "position out of bounds")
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
		return 0, call.RaiseString("wrong number of arguments to 'insert'")
	}
	return 0, items.set(position, call.Argument(call.ArgumentCount()-1))
}

func tableRemove(call lua.CallContext) (int, error) {
	items, err := newSequence(call, 0, sequenceRead|sequenceWrite|sequenceLength)
	if err != nil {
		return 0, err
	}
	length, err := items.length()
	if err != nil {
		return 0, err
	}
	position, err := call.OptionalInteger(1, length)
	if err != nil {
		return 0, err
	}
	if position != length && uint64(position)-1 > uint64(length) {
		return 0, call.ArgumentError(1, "position out of bounds")
	}
	removed, err := items.get(position)
	if err != nil {
		return 0, err
	}
	// the removed value has to outlive the writes below, which may call metamethods.
	if err := call.Hold(removed); err != nil {
		return 0, err
	}
	items.mark = call.Mark()
	for ; position < length; position++ {
		value, err := items.get(position + 1)
		if err != nil {
			return 0, err
		}
		if err := items.set(position, value); err != nil {
			return 0, err
		}
	}
	if err := items.set(position, lua.Nil()); err != nil {
		return 0, err
	}
	return call.Return(removed)
}

func tableMove(call lua.CallContext) (int, error) {
	first, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	last, err := call.IntegerArgument(2)
	if err != nil {
		return 0, err
	}
	target, err := call.IntegerArgument(3)
	if err != nil {
		return 0, err
	}
	destinationIndex := 0
	if call.Argument(4).Kind() != lua.NilKind {
		destinationIndex = 4
	}
	source, err := newSequence(call, 0, sequenceRead)
	if err != nil {
		return 0, err
	}
	destination, err := newSequence(call, destinationIndex, sequenceWrite)
	if err != nil {
		return 0, err
	}
	if last >= first {
		if first <= 0 && last >= math.MaxInt64+first {
			return 0, call.ArgumentError(2, "too many elements to move")
		}
		count := last - first + 1
		if target > math.MaxInt64-count+1 {
			return 0, call.ArgumentError(3, "destination wrap around")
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
	return call.Return(destination.value)
}

func tablePack(call lua.CallContext) (int, error) {
	state, count := call.State(), call.ArgumentCount()
	table, err := state.NewTable(count)
	if err != nil {
		return 0, err
	}
	for index := range count {
		if err := state.Set(table, lua.Integer(int64(index+1)), call.Argument(index)); err != nil {
			return 0, err
		}
	}
	key, err := state.String("n")
	if err != nil {
		return 0, err
	}
	if err := state.Set(table, key, lua.Integer(int64(count))); err != nil {
		return 0, err
	}
	return call.Return(table)
}

var errTooManyResults = errors.New("too many results to unpack")

func tableUnpack(call lua.CallContext) (int, error) {
	items, err := newSequence(call, 0, sequenceRead|sequenceLength)
	if err != nil {
		return 0, err
	}
	first, err := call.OptionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	last := int64(0)
	if call.Argument(2).Kind() != lua.NilKind {
		last, err = call.IntegerArgument(2)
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
	if count >= lua.MaximumCallValues {
		return 0, call.RaiseString(errTooManyResults.Error())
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

package lua

import "math"

var errVarargCount = &runtimeError{message: "vararg table has no proper 'n'"}

// varargIndex is t[key] for a named vararg table that was never created: the extra arguments by
// position, and their count under "n".
func (frame *callFrame) varargIndex(thread *executionThread, key Value) Value {
	var position int64
	switch key.Kind() {
	case IntegerKind:
		position = int64(key.payload)
	case FloatKind:
		exact, valid := exactInteger(math.Float64frombits(key.payload))
		if !valid {
			return Nil()
		}
		position = exact
	case StringKind:
		if thread.strings.at(key.index()).value.text == "n" {
			return Integer(int64(frame.variableCount))
		}
		return Nil()
	default:
		return Nil()
	}
	if position < 1 || position > int64(frame.variableCount) {
		return Nil()
	}
	return thread.stack[frame.base-int(frame.variableCount)+int(position)-1]
}

// packVarargs creates the vararg table of a function that uses it as a value.
//
//go:noinline
func (thread *executionThread) packVarargs(frame *callFrame, destination int) error {
	thread.pace()
	if thread.finalizersDue() {
		return errFinalize
	}
	count := int(frame.variableCount)
	table := thread.newTable(count)
	if err := thread.memoryError(); err != nil {
		return err
	}
	// in its register the table is reachable while it is filled.
	thread.stack[destination] = table
	first := frame.base - count
	for index := range count {
		if err := thread.rawSet(table, Integer(int64(index+1)), thread.stack[first+index]); err != nil {
			return err
		}
	}
	return thread.rawSet(table, thread.intern("n"), Integer(int64(count)))
}

// tableVarargs is the vararg expression of a function with a vararg table: the values at 1 to
// n of the table as it is now, which the function may have changed.
func (thread *executionThread) tableVarargs(frame *callFrame, destination, count int, tableValue Value) error {
	table, err := thread.table(tableValue)
	if err != nil {
		return err
	}
	stored := table.get(thread.intern("n"))
	if stored.Kind() != IntegerKind || stored.payload > MaximumCallValues {
		return errVarargCount
	}
	available := int(stored.payload)
	if count < 0 {
		count = available
		frame.top = int32(destination + count - frame.base)
	}
	if end := destination + count; end > thread.stackTop {
		thread.resizeStack(end)
	}
	for index := range min(count, available) {
		thread.stack[destination+index] = table.get(Integer(int64(index + 1)))
	}
	if available < count {
		clear(thread.stack[destination+available : destination+count])
	}
	return nil
}

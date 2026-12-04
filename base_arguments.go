package lua

import "math"

// the checks below are C Lua's luaL_check and luaL_opt functions: each returns the argument or
// the error C Lua raises for it.

func (call CallContext) argumentTypeName(index int) string {
	if index >= call.argumentCount {
		return "no value"
	}
	return call.thread.objectTypeName(call.argument(index))
}

func (call CallContext) typeMismatch(index int, expected string) error {
	return call.argumentError(index+1, expected+" expected, got "+call.argumentTypeName(index))
}

// stringArgument accepts a string or a number, which stands for its text.
func (call CallContext) stringArgument(index int) (string, error) {
	if text, valid := call.thread.stringOrNumber(call.argument(index)); valid {
		return text, nil
	}
	return "", call.typeMismatch(index, "string")
}

func (call CallContext) optionalString(index int, fallback string) (string, error) {
	if call.argument(index).Kind() == NilKind {
		return fallback, nil
	}
	return call.stringArgument(index)
}

// requiredInteger accepts an integer, a float with an integer value, or a string spelling one.
func (call CallContext) requiredInteger(index int) (int64, error) {
	number, valid := call.thread.coerced(call.argument(index))
	if !valid {
		return 0, call.typeMismatch(index, "number")
	}
	if number.Kind() == IntegerKind {
		return int64(number.payload), nil
	}
	integer, exact := exactInteger(math.Float64frombits(number.payload))
	if !exact {
		return 0, call.argumentError(index+1, "number has no integer representation")
	}
	return integer, nil
}

func (call CallContext) optionalInteger(index int, fallback int64) (int64, error) {
	if call.argument(index).Kind() == NilKind {
		return fallback, nil
	}
	return call.requiredInteger(index)
}

// numberArgument accepts a number or a string spelling one, and returns it as a number.
func (call CallContext) numberArgument(index int) (Value, error) {
	number, valid := call.thread.coerced(call.argument(index))
	if !valid {
		return Nil(), call.typeMismatch(index, "number")
	}
	return number, nil
}

// lessThan is the < operator for a library function: numbers and strings compare directly, and
// anything else goes to __lt.
func (call CallContext) lessThan(left, right Value) (bool, error) {
	thread := call.thread
	less, err := thread.lessThan(left, right)
	if err == nil {
		return less, nil
	}
	handler := thread.eitherHandler(left, right, eventLessThan)
	if handler.Kind() == NilKind {
		first, second := thread.objectTypeName(left), thread.objectTypeName(right)
		message := "attempt to compare " + first + " with " + second
		if first == second {
			message = "attempt to compare two " + first + " values"
		}
		return false, &runtimeError{message: message, cause: err}
	}
	arguments, destination := [2]Value{left, right}, [1]Value{}
	results, err := call.Call(handler, arguments[:], destination[:0])
	if err != nil {
		return false, err
	}
	return len(results) != 0 && results[0].Truth(), nil
}

// bytesPerUnit is how many bytes of string a library function may produce or scan for one unit
// of the instruction budget. without it one call could do work bounded only by the memory limit.
const bytesPerUnit = 64

func (thread *executionThread) spend(bytes int) error {
	cost := uint64(bytes / bytesPerUnit)
	// a budget set aside by stack growth reads as spent, so this one test covers that too.
	if cost >= thread.remaining {
		return thread.spendSlowly(cost)
	}
	thread.remaining -= cost
	return nil
}

// spendSlowly is the rest of spend, kept apart so that the usual case inlines into every
// library function.
func (thread *executionThread) spendSlowly(cost uint64) error {
	if thread.suspended != 0 {
		// stack growth past the memory limit set the budget aside. a library function is where
		// that is noticed when the growth was its own, for the results it is producing.
		suspended := thread.suspended
		thread.suspended = 0
		if thread.stackExhausted {
			thread.stackExhausted, thread.remaining = false, suspended
			return thread.overflow()
		}
		if thread.memoryError() != nil && !(thread.reclaim() && thread.memoryError() == nil) {
			return ErrMemoryLimit
		}
		thread.remaining = suspended
	}
	if cost >= thread.remaining {
		thread.remaining = 0
		return ErrInstructionLimit
	}
	thread.remaining -= cost
	return nil
}

// returnBytes is returnText for a result built in a buffer. a result that is already interned,
// which a loop often produces again and again, is found without allocating a go string.
func (call CallContext) returnBytes(text []byte) (int, error) {
	state := call.thread.State
	if existing, found := state.interned[string(text)]; found {
		if err := call.thread.spend(len(text)); err != nil {
			return 0, err
		}
		if state.unswept(existing) {
			state.setMark(existing)
		}
		return call.setResults(state.hold(existing))
	}
	return call.returnText(string(text))
}

func (call CallContext) returnText(text string) (int, error) {
	if err := call.thread.spend(len(text)); err != nil {
		return 0, err
	}
	value, err := call.thread.State.String(text)
	if err != nil {
		return 0, err
	}
	return call.setResults(value)
}

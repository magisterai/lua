package lua

// what follows is how a host function does to a value what a script can: read and write it
// through its metamethods, compare it, and take its length. the handlers run by a nested call,
// so they cannot yield and count against the host call depth. values a caller passes are checked
// to be this state's and alive; the library functions of this package, whose values come from
// the stack, use the unexported forms that skip the check.

func (call CallContext) checked(values ...Value) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	for _, value := range values {
		if err := call.thread.validate(value); err != nil {
			return err
		}
	}
	return nil
}

// Index reads container[key] as a script would, through __index.
func (call CallContext) Index(container, key Value) (Value, error) {
	if err := call.checked(container, key); err != nil {
		return Nil(), err
	}
	return call.index(container, key)
}

func (call CallContext) index(container, key Value) (Value, error) {
	value, end, err := call.thread.indexChain(container, key)
	if err == errNotIndexable {
		return Nil(), call.thread.typeError(ErrTableExpected, "index", end.holder, "")
	}
	if err != nil || end.handler.Kind() == NilKind {
		return value, err
	}
	arguments, destination := [2]Value{end.holder, key}, [1]Value{}
	results, err := call.Call(end.handler, arguments[:], destination[:0])
	if err != nil || len(results) == 0 {
		return Nil(), err
	}
	return results[0], nil
}

// Assign writes container[key] = value as a script would, through __newindex.
func (call CallContext) Assign(container, key, value Value) error {
	if err := call.checked(container, key, value); err != nil {
		return err
	}
	end, err := call.thread.assignChain(container, key, value)
	if err == errNotIndexable {
		return call.thread.typeError(ErrTableExpected, "index", end.holder, "")
	}
	if err != nil || end.handler.Kind() == NilKind {
		return err
	}
	arguments, destination := [3]Value{end.holder, key, value}, [1]Value{}
	_, err = call.Call(end.handler, arguments[:], destination[:0])
	return err
}

// LessThan is the < operator: numbers and strings compare directly, and anything else goes to __lt.
func (call CallContext) LessThan(left, right Value) (bool, error) {
	if !call.active() {
		return false, ErrInactiveCallContext
	}
	thread := call.thread
	if err := thread.validate(left); err != nil {
		return false, err
	}
	if err := thread.validate(right); err != nil {
		return false, err
	}
	less, err := thread.lessThan(left, right)
	if err == nil {
		return less, nil
	}
	handler := thread.eitherHandler(left, right, eventLessThan)
	if handler.Kind() == NilKind {
		return false, thread.comparisonError(left, right, err)
	}
	arguments, destination := [2]Value{left, right}, [1]Value{}
	results, err := call.Call(handler, arguments[:], destination[:0])
	if err != nil {
		return false, err
	}
	return len(results) != 0 && results[0].Truth(), nil
}

// Length is the # operator: the length of a string, a table's border, or what __len returns,
// which must be an integer.
func (call CallContext) Length(value Value) (int64, error) {
	if err := call.checked(value); err != nil {
		return 0, err
	}
	thread := call.thread
	handler := thread.handler(value, eventLength)
	if handler.Kind() == NilKind {
		switch value.Kind() {
		case StringKind:
			return int64(len(thread.strings.at(value.index()).value.text)), nil
		case TableKind:
			return thread.tables.at(value.index()).value.length(), nil
		}
		return 0, thread.typeError(ErrTableExpected, "get length of", value, "")
	}
	arguments, destination := [2]Value{value, value}, [1]Value{}
	results, err := call.Call(handler, arguments[:], destination[:0])
	if err != nil {
		return 0, err
	}
	if len(results) != 0 {
		if length, valid := thread.coerced(results[0]); valid {
			if integer, exact := length.ToInteger(); exact {
				return integer, nil
			}
		}
	}
	return 0, call.RaiseString("object length is not an integer")
}

// Return makes values the function's results, the first at index zero, and returns their count,
// so that a host function can end with "return call.Return(...)".
func (call CallContext) Return(values ...Value) (int, error) {
	if !call.active() {
		return 0, ErrInactiveCallContext
	}
	// the check and the store are written out here, not left to checked and setResults: a library
	// function returns through this on every call, and most of what is returned is a number.
	thread := call.thread
	for _, value := range values {
		if err := thread.validate(value); err != nil {
			return 0, err
		}
	}
	extent := call.base + len(values)
	if extent > thread.stackTop {
		previous := thread.stackTop
		thread.resizeStack(extent)
		clear(thread.stack[previous:extent])
	}
	copy(thread.stack[call.base:], values)
	thread.hostExtent = max(thread.hostExtent, extent)
	return len(values), nil
}

// ReturnString makes text the function's one result. Its length is charged to the instruction
// budget, as Spend charges the work of producing it.
func (call CallContext) ReturnString(text string) (int, error) {
	if !call.active() {
		return 0, ErrInactiveCallContext
	}
	if err := call.thread.spend(len(text)); err != nil {
		return 0, err
	}
	value, err := call.thread.State.String(text)
	if err != nil {
		return 0, err
	}
	return call.setResults(value)
}

// ReturnBytes is ReturnString for a result built in a buffer. A result the state already holds,
// which a loop often produces again and again, is found without allocating a Go string.
func (call CallContext) ReturnBytes(text []byte) (int, error) {
	if !call.active() {
		return 0, ErrInactiveCallContext
	}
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
	return call.ReturnString(string(text))
}

// RaiseString is the error a host function returns to fail with a plain message, as C Lua's
// luaL_error does. A script that catches it sees the message with the caller's position.
func (call CallContext) RaiseString(message string) error {
	return &argumentFailure{message: message}
}

// BytesPerInstruction is how many bytes of text the standard libraries scan or produce for the
// cost of one instruction. Without such a charge one call could do work bounded only by the
// memory limit.
const BytesPerInstruction = 64

// Budget is what is left of the instruction limit for the call in progress.
func (call CallContext) Budget() uint64 {
	if !call.active() {
		return 0
	}
	return call.thread.budget()
}

// Spend charges work a host function does to the instruction budget, in instructions. A function
// whose work grows with its input charges for it, so that the limit bounds the whole call, and
// so that a function which works for long learns that the context of its call is done. The error
// it returns, for a budget that is spent or a context that is done, must be returned from the
// function.
func (call CallContext) Spend(instructions uint64) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	thread := call.thread
	if instructions >= thread.remaining {
		return thread.spendSlowly(instructions)
	}
	thread.remaining -= instructions
	return nil
}

// Reserve reports ErrMemoryLimit when the state cannot hold bytes more, after collecting what it
// can. A function about to build something large asks first.
func (call CallContext) Reserve(bytes int) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	return call.thread.reserveForHost(bytes)
}

// Hold keeps a value alive until the function returns or releases it. Values a function creates
// or receives from Call are held already. One read out of a table is not, and must be held if
// the function goes on to call Lua, which may collect.
func (call CallContext) Hold(value Value) error {
	if err := call.checked(value); err != nil {
		return err
	}
	call.thread.root(value)
	return nil
}

// Mark and Release bound what a long-running function holds: Release lets go of every value held
// since the Mark it is given. A loop that calls Lua many times releases as it goes.
func (call CallContext) Mark() int {
	if !call.active() {
		return 0
	}
	return len(call.thread.hostRoots)
}

func (call CallContext) Release(mark int) {
	if call.active() && mark >= 0 && mark <= len(call.thread.hostRoots) {
		call.thread.dropRoots(mark)
	}
}

func (thread *executionThread) spend(bytes int) error {
	cost := uint64(bytes / BytesPerInstruction)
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
	if thread.slice.armed {
		// a sliced thread holds part of its budget: the charge is against all of it. a function
		// that works for long comes here every so often, which is where it learns that the
		// context of its call is done.
		thread.disarmSlice()
		done := thread.contextDone()
		err := done
		if err == nil {
			err = thread.spendSlowly(cost)
		}
		thread.armSlice()
		if slice := &thread.slice; done != nil && slice.armed {
			// a function need not look at what its charge returned: the last charge of a pattern
			// match is not looked at. the thread is left with nothing to run on, so that its
			// next instruction stops it too.
			slice.reserve += thread.remaining
			slice.granted, thread.remaining = 0, 0
		}
		return err
	}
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

// Captured returns one of the values the running function was created with, nil past the last.
func (call CallContext) Captured(index int) Value {
	if !call.active() {
		return Nil()
	}
	frames := call.thread.frames
	cells := call.thread.functions.at(frames[len(frames)-1].function.index()).value.upvalues
	if index < 0 || index >= len(cells) {
		return Nil()
	}
	return cells[index].value
}

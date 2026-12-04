package lua

import "errors"

type metaEvent uint8

const (
	eventIndex metaEvent = iota
	eventNewIndex
	eventCall
	eventAdd
	eventSubtract
	eventMultiply
	eventDivide
	eventFloorDivide
	eventModulo
	eventNegate
	eventConcatenate
	eventLength
	eventEqual
	eventLessThan
	eventLessEqual
	eventMetatable
	eventMode
	eventPairs
	eventPower
	eventBitAnd
	eventBitOr
	eventBitXor
	eventShiftLeft
	eventShiftRight
	eventBitNot
	eventToString
	eventName
	eventClose
	eventFinalize
	eventCount
)

var eventNames = [eventCount]string{
	"__index", "__newindex", "__call", "__add", "__sub", "__mul", "__div", "__idiv", "__mod", "__unm",
	"__concat", "__len", "__eq", "__lt", "__le", "__metatable", "__mode", "__pairs",
	"__pow", "__band", "__bor", "__bxor", "__shl", "__shr", "__bnot", "__tostring", "__name", "__close", "__gc",
}

var (
	ErrHandlerChain        = errors.New("metamethod chain too long; possibly a loop")
	ErrProtectedMetatable  = errors.New("cannot change a protected metatable")
	ErrConcatenateOperands = errors.New("string or number required for concatenation")

	// errMetamethod reports that a raw operation finished but lua semantics still require
	// consulting a metatable. it never leaves the interpreter.
	errMetamethod = errors.New("metamethod required")
)

const maximumHandlerChain = 2000

// the event names are interned when a state first assigns a metatable. no handler can be
// looked up before then, and states that never use metatables hold no extra strings.
func (state *State) internEvents() {
	if state.events != nil {
		return
	}
	state.events = new([eventCount]Value)
	for event, name := range eventNames {
		state.events[event] = state.intern(name)
	}
}

func (state *State) metatable(value Value) Value {
	switch value.Kind() {
	case TableKind:
		return state.tables.at(value.index()).value.metatable
	case StringKind:
		return state.stringMetatable
	}
	return Nil()
}

func (state *State) handler(value Value, event metaEvent) Value {
	metatable := state.metatable(value)
	if metatable.Kind() == NilKind {
		return Nil()
	}
	return state.tables.at(metatable.index()).value.get(state.events[event])
}

func (state *State) eitherHandler(left, right Value, event metaEvent) Value {
	if handler := state.handler(left, event); handler.Kind() != NilKind {
		return handler
	}
	return state.handler(right, event)
}

// SetMetatable assigns or, with nil, removes a table's metatable. it ignores __metatable
// protection, which applies to Lua code, and applies the metatable's __mode.
func (state *State) SetMetatable(tableValue, metatable Value) error {
	table, err := state.table(tableValue)
	if err != nil {
		return err
	}
	weakKeys, weakValues := false, false
	state.internEvents()
	if metatable.Kind() != NilKind {
		definition, err := state.table(metatable)
		if err != nil {
			return err
		}
		if mode := definition.get(state.events[eventMode]); mode.Kind() == StringKind {
			for _, character := range state.strings.at(mode.index()).value.text {
				weakKeys, weakValues = weakKeys || character == 'k', weakValues || character == 'v'
			}
		}
	}
	table.metatable = metatable
	if state.thread.marking {
		state.barrier(metatable)
	}
	if metatable.Kind() != NilKind {
		state.markForFinalization(tableValue, table, &state.tables.at(metatable.index()).value)
	}
	return state.SetWeakness(tableValue, weakKeys, weakValues)
}

func (state *State) Metatable(value Value) (Value, error) {
	if err := state.validate(value); err != nil {
		return Nil(), err
	}
	return state.metatable(value), nil
}

// settles reports that an array slot decides a read or write without consulting a metatable:
// the slot holds a value, or the table has no metatable. it inlines into the interpreter.
func (table *tableObject) settles(slot *Value) bool {
	return slot.Kind() != NilKind || table.metatable.Kind() == NilKind
}

// comparableObjects reports the only operands for which unequal values may still be __eq.
func comparableObjects(left, right Value) bool {
	return left.Kind() == TableKind && right.Kind() == TableKind
}

// callHandler places the arguments above the live stack and enters the handler. the caller's
// register window may move, so every caller restarts from the innermost frame afterwards.
func (thread *executionThread) callHandler(handler Value, returnBase, expected int, arguments ...Value) error {
	top := thread.stackTop
	thread.resizeStack(top + len(arguments))
	copy(thread.stack[top:], arguments)
	return thread.enterHandler(handler, top, len(arguments), returnBase, expected)
}

// enterHandler enters a metamethod. a lua function takes the entry a lua caller would use. a
// host function keeps the general one: run in place, its results would bypass the continuation
// of a comparison and could not be an open list.
func (thread *executionThread) enterHandler(handler Value, arguments, count, returnBase, expected int) error {
	if handler.Kind() == FunctionKind {
		if thread.functions.at(handler.index()).value.routine != nil {
			return thread.enterFixed(handler, arguments, count, returnBase, expected)
		}
	}
	return thread.enter(handler, nil, arguments, count, returnBase, expected, false)
}

// enterCallable resolves __call: each handler receives the called value before the arguments.
func (thread *executionThread) enterCallable(callee Value, arguments, count, returnBase, expected int,
	reuse bool) error {
	for range maximumHandlerChain {
		handler := thread.handler(callee, eventCall)
		if handler.Kind() == NilKind || count >= maximumCallValues {
			failure := thread.typeError(ErrFunctionExpected, "call", callee, "").(*runtimeError)
			failure.call = true
			return failure
		}
		top := thread.stackTop
		thread.resizeStack(top + count + 1)
		copy(thread.stack[top+1:top+1+count], thread.stack[arguments:arguments+count])
		thread.stack[top] = callee
		arguments, count, callee = top, count+1, handler
		if callee.Kind() == FunctionKind {
			if !reuse {
				return thread.enterHandler(callee, arguments, count, returnBase, expected)
			}
			return thread.enter(callee, nil, arguments, count, returnBase, expected, reuse)
		}
	}
	return ErrHandlerChain
}

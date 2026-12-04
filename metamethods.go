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

// metatable is a value's metatable: its own for a table or a full userdata, and for anything else
// the one its type shares.
func (state *State) metatable(value Value) Value {
	switch value.Kind() {
	case TableKind:
		return state.tables.at(value.index()).value.metatable
	case UserdataKind:
		return state.userdata.at(value.index()).value.metatable
	}
	return state.sharedMetatables[value.Kind()]
}

func (state *State) handler(value Value, event metaEvent) Value {
	// metatable's rule is written out here: with three cases it is past what the compiler
	// inlines, and this is where every metamethod is looked for.
	var metatable Value
	switch value.Kind() {
	case TableKind:
		metatable = state.tables.at(value.index()).value.metatable
	case UserdataKind:
		metatable = state.userdata.at(value.index()).value.metatable
	default:
		metatable = state.sharedMetatables[value.Kind()]
	}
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

// SetMetatable assigns or, with nil, removes a metatable. a table or a full userdata gets its
// own; for a value of any other type the metatable becomes that of every value of the type. it
// ignores __metatable protection, which applies to Lua code, and applies a table's __mode.
func (state *State) SetMetatable(value, metatable Value) error {
	if value.Kind() == UserdataKind {
		return state.setUserdataMetatable(value, metatable)
	}
	if value.Kind() != TableKind {
		return state.setSharedMetatable(value, metatable)
	}
	tableValue := value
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
		state.markForFinalization(tableValue, &state.tables.at(metatable.index()).value)
	}
	return state.SetWeakness(tableValue, weakKeys, weakValues)
}

func (state *State) setUserdataMetatable(value, metatable Value) error {
	object, err := state.userdataOf(value)
	if err != nil {
		return err
	}
	state.internEvents()
	if metatable.Kind() != NilKind {
		definition, err := state.table(metatable)
		if err != nil {
			return err
		}
		state.markForFinalization(value, definition)
	}
	object.metatable = metatable
	if state.thread.marking {
		state.barrier(metatable)
	}
	return nil
}

func (state *State) setSharedMetatable(value, metatable Value) error {
	if err := state.validate(value); err != nil {
		return err
	}
	if metatable.Kind() != NilKind {
		if _, err := state.table(metatable); err != nil {
			return err
		}
	}
	state.internEvents()
	kind := value.Kind()
	state.sharedMetatables[kind] = metatable
	switch kind {
	case IntegerKind:
		state.sharedMetatables[FloatKind] = metatable
	case FloatKind:
		state.sharedMetatables[IntegerKind] = metatable
	}
	if state.thread.marking {
		state.barrier(metatable)
	}
	return nil
}

func (state *State) Metatable(value Value) (Value, error) {
	if err := state.validate(value); err != nil {
		return Nil(), err
	}
	return state.metatable(value), nil
}

// Metamethod is the field of a value's metatable that a metamethod name such as "__index" names,
// or nil when the value has no metatable or the metatable no such field.
func (state *State) Metamethod(value Value, name string) Value {
	if state.validate(value) != nil {
		return Nil()
	}
	metatable := state.metatable(value)
	if metatable.Kind() == NilKind {
		return Nil()
	}
	key, known := state.interned[name]
	if !known {
		return Nil()
	}
	return state.tables.at(metatable.index()).value.get(key)
}

// settles reports that an array slot decides a read or write without consulting a metatable:
// the slot holds a value, or the table has no metatable. it inlines into the interpreter.
func (table *tableObject) settles(slot *Value) bool {
	return slot.Kind() != NilKind || table.metatable.Kind() == NilKind
}

// comparableObjects reports the only operands for which unequal values may still be __eq.
func comparableObjects(left, right Value) bool {
	return left.Kind() == right.Kind() && (left.Kind() == TableKind || left.Kind() == UserdataKind)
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
	for extra := 1; extra <= maximumCallChain; extra++ {
		handler := thread.handler(callee, eventCall)
		if handler.Kind() == NilKind || count >= MaximumCallValues {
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
			var err error
			if !reuse {
				err = thread.enterHandler(callee, arguments, count, returnBase, expected)
			} else {
				err = thread.enter(callee, nil, arguments, count, returnBase, expected, reuse)
			}
			if err == nil {
				thread.frames[len(thread.frames)-1].extraArguments = uint8(extra)
			}
			return err
		}
	}
	return errCallChain
}

// maximumCallChain is how many __call handlers one call may go through, the reference's limit.
const maximumCallChain = 15

var errCallChain = &runtimeError{message: "'__call' chain too long", cause: ErrHandlerChain}

// a chainEnd is where following a chain of __index or __newindex tables stops short of
// completing the access.
type chainEnd struct {
	// handler is the function that completes the access, called with holder first. it is nil
	// when the access is complete, or failed.
	handler Value
	// holder is the value the chain had reached, and first reports that it is the one the
	// access began with.
	holder Value
	first  bool
}

// a chain of tables that never ends is reported in C Lua's words.
var (
	errIndexChain    = &runtimeError{message: "'__index' chain too long; possible loop", cause: ErrHandlerChain}
	errNewIndexChain = &runtimeError{message: "'__newindex' chain too long; possible loop", cause: ErrHandlerChain}
)

// errNotIndexable reports that a chain reached a value with neither fields nor a handler. the
// caller words the error, which only it can give an origin. it never leaves this package.
var errNotIndexable = errors.New("value cannot be indexed")

// indexChain is the one rule for a read that consults __index. it follows handlers that are
// tables and returns the value read, unless a function has to be called: then the end names it.
// the interpreter calls that function as a frame, and a library function by a nested call.
func (state *State) indexChain(container, key Value) (Value, chainEnd, error) {
	for step := range maximumHandlerChain {
		handler := Nil()
		if container.Kind() != TableKind {
			handler = state.handler(container, eventIndex)
		} else if metatable := state.tables.at(container.index()).value.metatable; metatable.Kind() != NilKind {
			handler = state.indexHandler(&state.tables.at(metatable.index()).value)
		}
		if container.Kind() == TableKind {
			value, err := state.rawGet(container, key)
			if err != nil || value.Kind() != NilKind || handler.Kind() == NilKind {
				return value, chainEnd{}, err
			}
		} else if handler.Kind() == NilKind {
			return Nil(), chainEnd{holder: container, first: step == 0}, errNotIndexable
		}
		if handler.Kind() == FunctionKind {
			return Nil(), chainEnd{handler: handler, holder: container}, nil
		}
		container = handler
	}
	return Nil(), chainEnd{}, errIndexChain
}

// assignChain is indexChain for a write and __newindex: it stores the value where the chain ends
// at a table, and otherwise names the function to call.
func (state *State) assignChain(container, key, value Value) (chainEnd, error) {
	for step := range maximumHandlerChain {
		handler := state.handler(container, eventNewIndex)
		if container.Kind() == TableKind {
			existing, err := state.rawGet(container, key)
			if err != nil || existing.Kind() != NilKind || handler.Kind() == NilKind {
				return chainEnd{}, state.rawSet(container, key, value)
			}
		} else if handler.Kind() == NilKind {
			return chainEnd{holder: container, first: step == 0}, errNotIndexable
		}
		if handler.Kind() == FunctionKind {
			return chainEnd{handler: handler, holder: container}, nil
		}
		container = handler
	}
	return chainEnd{}, errNewIndexChain
}

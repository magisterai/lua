package lua

import (
	"errors"

	"magisterai/lua/internal/bytecode"
)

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

// errResume asks run to enter the interpreter again. it never leaves this package.
var errResume = errors.New("resume execution")

// recover is the interpreter's only exit for a failed instruction. the interpreter returns its
// result directly, so nothing in the instruction loop outlives this call: a recovered instruction
// publishes its value here and resumes through run.
func (thread *executionThread) recover(frame *callFrame, cause error) error {
	// an operand that needs a metamethod is by far the usual reason to be here, and comparing
	// errors is not free.
	if cause == errMetamethod || cause == ErrNumberExpected || cause == ErrTableExpected {
		err := thread.completeInstruction(frame, cause)
		if err != ErrMemoryLimit || frame != &thread.frames[len(thread.frames)-1] {
			return err
		}
		// the fallback itself ran into the limit, as a write to a table that has a metatable does
		// when it grows the table. it gets the collection and the second attempt a plain write gets.
		cause = err
	}
	if cause == errFinalize {
		// every register is written back, so lua can be called here. the instruction has not
		// allocated yet and runs again afterwards.
		frame.instruction--
		if err := thread.runQueuedFinalizers(); err != nil {
			return err
		}
		return errResume
	}
	if cause == ErrMemoryLimit && thread.reclaimed != thread.remaining+1 && thread.reclaim() {
		// every live value is reachable here, so a full collection is safe. if it brought the
		// charge under the limit the instruction runs again; if that fails again immediately,
		// the memory it needs is live and the limit stands.
		if thread.memoryError() != nil {
			return cause
		}
		thread.reclaimed = thread.remaining
		frame.instruction--
		return errResume
	}
	return thread.completeInstruction(frame, cause)
}

// completeInstruction finishes the instruction through its fallback and asks for execution to go on.
func (thread *executionThread) completeInstruction(frame *callFrame, cause error) error {
	instruction := frame.routine.Instructions[frame.instruction-1]
	result, restart, err := thread.fallback(frame, instruction, cause)
	if err != nil {
		return err
	}
	if !restart {
		thread.stack[frame.base+instruction.Destination()] = result
	}
	return errResume
}

// fallback continues an operation whose raw rule could not finish it. it either produces the
// operation's value, or changes the frame stack or the frame's position and asks for a restart.
// with no applicable handler the original failure stands.
func (thread *executionThread) fallback(frame *callFrame, instruction bytecode.Instruction,
	cause error) (result Value, restart bool, err error) {
	if cause != errMetamethod {
		if cause == ErrIntegerRepresentation {
			return Nil(), false, thread.representationError(frame, instruction)
		}
		if cause != ErrNumberExpected && cause != ErrTableExpected && cause != ErrConcatenateOperands {
			return Nil(), false, cause
		}
	}
	register := func(operand int) Value { return thread.stack[frame.base+operand] }
	destination := frame.base + instruction.Destination()
	left, right := register(instruction.Left()), Nil()
	operation := instruction.Operation()
	if operation != bytecode.AddConstant && operation != bytecode.GetTableConstant {
		right = register(instruction.Right())
	} else {
		right = frame.routine.constants[instruction.Right()]
	}
	switch operation {
	case bytecode.GetTable, bytecode.GetTableConstant:
		return thread.indexFallback(frame, instruction.Left(), left, right, destination, cause)
	case bytecode.SetTable:
		return Nil(), true, thread.assignFallback(frame, instruction.Destination(),
			register(instruction.Destination()), left, right, cause)
	case bytecode.SetTableConstant:
		key := frame.routine.constants[instruction.Left()]
		return Nil(), true, thread.assignFallback(frame, instruction.Destination(),
			register(instruction.Destination()), key, right, cause)
	case bytecode.Length, bytecode.Negate, bytecode.BitNot:
		event := eventLength
		if operation == bytecode.Negate {
			event = eventNegate
		} else if operation == bytecode.BitNot {
			event = eventBitNot
		}
		handler := thread.handler(left, event)
		builtin := thread.builtinArithmetic(handler, event)
		if handler.Kind() == NilKind || builtin {
			if operation == bytecode.Length && left.Kind() == TableKind {
				return Integer(thread.tables.at(left.index()).value.length()), false, nil
			}
			if number, spelled := thread.coerced(left); spelled && builtin {
				result, err := negateValue(number)
				return result, false, err
			}
			return Nil(), false, thread.unaryError(operation, left, operandError(cause),
				thread.variableInfo(frame, instruction.Left()), builtin)
		}
		return Nil(), true, thread.callHandler(handler, destination, 1, left, left)
	case bytecode.Equal, bytecode.LessThan, bytecode.LessEqual, bytecode.CompareJump:
		return thread.compareFallback(frame, instruction, cause)
	}
	event := arithmeticEventTable[operation]
	if event == eventCount || cause == errMetamethod {
		return Nil(), false, operandError(cause)
	}
	handler := thread.eitherHandler(left, right, event)
	builtin := thread.builtinArithmetic(handler, event)
	if builtin {
		// the string library's function, done in place: numbers and strings that spell them are
		// operands, and anything else is left to the second operand's metamethod.
		first, firstSpelled := thread.coerced(left)
		second, secondSpelled := thread.coerced(right)
		if firstSpelled && secondSpelled {
			result, err := binaryArithmetic(operation, first, second)
			if err != nil {
				// raised inside the library's function there, so it carries no position.
				err = &raisedError{value: thread.intern(err.Error()), cause: err}
			}
			return result, false, err
		}
		handler = thread.otherHandler(right, event)
	}
	if handler.Kind() == NilKind {
		return Nil(), false, thread.binaryError(frame, instruction, event, left, right, cause, builtin)
	}
	return Nil(), true, thread.callHandler(handler, destination, 1, left, right)
}

// arithmeticEventTable is arithmeticEvents by operation, for the fallback: eventCount where an
// operation has no arithmetic metamethod.
var arithmeticEventTable = func() (table [256]metaEvent) {
	for operation := range table {
		table[operation] = eventCount
	}
	for operation, event := range arithmeticEvents {
		table[operation] = event
	}
	return table
}()

var arithmeticEvents = map[bytecode.Operation]metaEvent{
	bytecode.Add: eventAdd, bytecode.AddConstant: eventAdd, bytecode.Subtract: eventSubtract,
	bytecode.Multiply: eventMultiply, bytecode.Divide: eventDivide, bytecode.FloorDivide: eventFloorDivide,
	bytecode.Modulo: eventModulo, bytecode.Concatenate: eventConcatenate, bytecode.Power: eventPower,
	bytecode.BitAnd: eventBitAnd, bytecode.BitOr: eventBitOr, bytecode.BitXor: eventBitXor,
	bytecode.ShiftLeft: eventShiftLeft, bytecode.ShiftRight: eventShiftRight,
}

var arithmeticNames = map[metaEvent]string{
	eventAdd: "add", eventSubtract: "sub", eventMultiply: "mul", eventDivide: "div", eventFloorDivide: "idiv",
	eventModulo: "mod", eventPower: "pow", eventNegate: "unm",
}

// binaryError words a failed binary operation the way C Lua does. a string operand reaches the
// string library's arithmetic there, which reports both operand types.
func (thread *executionThread) binaryError(frame *callFrame, instruction bytecode.Instruction, event metaEvent,
	left, right Value, cause error, strings bool) error {
	numeric := func(value Value) bool { return value.Kind() == IntegerKind || value.Kind() == FloatKind }
	// the operand at fault is the left one unless only the right one is unusable.
	culprit, leftAtFault := right, false
	_, plain := arithmeticNames[event]
	switch {
	case event == eventConcatenate:
		leftAtFault = left.Kind() != StringKind && !numeric(left)
	case !plain && (left.Kind() == StringKind || right.Kind() == StringKind):
		leftAtFault = left.Kind() == StringKind
	default:
		leftAtFault = !numeric(left)
	}
	if leftAtFault {
		culprit = left
	}
	origin := thread.operandInfo(frame, instruction, leftAtFault)
	switch {
	case event == eventConcatenate:
		return thread.typeError(cause, "concatenate", culprit, origin)
	case !plain:
		return thread.typeError(cause, "perform bitwise operation on", culprit, origin)
	case strings:
		return stringArithmeticError(event, left, right)
	}
	return thread.typeError(cause, "perform arithmetic on", culprit, origin)
}

// representationError names the operand of a bitwise instruction that is a float with no
// integer value: the left one if it is at fault, as in C Lua.
func (thread *executionThread) representationError(frame *callFrame, instruction bytecode.Instruction) error {
	left := thread.stack[frame.base+instruction.Left()]
	_, exact := integerOperand(left)
	leftAtFault := instruction.Operation() == bytecode.BitNot || left.Kind() == FloatKind && !exact
	return &runtimeError{
		message: "number" + thread.operandInfo(frame, instruction, leftAtFault) + " has no integer representation",
		cause:   ErrIntegerRepresentation,
	}
}

// operandInfo is variableInfo for one operand of a binary instruction. the right operand of an
// instruction with a constant operand is that constant, which is named only if it is a string.
func (thread *executionThread) operandInfo(frame *callFrame, instruction bytecode.Instruction, left bool) string {
	if left {
		return thread.variableInfo(frame, instruction.Left())
	}
	if instruction.Operation() != bytecode.AddConstant {
		return thread.variableInfo(frame, instruction.Right())
	}
	if constant := frame.routine.Constants[instruction.Right()]; constant.Kind == bytecode.StringLiteral {
		return " (constant '" + constant.Text + "')"
	}
	return ""
}

func (thread *executionThread) unaryError(operation bytecode.Operation, operand Value, cause error,
	origin string, strings bool) error {
	switch {
	case operation == bytecode.Length:
		return thread.typeError(cause, "get length of", operand, origin)
	case operation == bytecode.BitNot:
		return thread.typeError(cause, "perform bitwise operation on", operand, origin)
	case strings:
		return stringArithmeticError(eventNegate, operand, operand)
	}
	return thread.typeError(cause, "perform arithmetic on", operand, origin)
}

// operandError keeps the internal sentinel from escaping when no handler applies.
func operandError(cause error) error {
	if cause == errMetamethod {
		return ErrTableExpected
	}
	return cause
}

// indexFallback and assignFallback take the frame and register of the indexed value so that a
// failure on the value itself can name its origin; a handler further along the chain has none.
func (thread *executionThread) indexFallback(frame *callFrame, register int, container, key Value,
	destination int, cause error) (Value, bool, error) {
	for step := range maximumHandlerChain {
		handler := Nil()
		if container.Kind() != TableKind {
			handler = thread.handler(container, eventIndex)
		} else if metatable := thread.tables.at(container.index()).value.metatable; metatable.Kind() != NilKind {
			handler = thread.indexHandler(&thread.tables.at(metatable.index()).value)
		}
		if container.Kind() == TableKind {
			value, err := thread.rawGet(container, key)
			if err != nil || value.Kind() != NilKind || handler.Kind() == NilKind {
				return value, false, err
			}
		} else if handler.Kind() == NilKind {
			return Nil(), false, thread.typeError(operandError(cause), "index", container,
				thread.chainOrigin(frame, register, step))
		}
		if handler.Kind() == FunctionKind {
			return Nil(), true, thread.callHandler(handler, destination, 1, container, key)
		}
		container = handler
	}
	return Nil(), false, ErrHandlerChain
}

func (thread *executionThread) assignFallback(frame *callFrame, register int, container, key, value Value,
	cause error) error {
	for step := range maximumHandlerChain {
		handler := thread.handler(container, eventNewIndex)
		if container.Kind() == TableKind {
			existing, err := thread.rawGet(container, key)
			if err != nil || existing.Kind() != NilKind || handler.Kind() == NilKind {
				return thread.rawSet(container, key, value)
			}
		} else if handler.Kind() == NilKind {
			return thread.typeError(operandError(cause), "index", container, thread.chainOrigin(frame, register, step))
		}
		if handler.Kind() == FunctionKind {
			// the handler's results are discarded; its return window is the argument area.
			return thread.callHandler(handler, thread.stackTop, 0, container, key, value)
		}
		container = handler
	}
	return ErrHandlerChain
}

func (thread *executionThread) chainOrigin(frame *callFrame, register, step int) string {
	if step != 0 {
		return ""
	}
	return thread.variableInfo(frame, register)
}

// compareFallback serves both the value-producing comparisons and the fused branch. a handler's
// result reaches completeComparison through the frame's continuation when the handler returns.
func (thread *executionThread) compareFallback(frame *callFrame, instruction bytecode.Instruction,
	cause error) (Value, bool, error) {
	left := thread.stack[frame.base+instruction.Left()]
	var right Value
	event, fused := eventEqual, instruction.Operation() == bytecode.CompareJump
	switch {
	case fused && instruction.Destination()&bytecode.CompareConstant != 0:
		right = frame.routine.constants[instruction.Right()]
	default:
		right = thread.stack[frame.base+instruction.Right()]
	}
	switch comparison := instruction.Operation(); {
	case comparison == bytecode.LessThan, fused && instruction.Destination()&3 == bytecode.CompareLess:
		event = eventLessThan
	case comparison == bytecode.LessEqual, fused && instruction.Destination()&3 == bytecode.CompareLessEqual:
		event = eventLessEqual
	}
	handler := thread.eitherHandler(left, right, event)
	if handler.Kind() == NilKind {
		if event != eventEqual {
			first, second := thread.objectTypeName(left), thread.objectTypeName(right)
			message := "attempt to compare " + first + " with " + second
			if first == second {
				message = "attempt to compare two " + first + " values"
			}
			return Nil(), false, &runtimeError{message: message, cause: operandError(cause)}
		}
		if !fused {
			return Boolean(false), false, nil
		}
		thread.completeComparison(frame, false)
		return Nil(), true, nil
	}
	frame.continuation = continuationComparison
	return Nil(), true, thread.callHandler(handler, thread.stackTop, 1, left, right)
}

// completeComparison applies a comparison's truth to the instruction that requested it:
// the fused form takes or skips its branch word, and the value forms store a boolean.
func (thread *executionThread) completeComparison(frame *callFrame, holds bool) {
	instruction := frame.routine.Instructions[frame.instruction-1]
	if instruction.Operation() != bytecode.CompareJump {
		thread.stack[frame.base+instruction.Destination()] = Boolean(holds)
		return
	}
	extension := frame.routine.Instructions[frame.instruction]
	frame.instruction++
	if holds != (instruction.Destination()&bytecode.CompareInvert != 0) {
		frame.instruction += extension.Displacement()
	}
}

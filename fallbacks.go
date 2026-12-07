package lua

import (
	"errors"

	"github.com/magisterai/lua/internal/bytecode"
)

// errResume asks run to enter the interpreter again. it never leaves this package.
var errResume = errors.New("resume execution")

// rescue is the interpreter's only exit for a failed instruction. the interpreter returns its
// result directly, so nothing in the instruction loop outlives this call: a recovered instruction
// publishes its value here and resumes through run.
func (thread *executionThread) rescue(frame *callFrame, cause error) error {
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
		thread.hook.again = thread.hook.mask != 0
		if err := thread.runQueuedFinalizers(); err != nil {
			return err
		}
		return errResume
	}
	if cause == ErrMemoryLimit && thread.reclaimed != thread.budget()+1 && thread.reclaim() {
		// every live value is reachable here, so a full collection is safe. if it brought the
		// charge under the limit the instruction runs again; if that fails again immediately,
		// the memory it needs is live and the limit stands.
		if thread.memoryError() != nil {
			return cause
		}
		thread.reclaimed = thread.budget()
		frame.instruction--
		thread.hook.again = thread.hook.mask != 0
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
	if instruction.Operation() == bytecode.NumericForPrepare {
		return Nil(), true, thread.coerceLoopOperands(frame, instruction, cause)
	}
	if instruction.Operation() == bytecode.ConcatenateRun {
		return Nil(), true, thread.concatenationFallback(frame, instruction, cause)
	}
	// a float with no integer value fails a bitwise operator unless numbers have a metatable,
	// whose handler for the operator is then asked first.
	unrepresentable := cause == ErrIntegerRepresentation
	if unrepresentable && thread.sharedMetatables[IntegerKind].Kind() == NilKind {
		return Nil(), false, thread.representationError(frame, instruction)
	}
	if cause != errMetamethod && !unrepresentable {
		if cause != ErrNumberExpected && cause != ErrTableExpected && cause != ErrConcatenateOperands {
			return Nil(), false, cause
		}
	}
	register := func(operand int) Value { return thread.stack[frame.base+operand] }
	destination := frame.base + instruction.Destination()
	left, right := register(instruction.Left()), Nil()
	operation := instruction.Operation()
	if instruction.RightConstant() {
		right = frame.routine.constants[instruction.Right()]
	} else {
		right = register(instruction.Right())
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
		event := operationEvents[operation]
		handler := thread.handler(left, event)
		builtin := thread.builtinArithmetic(handler, event)
		if handler.Kind() == NilKind && unrepresentable {
			return Nil(), false, thread.representationError(frame, instruction)
		}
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
	event := operationEvents[operation]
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
		if unrepresentable {
			return Nil(), false, thread.representationError(frame, instruction)
		}
		return Nil(), false, thread.binaryError(frame, instruction, event, left, right, cause, builtin)
	}
	return Nil(), true, thread.callHandler(handler, destination, 1, left, right)
}

// operationEvents is the metamethod each operation falls back to, and eventCount for an operation
// that has none. a fused comparison's depends on its descriptor: instructionEvent decides that.
var operationEvents = func() (events [bytecode.OperationCount]metaEvent) {
	for operation := range events {
		events[operation] = eventCount
	}
	for operation, event := range map[bytecode.Operation]metaEvent{
		bytecode.GetTable: eventIndex, bytecode.GetTableConstant: eventIndex,
		bytecode.SetTable: eventNewIndex, bytecode.SetTableConstant: eventNewIndex,
		bytecode.Add: eventAdd, bytecode.AddConstant: eventAdd, bytecode.Subtract: eventSubtract,
		bytecode.Multiply: eventMultiply, bytecode.Divide: eventDivide, bytecode.FloorDivide: eventFloorDivide,
		bytecode.Modulo: eventModulo, bytecode.Power: eventPower, bytecode.Negate: eventNegate,
		bytecode.BitAnd: eventBitAnd, bytecode.BitOr: eventBitOr, bytecode.BitXor: eventBitXor,
		bytecode.ShiftLeft: eventShiftLeft, bytecode.ShiftRight: eventShiftRight, bytecode.BitNot: eventBitNot,
		bytecode.Concatenate: eventConcatenate, bytecode.ConcatenateRun: eventConcatenate,
		bytecode.Length: eventLength, bytecode.Equal: eventEqual,
		bytecode.LessThan: eventLessThan, bytecode.LessEqual: eventLessEqual,
	} {
		events[operation] = event
	}
	return events
}()

// instructionEvent is the metamethod an instruction may invoke, or eventCount.
func instructionEvent(instruction bytecode.Instruction) metaEvent {
	if instruction.Operation() == bytecode.CompareJump {
		return [...]metaEvent{eventEqual, eventLessThan, eventLessEqual, eventEqual}[instruction.Destination()&3]
	}
	return operationEvents[instruction.Operation()]
}

// plainArithmetic reports an arithmetic event, which a string operand may take part in, as
// against a bitwise one or concatenation.
func plainArithmetic(event metaEvent) bool {
	switch event {
	case eventAdd, eventSubtract, eventMultiply, eventDivide, eventFloorDivide, eventModulo, eventPower, eventNegate:
		return true
	}
	return false
}

// indexFallback and assignFallback take the frame and register of the indexed value so that a
// failure on the value itself can name its origin; a value further along the chain has none.
func (thread *executionThread) indexFallback(frame *callFrame, register int, container, key Value,
	destination int, cause error) (Value, bool, error) {
	value, end, err := thread.indexChain(container, key)
	if err == errNotIndexable {
		origin := thread.chainOrigin(frame, register, end)
		return Nil(), false, thread.typeError(operandError(cause), "index", end.holder, origin)
	}
	if err != nil || end.handler.Kind() == NilKind {
		return value, false, err
	}
	return Nil(), true, thread.callHandler(end.handler, destination, 1, end.holder, key)
}

func (thread *executionThread) assignFallback(frame *callFrame, register int, container, key, value Value,
	cause error) error {
	end, err := thread.assignChain(container, key, value)
	if err == errNotIndexable {
		return thread.typeError(operandError(cause), "index", end.holder, thread.chainOrigin(frame, register, end))
	}
	if err != nil || end.handler.Kind() == NilKind {
		return err
	}
	// the handler's results are discarded; its return window is the argument area.
	return thread.callHandler(end.handler, thread.stackTop, 0, end.holder, key, value)
}

func (thread *executionThread) chainOrigin(frame *callFrame, register int, end chainEnd) string {
	if !end.first {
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
	event, fused := instructionEvent(instruction), instruction.Operation() == bytecode.CompareJump
	if instruction.RightConstant() {
		right = frame.routine.constants[instruction.Right()]
	} else {
		right = thread.stack[frame.base+instruction.Right()]
	}
	handler := thread.eitherHandler(left, right, event)
	if handler.Kind() == NilKind {
		if event != eventEqual {
			return Nil(), false, thread.comparisonError(left, right, operandError(cause))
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
	if instruction.Operation() == bytecode.ConcatenateRun {
		// not a comparison: the handler's value stands where the two it joined began, and the
		// instruction runs again for the values that are left.
		frame.instruction--
		frame.continuation = continuationConcatenate
		thread.hook.again = thread.hook.mask != 0
		return
	}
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

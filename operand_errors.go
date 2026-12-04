package lua

import "magisterai/lua/internal/bytecode"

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

// comparisonError words an order comparison of two values that have no order, as C Lua does.
func (state *State) comparisonError(left, right Value, cause error) error {
	first, second := state.objectTypeName(left), state.objectTypeName(right)
	message := "attempt to compare " + first + " with " + second
	if first == second {
		message = "attempt to compare two " + first + " values"
	}
	return &runtimeError{message: message, cause: cause}
}

// operandError keeps the internal sentinel from escaping when no handler applies.
func operandError(cause error) error {
	if cause == errMetamethod {
		return ErrTableExpected
	}
	return cause
}

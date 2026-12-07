package compiler

import (
	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

// operations is the instruction that computes each operator. the operators not listed have no
// instruction of their own: and and or are control flow, a comparison that reads the other way
// swaps its operands, and inequality is equality negated.
var operations = [...]bytecode.Operation{
	syntax.Add: bytecode.Add, syntax.Subtract: bytecode.Subtract, syntax.Multiply: bytecode.Multiply,
	syntax.Divide: bytecode.Divide, syntax.FloorDivide: bytecode.FloorDivide, syntax.Modulo: bytecode.Modulo,
	syntax.Power: bytecode.Power, syntax.Concatenate: bytecode.Concatenate,
	syntax.Equal: bytecode.Equal, syntax.NotEqual: bytecode.Equal,
	syntax.Less: bytecode.LessThan, syntax.Greater: bytecode.LessThan,
	syntax.LessEqual: bytecode.LessEqual, syntax.GreaterEqual: bytecode.LessEqual,
	syntax.BitAnd: bytecode.BitAnd, syntax.BitOr: bytecode.BitOr, syntax.BitXor: bytecode.BitXor,
	syntax.ShiftLeft: bytecode.ShiftLeft, syntax.ShiftRight: bytecode.ShiftRight,
	syntax.Negate: bytecode.Negate, syntax.Not: bytecode.Not, syntax.Length: bytecode.Length,
	syntax.BitNot: bytecode.BitNot,
}

// branch compiles a condition as control flow: it jumps when the condition's truth is whenTrue
// and falls through otherwise, and returns the jumps to patch with their target. a comparison
// and its extension are one instruction. not, and, and or become branches of their operands,
// so no truth value is computed only to be tested, and a constant condition is a jump or nothing.
// discharge is the token the reference has read when it tests the condition, which is the
// condition's own last token, or the operator after it when it is the left side of and or or.
func (compiler *functionCompiler) branch(expression syntax.Expression, whenTrue bool, discharge syntax.Position) []int {
	expression = compiler.fold(expression)
	at := placed(expression.Position(), discharge)
	switch condition := expression.(type) {
	case *syntax.Parenthesized:
		return compiler.branch(condition.Value, whenTrue, discharge)
	case *syntax.Unary:
		if condition.Operator == syntax.Not {
			return compiler.branch(condition.Operand, !whenTrue, discharge)
		}
	case *syntax.Literal:
		truthy := condition.Kind != syntax.NilLiteral && (condition.Kind != syntax.BooleanLiteral || condition.Boolean)
		if truthy == whenTrue {
			return []int{compiler.emit(bytecode.EncodeJump(0), at)}
		}
		return nil
	case *syntax.Binary:
		if condition.Operator == syntax.And || condition.Operator == syntax.Or {
			// the left operand decides alone when it is false for and, true for or.
			// the left operand is tested when the operator has been read.
			decisive, saved, operator := condition.Operator == syntax.Or, compiler.next, condition.Position()
			if decisive == whenTrue {
				jumps := compiler.branch(condition.Left, whenTrue, operator)
				compiler.next = saved
				return append(jumps, compiler.branch(condition.Right, whenTrue, discharge)...)
			}
			skips := compiler.branch(condition.Left, decisive, operator)
			compiler.next = saved
			jumps := compiler.branch(condition.Right, whenTrue, discharge)
			for _, skip := range skips {
				compiler.patch(skip, len(compiler.routine.Instructions))
			}
			return jumps
		}
		if jump, compared := compiler.comparison(condition, whenTrue); compared {
			return []int{jump}
		}
	}
	// a local is tested where it lives. anything else is computed into a temporary, which the
	// test consumes.
	if register, local := compiler.localRegister(expression); local {
		operation := bytecode.JumpIfFalse
		if whenTrue {
			operation = bytecode.JumpIfTrue
		}
		return []int{compiler.emit(bytecode.EncodeBranch(operation, uint8(register), 0), at)}
	}
	operation := bytecode.ConsumeJumpIfFalse
	if whenTrue {
		operation = bytecode.ConsumeJumpIfTrue
	}
	register := compiler.reserve(1, at)
	compiler.expressionAt(expression, register, 1, discharge)
	return []int{compiler.emit(bytecode.EncodeBranch(operation, uint8(register), 0), at)}
}

// comparison emits a fused comparison and its jump word, for an operator that has one.
func (compiler *functionCompiler) comparison(binary *syntax.Binary, whenTrue bool) (int, bool) {
	at, descriptor := binary.Position(), -1
	switch binary.Operator {
	case syntax.Equal, syntax.NotEqual:
		descriptor = bytecode.CompareEqual
	case syntax.Less, syntax.Greater:
		descriptor = bytecode.CompareLess
	case syntax.LessEqual, syntax.GreaterEqual:
		descriptor = bytecode.CompareLessEqual
	}
	if descriptor < 0 {
		return 0, false
	}
	// the left operand is asked for when the operator has been read, and the comparison is made
	// when the right operand has been.
	left := compiler.operandAt(binary.Left, at)
	at = placed(at, binary.Right.LastToken())
	right, constant := compiler.smallConstant(binary.Right)
	if binary.Operator == syntax.Greater || binary.Operator == syntax.GreaterEqual {
		right = compiler.operand(binary.Right)
		left, right, constant = right, left, false
	} else if !constant {
		right = compiler.operand(binary.Right)
	}
	if constant {
		descriptor |= bytecode.CompareConstant
	}
	if !whenTrue != (binary.Operator == syntax.NotEqual) {
		descriptor |= bytecode.CompareInvert
	}
	compiler.operation(bytecode.CompareJump, descriptor, left, right, at)
	return compiler.emit(bytecode.EncodeJump(0), at), true
}

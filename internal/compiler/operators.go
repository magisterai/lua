package compiler

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

func unaryOperation(operator string) bytecode.Operation {
	switch operator {
	case "-":
		return bytecode.Negate
	case "not":
		return bytecode.Not
	case "#":
		return bytecode.Length
	case "~":
		return bytecode.BitNot
	default:
		panic("unhandled unary operator")
	}
}

func binaryOperation(operator string) bytecode.Operation {
	switch operator {
	case "+":
		return bytecode.Add
	case "-":
		return bytecode.Subtract
	case "*":
		return bytecode.Multiply
	case "/":
		return bytecode.Divide
	case "//":
		return bytecode.FloorDivide
	case "%":
		return bytecode.Modulo
	case "==", "~=":
		return bytecode.Equal
	case "<", ">":
		return bytecode.LessThan
	case "<=", ">=":
		return bytecode.LessEqual
	case "..":
		return bytecode.Concatenate
	case "^":
		return bytecode.Power
	case "&":
		return bytecode.BitAnd
	case "|":
		return bytecode.BitOr
	case "~":
		return bytecode.BitXor
	case "<<":
		return bytecode.ShiftLeft
	case ">>":
		return bytecode.ShiftRight
	default:
		panic("unhandled binary operator")
	}
}

// branch compiles a condition as control flow: it jumps when the condition's truth is whenTrue
// and falls through otherwise, and returns the jumps to patch with their target. a comparison
// and its extension are one instruction. not, and, and or become branches of their operands,
// so no truth value is computed only to be tested, and a constant condition is a jump or nothing.
func (compiler *functionCompiler) branch(expression syntax.Expression, whenTrue bool) []int {
	at := expression.Position()
	switch condition := expression.(type) {
	case *syntax.Parenthesized:
		return compiler.branch(condition.Value, whenTrue)
	case *syntax.Unary:
		if condition.Operator == "not" {
			return compiler.branch(condition.Operand, !whenTrue)
		}
	case *syntax.Literal:
		if truthy := condition.Kind != "false" && condition.Kind != "nil"; truthy == whenTrue {
			return []int{compiler.emit(bytecode.EncodeJump(0), at)}
		}
		return nil
	case *syntax.Binary:
		if condition.Operator == "and" || condition.Operator == "or" {
			// the left operand decides alone when it is false for and, true for or.
			decisive, saved := condition.Operator == "or", compiler.next
			if decisive == whenTrue {
				jumps := compiler.branch(condition.Left, whenTrue)
				compiler.next = saved
				return append(jumps, compiler.branch(condition.Right, whenTrue)...)
			}
			skips := compiler.branch(condition.Left, decisive)
			compiler.next = saved
			jumps := compiler.branch(condition.Right, whenTrue)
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
	compiler.expression(expression, register, 1)
	return []int{compiler.emit(bytecode.EncodeBranch(operation, uint8(register), 0), at)}
}

// comparison emits a fused comparison and its jump word, for an operator that has one.
func (compiler *functionCompiler) comparison(binary *syntax.Binary, whenTrue bool) (int, bool) {
	at, descriptor := binary.Position(), -1
	switch binary.Operator {
	case "==", "~=":
		descriptor = bytecode.CompareEqual
	case "<", ">":
		descriptor = bytecode.CompareLess
	case "<=", ">=":
		descriptor = bytecode.CompareLessEqual
	}
	if descriptor < 0 {
		return 0, false
	}
	left := compiler.operand(binary.Left)
	right, constant := compiler.smallConstant(binary.Right)
	if binary.Operator == ">" || binary.Operator == ">=" {
		right = compiler.operand(binary.Right)
		left, right, constant = right, left, false
	} else if !constant {
		right = compiler.operand(binary.Right)
	}
	if constant {
		descriptor |= bytecode.CompareConstant
	}
	if !whenTrue != (binary.Operator == "~=") {
		descriptor |= bytecode.CompareInvert
	}
	compiler.operation(bytecode.CompareJump, descriptor, left, right, at)
	return compiler.emit(bytecode.EncodeJump(0), at), true
}

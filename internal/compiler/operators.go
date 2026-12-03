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

// branch returns a patchable Jump word. A comparison and its extension are one instruction.
func (compiler *functionCompiler) branch(expression syntax.Expression, whenTrue bool) int {
	at := expression.Position()
	if parenthesized, ok := expression.(*syntax.Parenthesized); ok {
		return compiler.branch(parenthesized.Value, whenTrue)
	}
	if binary, ok := expression.(*syntax.Binary); ok {
		descriptor := -1
		switch binary.Operator {
		case "==", "~=":
			descriptor = bytecode.CompareEqual
		case "<", ">":
			descriptor = bytecode.CompareLess
		case "<=", ">=":
			descriptor = bytecode.CompareLessEqual
		}
		if descriptor >= 0 {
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
			return compiler.emit(bytecode.EncodeJump(0), at)
		}
	}
	condition := compiler.reserve(1, at)
	compiler.expression(expression, condition, 1)
	if whenTrue {
		compiler.operation(bytecode.Not, condition, condition, 0, at)
	}
	return compiler.emit(bytecode.EncodeConditionalJump(uint8(condition), 0), at)
}

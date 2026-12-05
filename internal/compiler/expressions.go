package compiler

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

// maximumExpressionDepth bounds how deep the compiler goes into one expression. the parser
// already refuses nesting a person could write, so what reaches this is a chain: a + b + c, or
// a.b.c, which is a tree as deep as it is long and which the reference accepts at any length.
// each level is a few go calls, so the bound is on what compiling may take of the go stack.
const maximumExpressionDepth = 1 << 16

func multipleResults(expression syntax.Expression) bool {
	switch expression.(type) {
	case *syntax.Call, *syntax.Varargs:
		return true
	default:
		return false
	}
}

func (compiler *functionCompiler) expression(expression syntax.Expression, destination, wanted int) {
	at := expression.Position()
	compiler.depth++
	if compiler.depth > maximumExpressionDepth {
		compiler.fail(at, "chunk has too many syntax levels")
	}
	compiler.ensure(destination+max(1, wanted), at)
	saved := compiler.next
	defer func() { compiler.next = saved; compiler.depth-- }()
	// Calls own a contiguous argument window; constructors and short circuits write
	// intermediate results. Keep that storage separate from observable local bindings.
	if compiler.localDestination(destination) && needsTemporaryResult(expression) {
		temporary := compiler.reserve(max(1, wanted), at)
		compiler.expression(expression, temporary, wanted)
		for index := 0; index < wanted; index++ {
			compiler.move(destination+index, temporary+index, at)
		}
		return
	}
	switch expression := expression.(type) {
	case *syntax.Call:
		compiler.call(expression, destination, wanted, false)
		return
	case *syntax.Varargs:
		if !compiler.routine.Variadic {
			compiler.fail(at, "cannot use '...' outside a vararg function near '...'")
		}
		switch table := compiler.varargTable; {
		case wanted < 0 && table < 0:
			compiler.operation(bytecode.LoadAllVarargs, destination, 0, 0, at)
		case wanted < 0:
			compiler.operation(bytecode.UnpackAllVarargs, destination, table, 0, at)
		case table < 0:
			compiler.operation(bytecode.LoadVarargs, destination, wanted, 0, at)
		default:
			compiler.operation(bytecode.UnpackVarargs, destination, wanted, table, at)
		}
		return
	case *syntax.Literal:
		compiler.constant(destination, literalConstant(expression), at)
	case *syntax.Name:
		compiler.name(expression.Text, destination, at)
	case *syntax.Parenthesized:
		compiler.expression(expression.Value, destination, 1)
	case *syntax.Unary:
		operand := compiler.operand(expression.Operand)
		compiler.operation(operations[expression.Operator], destination, operand, 0, at)
	case *syntax.Binary:
		compiler.binary(expression, destination)
	case *syntax.Index:
		if name, named := expression.Table.(*syntax.Name); named && compiler.virtualVararg(name.Text) {
			compiler.operation(bytecode.VarargIndex, destination, compiler.operand(expression.Key), 0, at)
			break
		}
		table := compiler.firstOperand(expression.Table, destination)
		if key, constant := compiler.smallConstant(expression.Key); constant {
			compiler.operation(bytecode.GetTableConstant, destination, table, key, at)
		} else {
			key := compiler.operand(expression.Key)
			compiler.operation(bytecode.GetTable, destination, table, key, at)
		}
	case *syntax.Function:
		// the function is made where its body ends, which is the line the reference gives it.
		child := compiler.nested(expression)
		compiler.emit(bytecode.EncodeIndexed(bytecode.LoadClosure, uint8(destination), uint16(child.index)),
			expression.End)
	case *syntax.Table:
		compiler.table(expression, destination)
	default:
		panic("unhandled expression")
	}
	for index := 1; index < wanted; index++ {
		compiler.constant(destination+index, bytecode.Nil(), at)
	}
}

func needsTemporaryResult(expression syntax.Expression) bool {
	switch expression := expression.(type) {
	case *syntax.Call, *syntax.Table:
		return true
	case *syntax.Binary:
		return expression.Operator == syntax.And || expression.Operator == syntax.Or
	default:
		return false
	}
}

// literalConstant is the constant a literal stands for.
func literalConstant(literal *syntax.Literal) bytecode.Constant {
	switch literal.Kind {
	case syntax.BooleanLiteral:
		return bytecode.Boolean(literal.Boolean)
	case syntax.IntegerLiteral:
		return bytecode.Integer(literal.Integer)
	case syntax.FloatLiteral:
		return bytecode.Float(literal.Float)
	case syntax.StringLiteral:
		return bytecode.TextConstant(literal.Text)
	}
	return bytecode.Nil()
}

func (compiler *functionCompiler) binary(expression *syntax.Binary, destination int) {
	at := expression.Position()
	if expression.Operator == syntax.And || expression.Operator == syntax.Or {
		compiler.expression(expression.Left, destination, 1)
		branch := compiler.emit(bytecode.EncodeBranch(bytecode.JumpIfFalse, uint8(destination), 0), at)
		if expression.Operator == syntax.Or {
			end := compiler.emit(bytecode.EncodeJump(0), at)
			compiler.patch(branch, len(compiler.routine.Instructions))
			compiler.expression(expression.Right, destination, 1)
			compiler.patch(end, len(compiler.routine.Instructions))
		} else {
			compiler.expression(expression.Right, destination, 1)
			compiler.patch(branch, len(compiler.routine.Instructions))
		}
		return
	}
	left := compiler.firstOperand(expression.Left, destination)
	if expression.Operator == syntax.Add {
		if right, constant := compiler.smallConstant(expression.Right); constant {
			compiler.operation(bytecode.AddConstant, destination, left, right, at)
			return
		}
	}
	right := compiler.operand(expression.Right)
	operator := expression.Operator
	if operator == syntax.Greater || operator == syntax.GreaterEqual {
		left, right = right, left
	}
	compiler.operation(operations[operator], destination, left, right, at)
	if operator == syntax.NotEqual {
		compiler.operation(bytecode.Not, destination, destination, 0, at)
	}
}

// Like C Lua, local operands remain register references until the consuming instruction.
// Assignment addresses and call targets are separately materialized before evaluating later operands.
// localRegister is the register of an expression that is a local variable of this function.
func (compiler *functionCompiler) localRegister(expression syntax.Expression) (int, bool) {
	if parenthesized, ok := expression.(*syntax.Parenthesized); ok {
		return compiler.localRegister(parenthesized.Value)
	}
	if name, ok := expression.(*syntax.Name); ok {
		if binding, found := compiler.lookup(name.Text, false); found && !binding.upvalue {
			return binding.index, true
		}
	}
	return 0, false
}

func (compiler *functionCompiler) operand(expression syntax.Expression) int {
	if register, local := compiler.localRegister(expression); local {
		return register
	}
	register := compiler.reserve(1, expression.Position())
	compiler.expression(expression, register, 1)
	return register
}

// firstOperand is operand for the operand an instruction evaluates first, which may be computed
// where the instruction's result goes: nothing evaluated after it can read that register, unless
// it is a local's. a chain then takes one register however long it is, as in the reference.
func (compiler *functionCompiler) firstOperand(expression syntax.Expression, destination int) int {
	if register, local := compiler.localRegister(expression); local {
		return register
	}
	if compiler.localDestination(destination) {
		return compiler.operand(expression)
	}
	compiler.expression(expression, destination, 1)
	return destination
}

func (compiler *functionCompiler) table(table *syntax.Table, destination int) {
	at := table.Position()
	compiler.operation(bytecode.CreateTable, destination, 0, 0, at)
	first := compiler.next
	arrayIndex := 1
	for index, field := range table.Fields {
		compiler.next = first
		key, constant := 0, false
		if field.Key == nil {
			if index == len(table.Fields)-1 && multipleResults(field.Value) {
				value := compiler.reserve(1, at)
				compiler.expression(field.Value, value, -1)
				compiler.operation(bytecode.SetListAll, destination, value, arrayIndex, at)
				continue
			}
			key = compiler.constantIndex(bytecode.Integer(int64(arrayIndex)), at)
			if constant = key < 256; !constant {
				key = compiler.reserve(1, at)
				compiler.constant(key, bytecode.Integer(int64(arrayIndex)), at)
			}
			arrayIndex++
		} else if key, constant = compiler.smallConstant(field.Key); !constant {
			key = compiler.reserve(1, at)
			compiler.expression(field.Key, key, 1)
		}
		value := compiler.reserve(1, at)
		compiler.expression(field.Value, value, 1)
		if constant {
			compiler.operation(bytecode.SetTableConstant, destination, key, value, at)
		} else {
			compiler.operation(bytecode.SetTable, destination, key, value, at)
		}
	}
}

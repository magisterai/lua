package compiler

import (
	"strconv"
	"strings"

	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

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
	if compiler.depth > 200 {
		compiler.fail(at, "expression nesting exceeds 200")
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
		compiler.constant(destination, compiler.literal(expression), at)
	case *syntax.Name:
		compiler.name(expression.Text, destination, at)
	case *syntax.Parenthesized:
		compiler.expression(expression.Value, destination, 1)
	case *syntax.Unary:
		operand := compiler.operand(expression.Operand)
		operation := unaryOperation(expression.Operator)
		compiler.operation(operation, destination, operand, 0, at)
	case *syntax.Binary:
		compiler.binary(expression, destination)
	case *syntax.Index:
		if name, named := expression.Table.(*syntax.Name); named && compiler.virtualVararg(name.Text) {
			compiler.operation(bytecode.VarargIndex, destination, compiler.operand(expression.Key), 0, at)
			break
		}
		table := compiler.operand(expression.Table)
		if key, constant := compiler.smallConstant(expression.Key); constant {
			compiler.operation(bytecode.GetTableConstant, destination, table, key, at)
		} else {
			key := compiler.operand(expression.Key)
			compiler.operation(bytecode.GetTable, destination, table, key, at)
		}
	case *syntax.Function:
		child := compiler.nested(expression, at)
		compiler.emit(bytecode.EncodeIndexed(bytecode.LoadClosure, uint8(destination), uint16(child.index)), at)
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
		return expression.Operator == "and" || expression.Operator == "or"
	default:
		return false
	}
}

func (compiler *functionCompiler) literal(literal *syntax.Literal) bytecode.Constant {
	switch literal.Kind {
	case "nil":
		return bytecode.Nil()
	case "true", "false":
		return bytecode.Boolean(literal.Kind == "true")
	case "string":
		return bytecode.TextConstant(literal.Text)
	}
	text := literal.Text
	hexadecimal := strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X")
	floating := strings.ContainsAny(text, ".pP") || !hexadecimal && strings.ContainsAny(text, "eE")
	if !floating && hexadecimal && len(text) > 2 {
		var value uint64
		for _, character := range text[2:] {
			digit, err := strconv.ParseUint(string(character), 16, 4)
			if err != nil {
				compiler.fail(literal.Position(), "malformed number")
			}
			value = value*16 + digit
		}
		return bytecode.Integer(int64(value))
	}
	if !floating {
		if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
			return bytecode.Integer(integer)
		}
	}
	if hexadecimal && !strings.ContainsAny(text, "pP") {
		text += "p0"
	}
	if strings.Contains(text, "_") {
		compiler.fail(literal.Position(), "malformed number")
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil {
		if failure, ok := err.(*strconv.NumError); !ok || failure.Err != strconv.ErrRange {
			compiler.fail(literal.Position(), "malformed number")
		}
	}
	return bytecode.Float(number)
}

func (compiler *functionCompiler) binary(expression *syntax.Binary, destination int) {
	at := expression.Position()
	if expression.Operator == "and" || expression.Operator == "or" {
		compiler.expression(expression.Left, destination, 1)
		branch := compiler.emit(bytecode.EncodeBranch(bytecode.JumpIfFalse, uint8(destination), 0), at)
		if expression.Operator == "or" {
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
	left := compiler.operand(expression.Left)
	if expression.Operator == "+" {
		if right, constant := compiler.smallConstant(expression.Right); constant {
			compiler.operation(bytecode.AddConstant, destination, left, right, at)
			return
		}
	}
	right := compiler.operand(expression.Right)
	operator := expression.Operator
	if operator == ">" || operator == ">=" {
		left, right = right, left
	}
	operation := binaryOperation(operator)
	compiler.operation(operation, destination, left, right, at)
	if operator == "~=" {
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

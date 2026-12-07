package compiler

import (
	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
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

// placed is where an instruction made for an expression is reported when the reference would
// give it the line of another token: on that token's line, and at the expression itself when it
// begins on that line, which it does whenever a statement is on one line.
func placed(own, token syntax.Position) syntax.Position {
	if own.Line == token.Line {
		return own
	}
	return token
}

// bodyEnd is the last token of a block, or fallback for a block with no statement.
func bodyEnd(body []syntax.Statement, fallback syntax.Position) syntax.Position {
	if len(body) == 0 {
		return fallback
	}
	return body[len(body)-1].LastToken()
}

// the reference compiles as it reads, and gives an instruction the line of the last token it
// had read when it made the instruction. what an expression needs done last, a constant loaded,
// a variable read or a field fetched, it does not do when it has read the expression but when
// whatever uses the value asks: an argument after its comma, the last one after the closing
// parenthesis, an operand after its operator. so that the lines of errors and of hook events
// are the reference's, an expression is compiled with the token its user reads before asking:
// discharge. expression is for a user that asks at once, at the expression's own last token.
func (compiler *functionCompiler) expression(expression syntax.Expression, destination, wanted int) {
	compiler.expressionAt(expression, destination, wanted, expression.LastToken())
}

func (compiler *functionCompiler) expressionAt(expression syntax.Expression, destination, wanted int,
	discharge syntax.Position) {
	expression = compiler.fold(expression)
	at := expression.Position()
	late := placed(at, discharge)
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
		compiler.expressionAt(expression, temporary, wanted, discharge)
		for index := 0; index < wanted; index++ {
			compiler.move(destination+index, temporary+index, late)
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
		// the reference makes this instruction before it reads the dots.
		early := at
		if expression.Before.Line != 0 {
			early = placed(at, expression.Before)
		}
		switch table := compiler.varargTable; {
		case wanted < 0 && table < 0:
			compiler.operation(bytecode.LoadAllVarargs, destination, 0, 0, early)
		case wanted < 0:
			compiler.operation(bytecode.UnpackAllVarargs, destination, table, 0, early)
		case table < 0:
			compiler.operation(bytecode.LoadVarargs, destination, wanted, 0, early)
		default:
			compiler.operation(bytecode.UnpackVarargs, destination, wanted, table, early)
		}
		return
	case *syntax.Literal:
		compiler.constant(destination, literalConstant(expression), late)
	case *syntax.Name:
		compiler.name(expression.Text, destination, late)
	case *syntax.Parenthesized:
		// the closing parenthesis asks for a field or a global, and leaves a constant or a local
		// for whoever uses the value.
		inner, value := discharge, compiler.fold(expression.Value)
		if _, local := compiler.localRegister(value); !local {
			if _, literal := value.(*syntax.Literal); !literal {
				inner = expression.LastToken()
			}
		}
		compiler.expressionAt(value, destination, 1, inner)
	case *syntax.Unary:
		operand := compiler.operand(expression.Operand)
		if expression.Operator == syntax.Not {
			// not is made when its operand has been read. the other three are put on their
			// operator's line.
			at = placed(at, expression.Operand.LastToken())
		}
		compiler.operation(operations[expression.Operator], destination, operand, 0, at)
	case *syntax.Binary:
		compiler.binary(expression, destination, discharge)
	case *syntax.Index:
		if name, named := expression.Table.(*syntax.Name); named && compiler.virtualVararg(name.Text) {
			compiler.operation(bytecode.VarargIndex, destination, compiler.operand(expression.Key), 0, late)
			break
		}
		table := compiler.firstOperand(expression.Table, destination)
		if key, constant := compiler.smallConstant(expression.Key); constant {
			compiler.operation(bytecode.GetTableConstant, destination, table, key, late)
		} else {
			key := compiler.operand(expression.Key)
			compiler.operation(bytecode.GetTable, destination, table, key, late)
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
		compiler.constant(destination+index, bytecode.Nil(), late)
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

// binary compiles an operator. its left operand is asked for when the operator has been read,
// and its right operand when that has been read. the instruction is put on the operator's line,
// except for a comparison, which is made when the right operand has been read, and a
// concatenation, which the reference joins with those to its right into one instruction on the
// line of the last of their operators.
func (compiler *functionCompiler) binary(expression *syntax.Binary, destination int, discharge syntax.Position) {
	at := expression.Position()
	if expression.Operator == syntax.And || expression.Operator == syntax.Or {
		compiler.expressionAt(expression.Left, destination, 1, at)
		branch := compiler.emit(bytecode.EncodeBranch(bytecode.JumpIfFalse, uint8(destination), 0), at)
		if expression.Operator == syntax.Or {
			end := compiler.emit(bytecode.EncodeJump(0), at)
			compiler.patch(branch, len(compiler.routine.Instructions))
			compiler.expressionAt(expression.Right, destination, 1, discharge)
			compiler.patch(end, len(compiler.routine.Instructions))
		} else {
			compiler.expressionAt(expression.Right, destination, 1, discharge)
			compiler.patch(branch, len(compiler.routine.Instructions))
		}
		return
	}
	if expression.Operator == syntax.Concatenate {
		// two values written on one line are joined where they stand. any other concatenation is
		// the reference's instruction over copies of its operands, which is one instruction for
		// a chain of any length, and gives a hook the lines the reference gives it.
		operands, operators := concatenation(expression)
		if len(operands) > 2 || operands[1].LastToken().Line != at.Line {
			compiler.concatenate(operands, operators, destination)
			return
		}
	}
	left := compiler.firstOperandAt(expression.Left, destination, at)
	switch expression.Operator {
	case syntax.Equal, syntax.NotEqual, syntax.Less, syntax.LessEqual, syntax.Greater, syntax.GreaterEqual:
		at = placed(at, expression.Right.LastToken())
	case syntax.Concatenate:
		last := expression
		for {
			right, chained := last.Right.(*syntax.Binary)
			if !chained || right.Operator != syntax.Concatenate {
				break
			}
			last = right
		}
		at = placed(at, last.Position())
	}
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

// concatenation is the chain of values a concatenation joins, and where each operator between
// them stands. the operator groups to the right, so the chain is the right operands of
// concatenations, in parentheses or not; one on the left is a value like any other.
func concatenation(expression *syntax.Binary) (operands []syntax.Expression, operators []syntax.Position) {
	for {
		operands, operators = append(operands, expression.Left), append(operators, expression.Position())
		right := expression.Right
		for {
			parenthesized, ok := right.(*syntax.Parenthesized)
			if !ok {
				break
			}
			right = parenthesized.Value
		}
		chained, ok := right.(*syntax.Binary)
		if !ok || chained.Operator != syntax.Concatenate {
			return append(operands, expression.Right), operators
		}
		expression = chained
	}
}

// concatenate compiles a chain of values to join. each is copied to the next register when the
// operator after it has been read, and the last when it has been read itself; the instruction
// is on the line of the last operator, as in the reference.
func (compiler *functionCompiler) concatenate(operands []syntax.Expression, operators []syntax.Position,
	destination int) {
	at := operators[0]
	first := compiler.reserve(len(operands), at)
	for index, operand := range operands {
		discharge := operand.LastToken()
		if index < len(operators) {
			discharge = operators[index]
		}
		compiler.expressionAt(operand, first+index, 1, discharge)
	}
	compiler.operation(bytecode.ConcatenateRun, destination, first, len(operands),
		placed(at, operators[len(operators)-1]))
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
	return compiler.operandAt(expression, expression.LastToken())
}

func (compiler *functionCompiler) operandAt(expression syntax.Expression, discharge syntax.Position) int {
	if register, local := compiler.localRegister(expression); local {
		return register
	}
	register := compiler.reserve(1, expression.Position())
	compiler.expressionAt(expression, register, 1, discharge)
	return register
}

// firstOperand is operand for the operand an instruction evaluates first, which may be computed
// where the instruction's result goes: nothing evaluated after it can read that register, unless
// it is a local's. a chain then takes one register however long it is, as in the reference.
func (compiler *functionCompiler) firstOperand(expression syntax.Expression, destination int) int {
	return compiler.firstOperandAt(expression, destination, expression.LastToken())
}

func (compiler *functionCompiler) firstOperandAt(expression syntax.Expression, destination int,
	discharge syntax.Position) int {
	if register, local := compiler.localRegister(expression); local {
		return register
	}
	if compiler.localDestination(destination) {
		return compiler.operandAt(expression, discharge)
	}
	compiler.expressionAt(expression, destination, 1, discharge)
	return destination
}

// listBatch is how many list items a constructor collects in registers before it stores them,
// which is the reference's number.
const listBatch = 50

// table compiles a constructor. the table is made before the brace is read. a list item is
// asked for when the separator after it has been read, or the closing brace after the last, and
// waits in a register; the items are stored fifty at a time and when the brace closes, by one
// instruction, as in the reference. a field with a key is stored when its value has been read.
func (compiler *functionCompiler) table(table *syntax.Table, destination int) {
	at := table.Position()
	created := at
	if table.Before.Line != 0 {
		created = placed(at, table.Before)
	}
	// the table is made with room for its list items and its fields with keys, as many as the
	// instruction can say.
	listed, keyed := 0, 0
	for index, field := range table.Fields {
		switch {
		case field.Key != nil:
			keyed++
		case index != len(table.Fields)-1 || !multipleResults(field.Value):
			listed++
		}
	}
	compiler.ensure(destination+1, at)
	compiler.emit(bytecode.EncodeIndexed(bytecode.CreateTable, uint8(destination),
		bytecode.EncodeTableRoom(listed, keyed)), created)
	first := compiler.next
	// a constructor with list items keeps the key of the next one to store in a register, and
	// the items that wait above it. one whose only list item is a call or the varargs needs
	// neither: its values are stored from the key 1.
	keyRegister, pending := -1, 0
	if listed != 0 {
		keyRegister = compiler.reserve(1, at)
		compiler.constant(keyRegister, bytecode.Integer(1), created)
	}
	for index, field := range table.Fields {
		last := index == len(table.Fields)-1
		compiler.next = max(first, keyRegister+1+pending)
		if field.Key != nil {
			key, constant := compiler.smallConstant(field.Key)
			if !constant {
				key = compiler.reserve(1, at)
				compiler.expression(field.Key, key, 1)
			}
			stored := placed(at, field.Value.LastToken())
			value := compiler.reserve(1, at)
			compiler.expressionAt(field.Value, value, 1, stored)
			if constant {
				compiler.operation(bytecode.SetTableConstant, destination, key, value, stored)
			} else {
				compiler.operation(bytecode.SetTable, destination, key, value, stored)
			}
			continue
		}
		stored := placed(at, field.Value.NextToken())
		if last {
			stored = placed(at, table.LastToken())
		}
		value := compiler.reserve(1, at)
		if last && multipleResults(field.Value) {
			compiler.expression(field.Value, value, -1)
			if keyRegister < 0 {
				compiler.operation(bytecode.SetListAll, destination, value, 1, stored)
			} else {
				// the items that wait are stored with the values, which follow them.
				compiler.operation(bytecode.SetListAll, destination, keyRegister+1, 0, stored)
			}
			pending = 0
			continue
		}
		compiler.expressionAt(field.Value, value, 1, stored)
		if pending++; pending == listBatch {
			compiler.operation(bytecode.SetList, destination, keyRegister+1, pending, stored)
			pending = 0
		}
	}
	if pending != 0 {
		compiler.operation(bytecode.SetList, destination, keyRegister+1, pending, placed(at, table.LastToken()))
	}
}

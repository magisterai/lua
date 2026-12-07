package compiler

import (
	"math"

	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

// Arithmetic applies an arithmetic or bitwise instruction to numeric constants, and reports
// whether it could: the runtime supplies its own, so that a result computed here is the result
// the instruction would have had. the right operand of a unary instruction is not looked at.
type Arithmetic func(operation bytecode.Operation, left, right bytecode.Constant) (bytecode.Constant, bool)

// fold replaces an operator applied to numeric constants by its result, as the reference does
// while it compiles: an error about a value then says what the reference says of it, and the
// program is shorter. the literal it returns stands where the expression stood.
func (compiler *functionCompiler) fold(expression syntax.Expression) syntax.Expression {
	var constant bytecode.Constant
	var folded bool
	switch expression := expression.(type) {
	case *syntax.Name:
		constant, folded = compiler.fixed(expression.Text)
	case *syntax.Unary, *syntax.Binary:
		constant, folded = compiler.numeral(expression)
	}
	if !folded {
		return expression
	}
	literal := &syntax.Literal{ExpressionNode: syntax.ExpressionNode{
		At: expression.Position(), Last: expression.LastToken(), Next: expression.NextToken(),
	}}
	switch constant.Kind {
	case bytecode.NilLiteral:
	case bytecode.BooleanLiteral:
		literal.Kind, literal.Boolean = syntax.BooleanLiteral, constant.Payload != 0
	case bytecode.IntegerLiteral:
		literal.Kind, literal.Integer = syntax.IntegerLiteral, int64(constant.Payload)
	case bytecode.FloatLiteral:
		literal.Kind, literal.Float = syntax.FloatLiteral, math.Float64frombits(constant.Payload)
	default:
		literal.Kind, literal.Text = syntax.StringLiteral, constant.Text
	}
	return literal
}

// fixed is the value of a name that is a compile-time constant where it is written, in this
// function or one around it. it resolves the name as declared does and changes nothing: a name
// is looked at here before it is known whether anything will read it.
func (compiler *functionCompiler) fixed(name string) (bytecode.Constant, bool) {
	values := compiler.source.fixed
	if len(values) == 0 {
		return bytecode.Constant{}, false
	}
	for ; compiler != nil; compiler = compiler.parent {
		for position := len(compiler.locals) - 1; position >= 0; position-- {
			local := &compiler.locals[position]
			if local.name == name {
				// any other declaration of the name, a global one too, hides a constant.
				if local.fixed == 0 {
					return bytecode.Constant{}, false
				}
				return values[local.fixed-1], true
			}
		}
		if _, captured := compiler.captureNames[name]; captured {
			break
		}
	}
	return bytecode.Constant{}, false
}

// numeral is the number an expression is known to be while compiling: a numeric literal, or an
// arithmetic or bitwise operator applied to such. not of a constant is known too, and is the
// one result that is not a number. an expression found not to be one is remembered, so that a
// long chain is looked through once and not once for each of its links.
func (compiler *functionCompiler) numeral(expression syntax.Expression) (bytecode.Constant, bool) {
	switch expression := expression.(type) {
	case *syntax.Parenthesized:
		return compiler.numeral(expression.Value)
	case *syntax.Literal:
		if expression.Kind == syntax.IntegerLiteral || expression.Kind == syntax.FloatLiteral {
			return literalConstant(expression), true
		}
		return bytecode.Constant{}, false
	case *syntax.Name:
		constant, known := compiler.fixed(expression.Text)
		return constant, known && (constant.Kind == bytecode.IntegerLiteral || constant.Kind == bytecode.FloatLiteral)
	case *syntax.Unary, *syntax.Binary:
	default:
		return bytecode.Constant{}, false
	}
	if _, known := compiler.unfolded[expression]; known || compiler.source.arithmetic == nil {
		return bytecode.Constant{}, false
	}
	// a chain of operators is as deep here as it is for the instructions it would become.
	compiler.depth++
	if compiler.depth > maximumExpressionDepth {
		compiler.fail(expression.Position(), "chunk has too many syntax levels")
	}
	constant, folded := compiler.computed(expression)
	compiler.depth--
	if folded {
		return constant, true
	}
	// an operator on two names or literals is seen through at a glance, and is not remembered.
	if chained(expression) {
		if compiler.unfolded == nil {
			compiler.unfolded = make(map[syntax.Expression]struct{})
		}
		compiler.unfolded[expression] = struct{}{}
	}
	return bytecode.Constant{}, false
}

// chained reports whether an operand of an operator is itself an operator.
func chained(expression syntax.Expression) bool {
	operator := func(operand syntax.Expression) bool {
		for {
			switch inner := operand.(type) {
			case *syntax.Parenthesized:
				operand = inner.Value
				continue
			case *syntax.Unary, *syntax.Binary:
				return true
			}
			return false
		}
	}
	switch expression := expression.(type) {
	case *syntax.Unary:
		return operator(expression.Operand)
	case *syntax.Binary:
		return operator(expression.Left) || operator(expression.Right)
	}
	return false
}

func (compiler *functionCompiler) computed(expression syntax.Expression) (bytecode.Constant, bool) {
	var operator syntax.Operator
	var left, right bytecode.Constant
	switch expression := expression.(type) {
	case *syntax.Unary:
		operator = expression.Operator
		if operator == syntax.Not {
			return compiler.notOf(expression.Operand)
		}
		if operator != syntax.Negate && operator != syntax.BitNot {
			return bytecode.Constant{}, false
		}
		operand, known := compiler.numeral(expression.Operand)
		if !known {
			return bytecode.Constant{}, false
		}
		left = operand
	case *syntax.Binary:
		operator = expression.Operator
		switch operator {
		case syntax.Add, syntax.Subtract, syntax.Multiply, syntax.Divide, syntax.FloorDivide, syntax.Modulo,
			syntax.Power, syntax.BitAnd, syntax.BitOr, syntax.BitXor, syntax.ShiftLeft, syntax.ShiftRight:
		default:
			return bytecode.Constant{}, false
		}
		var known bool
		if left, known = compiler.numeral(expression.Left); !known {
			return bytecode.Constant{}, false
		}
		if right, known = compiler.numeral(expression.Right); !known {
			return bytecode.Constant{}, false
		}
		// a division by zero is left for the program to make: it is an error for integers.
		if operator == syntax.Divide || operator == syntax.FloorDivide || operator == syntax.Modulo {
			if zero(right) {
				return bytecode.Constant{}, false
			}
		}
	}
	result, computed := compiler.source.arithmetic(operations[operator], left, right)
	if !computed {
		return bytecode.Constant{}, false
	}
	if result.Kind == bytecode.FloatLiteral {
		// a float zero has a sign that a constant must not lose, and nan is not a constant.
		if number := math.Float64frombits(result.Payload); number == 0 || number != number {
			return bytecode.Constant{}, false
		}
	}
	return result, true
}

func zero(constant bytecode.Constant) bool {
	if constant.Kind == bytecode.IntegerLiteral {
		return constant.Payload == 0
	}
	return math.Float64frombits(constant.Payload) == 0
}

// notOf is not applied to a constant: true for nil and false, and false for any other.
func (compiler *functionCompiler) notOf(operand syntax.Expression) (bytecode.Constant, bool) {
	for {
		parenthesized, ok := operand.(*syntax.Parenthesized)
		if !ok {
			break
		}
		operand = parenthesized.Value
	}
	literal, ok := compiler.fold(operand).(*syntax.Literal)
	if !ok {
		return bytecode.Constant{}, false
	}
	falsy := literal.Kind == syntax.NilLiteral || literal.Kind == syntax.BooleanLiteral && !literal.Boolean
	return bytecode.Boolean(falsy), true
}

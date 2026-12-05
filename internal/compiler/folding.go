package compiler

import (
	"math"

	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

// Arithmetic applies an arithmetic or bitwise instruction to numeric constants, and reports
// whether it could: the runtime supplies its own, so that a result computed here is the result
// the instruction would have had. the right operand of a unary instruction is not looked at.
type Arithmetic func(operation bytecode.Operation, left, right bytecode.Constant) (bytecode.Constant, bool)

// fold replaces an operator applied to numeric constants by its result, as the reference does
// while it compiles: an error about a value then says what the reference says of it, and the
// program is shorter. the literal it returns stands where the expression stood.
func (compiler *functionCompiler) fold(expression syntax.Expression) syntax.Expression {
	switch expression.(type) {
	case *syntax.Unary, *syntax.Binary:
	default:
		return expression
	}
	constant, folded := compiler.numeral(expression)
	if !folded {
		return expression
	}
	literal := &syntax.Literal{ExpressionNode: syntax.ExpressionNode{
		At: expression.Position(), Last: expression.LastToken(), Next: expression.NextToken(),
	}}
	switch constant.Kind {
	case bytecode.BooleanLiteral:
		literal.Kind, literal.Boolean = syntax.BooleanLiteral, constant.Payload != 0
	case bytecode.IntegerLiteral:
		literal.Kind, literal.Integer = syntax.IntegerLiteral, int64(constant.Payload)
	default:
		literal.Kind, literal.Float = syntax.FloatLiteral, math.Float64frombits(constant.Payload)
	}
	return literal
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
	if compiler.unfolded == nil {
		compiler.unfolded = make(map[syntax.Expression]struct{})
	}
	compiler.unfolded[expression] = struct{}{}
	return bytecode.Constant{}, false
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

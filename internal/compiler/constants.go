package compiler

import (
	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

func (compiler *functionCompiler) beginLoop() *loopCompilation {
	loop := &loopCompilation{registerBase: compiler.next, first: compiler.next}
	compiler.loops = append(compiler.loops, loop)
	return loop
}

// Small constant operands use their pool index directly. Larger pools fall back to a register.
func (compiler *functionCompiler) smallConstant(expression syntax.Expression) (int, bool) {
	if parenthesized, ok := expression.(*syntax.Parenthesized); ok {
		return compiler.smallConstant(parenthesized.Value)
	}
	if literal, ok := compiler.fold(expression).(*syntax.Literal); ok {
		index := compiler.constantIndex(literalConstant(literal), literal.Position())
		return index, index < 256
	}
	return 0, false
}

func (compiler *functionCompiler) smallText(text string, at syntax.Position) (int, bool) {
	index := compiler.constantIndex(bytecode.TextConstant(text), at)
	return index, index < 256
}

package compiler

import (
	"fmt"

	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

// a label records how many declarations and registers are in scope where it stands. a label
// followed only by other labels to the end of its block stands outside the block's declarations.
type labelBinding struct {
	name     string
	target   int
	locals   int
	register int
	line     int
}

// a goto whose label has not been seen yet holds two instruction slots: one to close the scopes
// it leaves, if it turns out to leave any, and one to jump. locals shrinks as the blocks around
// the goto end; original keeps the count at the goto itself.
type pendingGoto struct {
	name     string
	position int
	locals   int
	original int
	closing  int
	at       syntax.Position
}

func (compiler *functionCompiler) body(statements []syntax.Statement) {
	compiler.scopedBody(statements, false)
}

// scopedBody compiles one block's statements. untilFollows marks a repeat body, whose
// declarations stay in scope for the condition after it.
func (compiler *functionCompiler) scopedBody(statements []syntax.Statement, untilFollows bool) {
	firstLabel, firstGoto := len(compiler.labels), len(compiler.gotos)
	locals, register := len(compiler.locals), compiler.next
	for index, statement := range statements {
		label, isLabel := statement.(*syntax.Label)
		if !isLabel {
			compiler.statement(statement)
			continue
		}
		binding := labelBinding{
			name: label.Name, target: len(compiler.routine.Instructions), locals: len(compiler.locals),
			register: compiler.next, line: int(label.Position().Line),
		}
		trailing := !untilFollows
		for _, following := range statements[index+1:] {
			if _, void := following.(*syntax.Label); !void {
				trailing = false
			}
		}
		if trailing {
			binding.locals, binding.register = locals, register
		}
		compiler.label(binding, firstGoto, label.Position())
	}
	compiler.labels = compiler.labels[:firstLabel]
	for index := firstGoto; index < len(compiler.gotos); index++ {
		compiler.gotos[index].locals = min(compiler.gotos[index].locals, locals)
	}
}

func (compiler *functionCompiler) label(binding labelBinding, firstGoto int, at syntax.Position) {
	for _, existing := range compiler.labels {
		if existing.name == binding.name {
			compiler.fail(at, fmt.Sprintf("label '%s' already defined on line %d", binding.name, existing.line))
		}
	}
	compiler.labels = append(compiler.labels, binding)
	remaining := compiler.gotos[:firstGoto]
	for _, pending := range compiler.gotos[firstGoto:] {
		if pending.name != binding.name {
			remaining = append(remaining, pending)
			continue
		}
		if pending.locals < binding.locals {
			compiler.fail(pending.at, fmt.Sprintf("<goto %s> at line %d jumps into the scope of '%s'",
				pending.name, pending.at.Line, compiler.locals[pending.locals].name))
		}
		instructions := compiler.routine.Instructions
		switch {
		case binding.register >= 256:
			compiler.patch(pending.position, binding.target)
		case pending.closing >= binding.register:
			instructions[pending.position] = bytecode.Encode(bytecode.CloseScope, uint8(binding.register), 0, 0)
			compiler.patch(pending.position+1, binding.target)
		case pending.original > binding.locals:
			instructions[pending.position] = bytecode.Encode(bytecode.CloseUpvalues, uint8(binding.register), 0, 0)
			compiler.patch(pending.position+1, binding.target)
		default:
			compiler.patch(pending.position, binding.target)
		}
		compiler.maximum = max(compiler.maximum, min(binding.register+1, 256))
	}
	compiler.gotos = remaining
}

func (compiler *functionCompiler) jump(statement *syntax.Goto) {
	at := statement.Position()
	for position := len(compiler.labels) - 1; position >= 0; position-- {
		label := compiler.labels[position]
		if label.name != statement.Label {
			continue
		}
		if len(compiler.locals) > label.locals {
			compiler.leave(label.register, at)
		}
		compiler.patch(compiler.emit(bytecode.EncodeJump(0), at), label.target)
		return
	}
	position := compiler.emit(bytecode.EncodeJump(0), at)
	compiler.emit(bytecode.EncodeJump(0), at)
	compiler.gotos = append(compiler.gotos, pendingGoto{
		name: statement.Label, position: position, locals: len(compiler.locals), original: len(compiler.locals),
		closing: compiler.highestClosing(), at: at,
	})
}

func (compiler *functionCompiler) requireLabels() {
	if len(compiler.gotos) != 0 {
		pending := compiler.gotos[0]
		compiler.fail(pending.at, fmt.Sprintf("no visible label '%s' for <goto> at line %d", pending.name, pending.at.Line))
	}
}

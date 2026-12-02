package compiler

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

// a table target's key is a register, or a constant pool index when constantKey is set.
type assignmentTarget struct {
	binding     variableBinding
	table       int
	key         int
	isTable     bool
	constantKey bool
}

func (compiler *functionCompiler) target(expression syntax.Expression) assignmentTarget {
	at := expression.Position()
	if name, ok := expression.(*syntax.Name); ok {
		if binding, found := compiler.lookup(name.Text, false); found {
			compiler.requireAssignable(name, binding)
			return assignmentTarget{binding: binding}
		}
		table := compiler.reserve(1, at)
		environment, _ := compiler.lookup("_ENV", false)
		compiler.read(environment, table, at)
		if key, constant := compiler.smallText(name.Text, at); constant {
			return assignmentTarget{table: table, key: key, isTable: true, constantKey: true}
		}
		key := compiler.reserve(1, at)
		compiler.constant(key, bytecode.TextConstant(name.Text), at)
		return assignmentTarget{table: table, key: key, isTable: true}
	}
	index := expression.(*syntax.Index)
	table := compiler.reserve(1, at)
	compiler.expression(index.Table, table, 1)
	if key, constant := compiler.smallConstant(index.Key); constant {
		return assignmentTarget{table: table, key: key, isTable: true, constantKey: true}
	}
	key := compiler.reserve(1, at)
	compiler.expression(index.Key, key, 1)
	return assignmentTarget{table: table, key: key, isTable: true}
}

func (compiler *functionCompiler) statement(statement syntax.Statement) {
	at := statement.Position()
	switch statement := statement.(type) {
	case *syntax.Local:
		first := compiler.reserve(len(statement.Names), at)
		end := compiler.next
		declare := func() {
			for index, name := range statement.Names {
				compiler.locals = append(compiler.locals, localBinding{name: name, register: first + index})
			}
		}
		if statement.Recursive {
			declare()
		}
		compiler.values(statement.Values, first, len(statement.Names), at)
		if !statement.Recursive {
			declare()
		}
		compiler.next = end
	case *syntax.Assignment:
		saved := compiler.next
		// A single local can receive the completed expression directly. Other assignments
		// must preserve all addresses and values until the simultaneous write phase.
		if len(statement.Targets) == 1 && len(statement.Values) == 1 {
			if name, ok := statement.Targets[0].(*syntax.Name); ok {
				if binding, found := compiler.lookup(name.Text, false); found && !binding.upvalue {
					compiler.requireAssignable(name, binding)
					compiler.expression(statement.Values[0], binding.index, 1)
					compiler.next = saved
					return
				}
			}
		}
		targets := make([]assignmentTarget, len(statement.Targets))
		for index, target := range statement.Targets {
			targets[index] = compiler.target(target)
		}
		first := compiler.reserve(len(targets), at)
		compiler.values(statement.Values, first, len(targets), at)
		for index := len(targets) - 1; index >= 0; index-- {
			target := targets[index]
			if target.constantKey {
				compiler.operation(bytecode.SetTableConstant, target.table, target.key, first+index, at)
			} else if target.isTable {
				compiler.operation(bytecode.SetTable, target.table, target.key, first+index, at)
			} else if target.binding.upvalue {
				compiler.operation(bytecode.SetUpvalue, first+index, target.binding.index, 0, at)
			} else {
				compiler.move(target.binding.index, first+index, at)
			}
		}
		compiler.next = saved
	case *syntax.CallStatement:
		saved := compiler.next
		compiler.expression(statement.Call, compiler.reserve(1, at), 0)
		compiler.next = saved
	case *syntax.Return:
		compiler.returnValues(statement)
	case *syntax.Block:
		compiler.block(statement.Body, at)
	case *syntax.If:
		compiler.conditional(statement)
	case *syntax.While:
		compiler.whileLoop(statement)
	case *syntax.Repeat:
		compiler.repeatLoop(statement)
	case *syntax.NumericFor:
		compiler.numericFor(statement)
	case *syntax.GenericFor:
		compiler.genericFor(statement)
	case *syntax.Break:
		if len(compiler.loops) == 0 {
			compiler.fail(at, "break outside a loop")
		}
		loop := compiler.loops[len(compiler.loops)-1]
		if loop.first < 256 {
			compiler.operation(bytecode.CloseUpvalues, loop.first, 0, 0, at)
			compiler.maximum = max(compiler.maximum, loop.first+1)
		}
		loop.jumps = append(loop.jumps, compiler.emit(bytecode.EncodeJump(0), at))
	default:
		panic("unhandled statement")
	}
}

func (compiler *functionCompiler) conditional(statement *syntax.If) {
	at := statement.Position()
	var exits []int
	for _, branch := range statement.Branches {
		saved := compiler.next
		jump := compiler.branch(branch.Condition, false)
		compiler.next = saved
		compiler.block(branch.Body, at)
		exits = append(exits, compiler.emit(bytecode.EncodeJump(0), at))
		compiler.patch(jump, len(compiler.routine.Instructions))
	}
	compiler.block(statement.Else, at)
	for _, exit := range exits {
		compiler.patch(exit, len(compiler.routine.Instructions))
	}
}

func (compiler *functionCompiler) whileLoop(statement *syntax.While) {
	loop := compiler.beginLoop()
	at := statement.Position()
	entry := compiler.emit(bytecode.EncodeJump(0), at)
	start := len(compiler.routine.Instructions)
	compiler.block(statement.Body, at)
	compiler.patch(entry, len(compiler.routine.Instructions))
	saved := compiler.next
	back := compiler.branch(statement.Condition, true)
	compiler.next = saved
	compiler.patch(back, start)
	compiler.endLoop(loop)
}

func (compiler *functionCompiler) repeatLoop(statement *syntax.Repeat) {
	loop := compiler.beginLoop()
	at := statement.Position()
	start, saved, firstLocal := len(compiler.routine.Instructions), compiler.next, len(compiler.locals)
	compiler.body(statement.Body)
	condition := compiler.reserve(1, at)
	compiler.expression(statement.Condition, condition, 1)
	compiler.endScope(firstLocal, saved, at)
	back := compiler.emit(bytecode.EncodeConditionalJump(uint8(condition), 0), at)
	compiler.patch(back, start)
	compiler.endLoop(loop)
}

func (compiler *functionCompiler) endLoop(loop *loopCompilation) {
	for _, jump := range loop.jumps {
		compiler.patch(jump, len(compiler.routine.Instructions))
	}
	compiler.loops = compiler.loops[:len(compiler.loops)-1]
	compiler.next = loop.registerBase
}

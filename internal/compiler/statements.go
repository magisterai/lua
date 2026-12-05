package compiler

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

// a table target's key is a register, or a constant pool index when constantKey is set.
//
// the reference reads what an assignment stores into as late as it can. a local that is the
// table or the key is read where it lives when the store is made, so a value that assigns to
// the local decides where the store goes. read is a variable whose value is the table and which
// is likewise read only once the values have been computed: the environment of a global, or an
// upvalue indexed by a constant name. global is then the name to load as the key, when the key
// is a register.
type assignmentTarget struct {
	binding     variableBinding
	table       int
	key         int
	isTable     bool
	constantKey bool
	read        *variableBinding
	global      string
}

func (compiler *functionCompiler) target(expression syntax.Expression) assignmentTarget {
	at := expression.Position()
	if name, ok := expression.(*syntax.Name); ok {
		found := compiler.declared(name.Text, false)
		if found.kind == nameLocal {
			compiler.requireAssignable(name, found.binding)
			return assignmentTarget{binding: found.binding}
		}
		compiler.requireAssignable(name, variableBinding{constant: compiler.globalConstant(name.Text, found, at)})
		environment := compiler.environment(name.Text, at)
		result := assignmentTarget{table: compiler.reserve(1, at), isTable: true, read: &environment, global: name.Text}
		if key, constant := compiler.smallText(name.Text, at); constant {
			result.key, result.constantKey = key, true
		} else {
			result.key = compiler.reserve(1, at)
		}
		return result
	}
	index := expression.(*syntax.Index)
	result := assignmentTarget{isTable: true}
	if register, local := compiler.localRegister(index.Table); local {
		result.table = register
	} else {
		result.table = compiler.reserve(1, at)
		if binding, late := compiler.namedUpvalue(index); late {
			result.read = &binding
		} else {
			compiler.expression(index.Table, result.table, 1)
		}
	}
	if key, constant := compiler.smallConstant(index.Key); constant {
		result.key, result.constantKey = key, true
	} else {
		result.key = compiler.operand(index.Key)
	}
	return result
}

// namedUpvalue reports whether an index is an upvalue indexed by a constant name, and which.
func (compiler *functionCompiler) namedUpvalue(index *syntax.Index) (variableBinding, bool) {
	name, named := index.Table.(*syntax.Name)
	key, literal := index.Key.(*syntax.Literal)
	if !named || !literal || key.Kind != syntax.StringLiteral {
		return variableBinding{}, false
	}
	binding, found := compiler.lookup(name.Text, false)
	return binding, found && binding.upvalue
}

// separate keeps a store from reading a variable that a later target of the same assignment
// assigns: in t[i], t = 1, 2 the first target is the table t was. the variable is copied before
// any value is computed and the earlier targets read the copy, as in the reference.
func (compiler *functionCompiler) separate(targets []assignmentTarget, expressions []syntax.Expression) {
	for later := 1; later < len(targets); later++ {
		if targets[later].isTable {
			continue
		}
		assigned, copied := targets[later].binding, -1
		copyOnce := func() int {
			if copied < 0 {
				at := expressions[later].Position()
				copied = compiler.reserve(1, at)
				compiler.read(assigned, copied, at)
			}
			return copied
		}
		for earlier := 0; earlier < later; earlier++ {
			target := &targets[earlier]
			switch {
			case !target.isTable:
			case target.read != nil:
				if target.read.upvalue == assigned.upvalue && target.read.index == assigned.index {
					target.table, target.read = copyOnce(), nil
				}
			case !assigned.upvalue:
				if target.table == assigned.index {
					target.table = copyOnce()
				}
				if !target.constantKey && target.key == assigned.index {
					target.key = copyOnce()
				}
			}
		}
	}
}

func (compiler *functionCompiler) statement(statement syntax.Statement) {
	at := statement.Position()
	switch statement := statement.(type) {
	case *syntax.Local:
		compiler.local(statement)
	case *syntax.Global:
		compiler.global(statement)
	case *syntax.Goto:
		compiler.jump(statement)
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
		compiler.separate(targets, statement.Targets)
		first := compiler.reserve(len(targets), at)
		compiler.values(statement.Values, first, len(targets), at)
		for index := len(targets) - 1; index >= 0; index-- {
			target := targets[index]
			if target.read != nil {
				compiler.read(*target.read, target.table, at)
			}
			if target.global != "" && !target.constantKey {
				compiler.constant(target.key, bytecode.TextConstant(target.global), at)
			}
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
			compiler.fail(at, "break outside loop near 'break'")
		}
		loop := compiler.loops[len(compiler.loops)-1]
		compiler.leave(loop.first, at)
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
		jumps := compiler.branch(branch.Condition, false)
		compiler.next = saved
		compiler.block(branch.Body, at)
		exits = append(exits, compiler.emit(bytecode.EncodeJump(0), at))
		for _, jump := range jumps {
			compiler.patch(jump, len(compiler.routine.Instructions))
		}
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
	for _, back := range compiler.branch(statement.Condition, true) {
		compiler.patch(back, start)
	}
	compiler.next = saved
	compiler.endLoop(loop)
}

func (compiler *functionCompiler) repeatLoop(statement *syntax.Repeat) {
	loop := compiler.beginLoop()
	at := statement.Position()
	start, saved, firstLocal := len(compiler.routine.Instructions), compiler.next, len(compiler.locals)
	compiler.scopedBody(statement.Body, true)
	condition := compiler.reserve(1, at)
	compiler.expression(statement.Condition, condition, 1)
	compiler.endScope(firstLocal, saved, at)
	back := compiler.emit(bytecode.EncodeBranch(bytecode.JumpIfFalse, uint8(condition), 0), at)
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

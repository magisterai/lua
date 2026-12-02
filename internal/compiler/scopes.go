package compiler

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

func (compiler *functionCompiler) lookup(name string, capturing bool) (variableBinding, bool) {
	for position := len(compiler.locals) - 1; position >= 0; position-- {
		local := &compiler.locals[position]
		if local.name == name {
			local.captured = local.captured || capturing
			return variableBinding{index: local.register, constant: local.constant}, true
		}
	}
	if index, found := compiler.captureNames[name]; found {
		return variableBinding{index: index, upvalue: true, constant: compiler.captureConstants[index]}, true
	}
	if compiler.parent == nil {
		return variableBinding{}, false
	}
	parent, found := compiler.parent.lookup(name, true)
	if !found {
		return variableBinding{}, false
	}
	index := len(compiler.routine.Captures)
	if index >= 256 {
		compiler.fail(syntax.Position{Line: 1, Column: 1}, "function exceeds 256 captured variables")
	}
	compiler.routine.Captures = append(compiler.routine.Captures, bytecode.Capture{
		Local: !parent.upvalue, Index: parent.index,
	})
	compiler.captureNames[name] = index
	compiler.captureConstants = append(compiler.captureConstants, parent.constant)
	return variableBinding{index: index, upvalue: true, constant: parent.constant}, true
}

func (compiler *functionCompiler) read(binding variableBinding, destination int, at syntax.Position) {
	if binding.upvalue {
		compiler.operation(bytecode.GetUpvalue, destination, binding.index, 0, at)
	} else {
		compiler.move(destination, binding.index, at)
	}
}

func (compiler *functionCompiler) name(name string, destination int, at syntax.Position) {
	if binding, found := compiler.lookup(name, false); found {
		compiler.read(binding, destination, at)
		return
	}
	environment, found := compiler.lookup("_ENV", false)
	if !found {
		compiler.fail(at, "missing lexical environment")
	}
	table := compiler.reserve(1, at)
	compiler.read(environment, table, at)
	if key, constant := compiler.smallText(name, at); constant {
		compiler.operation(bytecode.GetTableConstant, destination, table, key, at)
		return
	}
	key := compiler.reserve(1, at)
	compiler.constant(key, bytecode.TextConstant(name), at)
	compiler.operation(bytecode.GetTable, destination, table, key, at)
}

func (compiler *functionCompiler) localDestination(register int) bool {
	return len(compiler.locals) != 0 && register <= compiler.locals[len(compiler.locals)-1].register
}

func (compiler *functionCompiler) endScope(firstLocal, firstRegister int, at syntax.Position) {
	for _, local := range compiler.locals[firstLocal:] {
		if local.captured {
			compiler.operation(bytecode.CloseUpvalues, firstRegister, 0, 0, at)
			break
		}
	}
	compiler.locals = compiler.locals[:firstLocal]
	compiler.next = firstRegister
}

func (compiler *functionCompiler) block(body []syntax.Statement, at syntax.Position) {
	firstLocal, firstRegister := len(compiler.locals), compiler.next
	compiler.body(body)
	compiler.endScope(firstLocal, firstRegister, at)
}

func (compiler *functionCompiler) body(body []syntax.Statement) {
	for _, statement := range body {
		compiler.statement(statement)
	}
}

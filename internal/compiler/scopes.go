package compiler

import (
	"strconv"

	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

type nameKind uint8

const (
	nameFree nameKind = iota
	nameLocal
	nameGlobal
	nameConstant
)

// declaration is what the scopes in context say about a name. a name with no declaration of its
// own is global by default, unless a "global *" covers it (collective) or some other global
// declaration is in scope (strict), which makes it an error.
type declaration struct {
	kind               nameKind
	binding            variableBinding
	constant           bool
	collective         bool
	collectiveConstant bool
	strict             bool
	// fixed says which compile-time constant a name is, as a binding does.
	fixed int32
}

func (compiler *functionCompiler) declared(name string, capturing bool) declaration {
	var result declaration
	for position := len(compiler.locals) - 1; position >= 0; position-- {
		local := &compiler.locals[position]
		switch {
		case local.global && local.name == "*":
			if !result.collective {
				result.collective, result.collectiveConstant = true, local.constant
			}
		case local.global:
			result.strict = true
			if local.name == name {
				result.kind, result.constant = nameGlobal, local.constant
				return result
			}
		case local.name == name && local.fixed != 0:
			result.kind, result.fixed = nameConstant, local.fixed
			return result
		case local.name == name:
			if local.virtual {
				panic(&varargRetry{function: compiler})
			}
			local.captured = local.captured || capturing
			result.kind = nameLocal
			result.binding = variableBinding{index: local.register, constant: local.constant}
			return result
		}
	}
	if index, found := compiler.captureNames[name]; found {
		result.kind = nameLocal
		result.binding = variableBinding{index: index, upvalue: true, constant: compiler.captureConstants[index]}
		return result
	}
	if compiler.parent == nil {
		return result
	}
	outer := compiler.parent.declared(name, true)
	switch outer.kind {
	case nameLocal:
		index := len(compiler.routine.Captures)
		if index >= maximumUpvalues {
			compiler.fail(syntax.Position{Line: int32(max(compiler.routine.LineDefined, 1)), Column: 1},
				"too many upvalues (limit is "+strconv.Itoa(maximumUpvalues)+") in "+compiler.where())
		}
		compiler.routine.Captures = append(compiler.routine.Captures, bytecode.Capture{
			Local: !outer.binding.upvalue, Index: outer.binding.index, Name: name,
		})
		compiler.captureNames[name] = index
		compiler.captureConstants = append(compiler.captureConstants, outer.binding.constant)
		result.kind = nameLocal
		result.binding = variableBinding{index: index, upvalue: true, constant: outer.binding.constant}
		return result
	case nameGlobal:
		result.kind, result.constant = nameGlobal, outer.constant
		return result
	case nameConstant:
		// a constant is the same constant in a function within, which captures nothing for it.
		result.kind, result.fixed = nameConstant, outer.fixed
		return result
	}
	if !result.collective {
		result.collective, result.collectiveConstant = outer.collective, outer.collectiveConstant
	}
	result.strict = result.strict || outer.strict
	return result
}

func (compiler *functionCompiler) lookup(name string, capturing bool) (variableBinding, bool) {
	found := compiler.declared(name, capturing)
	return found.binding, found.kind == nameLocal
}

// globalConstant checks that a name which is not a local may be used as a global, and reports
// whether its declaration makes it read-only.
func (compiler *functionCompiler) globalConstant(name string, found declaration, at syntax.Position) bool {
	switch {
	case found.kind == nameGlobal:
		return found.constant
	case found.collective:
		return found.collectiveConstant
	case found.strict:
		compiler.fail(at, "variable '"+name+"' not declared")
	}
	return false
}

func (compiler *functionCompiler) read(binding variableBinding, destination int, at syntax.Position) {
	if binding.upvalue {
		compiler.operation(bytecode.GetUpvalue, destination, binding.index, 0, at)
	} else {
		compiler.move(destination, binding.index, at)
	}
}

// environment is where the global called name is found: the variable _ENV, which a global
// declaration can put out of reach.
func (compiler *functionCompiler) environment(name string, at syntax.Position) variableBinding {
	environment, found := compiler.lookup("_ENV", false)
	if !found {
		compiler.fail(at, "_ENV is global when accessing variable '"+name+"'")
	}
	return environment
}

func (compiler *functionCompiler) name(name string, destination int, at syntax.Position) {
	found := compiler.declared(name, false)
	switch found.kind {
	case nameLocal:
		compiler.read(found.binding, destination, at)
		return
	case nameConstant:
		compiler.constant(destination, compiler.source.fixed[found.fixed-1], at)
		return
	}
	compiler.globalConstant(name, found, at)
	table := compiler.reserve(1, at)
	compiler.read(compiler.environment(name, at), table, at)
	if key, constant := compiler.smallText(name, at); constant {
		compiler.operation(bytecode.GetTableConstant, destination, table, key, at)
		return
	}
	key := compiler.reserve(1, at)
	compiler.constant(key, bytecode.TextConstant(name), at)
	compiler.operation(bytecode.GetTable, destination, table, key, at)
}

// localDestination reports whether a register belongs to a declared local. global declarations
// sit in the same list and own no register.
func (compiler *functionCompiler) localDestination(register int) bool {
	for position := len(compiler.locals) - 1; position >= 0; position-- {
		if local := &compiler.locals[position]; !local.global && local.fixed == 0 {
			return register <= local.register
		}
	}
	return false
}

// highestClosing is the register of the innermost to-be-closed variable in scope, or -1.
func (compiler *functionCompiler) highestClosing() int {
	for position := len(compiler.locals) - 1; position >= 0; position-- {
		if compiler.locals[position].closing {
			return compiler.locals[position].register
		}
	}
	return -1
}

// leave emits what a jump out of the scopes at and above a register needs: pending close
// handlers run if a to-be-closed variable is among them, and captured locals are closed.
func (compiler *functionCompiler) leave(register int, at syntax.Position) {
	if register >= 256 {
		return
	}
	operation := bytecode.CloseUpvalues
	if compiler.highestClosing() >= register {
		operation = bytecode.CloseScope
	}
	compiler.operation(operation, register, 0, 0, at)
	compiler.maximum = max(compiler.maximum, register+1)
}

func (compiler *functionCompiler) endScope(firstLocal, firstRegister int, at syntax.Position) {
	closing, captured := false, false
	for _, local := range compiler.locals[firstLocal:] {
		closing, captured = closing || local.closing, captured || local.captured
	}
	if closing {
		compiler.operation(bytecode.CloseScope, firstRegister, 0, 0, at)
	} else if captured {
		compiler.operation(bytecode.CloseUpvalues, firstRegister, 0, 0, at)
	}
	compiler.release(firstLocal)
	compiler.next = firstRegister
}

// the reference's limit on the variables a function captures.
const maximumUpvalues = 255

// declare brings a local or a global declaration into scope from the next instruction on.
func (compiler *functionCompiler) declare(binding localBinding) {
	binding.start = len(compiler.routine.Instructions)
	compiler.locals = append(compiler.locals, binding)
}

// release ends the scope of the declarations from firstLocal on, recording each local's range
// for error messages.
func (compiler *functionCompiler) release(firstLocal int) {
	end := uint32(len(compiler.routine.Instructions))
	for _, local := range compiler.locals[firstLocal:] {
		if !local.global && local.fixed == 0 && local.register < 256 {
			compiler.routine.Locals = append(compiler.routine.Locals, bytecode.LocalVariable{
				Name: local.name, Register: uint8(local.register), Start: uint32(local.start), End: end,
			})
		}
	}
	compiler.locals = compiler.locals[:firstLocal]
}

func (compiler *functionCompiler) block(body []syntax.Statement, at syntax.Position) {
	firstLocal, firstRegister := len(compiler.locals), compiler.next
	compiler.body(body)
	compiler.endScope(firstLocal, firstRegister, at)
}

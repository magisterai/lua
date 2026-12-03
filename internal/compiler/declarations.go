package compiler

import (
	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

func attribute(attributes []string, index int) string {
	if index < len(attributes) {
		return attributes[index]
	}
	return ""
}

func (compiler *functionCompiler) local(statement *syntax.Local) {
	at := statement.Position()
	first := compiler.reserve(len(statement.Names), at)
	end := compiler.next
	declare := func() {
		for index, name := range statement.Names {
			kind := attribute(statement.Attributes, index)
			compiler.locals = append(compiler.locals, localBinding{
				name: name, register: first + index, constant: kind != "", closing: kind == "close",
			})
		}
	}
	if statement.Recursive {
		declare()
	}
	compiler.values(statement.Values, first, len(statement.Names), at)
	if !statement.Recursive {
		declare()
	}
	for index, name := range statement.Names {
		if attribute(statement.Attributes, index) == "close" {
			compiler.markClose(first+index, name, at)
		}
	}
	compiler.next = end
}

func (compiler *functionCompiler) markClose(register int, name string, at syntax.Position) {
	index := compiler.constantIndex(bytecode.TextConstant(name), at)
	compiler.emit(bytecode.EncodeIndexed(bytecode.MarkClose, uint8(register), uint16(index)), at)
}

// a global declaration only changes how names are resolved, except for an initialization: that
// assigns, after checking at run time that the global is not already defined.
func (compiler *functionCompiler) global(statement *syntax.Global) {
	at := statement.Position()
	declare := func() {
		if statement.Collective {
			compiler.locals = append(compiler.locals, localBinding{
				name: "*", global: true, constant: attribute(statement.Attributes, 0) == "const",
			})
		}
		for index, name := range statement.Names {
			compiler.locals = append(compiler.locals, localBinding{
				name: name, global: true, constant: attribute(statement.Attributes, index) == "const",
			})
		}
	}
	if !statement.Initialized {
		declare()
		return
	}
	saved := compiler.next
	if _, function := statement.Values[0].(*syntax.Function); function && len(statement.Names) == 1 {
		// a global function is declared before its body so that it can refer to itself.
		compiler.locals = append(compiler.locals, localBinding{name: statement.Names[0], global: true})
		defer func() { compiler.locals = compiler.locals[:len(compiler.locals)-1]; declare() }()
	} else {
		defer declare()
	}
	first := compiler.reserve(len(statement.Names), at)
	compiler.values(statement.Values, first, len(statement.Names), at)
	table, current := compiler.reserve(1, at), compiler.reserve(1, at)
	compiler.read(compiler.environment(at), table, at)
	for index, name := range statement.Names {
		key := compiler.constantIndex(bytecode.TextConstant(name), at)
		if key < 256 {
			compiler.operation(bytecode.GetTableConstant, current, table, key, at)
		} else {
			compiler.constant(current, bytecode.TextConstant(name), at)
			compiler.operation(bytecode.GetTable, current, table, current, at)
		}
		compiler.emit(bytecode.EncodeIndexed(bytecode.RequireUndefined, uint8(current), uint16(key)), at)
		if key < 256 {
			compiler.operation(bytecode.SetTableConstant, table, key, first+index, at)
		} else {
			compiler.constant(current, bytecode.TextConstant(name), at)
			compiler.operation(bytecode.SetTable, table, current, first+index, at)
		}
	}
	compiler.next = saved
}

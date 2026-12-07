package lua

import (
	"errors"

	"github.com/magisterai/lua/internal/bytecode"
)

var ErrGlobalDefined = errors.New("global variable already defined")

// variableInfo names where the value in a register came from, in the form C Lua appends to an
// error message: " (local 'x')", or nothing when the origin is unknown. it runs only when an
// error is being reported.
func (thread *executionThread) variableInfo(frame *callFrame, register int) string {
	if frame.routine == nil || frame.instruction <= 0 {
		return ""
	}
	kind, name := frame.routine.objectName(frame.instruction-1, register, 0)
	if kind == "" {
		return ""
	}
	return " (" + kind + " '" + name + "')"
}

// objectName follows C Lua's symbolic execution: a register that holds a local in scope is that
// local; otherwise the instruction that last wrote the register says what the value is.
func (routine *loadedRoutine) objectName(position, register, depth int) (kind, name string) {
	// a chain of moves is as long as the code, and nothing useful lies that deep.
	if depth > 8 {
		return "", ""
	}
	for index := len(routine.Locals) - 1; index >= 0; index-- {
		local := &routine.Locals[index]
		if int(local.Register) == register && int(local.Start) <= position && position < int(local.End) {
			return "local", local.Name
		}
	}
	setter := routine.lastWrite(position, register)
	if setter < 0 {
		return "", ""
	}
	instruction := routine.Instructions[setter]
	switch instruction.Operation() {
	case bytecode.Move:
		if instruction.Left() < instruction.Destination() {
			return routine.objectName(setter, instruction.Left(), depth+1)
		}
	case bytecode.GetUpvalue:
		return "upvalue", routine.Captures[instruction.Left()].Name
	case bytecode.LoadConstant:
		if constant := routine.Constants[instruction.Index()]; constant.Kind == bytecode.StringLiteral {
			return "constant", constant.Text
		}
	case bytecode.GetTableConstant:
		name = "?"
		switch constant := routine.Constants[instruction.Right()]; constant.Kind {
		case bytecode.StringLiteral:
			name = constant.Text
		case bytecode.IntegerLiteral:
			// the reference has an instruction for an integer key that fits its operand, and
			// names only such a key.
			if constant.Payload <= 255 {
				name = "integer index"
			}
		}
		return routine.accessKind(setter, instruction.Left(), depth), name
	case bytecode.GetTable:
		name = "?"
		if keyKind, keyName := routine.objectName(setter, instruction.Right(), depth+1); keyKind == "constant" {
			name = keyName
		}
		// a method whose name is past the constants an instruction can address is looked up as
		// any key is, and the reference then calls it a field.
		return routine.fieldKind(setter, instruction.Left(), depth), name
	case bytecode.VarargIndex:
		name = "?"
		if keyKind, keyName := routine.objectName(setter, instruction.Left(), depth+1); keyKind == "constant" {
			name = keyName
		}
		return "field", name
	}
	return "", ""
}

// accessKind tells a method lookup from a global access from any other field access.
func (routine *loadedRoutine) accessKind(position, table, depth int) string {
	for _, lookup := range routine.MethodLookups {
		if int(lookup) == position {
			return "method"
		}
	}
	return routine.fieldKind(position, table, depth)
}

func (routine *loadedRoutine) fieldKind(position, table, depth int) string {
	kind, name := routine.objectName(position, table, depth+1)
	if name == "_ENV" && (kind == "local" || kind == "upvalue") {
		return "global"
	}
	return "field"
}

// lastWrite finds the instruction before position that last wrote a register, or -1. a write
// that a forward jump can skip is not a certain origin, so it does not count: the scan
// remembers how far such jumps reach.
func (routine *loadedRoutine) lastWrite(position, register int) int {
	setter, jumpTarget := -1, 0
	for index := 0; index < position; index++ {
		instruction := routine.Instructions[index]
		if displacement, branches := instruction.Branch(); branches {
			if target := index + 1 + displacement; target <= position && target > jumpTarget {
				jumpTarget = target
			}
		}
		if instruction.Writes(register) {
			setter = index
			if index < jumpTarget {
				setter = -1
			}
		}
	}
	return setter
}

func (state *State) definedError(name Value) error {
	return &runtimeError{
		message: "global '" + state.strings.at(name.index()).value.text + "' already defined", cause: ErrGlobalDefined,
	}
}

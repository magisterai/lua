package compiler

import (
	"errors"
	"fmt"

	"magisterai/lua/internal/bytecode"
	"magisterai/lua/internal/syntax"
)

type sourceCompilation struct {
	name     string
	routines []bytecode.Routine
}

// a localBinding is a local variable, or with global set a global declaration, which owns no
// register: its name is the declared name, or "*" for the collective form.
type localBinding struct {
	name     string
	register int
	start    int
	captured bool
	constant bool
	closing  bool
	global   bool
}

type variableBinding struct {
	index    int
	upvalue  bool
	constant bool
}

type loopCompilation struct {
	first        int
	registerBase int
	jumps        []int
}

type functionCompiler struct {
	source       *sourceCompilation
	parent       *functionCompiler
	index        int
	routine      bytecode.Routine
	locals       []localBinding
	captureNames map[string]int
	// captureConstants parallels routine.Captures: a captured loop control variable stays read-only.
	captureConstants []bool
	constants        map[bytecode.Constant]int
	next             int
	maximum          int
	loops            []*loopCompilation
	labels           []labelBinding
	gotos            []pendingGoto
	depth            int
}

var errRegisterLimit = errors.New("function exceeds 256 registers")

// Compile builds an immutable, state-independent program from the supported Lua source subset.
// Unsupported syntax produces an error rather than silently changing its meaning.
func Compile(name, source string) (program *bytecode.Program, err error) {
	body, err := syntax.Parse(source)
	if err != nil {
		var failure *syntax.Error
		if errors.As(err, &failure) {
			return nil, &bytecode.SourceError{
				Location: bytecode.SourceLocation{Source: name, Line: failure.At.Line, Column: failure.At.Column},
				Cause:    errors.New(failure.Message),
			}
		}
		return nil, err
	}
	return compileBody(name, body)
}

func compileBody(name string, body []syntax.Statement) (program *bytecode.Program, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			if sourceError, ok := failure.(*bytecode.SourceError); ok {
				program, err = nil, sourceError
			} else {
				panic(failure)
			}
		}
	}()
	compilation := &sourceCompilation{name: name}
	compiler := compilation.function(nil, nil, true)
	compiler.routine.Captures = []bytecode.Capture{{Index: 0, Name: "_ENV"}}
	compiler.captureNames["_ENV"] = 0
	compiler.captureConstants = []bool{false}
	compiler.body(body)
	compiler.finish(syntax.Position{Line: 1, Column: 1})
	return bytecode.NewProgram(compilation.routines)
}

func (compilation *sourceCompilation) function(parent *functionCompiler,
	parameters []string, variadic bool) *functionCompiler {
	compiler := &functionCompiler{
		source: compilation, parent: parent, index: len(compilation.routines),
		routine:      bytecode.Routine{Source: compilation.name, Parameters: len(parameters), Variadic: variadic},
		captureNames: make(map[string]int), constants: make(map[bytecode.Constant]int),
	}
	compilation.routines = append(compilation.routines, bytecode.Routine{})
	if len(compilation.routines) > 1<<16 {
		compiler.fail(syntax.Position{Line: 1, Column: 1}, "too many functions")
	}
	for _, name := range parameters {
		register := compiler.reserve(1, syntax.Position{Line: 1, Column: 1})
		compiler.declare(localBinding{name: name, register: register})
	}
	return compiler
}

func (compiler *functionCompiler) fail(at syntax.Position, message string) {
	panic(&bytecode.SourceError{Location: compiler.location(at), Cause: errors.New(message)})
}

func (compiler *functionCompiler) location(at syntax.Position) bytecode.SourceLocation {
	return bytecode.SourceLocation{Source: compiler.source.name, Line: at.Line, Column: at.Column}
}

func (compiler *functionCompiler) reserve(count int, at syntax.Position) int {
	first := compiler.next
	compiler.ensure(first+count, at)
	return first
}

func (compiler *functionCompiler) ensure(end int, at syntax.Position) {
	if end > 256 {
		panic(&bytecode.SourceError{Location: compiler.location(at), Cause: errRegisterLimit})
	}
	compiler.next = max(compiler.next, end)
	compiler.maximum = max(compiler.maximum, end)
}

func (compiler *functionCompiler) emit(instruction bytecode.Instruction, at syntax.Position) int {
	position := len(compiler.routine.Instructions)
	compiler.routine.Instructions = append(compiler.routine.Instructions, instruction)
	compiler.routine.Positions = append(compiler.routine.Positions, bytecode.Position{
		Line: uint32(at.Line), Column: uint32(at.Column),
	})
	return position
}

func (compiler *functionCompiler) operation(operation bytecode.Operation,
	destination, left, right int, at syntax.Position) {
	if destination > 255 || left > 255 || right > 255 || destination < 0 || left < 0 || right < 0 {
		compiler.fail(at, "instruction operand exceeds 255")
	}
	compiler.emit(bytecode.Encode(operation, uint8(destination), uint8(left), uint8(right)), at)
}

func (compiler *functionCompiler) constantIndex(constant bytecode.Constant, at syntax.Position) int {
	index, found := compiler.constants[constant]
	if !found {
		index = len(compiler.routine.Constants)
		if index >= 1<<16 {
			compiler.fail(at, "too many constants")
		}
		compiler.constants[constant] = index
		compiler.routine.Constants = append(compiler.routine.Constants, constant)
	}
	return index
}

func (compiler *functionCompiler) constant(destination int, constant bytecode.Constant, at syntax.Position) {
	index := compiler.constantIndex(constant, at)
	compiler.emit(bytecode.EncodeConstant(uint8(destination), uint16(index)), at)
}

func (compiler *functionCompiler) move(destination, source int, at syntax.Position) {
	if destination != source {
		compiler.operation(bytecode.Move, destination, source, 0, at)
	}
}

func (compiler *functionCompiler) patch(position, target int) {
	displacement := target - position - 1
	instruction := compiler.routine.Instructions[position]
	if instruction.Operation() == bytecode.Jump {
		if displacement < -1<<23 || displacement >= 1<<23 {
			panic(&bytecode.SourceError{Location: compiler.routine.Location(position), Cause: fmt.Errorf("branch too large")})
		}
		compiler.routine.Instructions[position] = bytecode.EncodeJump(int32(displacement))
	} else {
		if displacement < -1<<15 || displacement >= 1<<15 {
			panic(&bytecode.SourceError{Location: compiler.routine.Location(position), Cause: fmt.Errorf("branch too large")})
		}
		compiler.routine.Instructions[position] = bytecode.EncodeBranch(instruction.Operation(),
			uint8(instruction.Destination()), int16(displacement))
	}
}

func (compiler *functionCompiler) finish(at syntax.Position) {
	compiler.requireLabels()
	if compiler.highestClosing() >= 0 {
		compiler.operation(bytecode.CloseScope, 0, 0, 0, at)
	}
	compiler.operation(bytecode.Return, 0, 0, 0, at)
	compiler.release(0)
	compiler.routine.Registers = max(1, compiler.maximum)
	compiler.source.routines[compiler.index] = compiler.routine
}

package compiler

import (
	"errors"
	"fmt"

	"github.com/magisterai/lua/internal/bytecode"
	"github.com/magisterai/lua/internal/syntax"
)

type sourceCompilation struct {
	name       string
	routines   []bytecode.Routine
	arithmetic Arithmetic
	// fixed are the values of the chunk's compile-time constants: a binding holds one more than
	// the place of its value here. most chunks have none, and then no name is looked up for one.
	fixed []bytecode.Constant
}

// a localBinding is a local variable, or with global set a global declaration, which owns no
// register: its name is the declared name, or "*" for the collective form.
type localBinding struct {
	name     string
	register int
	start    int
	captured bool
	constant bool
	// virtual marks a named vararg table that does not exist: it can only be indexed.
	virtual bool
	closing bool
	global  bool
	// fixed marks a compile-time constant, by one more than the place of its value among the
	// chunk's: the name stands for the value wherever it is written, and owns no register.
	fixed int32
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
	// varargTable is the register of the vararg table when the function has a real one, or -1.
	varargTable int
	next        int
	maximum     int
	loops       []*loopCompilation
	labels      []labelBinding
	gotos       []pendingGoto
	depth       int
	// unfolded holds the operators found not to be constants; see numeral.
	unfolded map[syntax.Expression]struct{}
}

// the reference's words for a function with more values alive at once than registers.
var errRegisterLimit = errors.New("too many registers (limit is 256)")

// Compile builds an immutable, state-independent program from Lua source. arithmetic computes
// what an operator applied to constants comes to; without one no such operator is computed.
func Compile(name, source string, arithmetic Arithmetic) (program *bytecode.Program, err error) {
	chunk, err := syntax.Parse(source)
	if err != nil {
		var failure *syntax.Error
		if errors.As(err, &failure) {
			return nil, &bytecode.SourceError{
				Location: bytecode.SourceLocation{Source: name, Line: int(failure.At.Line), Column: int(failure.At.Column)},
				Cause:    errors.New(failure.Message),
			}
		}
		return nil, err
	}
	return compileChunk(name, chunk, arithmetic)
}

func compileChunk(name string, chunk *syntax.Function, arithmetic Arithmetic) (program *bytecode.Program,
	err error) {
	defer func() {
		if failure := recover(); failure != nil {
			if sourceError, ok := failure.(*bytecode.SourceError); ok {
				program, err = nil, sourceError
			} else {
				panic(failure)
			}
		}
	}()
	compilation := &sourceCompilation{name: name, arithmetic: arithmetic}
	compiler := compilation.function(nil, chunk, false)
	compiler.routine.Captures = []bytecode.Capture{{Index: 0, Name: "_ENV"}}
	compiler.captureNames["_ENV"] = 0
	compiler.captureConstants = []bool{false}
	compiler.body(chunk.Body)
	compiler.finish(chunk.End)
	return bytecode.NewProgram(compilation.routines)
}

// function starts compiling a function. virtual chooses how a named vararg table is provided:
// not at all, so that it can only be indexed, or as a real table created on entry.
func (compilation *sourceCompilation) function(parent *functionCompiler, declared *syntax.Function,
	virtual bool) *functionCompiler {
	parameters := declared.Parameters
	compiler := &functionCompiler{
		source: compilation, parent: parent, index: len(compilation.routines), varargTable: -1,
		routine: bytecode.Routine{
			Source: compilation.name, Parameters: len(parameters), Variadic: declared.Variadic,
			NamedVarargs: declared.VarargName != "",
		},
		captureNames: make(map[string]int), constants: make(map[bytecode.Constant]int),
	}
	if parent != nil {
		compiler.routine.LineDefined, compiler.routine.LastLineDefined = int(declared.At.Line), int(declared.End.Line)
	}
	compilation.routines = append(compilation.routines, bytecode.Routine{})
	if len(compilation.routines) > 1<<16 {
		compiler.fail(syntax.Position{Line: 1, Column: 1}, "too many functions")
	}
	for _, name := range parameters {
		register := compiler.reserve(1, syntax.Position{Line: 1, Column: 1})
		compiler.declare(localBinding{name: name, register: register})
	}
	if declared.VarargName != "" {
		register := compiler.reserve(1, declared.At)
		if !virtual {
			compiler.varargTable = register
			compiler.operation(bytecode.PackVarargs, register, 0, 0, declared.At)
		}
		compiler.declare(localBinding{name: declared.VarargName, register: register, constant: true, virtual: virtual})
	}
	return compiler
}

// varargRetry abandons the compilation of a function whose vararg table turned out to be needed
// as a value. the function is then compiled again with a real table.
type varargRetry struct{ function *functionCompiler }

// nested compiles a function expression. a function that names its vararg table is first
// compiled as if the table were never needed, which costs nothing at run time; a use of the
// name other than indexing it abandons that attempt.
func (compiler *functionCompiler) nested(expression *syntax.Function) *functionCompiler {
	if expression.VarargName != "" {
		if child := compiler.attempt(expression); child != nil {
			return child
		}
	}
	child := compiler.source.function(compiler, expression, false)
	child.body(expression.Body)
	child.finish(expression.End)
	return child
}

func (compiler *functionCompiler) attempt(expression *syntax.Function) (child *functionCompiler) {
	routines := len(compiler.source.routines)
	var attempted *functionCompiler
	defer func() {
		recovered := recover()
		if recovered == nil {
			return
		}
		if retry, abandoned := recovered.(*varargRetry); !abandoned || retry.function != attempted {
			panic(recovered)
		}
		compiler.source.routines, child = compiler.source.routines[:routines], nil
	}()
	attempted = compiler.source.function(compiler, expression, true)
	attempted.body(expression.Body)
	attempted.finish(expression.End)
	return attempted
}

// virtualVararg reports whether name is, here, a vararg table that does not exist.
func (compiler *functionCompiler) virtualVararg(name string) bool {
	for position := len(compiler.locals) - 1; position >= 0; position-- {
		if compiler.locals[position].name == name {
			return compiler.locals[position].virtual
		}
	}
	return false
}

func (compiler *functionCompiler) fail(at syntax.Position, message string) {
	panic(&bytecode.SourceError{Location: compiler.location(at), Cause: errors.New(message)})
}

func (compiler *functionCompiler) location(at syntax.Position) bytecode.SourceLocation {
	return bytecode.SourceLocation{Source: compiler.source.name, Line: int(at.Line), Column: int(at.Column)}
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
	compiler.emit(bytecode.EncodeIndexed(bytecode.LoadConstant, uint8(destination), uint16(index)), at)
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

// threadJumps sends a branch that lands on a jump to where the jump goes, as the reference
// does: the jump in between is then no instruction of its own, to the budget or to a line hook.
func (compiler *functionCompiler) threadJumps() {
	instructions := compiler.routine.Instructions
	for position, instruction := range instructions {
		displacement, branches := instruction.Branch()
		if !branches {
			continue
		}
		target := position + 1 + displacement
		final := target
		// jumps can go round in a circle, as in an empty loop, so the chain is followed only so far.
		for hops := 0; hops < 8 && final < len(instructions); hops++ {
			// the second word of a comparison is a jump only when the comparison says so.
			if instructions[final].Operation() != bytecode.Jump ||
				final > 0 && instructions[final-1].Operation() == bytecode.CompareJump {
				break
			}
			final += 1 + instructions[final].Displacement()
		}
		reach := final - position - 1
		if final != target && (instruction.Operation() == bytecode.Jump || reach >= -1<<15 && reach < 1<<15) {
			compiler.patch(position, final)
		}
	}
}

func (compiler *functionCompiler) finish(at syntax.Position) {
	compiler.requireLabels()
	if compiler.highestClosing() >= 0 {
		compiler.operation(bytecode.CloseScope, 0, 0, 0, at)
	}
	compiler.operation(bytecode.Return, 0, 0, 0, at)
	compiler.release(0)
	compiler.threadJumps()
	compiler.routine.Registers = max(1, compiler.maximum)
	compiler.source.routines[compiler.index] = compiler.routine
}

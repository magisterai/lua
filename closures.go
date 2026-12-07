package lua

import (
	"fmt"
	"math"
	"sort"

	"github.com/magisterai/lua/internal/bytecode"
)

// An upvalue is either an open (thread, integer stack index) or a closed Lua value.
// A non-nil thread is the discriminator; the two states reuse value storage without unsafe.
// No pointer addresses a slot inside the growable stack.
type upvalue struct {
	value  Value
	thread *executionThread
}

func (capture *upvalue) stackIndex() int { return int(capture.value.payload) }

func capturedValue(capture *upvalue) Value {
	if capture.thread != nil {
		return capture.thread.stack[capture.stackIndex()]
	}
	return capture.value
}

func (thread *executionThread) captureLocal(index int) *upvalue {
	position := sort.Search(len(thread.openUpvalues), func(position int) bool {
		return thread.openUpvalues[position].stackIndex() >= index
	})
	if position < len(thread.openUpvalues) && thread.openUpvalues[position].stackIndex() == index {
		return thread.openUpvalues[position]
	}
	capture := &upvalue{value: Integer(int64(index)), thread: thread}
	thread.openUpvalues = append(thread.openUpvalues, nil)
	copy(thread.openUpvalues[position+1:], thread.openUpvalues[position:])
	thread.openUpvalues[position] = capture
	return capture
}

func (thread *executionThread) closeUpvalues(first int) {
	for len(thread.openUpvalues) != 0 {
		last := len(thread.openUpvalues) - 1
		capture := thread.openUpvalues[last]
		if capture.stackIndex() < first {
			break
		}
		capture.value = thread.stack[capture.stackIndex()]
		capture.thread = nil
		if thread.marking {
			// the closure holding this cell may already be traversed, and the stack slot is about to die.
			thread.barrier(capture.value)
		}
		thread.openUpvalues[last] = nil
		thread.openUpvalues = thread.openUpvalues[:last]
	}
}

type loadedRoutine struct {
	*bytecode.Routine
	// code, registers and parameters are the routine's own, kept here so that a call and a
	// return reach them without going through the routine.
	code                  []bytecode.Instruction
	registers, parameters int
	constants             []Value
	// hints holds, for each instruction that reads or writes a constant key, the hash slot where
	// that key was last found. a hint is only a place to look first: the slot's key is compared
	// before it is used, in the table at hand, so a stale hint costs a lookup and nothing else.
	hints []uint32
	// generalEntry routes calls through enter: variadic routines, and routines whose register
	// window is large enough that enter's bulk copy and clear beat enterFixed's loops.
	generalEntry bool
}

type loadedCode struct {
	program  *bytecode.Program
	routines []loadedRoutine
	// This cache is weak: collection does not trace its handles.
	functions []Value
	// bytes is charged while any function refers to the code, which references counts.
	bytes      int
	references int
}

func codeFootprint(program *bytecode.Program) int {
	bytes := 0
	for _, routine := range program.Routines {
		bytes += routineBytes + len(routine.Instructions)*8 + len(routine.Positions)*8 +
			len(routine.Constants)*valueBytes + len(routine.Captures)*valueBytes*2 +
			len(routine.Locals)*valueBytes*2 + len(routine.MethodLookups)*4
	}
	return bytes
}

// A Lua function refers directly to its loaded routine; a host function has none.
type functionObject struct {
	code     *loadedCode
	routine  *loadedRoutine
	upvalues []*upvalue
	host     HostFunction
}

func (state *State) plainFunction(code *loadedCode, index int) Value {
	value := code.functions[index]
	if value.Kind() != FunctionKind || state.functions.find(value) == nil || state.unswept(value) {
		value = state.newFunction(functionObject{code: code, routine: &code.routines[index]})
		code.functions[index] = value
	}
	return value
}

func (thread *executionThread) closure(parent Value, index, base int) Value {
	function := &thread.functions.at(parent.index()).value
	specifications := function.code.program.Routines[index].Captures
	captures := make([]*upvalue, len(specifications))
	for position, specification := range specifications {
		if specification.Local {
			captures[position] = thread.captureLocal(base + specification.Index)
		} else {
			captures[position] = function.upvalues[specification.Index]
		}
	}
	return thread.newFunction(functionObject{
		code: function.code, routine: &function.code.routines[index], upvalues: captures,
	})
}

type LoadedProgram struct {
	root      *Reference
	roots     []*Reference
	functions []Value
}

// Load materializes constants and supplies a fresh environment when the entry routine captures _ENV.
func (state *State) Load(program *Program) (*LoadedProgram, error) {
	return state.LoadWithEnvironment(program, Nil())
}

// LoadWithEnvironment binds the entry routine's first upvalue to environment.
// Nil requests a fresh table. Nested captured functions are created only by executing their parent.
func (state *State) LoadWithEnvironment(program *Program, environment Value) (*LoadedProgram, error) {
	if environment.Kind() == NilKind && program != nil && program.code != nil &&
		len(program.code.Routines) != 0 && len(program.code.Routines[0].Captures) != 0 {
		var err error
		if environment, err = state.NewTable(0); err != nil {
			return nil, err
		}
	}
	return state.load(program, environment)
}

// load binds the entry routine's environment to exactly the value given, nil included. it
// allocates nothing that could start a collection, so the constants it interns stay alive
// until the functions that refer to them exist.
func (state *State) load(program *Program, environment Value) (*LoadedProgram, error) {
	if err := state.validate(environment); err != nil {
		return nil, err
	}
	if program == nil || program.code == nil || len(program.code.Routines) == 0 {
		return nil, fmt.Errorf("program is empty")
	}
	code := &loadedCode{
		program: program.code, routines: make([]loadedRoutine, len(program.code.Routines)),
		functions: make([]Value, len(program.code.Routines)), bytes: codeFootprint(program.code),
	}
	for position, routine := range program.code.Routines {
		constants := make([]Value, len(routine.Constants))
		for index, constant := range routine.Constants {
			switch constant.Kind {
			case bytecode.NilLiteral:
				constants[index] = Nil()
			case bytecode.BooleanLiteral:
				constants[index] = Boolean(constant.Payload != 0)
			case bytecode.IntegerLiteral:
				constants[index] = Integer(int64(constant.Payload))
			case bytecode.FloatLiteral:
				constants[index] = Float(math.Float64frombits(constant.Payload))
			case bytecode.StringLiteral:
				constants[index] = state.intern(constant.Text)
			}
		}
		code.routines[position] = loadedRoutine{
			Routine: &program.code.Routines[position], constants: constants,
			code: routine.Instructions, registers: routine.Registers, parameters: routine.Parameters,
			hints:        make([]uint32, len(routine.Instructions)),
			generalEntry: routine.Variadic || routine.Registers > fixedEntryRegisters,
		}
	}
	loaded := &LoadedProgram{functions: make([]Value, len(program.code.Routines))}
	for index, routine := range program.code.Routines {
		var function Value
		if len(routine.Captures) == 0 {
			function = state.plainFunction(code, index)
		} else if index == 0 {
			// a chunk has one upvalue, its environment. a function that was dumped may have had
			// more: the first is the environment whatever it was, and the rest begin as nil.
			cells := make([]upvalue, len(routine.Captures))
			upvalues := make([]*upvalue, len(routine.Captures))
			for position := range cells {
				upvalues[position] = &cells[position]
			}
			cells[0].value = environment
			function = state.newFunction(functionObject{code: code, routine: &code.routines[index], upvalues: upvalues})
		} else {
			continue
		}
		root, err := state.Retain(function)
		if err != nil {
			loaded.Close()
			return nil, err
		}
		loaded.roots = append(loaded.roots, root)
		loaded.functions[index] = function
		if index == 0 {
			loaded.root = root
		}
	}
	if err := state.memoryError(); err != nil {
		loaded.Close()
		return nil, err
	}
	return loaded, nil
}

func (program *LoadedProgram) Function(index int) (Value, error) {
	if _, err := program.root.Value(); err != nil {
		return Nil(), err
	}
	if index < 0 || index >= len(program.functions) || program.functions[index].Kind() != FunctionKind {
		return Nil(), fmt.Errorf("function index is outside program or requires captured locals")
	}
	return program.functions[index], nil
}

func (program *LoadedProgram) Close() {
	for _, root := range program.roots {
		root.Close()
	}
}

func (state *State) newFunction(function functionObject) Value {
	if code := function.code; code != nil {
		if code.references == 0 {
			state.charge(code.bytes)
		}
		code.references++
	}
	state.charge(function.footprint())
	value := state.functions.allocate(function, FunctionKind, state.owner)
	state.born(value)
	return value
}

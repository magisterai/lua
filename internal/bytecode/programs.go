package bytecode

import "fmt"

type Routine struct {
	Registers  int
	Parameters int
	Variadic   bool
	Captures   []Capture
	Source     string
	// LineDefined and LastLineDefined are the lines of the function's opening and closing
	// keywords. both are zero for a chunk.
	LineDefined     int
	LastLineDefined int
	// NamedVarargs says the function names its vararg table, as in f(...t).
	NamedVarargs bool
	Positions    []Position
	Constants    []Constant
	Instructions []Instruction
	// Locals and MethodLookups are debug information: they let an error message name the
	// variable a value came from. Neither affects execution.
	Locals        []LocalVariable
	MethodLookups []uint32
}

// LocalVariable is a local's register and the instructions over which it is in scope: from
// Start up to but not including End.
type LocalVariable struct {
	Name     string
	Register uint8
	Start    uint32
	End      uint32
}

// Program is an immutable, validated collection of routines, shareable across states.
type Program struct {
	Routines []Routine
	// ChunkName is the chunk's name as load was given it: "@file", "=name", or the source text
	// itself. the routines carry the form of it that messages show.
	ChunkName string
}

func NewProgram(routines []Routine) (*Program, error) {
	if len(routines) == 0 || len(routines) > 1<<16 {
		return nil, fmt.Errorf("program requires between 1 and 65536 routines")
	}
	program := &Program{Routines: make([]Routine, len(routines))}
	for position, routine := range routines {
		if err := validateRoutine(routine, len(routines)); err != nil {
			return nil, fmt.Errorf("routine %d: %w", position, err)
		}
		program.Routines[position] = routine
		copy := &program.Routines[position]
		copy.Captures = append([]Capture(nil), routine.Captures...)
		copy.Positions = append([]Position(nil), routine.Positions...)
		copy.Constants = append([]Constant(nil), routine.Constants...)
		copy.Instructions = append([]Instruction(nil), routine.Instructions...)
	}
	for position, routine := range program.Routines {
		for _, instruction := range routine.Instructions {
			if instruction.Operation() != LoadClosure && instruction.Operation() != LoadFunction {
				continue
			}
			target := program.Routines[instruction.Index()]
			if instruction.Operation() == LoadFunction && len(target.Captures) != 0 {
				return nil, fmt.Errorf("routine %d: LoadFunction requires a function without captures", position)
			}
			for _, capture := range target.Captures {
				limit := len(routine.Captures)
				if capture.Local {
					limit = routine.Registers
				}
				if capture.Index < 0 || capture.Index >= limit {
					return nil, fmt.Errorf("routine %d: closure capture outside enclosing function", position)
				}
			}
		}
	}
	return program, nil
}

// returnsAll reports that the instruction after a tail call returns the call's results. a host
// function called in tail position keeps the calling frame and continues there.
func returnsAll(routine Routine, next, destination int) bool {
	return next < len(routine.Instructions) && routine.Instructions[next].Operation() == ReturnAll &&
		routine.Instructions[next].Destination() == destination
}

func validateRoutine(routine Routine, functionCount int) error {
	if routine.Registers < 1 || routine.Registers > 256 {
		return fmt.Errorf("register count must be within 1..256")
	}
	if routine.Parameters < 0 || routine.Parameters > routine.Registers {
		return fmt.Errorf("parameter count exceeds register window")
	}
	if len(routine.Instructions) == 0 || len(routine.Constants) > 1<<16 {
		return fmt.Errorf("missing instructions or too many constants")
	}
	if len(routine.Captures) > 256 || len(routine.Positions) != 0 &&
		len(routine.Positions) != len(routine.Instructions) {
		return fmt.Errorf("invalid capture count or source locations")
	}
	for _, capture := range routine.Captures {
		if capture.Index < 0 || capture.Index > 255 {
			return fmt.Errorf("capture index outside 0..255")
		}
	}
	for _, local := range routine.Locals {
		if int(local.Register) >= routine.Registers || local.Start > local.End ||
			int(local.End) > len(routine.Instructions) {
			return fmt.Errorf("local variable range outside routine")
		}
	}
	for _, lookup := range routine.MethodLookups {
		if int(lookup) >= len(routine.Instructions) {
			return fmt.Errorf("method lookup outside routine")
		}
	}
	for _, constant := range routine.Constants {
		if !constant.valid() {
			return fmt.Errorf("invalid source literal constant")
		}
	}
	for position, instruction := range routine.Instructions {
		if position > 0 && routine.Instructions[position-1].Operation() == CompareJump {
			continue
		}
		next := position + 1
		operation := instruction.Operation()
		destination, left, right := instruction.Destination(), instruction.Left(), instruction.Right()
		// the shape checks what each operand may address. the cases add what only one operation
		// requires: a window of registers, a kind of constant, or the instruction that follows.
		valid := operation.shape().name != "" && operandsValid(&routine, instruction, functionCount)
		displacement, branches := instruction.Branch()
		fallsThrough := true
		switch operation {
		case MarkClose, RequireUndefined:
			valid = valid && routine.Constants[instruction.Index()].Kind == StringLiteral
		case CompareJump:
			if next >= len(routine.Instructions) || routine.Instructions[next].Operation() != Jump {
				return fmt.Errorf("comparison at %d requires a jump extension", position)
			}
			valid = valid && destination&3 <= CompareLessEqual && destination < 16
			displacement, branches = routine.Instructions[next].Displacement(), true
			next++
		case Jump:
			fallsThrough = false
		case NumericForPrepare, NumericForLoop, GenericForLoop:
			valid = valid && destination+2 < routine.Registers
		case GenericForCall:
			valid = valid && destination+4 < routine.Registers && left >= 1 && destination+2+left <= routine.Registers
		case Call:
			valid = valid && destination+left < routine.Registers && destination+right <= routine.Registers
		case CallAll:
			valid = valid && destination+left < routine.Registers
		case CallWithTailArguments:
			valid = valid && destination+right <= routine.Registers
		case TailCall:
			valid = valid && destination+left < routine.Registers && returnsAll(routine, next, destination)
		case TailCallWithTailArguments:
			valid = valid && returnsAll(routine, next, destination)
		case Return:
			valid = valid && destination+left <= routine.Registers
			fallsThrough = false
		case ReturnAll:
			fallsThrough = false
		case LoadVarargs, UnpackVarargs:
			valid = valid && routine.Variadic && destination+left <= routine.Registers
		case LoadAllVarargs, PackVarargs, VarargIndex, UnpackAllVarargs:
			valid = valid && routine.Variadic
		case SetListAll:
			// with no key of its own the instruction reads one from the register below the values.
			valid = valid && (right > 0 || left > 0)
		case SetList:
			valid = valid && right > 0 && left > 0 && left+right <= routine.Registers
		case ConcatenateRun:
			valid = valid && right > 1 && left+right <= routine.Registers
		}
		if branches {
			target := next + displacement
			valid = valid && target >= 0 && target < len(routine.Instructions) &&
				(target == 0 || routine.Instructions[target-1].Operation() != CompareJump)
		}
		if !valid || fallsThrough && next == len(routine.Instructions) {
			return fmt.Errorf("invalid instruction or fallthrough at %d", position)
		}
	}
	return nil
}

// operandsValid checks each operand against what its kind may address.
func operandsValid(routine *Routine, instruction Instruction, functionCount int) bool {
	shape := instruction.Operation().shape()
	addresses := func(kind operandKind, operand int) bool {
		switch kind {
		case result, register:
			return operand < routine.Registers
		case constant:
			return operand < len(routine.Constants)
		case function:
			return operand < functionCount
		case upvalue:
			return operand < len(routine.Captures)
		}
		return true
	}
	switch shape.encoding {
	case jumping:
		return true
	case branching:
		return addresses(shape.operands[0], instruction.Destination())
	case indexed:
		return addresses(shape.operands[0], instruction.Destination()) && addresses(shape.operands[1], instruction.Index())
	}
	right := shape.operands[2]
	if instruction.RightConstant() {
		right = constant
	}
	return addresses(shape.operands[0], instruction.Destination()) && addresses(shape.operands[1], instruction.Left()) &&
		addresses(right, instruction.Right())
}

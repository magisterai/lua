package bytecode

import "fmt"

type Routine struct {
	Registers    int
	Parameters   int
	Variadic     bool
	Captures     []Capture
	Source       string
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
type Program struct{ Routines []Routine }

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
	register := func(index int) bool { return index >= 0 && index < routine.Registers }
	for position, instruction := range routine.Instructions {
		if position > 0 && routine.Instructions[position-1].Operation() == CompareJump {
			continue
		}
		next := position + 1
		destination, left, right := instruction.Destination(), instruction.Left(), instruction.Right()
		valid := register(destination)
		displacement, branches := 0, false
		fallsThrough := true
		switch instruction.Operation() {
		case LoadConstant:
			valid = valid && instruction.Index() < len(routine.Constants)
		case MarkClose, RequireUndefined:
			valid = valid && instruction.Index() < len(routine.Constants) &&
				routine.Constants[instruction.Index()].Kind == StringLiteral
		case LoadFunction, LoadClosure:
			valid = valid && instruction.Index() < functionCount
		case Move, Negate, Not, Length, BitNot:
			valid = valid && register(left)
		case Add, Subtract, Multiply, Divide, FloorDivide, Modulo, Equal, LessThan, LessEqual,
			GetTable, SetTable, Concatenate, Power, BitAnd, BitOr, BitXor, ShiftLeft, ShiftRight:
			valid = valid && register(left) && register(right)
		case AddConstant, GetTableConstant:
			valid = valid && register(left) && right < len(routine.Constants)
		case SetTableConstant:
			valid = valid && left < len(routine.Constants) && register(right)
		case CompareJump:
			if next >= len(routine.Instructions) || routine.Instructions[next].Operation() != Jump {
				return fmt.Errorf("comparison at %d requires a jump extension", position)
			}
			valid = destination&3 <= CompareLessEqual && destination < 16 && register(left)
			if destination&CompareConstant != 0 {
				valid = valid && right < len(routine.Constants)
			} else {
				valid = valid && register(right)
			}
			next++
			displacement, branches = routine.Instructions[position+1].Displacement(), true
		case Jump:
			valid, fallsThrough = true, false
			displacement, branches = instruction.Displacement(), true
		case JumpIfFalse, JumpIfTrue, ConsumeJumpIfFalse, ConsumeJumpIfTrue:
			displacement, branches = instruction.ConditionalDisplacement(), true
		case NumericForPrepare, NumericForLoop, GenericForLoop:
			valid = destination+2 < routine.Registers
			displacement, branches = instruction.ConditionalDisplacement(), true
		case GenericForCall:
			valid = destination+4 < routine.Registers && left >= 1 && destination+2+left <= routine.Registers
		case Call:
			valid = valid && destination+left < routine.Registers && destination+right <= routine.Registers
		case CallAll:
			valid = valid && destination+left < routine.Registers
		case CallWithTailArguments:
			valid = valid && destination+right <= routine.Registers
		case CallAllWithTailArguments:
		case TailCallWithTailArguments:
			valid = valid && returnsAll(routine, next, destination)
		case ReturnAll:
			fallsThrough = false
		case LoadVarargs:
			valid = valid && routine.Variadic && destination+left <= routine.Registers
		case LoadAllVarargs, PackVarargs:
			valid = valid && routine.Variadic
		case VarargIndex, UnpackAllVarargs:
			valid = valid && routine.Variadic && left < routine.Registers
		case UnpackVarargs:
			valid = valid && routine.Variadic && destination+left <= routine.Registers && right < routine.Registers
		case GetUpvalue, SetUpvalue:
			valid = valid && left < len(routine.Captures)
		case CloseUpvalues, CreateTable, CloseScope:
		case SetListAll:
			valid = valid && register(left) && right > 0
		case TailCall:
			valid = valid && destination+left < routine.Registers && returnsAll(routine, next, destination)
		case Return:
			valid = valid && destination+left <= routine.Registers
			fallsThrough = false
		default:
			valid = false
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

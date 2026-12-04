package bytecode

// Operation identifies an experimental register instruction, not a C Lua bytecode opcode.
type Operation uint8

const (
	LoadConstant Operation = iota + 1
	LoadFunction
	Move
	Add
	Subtract
	Multiply
	Divide
	FloorDivide
	Modulo
	Equal
	LessThan
	Jump
	JumpIfFalse
	GetTable
	SetTable
	Call
	TailCall
	Return
	LoadClosure
	GetUpvalue
	SetUpvalue
	CloseUpvalues
	CreateTable
	Negate
	Not
	Length
	LessEqual
	Concatenate
	CallAll
	CallWithTailArguments
	CallAllWithTailArguments
	TailCallWithTailArguments
	ReturnAll
	LoadVarargs
	LoadAllVarargs
	SetListAll
	AddConstant
	GetTableConstant
	CompareJump
	NumericForPrepare
	NumericForLoop
	GenericForCall
	GenericForLoop
	SetTableConstant
	Power
	BitAnd
	BitOr
	BitXor
	ShiftLeft
	ShiftRight
	BitNot
	MarkClose
	CloseScope
	RequireUndefined
	// a function that names its vararg table, as in f(...t), reads it with VarargIndex while
	// no table is needed. otherwise PackVarargs creates the table on entry and the two unpack
	// operations take the place of LoadVarargs and LoadAllVarargs, reading the table.
	VarargIndex
	PackVarargs
	UnpackVarargs
	UnpackAllVarargs
	// JumpIfTrue is JumpIfFalse for the other outcome, so that a condition which is a plain
	// value branches either way in one instruction. the two that consume test a temporary and
	// leave a boolean in it: the value tested must not stay reachable from a register nothing
	// reads again, where it would outlive a loop that waits for it to be collected.
	JumpIfTrue
	ConsumeJumpIfFalse
	ConsumeJumpIfTrue
)

// Instruction uses an 8-bit operation and three 8-bit operands.
type Instruction uint32

func Encode(operation Operation, destination, left, right uint8) Instruction {
	return Instruction(operation) | Instruction(destination)<<8 | Instruction(left)<<16 | Instruction(right)<<24
}

func EncodeConstant(destination uint8, index uint16) Instruction {
	return Instruction(LoadConstant) | Instruction(destination)<<8 | Instruction(index)<<16
}

// EncodeIndexed packs a register and a 16-bit constant index, as LoadConstant does.
func EncodeIndexed(operation Operation, destination uint8, index uint16) Instruction {
	return Instruction(operation) | Instruction(destination)<<8 | Instruction(index)<<16
}

func EncodeFunction(destination uint8, index uint16) Instruction {
	return Instruction(LoadFunction) | Instruction(destination)<<8 | Instruction(index)<<16
}

func EncodeClosure(destination uint8, index uint16) Instruction {
	return Instruction(LoadClosure) | Instruction(destination)<<8 | Instruction(index)<<16
}

// EncodeJump accepts a signed 24-bit displacement relative to the next instruction.
func EncodeJump(displacement int32) Instruction {
	if displacement < -1<<23 || displacement >= 1<<23 {
		panic("jump displacement exceeds 24 bits")
	}
	return Instruction(Jump) | Instruction(uint32(displacement)<<8)
}

func EncodeConditionalJump(condition uint8, displacement int16) Instruction {
	return EncodeBranch(JumpIfFalse, condition, displacement)
}

// EncodeBranch packs a register and a signed 16-bit displacement relative to the next instruction.
func EncodeBranch(operation Operation, register uint8, displacement int16) Instruction {
	return Instruction(operation) | Instruction(register)<<8 | Instruction(uint16(displacement))<<16
}

func (instruction Instruction) Operation() Operation { return Operation(instruction & 0xff) }
func (instruction Instruction) Destination() int     { return int(instruction >> 8 & 0xff) }
func (instruction Instruction) Left() int            { return int(instruction >> 16 & 0xff) }
func (instruction Instruction) Right() int           { return int(instruction >> 24) }
func (instruction Instruction) Index() int           { return int(instruction >> 16) }
func (instruction Instruction) Displacement() int    { return int(int32(instruction) >> 8) }

func (instruction Instruction) ConditionalDisplacement() int {
	return int(int16(instruction >> 16))
}

// CompareJump consumes the following Jump word as its branch displacement.
// The descriptor uses two comparison bits, an inversion bit, and a constant-right bit.
const (
	CompareEqual = iota
	CompareLess
	CompareLessEqual
)
const CompareInvert = 4
const CompareConstant = 8

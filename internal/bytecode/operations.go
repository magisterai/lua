package bytecode

// Operation identifies an instruction of this runtime's register machine. it is not a C Lua opcode.
type Operation uint8

// the numbers are in the order the operations were added, not by family, and stay that way: the
// interpreter's switch is compiled to a jump table over them, and numbering them by family moved
// its cases and made loops 5 to 10% slower. the table of shapes below lists them by family.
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
	// CompareJump takes the Jump word after it as its branch. its first operand says which comparison,
	// whether the branch is taken when it fails, and whether the right operand is a constant.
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
	// JumpIfTrue is JumpIfFalse for the other outcome. the two that consume test a temporary and
	// leave a boolean in it: the value tested must not stay reachable from a register nothing
	// reads again, where it would outlive a loop that waits for it to be collected.
	JumpIfTrue
	ConsumeJumpIfFalse
	ConsumeJumpIfTrue
	// SetList stores so many list items of a constructor, which wait in consecutive registers,
	// under consecutive keys. the register below them holds the key of the first and is moved on
	// past the last, so a constructor of any length needs no constant for a key.
	SetList
	// ConcatenateRun joins so many values of consecutive registers into its destination, as the
	// reference's instruction does. Concatenate is left for two values written on one line.
	ConcatenateRun

	// OperationCount is one more than the last operation.
	OperationCount
)

// an operandKind is what one operand of an instruction holds.
type operandKind uint8

const (
	unused operandKind = iota
	// result is a register the instruction writes, and register one it only reads.
	result
	register
	constant
	function
	upvalue
	// count is a number of values, or the first key of a list.
	count
	flags
)

// an encoding is how an instruction divides its 24 operand bits.
type encoding uint8

const (
	// three operands of eight bits: destination, left, and right.
	threeOperands encoding = iota
	// an eight-bit operand and a sixteen-bit index.
	indexed
	// an eight-bit operand and a signed sixteen-bit displacement.
	branching
	// a signed 24-bit displacement.
	jumping
)

// written is which registers an instruction leaves a value in.
type written uint8

const (
	writesNothing written = iota
	writesDestination
	// from the destination upward: a call's results, or a list of values.
	writesUpward
	// the three control registers of a numeric loop.
	writesControl
	// the variables of a generic loop, which follow its two hidden registers.
	writesVariables
)

// a shape is everything about an operation that does not depend on what it computes. the
// verifier, the listing, and the runtime's reading of an instruction after a failure all go by it.
type shape struct {
	name     string
	encoding encoding
	operands [3]operandKind
	written  written
	calls    bool
}

// the table is written with the constructors below, one for each way an operation uses its
// operands. the first operand of each is its destination byte.
var shapes = [OperationCount]shape{
	Move:         computes("Move", register),
	LoadConstant: loads("LoadConstant", constant),
	LoadFunction: loads("LoadFunction", function),
	LoadClosure:  loads("LoadClosure", function),
	GetUpvalue:   computes("GetUpvalue", upvalue),
	SetUpvalue:   acts("SetUpvalue", register, upvalue),
	CreateTable:  loads("CreateTable", count),

	Add:         computes("Add", register, register),
	AddConstant: computes("AddConstant", register, constant),
	Subtract:    computes("Subtract", register, register),
	Multiply:    computes("Multiply", register, register),
	Divide:      computes("Divide", register, register),
	FloorDivide: computes("FloorDivide", register, register),
	Modulo:      computes("Modulo", register, register),
	Power:       computes("Power", register, register),
	Negate:      computes("Negate", register),
	BitAnd:      computes("BitAnd", register, register),
	BitOr:       computes("BitOr", register, register),
	BitXor:      computes("BitXor", register, register),
	ShiftLeft:   computes("ShiftLeft", register, register),
	ShiftRight:  computes("ShiftRight", register, register),
	BitNot:      computes("BitNot", register),

	Not:         computes("Not", register),
	Length:      computes("Length", register),
	Concatenate: computes("Concatenate", register, register),
	// the values are joined where they stand, so the registers from the first operand up are
	// written too: nothing reads them again.
	ConcatenateRun: computes("ConcatenateRun", register, count),
	Equal:          computes("Equal", register, register),
	LessThan:       computes("LessThan", register, register),
	LessEqual:      computes("LessEqual", register, register),

	GetTable:         computes("GetTable", register, register),
	GetTableConstant: computes("GetTableConstant", register, constant),
	SetTable:         acts("SetTable", register, register, register),
	SetTableConstant: acts("SetTableConstant", register, constant, register),
	SetListAll:       acts("SetListAll", register, register, count),
	SetList:          acts("SetList", register, register, count),

	Jump:               {name: "Jump", encoding: jumping},
	JumpIfFalse:        branches("JumpIfFalse", writesNothing),
	JumpIfTrue:         branches("JumpIfTrue", writesNothing),
	ConsumeJumpIfFalse: branches("ConsumeJumpIfFalse", writesNothing),
	ConsumeJumpIfTrue:  branches("ConsumeJumpIfTrue", writesNothing),
	CompareJump:        acts("CompareJump", flags, register, register),
	NumericForPrepare:  branches("NumericForPrepare", writesControl),
	NumericForLoop:     branches("NumericForLoop", writesControl),
	GenericForCall:     {name: "GenericForCall", operands: [3]operandKind{register, count}, written: writesVariables},
	GenericForLoop:     branches("GenericForLoop", writesNothing),

	Call:                      calls("Call", count, count),
	CallAll:                   calls("CallAll", count),
	CallWithTailArguments:     calls("CallWithTailArguments", unused, count),
	CallAllWithTailArguments:  calls("CallAllWithTailArguments"),
	TailCall:                  calls("TailCall", count),
	TailCallWithTailArguments: calls("TailCallWithTailArguments"),
	Return:                    acts("Return", register, count),
	ReturnAll:                 acts("ReturnAll", register),

	LoadVarargs:      spreads("LoadVarargs", count),
	LoadAllVarargs:   spreads("LoadAllVarargs"),
	VarargIndex:      computes("VarargIndex", register),
	PackVarargs:      computes("PackVarargs"),
	UnpackVarargs:    spreads("UnpackVarargs", count, register),
	UnpackAllVarargs: spreads("UnpackAllVarargs", register),

	CloseUpvalues:    acts("CloseUpvalues", register),
	MarkClose:        {name: "MarkClose", encoding: indexed, operands: [3]operandKind{register, constant}},
	CloseScope:       acts("CloseScope", register),
	RequireUndefined: {name: "RequireUndefined", encoding: indexed, operands: [3]operandKind{register, constant}},
}

func operandKinds(first operandKind, rest []operandKind) (kinds [3]operandKind) {
	kinds[0] = first
	copy(kinds[1:], rest)
	return kinds
}

// computes is an operation that leaves one value in its destination.
func computes(name string, operands ...operandKind) shape {
	return shape{name: name, operands: operandKinds(result, operands), written: writesDestination}
}

// loads is computes for a value named by a sixteen-bit index.
func loads(name string, index operandKind) shape {
	return shape{name: name, encoding: indexed, operands: [3]operandKind{result, index}, written: writesDestination}
}

// acts is an operation that leaves no value in a register.
func acts(name string, operands ...operandKind) shape {
	return shape{name: name, operands: operandKinds(operands[0], operands[1:])}
}

// branches is an operation that tests its register, or the registers from it, and may jump.
func branches(name string, written written) shape {
	return shape{name: name, encoding: branching, operands: [3]operandKind{register}, written: written}
}

// calls is a call of the value in the destination register, where its results begin.
func calls(name string, counts ...operandKind) shape {
	return shape{name: name, operands: operandKinds(register, counts), written: writesUpward, calls: true}
}

// spreads is an operation that leaves a list of values from its destination upward.
func spreads(name string, operands ...operandKind) shape {
	return shape{name: name, operands: operandKinds(result, operands), written: writesUpward}
}

func (operation Operation) shape() *shape {
	if operation < OperationCount {
		return &shapes[operation]
	}
	return &shapes[0]
}

// String is the operation's name, as the listing prints it.
func (operation Operation) String() string {
	if name := operation.shape().name; name != "" {
		return name
	}
	return "Unknown"
}

// Calls reports that the operation calls the value in its first register, with the arguments
// that follow it.
func (operation Operation) Calls() bool { return operation.shape().calls }

// RightConstant reports that the instruction's right operand indexes the constants rather than
// the registers.
func (instruction Instruction) RightConstant() bool {
	if instruction.Operation() == CompareJump {
		return instruction.Destination()&CompareConstant != 0
	}
	return instruction.Operation().shape().operands[2] == constant
}

// Branch is the displacement an instruction may jump by, relative to the instruction after it.
// a comparison's branch is in the Jump word that follows it.
func (instruction Instruction) Branch() (displacement int, branches bool) {
	switch instruction.Operation().shape().encoding {
	case jumping:
		return instruction.Displacement(), true
	case branching:
		return instruction.ConditionalDisplacement(), true
	}
	return 0, false
}

// Writes reports that the instruction leaves a value in a register.
func (instruction Instruction) Writes(register int) bool {
	destination := instruction.Destination()
	switch instruction.Operation().shape().written {
	case writesDestination:
		return register == destination
	case writesUpward:
		return register >= destination
	case writesControl:
		return register >= destination && register <= destination+2
	case writesVariables:
		return register >= destination+2
	}
	return false
}

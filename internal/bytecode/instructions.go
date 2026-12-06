package bytecode

// Instruction uses an 8-bit operation and three 8-bit operands.
type Instruction uint32

func Encode(operation Operation, destination, left, right uint8) Instruction {
	return Instruction(operation) | Instruction(destination)<<8 | Instruction(left)<<16 | Instruction(right)<<24
}

// EncodeIndexed packs a register and a 16-bit index: of a constant, or of a function.
func EncodeIndexed(operation Operation, destination uint8, index uint16) Instruction {
	return Instruction(operation) | Instruction(destination)<<8 | Instruction(index)<<16
}

// EncodeJump accepts a signed 24-bit displacement relative to the next instruction.
func EncodeJump(displacement int32) Instruction {
	if displacement < -1<<23 || displacement >= 1<<23 {
		panic("jump displacement exceeds 24 bits")
	}
	return Instruction(Jump) | Instruction(uint32(displacement)<<8)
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

// a CreateTable says in sixteen bits how much room its table is made with. a constructor of
// list items alone says how many, up to 32,767. one with fields that have keys says both, with
// the top bit set: up to 127 keys in the seven bits below it, and up to 255 list items.
const tableRoomKeyed = 1 << 15

// EncodeTableRoom is the operand of a CreateTable for a constructor of so many list items and
// fields with keys. counts past what it can say are said as less, or the keys not at all: the
// table then grows as it is filled.
func EncodeTableRoom(listItems, keys int) uint16 {
	if keys == 0 || listItems > 255 {
		return uint16(min(listItems, tableRoomKeyed-1))
	}
	return uint16(tableRoomKeyed | min(keys, 127)<<8 | listItems)
}

// TableRoom reads what EncodeTableRoom wrote.
func TableRoom(room int) (listItems, keys int) {
	if room&tableRoomKeyed == 0 {
		return room, 0
	}
	return room & 0xff, room >> 8 & 0x7f
}

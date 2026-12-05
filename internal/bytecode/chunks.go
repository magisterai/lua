package bytecode

import (
	"encoding/binary"
	"errors"
	"math"
)

// a binary chunk is a program written out: what string.dump returns and load reads back. its
// form is this runtime's own and changes with it, so the version below changes too. nothing
// here trusts the bytes to be a valid program: Decode builds the routines and NewProgram checks
// them, as it checks what the compiler makes.

// Signature begins every binary chunk, as it begins C Lua's. No source text starts with it.
const Signature = "\x1bLua"

// chunkHeader is the reference's own header for Lua 5.5 on a 64-bit machine: the version, the
// format, bytes that a text-mode transfer would damage, and the size and a sample of an int, an
// instruction, an integer and a float. a program that inspects a chunk finds what it expects,
// though what follows the header is this runtime's own form, whose version comes last.
const chunkHeader = Signature + "\x55\x00\x19\x93\r\n\x1a\n" + "\x04\x88\xa9\xff\xff" + "\x04\x78\x56\x34\x12" +
	"\x08\x88\xa9\xff\xff\xff\xff\xff\xff" + "\x08\x00\x00\x00\x00\x00\x28\x77\xc0" + "\x01"

var errTruncatedChunk = errors.New("bad binary format (truncated chunk)")

// Extract returns the function at root as a program of its own: that routine first, then every
// routine it can create, renumbered.
func (program *Program) Extract(root int) *Program {
	numbers := map[int]int{root: 0}
	order := []int{root}
	for visited := 0; visited < len(order); visited++ {
		for _, instruction := range program.Routines[order[visited]].Instructions {
			if operation := instruction.Operation(); operation == LoadClosure || operation == LoadFunction {
				if _, known := numbers[instruction.Index()]; !known {
					numbers[instruction.Index()] = len(order)
					order = append(order, instruction.Index())
				}
			}
		}
	}
	extracted := &Program{Routines: make([]Routine, len(order)), ChunkName: program.ChunkName}
	for position, original := range order {
		routine := program.Routines[original]
		routine.Instructions = append([]Instruction(nil), routine.Instructions...)
		for index, instruction := range routine.Instructions {
			if operation := instruction.Operation(); operation == LoadClosure || operation == LoadFunction {
				routine.Instructions[index] = EncodeIndexed(operation, uint8(instruction.Destination()),
					uint16(numbers[instruction.Index()]))
			}
		}
		extracted.Routines[position] = routine
	}
	return extracted
}

// Encode writes the program as a binary chunk. Stripped, it leaves out what only a debugger and
// error messages read: names, positions and the source.
func (program *Program) Encode(strip bool) []byte {
	chunk := []byte(chunkHeader)
	// a string is written once, as one more than its length and its bytes. where it occurs
	// again, a zero and its place among the strings written say which it is: the functions of
	// a chunk name the same globals and fields, and share its constants.
	written := map[string]int{}
	text := func(value string) {
		if place, seen := written[value]; seen {
			chunk = binary.AppendUvarint(append(chunk, 0), uint64(place))
			return
		}
		written[value] = len(written)
		chunk = binary.AppendUvarint(chunk, uint64(len(value))+1)
		chunk = append(chunk, value...)
	}
	number := func(value int) { chunk = binary.AppendUvarint(chunk, uint64(value)) }
	flag := func(value bool) {
		if value {
			chunk = append(chunk, 1)
		} else {
			chunk = append(chunk, 0)
		}
	}
	flag(strip)
	if !strip {
		// the routines of a chunk have one source, which is written once.
		text(program.ChunkName)
		text(program.Routines[0].Source)
	}
	number(len(program.Routines))
	for index := range program.Routines {
		routine := &program.Routines[index]
		number(routine.Registers)
		number(routine.Parameters)
		flag(routine.Variadic)
		flag(routine.NamedVarargs)
		number(routine.LineDefined)
		number(routine.LastLineDefined)
		number(len(routine.Captures))
		for _, capture := range routine.Captures {
			flag(capture.Local)
			number(capture.Index)
			if !strip {
				text(capture.Name)
			}
		}
		number(len(routine.Constants))
		for _, constant := range routine.Constants {
			chunk = append(chunk, byte(constant.Kind))
			if constant.Kind == StringLiteral {
				text(constant.Text)
			} else {
				chunk = binary.AppendUvarint(chunk, constant.Payload)
			}
		}
		number(len(routine.Instructions))
		for _, instruction := range routine.Instructions {
			chunk = binary.LittleEndian.AppendUint32(chunk, uint32(instruction))
		}
		if strip {
			continue
		}
		number(len(routine.Positions))
		for _, position := range routine.Positions {
			chunk = binary.AppendUvarint(chunk, uint64(position.Line))
			chunk = binary.AppendUvarint(chunk, uint64(position.Column))
		}
		number(len(routine.Locals))
		for _, local := range routine.Locals {
			text(local.Name)
			chunk = append(chunk, local.Register)
			chunk = binary.AppendUvarint(chunk, uint64(local.Start))
			chunk = binary.AppendUvarint(chunk, uint64(local.End))
		}
		number(len(routine.MethodLookups))
		for _, lookup := range routine.MethodLookups {
			chunk = binary.AppendUvarint(chunk, uint64(lookup))
		}
	}
	return chunk
}

// a chunkReader reads what Encode wrote. the first failure stays, and every later read is empty.
type chunkReader struct {
	rest   []byte
	failed bool
	// texts are the strings read so far, which a later one may refer to.
	texts []string
}

func (reader *chunkReader) number() int {
	value, size := binary.Uvarint(reader.rest)
	if size <= 0 || value > math.MaxInt32 {
		reader.failed = true
		return 0
	}
	reader.rest = reader.rest[size:]
	return int(value)
}

func (reader *chunkReader) payload() uint64 {
	value, size := binary.Uvarint(reader.rest)
	if size <= 0 {
		reader.failed = true
		return 0
	}
	reader.rest = reader.rest[size:]
	return value
}

func (reader *chunkReader) bytes(count int) []byte {
	if reader.failed || count < 0 || count > len(reader.rest) {
		reader.failed = true
		return nil
	}
	taken := reader.rest[:count]
	reader.rest = reader.rest[count:]
	return taken
}

func (reader *chunkReader) text() string {
	length := reader.number()
	if length == 0 {
		place := reader.number()
		if place >= len(reader.texts) {
			reader.failed = true
			return ""
		}
		return reader.texts[place]
	}
	text := string(reader.bytes(length - 1))
	if !reader.failed {
		reader.texts = append(reader.texts, text)
	}
	return text
}

func (reader *chunkReader) flag() bool {
	taken := reader.bytes(1)
	return len(taken) == 1 && taken[0] != 0
}

// count reads how many of something follow, each of which takes at least size bytes: a count
// the rest of the chunk could not hold is a failure, before anything is allocated for it.
func (reader *chunkReader) count(size int) int {
	count := reader.number()
	if count > len(reader.rest)/size {
		reader.failed = true
		return 0
	}
	return count
}

// Decode reads a binary chunk and checks the program it holds.
func Decode(chunk []byte) (*Program, error) {
	if len(chunk) < len(Signature) || string(chunk[:len(Signature)]) != Signature {
		return nil, errors.New("bad binary format (not a binary chunk)")
	}
	if len(chunk) < len(chunkHeader) {
		return nil, errTruncatedChunk
	}
	if string(chunk[:len(chunkHeader)]) != chunkHeader {
		return nil, errors.New("bad binary format (version mismatch)")
	}
	reader := &chunkReader{rest: chunk[len(chunkHeader):]}
	stripped := reader.flag()
	chunkName, source := "=?", "?"
	if !stripped {
		chunkName, source = reader.text(), reader.text()
	}
	routines := make([]Routine, reader.count(8))
	for index := range routines {
		routine := &routines[index]
		routine.Source = source
		routine.Registers, routine.Parameters = reader.number(), reader.number()
		routine.Variadic, routine.NamedVarargs = reader.flag(), reader.flag()
		routine.LineDefined, routine.LastLineDefined = reader.number(), reader.number()
		routine.Captures = make([]Capture, reader.count(2))
		for position := range routine.Captures {
			capture := &routine.Captures[position]
			capture.Local, capture.Index = reader.flag(), reader.number()
			if !stripped {
				capture.Name = reader.text()
			}
		}
		routine.Constants = make([]Constant, reader.count(2))
		for position := range routine.Constants {
			constant := &routine.Constants[position]
			if kind := reader.bytes(1); len(kind) == 1 {
				constant.Kind = LiteralKind(kind[0])
			}
			if constant.Kind == StringLiteral {
				constant.Text = reader.text()
			} else {
				constant.Payload = reader.payload()
			}
		}
		routine.Instructions = make([]Instruction, reader.count(4))
		for position := range routine.Instructions {
			if word := reader.bytes(4); len(word) == 4 {
				routine.Instructions[position] = Instruction(binary.LittleEndian.Uint32(word))
			}
		}
		if stripped {
			continue
		}
		routine.Positions = make([]Position, reader.count(2))
		for position := range routine.Positions {
			routine.Positions[position] = Position{Line: uint32(reader.number()), Column: uint32(reader.number())}
		}
		routine.Locals = make([]LocalVariable, reader.count(4))
		for position := range routine.Locals {
			local := &routine.Locals[position]
			local.Name = reader.text()
			if register := reader.bytes(1); len(register) == 1 {
				local.Register = register[0]
			}
			local.Start, local.End = uint32(reader.number()), uint32(reader.number())
		}
		routine.MethodLookups = make([]uint32, reader.count(1))
		for position := range routine.MethodLookups {
			routine.MethodLookups[position] = uint32(reader.number())
		}
	}
	if reader.failed || len(reader.rest) != 0 {
		return nil, errTruncatedChunk
	}
	program, err := NewProgram(routines)
	if err != nil {
		return nil, errors.New("bad binary format (" + err.Error() + ")")
	}
	program.ChunkName = chunkName
	return program, nil
}

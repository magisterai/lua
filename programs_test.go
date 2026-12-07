package lua

import (
	"encoding/binary"
	"testing"

	"github.com/magisterai/lua/internal/bytecode"
)

func TestProgramValidation(test *testing.T) {
	cases := []Routine{
		{Registers: 0, Instructions: []Instruction{Encode(Return, 0, 0, 0)}},
		{Registers: 1, Parameters: 2, Instructions: []Instruction{Encode(Return, 0, 1, 0)}},
		{Registers: 1, Instructions: []Instruction{EncodeIndexed(LoadConstant, 0, 0), Encode(Return, 0, 1, 0)}},
		{Registers: 1, Instructions: []Instruction{Encode(Move, 0, 1, 0), Encode(Return, 0, 1, 0)}},
		{Registers: 1, Instructions: []Instruction{EncodeJump(1)}},
		{Registers: 1, Instructions: []Instruction{Encode(Move, 0, 0, 0)}},
		{Registers: 1, Instructions: []Instruction{Encode(Operation(255), 0, 0, 0)}},
		{Registers: 1, Instructions: []Instruction{Encode(Call, 0, 1, 1), Encode(Return, 0, 1, 0)}},
		{Registers: 1, Instructions: []Instruction{Encode(LoadVarargs, 0, 1, 0), Encode(Return, 0, 1, 0)}},
		{Registers: 1, Instructions: []Instruction{Encode(GetUpvalue, 0, 0, 0), Encode(Return, 0, 1, 0)}},
		{Registers: 1, Captures: []Capture{{Index: -1}}, Instructions: []Instruction{Encode(Return, 0, 0, 0)}},
		{Registers: 1, Positions: []bytecode.Position{{}, {}}, Instructions: []Instruction{Encode(Return, 0, 0, 0)}},
	}
	for _, routine := range cases {
		if _, err := NewProgram([]Routine{routine}); err == nil {
			test.Fatalf("malformed routine accepted: %+v", routine)
		}
	}
}

func TestProgramRejectsMalformedLiterals(test *testing.T) {
	for _, constant := range []Constant{
		{Kind: bytecode.NilLiteral, Payload: 1},
		{Kind: bytecode.BooleanLiteral, Payload: 2},
		{Kind: bytecode.IntegerLiteral, Text: "unexpected"},
		{Kind: bytecode.StringLiteral, Payload: 1},
		{Kind: 255},
	} {
		_, err := NewProgram([]Routine{{Registers: 1, Constants: []Constant{constant},
			Instructions: []Instruction{EncodeIndexed(LoadConstant, 0, 0), Encode(Return, 0, 1, 0)}}})
		if err == nil {
			test.Fatalf("malformed literal accepted: %+v", constant)
		}
	}
}

func TestClosureProgramValidationAndMetadataOwnership(test *testing.T) {
	specification := []Routine{
		{Registers: 2, Constants: []Constant{ScalarConstant(Integer(7))}, Instructions: []Instruction{
			EncodeIndexed(LoadConstant, 0, 0), EncodeIndexed(LoadClosure, 1, 1), Encode(Return, 1, 1, 0),
		}},
		{Registers: 1, Captures: []Capture{{Local: true, Index: 0}},
			Instructions: []Instruction{Encode(GetUpvalue, 0, 0, 0), Encode(Return, 0, 1, 0)},
			Source:       "capture.lua", Positions: []bytecode.Position{{Line: 2}, {Line: 3}}},
	}
	program, err := NewProgram(specification)
	if err != nil {
		test.Fatal(err)
	}
	specification[1].Captures[0].Index = 255
	specification[1].Positions[0].Line = 99
	if program.code.Routines[1].Positions[0].Line != 2 {
		test.Fatal("program borrowed mutable source metadata")
	}
	if _, err := NewProgram(specification); err == nil {
		test.Fatal("capture outside parent frame accepted")
	}
	specification[1].Captures[0].Index = 0
	specification[0].Instructions[1] = EncodeIndexed(LoadFunction, 1, 1)
	if _, err := NewProgram(specification); err == nil {
		test.Fatal("noncapturing load accepted a captured function")
	}
	state := newTestState(test)
	loaded, err := state.Load(program)
	if err != nil {
		test.Fatal(err)
	}
	defer loaded.Close()
	if _, err := loaded.Function(1); err == nil {
		test.Fatal("captured function exposed without its parent")
	}
	entry, _ := loaded.Function(0)
	functions, err := state.Call(entry, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	results, err := state.Call(functions[0], nil, nil)
	requireResults(test, results, []Value{Integer(7)}, err)
}

func TestProgramOwnsItsCode(test *testing.T) {
	specification := []Routine{numericRoutine()}
	program, err := NewProgram(specification)
	if err != nil {
		test.Fatal(err)
	}
	specification[0].Instructions[0] = Instruction(0)
	specification[0].Constants[0] = ScalarConstant(Integer(99))
	for range 2 {
		state := newTestState(test)
		loaded, err := state.Load(program)
		if err != nil {
			test.Fatal(err)
		}
		test.Cleanup(loaded.Close)
		function, _ := loaded.Function(0)
		results, err := state.Call(function, []Value{Integer(10)}, nil)
		if err != nil || !results[0].Equal(Integer(45)) {
			test.Fatal("caller mutation changed immutable program")
		}
	}
}

func FuzzValidatedExecution(fuzz *testing.F) {
	fuzz.Add([]byte{byte(Return), 0, 1, 0})
	fuzz.Add([]byte{byte(Jump), 255, 255, 255})
	fuzz.Fuzz(func(test *testing.T, data []byte) {
		if len(data) < 4 || len(data) > 256 {
			return
		}
		instructions := make([]Instruction, len(data)/4)
		for position := range instructions {
			instructions[position] = Instruction(binary.LittleEndian.Uint32(data[position*4:]))
		}
		program, err := NewProgram([]Routine{{
			Registers: 16, Parameters: 2, Instructions: instructions,
			Constants: []Constant{ScalarConstant(Integer(0)), ScalarConstant(Integer(1))},
		}})
		if err != nil {
			return
		}
		state := newTestState(test)
		if err := state.SetLimits(100, 4); err != nil {
			test.Fatal(err)
		}
		loaded, err := state.Load(program)
		if err != nil {
			test.Fatal(err)
		}
		defer loaded.Close()
		function, _ := loaded.Function(0)
		_, _ = state.Call(function, []Value{Integer(1), Integer(2)}, nil)
	})
}

package bytecode

import "testing"

func TestEveryOperationHasAShape(test *testing.T) {
	names := map[string]Operation{}
	for operation := Operation(1); operation < OperationCount; operation++ {
		name := shapes[operation].name
		if name == "" {
			test.Fatalf("operation %d has no shape", operation)
		}
		if other, taken := names[name]; taken {
			test.Fatalf("operations %d and %d are both named %s", other, operation, name)
		}
		names[name] = operation
	}
	if Operation(0).String() != "Unknown" || Operation(255).String() != "Unknown" {
		test.Fatal("an operation outside the table has a name")
	}
}

func TestListingNamesOperandsByKind(test *testing.T) {
	program, err := NewProgram([]Routine{{
		Registers: 3, Variadic: true,
		Captures:  []Capture{{Name: "_ENV"}},
		Constants: []Constant{TextConstant("x"), Integer(2)},
		Instructions: []Instruction{
			Encode(GetUpvalue, 0, 0, 0), Encode(GetTableConstant, 1, 0, 0),
			Encode(CompareJump, CompareLess|CompareConstant|CompareInvert, 1, 1), EncodeJump(1),
			Encode(Call, 1, 0, 1), Encode(Return, 1, 1, 0),
		},
	}})
	if err != nil {
		test.Fatal(err)
	}
	const expected = `routine 0: 3 registers, 0 parameters, variadic
    0  GetUpvalue r0 u0  ; _ENV
    1  GetTableConstant r1 r0 k0  ; "x"
    2  CompareJump not-less r1 k1  ; 2
    3  Jump -> 5
    4  Call r1 0 1
    5  Return r1 1
`
	if listing := program.Listing(); listing != expected {
		test.Fatalf("listing:\n%s\nexpected:\n%s", listing, expected)
	}
}

func TestWritesFollowsTheShape(test *testing.T) {
	cases := []struct {
		instruction Instruction
		register    int
		writes      bool
	}{
		{Encode(Add, 3, 1, 2), 3, true}, {Encode(Add, 3, 1, 2), 1, false},
		{Encode(SetTable, 3, 1, 2), 3, false}, {Encode(Call, 3, 1, 1), 5, true}, {Encode(Call, 3, 1, 1), 2, false},
		{EncodeBranch(NumericForLoop, 4, -2), 6, true}, {EncodeBranch(NumericForLoop, 4, -2), 7, false},
		{Encode(GenericForCall, 4, 2, 0), 5, false}, {Encode(GenericForCall, 4, 2, 0), 6, true},
		{EncodeBranch(ConsumeJumpIfTrue, 4, 1), 4, false},
	}
	for _, item := range cases {
		if item.instruction.Writes(item.register) != item.writes {
			test.Fatalf("%s writes register %d: expected %v", item.instruction.Operation(), item.register, item.writes)
		}
	}
}

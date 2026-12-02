package lua

import "testing"

// Both dispatch candidates execute exactly the same numeric bytecode and use the same scalar operations.
// This isolates dispatch; the complete interpreter is measured separately by BenchmarkKernel.
type dispatchMachine struct {
	registers    [5]Value
	instructions []Instruction
	constants    []Value
	position     int
	result       Value
}

func dispatchLoad(machine *dispatchMachine, instruction Instruction) bool {
	machine.registers[instruction.Destination()] = machine.constants[instruction.Index()]
	return false
}

func dispatchAdd(machine *dispatchMachine, instruction Instruction) bool {
	value, err := AddValues(machine.registers[instruction.Left()], machine.registers[instruction.Right()])
	if err != nil {
		panic(err)
	}
	machine.registers[instruction.Destination()] = value
	return false
}

func dispatchLess(machine *dispatchMachine, instruction Instruction) bool {
	value, err := LessThanValues(machine.registers[instruction.Left()], machine.registers[instruction.Right()])
	if err != nil {
		panic(err)
	}
	machine.registers[instruction.Destination()] = Boolean(value)
	return false
}

func dispatchConditional(machine *dispatchMachine, instruction Instruction) bool {
	if !machine.registers[instruction.Destination()].Truth() {
		machine.position += instruction.ConditionalDisplacement()
	}
	return false
}

func dispatchJump(machine *dispatchMachine, instruction Instruction) bool {
	machine.position += instruction.Displacement()
	return false
}

func dispatchReturn(machine *dispatchMachine, instruction Instruction) bool {
	machine.result = machine.registers[instruction.Destination()]
	return true
}

var dispatchFunctions = [256]func(*dispatchMachine, Instruction) bool{
	LoadConstant: dispatchLoad, Add: dispatchAdd, LessThan: dispatchLess,
	JumpIfFalse: dispatchConditional, Jump: dispatchJump, Return: dispatchReturn,
}

func runFunctionDispatch(machine *dispatchMachine) {
	for {
		instruction := machine.instructions[machine.position]
		machine.position++
		if dispatchFunctions[instruction.Operation()](machine, instruction) {
			return
		}
	}
}

func runSwitchDispatch(machine *dispatchMachine) {
	for {
		instruction := machine.instructions[machine.position]
		machine.position++
		switch instruction.Operation() {
		case LoadConstant:
			dispatchLoad(machine, instruction)
		case Add:
			dispatchAdd(machine, instruction)
		case LessThan:
			dispatchLess(machine, instruction)
		case JumpIfFalse:
			dispatchConditional(machine, instruction)
		case Jump:
			dispatchJump(machine, instruction)
		case Return:
			dispatchReturn(machine, instruction)
			return
		}
	}
}

func BenchmarkDispatch(benchmark *testing.B) {
	candidates := []struct {
		name string
		run  func(*dispatchMachine)
	}{
		{"Switch", runSwitchDispatch}, {"FunctionTable", runFunctionDispatch},
	}
	for _, candidate := range candidates {
		benchmark.Run(candidate.name, func(benchmark *testing.B) {
			machine := dispatchMachine{
				instructions: numericRoutine().Instructions,
				constants:    []Value{Integer(0), Integer(1)},
			}
			machine.registers[0] = Integer(benchmarkIterations)
			benchmark.ReportAllocs()
			benchmark.ResetTimer()
			for iteration := 0; iteration < benchmark.N; iteration++ {
				machine.position = 0
				candidate.run(&machine)
			}
			benchmark.StopTimer()
			if !machine.result.Equal(Integer(benchmarkIterations * (benchmarkIterations - 1) / 2)) {
				benchmark.Fatal("dispatch candidate returned incorrect result")
			}
		})
	}
}

func TestDispatchCandidatesAgree(test *testing.T) {
	for _, count := range []int64{0, 1, 31, 4096} {
		for _, run := range []func(*dispatchMachine){runSwitchDispatch, runFunctionDispatch} {
			machine := dispatchMachine{
				instructions: numericRoutine().Instructions,
				constants:    []Value{Integer(0), Integer(1)},
			}
			machine.registers[0] = Integer(count)
			run(&machine)
			if !machine.result.Equal(Integer(count * (count - 1) / 2)) {
				test.Fatal("dispatch semantics differ")
			}
		}
	}
}

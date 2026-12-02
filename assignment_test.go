package lua

import "testing"

var failedAssignments = []string{
	`value=value+nil`, `value=value-nil`, `value=value*nil`, `value=value/nil`,
	`value=value//0`, `value=value%0`, `value=-false`, `value=#false`,
	`value=value<false`, `value=value<=false`, `value=value..nil`, `value=value.missing`,
	`_ENV=nil; value=missing`, `value=false or (nil+1)`, `value=true and (nil+1)`,
	`value={value,nil+1}`, `value=(function() return nil+1 end)()`,
	// Register operands take the instruction forms without a constant operand.
	`local other; value=value+other`, `local other; value=value-other`, `local other; value=value*other`,
	`local other; value=other+value`, `local other; value=value<other`, `local other; value=value<=other`,
	`local other; value=other[value]`, `local other=0.5; value=other+{}`,
}

func assignmentFailureSource(assignment string) string {
	return `local read; return function() local value=23; read=function() return value end; ` +
		assignment + ` end,function() return read() end`
}

func TestFailedAssignmentPreservesCapturedLocal(test *testing.T) {
	for _, assignment := range failedAssignments {
		test.Run(assignment, func(test *testing.T) {
			state := newTestState(test)
			loaded, chunk := compileTestSource(test, state, assignmentFailureSource(assignment))
			functions, err := state.Call(chunk, nil, nil)
			if err != nil || len(functions) != 2 {
				test.Fatalf("assignment factory: %v", err)
			}
			retainTestValue(test, state, functions[1])
			if _, err := state.Call(functions[0], nil, nil); err == nil {
				test.Fatal("expected assignment failure")
			}
			loaded.Close()
			collectTestState(test, state)
			values, err := state.Call(functions[1], nil, nil)
			requireResults(test, values, []Value{Integer(23)}, err)
		})
	}
}

func TestCompiledNumericLoopInstructionBudget(test *testing.T) {
	program, err := Compile("numeric.lua", sourceWorkloads["WhileLoop"])
	if err != nil {
		test.Fatal(err)
	}
	// The source compiler must not silently reintroduce assignment temporaries.
	// Count the backward branch's loop body, rather than pinning the entire encoding.
	for _, instructionSet := range program.code.Routines {
		for _, instruction := range instructionSet.Instructions {
			if instruction.Operation() != Jump || instruction.Displacement() >= 0 {
				continue
			}
			if instructions := -instruction.Displacement(); instructions > 5 {
				test.Fatalf("numeric loop executes %d instructions, want at most 5", instructions)
			}
			return
		}
	}
	test.Fatal("numeric workload has no loop")
}

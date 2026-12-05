package lua

import (
	"fmt"
	"strings"
	"testing"
)

func TestConstantOperandsSurviveOpenResultWindows(test *testing.T) {
	state := newTestState(test)
	_, chunk := compileTestSource(test, state, `
		local function pass(...) return ... end
		return function(...)
			local count,total=0,0
			repeat
				local items={pass(...)}
				total=total+items[600]
				count=count+1
			until count==3
			return total
		end
	`)
	functions, err := state.Call(chunk, nil, nil)
	if err != nil || len(functions) != 1 {
		test.Fatalf("loop factory: %v", err)
	}
	arguments := make([]Value, 600)
	for index := range arguments {
		arguments[index] = Integer(int64(index))
	}
	values, err := state.Call(functions[0], arguments, nil)
	requireResults(test, values, []Value{Integer(1797)}, err)
}

func TestConstantOperandsAtRegisterLimit(test *testing.T) {
	var source strings.Builder
	// a function has at most 200 locals: the rest of the registers are the arguments of a call,
	// the last of which is computed in the highest register there is.
	source.WriteString("local function last(...) local values = {...}; return values[#values] end; local ")
	for index := 0; index < 199; index++ {
		if index != 0 {
			source.WriteByte(',')
		}
		fmt.Fprintf(&source, "value%d", index)
	}
	source.WriteString("; value0=0; while value0<2 do value0=last(" + strings.Repeat("0,", 54) +
		"value0+1) end; return value0")
	state := newTestState(test)
	_, function := compileTestSource(test, state, source.String())
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(2)}, err)
}

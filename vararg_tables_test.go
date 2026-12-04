package lua

import (
	"errors"
	"testing"
)

// a vararg table that is only indexed is never created: reading it allocates nothing.
func TestIndexedVarargTableIsNotCreated(test *testing.T) {
	state := newTestState(test)
	function := librarySource(test, state, `local function read(...t) return t.n + t[1] + t[2] + (t[9] or 0) end
		read(1, 2)
		local before = collectgarbage("count")
		local total = 0
		for index = 1, 1000 do total = total + read(index, 2, 3) end
		return collectgarbage("count") - before, total`)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Float(0), Integer(1000*1001/2 + 5000)}, err)
}

// a nested function with its own vararg table compiles twice when the table is needed. the
// routines of the abandoned attempt must not remain in the program.
func TestAbandonedVarargCompilationLeavesNoRoutines(test *testing.T) {
	program, err := Compile("nested.lua", `return function(...a)
		local function inner(...b) return function() return b end end
		return a, inner
	end`)
	if err != nil {
		test.Fatal(err)
	}
	if count := len(program.code.Routines); count != 4 {
		test.Fatalf("%d routines for a chunk and three functions", count)
	}
}

func TestVarargTablesUnderCollection(test *testing.T) {
	source := `local function keep(...t) local junk = {}; t[#t + 1] = "end"; t.n = t.n + 1; return ... end
		local function count(...t) local junk = {t}; return select("#", ...) + t.n end
		local out = {}
		for round = 1, 200 do
			local a, b, c = keep({round}, "s" .. round)
			out[#out + 1] = a[1] .. b .. c .. count(round, {}, nil)
		end
		return table.concat(out, ","), #out`
	reference := newTestState(test)
	expected, err := reference.Call(librarySource(test, reference, source), nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	want, _ := reference.Text(expected[0])
	state := newTestState(test)
	state.collection.stress = true
	values, err := state.Call(librarySource(test, state, source), nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	if text, _ := state.Text(values[0]); text != want || values[1] != Integer(200) {
		test.Fatalf("got %q", text)
	}
	verifyHeap(test, state)
}

// the table a function is given for its extra arguments is charged like any other.
func TestVarargTableIsBoundedByMemory(test *testing.T) {
	state := limitedState(test, 1<<20)
	function := librarySource(test, state, `local function hold(...t) return t end
		local kept = {}
		for index = 1, 100000 do kept[index] = hold(1, 2, 3, 4, 5, 6, 7, 8) end`)
	if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrMemoryLimit) {
		test.Fatalf("error %v, want the memory limit", err)
	}
}

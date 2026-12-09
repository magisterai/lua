package lua

import (
	"errors"
	"math"
	"testing"

	"github.com/magisterai/lua/internal/benchmarks"
)

// The budget is part of the sandbox contract: these are the exact units each workload consumes.
// One unit is one instruction or one host activation; a fused comparison and its branch are one.
// A change here alters what untrusted code can execute under a given limit.
var exactInstructionBudgets = map[string]uint64{
	"Numeric": 8199, "Array": 12294, "Field": 12294, "LuaCall": 28679, "HostCall": 24583,
	"WhileLoop": 12293, "Float": 8202, "Branches": 21851, "ArrayWrite": 20486, "HashMiss": 16390,
	"Sparse": 20486, "GenericFor": 12301, "ClosureCall": 32775, "MethodCall": 36874, "TailCall": 774,
	"Varargs": 45063, "MultipleResults": 36871, "StringCompare": 12296, "ClosureAllocation": 1159,
	"TableAllocation": 775, "ShortStrings": 647, "LongStrings": 520, "ProtectedSuccess": 49159,
	"ProtectedFailure": 3847, "HostReentry": 36871, "StringByte": 36870, "StringFind": 19462,
	"StringFormat": 11270, "StringGmatch": 18950, "StringGsub": 6150, "StringMatch": 11270, "StringMethod": 24582,
	"StringSub": 53254, "StringUpper": 7174, "TableFields": 40966, "TableList": 45062, "TableAppend": 20487,
	"CoroutineWrap": 13319, "CoroutineSwitch": 57355,
}

func budgetWorkloads(test *testing.T) map[string]kernelWorkload {
	workloads := make(map[string]kernelWorkload)
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		workloads[name] = prepareSourceWorkload(test, name)
	}
	for _, lifecycle := range []bool{false, true} {
		for _, specification := range extendedWorkloads(lifecycle) {
			workloads[specification.Name] = prepareExtendedWorkload(test, specification)
		}
	}
	for _, name := range []string{"ProtectedSuccess", "ProtectedFailure", "HostReentry"} {
		workloads[name] = prepareControlWorkload(test, benchmarks.Find(name))
	}
	return workloads
}

func TestInstructionBudgetIsExact(test *testing.T) {
	workloads := budgetWorkloads(test)
	if len(workloads) != len(exactInstructionBudgets) {
		test.Fatalf("budget table covers %d of %d workloads", len(exactInstructionBudgets), len(workloads))
	}
	for name, workload := range workloads {
		budget := exactInstructionBudgets[name]
		if err := workload.state.SetLimits(budget-1, 10_000); err != nil {
			test.Fatal(err)
		}
		if _, err := workload.state.Call(workload.function, workload.arguments, nil); !errors.Is(
			err, ErrInstructionLimit) {
			test.Fatalf("%s ran within %d units: %v", name, budget-1, err)
		}
		if thread := &workload.state.thread; len(thread.frames) != 0 || thread.stackTop != 0 || thread.executing {
			test.Fatalf("%s left execution state after exhausting its budget", name)
		}
		if err := workload.state.SetLimits(budget, 10_000); err != nil {
			test.Fatal(err)
		}
		values, err := workload.state.Call(workload.function, workload.arguments, nil)
		requireResults(test, values, []Value{Integer(workload.expected)}, err)
	}
}

// Every operation has one interpreter case, which may apply an inlined rule before calling the
// complete operation. This compares both instruction forms against the complete operations
// for operand kinds that take each route: decided inline, completed out of line, or rejected.
func TestInterpreterMatchesCompleteOperations(test *testing.T) {
	state := newTestState(test)
	text := func(contents string) Value {
		value, err := state.String(contents)
		if err != nil {
			test.Fatal(err)
		}
		return value
	}
	operands := []Value{
		Integer(0), Integer(1), Integer(-1), Integer(5), Integer(math.MaxInt64), Integer(math.MinInt64),
		Float(0.5), Float(1), Float(5), Float(math.Copysign(0, -1)), Float(0x1p63), Float(math.Inf(1)),
		Float(math.NaN()), text("a"), text("b"), Nil(), Boolean(true), newTestTable(test, state, 0),
	}
	truth := func(compare func(left, right Value) (bool, error)) func(left, right Value) (Value, error) {
		return func(left, right Value) (Value, error) {
			holds, err := compare(left, right)
			return Boolean(holds), err
		}
	}
	equal := truth(func(left, right Value) (bool, error) { return left.Equal(right), nil })
	operations := []struct {
		operator string
		complete func(left, right Value) (Value, error)
		branches bool
	}{
		{"+", AddValues, false}, {"-", SubtractValues, false}, {"*", MultiplyValues, false},
		{"<", truth(state.lessThan), true}, {"<=", truth(state.lessEqual), true}, {"==", equal, true},
	}
	for _, operation := range operations {
		sources := map[string]Value{"return function(left,right) return left" + operation.operator + "right end": Nil()}
		if operation.branches {
			sources["return function(left,right) if left"+operation.operator+
				"right then return true end return false end"] = Nil()
			sources["return function(left) if left"+operation.operator+
				"5 then return true end return false end"] = Integer(5)
		} else {
			sources["return function(left) return left"+operation.operator+"5 end"] = Integer(5)
		}
		for source, constant := range sources {
			_, chunk := compileTestSource(test, state, source)
			created, err := state.Call(chunk, nil, nil)
			if err != nil || len(created) != 1 {
				test.Fatalf("%s: %v", source, err)
			}
			function := retainTestValue(test, state, created[0])
			for _, left := range operands {
				for _, right := range operands {
					if constant.Kind() != NilKind {
						right = constant
					}
					expected, expectedErr := operation.complete(left, right)
					callee, _ := function.Value()
					values, err := state.Call(callee, []Value{left, right}, nil)
					if (err != nil) != (expectedErr != nil) || err == nil && (len(values) != 1 || values[0] != expected) {
						test.Fatalf("%s with %#v, %#v = %#v, %v; want %#v, %v",
							source, left, right, values, err, expected, expectedErr)
					}
					var failure *Error
					if errors.As(err, &failure) {
						failure.Close()
					}
				}
			}
		}
	}
}

// Every frame base must address a complete register window: the interpreter converts the active
// frame's registers to a fixed-size array. Growth through calls, variable arguments, open results,
// and host results must all preserve that storage beyond the live top.
func TestStackKeepsRegisterWindow(test *testing.T) {
	state := newTestState(test)
	checks := 0
	verify := func() {
		thread := &state.thread
		if len(thread.stack) < thread.stackTop+registerWindow {
			test.Fatalf("stack of %d slots has no register window beyond top %d", len(thread.stack), thread.stackTop)
		}
		for _, frame := range thread.frames {
			if frame.base > thread.stackTop {
				test.Fatalf("frame base %d is above the live top %d", frame.base, thread.stackTop)
			}
		}
		checks++
	}
	probe, err := state.NewHostFunction(func(call CallContext) (int, error) {
		verify()
		if err := call.SetResult(255, Integer(1)); err != nil {
			return 0, err
		}
		verify()
		return 256, nil
	})
	if err != nil {
		test.Fatal(err)
	}
	function := compileControlSource(test, state, `
		local function descend(depth, first, second)
			local held = depth
			local function read() return held end
			if depth == 0 then return select_all(probe()) end
			return descend(depth - 1, first, second) + read() - held
		end
		local function spread(...) return ... end
		local function widen(count, ...)
			if count == 0 then return probe(...) end
			return widen(count - 1, count, ...)
		end
		local total = descend(1500, 1, 2)
		local list = {spread(widen(200))}
		return total + #list`, map[string]Value{"probe": probe, "select_all": func() Value {
		// Sums a host result list so the open results cross the fixed register window.
		sum, err := state.NewHostFunction(func(call CallContext) (int, error) {
			verify()
			return 1, call.SetResult(0, Integer(int64(call.ArgumentCount())))
		})
		if err != nil {
			test.Fatal(err)
		}
		return sum
	}()})
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(256 + 256)}, err)
	verify()
	if checks < 6 {
		test.Fatalf("only %d stack checks ran", checks)
	}
}

// Small register windows enter through enterFixed and larger ones through the general entry.
// Both must pass arguments, nil-fill missing parameters, and present unwritten registers as nil
// even when the storage below them holds stale values.
func TestCalleeRegistersStartNil(test *testing.T) {
	for _, registers := range []int{2, fixedEntryRegisters, fixedEntryRegisters + 1, registerWindow} {
		state := newTestState(test)
		thread := &state.thread
		thread.resizeStack(3 * registerWindow)
		for index := range thread.stack {
			thread.stack[index] = Integer(7)
		}
		thread.stackTop = 0
		function := loadTestProgram(test, state, []Routine{
			{Registers: 3, Instructions: []Instruction{EncodeIndexed(LoadFunction, 0, 1), Encode(Call, 0, 0, 2),
				Encode(Return, 0, 2, 0)}},
			{Registers: registers, Parameters: 1, Instructions: []Instruction{
				Encode(Return, uint8(registers-2), 2, 0)}},
		})
		values, err := state.Call(function, nil, nil)
		requireResults(test, values, []Value{Nil(), Nil()}, err)

		_, chunk := compileTestSource(test, state, wideCalleeSource(registers-2))
		created, err := state.Call(chunk, nil, nil)
		if err != nil || len(created) != 1 {
			test.Fatalf("%d registers: %v", registers, err)
		}
		values, err = state.Call(created[0], []Value{Integer(10)}, nil)
		requireResults(test, values, []Value{Integer(55)}, err)
	}
}

// A new thread's first call asks for stack storage twice: for its arguments, then for its registers.
// Headroom in the first allocation must cover the second request.
func TestFirstCallAllocatesStackOnce(test *testing.T) {
	state := newTestState(test)
	_, chunk := compileTestSource(test, state, `local first, second = 1, 2; return first + second`)
	values, err := state.Call(chunk, nil, nil)
	requireResults(test, values, []Value{Integer(3)}, err)
	if capacity := cap(state.thread.stack); capacity >= 2*registerWindow {
		test.Fatalf("first call left %d stack slots: the stack was allocated more than once", capacity)
	}
}

// The instruction loop keeps the budget in a local. An instruction that fails must store it before
// leaving, or protected code could run unbounded work by failing afterwards.
func TestFailingInstructionsStillConsumeBudget(test *testing.T) {
	state := newTestState(test)
	function := compileControlSource(test, state, `
		local function fail(count)
			local index = 0
			while index < count do index = index + 1 end
			return nil + index
		end
		local caught = 0
		while caught < 20 do
			if not pcall(fail, 1000) then caught = caught + 1 end
		end
		return caught`, nil)
	values, err := state.Call(function, nil, nil)
	requireResults(test, values, []Value{Integer(20)}, err)
	// Twenty failures each follow a thousand iterations of at least two instructions.
	if err := state.SetLimits(20_000, 100); err != nil {
		test.Fatal(err)
	}
	if _, err := state.Call(function, nil, nil); !errors.Is(err, ErrInstructionLimit) {
		test.Fatalf("failing instructions ran without consuming their budget: %v", err)
	}
}

// Loading variable arguments can move the stack. The frame must then address the new storage:
// a value written through a stale register window would never reach the caller.
func TestRegistersFollowStackGrowth(test *testing.T) {
	state := newTestState(test)
	_, chunk := compileTestSource(test, state, `return function(...)
		local packed = {...}
		local count = #packed
		return count, packed[count], (...)
	end`)
	created, err := state.Call(chunk, nil, nil)
	if err != nil || len(created) != 1 {
		test.Fatalf("factory: %v", err)
	}
	arguments := make([]Value, 5000)
	for index := range arguments {
		arguments[index] = Integer(int64(index + 1))
	}
	before := cap(state.thread.stack)
	values, err := state.Call(created[0], arguments, nil)
	requireResults(test, values, []Value{Integer(5000), Integer(5000), Integer(1)}, err)
	if cap(state.thread.stack) == before {
		test.Fatal("the call did not grow the stack, so it did not exercise relocation")
	}
}

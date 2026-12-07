package lua

import (
	"testing"

	"github.com/magisterai/lua/internal/conformance"
)

// encodeResults writes results in the form the reference's results are recorded in.
func encodeResults(state *State, values []Value) string {
	var results conformance.Results
	for _, value := range values {
		switch value.Kind() {
		case NilKind:
			results.Nil()
		case BooleanKind:
			results.Boolean(value.Truth())
		case IntegerKind:
			integer, _ := value.Integer()
			results.Integer(integer)
		case FloatKind:
			number, _ := value.Float()
			results.Float(number)
		case StringKind:
			text, _ := state.Text(value)
			results.String(text)
		default:
			panic("differential cases must return scalar values")
		}
	}
	return results.Text()
}

// The reference interpreter is optional and is never an ordinary test dependency.
func TestReferenceConformance(test *testing.T) {
	executable := conformance.ReferenceExecutable(test)
	examples := append([]sourceCase(nil), sourceCases...)
	for _, name := range []string{"Numeric", "Array", "Field", "LuaCall", "HostCall"} {
		arguments := "4096"
		setup := ""
		switch name {
		case "Array":
			setup = "local items={}; local i=1; while i<=4096 do items[i]=i; i=i+1 end; "
			arguments = "items,4096"
		case "Field":
			arguments = "{field=7},4096"
		case "HostCall":
			arguments = "4096,function(value) return value+1 end"
		}
		examples = append(examples, sourceCase{name: "workload " + name,
			source: "local function create() " + sourceWorkloads[name] +
				" end; local run=create(); " + setup + "return run(" + arguments + ")"})
	}
	for _, source := range []string{
		`return nil+1`, `local f=nil; return f()`, `local t={}; t[nil]=1`, `return 1//0`,
		`return "a\0b\255\x00"`, `return -0.0, 0x1p-100, 1e300, 0x10000000000000001`,
		`local function f(...) return ... end; return f(1,nil,3)`,
	} {
		examples = append(examples, sourceCase{name: source, source: source})
	}
	for _, example := range examples {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			_, function := compileTestSource(test, state, example.source)
			values, err := state.Call(function, nil, nil)
			actual := conformance.Failure
			if err == nil {
				actual = encodeResults(state, values)
			}
			conformance.RequireReferenceOutput(test, executable, example.source, actual)
		})
	}
}

func TestReferenceFailedAssignments(test *testing.T) {
	executable := conformance.ReferenceExecutable(test)
	for _, assignment := range failedAssignments {
		test.Run(assignment, func(test *testing.T) {
			source := "local function create() " + assignmentFailureSource(assignment) +
				" end; local write,read=create(); local success=pcall(write); return success,read()"
			conformance.RequireReferenceOutput(test, executable, source, "boolean:false\ninteger:23\n")
		})
	}
}

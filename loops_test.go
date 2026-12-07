package lua

import (
	"errors"
	"math"
	"testing"

	"github.com/magisterai/lua/internal/conformance"
)

var loopCases = []sourceCase{
	{"ascending", `local total=0; for index=1,10 do total=total+index end; return total`, []Value{Integer(55)}},
	{"descending", `local text=""; for index=3,1,-1 do text=text..index end; return text`, nil},
	{"step", `local total=0; for index=1,10,3 do total=total+index end; return total`, []Value{Integer(22)}},
	{"empty ranges", `local count=0; for _=1,0 do count=count+1 end; for _=1,2,-1 do count=count+1 end
		for _=0.5,0 do count=count+1 end; return count`, []Value{Integer(0)}},
	{"float loop", `local total=0; for value=1,2,0.25 do total=total+value end; return total`, []Value{Float(7.5)}},
	{"float start integer step", `local kinds=0; for value=1.0,3 do kinds=kinds+value end; return kinds`,
		[]Value{Float(6)}},
	{"float limit integer loop", `local last; for value=1,3.7 do last=value end; return last`, []Value{Integer(3)}},
	{"float limit descending", `local last; for value=3,1.2,-1 do last=value end; return last`, []Value{Integer(2)}},
	{"huge limits clip", `local count=0; for _=1,1e300 do count=count+1; if count==3 then break end end
		for _=1,-1e300 do count=count+1 end; for _=1,1e300,-1 do count=count+1 end; return count`,
		[]Value{Integer(3)}},
	{"no overflow at maximum", `local count=0; for value=math.maxinteger-2,math.maxinteger do count=count+1 end
		return count`, nil},
	{"no overflow at minimum", `local count=0
		for value=math.mininteger+2,math.mininteger,-1 do count=count+1 end; return count`, nil},
	{"large stride", `local count=0; for value=math.mininteger,math.maxinteger,math.maxinteger do
		count=count+1 end; return count`, nil},
	{"minimum stride", `local count=0; for value=0,math.mininteger,math.mininteger do count=count+1 end
		return count`, nil},
	{"bounds evaluated once", `local calls=0; local function limit() calls=calls+1; return 3 end
		local total=0; for index=1,limit() do total=total+index end; return total,calls`,
		[]Value{Integer(6), Integer(1)}},
	{"fresh variable each iteration", `local readers={}
		for index=1,3 do readers[index]=function() return index end end
		return readers[1](),readers[2](),readers[3]()`, []Value{Integer(1), Integer(2), Integer(3)}},
	{"break closes captures", `local read; for index=1,5 do read=function() return index end
		if index==2 then break end end; return read()`, []Value{Integer(2)}},
	{"nested loops and shadowing", `local total=0; for index=1,3 do for index=index,3 do total=total+index end end
		return total`, []Value{Integer(14)}},
	{"loop variable is local", `local index=99; for index=1,2 do end; return index`, []Value{Integer(99)}},
	{"zero step", `return (pcall(function() for _=1,2,0 do end end))`, []Value{Boolean(false)}},
	{"zero float step", `return (pcall(function() for _=1,2,0.0 do end end))`, []Value{Boolean(false)}},
	{"non-numeric bounds", `local function try(first,last,step) return pcall(function()
		for _=first,last,step do end end) end
		return (try("a",1,1)),(try(1,{},1)),(try(1,2,true)),(try(1.5,nil,1))`, nil},
	{"ipairs", `local total,count=0,0; for index,value in ipairs({10,20,30,nil,50}) do
		total=total+index*value; count=count+1 end; return total,count`, []Value{Integer(140), Integer(3)}},
	{"pairs", `local keys,total=0,0; for key,value in pairs({a=1,b=2,7,8}) do
		keys=keys+1; total=total+value end; return keys,total`, []Value{Integer(4), Integer(18)}},
	{"next", `local source={x=5}; local key,value=next(source); return key,value,next(source,key),next({})`,
		nil},
	{"pairs with removal", `local items={}; for index=1,20 do items["key"..index]=index end
		local total=0; for key,value in pairs(items) do total=total+value; items[key]=nil end
		return total,next(items)`, nil},
	{"custom iterator", `local function range(limit) return function(_,current)
		if current<limit then return current+1,current*2 end end,nil,0 end
		local total=0; for index,double in range(4) do total=total+index+double end; return total`,
		[]Value{Integer(22)}},
	{"iterator state and extra variables", `local function step(state,control)
		if control<state then return control+1 end end
		local seen=0; for first,second,third in step,3,0 do
			if second==nil and third==nil then seen=seen+first end end; return seen`, []Value{Integer(6)}},
	{"generic closes captures", `local readers={}; for index,value in ipairs({"a","b"}) do
		readers[index]=function() return value end end; return readers[1](),readers[2]()`, nil},
	{"generic break", `local last; for index in ipairs({1,2,3,4}) do last=index; if index==2 then break end end
		return last`, []Value{Integer(2)}},
	{"iterator failure", `return (pcall(function() for _ in nil do end end))`, []Value{Boolean(false)}},
	{"loop in vararg function", `local function sum(...) local total=0
		for _,value in ipairs({...}) do total=total+value end; return total end; return sum(1,2,3,4)`,
		[]Value{Integer(10)}},
}

func loopEnvironment(test *testing.T, state *State) map[string]Value {
	limits := newTestTable(test, state, 0)
	for name, value := range map[string]int64{"maxinteger": math.MaxInt64, "mininteger": math.MinInt64} {
		key, err := state.String(name)
		if err != nil {
			test.Fatal(err)
		}
		requireSet(test, state, limits, key, Integer(value))
	}
	return map[string]Value{"math": limits}
}

func TestLoops(test *testing.T) {
	for _, example := range loopCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, example.source, loopEnvironment(test, state))
			values, err := state.Call(function, nil, nil)
			if err != nil {
				test.Fatal(err)
			}
			if example.expected != nil {
				requireResults(test, values, example.expected, nil)
			}
			collectTestState(test, state)
		})
	}
}

func TestReferenceLoops(test *testing.T) {
	executable := conformance.ReferenceExecutable(test)
	for _, example := range loopCases {
		test.Run(example.name, func(test *testing.T) {
			state := newTestState(test)
			function := compileControlSource(test, state, example.source, loopEnvironment(test, state))
			values, err := state.Call(function, nil, nil)
			if err != nil {
				test.Fatal(err)
			}
			conformance.RequireReferenceOutput(test, executable, example.source, encodeResults(state, values))
		})
	}
}

func TestLoopControlVariableIsReadOnly(test *testing.T) {
	for _, source := range []string{
		`for index=1,2 do index=3 end`, `for index=1,2 do local function change() index=3 end end`,
		`for key,value in pairs({}) do key=1 end`, `for index=1,2 do index,other=1,2 end`,
		`for index=1,2 do for inner=1,2 do index=inner end end`,
	} {
		if _, err := Compile("constant.lua", source); err == nil {
			test.Errorf("accepted assignment to a loop control variable: %s", source)
		}
	}
	for _, source := range []string{
		`for key,value in pairs({}) do value=1 end`, `for index=1,2 do local index=index; index=3 end`,
	} {
		if _, err := Compile("variable.lua", source); err != nil {
			test.Errorf("rejected a valid assignment: %s: %v", source, err)
		}
	}
}

func TestLoopErrorsAreIdentifiable(test *testing.T) {
	state := newTestState(test)
	for source, expected := range map[string]error{
		`for _=1,2,0 do end`: ErrLoopStepZero, `for _="a",2 do end`: ErrLoopNumberExpected,
		`for _ in 5 do end`: ErrFunctionExpected,
	} {
		_, function := compileTestSource(test, state, source)
		_, err := state.Call(function, nil, nil)
		if !errors.Is(err, expected) {
			test.Errorf("%s: %v, want %v", source, err, expected)
		}
		var failure *Error
		if errors.As(err, &failure) {
			failure.Close()
		}
	}
}

package lua_test

import (
	"fmt"

	"magisterai/lua"
	"magisterai/lua/library"
)

// a host compiles a chunk once, gives a state the libraries it should have and a function of
// its own, and calls the chunk.
func Example() {
	program, err := lua.Compile("total.lua", `
		local total = 0
		for _, number in ipairs({...}) do total = total + double(number) end
		return ("total"):upper(), total
	`)
	if err != nil {
		panic(err)
	}
	state := lua.NewState()
	defer state.Close()
	environment, _ := state.NewTable(0)
	if err := state.OpenBase(environment); err != nil {
		panic(err)
	}
	if err := library.OpenString(state, environment); err != nil {
		panic(err)
	}
	double, _ := state.NewHostFunction(func(call lua.CallContext) (int, error) {
		number, _ := call.Argument(0).Integer()
		return 1, call.SetResult(0, lua.Integer(2*number))
	})
	name, _ := state.String("double")
	if err := state.Set(environment, name, double); err != nil {
		panic(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		panic(err)
	}
	defer loaded.Close()
	chunk, _ := loaded.Function(0)
	results, err := state.Call(chunk, []lua.Value{lua.Integer(1), lua.Integer(2), lua.Integer(3)}, nil)
	if err != nil {
		panic(err)
	}
	label, _ := state.Text(results[0])
	total, _ := results[1].Integer()
	fmt.Println(label, total)
	// Output: TOTAL 12
}

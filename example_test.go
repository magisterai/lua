package lua_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/magisterai/lua"
	"github.com/magisterai/lua/library"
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
	// the script gets the base library, the string library, and one function of the host's.
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"double": func(call lua.CallContext) (int, error) {
				number, _ := call.Argument(0).Integer()
				return call.Return(lua.Integer(2 * number))
			},
		})
	})
	environment, err := state.NewEnvironment(lua.Base, library.String, host)
	if err != nil {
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

// a host runs a script it does not trust: with the libraries it lists and one function of its
// own, within limits, and under a deadline. the script never returns, and the host is told that
// its time ran out and where it was.
func Example_bounded() {
	program, err := lua.Compile("tool.lua", `
		local total = 0
		while true do total = total + price("widget") end
	`)
	if err != nil {
		panic(err)
	}
	state := lua.NewState()
	defer state.Close()
	// the deadline is what bounds this script, so the limit of instructions is set out of its
	// way. the script may hold eight megabytes and call two hundred functions deep.
	if err := state.SetLimits(1<<40, 200); err != nil {
		panic(err)
	}
	if err := state.SetMemoryLimit(8 << 20); err != nil {
		panic(err)
	}
	host := lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"price": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(3)) },
		})
	})
	// no io, no os, no debug, no require: the script has what is listed here.
	environment, err := state.NewEnvironment(lua.Base, library.String, library.Table, host)
	if err != nil {
		panic(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		panic(err)
	}
	defer loaded.Close()
	chunk, _ := loaded.Function(0)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err = state.CallWithContext(ctx, chunk, nil, nil)
	fmt.Println(errors.Is(err, context.DeadlineExceeded))
	fmt.Println(strings.Contains(lua.Traceback(err), "tool.lua:3: in main chunk"))
	// Output:
	// true
	// true
}

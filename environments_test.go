package lua_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/magisterai/lua"
)

func functions(named map[string]lua.HostFunction) func(*lua.State, lua.Value) error {
	return func(state *lua.State, members lua.Value) error { return state.SetFunctions(members, named) }
}

// names in a table have no fixed traversal order. when several names refer to a function,
// a call through pcall reports the last name in alphabetical order after filtering.
func TestLibraryFunctionAliasesAfterFiltering(test *testing.T) {
	check := func(call lua.CallContext) (int, error) {
		_, err := call.IntegerArgument(0)
		return 0, err
	}
	named := make(map[string]lua.HostFunction)
	for index := range 64 {
		named[fmt.Sprintf("check%d", index)] = check
	}
	tools := lua.NewLibrary("tools", func(state *lua.State, members lua.Value) error {
		if err := state.SetFunctions(members, named); err != nil {
			return err
		}
		key, err := state.String("check0")
		if err != nil {
			return err
		}
		function, err := state.Get(members, key)
		if err != nil {
			return err
		}
		for _, alias := range []string{"removed", "number"} {
			key, err := state.String(alias)
			if err != nil {
				return err
			}
			if err := state.Set(members, key, function); err != nil {
				return err
			}
		}
		return state.Set(members, lua.Integer(1), function)
	})
	state, environment := newEnvironment(test, lua.Base, tools.Without("removed"))
	results, err := runHostSource(test, state, environment, `
		assert(tools.removed == nil and tools.check63 and tools[1] == tools.number)
		return select(2, pcall(tools.check0, {}))`)
	if err != nil {
		test.Fatal(err)
	}
	const expected = "bad argument #1 to 'tools.number' (number expected, got table)"
	if text := hostText(test, state, results[0]); text != expected {
		test.Fatalf("unexpected function name in %q", text)
	}
}

func TestLibraryTablesAndFunctionsArePrivateToEachEnvironment(test *testing.T) {
	tools := lua.NewLibrary("tools", functions(map[string]lua.HostFunction{
		"read":  func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(1)) },
		"write": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(2)) },
	}))
	state, first := newEnvironment(test, lua.Base, tools)
	results, err := runHostSource(test, state, first, `
		read = tools.read
		tools.read = tools.write
		return read`)
	if err != nil {
		test.Fatal(err)
	}
	second, err := state.NewEnvironment(lua.Package(nil), lua.Base, tools, tools.Only("read"))
	if err != nil {
		test.Fatal(err)
	}
	other, err := runHostSource(test, state, second, `
		assert(package.loaded.tools == tools and package.loaded[""] == nil)
		assert(tools.write == nil and tools.read() == 1)
		return tools.read`)
	if err != nil {
		test.Fatal(err)
	}
	if results[0] == other[0] {
		test.Fatal("two environments share a library function")
	}
}

func newEnvironment(test *testing.T, libraries ...lua.Library) (*lua.State, lua.Value) {
	test.Helper()
	state := lua.NewState()
	test.Cleanup(func() { state.Close() })
	environment, err := state.NewEnvironment(libraries...)
	if err != nil {
		test.Fatal(err)
	}
	return state, environment
}

func TestALibraryOfTheHostsOwn(test *testing.T) {
	shapes := lua.NewLibrary("shapes", func(state *lua.State, members lua.Value) error {
		if err := state.SetStringMethods(members); err != nil {
			return err
		}
		return state.SetFunctions(members, map[string]lua.HostFunction{
			"area": func(call lua.CallContext) (int, error) {
				side, err := call.IntegerArgument(0)
				return 1, errors.Join(err, call.SetResult(0, lua.Integer(side*side)))
			},
		})
	})
	state, environment := newEnvironment(test, lua.Base, shapes)
	results, err := runHostSource(test, state, environment, `
		return shapes.area(4), select(2, pcall(shapes.area, {})), ("5"):area(), "10" + 1, -"2", shapes`)
	if err != nil {
		test.Fatal(err)
	}
	if text := hostText(test, state, results[1]); text != "bad argument #1 to 'shapes.area' (number expected, got table)" {
		test.Fatalf("a library function called from a host function is named %q", text)
	}
	for index, expected := range map[int]int64{0: 16, 2: 25, 3: 11, 4: -2} {
		if integer, _ := results[index].Integer(); integer != expected {
			test.Fatalf("result %d: %d, expected %d", index, integer, expected)
		}
	}
	members := results[5]
	metatable, _ := state.Metatable(results[1])
	if metatable.Kind() != lua.TableKind || state.Metamethod(results[1], "__index") != members {
		test.Fatal("a string's metatable does not lead to the methods given")
	}
	if state.Metamethod(results[1], "__never") != lua.Nil() || state.Metamethod(members, "__index") != lua.Nil() {
		test.Fatal("a metamethod was reported where there is none")
	}
}

func TestAnEnvironmentHasTheMembersChosen(test *testing.T) {
	tools := lua.NewLibrary("tools", functions(map[string]lua.HostFunction{
		"one": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(1)) },
		"two": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(2)) },
		"six": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(6)) },
	}))
	replacement := lua.NewLibrary("", functions(map[string]lua.HostFunction{
		"type": func(call lua.CallContext) (int, error) { return call.ReturnString("replaced") },
	}))
	state, environment := newEnvironment(test, lua.Base.Only("_G", "next", "pairs", "type", "select", "pcall"),
		tools.Without("six"), tools.Only("one", "two").Without("one"), replacement)
	results, err := runHostSource(test, state, environment, `
		local names = {}
		for name in pairs(_G) do names[#names + 1] = name end
		local count = 0
		for _ in pairs(tools) do count = count + 1 end
		return #names, count, tools.two(), type(1), _G == _ENV, select(2, pcall(tools.two, 1))`)
	if err != nil {
		test.Fatal(err)
	}
	for index, expected := range map[int]int64{0: 7, 1: 1, 2: 2} {
		if integer, _ := results[index].Integer(); integer != expected {
			test.Fatalf("result %d: %d, expected %d", index, integer, expected)
		}
	}
	if hostText(test, state, results[3]) != "replaced" || !results[4].Truth() {
		test.Fatal("a later library did not replace the global of an earlier one, or _G is not the environment")
	}
}

// a name the library does not have is refused, where pruning by hand would quietly leave a
// script with what a misspelling was meant to withhold.
func TestChoosingAMemberALibraryLacksIsAnError(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	tools := lua.NewLibrary("tools", functions(map[string]lua.HostFunction{
		"one": func(call lua.CallContext) (int, error) { return 0, nil },
	}))
	for expected, library := range map[string]lua.Library{
		`no global "laod" in the library it is chosen from`:  lua.Base.Without("laod"),
		`no global "asert" in the library it is chosen from`: lua.Base.Only("pairs", "asert"),
		`no "won" in the tools library`:                      tools.Without("won"),
		`no "one" in the tools library`:                      tools.Without("one").Only("one"),
		`library has nothing to open`:                        {},
	} {
		if _, err := state.NewEnvironment(lua.Base, library); err == nil || err.Error() != expected {
			test.Errorf("error %v, expected %s", err, expected)
		}
	}
	// a choice makes a new library and leaves the one it was made from whole.
	if _, err := state.NewEnvironment(tools); err != nil {
		test.Fatal(err)
	}
}

// what load compiles has the globals of the environment its base library went into, whichever
// environment was made last, and load keeps that environment alive.
func TestLoadKeepsToItsEnvironment(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	first, err := state.NewEnvironment(lua.Base)
	if err != nil {
		test.Fatal(err)
	}
	second, err := state.NewEnvironment(lua.Base)
	if err != nil {
		test.Fatal(err)
	}
	program, err := lua.Compile("load.lua", `load("written = 7")(); return written, load`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, first)
	if err != nil {
		test.Fatal(err)
	}
	chunk, _ := loaded.Function(0)
	results, err := state.Call(chunk, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	if written, _ := results[0].Integer(); written != 7 {
		test.Fatal("a loaded chunk did not write to the globals of its environment")
	}
	key, _ := state.String("written")
	if value, err := state.Get(second, key); err != nil || value != lua.Nil() {
		test.Fatalf("a loaded chunk wrote to another environment: %v", err)
	}
	load, err := state.Retain(results[1])
	if err != nil {
		test.Fatal(err)
	}
	defer load.Close()
	// nothing but load now reaches the first environment.
	loaded.Close()
	for range 3 {
		if _, err := state.Collect(); err != nil {
			test.Fatal(err)
		}
		for range 64 {
			state.NewTable(0)
		}
	}
	function, _ := load.Value()
	source, _ := state.String("return written, _G ~= nil")
	made, err := state.Call(function, []lua.Value{source}, nil)
	if err != nil {
		test.Fatal(err)
	}
	results, err = state.Call(made[0], nil, nil)
	if written, _ := results[0].Integer(); err != nil || written != 7 || !results[1].Truth() {
		test.Fatalf("load outlived the environment it loads into: %v", err)
	}
}

package library

import (
	"strings"
	"testing"

	"magisterai/lua"
)

func field(test *testing.T, state *lua.State, table lua.Value, name string) lua.Value {
	test.Helper()
	key, err := state.String(name)
	if err != nil {
		test.Fatal(err)
	}
	value, err := state.Get(table, key)
	if err != nil {
		test.Fatal(err)
	}
	return value
}

func setField(test *testing.T, state *lua.State, table lua.Value, name string, value lua.Value) {
	test.Helper()
	key, err := state.String(name)
	if err != nil {
		test.Fatal(err)
	}
	if err := state.Set(table, key, value); err != nil {
		test.Fatal(err)
	}
}

// keepOnly removes every field of a table whose name is not listed.
func keepOnly(test *testing.T, state *lua.State, table lua.Value, allowed string) {
	test.Helper()
	keep := map[string]bool{}
	for _, name := range strings.Fields(allowed) {
		keep[name] = true
	}
	var remove []lua.Value
	for key, _, found, err := state.Next(table, lua.Nil()); found; key, _, found, err = state.Next(table, key) {
		if err != nil {
			test.Fatal(err)
		}
		if name, isName := state.Text(key); isName != nil || !keep[name] {
			remove = append(remove, key)
		}
	}
	for _, key := range remove {
		if err := state.Set(table, key, lua.Nil()); err != nil {
			test.Fatal(err)
		}
	}
}

func runIn(test *testing.T, state *lua.State, environment lua.Value, source string) ([]lua.Value, error) {
	test.Helper()
	program, err := lua.Compile("restricted.lua", source)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, environment)
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(loaded.Close)
	function, err := loaded.Function(0)
	if err != nil {
		test.Fatal(err)
	}
	return state.Call(function, nil, nil)
}

const restrictedGlobals = "_G _VERSION assert collectgarbage error getmetatable ipairs math next pairs pcall " +
	"rawequal rawget rawset select setmetatable string table tonumber tostring type xpcall"

// restrictedEnvironment is what a host that trusts a script little gives it: three libraries
// beside the base one, only the globals it lists, a string metatable the script cannot replace,
// and functions of the host's own in place of the ones it does not want called.
func restrictedEnvironment(test *testing.T, state *lua.State) lua.Value {
	test.Helper()
	environment, err := state.NewTable(0)
	if err != nil {
		test.Fatal(err)
	}
	if err := state.OpenBase(environment); err != nil {
		test.Fatal(err)
	}
	for _, open := range []func(*lua.State, lua.Value) error{OpenTable, OpenString, OpenMath} {
		if err := open(state, environment); err != nil {
			test.Fatal(err)
		}
	}
	keepOnly(test, state, environment, restrictedGlobals)
	// a function can be withheld from inside a library too.
	setField(test, state, field(test, state, environment, "string"), "rep", lua.Nil())
	sample, _ := state.String("")
	metatable, err := state.Metatable(sample)
	if err != nil || metatable.Kind() != lua.TableKind {
		test.Fatalf("strings have no metatable to protect: %v", err)
	}
	setField(test, state, metatable, "__metatable", lua.Boolean(false))
	collector, err := state.NewHostFunction(func(call lua.CallContext) (int, error) {
		return call.Return(lua.Integer(0))
	})
	if err != nil {
		test.Fatal(err)
	}
	setField(test, state, environment, "collectgarbage", collector)
	return environment
}

func TestAHostChoosesWhatAScriptCanReach(test *testing.T) {
	state := newState(test)
	environment := restrictedEnvironment(test, state)
	values, err := runIn(test, state, environment, `
		local names = {}
		for name in pairs(_G) do names[#names + 1] = name end
		table.sort(names)
		local absent = utf8 == nil and coroutine == nil and io == nil and os == nil and debug == nil
			and package == nil and load == nil and print == nil and rawlen == nil and warn == nil
			and require == nil and dofile == nil and string.rep == nil
		local replaced = collectgarbage("count") == 0 and collectgarbage() == 0
		local locked = getmetatable("") == false and not pcall(setmetatable, "", {})
			and not pcall(function() return ("x"):rep(2) end)
		return table.concat(names, " "), absent, replaced, locked,
			("x"):upper() .. math.floor(2.5) .. table.concat({1, 2}), _G == _ENV and _G.string == string`)
	if err != nil {
		test.Fatal(err)
	}
	if names, _ := state.Text(values[0]); names != restrictedGlobals {
		test.Fatalf("the script reaches %q", names)
	}
	for index, what := range map[int]string{
		1: "a withheld library or function is reachable", 2: "the host's function was not the one called",
		3: "the string metatable or a withheld method is open to the script", 5: "the environment is not the globals",
	} {
		if !values[index].Truth() {
			test.Fatal(what)
		}
	}
	if text, _ := state.Text(values[4]); text != "X212" {
		test.Fatalf("the libraries that were opened do not work: %q", text)
	}
}

// a script's globals are a table the host makes, so each script of one state can have its own:
// what one defines the other does not see, though both call the same functions.
func TestEnvironmentsOfOneStateAreApart(test *testing.T) {
	state := newState(test)
	shared := restrictedEnvironment(test, state)
	separate := func() lua.Value {
		environment, err := state.NewTable(0)
		if err != nil {
			test.Fatal(err)
		}
		for key, value, found, err := state.Next(shared, lua.Nil()); found; key, value, found, err = state.Next(shared, key) {
			if err != nil {
				test.Fatal(err)
			}
			if err := state.Set(environment, key, value); err != nil {
				test.Fatal(err)
			}
		}
		setField(test, state, environment, "_G", environment)
		return environment
	}
	first, second := separate(), separate()
	if _, err := runIn(test, state, first, `secret = 42; string.extra = true`); err != nil {
		test.Fatal(err)
	}
	values, err := runIn(test, state, second, `return secret, _G.secret, string.extra, tostring(math.max(1, 2))`)
	if err != nil {
		test.Fatal(err)
	}
	if values[0].Kind() != lua.NilKind || values[1].Kind() != lua.NilKind {
		test.Fatal("a global of one environment is visible in another")
	}
	// the copy is one level deep: the library tables themselves are shared, and so is what a
	// script writes into them. a host that minds copies those tables as well.
	if !values[2].Truth() {
		test.Fatal("the two environments do not share the library table")
	}
	if text, _ := state.Text(values[3]); text != "2" {
		test.Fatalf("the copied environment does not work: %q", text)
	}
}

// string methods belong to the state, not to an environment: once one environment has opened
// the string library, a string has its methods in every environment of that state. only a
// state of its own keeps them from a script altogether.
func TestStringMethodsBelongToTheState(test *testing.T) {
	state := newState(test)
	bare, err := state.NewTable(0)
	if err != nil {
		test.Fatal(err)
	}
	if err := state.OpenBase(bare); err != nil {
		test.Fatal(err)
	}
	const source = `return string == nil, pcall(function() return ("x"):upper() end)`
	values, err := runIn(test, state, bare, source)
	if err != nil || !values[0].Truth() || values[1].Truth() {
		test.Fatalf("a state without the string library has string methods: %v %v", values, err)
	}
	restrictedEnvironment(test, state)
	values, err = runIn(test, state, bare, source)
	if err != nil || !values[0].Truth() || !values[1].Truth() {
		test.Fatalf("methods opened elsewhere in the state: %v %v", values, err)
	}
	if text, _ := state.Text(values[2]); text != "X" {
		test.Fatalf("method result %q", text)
	}
}

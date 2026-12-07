package library

import (
	"testing"

	"github.com/magisterai/lua"
)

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

// restricted is what a host that trusts a script little lists: the base library without what
// loads code or writes output, three libraries beside it with one function withheld, and a
// function of the host's own in place of one it does not want called.
func restricted() []lua.Library {
	return []lua.Library{
		lua.Base.Only("_G", "_VERSION", "assert", "error", "getmetatable", "ipairs", "next", "pairs", "pcall",
			"rawequal", "rawget", "rawset", "select", "setmetatable", "tonumber", "tostring", "type", "xpcall"),
		Table, String.Without("rep"), Math,
		lua.NewLibrary("", func(state *lua.State, members lua.Value) error {
			return state.SetFunctions(members, map[string]lua.HostFunction{
				"collectgarbage": func(call lua.CallContext) (int, error) { return call.Return(lua.Integer(0)) },
			})
		}),
	}
}

func restrictedEnvironment(test *testing.T, state *lua.State) lua.Value {
	test.Helper()
	environment, err := state.NewEnvironment(restricted()...)
	if err != nil {
		test.Fatal(err)
	}
	return environment
}

// the metatable strings share belongs to the state. a host that runs scripts apart in one
// state closes it to them, as any metatable is closed.
func protectStrings(test *testing.T, state *lua.State) {
	test.Helper()
	sample, _ := state.String("")
	metatable, err := state.Metatable(sample)
	if err != nil || metatable.Kind() != lua.TableKind {
		test.Fatalf("strings have no metatable to protect: %v", err)
	}
	setField(test, state, metatable, "__metatable", lua.Boolean(false))
}

func TestAHostChoosesWhatAScriptCanReach(test *testing.T) {
	state := newState(test)
	environment := restrictedEnvironment(test, state)
	protectStrings(test, state)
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

// each environment has globals, library tables and functions of its own: what a script defines
// or changes in one, a script in another does not see.
func TestEnvironmentsOfOneStateAreApart(test *testing.T) {
	state := newState(test)
	first, second := restrictedEnvironment(test, state), restrictedEnvironment(test, state)
	if _, err := runIn(test, state, first, `secret = 42; math.extra = true; math.floor = nil`); err != nil {
		test.Fatal(err)
	}
	values, err := runIn(test, state, second, `return secret, _G.secret, math.extra, tostring(math.floor(2.5))`)
	if err != nil {
		test.Fatal(err)
	}
	for index, what := range []string{"a global", "a global", "a change to a library"} {
		if values[index].Kind() != lua.NilKind {
			test.Fatalf("%s of one environment is visible in another", what)
		}
	}
	if text, _ := state.Text(values[3]); text != "2" {
		test.Fatalf("one environment lost what another removed: %q", text)
	}
}

// string methods belong to the state, not to an environment: a string has the methods of the
// string library opened last, in every environment of that state. only a state of its own
// keeps them from a script altogether.
func TestStringMethodsBelongToTheState(test *testing.T) {
	state := newState(test)
	bare, err := state.NewEnvironment(lua.Base)
	if err != nil {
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

package lua

import "testing"

// StandardLibraries is how the tests of this package reach the libraries that are written on
// top of it, which it cannot import. The external test file of this directory sets it.
var StandardLibraries []Library

// SystemLibraries makes the io and os libraries for a test that needs real files, kept to a
// directory. The external test file sets it too.
var SystemLibraries func(directory string) []Library

func newTestEnvironment(test testing.TB, state *State, libraries ...Library) Value {
	test.Helper()
	environment, err := state.NewEnvironment(libraries...)
	if err != nil {
		test.Fatal(err)
	}
	return environment
}

// fullEnvironment has every library, the way a host that withholds nothing makes one, short of
// giving require a way to read files.
func fullEnvironment(test testing.TB, state *State) Value {
	test.Helper()
	libraries := append([]Library{Base, Coroutine, Debug, Package(nil)}, StandardLibraries...)
	return newTestEnvironment(test, state, libraries...)
}

// a host that makes environments and lets them go is not left holding the names of their functions.
func TestNamesOfCollectedFunctionsAreForgotten(test *testing.T) {
	state := newTestState(test)
	kept := fullEnvironment(test, state)
	retainTestValue(test, state, kept)
	named := len(state.libraries.functionNames)
	if named < 50 {
		test.Fatalf("only %d functions of every library are named", named)
	}
	for range 20 {
		fullEnvironment(test, state)
		collectTestState(test, state)
	}
	if count := len(state.libraries.functionNames); count > 2*named {
		test.Fatalf("%d names are kept for the %d functions of the one environment left", count, named)
	}
	program, err := Compile("names.lua", `return select(2, pcall(string.rep))`)
	if err != nil {
		test.Fatal(err)
	}
	loaded, err := state.LoadWithEnvironment(program, kept)
	if err != nil {
		test.Fatal(err)
	}
	defer loaded.Close()
	function, _ := loaded.Function(0)
	values, err := state.Call(function, nil, nil)
	if err != nil {
		test.Fatal(err)
	}
	requireText(test, state, values[0], "bad argument #1 to 'string.rep' (string expected, got no value)")
}

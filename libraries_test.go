package lua

import "testing"

// standardLibraries opens the string, math, table and utf8 libraries.
var standardLibraries = []func(*State, Value) error{OpenString, OpenMath, OpenTable, OpenUTF8}

// openLibraries gives an environment every library, the way a host that withholds nothing does.
func openLibraries(test testing.TB, state *State, environment Value) {
	test.Helper()
	for _, open := range []func(Value) error{state.OpenBase, state.OpenCoroutine} {
		if err := open(environment); err != nil {
			test.Fatal(err)
		}
	}
	for _, open := range standardLibraries {
		if err := open(state, environment); err != nil {
			test.Fatal(err)
		}
	}
}

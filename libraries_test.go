package lua

import "testing"

// StandardLibraries is how the tests of this package reach the libraries that are written on
// top of it, which it cannot import. The external test file of this directory sets it.
var StandardLibraries []func(*State, Value) error

// openLibraries gives an environment every library, the way a host that withholds nothing does.
func openLibraries(test testing.TB, state *State, environment Value) {
	test.Helper()
	for _, open := range []func(Value) error{state.OpenBase, state.OpenCoroutine} {
		if err := open(environment); err != nil {
			test.Fatal(err)
		}
	}
	for _, open := range StandardLibraries {
		if err := open(state, environment); err != nil {
			test.Fatal(err)
		}
	}
}

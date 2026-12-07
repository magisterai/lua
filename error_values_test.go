package lua_test

import (
	"errors"
	"testing"

	"github.com/magisterai/lua"
)

// an error raised with no value has the value the reference gives it by the time the host is
// given the error, whether a script raised it or a function the host called itself.
func TestAnErrorWithNoValueReachesTheHostWithOne(test *testing.T) {
	state := lua.NewState()
	defer state.Close()
	environment, err := state.NewEnvironment(lua.Base)
	if err != nil {
		test.Fatal(err)
	}
	valueOf := func(err error) string {
		test.Helper()
		var failure *lua.Error
		if !errors.As(err, &failure) {
			test.Fatalf("not an error of the script: %v", err)
		}
		defer failure.Close()
		value, invalid := failure.Value()
		if invalid != nil {
			test.Fatal(invalid)
		}
		return hostText(test, state, value)
	}
	_, err = runHostSource(test, state, environment, `error()`)
	if value := valueOf(err); value != "<no error object>" {
		test.Fatalf("raised by a script: %q", value)
	}
	results, err := runHostSource(test, state, environment, `return error`)
	if err != nil {
		test.Fatal(err)
	}
	_, err = state.Call(results[0], nil, nil)
	if value := valueOf(err); value != "<no error object>" {
		test.Fatalf("raised by a function the host called: %q", value)
	}
}

package lua

import "io"

// libraryState is what the standard libraries keep in a state. the runtime proper reads two
// parts of it: the collector roots the iterator functions, and arithmetic on a string compares
// the handler it finds with the string library's own.
type libraryState struct {
	iterators baseIterators
	output    io.Writer
	warnings  warnings
	// functionNames names library functions by where they were installed, for error messages
	// about a function called from host code.
	functionNames map[Value]string
	// registry is the table debug.getregistry hands out, made when first asked for.
	registry Value
	upvalues upvalueIdentities
	// collectedHostFunctions counts host functions swept since the names were last gone through.
	collectedHostFunctions int
	// stringArithmetic holds the string library's arithmetic metamethods as installed, by event.
	// they are only compared with, so they are not roots: a handle to a collected function equals
	// no live value.
	stringArithmetic [eventCount]Value
}

// Registry returns a table the state keeps for whoever asks: a library puts there what its
// functions share across the environments of a state, and debug.getregistry returns it to a
// script. The runtime itself stores nothing in it: what the reference keeps in its registry,
// this state keeps in fields of its own.
func (state *State) Registry() (Value, error) {
	if state.libraries.registry.Kind() == NilKind {
		registry, err := state.NewTable(0)
		if err != nil {
			return Nil(), err
		}
		state.libraries.registry = registry
	}
	return state.libraries.registry, nil
}

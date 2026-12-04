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

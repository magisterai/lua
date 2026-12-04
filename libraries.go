package lua

import "io"

// libraryState is what the standard libraries keep in a state. the runtime proper reads two
// parts of it: the collector roots the iterator functions, and arithmetic on a string compares
// the handler it finds with the string library's own.
type libraryState struct {
	iterators baseIterators
	utf8      utf8Iterators
	// globals is the environment the base library was last opened in: load's default environment.
	globals  Value
	output   io.Writer
	warnings warnings
	// functionNames names library functions by where they were installed, for error messages
	// about a function called from host code.
	functionNames map[Value]string
	// stringArithmetic holds the string library's arithmetic metamethods as installed, by event.
	// they are only compared with, so they are not roots: a handle to a collected function equals
	// no live value.
	stringArithmetic [eventCount]Value
	matchers         []*patternMatcher
	random           randomState
}

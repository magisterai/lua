package lua

import (
	"fmt"
	"math"
)

// the checks below are what C Lua's luaL_check and luaL_opt functions are: each returns the
// argument a host function asked for, or the error C Lua raises when it is not there. the
// standard libraries are written with them, and so can an embedder's functions be. an index
// counts arguments from zero, as Argument does.

// ArgumentError is the error for a bad argument, worded as C Lua words it: "bad argument #2 to
// 'insert' (message)". The function is named as its caller named it, by the variable or field it
// was called through, and for a method call the receiver is not counted among the arguments.
func (call CallContext) ArgumentError(index int, message string) error {
	if !call.active() {
		return ErrInactiveCallContext
	}
	name, method := call.thread.calledName()
	position := index + 1
	if method {
		if position--; position == 0 {
			return &argumentFailure{message: "calling '" + name + "' on bad self (" + message + ")"}
		}
	}
	return &argumentFailure{message: fmt.Sprintf("bad argument #%d to '%s' (%s)", position, name, message)}
}

// ArgumentTypeError is ArgumentError for an argument of the wrong type: "number expected, got
// table". A value whose metatable has a __name is called by that name.
func (call CallContext) ArgumentTypeError(index int, expected string) error {
	return call.ArgumentError(index, expected+" expected, got "+call.argumentTypeName(index))
}

func (call CallContext) argumentTypeName(index int) string {
	if !call.active() || index >= call.argumentCount {
		return "no value"
	}
	return call.thread.objectTypeName(call.argument(index))
}

// RequireArgument is the error for an argument that was not passed at all, or nil when it was.
func (call CallContext) RequireArgument(index int) error {
	if index >= call.ArgumentCount() {
		return call.ArgumentError(index, "value expected")
	}
	return nil
}

// StringArgument accepts a string or a number, which stands for its text.
func (call CallContext) StringArgument(index int) (string, error) {
	if !call.active() {
		return "", ErrInactiveCallContext
	}
	if text, valid := call.thread.stringOrNumber(call.argument(index)); valid {
		return text, nil
	}
	return "", call.ArgumentTypeError(index, "string")
}

// OptionalString is StringArgument for an argument that may be absent or nil, which is fallback.
func (call CallContext) OptionalString(index int, fallback string) (string, error) {
	if call.Argument(index).Kind() == NilKind {
		return fallback, nil
	}
	return call.StringArgument(index)
}

// IntegerArgument accepts an integer, a float with an integer value, or a string spelling one.
func (call CallContext) IntegerArgument(index int) (int64, error) {
	if !call.active() {
		return 0, ErrInactiveCallContext
	}
	number, valid := call.thread.coerced(call.argument(index))
	if !valid {
		return 0, call.ArgumentTypeError(index, "number")
	}
	if number.Kind() == IntegerKind {
		return int64(number.payload), nil
	}
	integer, exact := exactInteger(math.Float64frombits(number.payload))
	if !exact {
		return 0, call.ArgumentError(index, "number has no integer representation")
	}
	return integer, nil
}

// OptionalInteger is IntegerArgument for an argument that may be absent or nil, which is fallback.
func (call CallContext) OptionalInteger(index int, fallback int64) (int64, error) {
	if call.Argument(index).Kind() == NilKind {
		return fallback, nil
	}
	return call.IntegerArgument(index)
}

// NumberArgument accepts a number or a string spelling one, and returns it as a number.
func (call CallContext) NumberArgument(index int) (Value, error) {
	if !call.active() {
		return Nil(), ErrInactiveCallContext
	}
	number, valid := call.thread.coerced(call.argument(index))
	if !valid {
		return Nil(), call.ArgumentTypeError(index, "number")
	}
	return number, nil
}

package lua

import (
	"errors"
	"fmt"
	"io"
	"math"

	"magisterai/lua/internal/bytecode"
)

// SetOutput chooses where print writes. A new state writes to the process's standard output;
// nil discards everything printed.
func (state *State) SetOutput(writer io.Writer) { state.libraries.output = writer }

// argumentFailure is an error a library function raises about its own arguments. unlike an
// error from the core, C Lua reports it at the position of the function's caller.
type argumentFailure struct {
	message string
	cause   error
}

func (failure *argumentFailure) Error() string { return failure.message }
func (failure *argumentFailure) Unwrap() error { return failure.cause }

// argumentError words a complaint about an argument the way C Lua does. the function is named
// as the caller named it: by the variable or field it was called through, and for a method call
// the receiver is not counted among the arguments.
func (call CallContext) argumentError(position int, message string) error {
	name, method := call.thread.calledName()
	if method {
		if position--; position == 0 {
			return &argumentFailure{message: "calling '" + name + "' on bad self (" + message + ")"}
		}
	}
	return &argumentFailure{message: fmt.Sprintf("bad argument #%d to '%s' (%s)", position, name, message)}
}

// calledName is the name of the running host function as its caller wrote it. a caller that
// is not lua code, such as pcall, wrote no name: then the function is named by where a library
// installed it.
func (thread *executionThread) calledName() (name string, method bool) {
	top := len(thread.frames) - 1
	if top > 0 {
		caller := &thread.frames[top-1]
		if caller.routine != nil && caller.instruction > 0 {
			position := caller.instruction - 1
			instruction := caller.routine.Instructions[position]
			if instruction.Operation() == bytecode.GenericForCall {
				return "for iterator", false
			}
			if instruction.Operation().Calls() {
				if kind, found := caller.routine.objectName(position, instruction.Destination(), 0); kind != "" {
					return found, kind == "method"
				}
			}
		}
	}
	if top >= 0 {
		if installed, known := thread.libraries.functionNames[thread.frames[top].function]; known {
			return installed, false
		}
	}
	return "?", false
}

// requireValue and requireTable are C Lua's checks for an argument that must be present, and
// for one that must be a table.
func (call CallContext) requireValue(index int) error {
	if index >= call.argumentCount {
		return call.argumentError(index+1, "value expected")
	}
	return nil
}

func (call CallContext) requireTable(index int) error {
	if call.Argument(index).Kind() != TableKind {
		failure := call.argumentError(index+1, "table expected, got "+suppliedType(call, index))
		failure.(*argumentFailure).cause = ErrTableExpected
		return failure
	}
	return nil
}

func typeName(value Value) string {
	switch value.Kind() {
	case NilKind:
		return "nil"
	case BooleanKind:
		return "boolean"
	case IntegerKind, FloatKind:
		return "number"
	case StringKind:
		return "string"
	case TableKind:
		return "table"
	case ThreadKind:
		return "thread"
	default:
		return "function"
	}
}

func baseType(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, call.argumentError(1, "value expected")
	}
	return call.setResults(call.thread.intern(typeName(call.Argument(0))))
}

// text is tostring: a string for any value, through __tostring when the value has one.
func (call CallContext) text(value Value) (Value, error) {
	thread := call.thread
	if handler := thread.handler(value, eventToString); handler.Kind() != NilKind {
		arguments, destination := [1]Value{value}, [1]Value{}
		results, err := call.Call(handler, arguments[:], destination[:0])
		if err != nil {
			return Nil(), err
		}
		if len(results) == 0 || results[0].Kind() != StringKind && results[0].Kind() != IntegerKind &&
			results[0].Kind() != FloatKind {
			return Nil(), errors.New("'__tostring' must return a string")
		}
		value = results[0]
	}
	switch value.Kind() {
	case StringKind:
		return value, nil
	case NilKind:
		return thread.intern("nil"), nil
	case BooleanKind:
		return thread.intern(fmt.Sprint(value.Truth())), nil
	case IntegerKind, FloatKind:
		text, _ := numberText(value)
		return call.thread.State.String(text)
	}
	name := typeName(value)
	if named := thread.handler(value, eventName); named.Kind() == StringKind {
		name = thread.strings.at(named.index()).value.text
	}
	// the handle stands in for an address: it is unique among live objects and reveals no pointer.
	return call.thread.State.String(fmt.Sprintf("%s: 0x%014x", name, value.payload))
}

func baseToString(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, call.argumentError(1, "value expected")
	}
	text, err := call.text(call.Argument(0))
	if err != nil {
		return 0, err
	}
	return call.setResults(text)
}

func basePrint(call CallContext) (int, error) {
	var line []byte
	for index := 0; index < call.argumentCount; index++ {
		text, err := call.text(call.Argument(index))
		if err != nil {
			return 0, err
		}
		if index != 0 {
			line = append(line, '\t')
		}
		line = append(line, call.thread.strings.at(text.index()).value.text...)
	}
	if output := call.thread.libraries.output; output != nil {
		// a failed write is the host's concern; a script cannot observe it.
		_, _ = output.Write(append(line, '\n'))
	}
	return 0, nil
}

// integerArgument accepts what C Lua's integer arguments accept: an integer, a float with an
// exact integer value, or a string spelling either.
func (call CallContext) integerArgument(index int) (int64, bool) {
	number, valid := call.thread.coerced(call.Argument(index))
	if !valid {
		return 0, false
	}
	if number.Kind() == IntegerKind {
		return int64(number.payload), true
	}
	return exactInteger(math.Float64frombits(number.payload))
}

func baseToNumber(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, call.argumentError(1, "value expected")
	}
	value, thread := call.Argument(0), call.thread
	if call.Argument(1).Kind() == NilKind {
		if value.Kind() == StringKind {
			number, valid := parseNumber(thread.strings.at(value.index()).value.text)
			if !valid {
				return call.setResults(Nil())
			}
			return call.setResults(number)
		}
		if value.Kind() != IntegerKind && value.Kind() != FloatKind {
			value = Nil()
		}
		return call.setResults(value)
	}
	if value.Kind() != StringKind {
		return 0, call.argumentError(1, "string expected, got "+typeName(value))
	}
	base, valid := call.integerArgument(1)
	if !valid || base < 2 || base > 36 {
		return 0, call.argumentError(2, "base out of range")
	}
	number, valid := parseInteger(thread.strings.at(value.index()).value.text, uint64(base))
	if !valid {
		return call.setResults(Nil())
	}
	return call.setResults(Integer(number))
}

// parseInteger reads digits in the given base, wrapping around on overflow as C Lua does.
func parseInteger(text string, base uint64) (int64, bool) {
	for len(text) != 0 && numberSpace(text[0]) {
		text = text[1:]
	}
	for len(text) != 0 && numberSpace(text[len(text)-1]) {
		text = text[:len(text)-1]
	}
	negative := false
	if len(text) != 0 && (text[0] == '-' || text[0] == '+') {
		text, negative = text[1:], text[0] == '-'
	}
	if len(text) == 0 {
		return 0, false
	}
	var value uint64
	for _, character := range []byte(text) {
		digit := uint64(36)
		switch {
		case character >= '0' && character <= '9':
			digit = uint64(character - '0')
		case character >= 'a' && character <= 'z':
			digit = uint64(character-'a') + 10
		case character >= 'A' && character <= 'Z':
			digit = uint64(character-'A') + 10
		}
		if digit >= base {
			return 0, false
		}
		value = value*base + digit
	}
	if negative {
		value = -value
	}
	return int64(value), true
}

func baseSelect(call CallContext) (int, error) {
	count := int64(call.argumentCount - 1)
	if selector := call.Argument(0); selector.Kind() == StringKind &&
		call.thread.strings.at(selector.index()).value.text == "#" {
		return call.setResults(Integer(count))
	}
	position, valid := call.integerArgument(0)
	if !valid {
		return 0, call.argumentError(1, "number expected, got "+typeName(call.Argument(0)))
	}
	if position < 0 {
		position += count + 1
	}
	if position < 1 {
		return 0, call.argumentError(1, "index out of range")
	}
	if position > count {
		return 0, nil
	}
	// the selected arguments already sit in the frame; move them down to where results go.
	selected := int(count - position + 1)
	copy(call.thread.stack[call.base:call.base+selected],
		call.thread.stack[call.base+int(position):call.base+int(position)+selected])
	return selected, nil
}

func baseAssert(call CallContext) (int, error) {
	if call.argumentCount == 0 {
		return 0, call.argumentError(1, "value expected")
	}
	if call.Argument(0).Truth() {
		return call.argumentCount, nil
	}
	// a failed assertion is error(message): a string message gets the caller's position.
	if call.argumentCount == 1 {
		return 0, call.raiseAt(call.thread.intern("assertion failed!"), 1)
	}
	return 0, call.raiseAt(call.Argument(1), 1)
}

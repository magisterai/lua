package lua

import (
	"errors"
	"strings"
)

// maximumStringBytes bounds one string a library function builds. a larger request fails as an
// allocation fails in C Lua, whatever the memory limit, before go is asked for the memory.
const maximumStringBytes = 1 << 30

// ErrStringTooLarge is an ordinary error, which pcall catches, unlike the memory limit.
var (
	ErrStringTooLarge  = errors.New("string exceeds the size limit")
	errNotEnoughMemory = &runtimeError{message: "not enough memory", cause: ErrStringTooLarge}
)

// OpenString installs the string library in environment as the table "string" and makes that
// table the __index of every string, so that s:upper() works.
func (state *State) OpenString(environment Value) error {
	table, err := state.table(environment)
	if err != nil {
		return err
	}
	library, err := state.NewTable(0)
	if err != nil {
		return err
	}
	if err := state.store(table, state.intern("string"), library); err != nil {
		return err
	}
	functions := &state.tables.at(library.index()).value
	if err := state.install(functions, "string.", []libraryFunction{
		{"len", stringLength}, {"sub", stringSub}, {"upper", stringUpper}, {"lower", stringLower},
		{"rep", stringRepeat}, {"reverse", stringReverse}, {"byte", stringByte}, {"char", stringChar},
		{"format", stringFormat}, {"find", stringFind}, {"match", stringMatch}, {"gmatch", stringGlobalMatch},
		{"gsub", stringSubstitute}, {"pack", stringPack}, {"unpack", stringUnpack}, {"packsize", stringPackSize},
	}); err != nil {
		return err
	}
	if state.stringMetatable.Kind() == NilKind {
		if state.stringMetatable, err = state.NewTable(0); err != nil {
			return err
		}
	}
	state.internEvents()
	metatable := &state.tables.at(state.stringMetatable.index()).value
	if err := state.installStringArithmetic(metatable); err != nil {
		return err
	}
	return state.store(metatable, state.events[eventIndex], library)
}

// startPosition and endPosition turn Lua's string positions, where negative counts from the
// end, into a first and last byte position clipped to the string.
func startPosition(position int64, length int) int64 {
	switch {
	case position > 0:
		return position
	case position == 0 || position < -int64(length):
		return 1
	}
	return int64(length) + position + 1
}

func endPosition(position int64, length int) int64 {
	switch {
	case position > int64(length):
		return int64(length)
	case position >= 0:
		return position
	case position < -int64(length):
		return 0
	}
	return int64(length) + position + 1
}

func stringLength(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	return call.setResults(Integer(int64(len(text))))
}

func stringSub(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	first, err := call.requiredInteger(1)
	if err != nil {
		return 0, err
	}
	last, err := call.optionalInteger(2, -1)
	if err != nil {
		return 0, err
	}
	first, last = startPosition(first, len(text)), endPosition(last, len(text))
	if first > last {
		return call.returnText("")
	}
	return call.returnText(text[first-1 : last])
}

func mapBytes(call CallContext, convert func(byte) byte) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	var storage [128]byte
	converted := append(storage[:0], text...)
	for index, character := range converted {
		converted[index] = convert(character)
	}
	return call.returnBytes(converted)
}

func stringUpper(call CallContext) (int, error) {
	return mapBytes(call, func(character byte) byte {
		if character >= 'a' && character <= 'z' {
			return character - 'a' + 'A'
		}
		return character
	})
}

func stringLower(call CallContext) (int, error) {
	return mapBytes(call, func(character byte) byte {
		if character >= 'A' && character <= 'Z' {
			return character - 'A' + 'a'
		}
		return character
	})
}

func stringReverse(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	var storage [128]byte
	reversed := append(storage[:0], text...)
	for index := range len(text) {
		reversed[len(text)-1-index] = text[index]
	}
	return call.returnBytes(reversed)
}

func stringRepeat(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	count, err := call.requiredInteger(1)
	if err != nil {
		return 0, err
	}
	separator, err := call.optionalString(2, "")
	if err != nil {
		return 0, err
	}
	if count <= 0 {
		return call.returnText("")
	}
	piece := int64(len(text) + len(separator))
	if piece != 0 && count > (1<<62)/piece {
		return 0, call.thread.raiseText("resulting string too large")
	}
	total := count*piece - int64(len(separator))
	if total == 0 {
		// repeating nothing must not take time in proportion to the count.
		return call.returnText("")
	}
	if total > maximumStringBytes {
		return 0, errNotEnoughMemory
	}
	if err := call.thread.reserveForHost(int(total)); err != nil {
		return 0, err
	}
	var result strings.Builder
	result.Grow(int(total))
	for index := int64(0); index < count; index++ {
		if index != 0 {
			result.WriteString(separator)
		}
		result.WriteString(text)
	}
	return call.returnText(result.String())
}

func stringByte(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	first, err := call.optionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	last, err := call.optionalInteger(2, first)
	if err != nil {
		return 0, err
	}
	first, last = startPosition(first, len(text)), endPosition(last, len(text))
	if first > last {
		return 0, nil
	}
	if first == last {
		return call.setResults(Integer(int64(text[first-1])))
	}
	if last-first+1 > maximumCallValues {
		return 0, call.thread.raiseText("string slice too long")
	}
	for index := first; index <= last; index++ {
		if err := call.SetResult(int(index-first), Integer(int64(text[index-1]))); err != nil {
			return 0, err
		}
	}
	return int(last - first + 1), nil
}

func stringChar(call CallContext) (int, error) {
	characters := make([]byte, call.argumentCount)
	for index := range characters {
		code, err := call.requiredInteger(index)
		if err != nil {
			return 0, err
		}
		if code < 0 || code > 255 {
			return 0, call.argumentError(index+1, "value out of range")
		}
		characters[index] = byte(code)
	}
	return call.returnText(string(characters))
}

// raiseText raises a plain message from a library function, with the caller's position, as
// luaL_error does.
func (thread *executionThread) raiseText(message string) error {
	return &argumentFailure{message: message}
}

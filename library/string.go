package library

import (
	"strings"

	"github.com/magisterai/lua"
)

// String is the string library, the table "string". opening it makes that table the __index of
// every string in the state, so that s:upper() works.
var String = lua.NewLibrary("string", func(state *lua.State, members lua.Value) error {
	pool := new(matchers)
	if err := state.SetFunctions(members, map[string]lua.HostFunction{
		"len": stringLength, "sub": stringSub, "upper": stringUpper, "lower": stringLower,
		"rep": stringRepeat, "reverse": stringReverse, "byte": stringByte, "char": stringChar,
		"format": stringFormat, "find": pool.find, "match": pool.match, "gmatch": pool.globalMatch,
		"gsub": pool.substitute, "pack": stringPack, "unpack": stringUnpack, "packsize": stringPackSize,
		"dump": stringDump,
	}); err != nil {
		return err
	}
	return state.SetStringMethods(members)
})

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

func stringLength(call lua.CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	return call.Return(lua.Integer(int64(len(text))))
}

func stringSub(call lua.CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	first, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	last, err := call.OptionalInteger(2, -1)
	if err != nil {
		return 0, err
	}
	first, last = startPosition(first, len(text)), endPosition(last, len(text))
	if first > last {
		return call.ReturnString("")
	}
	return call.ReturnString(text[first-1 : last])
}

func mapBytes(call lua.CallContext, convert func(byte) byte) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	var storage [128]byte
	converted := append(storage[:0], text...)
	for index, character := range converted {
		converted[index] = convert(character)
	}
	return call.ReturnBytes(converted)
}

func stringUpper(call lua.CallContext) (int, error) {
	return mapBytes(call, func(character byte) byte {
		if character >= 'a' && character <= 'z' {
			return character - 'a' + 'A'
		}
		return character
	})
}

func stringLower(call lua.CallContext) (int, error) {
	return mapBytes(call, func(character byte) byte {
		if character >= 'A' && character <= 'Z' {
			return character - 'A' + 'a'
		}
		return character
	})
}

func stringReverse(call lua.CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	var storage [128]byte
	reversed := append(storage[:0], text...)
	for index := range len(text) {
		reversed[len(text)-1-index] = text[index]
	}
	return call.ReturnBytes(reversed)
}

func stringRepeat(call lua.CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	count, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	separator, err := call.OptionalString(2, "")
	if err != nil {
		return 0, err
	}
	if count <= 0 {
		return call.ReturnString("")
	}
	piece := int64(len(text) + len(separator))
	if piece != 0 && count > (1<<62)/piece {
		return 0, call.RaiseString("resulting string too large")
	}
	total := count*piece - int64(len(separator))
	if total == 0 {
		// repeating nothing must not take time in proportion to the count.
		return call.ReturnString("")
	}
	if total > lua.MaximumStringBytes {
		return 0, lua.ErrTooLarge
	}
	if err := call.Reserve(int(total)); err != nil {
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
	return call.ReturnString(result.String())
}

func stringByte(call lua.CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	first, err := call.OptionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	last, err := call.OptionalInteger(2, first)
	if err != nil {
		return 0, err
	}
	first, last = startPosition(first, len(text)), endPosition(last, len(text))
	if first > last {
		return 0, nil
	}
	if first == last {
		return call.Return(lua.Integer(int64(text[first-1])))
	}
	if last-first+1 > lua.MaximumCallValues {
		return 0, call.RaiseString("string slice too long")
	}
	for index := first; index <= last; index++ {
		if err := call.SetResult(int(index-first), lua.Integer(int64(text[index-1]))); err != nil {
			return 0, err
		}
	}
	return int(last - first + 1), nil
}

func stringChar(call lua.CallContext) (int, error) {
	characters := make([]byte, call.ArgumentCount())
	for index := range characters {
		code, err := call.IntegerArgument(index)
		if err != nil {
			return 0, err
		}
		if code < 0 || code > 255 {
			return 0, call.ArgumentError(index, "value out of range")
		}
		characters[index] = byte(code)
	}
	return call.ReturnString(string(characters))
}

// stringDump writes a function as a binary chunk for load to read back. the chunk is the
// runtime's own and is good only in the process that made it.
func stringDump(call lua.CallContext) (int, error) {
	chunk, err := call.State().Dump(call.Argument(0), call.Argument(1).Truth())
	if err != nil {
		// a host function has no instructions to write, and nothing else is a function at all.
		return 0, call.ArgumentError(0, "Lua function expected")
	}
	return call.ReturnBytes(chunk)
}

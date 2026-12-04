package lua

// utf8Iterators are the functions utf8.codes hands to generic loops, strict and lax.
type utf8Iterators struct{ strict, lax Value }

const (
	maximumUnicode      = 0x10FFFF
	maximumUTF8         = 0x7FFFFFFF
	invalidUTF8         = "invalid UTF-8 code"
	utf8CharacterMatch  = "[\x00-\x7F\xC2-\xFD][\x80-\xBF]*"
	utf8ContinuationTop = 0xC0
)

// OpenUTF8 installs the utf8 library in environment as the table "utf8". like C Lua it accepts
// the original utf-8 scheme of up to six bytes, for values below 2^31, unless asked to be strict.
func OpenUTF8(state *State, environment Value) error {
	// the iterators are made once and kept for as long as the state lives: utf8.codes hands
	// one out on every call.
	strict, err := retainedFunction(state, utf8Next(true))
	if err != nil {
		return err
	}
	lax, err := retainedFunction(state, utf8Next(false))
	if err != nil {
		return err
	}
	iterators := &utf8Iterators{strict: strict, lax: lax}
	library, err := state.OpenLibrary(environment, "utf8", []LibraryFunction{
		{"char", utf8Char}, {"codepoint", utf8Codepoint}, {"len", utf8Length}, {"offset", utf8Offset},
		{"codes", iterators.codes},
	})
	if err != nil {
		return err
	}
	pattern, err := state.String(utf8CharacterMatch)
	if err != nil {
		return err
	}
	return setFields(state, library, map[string]Value{"charpattern": pattern})
}

// retainedFunction is a host function the state keeps alive until it is closed.
func retainedFunction(state *State, function HostFunction) (Value, error) {
	value, err := state.NewHostFunction(function)
	if err != nil {
		return Nil(), err
	}
	_, err = state.Retain(value)
	return value, err
}

// byteAt reads past the end as C reads a string's terminating zero.
func byteAt(text string, index int64) byte {
	if index < 0 || index >= int64(len(text)) {
		return 0
	}
	return text[index]
}

func continuation(character byte) bool { return character&utf8ContinuationTop == 0x80 }

// decodeUTF8 reads one sequence at position and returns its value and the position after it.
func decodeUTF8(text string, position int64, strict bool) (code uint32, next int64, valid bool) {
	limits := [...]uint32{^uint32(0), 0x80, 0x800, 0x10000, 0x200000, 0x4000000}
	first := uint32(byteAt(text, position))
	switch {
	case first < 0x80:
		code = first
	case first >= 0xfe:
		return 0, 0, false
	default:
		count := 0
		for ; first&0x40 != 0; first <<= 1 {
			count++
			following := byteAt(text, position+int64(count))
			if !continuation(following) {
				return 0, 0, false
			}
			code = code<<6 | uint32(following&0x3f)
		}
		code |= (first & 0x7f) << (count * 5)
		if code > maximumUTF8 || code < limits[count] {
			return 0, 0, false
		}
		position += int64(count)
	}
	if strict && (code > maximumUnicode || code >= 0xD800 && code <= 0xDFFF) {
		return 0, 0, false
	}
	return code, position + 1, true
}

func appendExtendedUTF8(buffer []byte, value uint32) []byte {
	if value < 0x80 {
		return append(buffer, byte(value))
	}
	var encoded [6]byte
	position, firstLimit := len(encoded), uint32(0x3f)
	for {
		position--
		encoded[position] = byte(0x80 | value&0x3f)
		value >>= 6
		firstLimit >>= 1
		if value <= firstLimit {
			break
		}
	}
	position--
	encoded[position] = byte(^firstLimit<<1) | byte(value)
	return append(buffer, encoded[position:]...)
}

// relativePosition is this library's reading of a position: a negative one counts from the end,
// and one before the start becomes zero.
func relativePosition(position int64, length int) int64 {
	switch {
	case position >= 0:
		return position
	case -position > int64(length):
		return 0
	}
	return int64(length) + position + 1
}

func utf8Length(call CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	first, err := call.OptionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	last, err := call.OptionalInteger(2, -1)
	if err != nil {
		return 0, err
	}
	first, last = relativePosition(first, len(text)), relativePosition(last, len(text))
	if first < 1 || first-1 > int64(len(text)) {
		return 0, call.ArgumentError(1, "initial position out of bounds")
	}
	if last-1 >= int64(len(text)) {
		return 0, call.ArgumentError(2, "final position out of bounds")
	}
	if err := spend(call, len(text)); err != nil {
		return 0, err
	}
	strict, count := !call.Argument(3).Truth(), int64(0)
	for position := first - 1; position <= last-1; count++ {
		_, next, valid := decodeUTF8(text, position, strict)
		if !valid {
			return call.Return(Nil(), Integer(position+1))
		}
		position = next
	}
	return call.Return(Integer(count))
}

func utf8Codepoint(call CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	first, err := call.OptionalInteger(1, 1)
	if err != nil {
		return 0, err
	}
	first = relativePosition(first, len(text))
	last, err := call.OptionalInteger(2, first)
	if err != nil {
		return 0, err
	}
	last = relativePosition(last, len(text))
	if first < 1 {
		return 0, call.ArgumentError(1, "out of bounds")
	}
	if last > int64(len(text)) {
		return 0, call.ArgumentError(2, "out of bounds")
	}
	if first > last {
		return 0, nil
	}
	if last-first >= MaximumCallValues {
		return 0, call.RaiseString("string slice too long")
	}
	if err := spend(call, int(last-first+1)*8); err != nil {
		return 0, err
	}
	strict, results := !call.Argument(3).Truth(), 0
	for position := first - 1; position < last; results++ {
		code, next, valid := decodeUTF8(text, position, strict)
		if !valid {
			return 0, call.RaiseString(invalidUTF8)
		}
		if err := call.SetResult(results, Integer(int64(code))); err != nil {
			return 0, err
		}
		position = next
	}
	return results, nil
}

func utf8Char(call CallContext) (int, error) {
	var storage [64]byte
	buffer := storage[:0]
	for index := range call.ArgumentCount() {
		code, err := call.IntegerArgument(index)
		if err != nil {
			return 0, err
		}
		if uint64(code) > maximumUTF8 {
			return 0, call.ArgumentError(index, "value out of range")
		}
		buffer = appendExtendedUTF8(buffer, uint32(code))
	}
	if call.ArgumentCount() == 0 {
		return call.ReturnString("")
	}
	return call.ReturnBytes(buffer)
}

func utf8Offset(call CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	count, err := call.IntegerArgument(1)
	if err != nil {
		return 0, err
	}
	length := int64(len(text))
	fallback := int64(1)
	if count < 0 {
		fallback = length + 1
	}
	position, err := call.OptionalInteger(2, fallback)
	if err != nil {
		return 0, err
	}
	position = relativePosition(position, len(text))
	if position < 1 || position-1 > length {
		return 0, call.ArgumentError(2, "position out of bounds")
	}
	position--
	if err := spend(call, len(text)); err != nil {
		return 0, err
	}
	continues := func(index int64) bool { return continuation(byteAt(text, index)) }
	switch {
	case count == 0:
		for position > 0 && continues(position) {
			position--
		}
	case continues(position):
		return 0, call.RaiseString("initial position is a continuation byte")
	case count < 0:
		for ; count < 0 && position > 0; count++ {
			for position--; position > 0 && continues(position); position-- {
			}
		}
	default:
		for count--; count > 0 && position < length; count-- {
			for position++; continues(position); position++ {
			}
		}
	}
	if count != 0 {
		return call.Return(Nil())
	}
	start := position
	if byteAt(text, position)&0x80 != 0 {
		if continues(position) {
			return 0, call.RaiseString("initial position is a continuation byte")
		}
		for continues(position + 1) {
			position++
		}
	}
	return call.Return(Integer(start+1), Integer(position+1))
}

func utf8Next(strict bool) HostFunction {
	return func(call CallContext) (int, error) {
		text, err := call.StringArgument(0)
		if err != nil {
			return 0, err
		}
		control, _ := call.Argument(1).Integer()
		position := uint64(control)
		if position < uint64(len(text)) {
			for continuation(byteAt(text, int64(position))) {
				position++
			}
		}
		if position >= uint64(len(text)) {
			return 0, nil
		}
		code, next, valid := decodeUTF8(text, int64(position), strict)
		if !valid || continuation(byteAt(text, next)) {
			return 0, call.RaiseString(invalidUTF8)
		}
		return call.Return(Integer(int64(position)+1), Integer(int64(code)))
	}
}

func (iterators *utf8Iterators) codes(call CallContext) (int, error) {
	text, err := call.StringArgument(0)
	if err != nil {
		return 0, err
	}
	if continuation(byteAt(text, 0)) {
		return 0, call.ArgumentError(0, invalidUTF8)
	}
	iterator := iterators.strict
	if call.Argument(1).Truth() {
		iterator = iterators.lax
	}
	return call.Return(iterator, call.Argument(0), Integer(0))
}

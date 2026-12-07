package library

import (
	"bufio"
	"errors"
	"io"
	"syscall"

	"github.com/magisterai/lua"
)

// maximumNumeralLength is the reference's limit on the text of a number that "n" reads.
const maximumNumeralLength = 200

// maximumLineFormats is the reference's limit on the formats a lines iterator keeps.
const maximumLineFormats = 250

// read is file:read and io.read: one result for each format from first on, or for a line when
// there are none. the first format that cannot be satisfied gives nil and ends the reading.
func (handle *fileHandle) read(call lua.CallContext, first int) (int, error) {
	formats := make([]lua.Value, 0, 4)
	for index := first; index < call.ArgumentCount(); index++ {
		formats = append(formats, call.Argument(index))
	}
	count, _, failure, err := handle.readFormats(call, formats, first)
	if err != nil {
		return 0, err
	}
	if failure != nil {
		return fileResult(call, failure, "")
	}
	return count, nil
}

// readFormats stores a result for each format, and reports whether the first of them found
// anything. failure is an error of the file itself, which read reports to the script and a lines
// iterator raises.
func (handle *fileHandle) readFormats(call lua.CallContext, formats []lua.Value, first int) (count int,
	began bool, failure, err error) {
	if handle.source == nil {
		return 0, false, syscall.EBADF, nil
	}
	// what the script wrote comes before what it reads next.
	if failure := handle.flushPending(); failure != nil {
		return 0, false, failure, nil
	}
	if handle.reader == nil {
		if shared, isShared := handle.source.(*bufio.Reader); isShared {
			handle.reader = shared
		} else {
			handle.reader = bufio.NewReader(handle.source)
		}
	}
	state := call.State()
	if len(formats) == 0 {
		formats = []lua.Value{lua.Nil()}
	}
	for index, format := range formats {
		var text []byte
		found, numeric := true, false
		letter := byte('l')
		if kind := format.Kind(); kind == lua.IntegerKind || kind == lua.FloatKind {
			number, whole := format.ToInteger()
			if !whole {
				return 0, false, nil, call.ArgumentError(first+index, "number has no integer representation")
			}
			text, found, failure = handle.readBytes(number)
			letter = 0
		} else if kind != lua.NilKind {
			name, isText := state.ToText(format)
			if isText && len(name) != 0 && name[0] == '*' {
				name = name[1:]
			}
			if !isText {
				// the formats of a lines iterator are not the arguments of this call, so the
				// message is made here.
				return 0, false, nil, call.ArgumentError(first+index, "string expected, got "+format.TypeName())
			}
			if name == "" {
				return 0, false, nil, call.ArgumentError(first+index, "invalid format")
			}
			letter = name[0]
		}
		switch letter {
		case 0:
		case 'n':
			text, numeric = handle.readNumeral(), true
		case 'l', 'L':
			text, found, failure = handle.readLine(letter == 'L')
		case 'a':
			text, failure = io.ReadAll(handle.reader)
		default:
			return 0, false, nil, call.ArgumentError(first+index, "invalid format")
		}
		if failure != nil && !errors.Is(failure, io.EOF) {
			return 0, false, failure, nil
		}
		failure = nil
		if err := spend(call, len(text)); err != nil {
			return 0, false, nil, err
		}
		result := lua.Nil()
		if found {
			if result, err = state.String(string(text)); err != nil {
				return 0, false, nil, err
			}
			if numeric {
				number, valid := state.ToNumber(result)
				if result, found = number, valid; !valid {
					result = lua.Nil()
				}
			}
		}
		if err := call.SetResult(index, result); err != nil {
			return 0, false, nil, err
		}
		if !found {
			return index + 1, index != 0, nil, nil
		}
	}
	return len(formats), true, nil, nil
}

// readBytes reads up to count bytes. a count of zero asks only whether anything is left.
func (handle *fileHandle) readBytes(count int64) (text []byte, found bool, failure error) {
	if count <= 0 {
		_, err := handle.reader.Peek(1)
		return nil, err == nil, err
	}
	text = make([]byte, min(count, 1<<16))
	total := 0
	for int64(total) < count {
		if total == len(text) {
			text = append(text, make([]byte, min(count-int64(total), int64(len(text))))...)
		}
		read, err := handle.reader.Read(text[total:])
		total += read
		if err != nil {
			failure = err
			break
		}
	}
	return text[:total], total != 0, failure
}

// readLine reads to the end of a line, which it keeps when asked. the last line of a file need
// not end in one.
func (handle *fileHandle) readLine(keepEnd bool) (text []byte, found bool, failure error) {
	text, failure = handle.reader.ReadBytes('\n')
	if len(text) == 0 {
		return nil, false, failure
	}
	if !keepEnd && text[len(text)-1] == '\n' {
		text = text[:len(text)-1]
	}
	return text, true, failure
}

// readNumeral reads the longest text that can begin a number, as the reference does: a sign, a
// hexadecimal prefix, digits, a point, more digits, and after any digit an exponent. whether it
// is a number is for the caller to find out. a numeral longer than the reference's buffer is
// none.
func (handle *fileHandle) readNumeral() []byte {
	reader := handle.reader
	var text []byte
	overlong := false
	accept := func(set string) bool {
		next, err := reader.Peek(1)
		if err != nil || overlong {
			return false
		}
		for index := 0; index < len(set); index++ {
			if next[0] != set[index] {
				continue
			}
			if len(text) >= maximumNumeralLength {
				overlong = true
				return false
			}
			_, _ = reader.ReadByte()
			text = append(text, next[0])
			return true
		}
		return false
	}
	for {
		next, err := reader.Peek(1)
		if err != nil || next[0] != ' ' && (next[0] < '\t' || next[0] > '\r') {
			break
		}
		_, _ = reader.ReadByte()
	}
	digits, exponent, count := "0123456789", "eE", 0
	accept("-+")
	if accept("0") {
		if accept("xX") {
			digits, exponent = "0123456789abcdefABCDEF", "pP"
		} else {
			count = 1
		}
	}
	for accept(digits) {
		count++
	}
	if accept(".") {
		for accept(digits) {
			count++
		}
	}
	if count > 0 && accept(exponent) {
		accept("-+")
		for accept("0123456789") {
		}
	}
	if overlong {
		return nil
	}
	return text
}

// lineIterator makes the function a loop over a file's lines calls. it holds the file, whether
// to close it when the lines run out, and the formats each step reads with.
func lineIterator(call lua.CallContext, file lua.Value, first int, closing bool) (lua.Value, error) {
	held := []lua.Value{file, lua.Boolean(closing)}
	for index := first; index < call.ArgumentCount(); index++ {
		held = append(held, call.Argument(index))
	}
	if len(held)-2 > maximumLineFormats {
		return lua.Nil(), call.ArgumentError(first+maximumLineFormats, "too many arguments")
	}
	return call.State().NewHostFunction(nextLine, held...)
}

func nextLine(call lua.CallContext) (int, error) {
	handle, _ := fileOf(call.State(), call.Captured(0))
	if handle == nil || handle.closed {
		return 0, call.RaiseString("file is already closed")
	}
	var formats []lua.Value
	for index := 2; ; index++ {
		format := call.Captured(index)
		if format.Kind() == lua.NilKind {
			break
		}
		formats = append(formats, format)
	}
	// the reference numbers the formats after the file, as file:read does.
	count, began, failure, err := handle.readFormats(call, formats, 1)
	if err != nil {
		return 0, err
	}
	if failure != nil {
		message, _ := describeSystemError(failure)
		return 0, call.RaiseString(message)
	}
	if began {
		return count, nil
	}
	// the lines have run out, and a file the iterator opened is closed with the loop.
	if call.Captured(1).Truth() && !handle.standard {
		_ = handle.release()
	}
	return 0, nil
}

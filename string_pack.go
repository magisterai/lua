package lua

import (
	"fmt"
	"math"
	"strings"
)

// string.pack, string.unpack, and string.packsize, after the reference implementation. the
// native sizes are those of a 64-bit C compiler and the native byte order is little endian, on
// every machine, so that a packed string means the same wherever it is read.
type packKind uint8

const (
	packSigned packKind = iota
	packUnsigned
	packFloat
	packDouble
	packFixedString
	packCountedString
	packZeroString
	packPadding
	packPaddingAlign
	packNothing
)

const (
	packMaximumIntegerSize = 16
	packMaximumSize        = math.MaxInt64
	packNativeAlignment    = 8
)

type packFormat struct {
	call         CallContext
	text         string
	position     int
	littleEndian bool
	maximumAlign int64
}

func (format *packFormat) done() bool { return format.position >= len(format.text) }

// number reads a decimal size from the format, or returns fallback when there is none.
func (format *packFormat) number(fallback int64) int64 {
	if format.done() || format.text[format.position] < '0' || format.text[format.position] > '9' {
		return fallback
	}
	var value int64
	for {
		value = value*10 + int64(format.text[format.position]-'0')
		format.position++
		if format.done() || format.text[format.position] < '0' || format.text[format.position] > '9' ||
			value > (packMaximumSize-9)/10 {
			return value
		}
	}
}

func (format *packFormat) limitedNumber(fallback int64) (int64, error) {
	size := format.number(fallback)
	if size < 1 || size > packMaximumIntegerSize {
		return 0, format.call.thread.raiseText(fmt.Sprintf("integral size (%d) out of limits [1,%d]",
			int32(size), packMaximumIntegerSize))
	}
	return size, nil
}

func (format *packFormat) option() (kind packKind, size int64, err error) {
	option := format.text[format.position]
	format.position++
	switch option {
	case 'b':
		return packSigned, 1, nil
	case 'B':
		return packUnsigned, 1, nil
	case 'h':
		return packSigned, 2, nil
	case 'H':
		return packUnsigned, 2, nil
	case 'l', 'j':
		return packSigned, 8, nil
	case 'L', 'J', 'T':
		return packUnsigned, 8, nil
	case 'f':
		return packFloat, 4, nil
	case 'n', 'd':
		return packDouble, 8, nil
	case 'i':
		size, err = format.limitedNumber(4)
		return packSigned, size, err
	case 'I':
		size, err = format.limitedNumber(4)
		return packUnsigned, size, err
	case 's':
		size, err = format.limitedNumber(8)
		return packCountedString, size, err
	case 'c':
		if size = format.number(-1); size == -1 {
			return 0, 0, format.call.thread.raiseText("missing size for format option 'c'")
		}
		return packFixedString, size, nil
	case 'z':
		return packZeroString, 0, nil
	case 'x':
		return packPadding, 1, nil
	case 'X':
		return packPaddingAlign, 0, nil
	case ' ':
	case '<', '=':
		format.littleEndian = true
	case '>':
		format.littleEndian = false
	case '!':
		format.maximumAlign, err = format.limitedNumber(packNativeAlignment)
		return packNothing, 0, err
	default:
		return 0, 0, format.call.thread.raiseText(fmt.Sprintf("invalid format option '%c'", option))
	}
	return packNothing, 0, nil
}

// next reads an option and how many bytes of padding align it at offset total.
func (format *packFormat) next(total int64) (kind packKind, size, padding int64, err error) {
	if kind, size, err = format.option(); err != nil {
		return
	}
	align := size
	if kind == packPaddingAlign {
		var aligned packKind
		if !format.done() {
			aligned, align, err = format.option()
		}
		if err != nil {
			return
		}
		if format.done() && align == 0 || aligned == packFixedString || align == 0 {
			return 0, 0, 0, format.call.argumentError(1, "invalid next option for option 'X'")
		}
	}
	if align <= 1 || kind == packFixedString {
		return
	}
	align = min(align, format.maximumAlign)
	if align&(align-1) != 0 {
		return 0, 0, 0, format.call.argumentError(1, "format asks for alignment not power of 2")
	}
	return kind, size, (align - total&(align-1)) & (align - 1), nil
}

func appendPackedInteger(buffer []byte, value uint64, littleEndian bool, size int, negative bool) []byte {
	start := len(buffer)
	buffer = append(buffer, make([]byte, size)...)
	packed := buffer[start:]
	for index := range size {
		digit := byte(0)
		switch {
		case index < 8:
			digit = byte(value >> (8 * index))
		case negative:
			digit = 0xff
		}
		if littleEndian {
			packed[index] = digit
		} else {
			packed[size-1-index] = digit
		}
	}
	return buffer
}

func (format *packFormat) unpackInteger(data string, size int, signed bool) (int64, error) {
	at := func(index int) uint64 {
		if format.littleEndian {
			return uint64(data[index])
		}
		return uint64(data[size-1-index])
	}
	var value uint64
	for index := min(size, 8) - 1; index >= 0; index-- {
		value = value<<8 | at(index)
	}
	if size < 8 {
		if signed {
			mask := uint64(1) << (size*8 - 1)
			value = (value ^ mask) - mask
		}
		return int64(value), nil
	}
	extension := uint64(0)
	if signed && int64(value) < 0 {
		extension = 0xff
	}
	for index := 8; index < size; index++ {
		if at(index) != extension {
			return 0, format.call.thread.raiseText(fmt.Sprintf("%d-byte integer does not fit into Lua Integer", size))
		}
	}
	return int64(value), nil
}

func (call CallContext) floatArgument(index int) (float64, error) {
	number, err := call.numberArgument(index)
	if err != nil {
		return 0, err
	}
	if number.Kind() == IntegerKind {
		return float64(int64(number.payload)), nil
	}
	return math.Float64frombits(number.payload), nil
}

func stringPack(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	format := packFormat{call: call, text: text, littleEndian: true, maximumAlign: 1}
	var buffer []byte
	argument, total := 0, int64(0)
	for !format.done() {
		kind, size, padding, err := format.next(total)
		if err != nil {
			return 0, err
		}
		if size+padding > packMaximumSize-total {
			return 0, call.argumentError(argument+1, "result too long")
		}
		if total += padding + size; total > maximumStringBytes {
			return 0, errNotEnoughMemory
		}
		if err := call.thread.spend(int(padding+size) + bytesPerUnit); err != nil {
			return 0, err
		}
		// the buffer is go's memory until the result exists; it may not outgrow the state's limit.
		if err := call.thread.reserveForHost(int(total)); err != nil {
			return 0, err
		}
		buffer = append(buffer, make([]byte, padding)...)
		argument++
		if argument >= call.argumentCount && kind < packPadding {
			// the reference keeps a nil above the arguments, which is what a missing one reads.
			expected := "number"
			if kind >= packFixedString {
				expected = "string"
			}
			return 0, call.argumentError(argument+1, expected+" expected, got nil")
		}
		switch kind {
		case packSigned, packUnsigned:
			value, err := call.requiredInteger(argument)
			if err != nil {
				return 0, err
			}
			if kind == packSigned && size < 8 {
				if limit := int64(1) << (size*8 - 1); value < -limit || value >= limit {
					return 0, call.argumentError(argument+1, "integer overflow")
				}
			}
			if kind == packUnsigned && size < 8 && uint64(value) >= uint64(1)<<(size*8) {
				return 0, call.argumentError(argument+1, "unsigned overflow")
			}
			buffer = appendPackedInteger(buffer, uint64(value), format.littleEndian, int(size),
				kind == packSigned && value < 0)
		case packFloat, packDouble:
			value, err := call.floatArgument(argument)
			if err != nil {
				return 0, err
			}
			bits := math.Float64bits(value)
			if kind == packFloat {
				bits = uint64(math.Float32bits(float32(value)))
			}
			buffer = appendPackedInteger(buffer, bits, format.littleEndian, int(size), false)
		case packFixedString:
			value, err := call.stringArgument(argument)
			if err != nil {
				return 0, err
			}
			if int64(len(value)) > size {
				return 0, call.argumentError(argument+1, "string longer than given size")
			}
			buffer = append(append(buffer, value...), make([]byte, int(size)-len(value))...)
		case packCountedString:
			value, err := call.stringArgument(argument)
			if err != nil {
				return 0, err
			}
			if size < 8 && uint64(len(value)) >= uint64(1)<<(size*8) {
				return 0, call.argumentError(argument+1, "string length does not fit in given size")
			}
			buffer = appendPackedInteger(buffer, uint64(len(value)), format.littleEndian, int(size), false)
			buffer = append(buffer, value...)
			total += int64(len(value))
		case packZeroString:
			value, err := call.stringArgument(argument)
			if err != nil {
				return 0, err
			}
			if strings.IndexByte(value, 0) >= 0 {
				return 0, call.argumentError(argument+1, "string contains zeros")
			}
			buffer = append(append(buffer, value...), 0)
			total += int64(len(value)) + 1
		case packPadding:
			buffer = append(buffer, 0)
			argument--
		default:
			argument--
		}
		if total > maximumStringBytes {
			return 0, errNotEnoughMemory
		}
	}
	return call.returnBytes(buffer)
}

func stringPackSize(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	format := packFormat{call: call, text: text, littleEndian: true, maximumAlign: 1}
	total := int64(0)
	for !format.done() {
		kind, size, padding, err := format.next(total)
		if err != nil {
			return 0, err
		}
		if kind == packCountedString || kind == packZeroString {
			return 0, call.argumentError(1, "variable-length format")
		}
		if size += padding; total > packMaximumSize-size {
			return 0, call.argumentError(1, "format result too large")
		}
		total += size
	}
	if err := call.thread.spend(len(text)); err != nil {
		return 0, err
	}
	return call.setResults(Integer(total))
}

func stringUnpack(call CallContext) (int, error) {
	text, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	data, err := call.stringArgument(1)
	if err != nil {
		return 0, err
	}
	start, err := call.optionalInteger(2, 1)
	if err != nil {
		return 0, err
	}
	position, length := startPosition(start, len(data))-1, int64(len(data))
	if position > length {
		return 0, call.argumentError(3, "initial position out of string")
	}
	format := packFormat{call: call, text: text, littleEndian: true, maximumAlign: 1}
	state, results := call.thread.State, 0
	for !format.done() {
		kind, size, padding, err := format.next(position)
		if err != nil {
			return 0, err
		}
		if padding+size > length-position {
			return 0, call.argumentError(2, "data string too short")
		}
		position += padding
		if results >= maximumCallValues-1 {
			return 0, call.thread.raiseText("stack overflow (too many results)")
		}
		if err := call.thread.spend(int(size) + bytesPerUnit); err != nil {
			return 0, err
		}
		result, produced := Nil(), true
		switch kind {
		case packSigned, packUnsigned:
			value, err := format.unpackInteger(data[position:position+size], int(size), kind == packSigned)
			if err != nil {
				return 0, err
			}
			result = Integer(value)
		case packFloat:
			bits, _ := format.unpackInteger(data[position:position+4], 4, false)
			result = canonicalFloat(float64(math.Float32frombits(uint32(bits))))
		case packDouble:
			bits, _ := format.unpackInteger(data[position:position+8], 8, false)
			result = canonicalFloat(math.Float64frombits(uint64(bits)))
		case packFixedString:
			if result, err = state.String(data[position : position+size]); err != nil {
				return 0, err
			}
		case packCountedString:
			count, err := format.unpackInteger(data[position:position+size], int(size), false)
			if err != nil {
				return 0, err
			}
			if uint64(count) > uint64(length-position-size) {
				return 0, call.argumentError(2, "data string too short")
			}
			if err := call.thread.spend(int(count)); err != nil {
				return 0, err
			}
			if result, err = state.String(data[position+size : position+size+count]); err != nil {
				return 0, err
			}
			position += count
		case packZeroString:
			end := strings.IndexByte(data[position:], 0)
			if end < 0 {
				return 0, call.argumentError(2, "unfinished string for format 'z'")
			}
			if err := call.thread.spend(end); err != nil {
				return 0, err
			}
			if result, err = state.String(data[position : position+int64(end)]); err != nil {
				return 0, err
			}
			position += int64(end) + 1
		default:
			produced = false
		}
		if produced {
			if err := call.SetResult(results, result); err != nil {
				return 0, err
			}
			results++
		}
		position += size
	}
	if err := call.SetResult(results, Integer(position+1)); err != nil {
		return 0, err
	}
	return results + 1, nil
}

package syntax

import (
	"strconv"
	"strings"
)

func hexadecimal(character byte) bool {
	return digit(character) || character >= 'a' && character <= 'f' || character >= 'A' && character <= 'F'
}

func (scanner *lexer) quotedString(at Position) string {
	quote := scanner.advance()
	var result strings.Builder
	for scanner.offset < len(scanner.source) {
		character := scanner.advance()
		if character == quote {
			return result.String()
		}
		if character == '\n' {
			scanner.fail(at, "unfinished quoted string")
		}
		if character != '\\' {
			result.WriteByte(character)
			continue
		}
		if scanner.offset == len(scanner.source) {
			break
		}
		escaped := scanner.advance()
		switch escaped {
		case 'a':
			result.WriteByte('\a')
		case 'b':
			result.WriteByte('\b')
		case 'f':
			result.WriteByte('\f')
		case 'n':
			result.WriteByte('\n')
		case 'r':
			result.WriteByte('\r')
		case 't':
			result.WriteByte('\t')
		case 'v':
			result.WriteByte('\v')
		case '\\', '\'', '"', '\n':
			result.WriteByte(escaped)
		case 'z':
			for whitespace(scanner.peek(0)) {
				scanner.advance()
			}
		case 'x':
			start := scanner.offset
			for range 2 {
				if !hexadecimal(scanner.peek(0)) {
					scanner.fail(at, "hexadecimal escape requires two digits")
				}
				scanner.advance()
			}
			value, _ := strconv.ParseUint(scanner.source[start:scanner.offset], 16, 8)
			result.WriteByte(byte(value))
		case 'u':
			if scanner.peek(0) != '{' {
				scanner.fail(at, "unicode escape requires braces")
			}
			scanner.advance()
			start := scanner.offset
			for hexadecimal(scanner.peek(0)) {
				scanner.advance()
			}
			value, err := strconv.ParseUint(scanner.source[start:scanner.offset], 16, 31)
			if err != nil || scanner.peek(0) != '}' {
				scanner.fail(at, "unicode escape requires a value up to 7FFFFFFF in braces")
			}
			scanner.advance()
			writeExtendedUTF8(&result, uint32(value))
		default:
			if !digit(escaped) {
				scanner.fail(at, "invalid escape sequence")
			}
			value := int(escaped - '0')
			for count := 1; count < 3 && digit(scanner.peek(0)); count++ {
				value = value*10 + int(scanner.advance()-'0')
			}
			if value > 255 {
				scanner.fail(at, "decimal escape exceeds 255")
			}
			result.WriteByte(byte(value))
		}
	}
	scanner.fail(at, "unfinished quoted string")
	return ""
}

// writeExtendedUTF8 encodes as Lua does: the original utf-8 scheme of up to six bytes, for any
// value below 2^31, surrogates included. go's encoder accepts only valid code points.
func writeExtendedUTF8(result *strings.Builder, value uint32) {
	if value < 0x80 {
		result.WriteByte(byte(value))
		return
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
	result.Write(encoded[position:])
}

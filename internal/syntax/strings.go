package syntax

import "strings"

func hexadecimalDigit(character byte) bool {
	return digit(character) || character >= 'a' && character <= 'f' || character >= 'A' && character <= 'F'
}

func hexadecimalValue(character byte) uint32 {
	if digit(character) {
		return uint32(character - '0')
	}
	return uint32(character|0x20-'a') + 10
}

func (scanner *lexer) quotedString() string {
	quote := scanner.advance()
	var result strings.Builder
	// an error inside an escape shows the string so far and the escape as written, up to and
	// including the character that is wrong.
	escape := 0
	require := func(valid bool, message string) {
		if valid {
			return
		}
		end := min(scanner.offset+1, len(scanner.source))
		scanner.fail(message, quoteNear(string(quote)+result.String()+scanner.source[escape:end]))
	}
	for scanner.offset < len(scanner.source) {
		if scanner.peek(0) == '\n' || scanner.peek(0) == '\r' {
			scanner.fail("unfinished string", quoteNear(string(quote)+result.String()))
		}
		character := scanner.advance()
		if character == quote {
			return result.String()
		}
		if character != '\\' {
			result.WriteByte(character)
			continue
		}
		if scanner.offset == len(scanner.source) {
			break
		}
		escape = scanner.offset - 1
		switch escaped := scanner.peek(0); escaped {
		case 'a', 'b', 'f', 'n', 'r', 't', 'v':
			scanner.advance()
			result.WriteByte("\a\b\f\n\r\t\v"[strings.IndexByte("abfnrtv", escaped)])
		case '\\', '\'', '"', '\n', '\r':
			result.WriteByte(scanner.advance())
		case 'z':
			scanner.advance()
			for whitespace(scanner.peek(0)) {
				scanner.advance()
			}
		case 'x':
			scanner.advance()
			var value uint32
			for range 2 {
				require(hexadecimalDigit(scanner.peek(0)), "hexadecimal digit expected")
				value = value<<4 | hexadecimalValue(scanner.advance())
			}
			result.WriteByte(byte(value))
		case 'u':
			scanner.advance()
			require(scanner.peek(0) == '{', "missing '{'")
			scanner.advance()
			require(hexadecimalDigit(scanner.peek(0)), "hexadecimal digit expected")
			value := hexadecimalValue(scanner.advance())
			for hexadecimalDigit(scanner.peek(0)) {
				require(value <= 0x7FFFFFFF>>4, "UTF-8 value too large")
				value = value<<4 | hexadecimalValue(scanner.advance())
			}
			require(scanner.peek(0) == '}', "missing '}'")
			scanner.advance()
			writeExtendedUTF8(&result, value)
		default:
			require(digit(escaped), "invalid escape sequence")
			value := 0
			for count := 0; count < 3 && digit(scanner.peek(0)); count++ {
				value = value*10 + int(scanner.advance()-'0')
			}
			require(value <= 255, "decimal escape too large")
			result.WriteByte(byte(value))
		}
	}
	scanner.fail("unfinished string", "<eof>")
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

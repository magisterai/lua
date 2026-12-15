package syntax

import (
	"fmt"
	"strconv"
	"strings"
)

// a token's text is what a name, a number or a string says. a keyword or symbol needs none.
type token struct {
	kind tokenKind
	text string
	at   Position
	// line is where the token ends, which is the line the reference reports an error at.
	line int32
	// end is the offset just past the token in the source.
	end int32
}

// reported is the position the reference has in mind once it has read this token: where the
// token begins, on the line where it ends.
func (current token) reported() Position {
	return Position{Offset: current.at.Offset, Line: current.line, Column: current.at.Column}
}

// near is the text that follows "near" in an error message about this token. a string is shown
// with its delimiters: a quoted one as its value between them, a long one as it was written.
func (current *token) near(source string) string {
	switch current.kind {
	case tokenEnd:
		return "<eof>"
	case tokenName, tokenNumber:
		return "'" + current.text + "'"
	case tokenString:
		if quote := source[current.at.Offset]; quote != '[' {
			return quoteNear(string(quote) + current.text + string(quote))
		}
		return quoteNear(source[current.at.Offset:current.end])
	case tokenOther:
		if character := current.text[0]; character < ' ' || character > '~' {
			return fmt.Sprintf("'<\\%d>'", character)
		}
		return "'" + current.text + "'"
	}
	return "'" + spellings[current.kind] + "'"
}

// quoteNear cuts the text at a zero byte, as the reference's C string formatting does.
func quoteNear(text string) string {
	if end := strings.IndexByte(text, 0); end >= 0 {
		text = text[:end]
	}
	return "'" + text + "'"
}

type lexer struct {
	source string
	offset int
	line   int
	column int
}

func (scanner *lexer) position() Position {
	return Position{Offset: int32(scanner.offset), Line: int32(scanner.line), Column: int32(scanner.column)}
}

// fail reports an error at the line the scanner has reached, as the reference does. near is
// the text the message ends with, or empty.
func (scanner *lexer) fail(message, near string) {
	if near != "" {
		message += " near " + near
	}
	panic(&Error{At: Position{Offset: int32(scanner.offset), Line: int32(scanner.line), Column: int32(scanner.column)}, Message: message})
}

func (scanner *lexer) peek(distance int) byte {
	if scanner.offset+distance >= len(scanner.source) {
		return 0
	}
	return scanner.source[scanner.offset+distance]
}

func (scanner *lexer) advance() byte {
	character := scanner.source[scanner.offset]
	scanner.offset++
	scanner.column++
	if character == '\n' || character == '\r' {
		if following := scanner.peek(0); following != character && (following == '\n' || following == '\r') {
			scanner.offset++
		}
		scanner.line++
		scanner.column = 1
		return '\n'
	}
	return character
}

func whitespace(character byte) bool {
	return character == ' ' || character == '\t' || character == '\n' || character == '\r' ||
		character == '\v' || character == '\f'
}

func letter(character byte) bool {
	return character >= 'a' && character <= 'z' || character >= 'A' && character <= 'Z' || character == '_'
}

func digit(character byte) bool { return character >= '0' && character <= '9' }

func (scanner *lexer) longDelimiter() (int, bool) {
	if scanner.peek(0) != '[' {
		return 0, false
	}
	distance := 1
	for scanner.peek(distance) == '=' {
		distance++
	}
	return distance - 1, scanner.peek(distance) == '['
}

func (scanner *lexer) longString(level int, at Position, what string) string {
	for range level + 2 {
		scanner.advance()
	}
	if scanner.peek(0) == '\n' || scanner.peek(0) == '\r' {
		scanner.advance()
	}
	var result strings.Builder
	keep := what == "string"
	closing := "]" + strings.Repeat("=", level) + "]"
	for scanner.offset < len(scanner.source) {
		if strings.HasPrefix(scanner.source[scanner.offset:], closing) {
			for range len(closing) {
				scanner.advance()
			}
			return result.String()
		}
		character := scanner.advance()
		if keep {
			result.WriteByte(character)
		}
	}
	scanner.fail(fmt.Sprintf("unfinished long %s (starting at line %d)", what, at.Line), "<eof>")
	return ""
}

// numeral converts the text of a numeral, which the scanner delimits loosely, and reports whether
// it is one. a decimal integer too large for 64 bits is a float; a hexadecimal one wraps around.
func numeral(text string) (Literal, bool) {
	hexadecimal := strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X")
	floating := strings.ContainsAny(text, ".pP") || !hexadecimal && strings.ContainsAny(text, "eE")
	if !floating && hexadecimal && len(text) > 2 {
		var value uint64
		for _, character := range []byte(text[2:]) {
			if !hexadecimalDigit(character) {
				return Literal{}, false
			}
			value = value*16 + uint64(hexadecimalValue(character))
		}
		return Literal{Kind: IntegerLiteral, Integer: int64(value)}, true
	}
	if !floating {
		if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
			return Literal{Kind: IntegerLiteral, Integer: integer}, true
		}
	}
	if hexadecimal && !strings.ContainsAny(text, "pP") {
		text += "p0"
	}
	if strings.Contains(text, "_") {
		return Literal{}, false
	}
	number, err := strconv.ParseFloat(text, 64)
	if err != nil {
		if failure, ok := err.(*strconv.NumError); !ok || failure.Err != strconv.ErrRange {
			return Literal{}, false
		}
	}
	return Literal{Kind: FloatLiteral, Float: number}, true
}

// next scans a token and records the line it ends on.
func (scanner *lexer) next() token {
	scanned := scanner.scan()
	scanned.line, scanned.end = int32(scanner.line), int32(scanner.offset)
	return scanned
}

func (scanner *lexer) scan() token {
	for scanner.offset < len(scanner.source) {
		if whitespace(scanner.peek(0)) {
			scanner.advance()
			continue
		}
		if scanner.peek(0) != '-' || scanner.peek(1) != '-' {
			break
		}
		at := scanner.position()
		scanner.advance()
		scanner.advance()
		if level, long := scanner.longDelimiter(); long {
			scanner.longString(level, at, "comment")
		} else {
			for scanner.offset < len(scanner.source) && scanner.peek(0) != '\n' && scanner.peek(0) != '\r' {
				scanner.advance()
			}
		}
	}
	at := scanner.position()
	if scanner.offset == len(scanner.source) {
		return token{kind: tokenEnd, at: at}
	}
	character := scanner.peek(0)
	if letter(character) {
		for letter(scanner.peek(0)) || digit(scanner.peek(0)) {
			scanner.advance()
		}
		text := scanner.source[at.Offset:scanner.offset]
		return token{kind: keyword(text), text: text, at: at}
	}
	if digit(character) || character == '.' && digit(scanner.peek(1)) {
		previous := byte(0)
		exponents := "eE"
		if character == '0' && (scanner.peek(1) == 'x' || scanner.peek(1) == 'X') {
			exponents = "pP"
		}
		for {
			current := scanner.peek(0)
			if !letter(current) && !digit(current) && current != '.' &&
				!((current == '+' || current == '-') && strings.ContainsRune(exponents, rune(previous))) {
				break
			}
			previous = scanner.advance()
		}
		text := scanner.source[at.Offset:scanner.offset]
		if _, valid := numeral(text); !valid {
			scanner.fail("malformed number", "'"+text+"'")
		}
		return token{kind: tokenNumber, text: text, at: at}
	}
	if character == '\'' || character == '"' {
		return token{kind: tokenString, text: scanner.quotedString(), at: at}
	}
	if level, long := scanner.longDelimiter(); long {
		return token{kind: tokenString, text: scanner.longString(level, at, "string"), at: at}
	} else if level > 0 {
		scanner.fail("invalid long string delimiter", "'["+strings.Repeat("=", level)+"'")
	}
	rest := scanner.source[scanner.offset:]
	for _, kind := range longSymbols {
		if spelling := spellings[kind]; strings.HasPrefix(rest, spelling) {
			scanner.offset += len(spelling)
			scanner.column += len(spelling)
			return token{kind: kind, at: at}
		}
	}
	scanner.offset++
	scanner.column++
	if kind := singleSymbols[character]; kind != tokenEnd {
		return token{kind: kind, at: at}
	}
	// any other byte is a token of its own, which no rule of the grammar accepts.
	return token{kind: tokenOther, text: string([]byte{character}), at: at}
}

package syntax

import (
	"fmt"
	"strconv"
	"strings"
)

type token struct {
	kind string
	text string
	at   Position
	// line is where the token ends, which is the line the reference reports an error at.
	line int32
	// end is the offset just past the token in the source.
	end int32
}

// near is the text that follows "near" in an error message about this token. a string is shown
// with its delimiters: a quoted one as its value between them, a long one as it was written.
func (current *token) near(source string) string {
	switch current.kind {
	case "eof":
		return "<eof>"
	case "name", "number":
		return "'" + current.text + "'"
	case "string":
		if quote := source[current.at.Offset]; quote != '[' {
			return quoteNear(string(quote) + current.text + string(quote))
		}
		return quoteNear(source[current.at.Offset:current.end])
	}
	if len(current.kind) == 1 && (current.kind[0] < ' ' || current.kind[0] > '~') {
		return fmt.Sprintf("'<\\%d>'", current.kind[0])
	}
	return "'" + current.kind + "'"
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
	return Position{Offset: scanner.offset, Line: scanner.line, Column: scanner.column}
}

// fail reports an error at the line the scanner has reached, as the reference does. near is
// the text the message ends with, or empty.
func (scanner *lexer) fail(message, near string) {
	if near != "" {
		message += " near " + near
	}
	panic(&Error{At: Position{Offset: scanner.offset, Line: scanner.line, Column: scanner.column}, Message: message})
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
	closing := "]" + strings.Repeat("=", level) + "]"
	for scanner.offset < len(scanner.source) {
		if strings.HasPrefix(scanner.source[scanner.offset:], closing) {
			for range len(closing) {
				scanner.advance()
			}
			return result.String()
		}
		result.WriteByte(scanner.advance())
	}
	scanner.fail(fmt.Sprintf("unfinished long %s (starting at line %d)", what, at.Line), "<eof>")
	return ""
}

// malformedNumber reports whether the text of a numeral, which the scanner delimits loosely,
// is not a number.
func malformedNumber(text string) bool {
	hexadecimal := strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X")
	floating := strings.ContainsAny(text, ".pP") || !hexadecimal && strings.ContainsAny(text, "eE")
	if !floating && hexadecimal && len(text) > 2 {
		for _, character := range []byte(text[2:]) {
			if !hexadecimalDigit(character) {
				return true
			}
		}
		return false
	}
	if !floating {
		if _, err := strconv.ParseInt(text, 10, 64); err == nil {
			return false
		}
	}
	if hexadecimal && !strings.ContainsAny(text, "pP") {
		text += "p0"
	}
	if strings.Contains(text, "_") {
		return true
	}
	if _, err := strconv.ParseFloat(text, 64); err != nil {
		failure, ok := err.(*strconv.NumError)
		return !ok || failure.Err != strconv.ErrRange
	}
	return false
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
		return token{kind: "eof", at: at}
	}
	character := scanner.peek(0)
	if letter(character) {
		for letter(scanner.peek(0)) || digit(scanner.peek(0)) {
			scanner.advance()
		}
		text := scanner.source[at.Offset:scanner.offset]
		kind := "name"
		switch text {
		case "and", "break", "do", "else", "elseif", "end", "false", "for", "function", "goto", "if", "in",
			"local", "nil", "not", "or", "repeat", "return", "then", "true", "until", "while":
			kind = text
		}
		return token{kind: kind, text: text, at: at}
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
		if malformedNumber(text) {
			scanner.fail("malformed number", "'"+text+"'")
		}
		return token{kind: "number", text: text, at: at}
	}
	if character == '\'' || character == '"' {
		return token{kind: "string", text: scanner.quotedString(), at: at}
	}
	if level, long := scanner.longDelimiter(); long {
		return token{kind: "string", text: scanner.longString(level, at, "string"), at: at}
	} else if level > 0 {
		scanner.fail("invalid long string delimiter", "'["+strings.Repeat("=", level)+"'")
	}
	for _, symbol := range []string{"...", "..", "//", "==", "~=", "<=", ">=", "<<", ">>", "::"} {
		if strings.HasPrefix(scanner.source[scanner.offset:], symbol) {
			for range len(symbol) {
				scanner.advance()
			}
			return token{kind: symbol, text: symbol, at: at}
		}
	}
	// any other byte is a token of its own, which no rule of the grammar accepts.
	scanner.offset++
	scanner.column++
	return token{kind: string(character), text: string(character), at: at}
}

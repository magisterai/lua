package syntax

import "strings"

type token struct {
	kind string
	text string
	at   Position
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

func (scanner *lexer) fail(at Position, message string) {
	panic(&Error{At: at, Message: message})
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

func (scanner *lexer) longString(level int, at Position) string {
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
	scanner.fail(at, "unfinished long string or comment")
	return ""
}

func (scanner *lexer) next() token {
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
			scanner.longString(level, at)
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
		if strings.Contains("|and|break|do|else|elseif|end|false|for|function|global|goto|if|in|local|nil|not|or|"+
			"repeat|return|then|true|until|while|", "|"+text+"|") {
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
		return token{kind: "number", text: scanner.source[at.Offset:scanner.offset], at: at}
	}
	if character == '\'' || character == '"' {
		return token{kind: "string", text: scanner.quotedString(at), at: at}
	}
	if level, long := scanner.longDelimiter(); long {
		return token{kind: "string", text: scanner.longString(level, at), at: at}
	}
	for _, symbol := range []string{"...", "..", "//", "==", "~=", "<=", ">=", "<<", ">>", "::"} {
		if strings.HasPrefix(scanner.source[scanner.offset:], symbol) {
			for range len(symbol) {
				scanner.advance()
			}
			return token{kind: symbol, text: symbol, at: at}
		}
	}
	if !strings.ContainsRune("+-*/%^#&~|<>=(){}[];:,.", rune(character)) {
		scanner.fail(at, "unexpected character")
	}
	scanner.advance()
	return token{kind: string(character), text: string(character), at: at}
}

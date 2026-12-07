package library

import (
	"strings"

	"github.com/magisterai/lua"
)

// the matcher is a port of C Lua's, kept close to it so that it accepts and rejects the same
// patterns with the same messages. positions are byte indices; -1 stands for C's NULL.

const (
	maximumCaptures     = 32
	maximumPatternDepth = 200
	captureUnfinished   = -1
	capturePosition     = -2
	// stepsPerUnit is how many matching steps one unit of the instruction budget buys. a
	// backtracking pattern can take time exponential in its subject, so the work is counted.
	stepsPerUnit = 16
	// stepsPerCharge is how many steps a matcher takes before it charges for them. charging is
	// where a call learns that its budget is spent or its context done, so a match that takes
	// long must do it as it goes.
	stepsPerCharge = 1 << 16
)

type patternCapture struct{ start, length int }

type patternMatcher struct {
	source, pattern string
	level           int
	captures        [maximumCaptures]patternCapture
	// steps are the matching steps not yet charged to the instruction budget, and limit is how
	// many the matcher may take before it charges them to call.
	steps, limit uint64
	call         lua.CallContext
	// lead is the plain character the pattern begins with, when seeks says that it must.
	lead  byte
	seeks bool
}

// patternFailure carries a malformed-pattern message, or the error of a charge the call could
// not pay, out of the recursive matcher.
type patternFailure struct {
	message string
	cause   error
}

func (matcher *patternMatcher) fail(message string) { panic(&patternFailure{message: message}) }

func (matcher *patternMatcher) step() {
	if matcher.steps++; matcher.steps > matcher.limit {
		matcher.charge()
	}
}

// allowance is how many steps a matcher takes before its next charge: never more than the
// budget pays for.
func (matcher *patternMatcher) allowance() uint64 {
	return min(matcher.call.Budget(), stepsPerCharge/stepsPerUnit) * stepsPerUnit
}

func (matcher *patternMatcher) charge() {
	units := matcher.steps / stepsPerUnit
	if err := matcher.call.Spend(units); err != nil {
		matcher.steps = 0
		panic(&patternFailure{cause: err})
	}
	matcher.steps -= units * stepsPerUnit
	matcher.limit = matcher.allowance()
}

// at reads a byte, with a zero past the end as C's terminator provides.
func at(text string, position int) byte {
	if position < len(text) {
		return text[position]
	}
	return 0
}

func (matcher *patternMatcher) reset() { matcher.level = 0 }

func (matcher *patternMatcher) classEnd(position int) int {
	pattern := matcher.pattern
	character := pattern[position]
	position++
	switch character {
	case '%':
		if position == len(pattern) {
			matcher.fail("malformed pattern (ends with '%')")
		}
		return position + 1
	case '[':
		if at(pattern, position) == '^' {
			position++
		}
		for {
			if position == len(pattern) {
				matcher.fail("malformed pattern (missing ']')")
			}
			current := pattern[position]
			position++
			if current == '%' && position < len(pattern) {
				position++
			}
			if at(pattern, position) == ']' {
				break
			}
		}
		return position + 1
	}
	return position
}

// characterClasses has, for each character, a bit for every class it is in, and classBits the
// bit of the class a lower-case letter names. a test of a character against a class is then two
// loads, where the reference asks the C library.
var characterClasses, classBits = classTables()

func classTables() (characters [256]uint16, bits [256]uint16) {
	for index, letter := range []byte("acdglpsuwxz") {
		bits[letter] = 1 << index
		for character := range 256 {
			if inClass(byte(character), letter) {
				characters[character] |= 1 << index
			}
		}
	}
	return characters, bits
}

// inClass is what the classes are, in the C locale.
func inClass(character, letter byte) bool {
	digit := character >= '0' && character <= '9'
	alphabetic := character|0x20 >= 'a' && character|0x20 <= 'z'
	switch letter {
	case 'a':
		return alphabetic
	case 'c':
		return character < 0x20 || character == 0x7f
	case 'd':
		return digit
	case 'g':
		return character > 0x20 && character < 0x7f
	case 'l':
		return character >= 'a' && character <= 'z'
	case 'p':
		return character > 0x20 && character < 0x7f && !digit && !alphabetic
	case 's':
		return character == ' ' || character >= '\t' && character <= '\r'
	case 'u':
		return character >= 'A' && character <= 'Z'
	case 'w':
		return digit || alphabetic
	case 'x':
		return digit || character|0x20 >= 'a' && character|0x20 <= 'f'
	}
	// z is deprecated, and still honored by the reference implementation.
	return character == 0
}

// classMatches tests a character against the class a letter after '%' names. an upper-case
// letter is the complement of its class, and any other character stands for itself.
func classMatches(character, class byte) bool {
	bit := classBits[class|0x20]
	if bit == 0 {
		return class == character
	}
	return (characterClasses[character]&bit != 0) != (class&0x20 == 0)
}

// setMatches tests a character against the set from position to end, which are the indices of
// its '[' and ']'.
func (matcher *patternMatcher) setMatches(character byte, position, end int) bool {
	pattern, positive := matcher.pattern, true
	if pattern[position+1] == '^' {
		positive = false
		position++
	}
	for position++; position < end; position++ {
		switch {
		case pattern[position] == '%':
			position++
			if classMatches(character, at(pattern, position)) {
				return positive
			}
		case at(pattern, position+1) == '-' && position+2 < end:
			position += 2
			if pattern[position-2] <= character && character <= pattern[position] {
				return positive
			}
		case pattern[position] == character:
			return positive
		}
	}
	return !positive
}

func (matcher *patternMatcher) singleMatches(source, position, end int) bool {
	matcher.step()
	if source >= len(matcher.source) {
		return false
	}
	character := matcher.source[source]
	switch matcher.pattern[position] {
	case '.':
		return true
	case '%':
		return classMatches(character, matcher.pattern[position+1])
	case '[':
		return matcher.setMatches(character, position, end-1)
	}
	return matcher.pattern[position] == character
}

func (matcher *patternMatcher) balance(source, position int) int {
	if position >= len(matcher.pattern)-1 {
		matcher.fail("malformed pattern (missing arguments to '%b')")
	}
	if source >= len(matcher.source) || matcher.source[source] != matcher.pattern[position] {
		return -1
	}
	open, closing, depth := matcher.pattern[position], matcher.pattern[position+1], 1
	for source++; source < len(matcher.source); source++ {
		matcher.step()
		switch matcher.source[source] {
		case closing:
			if depth--; depth == 0 {
				return source + 1
			}
		case open:
			depth++
		}
	}
	return -1
}

func (matcher *patternMatcher) maximumExpansion(source, position, end, depth int) int {
	count := 0
	for matcher.singleMatches(source+count, position, end) {
		count++
	}
	for ; count >= 0; count-- {
		if result := matcher.match(source+count, end+1, depth); result >= 0 {
			return result
		}
	}
	return -1
}

func (matcher *patternMatcher) minimumExpansion(source, position, end, depth int) int {
	for {
		if result := matcher.match(source, end+1, depth); result >= 0 {
			return result
		}
		if !matcher.singleMatches(source, position, end) {
			return -1
		}
		source++
	}
}

func (matcher *patternMatcher) startCapture(source, position, kind, depth int) int {
	if matcher.level >= maximumCaptures {
		matcher.fail("too many captures")
	}
	matcher.captures[matcher.level] = patternCapture{start: source, length: kind}
	matcher.level++
	result := matcher.match(source, position, depth)
	if result < 0 {
		matcher.level--
	}
	return result
}

func (matcher *patternMatcher) endCapture(source, position, depth int) int {
	level := matcher.level - 1
	for ; level >= 0; level-- {
		if matcher.captures[level].length == captureUnfinished {
			break
		}
	}
	if level < 0 {
		matcher.fail("invalid pattern capture")
	}
	matcher.captures[level].length = source - matcher.captures[level].start
	result := matcher.match(source, position, depth)
	if result < 0 {
		matcher.captures[level].length = captureUnfinished
	}
	return result
}

func (matcher *patternMatcher) checkCapture(digit byte) int {
	level := int(digit) - '1'
	if level < 0 || level >= matcher.level || matcher.captures[level].length == captureUnfinished {
		matcher.fail("invalid capture index %" + string(rune('1'+level)))
	}
	return level
}

func (matcher *patternMatcher) backReference(source int, digit byte) int {
	capture := matcher.captures[matcher.checkCapture(digit)]
	if capture.length < 0 {
		// a position capture holds no text to match again. C Lua compares its marker as an
		// unsigned length, which no subject is long enough for.
		return -1
	}
	captured := matcher.source[capture.start : capture.start+capture.length]
	if strings.HasPrefix(matcher.source[source:], captured) {
		return source + capture.length
	}
	return -1
}

// match reports where a match of the pattern from position ends when it starts at source. depth
// is how many matches may still nest in this one, which bounds the go stack a pattern can use.
func (matcher *patternMatcher) match(source, position, depth int) int {
	if depth == 0 {
		matcher.fail("pattern too complex")
	}
	depth--
	pattern := matcher.pattern
	for position != len(pattern) {
		matcher.step()
		switch pattern[position] {
		case '(':
			if at(pattern, position+1) == ')' {
				return matcher.startCapture(source, position+2, capturePosition, depth)
			}
			return matcher.startCapture(source, position+1, captureUnfinished, depth)
		case ')':
			return matcher.endCapture(source, position+1, depth)
		case '$':
			if position+1 == len(pattern) {
				if source == len(matcher.source) {
					return source
				}
				return -1
			}
		case '%':
			switch next := at(pattern, position+1); {
			case next == 'b':
				if source = matcher.balance(source, position+2); source < 0 {
					return -1
				}
				position += 4
				continue
			case next == 'f':
				position += 2
				if at(pattern, position) != '[' {
					matcher.fail("missing '[' after '%f' in pattern")
				}
				end := matcher.classEnd(position)
				previous := byte(0)
				if source != 0 {
					previous = matcher.source[source-1]
				}
				if matcher.setMatches(previous, position, end-1) ||
					!matcher.setMatches(at(matcher.source, source), position, end-1) {
					return -1
				}
				position = end
				continue
			case next >= '0' && next <= '9':
				if source = matcher.backReference(source, next); source < 0 {
					return -1
				}
				position += 2
				continue
			}
		}
		// most items are one character, whose end needs no finding.
		end := position + 1
		if item := pattern[position]; item == '%' || item == '[' {
			end = matcher.classEnd(position)
		}
		suffix := at(pattern, end)
		if !matcher.singleMatches(source, position, end) {
			if suffix == '*' || suffix == '?' || suffix == '-' {
				position = end + 1
				continue
			}
			return -1
		}
		switch suffix {
		case '?':
			if result := matcher.match(source+1, end+1, depth); result >= 0 {
				return result
			}
			position = end + 1
		case '+':
			return matcher.maximumExpansion(source+1, position, end, depth)
		case '*':
			return matcher.maximumExpansion(source, position, end, depth)
		case '-':
			return matcher.minimumExpansion(source, position, end, depth)
		default:
			source++
			position = end
		}
	}
	return source
}

// capture returns capture number index of a match from start to end as text, or as a position.
// with no captures at all, capture zero is the whole match.
func (matcher *patternMatcher) capture(index, start, end int) (text string, position int64, isPosition bool) {
	if index >= matcher.level {
		if index != 0 {
			matcher.fail("invalid capture index %" + string(rune('1'+index)))
		}
		return matcher.source[start:end], 0, false
	}
	captured := matcher.captures[index]
	switch captured.length {
	case captureUnfinished:
		matcher.fail("unfinished capture")
	case capturePosition:
		return "", int64(captured.start) + 1, true
	}
	return matcher.source[captured.start : captured.start+captured.length], 0, false
}

// leadingLiteral is the plain character a pattern begins with, when it must: one that is no
// class, set or capture, and that no '*', '?' or '-' after it makes optional. such a pattern
// matches only where that character stands.
func leadingLiteral(pattern string) (byte, bool) {
	if len(pattern) == 0 {
		return 0, false
	}
	switch pattern[0] {
	case '(', ')', '$', '%', '.', '[':
		return 0, false
	}
	if len(pattern) > 1 {
		switch pattern[1] {
		case '*', '?', '-':
			return 0, false
		}
	}
	return pattern[0], true
}

// seek is the next place from start where the pattern's leading character stands, or -1. a
// search for a pattern that begins with one goes from one such place to the next, and is charged
// the two steps that trying each place between them takes.
func (matcher *patternMatcher) seek(start int) int {
	found := strings.IndexByte(matcher.source[start:], matcher.lead)
	skipped := found
	if found < 0 {
		skipped = len(matcher.source) - start + 1
	}
	if matcher.steps += 2 * uint64(skipped); matcher.steps > matcher.limit {
		matcher.charge()
	}
	if found < 0 {
		return -1
	}
	return start + found
}

func plainPattern(pattern string) bool { return !strings.ContainsAny(pattern, "^$*+?.([%-") }

package lua

import (
	"bytes"
	"math"
	"strconv"
	"strings"
)

func numberSpace(character byte) bool {
	return character == ' ' || character >= '\t' && character <= '\r'
}

// parseNumber converts text the way the lua lexer reads a numeral, with surrounding white space
// and one sign allowed. a decimal integer too large for 64 bits becomes a float; a hexadecimal
// integer wraps around instead.
func parseNumber(text string) (Value, bool) {
	for len(text) != 0 && numberSpace(text[0]) {
		text = text[1:]
	}
	for len(text) != 0 && numberSpace(text[len(text)-1]) {
		text = text[:len(text)-1]
	}
	digits, negative := text, false
	if len(digits) != 0 && (digits[0] == '-' || digits[0] == '+') {
		digits, negative = digits[1:], digits[0] == '-'
	}
	if len(digits) == 0 || digits[0] == '-' || digits[0] == '+' {
		return Nil(), false
	}
	hexadecimal := len(digits) > 1 && digits[0] == '0' && (digits[1] == 'x' || digits[1] == 'X')
	allowed, integral := "0123456789.eE+-", !strings.ContainsAny(digits, ".eE")
	if hexadecimal {
		allowed, integral = "0123456789abcdefABCDEF.pP+-", !strings.ContainsAny(digits, ".pP")
		digits = digits[2:]
	}
	// strconv accepts spellings lua does not: underscores, infinities, and not-a-number.
	if len(strings.Trim(digits, allowed)) != 0 || len(digits) == 0 {
		return Nil(), false
	}
	if integral && hexadecimal {
		var value uint64
		for _, character := range []byte(digits) {
			digit, _ := strconv.ParseUint(string(character), 16, 4)
			value = value*16 + digit
		}
		if negative {
			value = -value
		}
		return Integer(int64(value)), true
	}
	if integral {
		signed := digits
		if negative {
			signed = "-" + digits
		}
		if integer, err := strconv.ParseInt(signed, 10, 64); err == nil {
			return Integer(integer), true
		}
	}
	if hexadecimal {
		digits = "0x" + digits
		if !strings.ContainsAny(digits, "pP") {
			digits += "p0"
		}
	}
	number, err := strconv.ParseFloat(digits, 64)
	if err != nil {
		if failure, ok := err.(*strconv.NumError); !ok || failure.Err != strconv.ErrRange {
			return Nil(), false
		}
	}
	if negative {
		number = -number
	}
	return Float(number), true
}

// formatFloat follows lua 5.5: fifteen significant digits unless that loses the value, then
// seventeen, and a float that would read back as an integer keeps a ".0".
func formatFloat(number float64) string {
	var storage [32]byte
	return string(appendFloat(storage[:0], number))
}

// appendFloat appends a float as lua writes one: the shortest of fifteen or seventeen digits
// that reads back as the same number, and never one that could be taken for an integer.
func appendFloat(text []byte, number float64) []byte {
	switch {
	case math.IsInf(number, 1):
		return append(text, "inf"...)
	case math.IsInf(number, -1):
		return append(text, "-inf"...)
	case math.IsNaN(number):
		if math.Signbit(number) {
			return append(text, "-nan"...)
		}
		return append(text, "nan"...)
	}
	start := len(text)
	text = strconv.AppendFloat(text, number, 'g', 15, 64)
	if parsed, _ := strconv.ParseFloat(string(text[start:]), 64); parsed != number {
		text = strconv.AppendFloat(text[:start], number, 'g', 17, 64)
	}
	if !bytes.ContainsAny(text[start:], ".e") {
		text = append(text, ".0"...)
	}
	return text
}

// numberText is the string form of a number, or false for any other value.
func numberText(value Value) (string, bool) {
	switch value.Kind() {
	case IntegerKind:
		return strconv.FormatInt(int64(value.payload), 10), true
	case FloatKind:
		return formatFloat(math.Float64frombits(value.payload)), true
	}
	return "", false
}

// stringOrNumber is the text of a value C Lua accepts wherever it wants a string.
func (state *State) stringOrNumber(value Value) (string, bool) {
	if value.Kind() == StringKind {
		return state.strings.at(value.index()).value.text, true
	}
	return numberText(value)
}

// coerced is the number an arithmetic operand stands for: itself, or the number a string spells.
func (state *State) coerced(value Value) (Value, bool) {
	switch value.Kind() {
	case IntegerKind, FloatKind:
		return value, true
	case StringKind:
		return parseNumber(state.strings.at(value.index()).value.text)
	}
	return Nil(), false
}

// ToNumber is the number a value stands for in arithmetic: a number, or a string that spells one.
func (state *State) ToNumber(value Value) (Value, bool) {
	if state.validate(value) != nil {
		return Nil(), false
	}
	return state.coerced(value)
}

// ToText is the text of a value Lua accepts wherever it wants a string: a string, or a number
// as tostring writes it.
func (state *State) ToText(value Value) (string, bool) {
	if value.Kind() == StringKind {
		// one look at the string finds whether it is alive and what it says.
		slot := resolveSlot(state, &state.strings, value, StringKind)
		if slot == nil {
			return "", false
		}
		return slot.value.text, true
	}
	if state.closed {
		return "", false
	}
	return numberText(value)
}

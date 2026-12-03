package lua

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// a conversion specification as C's printf reads it. Lua allows at most two digits each of
// width and precision.
type formatSpecification struct {
	// body is the specification after its '%', verb included.
	body      string
	flags     string
	width     int
	precision int
	verb      byte
}

const (
	integerFlags  = "-+0 "
	unsignedFlags = "-0"
	hexFlags      = "-#0"
	floatFlags    = "-+#0 "
	minimalFlags  = "-"
)

// parseSpecification reads the text after a '%'. it reports the specification and how many
// bytes it took, verb included.
func parseSpecification(format string) (formatSpecification, int, error) {
	length := 0
	for length < len(format) && strings.IndexByte(floatFlags+"123456789.", format[length]) >= 0 {
		length++
	}
	if length+1 >= 22 {
		return formatSpecification{}, 0, fmt.Errorf("invalid format (too long)")
	}
	specification := formatSpecification{precision: -1}
	if length < len(format) {
		specification.verb = format[length]
		length++
	}
	specification.body = format[:length]
	return specification, length, nil
}

// check applies C Lua's checkformat: only the listed flags, a width that does not start with
// '0', and a precision only where one makes sense.
func (specification *formatSpecification) check(flags string, precision bool) error {
	body := specification.body[:len(specification.body)-1]
	position := 0
	for position < len(body) && strings.IndexByte(flags, body[position]) >= 0 {
		position++
	}
	specification.flags = body[:position]
	digits := func() int {
		start := position
		for position < len(body) && position-start < 2 && body[position] >= '0' && body[position] <= '9' {
			position++
		}
		value, _ := strconv.Atoi(body[start:position])
		return value
	}
	if position >= len(body) || body[position] != '0' {
		specification.width = digits()
		if position < len(body) && body[position] == '.' && precision {
			position++
			specification.precision = digits()
		}
	}
	if position != len(body) {
		return fmt.Errorf("invalid conversion specification: '%%%s'", specification.body)
	}
	return nil
}

func (specification *formatSpecification) has(flag byte) bool {
	return strings.IndexByte(specification.flags, flag) >= 0
}

// pad applies the width: on the right with '-', otherwise on the left with spaces.
func (specification *formatSpecification) pad(text string) string {
	if len(text) >= specification.width {
		return text
	}
	padding := strings.Repeat(" ", specification.width-len(text))
	if specification.has('-') {
		return text + padding
	}
	return padding + text
}

// goFormat is the specification as go's fmt understands it, with the given verb.
func (specification *formatSpecification) goFormat(verb byte) string {
	format := "%" + specification.flags
	if specification.width != 0 {
		format += strconv.Itoa(specification.width)
	}
	if specification.precision >= 0 {
		format += "." + strconv.Itoa(specification.precision)
	}
	return format + string(verb)
}

func stringFormat(call CallContext) (int, error) {
	format, err := call.stringArgument(0)
	if err != nil {
		return 0, err
	}
	var storage [128]byte
	result := storage[:0]
	argument := 0
	for position := 0; position < len(format); position++ {
		if format[position] != '%' {
			result = append(result, format[position])
			continue
		}
		position++
		if position < len(format) && format[position] == '%' {
			result = append(result, '%')
			continue
		}
		argument++
		if argument >= call.argumentCount {
			return 0, call.argumentError(argument+1, "no value")
		}
		specification, length, err := parseSpecification(format[position:])
		if err != nil {
			return 0, call.thread.raiseText(err.Error())
		}
		position += length - 1
		if result, err = call.formatItem(result, &specification, argument); err != nil {
			return 0, err
		}
		if len(result) > maximumStringBytes {
			return 0, errNotEnoughMemory
		}
	}
	return call.returnBytes(result)
}

// formatItem appends one converted argument. the two commonest conversions, a plain %d and a
// plain %s, are written without go's fmt.
func (call CallContext) formatItem(result []byte, specification *formatSpecification, argument int) ([]byte, error) {
	plain := len(specification.body) == 1
	if plain && (specification.verb == 'd' || specification.verb == 'i') {
		integer, err := call.requiredInteger(argument)
		return strconv.AppendInt(result, integer, 10), err
	}
	if plain && specification.verb == 's' {
		if value := call.argument(argument); value.Kind() == StringKind {
			return append(result, call.thread.strings.at(value.index()).value.text...), nil
		}
	}
	text, err := call.formatted(specification, argument)
	return append(result, text...), err
}

func (call CallContext) formatted(specification *formatSpecification, argument int) (string, error) {
	fail := func(err error) (string, error) { return "", call.thread.raiseText(err.Error()) }
	switch verb := specification.verb; verb {
	case 'c':
		code, err := call.requiredInteger(argument)
		if err != nil {
			return "", err
		}
		if err := specification.check(minimalFlags, false); err != nil {
			return fail(err)
		}
		return specification.pad(string([]byte{byte(code)})), nil
	case 'd', 'i':
		integer, err := call.requiredInteger(argument)
		if err != nil {
			return "", err
		}
		if err := specification.check(integerFlags, true); err != nil {
			return fail(err)
		}
		return fmt.Sprintf(specification.goFormat('d'), integer), nil
	case 'u', 'o', 'x', 'X':
		integer, err := call.requiredInteger(argument)
		if err != nil {
			return "", err
		}
		flags := hexFlags
		if verb == 'u' {
			flags, verb = unsignedFlags, 'd'
		}
		if err := specification.check(flags, true); err != nil {
			return fail(err)
		}
		if integer == 0 {
			// C prints no prefix for zero.
			specification.flags = strings.ReplaceAll(specification.flags, "#", "")
		}
		return fmt.Sprintf(specification.goFormat(verb), uint64(integer)), nil
	case 'a', 'A', 'e', 'E', 'f', 'F', 'g', 'G':
		number, err := call.numberArgument(argument)
		if err != nil {
			return "", err
		}
		if err := specification.check(floatFlags, true); err != nil {
			return fail(err)
		}
		value, _ := number.Number()
		return specification.float(value), nil
	case 'p':
		if err := specification.check(minimalFlags, false); err != nil {
			return fail(err)
		}
		if value := call.Argument(argument); value.Kind() >= TableKind {
			return specification.pad(fmt.Sprintf("0x%014x", value.payload)), nil
		}
		return specification.pad("(null)"), nil
	case 'q':
		if len(specification.body) != 1 {
			return fail(fmt.Errorf("specifier '%%q' cannot have modifiers"))
		}
		return call.literal(argument)
	case 's':
		value, err := call.text(call.Argument(argument))
		if err != nil {
			return "", err
		}
		text := call.thread.strings.at(value.index()).value.text
		if len(specification.body) == 1 {
			return text, nil
		}
		if strings.IndexByte(text, 0) >= 0 {
			return "", call.argumentError(argument+1, "string contains zeros")
		}
		if err := specification.check(minimalFlags, true); err != nil {
			return fail(err)
		}
		if specification.precision < 0 && len(text) >= 100 {
			return text, nil
		}
		if specification.precision >= 0 && len(text) > specification.precision {
			text = text[:specification.precision]
		}
		return specification.pad(text), nil
	}
	return fail(fmt.Errorf("invalid conversion '%%%s' to 'format'", specification.body))
}

// float formats with go's fmt, whose e, f, and g agree with C's once the precision is explicit,
// and handles what differs: the spelling of infinities and not-a-number, and hexadecimal floats.
func (specification *formatSpecification) float(value float64) string {
	verb := specification.verb
	upper := verb >= 'A' && verb <= 'Z'
	if math.IsInf(value, 0) || math.IsNaN(value) {
		text := "inf"
		if math.IsNaN(value) {
			text = "nan"
		}
		switch {
		case math.Signbit(value):
			text = "-" + text
		case specification.has('+'):
			text = "+" + text
		case specification.has(' '):
			text = " " + text
		}
		if upper {
			text = strings.ToUpper(text)
		}
		return specification.pad(text)
	}
	if verb == 'a' || verb == 'A' {
		return specification.hexadecimalFloat(value, upper)
	}
	if specification.precision < 0 {
		specification.precision = 6
	}
	return fmt.Sprintf(specification.goFormat(verb), value)
}

func (specification *formatSpecification) hexadecimalFloat(value float64, upper bool) string {
	text := strconv.FormatFloat(math.Abs(value), 'x', specification.precision, 64)
	// go writes at least two exponent digits and C writes as few as it can.
	if mantissa, exponent, found := strings.Cut(text, "p"); found {
		sign, digits := exponent[:1], strings.TrimLeft(exponent[1:], "0")
		if digits == "" {
			digits = "0"
		}
		text = mantissa + "p" + sign + digits
	}
	if upper {
		text = strings.ToUpper(text)
	}
	sign := ""
	switch {
	case math.Signbit(value):
		sign = "-"
	case specification.has('+'):
		sign = "+"
	case specification.has(' '):
		sign = " "
	}
	if specification.has('0') && !specification.has('-') && len(sign)+len(text) < specification.width {
		// zeros go between the "0x" prefix and the digits.
		text = text[:2] + strings.Repeat("0", specification.width-len(sign)-len(text)) + text[2:]
	}
	return specification.pad(sign + text)
}

// literal writes a value so that the lua lexer reads it back: %q.
func (call CallContext) literal(argument int) (string, error) {
	value := call.Argument(argument)
	switch value.Kind() {
	case StringKind:
		text := call.thread.strings.at(value.index()).value.text
		var quoted strings.Builder
		quoted.WriteByte('"')
		for index := 0; index < len(text); index++ {
			character := text[index]
			switch {
			case character == '"' || character == '\\' || character == '\n':
				quoted.WriteByte('\\')
				quoted.WriteByte(character)
			case character < 0x20 || character == 0x7f:
				// a following digit would be read as part of the escape.
				if index+1 < len(text) && text[index+1] >= '0' && text[index+1] <= '9' {
					fmt.Fprintf(&quoted, "\\%03d", character)
				} else {
					fmt.Fprintf(&quoted, "\\%d", character)
				}
			default:
				quoted.WriteByte(character)
			}
		}
		quoted.WriteByte('"')
		return quoted.String(), nil
	case IntegerKind:
		if integer := int64(value.payload); integer == math.MinInt64 {
			return "0x8000000000000000", nil
		}
		return strconv.FormatInt(int64(value.payload), 10), nil
	case FloatKind:
		number := math.Float64frombits(value.payload)
		switch {
		case math.IsInf(number, 1):
			return "1e9999", nil
		case math.IsInf(number, -1):
			return "-1e9999", nil
		case math.IsNaN(number):
			return "(0/0)", nil
		}
		specification := formatSpecification{precision: -1}
		return specification.hexadecimalFloat(number, false), nil
	case NilKind:
		return "nil", nil
	case BooleanKind:
		return fmt.Sprint(value.Truth()), nil
	}
	return "", call.argumentError(argument+1, "value has no literal form")
}

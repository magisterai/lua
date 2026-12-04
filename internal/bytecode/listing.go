package bytecode

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Listing describes every routine's instructions for a person reading them. it is an aid to
// debugging, not a format: nothing reads it back.
func (program *Program) Listing() string {
	var text strings.Builder
	for index := range program.Routines {
		routine := &program.Routines[index]
		fmt.Fprintf(&text, "routine %d: %d registers, %d parameters", index, routine.Registers, routine.Parameters)
		if routine.Variadic {
			text.WriteString(", variadic")
		}
		text.WriteByte('\n')
		for position := range routine.Instructions {
			fmt.Fprintf(&text, "%5d  ", position)
			if len(routine.Positions) != 0 {
				fmt.Fprintf(&text, "[%d]  ", routine.Positions[position].Line)
			}
			text.WriteString(routine.describe(position))
			text.WriteByte('\n')
		}
	}
	return text.String()
}

// describe is one instruction as the listing shows it: the operation, each operand by its kind,
// the instruction a branch leads to, and the constant or variable an operand names.
func (routine *Routine) describe(position int) string {
	instruction := routine.Instructions[position]
	shape := instruction.Operation().shape()
	text, note := instruction.Operation().String(), ""
	operand := func(kind operandKind, value int) {
		switch kind {
		case result, register:
			text += " r" + strconv.Itoa(value)
		case constant:
			text += " k" + strconv.Itoa(value)
			if value < len(routine.Constants) {
				note = routine.Constants[value].String()
			}
		case function:
			text += " f" + strconv.Itoa(value)
		case upvalue:
			text += " u" + strconv.Itoa(value)
			if value < len(routine.Captures) {
				note = routine.Captures[value].Name
			}
		case count:
			text += " " + strconv.Itoa(value)
		case flags:
			text += " " + comparisonName(value)
		}
	}
	switch shape.encoding {
	case threeOperands:
		right := shape.operands[2]
		if instruction.RightConstant() {
			right = constant
		}
		operand(shape.operands[0], instruction.Destination())
		operand(shape.operands[1], instruction.Left())
		operand(right, instruction.Right())
	case indexed:
		operand(shape.operands[0], instruction.Destination())
		operand(shape.operands[1], instruction.Index())
	case branching:
		operand(shape.operands[0], instruction.Destination())
	}
	if displacement, branches := instruction.Branch(); branches {
		text += " -> " + strconv.Itoa(position+1+displacement)
	}
	if note != "" {
		text += "  ; " + note
	}
	return text
}

// comparisonName spells the descriptor of a CompareJump: the comparison, and whether the branch
// is taken when it fails.
func comparisonName(descriptor int) string {
	names := [...]string{CompareEqual: "equal", CompareLess: "less", CompareLessEqual: "less-or-equal", 3: "?"}
	name := names[descriptor&3]
	if descriptor&CompareInvert != 0 {
		return "not-" + name
	}
	return name
}

// String is the constant as source would write it.
func (constant Constant) String() string {
	switch constant.Kind {
	case BooleanLiteral:
		return strconv.FormatBool(constant.Payload != 0)
	case IntegerLiteral:
		return strconv.FormatInt(int64(constant.Payload), 10)
	case FloatLiteral:
		return strconv.FormatFloat(math.Float64frombits(constant.Payload), 'g', -1, 64)
	case StringLiteral:
		return strconv.Quote(constant.Text)
	}
	return "nil"
}

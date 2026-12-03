package bytecode

import "math"

type LiteralKind uint8

const (
	NilLiteral LiteralKind = iota
	BooleanLiteral
	IntegerLiteral
	FloatLiteral
	StringLiteral
)

// Constant contains source literals, never state-owned runtime objects or runtime type tags.
type Constant struct {
	Payload uint64
	Kind    LiteralKind
	Text    string
}

func Nil() Constant { return Constant{} }
func Boolean(value bool) Constant {
	if value {
		return Constant{Kind: BooleanLiteral, Payload: 1}
	}
	return Constant{Kind: BooleanLiteral}
}
func Integer(value int64) Constant { return Constant{Kind: IntegerLiteral, Payload: uint64(value)} }
func Float(value float64) Constant {
	return Constant{Kind: FloatLiteral, Payload: math.Float64bits(value)}
}
func TextConstant(text string) Constant { return Constant{Kind: StringLiteral, Text: text} }

func (constant Constant) valid() bool {
	if constant.Kind == StringLiteral {
		return constant.Payload == 0
	}
	if constant.Text != "" {
		return false
	}
	switch constant.Kind {
	case NilLiteral:
		return constant.Payload == 0
	case BooleanLiteral:
		return constant.Payload <= 1
	case IntegerLiteral, FloatLiteral:
		return true
	default:
		return false
	}
}

type Capture struct {
	Local bool
	Index int
	// Name is debug information, as Routine.Locals is.
	Name string
}
